package audit

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-rent/api/internal/platform"
)

const (
	apiLogRetentionDays      = 3
	activityLogRetentionDays = 30
	maxBodyCaptureBytes      = 16 << 10
)

type APILog struct {
	ID           int64     `json:"id"`
	RequestID    string    `json:"request_id"`
	Method       string    `json:"method"`
	Path         string    `json:"path"`
	Status       int       `json:"status"`
	UserID       *int64    `json:"user_id"`
	IP           string    `json:"ip"`
	ErrorCode    string    `json:"error_code"`
	ErrorMessage string    `json:"error_message"`
	DurationMs   int       `json:"duration_ms"`
	CreatedAt    time.Time `json:"created_at"`
}

type ActivityLog struct {
	ID         int64           `json:"id"`
	ActorID    *int64          `json:"actor_id"`
	ActorEmail string          `json:"actor_email"`
	ActorRole  string          `json:"actor_role"`
	Action     string          `json:"action"`
	TargetType string          `json:"target_type"`
	TargetID   string          `json:"target_id"`
	BeforeData json.RawMessage `json:"before_data"`
	AfterData  json.RawMessage `json:"after_data"`
	Path       string          `json:"path"`
	CreatedAt  time.Time       `json:"created_at"`
}

type uiActivityInput struct {
	Action     string          `json:"action" binding:"required,max=80"`
	TargetType string          `json:"target_type" binding:"max=40"`
	TargetID   string          `json:"target_id" binding:"max=120"`
	Path       string          `json:"path" binding:"max=200"`
	Detail     json.RawMessage `json:"detail"`
}

type Service struct {
	db *pgxpool.Pool
}

func NewService(db *pgxpool.Pool) *Service {
	return &Service{db: db}
}

func (s *Service) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		started := time.Now()
		path := c.Request.URL.Path
		method := c.Request.Method
		isWrite := method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch || method == http.MethodDelete
		trackActivity := isWrite && shouldTrackPath(path)

		var reqBody []byte
		var before json.RawMessage
		if trackActivity {
			reqBody = peekRequestBody(c)
			before = s.snapshotBefore(c.Request.Context(), method, path)
		}

		c.Next()

		status := c.Writer.Status()
		durationMs := int(time.Since(started).Milliseconds())
		user := platform.CurrentUser(c)

		if status >= 500 || (status >= 400 && c.FullPath() != "") {
			s.recordAPIError(c.Request.Context(), c, method, path, status, user.ID, durationMs)
		}
		if trackActivity && status < 400 && isStaffRole(user.Role) {
			s.recordMutationActivity(c.Request.Context(), user, method, path, c.FullPath(), reqBody, before)
		}
	}
}

func (s *Service) PurgeExpired(ctx context.Context) (int64, int64, error) {
	apiTag, err := s.db.Exec(ctx, `DELETE FROM api_logs WHERE created_at < now() - make_interval(days => $1)`, apiLogRetentionDays)
	if err != nil {
		return 0, 0, err
	}
	actTag, err := s.db.Exec(ctx, `DELETE FROM activity_logs WHERE created_at < now() - make_interval(days => $1)`, activityLogRetentionDays)
	if err != nil {
		return apiTag.RowsAffected(), 0, err
	}
	return apiTag.RowsAffected(), actTag.RowsAffected(), nil
}

func (s *Service) ListAPILogs(ctx context.Context, statusGroup string, page, perPage int) ([]APILog, int, error) {
	where := ""
	switch statusGroup {
	case "5xx":
		where = "WHERE status >= 500"
	case "4xx":
		where = "WHERE status >= 400 AND status < 500"
	}

	var total int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM api_logs `+where).Scan(&total); err != nil {
		return nil, 0, err
	}
	offset := (page - 1) * perPage
	rows, err := s.db.Query(ctx,
		`SELECT id, request_id, method, path, status, user_id, ip, error_code, error_message, duration_ms, created_at
		 FROM api_logs `+where+`
		 ORDER BY id DESC LIMIT $1 OFFSET $2`, perPage, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]APILog, 0)
	for rows.Next() {
		var item APILog
		if err := rows.Scan(&item.ID, &item.RequestID, &item.Method, &item.Path, &item.Status, &item.UserID, &item.IP, &item.ErrorCode, &item.ErrorMessage, &item.DurationMs, &item.CreatedAt); err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	return items, total, rows.Err()
}

func (s *Service) ListActivityLogs(ctx context.Context, kind string, page, perPage int) ([]ActivityLog, int, error) {
	where := ""
	switch kind {
	case "ui":
		where = "WHERE action LIKE 'ui.%'"
	case "mutation":
		where = "WHERE action NOT LIKE 'ui.%'"
	}

	var total int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM activity_logs `+where).Scan(&total); err != nil {
		return nil, 0, err
	}
	offset := (page - 1) * perPage
	rows, err := s.db.Query(ctx,
		`SELECT id, actor_id, actor_email, actor_role, action, target_type, target_id, before_data, after_data, path, created_at
		 FROM activity_logs `+where+`
		 ORDER BY id DESC LIMIT $1 OFFSET $2`, perPage, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]ActivityLog, 0)
	for rows.Next() {
		var item ActivityLog
		if err := rows.Scan(&item.ID, &item.ActorID, &item.ActorEmail, &item.ActorRole, &item.Action, &item.TargetType, &item.TargetID, &item.BeforeData, &item.AfterData, &item.Path, &item.CreatedAt); err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	return items, total, rows.Err()
}

func (s *Service) RecordUIActivity(ctx context.Context, user platform.AuthUser, input uiActivityInput) error {
	var after []byte
	if len(input.Detail) > 0 && json.Valid(input.Detail) {
		after = input.Detail
	}
	_, err := s.db.Exec(ctx,
		`INSERT INTO activity_logs (actor_id, actor_email, actor_role, action, target_type, target_id, after_data, path)
		 VALUES ($1, COALESCE((SELECT email FROM users WHERE id = $1), ''), $2, $3, $4, $5, $6, $7)`,
		nullableID(user.ID), user.Role, input.Action, input.TargetType, input.TargetID, nullableJSON(after), input.Path)
	return err
}

func (s *Service) recordAPIError(ctx context.Context, c *gin.Context, method, path string, status int, userID int64, durationMs int) {
	_, _ = s.db.Exec(ctx,
		`INSERT INTO api_logs (request_id, method, path, status, user_id, ip, error_code, error_message, duration_ms)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		platform.RequestIDOf(c), method, path, status, nullableID(userID), c.ClientIP(),
		c.GetString("error_code"), truncate(c.GetString("error_message"), 500), durationMs)
}

func (s *Service) recordMutationActivity(ctx context.Context, user platform.AuthUser, method, path, routePattern string, reqBody []byte, before json.RawMessage) {
	targetType, targetID := parseTarget(routePattern, path)
	action := actionName(method, routePattern, targetType)
	after := s.snapshotAfter(ctx, method, path, reqBody)
	if path == "/api/v1/settings" {
		before, after = diffJSONMaps(before, after)
	}
	_, _ = s.db.Exec(ctx,
		`INSERT INTO activity_logs (actor_id, actor_email, actor_role, action, target_type, target_id, before_data, after_data, path)
		 VALUES ($1, COALESCE((SELECT email FROM users WHERE id = $1), ''), $2, $3, $4, $5, $6, $7, $8)`,
		nullableID(user.ID), user.Role, action, targetType, targetID, nullableJSON(before), nullableJSON(after), path)
}

func (s *Service) snapshotBefore(ctx context.Context, method, path string) json.RawMessage {
	if method != http.MethodPatch && method != http.MethodPut && method != http.MethodDelete {
		return nil
	}
	return s.snapshotForPath(ctx, path)
}

func (s *Service) snapshotAfter(ctx context.Context, method, path string, reqBody []byte) json.RawMessage {
	if method == http.MethodPatch || method == http.MethodPut {
		if snap := s.snapshotForPath(ctx, path); len(snap) > 0 {
			return snap
		}
	}
	return sanitizeBody(reqBody)
}

func (s *Service) snapshotForPath(ctx context.Context, path string) json.RawMessage {
	if id, ok := matchSingleID(path, "/api/v1/admin/cars/"); ok {
		return s.carSnapshot(ctx, id)
	}
	if id, ok := matchSingleID(path, "/api/v1/admin/promotions/"); ok {
		return s.promotionSnapshot(ctx, id)
	}
	if path == "/api/v1/settings" {
		return s.settingsSnapshot(ctx)
	}
	if path == "/api/v1/commission/rates" {
		return s.commissionRatesSnapshot(ctx)
	}
	return nil
}

func (s *Service) carSnapshot(ctx context.Context, publicID string) json.RawMessage {
	var brand, model, status string
	var dailyRate, driverFee int64
	var withDriverRate *int64
	err := s.db.QueryRow(ctx,
		`SELECT brand, model, status, daily_rate, driver_daily_fee, with_driver_daily_rate
		 FROM cars WHERE public_id::text = $1`, publicID).
		Scan(&brand, &model, &status, &dailyRate, &driverFee, &withDriverRate)
	if err != nil {
		return nil
	}
	b, _ := json.Marshal(map[string]any{
		"brand":                  brand,
		"model":                  model,
		"status":                 status,
		"daily_rate":             dailyRate,
		"driver_daily_fee":       driverFee,
		"with_driver_daily_rate": withDriverRate,
	})
	return b
}

func (s *Service) promotionSnapshot(ctx context.Context, publicID string) json.RawMessage {
	var name, discountType, status string
	var discountValue int64
	err := s.db.QueryRow(ctx,
		`SELECT name, discount_type, discount_value, status
		 FROM promotions WHERE public_id::text = $1`, publicID).
		Scan(&name, &discountType, &discountValue, &status)
	if err != nil {
		return nil
	}
	b, _ := json.Marshal(map[string]any{
		"name":           name,
		"discount_type":  discountType,
		"discount_value": discountValue,
		"status":         status,
	})
	return b
}

func (s *Service) settingsSnapshot(ctx context.Context) json.RawMessage {
	rows, err := s.db.Query(ctx, `SELECT key, value FROM settings WHERE key NOT LIKE 'smtp.%' ORDER BY key`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err == nil {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	b, _ := json.Marshal(out)
	return b
}

func (s *Service) commissionRatesSnapshot(ctx context.Context) json.RawMessage {
	rows, err := s.db.Query(ctx, `SELECT payment_type, mdr_bps, commission_bps FROM commission_rates ORDER BY payment_type`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var items []map[string]any
	for rows.Next() {
		var paymentType string
		var mdrBps int
		var commBps *int
		if err := rows.Scan(&paymentType, &mdrBps, &commBps); err == nil {
			items = append(items, map[string]any{
				"payment_type":   paymentType,
				"mdr_bps":        mdrBps,
				"commission_bps": commBps,
			})
		}
	}
	if len(items) == 0 {
		return nil
	}
	b, _ := json.Marshal(items)
	return b
}

func diffJSONMaps(beforeRaw, afterRaw json.RawMessage) (json.RawMessage, json.RawMessage) {
	if len(beforeRaw) == 0 || len(afterRaw) == 0 {
		return beforeRaw, afterRaw
	}
	var beforeMap, afterMap map[string]string
	if json.Unmarshal(beforeRaw, &beforeMap) != nil || json.Unmarshal(afterRaw, &afterMap) != nil {
		return beforeRaw, afterRaw
	}
	diffBefore := map[string]string{}
	diffAfter := map[string]string{}
	for k, vAfter := range afterMap {
		if vBefore, ok := beforeMap[k]; !ok || vBefore != vAfter {
			diffBefore[k] = vBefore
			diffAfter[k] = vAfter
		}
	}
	if len(diffAfter) == 0 {
		return nil, nil
	}
	b, _ := json.Marshal(diffBefore)
	a, _ := json.Marshal(diffAfter)
	return b, a
}

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) RegisterRoutes(authed *gin.RouterGroup, writeLimit gin.HandlerFunc) {
	authed.POST("/admin/activity", platform.RequireAny(
		"booking.read", "car.read", "driver.read", "member.read",
		"promotion.manage", "voucher.manage", "commission.read",
		"report.revenue.read", "report.fleet.read", "settings.manage",
		"appearance.manage", "permission.manage",
	), writeLimit, h.recordUI)
	authed.GET("/admin/api-logs", platform.Require(platform.LockedPermission), h.listAPILogs)
	authed.GET("/admin/activity-logs", platform.Require(platform.LockedPermission), h.listActivityLogs)
}

func (h *Handler) recordUI(c *gin.Context) {
	user := platform.CurrentUser(c)
	if !isStaffRole(user.Role) {
		platform.Fail(c, platform.ErrForbidden)
		return
	}
	var input uiActivityInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	if !strings.HasPrefix(input.Action, "ui.") {
		input.Action = "ui." + input.Action
	}
	if err := h.service.RecordUIActivity(c.Request.Context(), user, input); err != nil {
		platform.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) listAPILogs(c *gin.Context) {
	page, perPage := parsePagination(c)
	items, total, err := h.service.ListAPILogs(c.Request.Context(), c.Query("status"), page, perPage)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.Page(c, items, page, perPage, total)
}

func (h *Handler) listActivityLogs(c *gin.Context) {
	page, perPage := parsePagination(c)
	items, total, err := h.service.ListActivityLogs(c.Request.Context(), c.Query("kind"), page, perPage)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.Page(c, items, page, perPage, total)
}

func parsePagination(c *gin.Context) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	perPage, _ := strconv.Atoi(c.DefaultQuery("per_page", "20"))
	if page < 1 {
		page = 1
	}
	if perPage < 1 || perPage > 100 {
		perPage = 20
	}
	return page, perPage
}

func shouldTrackPath(path string) bool {
	if path == "/api/v1/admin/activity" {
		return false
	}
	return strings.HasPrefix(path, "/api/v1/admin/") ||
		path == "/api/v1/settings" ||
		strings.HasPrefix(path, "/api/v1/commission/")
}

func isStaffRole(role string) bool {
	return role == "admin" || role == "management" || role == "superadmin"
}

func peekRequestBody(c *gin.Context) []byte {
	if c.Request.Body == nil || !strings.Contains(c.GetHeader("Content-Type"), "application/json") {
		return nil
	}
	origBody := c.Request.Body
	raw, err := io.ReadAll(io.LimitReader(origBody, maxBodyCaptureBytes))
	if err != nil {
		return nil
	}
	c.Request.Body = struct {
		io.Reader
		io.Closer
	}{
		Reader: io.MultiReader(bytes.NewReader(raw), origBody),
		Closer: origBody,
	}
	return raw
}

func sanitizeBody(raw []byte) json.RawMessage {
	if len(raw) == 0 || !json.Valid(raw) {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return raw
	}
	for k := range m {
		if strings.Contains(strings.ToLower(k), "password") || strings.Contains(strings.ToLower(k), "secret") || strings.Contains(strings.ToLower(k), "token") {
			m[k] = "[REDACTED]"
		}
	}
	out, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return out
}

func matchSingleID(path, prefix string) (string, bool) {
	if !strings.HasPrefix(path, prefix) {
		return "", false
	}
	rest := strings.TrimPrefix(path, prefix)
	if rest == "" || strings.Contains(rest, "/") {
		return "", false
	}
	return rest, true
}

func parseTarget(_ string, path string) (string, string) {
	trimmed := strings.TrimPrefix(path, "/api/v1/")
	trimmed = strings.TrimPrefix(trimmed, "admin/")
	parts := strings.Split(trimmed, "/")
	if len(parts) == 0 {
		return "", ""
	}
	targetType := parts[0]
	targetID := ""
	if len(parts) >= 2 && parts[1] != "delete" && parts[1] != "statements" && parts[1] != "rates" {
		targetID = parts[1]
	}
	return targetType, targetID
}

func actionName(method, routePattern, targetType string) string {
	verb := strings.ToLower(method)
	switch method {
	case http.MethodPost:
		verb = "create"
	case http.MethodPatch, http.MethodPut:
		verb = "update"
	case http.MethodDelete:
		verb = "delete"
	}
	if strings.HasSuffix(routePattern, "/refund") {
		verb = "refund"
	} else if strings.HasSuffix(routePattern, "/cancel") {
		verb = "cancel"
	} else if strings.HasSuffix(routePattern, "/pickup") {
		verb = "pickup"
	} else if strings.HasSuffix(routePattern, "/return") {
		verb = "return"
	} else if strings.HasSuffix(routePattern, "/complete") {
		verb = "complete"
	} else if strings.HasSuffix(routePattern, "/status") {
		verb = "status"
	} else if strings.HasSuffix(routePattern, "/delete") {
		verb = "bulk_delete"
	}
	return targetType + "." + verb
}

func nullableID(id int64) *int64 {
	if id == 0 {
		return nil
	}
	return &id
}

func nullableJSON(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return string(b)
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
