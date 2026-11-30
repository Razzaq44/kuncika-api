package access

import (
	"context"
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-rent/api/internal/platform"
)

var roleNames = map[string]string{"admin": "Admin", "management": "Management", "superadmin": "Superadmin"}

type Role struct {
	Role        string   `json:"role"`
	Name        string   `json:"name"`
	Locked      bool     `json:"locked"`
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
	matrix.Roles = append(matrix.Roles, Role{Role: "superadmin", Name: roleNames["superadmin"], Locked: true, Permissions: platform.StaffPermissionKeys()})
	return matrix, nil
}

func (s *Service) Replace(ctx context.Context, role string, permissions []string) (Role, error) {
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
	slices.Sort(unique)
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return Role{}, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM role_permissions WHERE role = $1`, role); err != nil {
		return Role{}, err
	}
	for _, key := range unique {
		if _, err := tx.Exec(ctx, `INSERT INTO role_permissions (role, permission) VALUES ($1, $2)`, role, key); err != nil {
			return Role{}, err
		}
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
	role, err := h.service.Replace(c.Request.Context(), c.Param("role"), input.Permissions)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, role)
}
