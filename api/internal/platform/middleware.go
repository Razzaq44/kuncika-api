package platform

import (
	"context"
	"errors"
	"strings"

	"github.com/gin-gonic/gin"
)

const userContextKey = "auth_user"

var ErrUserNotFound = errors.New("user not found")

type AuthUser struct {
	ID       int64
	PublicID string
	Role     string
}

type UserResolver func(ctx context.Context, publicID string) (id int64, role string, err error)

func Auth(secret string, resolve UserResolver) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, found := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !found {
			Fail(c, ErrUnauthorized)
			return
		}
		claims, err := ParseAccessToken(secret, token)
		if err != nil {
			Fail(c, ErrUnauthorized)
			return
		}
		publicID, ok := ParsePublicID(claims.Subject)
		if !ok {
			Fail(c, ErrUnauthorized)
			return
		}
		id, role, err := resolve(c.Request.Context(), publicID)
		if errors.Is(err, ErrUserNotFound) {
			Fail(c, ErrUnauthorized)
			return
		}
		if err != nil {
			Fail(c, err)
			return
		}
		c.Set(userContextKey, AuthUser{ID: id, PublicID: publicID, Role: role})
		c.Next()
	}
}

func Require(permission string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !HasPermission(CurrentUser(c).Role, permission) {
			Fail(c, ErrForbidden)
			return
		}
		c.Next()
	}
}

func CurrentUser(c *gin.Context) AuthUser {
	user, _ := c.Get(userContextKey)
	authUser, _ := user.(AuthUser)
	return authUser
}

func RequireAny(permissions ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		role := CurrentUser(c).Role
		for _, permission := range permissions {
			if HasPermission(role, permission) {
				c.Next()
				return
			}
		}
		Fail(c, ErrForbidden)
	}
}
