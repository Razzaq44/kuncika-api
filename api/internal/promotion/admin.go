package promotion

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-rent/api/internal/platform"
)

const (
	maxBannerImageBytes    = 5 << 20
	multipartOverheadBytes = 1 << 20
	storageTimeout         = 20 * time.Second
)

type Storage interface {
	Upload(ctx context.Context, objectPath, contentType string, data []byte) (string, error)
	Delete(ctx context.Context, objectPath string) error
	ObjectPath(publicURL string) (string, bool)
}

var carCategories = []string{"city", "sedan", "suv", "mpv", "luxury"}

var (
	errStorageUnavailable = platform.NewError(http.StatusServiceUnavailable, "storage_unavailable", "File storage is not configured")
	errStorageFailed      = platform.NewError(http.StatusBadGateway, "storage_error", "The file storage did not accept the upload")
	errFileTooLarge       = platform.NewError(http.StatusRequestEntityTooLarge, "file_too_large", "The image must be 5 MB or smaller")
	errNoBanner           = platform.NewError(http.StatusConflict, "banner_missing", "Save the banner before adding an image to it")
	bannerImageTypes      = map[string]string{"image/jpeg": "jpg", "image/png": "png"}
	errBannerSize         = platform.InvalidRequest(gin.H{"file": "must be 16:5 and 1200 to 4000 px wide (1600 x 500 px is the standard)"})
	errCodeTaken          = platform.NewError(http.StatusConflict, "code_taken", "Another promotion already uses this code")
	errPromotionUsed      = platform.NewError(http.StatusConflict, "promotion_used", "Bookings used this promotion, so it cannot be deleted. Switch it off instead")
	codePattern           = regexp.MustCompile(`^[A-Za-z0-9_-]{3,40}$`)
	linkPattern           = regexp.MustCompile(`^(/([^/\s][^\s]*)?|https://[^\s]+)?$`)
	textPattern           = regexp.MustCompile(`^[^\x00-\x1f\x7f]*$`)
)

type AdminBanner struct {
	Title     string  `json:"title"`
	Text      string  `json:"text"`
	Link      string  `json:"link"`
	LinkLabel string  `json:"link_label"`
	Position  int     `json:"position"`
	Status    string  `json:"status"`
	ImageURL  *string `json:"image_url"`
}

type Admin struct {
	ID             string       `json:"id"`
	Code           *string      `json:"code"`
	Name           string       `json:"name"`
	DiscountType   string       `json:"discount_type"`
	DiscountValue  int64        `json:"discount_value"`
	StartsAt       time.Time    `json:"starts_at"`
	EndsAt         *time.Time   `json:"ends_at"`
	MaxRedemptions *int         `json:"max_redemptions"`
	MinDays        *int         `json:"min_days"`
	Scope          string       `json:"scope"`
	Categories     []string     `json:"categories"`
	Cars           []CarRef     `json:"cars"`
	Status         string       `json:"status"`
	FlashSale      bool         `json:"flash_sale"`
	Combinable     bool         `json:"combinable"`
	Redeemed       int          `json:"redeemed"`
	Live           bool         `json:"live"`
	Banner         *AdminBanner `json:"banner"`
	CreatedAt      time.Time    `json:"created_at"`
}

type CarRef struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	PlateNumber string `json:"plate_number"`
}

type AdminListQuery struct {
	Kind    *string `form:"kind" binding:"omitempty,oneof=promotion voucher"`
	Status  *string `form:"status" binding:"omitempty,oneof=active inactive"`
	Query   *string `form:"q" binding:"omitempty,max=100"`
	Page    int     `form:"page,default=1" binding:"gte=1"`
	PerPage int     `form:"per_page,default=20" binding:"gte=1,lte=100"`
}

type AdminInput struct {
	Name           string     `json:"name" binding:"required,max=100"`
	Code           *string    `json:"code"`
	DiscountType   string     `json:"discount_type" binding:"required,oneof=percent fixed"`
	DiscountValue  int64      `json:"discount_value" binding:"required,gt=0,lte=1000000000"`
	StartsAt       *time.Time `json:"starts_at"`
	EndsAt         *time.Time `json:"ends_at"`
	MaxRedemptions *int       `json:"max_redemptions" binding:"omitempty,gt=0"`
	MinDays        *int       `json:"min_days" binding:"omitempty,gt=0"`
	Scope          string     `json:"scope" binding:"omitempty,oneof=all selected"`
	Categories     []string   `json:"categories"`
	CarIDs         []string   `json:"car_ids"`
	Status         *string    `json:"status" binding:"omitempty,oneof=active inactive"`
	FlashSale      *bool      `json:"flash_sale"`
	Combinable     *bool      `json:"combinable"`
}

type BannerInput struct {
	Title     string  `json:"title" binding:"required,max=80"`
	Text      string  `json:"text" binding:"max=200"`
	Link      string  `json:"link" binding:"max=200"`
	LinkLabel string  `json:"link_label" binding:"max=40"`
	Position  int     `json:"position" binding:"gte=0,lte=1000"`
	Status    *string `json:"status" binding:"omitempty,oneof=active inactive"`
}

type StorefrontBanner struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	Text      string  `json:"text"`
	Link      string  `json:"link"`
	LinkLabel string  `json:"link_label"`
	ImageURL  *string `json:"image_url"`
}

type BannerStatus struct {
	Status string `json:"status" binding:"required,oneof=active inactive"`
}

type AdminService struct {
	db      *pgxpool.Pool
	storage Storage
}

func NewAdminService(db *pgxpool.Pool, storage Storage) *AdminService {
	return &AdminService{db: db, storage: storage}
}

const adminColumns = `p.public_id::text, p.code, p.name, p.discount_type, p.discount_value, p.starts_at, p.ends_at, p.max_redemptions,
	p.min_days, p.scope, p.categories,
	COALESCE((SELECT json_agg(json_build_object('id', c.public_id::text, 'name', c.brand || ' ' || c.model || ' ' || c.year, 'plate_number', c.plate_number) ORDER BY c.brand, c.model, c.year)
	  FROM promotion_cars pc JOIN cars c ON c.id = pc.car_id WHERE pc.promotion_id = p.id), '[]'::json),
	p.status, p.flash_sale, p.combinable,
	(SELECT count(*)::int FROM bookings rb WHERE (rb.promotion_id = p.id OR rb.voucher_id = p.id) AND rb.status NOT IN ('cancelled', 'expired')
	  AND NOT (rb.status = 'held' AND rb.hold_expires_at <= now())),
	(` + ActiveNow + `) AS live,
	b.title, b.body, b.link, b.link_label, b.position, b.status, b.image_url, p.created_at`

func scanAdmin(row pgx.Row) (Admin, error) {
	var item Admin
	var carsJSON []byte
	var banner struct {
		title, text, link, linkLabel, status, imageURL *string
		position                                       *int
	}
	err := row.Scan(&item.ID, &item.Code, &item.Name, &item.DiscountType, &item.DiscountValue, &item.StartsAt, &item.EndsAt,
		&item.MaxRedemptions, &item.MinDays, &item.Scope, &item.Categories, &carsJSON, &item.Status, &item.FlashSale, &item.Combinable, &item.Redeemed, &item.Live,
		&banner.title, &banner.text, &banner.link, &banner.linkLabel, &banner.position, &banner.status, &banner.imageURL, &item.CreatedAt)
	if err != nil {
		return Admin{}, err
	}
	if err := json.Unmarshal(carsJSON, &item.Cars); err != nil {
		return Admin{}, err
	}
	if item.Categories == nil {
		item.Categories = []string{}
	}
	if banner.title != nil {
		item.Banner = &AdminBanner{Title: *banner.title, Text: *banner.text, Link: *banner.link, LinkLabel: *banner.linkLabel, Position: *banner.position, Status: *banner.status, ImageURL: banner.imageURL}
	}
	return item, nil
}

func (s *AdminService) List(ctx context.Context, query AdminListQuery, kinds Kinds) ([]Admin, int, error) {
	var total int
	args := []any{query.Status, query.Query, kinds.Promotions, kinds.Vouchers}
	where := ` WHERE ($1::text IS NULL OR p.status = $1) AND ($2::text IS NULL OR p.name ILIKE '%' || $2 || '%' OR p.code ILIKE '%' || $2 || '%')
		AND ((p.code IS NULL AND $3::boolean) OR (p.code IS NOT NULL AND $4::boolean))`
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM promotions p`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(ctx,
		`SELECT `+adminColumns+` FROM promotions p LEFT JOIN promotion_banners b ON b.promotion_id = p.id`+where+
			` ORDER BY p.id DESC LIMIT $5 OFFSET $6`, append(args, query.PerPage, (query.Page-1)*query.PerPage)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	list := []Admin{}
	for rows.Next() {
		item, err := scanAdmin(rows)
		if err != nil {
			return nil, 0, err
		}
		list = append(list, item)
	}
	return list, total, rows.Err()
}

func (s *AdminService) Get(ctx context.Context, id string) (Admin, error) {
	item, err := scanAdmin(s.db.QueryRow(ctx,
		`SELECT `+adminColumns+` FROM promotions p LEFT JOIN promotion_banners b ON b.promotion_id = p.id WHERE p.public_id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Admin{}, platform.ErrNotFound
	}
	return item, err
}

func validate(input *AdminInput) error {
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" {
		return platform.InvalidRequest(gin.H{"name": "required"})
	}
	if input.Code != nil {
		code := strings.TrimSpace(*input.Code)
		if code == "" {
			input.Code = nil
		} else if !codePattern.MatchString(code) {
			return platform.InvalidRequest(gin.H{"code": "3 to 40 letters, digits, hyphens or underscores"})
		} else {
			input.Code = &code
		}
	}
	if input.DiscountType == TypePercent && input.DiscountValue > 100 {
		return platform.InvalidRequest(gin.H{"discount_value": "a percent cannot be above 100"})
	}
	if input.StartsAt != nil && input.EndsAt != nil && !input.EndsAt.After(*input.StartsAt) {
		return platform.InvalidRequest(gin.H{"ends_at": "must be after the start"})
	}
	if input.FlashSale != nil && *input.FlashSale {
		switch {
		case input.Code != nil:
			return platform.InvalidRequest(gin.H{"flash_sale": "a voucher cannot be a flash sale"})
		case input.EndsAt == nil:
			return platform.InvalidRequest(gin.H{"ends_at": "a flash sale needs an end time"})
		case input.MaxRedemptions == nil:
			return platform.InvalidRequest(gin.H{"max_redemptions": "a flash sale needs a quota"})
		}
	}
	return validateScope(input)
}

func validateScope(input *AdminInput) error {
	if input.Scope == "" {
		input.Scope = "all"
	}
	if input.Scope == "all" {
		if len(input.Categories) > 0 || len(input.CarIDs) > 0 {
			return platform.InvalidRequest(gin.H{"scope": "all cars takes no types and no cars"})
		}
		return nil
	}
	if len(input.Categories) == 0 && len(input.CarIDs) == 0 {
		return platform.InvalidRequest(gin.H{"scope": "choose at least one type or one car"})
	}
	seenType := map[string]bool{}
	types := make([]string, 0, len(input.Categories))
	for _, category := range input.Categories {
		if !slices.Contains(carCategories, category) {
			return platform.InvalidRequest(gin.H{"categories": "unknown type: " + category})
		}
		if !seenType[category] {
			seenType[category] = true
			types = append(types, category)
		}
	}
	input.Categories = types
	seenCar := map[string]bool{}
	cars := make([]string, 0, len(input.CarIDs))
	for _, raw := range input.CarIDs {
		id, ok := platform.ParsePublicID(raw)
		if !ok {
			return platform.InvalidRequest(gin.H{"car_ids": "unknown car"})
		}
		if !seenCar[id] {
			seenCar[id] = true
			cars = append(cars, id)
		}
	}
	input.CarIDs = cars
	return nil
}

func (s *AdminService) write(ctx context.Context, id string, input AdminInput, create bool) (Admin, error) {
	if err := validate(&input); err != nil {
		return Admin{}, err
	}
	status := "active"
	if input.Status != nil {
		status = *input.Status
	}
	startsAt := time.Now()
	if input.StartsAt != nil {
		startsAt = *input.StartsAt
	}
	flashSale := input.FlashSale != nil && *input.FlashSale
	categories := input.Categories
	if categories == nil {
		categories = []string{}
	}
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return Admin{}, err
	}
	defer tx.Rollback(ctx)
	if len(input.CarIDs) > 0 {
		var found int
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM cars WHERE public_id = ANY($1::uuid[])`, input.CarIDs).Scan(&found); err != nil {
			return Admin{}, err
		}
		if found != len(input.CarIDs) {
			return Admin{}, platform.InvalidRequest(gin.H{"car_ids": "unknown car"})
		}
	}
	combinable := input.Combinable != nil && *input.Combinable
	args := []any{input.Code, input.Name, input.DiscountType, input.DiscountValue, startsAt, input.EndsAt, input.MaxRedemptions, input.MinDays, input.Scope, categories, status, flashSale, combinable}
	var rowID int64
	var publicID string
	if create {
		err = tx.QueryRow(ctx,
			`INSERT INTO promotions (code, name, discount_type, discount_value, starts_at, ends_at, max_redemptions, min_days, scope, categories, status, flash_sale, combinable)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) RETURNING id, public_id::text`, args...).Scan(&rowID, &publicID)
	} else {
		err = tx.QueryRow(ctx,
			`UPDATE promotions p SET code = $2, name = $3, discount_type = $4, discount_value = $5, starts_at = $6, ends_at = $7,
			   max_redemptions = $8, min_days = $9, scope = $10, categories = $11, status = $12, flash_sale = $13, combinable = $14, updated_at = now()
			 WHERE p.public_id = $1 RETURNING p.id, p.public_id::text`, append([]any{id}, args...)...).Scan(&rowID, &publicID)
	}
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Admin{}, platform.ErrNotFound
	case errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "promotions_code_key":
		return Admin{}, errCodeTaken
	case err != nil:
		return Admin{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM promotion_cars WHERE promotion_id = $1`, rowID); err != nil {
		return Admin{}, err
	}
	if len(input.CarIDs) > 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO promotion_cars (promotion_id, car_id) SELECT $1, c.id FROM cars c WHERE c.public_id = ANY($2::uuid[])`, rowID, input.CarIDs); err != nil {
			return Admin{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Admin{}, err
	}
	return s.Get(ctx, publicID)
}

func (s *AdminService) Create(ctx context.Context, input AdminInput) (Admin, error) {
	return s.write(ctx, "", input, true)
}

func (s *AdminService) Replace(ctx context.Context, id string, input AdminInput) (Admin, error) {
	return s.write(ctx, id, input, false)
}

func (s *AdminService) SetBanner(ctx context.Context, id string, input BannerInput) (Admin, error) {
	input.Title = strings.TrimSpace(input.Title)
	input.Text = strings.TrimSpace(input.Text)
	input.LinkLabel = strings.TrimSpace(input.LinkLabel)
	input.Link = strings.TrimSpace(input.Link)
	switch {
	case input.Title == "":
		return Admin{}, platform.InvalidRequest(gin.H{"title": "required"})
	case !linkPattern.MatchString(input.Link):
		return Admin{}, platform.InvalidRequest(gin.H{"link": "a path on this site that starts with one slash, or an https address"})
	case !textPattern.MatchString(input.Title + input.Text + input.LinkLabel):
		return Admin{}, platform.InvalidRequest(gin.H{"title": "must not contain control characters"})
	}
	status := "active"
	if input.Status != nil {
		status = *input.Status
	}
	tag, err := s.db.Exec(ctx,
		`INSERT INTO promotion_banners (promotion_id, title, body, link, link_label, position, status)
		 SELECT p.id, $2, $3, $4, $5, $6, $7 FROM promotions p WHERE p.public_id = $1
		 ON CONFLICT (promotion_id) DO UPDATE SET title = EXCLUDED.title, body = EXCLUDED.body, link = EXCLUDED.link,
		   link_label = EXCLUDED.link_label, position = EXCLUDED.position, status = EXCLUDED.status, updated_at = now()`,
		id, input.Title, input.Text, input.Link, input.LinkLabel, input.Position, status)
	if err != nil {
		return Admin{}, err
	}
	if tag.RowsAffected() == 0 {
		return Admin{}, platform.ErrNotFound
	}
	return s.Get(ctx, id)
}

func (s *AdminService) DeleteBanner(ctx context.Context, id string) error {
	var imageURL *string
	err := s.db.QueryRow(ctx, `DELETE FROM promotion_banners WHERE promotion_id = (SELECT id FROM promotions WHERE public_id = $1) RETURNING image_url`, id).Scan(&imageURL)
	if errors.Is(err, pgx.ErrNoRows) {
		return platform.ErrNotFound
	}
	if err != nil {
		return err
	}
	if imageURL != nil {
		s.removeStoredObject(ctx, *imageURL)
	}
	return nil
}

func (s *AdminService) SetStatus(ctx context.Context, id, status string) (Admin, error) {
	var publicID string
	err := s.db.QueryRow(ctx, `UPDATE promotions SET status = $2, updated_at = now() WHERE public_id = $1 RETURNING public_id::text`, id, status).Scan(&publicID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Admin{}, platform.ErrNotFound
	}
	if err != nil {
		return Admin{}, err
	}
	return s.Get(ctx, publicID)
}

func (s *AdminService) UploadBannerImage(ctx context.Context, id string, data []byte) (Admin, error) {
	if s.storage == nil {
		return Admin{}, errStorageUnavailable
	}
	if len(data) == 0 {
		return Admin{}, platform.InvalidRequest(gin.H{"file": "required"})
	}
	if len(data) > maxBannerImageBytes {
		return Admin{}, errFileTooLarge
	}
	extension, allowed := bannerImageTypes[http.DetectContentType(data)]
	if !allowed {
		return Admin{}, platform.InvalidRequest(gin.H{"file": "must be a JPEG or PNG image"})
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Admin{}, platform.InvalidRequest(gin.H{"file": "is not a readable image"})
	}
	if !fitsBanner(config.Width, config.Height) {
		return Admin{}, errBannerSize
	}
	var hasBanner bool
	var oldURL *string
	err = s.db.QueryRow(ctx, `SELECT b.id IS NOT NULL, b.image_url FROM promotions p LEFT JOIN promotion_banners b ON b.promotion_id = p.id WHERE p.public_id = $1`, id).Scan(&hasBanner, &oldURL)
	if errors.Is(err, pgx.ErrNoRows) {
		return Admin{}, platform.ErrNotFound
	}
	if err != nil {
		return Admin{}, err
	}
	if !hasBanner {
		return Admin{}, errNoBanner
	}
	suffix := make([]byte, 12)
	if _, err := rand.Read(suffix); err != nil {
		return Admin{}, err
	}
	publicURL, err := s.storage.Upload(ctx, fmt.Sprintf("promotions/%s/%s.%s", id, hex.EncodeToString(suffix), extension), http.DetectContentType(data), data)
	if err != nil {
		log.Printf("upload banner image for promotion %s: %v", id, err)
		return Admin{}, errStorageFailed
	}
	if _, err := s.db.Exec(ctx, `UPDATE promotion_banners SET image_url = $2, updated_at = now() WHERE promotion_id = (SELECT id FROM promotions WHERE public_id = $1)`, id, publicURL); err != nil {
		s.removeStoredObject(ctx, publicURL)
		return Admin{}, err
	}
	if oldURL != nil {
		s.removeStoredObject(ctx, *oldURL)
	}
	return s.Get(ctx, id)
}

func fitsBanner(width, height int) bool {
	if height <= 0 || width < 1200 || width > 4000 {
		return false
	}
	ratio := float64(width) / float64(height)
	return ratio >= 3.2*0.97 && ratio <= 3.2*1.03
}

func (s *AdminService) DeleteBannerImage(ctx context.Context, id string) error {
	var oldURL string
	err := s.db.QueryRow(ctx,
		`WITH old AS (SELECT b.id, b.image_url FROM promotion_banners b JOIN promotions p ON p.id = b.promotion_id WHERE p.public_id = $1 AND b.image_url IS NOT NULL FOR UPDATE OF b)
		 UPDATE promotion_banners b SET image_url = NULL, updated_at = now() FROM old WHERE b.id = old.id RETURNING old.image_url`, id).Scan(&oldURL)
	if errors.Is(err, pgx.ErrNoRows) {
		return platform.ErrNotFound
	}
	if err != nil {
		return err
	}
	s.removeStoredObject(ctx, oldURL)
	return nil
}

func (s *AdminService) removeStoredObject(ctx context.Context, imageURL string) {
	if s.storage == nil {
		return
	}
	objectPath, ours := s.storage.ObjectPath(imageURL)
	if !ours {
		return
	}
	detached, cancel := context.WithTimeout(context.WithoutCancel(ctx), storageTimeout)
	defer cancel()
	if err := s.storage.Delete(detached, objectPath); err != nil {
		log.Printf("delete stored object %s: %v", objectPath, err)
	}
}

func (s *AdminService) Banners(ctx context.Context) ([]StorefrontBanner, error) {
	rows, err := s.db.Query(ctx,
		`SELECT p.public_id::text, b.title, b.body, b.link, b.link_label, b.image_url
		 FROM promotion_banners b JOIN promotions p ON p.id = b.promotion_id
		 WHERE b.status = 'active' AND `+ActiveNow+`
		 ORDER BY b.position, b.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	banners := []StorefrontBanner{}
	for rows.Next() {
		var banner StorefrontBanner
		if err := rows.Scan(&banner.ID, &banner.Title, &banner.Text, &banner.Link, &banner.LinkLabel, &banner.ImageURL); err != nil {
			return nil, err
		}
		banners = append(banners, banner)
	}
	return banners, rows.Err()
}

type AdminHandler struct {
	service *AdminService
}

func NewAdminHandler(service *AdminService) *AdminHandler {
	return &AdminHandler{service: service}
}

func (h *AdminHandler) RegisterRoutes(authed *gin.RouterGroup, writeLimit gin.HandlerFunc) {
	admin := authed.Group("/admin")
	admin.GET("/promotions", platform.RequireAny("promotion.manage", "voucher.manage"), h.list)
	admin.GET("/promotions/cars", platform.RequireAny("promotion.manage", "voucher.manage"), h.cars)
	admin.POST("/promotions", platform.RequireAny("promotion.manage", "voucher.manage"), writeLimit, h.create)
	admin.POST("/promotions/delete", platform.RequireAny("promotion.manage", "voucher.manage"), writeLimit, h.deleteMany)
	admin.GET("/promotions/:id", platform.RequireAny("promotion.manage", "voucher.manage"), h.get)
	admin.PUT("/promotions/:id", platform.RequireAny("promotion.manage", "voucher.manage"), writeLimit, h.replace)
	admin.PATCH("/promotions/:id", platform.RequireAny("promotion.manage", "voucher.manage"), writeLimit, h.setStatus)
	admin.DELETE("/promotions/:id", platform.RequireAny("promotion.manage", "voucher.manage"), writeLimit, h.deleteOne)
	admin.PUT("/promotions/:id/banner", platform.RequireAny("promotion.manage", "voucher.manage"), writeLimit, h.setBanner)
	admin.POST("/promotions/:id/banner/image", platform.RequireAny("promotion.manage", "voucher.manage"), writeLimit, h.uploadImage)
	admin.DELETE("/promotions/:id/banner/image", platform.RequireAny("promotion.manage", "voucher.manage"), writeLimit, h.deleteImage)
	admin.DELETE("/promotions/:id/banner", platform.RequireAny("promotion.manage", "voucher.manage"), writeLimit, h.deleteBanner)
}

func (h *AdminHandler) RegisterPublicRoutes(public *gin.RouterGroup) {
	public.GET("/storefront", h.storefront)
}

func (h *AdminHandler) storefront(c *gin.Context) {
	banners, err := h.service.Banners(c.Request.Context())
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, gin.H{"banners": banners})
}

func (h *AdminHandler) list(c *gin.Context) {
	var query AdminListQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	kinds := kindsOf(c)
	if query.Kind != nil {
		wantsVouchers := *query.Kind == "voucher"
		if (wantsVouchers && !kinds.Vouchers) || (!wantsVouchers && !kinds.Promotions) {
			platform.Fail(c, platform.ErrForbidden)
			return
		}
		kinds = Kinds{Promotions: !wantsVouchers, Vouchers: wantsVouchers}
	}
	list, total, err := h.service.List(c.Request.Context(), query, kinds)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.Page(c, list, query.Page, query.PerPage, total)
}

func (h *AdminHandler) create(c *gin.Context) {
	var input AdminInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	if !h.may(c, hasCode(input.Code)) {
		return
	}
	respond(c, http.StatusCreated)(h.service.Create(c.Request.Context(), input))
}

func (h *AdminHandler) get(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if _, ok := h.guard(c, id); !ok {
		return
	}
	respond(c, http.StatusOK)(h.service.Get(c.Request.Context(), id))
}

func (h *AdminHandler) replace(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	existing, ok := h.guard(c, id)
	if !ok {
		return
	}
	var input AdminInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	if hasCode(input.Code) != existing {
		message := "a promotion has no code; vouchers are managed apart"
		if existing {
			message = "a voucher keeps its code"
		}
		platform.Fail(c, platform.InvalidRequest(gin.H{"code": message}))
		return
	}
	respond(c, http.StatusOK)(h.service.Replace(c.Request.Context(), id, input))
}

func (h *AdminHandler) setBanner(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if _, ok := h.guard(c, id); !ok {
		return
	}
	var input BannerInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	respond(c, http.StatusOK)(h.service.SetBanner(c.Request.Context(), id, input))
}

func (h *AdminHandler) setStatus(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if _, ok := h.guard(c, id); !ok {
		return
	}
	var input BannerStatus
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	respond(c, http.StatusOK)(h.service.SetStatus(c.Request.Context(), id, input.Status))
}

func (h *AdminHandler) uploadImage(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if _, ok := h.guard(c, id); !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBannerImageBytes+multipartOverheadBytes)
	file, _, err := c.Request.FormFile("file")
	if err != nil {
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge), strings.Contains(err.Error(), "request body too large"):
			platform.Fail(c, errFileTooLarge)
		case errors.Is(err, http.ErrMissingFile):
			platform.Fail(c, platform.InvalidRequest(gin.H{"file": "required"}))
		default:
			platform.Fail(c, platform.InvalidRequest(gin.H{"body": "invalid multipart form"}))
		}
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxBannerImageBytes+1))
	if err != nil {
		platform.Fail(c, platform.InvalidRequest(gin.H{"file": "could not be read"}))
		return
	}
	respond(c, http.StatusOK)(h.service.UploadBannerImage(c.Request.Context(), id, data))
}

func (h *AdminHandler) deleteImage(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if _, ok := h.guard(c, id); !ok {
		return
	}
	if err := h.service.DeleteBannerImage(c.Request.Context(), id); err != nil {
		platform.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *AdminHandler) deleteBanner(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if _, ok := h.guard(c, id); !ok {
		return
	}
	if err := h.service.DeleteBanner(c.Request.Context(), id); err != nil {
		platform.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func pathID(c *gin.Context) (string, bool) {
	id, ok := platform.ParsePublicID(c.Param("id"))
	if !ok {
		platform.Fail(c, platform.ErrNotFound)
		return "", false
	}
	return id, true
}

func respond(c *gin.Context, status int) func(Admin, error) {
	return func(item Admin, err error) {
		if err != nil {
			platform.Fail(c, err)
			return
		}
		platform.OK(c, status, item)
	}
}

type DeleteInput struct {
	IDs []string `json:"ids" binding:"required,min=1,max=100"`
}

type DeleteResult struct {
	Deleted []string `json:"deleted"`
	Skipped []string `json:"skipped"`
}

func (s *AdminService) DeleteMany(ctx context.Context, ids []string, kinds Kinds) (DeleteResult, error) {
	rows, err := s.db.Query(ctx,
		`DELETE FROM promotions p
		 WHERE p.public_id = ANY($1::uuid[]) AND NOT EXISTS (SELECT 1 FROM bookings b WHERE b.promotion_id = p.id OR b.voucher_id = p.id)
		   AND ((p.code IS NULL AND $2::boolean) OR (p.code IS NOT NULL AND $3::boolean))
		 RETURNING p.public_id::text, (SELECT pb.image_url FROM promotion_banners pb WHERE pb.promotion_id = p.id)`, ids, kinds.Promotions, kinds.Vouchers)
	if err != nil {
		return DeleteResult{}, deleteError(err)
	}
	defer rows.Close()
	gone := map[string]bool{}
	var images []string
	for rows.Next() {
		var id string
		var imageURL *string
		if err := rows.Scan(&id, &imageURL); err != nil {
			return DeleteResult{}, err
		}
		gone[id] = true
		if imageURL != nil {
			images = append(images, *imageURL)
		}
	}
	if err := rows.Err(); err != nil {
		return DeleteResult{}, deleteError(err)
	}
	rows.Close()
	for _, imageURL := range images {
		s.removeStoredObject(ctx, imageURL)
	}
	result := DeleteResult{Deleted: []string{}, Skipped: []string{}}
	for _, id := range ids {
		if gone[id] {
			result.Deleted = append(result.Deleted, id)
		} else {
			result.Skipped = append(result.Skipped, id)
		}
	}
	return result, nil
}

func deleteError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return errPromotionUsed
	}
	return err
}

func (s *AdminService) DeleteOne(ctx context.Context, id string, kinds Kinds) error {
	result, err := s.DeleteMany(ctx, []string{id}, kinds)
	if err != nil {
		return err
	}
	if len(result.Deleted) == 1 {
		return nil
	}
	var exists bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM promotions WHERE public_id = $1)`, id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return platform.ErrNotFound
	}
	return errPromotionUsed
}

func (h *AdminHandler) deleteOne(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if _, ok := h.guard(c, id); !ok {
		return
	}
	if err := h.service.DeleteOne(c.Request.Context(), id, kindsOf(c)); err != nil {
		platform.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *AdminHandler) deleteMany(c *gin.Context) {
	var input DeleteInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(input.IDs))
	for _, raw := range input.IDs {
		id, ok := platform.ParsePublicID(raw)
		if !ok {
			platform.Fail(c, platform.InvalidRequest(gin.H{"ids": "every id must be a promotion id"}))
			return
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	result, err := h.service.DeleteMany(c.Request.Context(), ids, kindsOf(c))
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, result)
}

type Kinds struct {
	Promotions bool
	Vouchers   bool
}

func kindsOf(c *gin.Context) Kinds {
	role := platform.CurrentUser(c).Role
	return Kinds{Promotions: platform.HasPermission(role, "promotion.manage"), Vouchers: platform.HasPermission(role, "voucher.manage")}
}

func hasCode(code *string) bool {
	return code != nil && strings.TrimSpace(*code) != ""
}

func (h *AdminHandler) may(c *gin.Context, voucher bool) bool {
	kinds := kindsOf(c)
	if (voucher && kinds.Vouchers) || (!voucher && kinds.Promotions) {
		return true
	}
	platform.Fail(c, platform.ErrForbidden)
	return false
}

func (h *AdminHandler) guard(c *gin.Context, id string) (bool, bool) {
	voucher, err := h.service.HasCode(c.Request.Context(), id)
	if err != nil {
		platform.Fail(c, err)
		return false, false
	}
	return voucher, h.may(c, voucher)
}

func (s *AdminService) HasCode(ctx context.Context, id string) (bool, error) {
	var voucher bool
	err := s.db.QueryRow(ctx, `SELECT code IS NOT NULL FROM promotions WHERE public_id = $1`, id).Scan(&voucher)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, platform.ErrNotFound
	}
	return voucher, err
}

type CarSearch struct {
	Query *string `form:"q" binding:"omitempty,max=100"`
}

func (s *AdminService) SearchCars(ctx context.Context, query *string) ([]CarRef, error) {
	rows, err := s.db.Query(ctx,
		`SELECT c.public_id::text, c.brand || ' ' || c.model || ' ' || c.year, c.plate_number
		 FROM cars c
		 WHERE c.status = 'active' AND ($1::text IS NULL OR c.brand || ' ' || c.model || ' ' || c.plate_number ILIKE '%' || $1 || '%')
		 ORDER BY c.brand, c.model, c.year LIMIT 30`, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []CarRef{}
	for rows.Next() {
		var car CarRef
		if err := rows.Scan(&car.ID, &car.Name, &car.PlateNumber); err != nil {
			return nil, err
		}
		list = append(list, car)
	}
	return list, rows.Err()
}

func (h *AdminHandler) cars(c *gin.Context) {
	var query CarSearch
	if err := c.ShouldBindQuery(&query); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	if query.Query != nil && strings.TrimSpace(*query.Query) == "" {
		query.Query = nil
	}
	list, err := h.service.SearchCars(c.Request.Context(), query.Query)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, list)
}
