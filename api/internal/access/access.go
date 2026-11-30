package access

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-rent/api/internal/platform"
)

var roleNames = map[string]string{"admin": "Admin", "management": "Management", "superadmin": "Superadmin"}

type Role struct {
	Role        string   `json:"role"`
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
}

type Matrix struct {
	Permissions []platform.PermissionInfo `json:"permissions"`
	Roles       []Role                    `json:"roles"`
}

type ReplaceInput struct {
	Permissions []string `json:"permissions" binding:"required"`
}

type Service struct {
	db *pgxpool.Pool
}

func NewService(db *pgxpool.Pool) *Service {
	return &Service{db: db}
}

func (s *Service) Load(ctx context.Context) error {
	granted, err := s.granted(ctx)
	if err != nil {
		return err
	}
	for _, role := range platform.EditableRoles {
		platform.SetRolePermissions(role, granted[role])
	}
	return nil
}

func (s *Service) granted(ctx context.Context) (map[string][]string, error) {
	rows, err := s.db.Query(ctx, `SELECT role, permission FROM role_permissions ORDER BY role, permission`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	granted := map[string][]string{}
	for rows.Next() {
		var role, permission string
		if err := rows.Scan(&role, &permission); err != nil {
			return nil, err
		}
		granted[role] = append(granted[role], permission)
	}
	return granted, rows.Err()
}

func (s *Service) Matrix(ctx context.Context) (Matrix, error) {
	granted, err := s.granted(ctx)
	if err != nil {
		return Matrix{}, err
	}
	matrix := Matrix{Permissions: platform.StaffPermissions}
	for _, role := range platform.EditableRoles {
		permissions := granted[role]
		if permissions == nil {
			permissions = []string{}
		}
		matrix.Roles = append(matrix.Roles, Role{Role: role, Name: roleNames[role], Permissions: permissions})
	}
	return matrix, nil
}

func (s *Service) Replace(ctx context.Context, actorID int64, role string, permissions []string) (Role, error) {
	if !slices.Contains(platform.EditableRoles, role) {
		return Role{}, platform.ErrNotFound
	}
	allowed := map[string]bool{}
	for _, key := range platform.StaffPermissionKeys() {
		allowed[key] = key != platform.LockedPermission
	}
	unique := []string{}
	for _, key := range permissions {
		if !allowed[key] {
			return Role{}, platform.InvalidRequest(gin.H{"permissions": "unknown or not grantable: " + key})
		}
		if !slices.Contains(unique, key) {
			unique = append(unique, key)
		}
	}
	if role == "superadmin" {
		unique = append(unique, platform.LockedPermission)
	}
	slices.Sort(unique)
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return Role{}, err
	}
	defer tx.Rollback(ctx)
	before, err := permissionsOf(ctx, tx, role)
	if err != nil {
		return Role{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM role_permissions WHERE role = $1`, role); err != nil {
		return Role{}, err
	}
	for _, key := range unique {
		if _, err := tx.Exec(ctx, `INSERT INTO role_permissions (role, permission) VALUES ($1, $2)`, role, key); err != nil {
			return Role{}, err
		}
	}
	detail, _ := json.Marshal(gin.H{
		"added":   difference(unique, before),
		"removed": difference(before, unique),
	})
	if _, err := tx.Exec(ctx, `INSERT INTO access_audit (kind, target, detail, changed_by) VALUES ('permissions', $1, $2, $3)`, role, detail, actorID); err != nil {
		return Role{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Role{}, err
	}
	platform.SetRolePermissions(role, unique)
	return Role{Role: role, Name: roleNames[role], Permissions: unique}, nil
}

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) RegisterRoutes(authed *gin.RouterGroup, writeLimit gin.HandlerFunc) {
	admin := authed.Group("/admin")
	admin.GET("/permissions", platform.Require(platform.LockedPermission), h.matrix)
	admin.GET("/access-log", platform.Require(platform.LockedPermission), h.log)
	admin.PUT("/permissions/:role", platform.Require(platform.LockedPermission), writeLimit, h.replace)
}

func (h *Handler) matrix(c *gin.Context) {
	matrix, err := h.service.Matrix(c.Request.Context())
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, matrix)
}

func (h *Handler) replace(c *gin.Context) {
	var input ReplaceInput
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	role, err := h.service.Replace(c.Request.Context(), platform.CurrentUser(c).ID, c.Param("role"), input.Permissions)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, role)
}

type LogEntry struct {
	Kind      string          `json:"kind"`
	Target    string          `json:"target"`
	Detail    json.RawMessage `json:"detail"`
	ChangedBy string          `json:"changed_by"`
	ChangedAt time.Time       `json:"changed_at"`
}

func permissionsOf(ctx context.Context, tx pgx.Tx, role string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT permission FROM role_permissions WHERE role = $1`, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

func difference(from, other []string) []string {
	result := []string{}
	for _, key := range from {
		if !slices.Contains(other, key) {
			result = append(result, key)
		}
	}
	slices.Sort(result)
	return result
}

func (s *Service) Log(ctx context.Context) ([]LogEntry, error) {
	rows, err := s.db.Query(ctx,
		`SELECT a.kind, a.target, a.detail, COALESCE(u.full_name, 'Deleted user'), a.changed_at
		 FROM access_audit a LEFT JOIN users u ON u.id = a.changed_by
		 ORDER BY a.changed_at DESC, a.id DESC LIMIT 50`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []LogEntry{}
	for rows.Next() {
		var entry LogEntry
		if err := rows.Scan(&entry.Kind, &entry.Target, &entry.Detail, &entry.ChangedBy, &entry.ChangedAt); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func (h *Handler) log(c *gin.Context) {
	entries, err := h.service.Log(c.Request.Context())
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, entries)
}
