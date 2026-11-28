package platform

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

const userContextKey = "auth_user"

type AuthUser struct {
	ID   int64
	Role string
}

func Auth(secret string) gin.HandlerFunc {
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
		userID, err := strconv.ParseInt(claims.Subject, 10, 64)
		if err != nil {
			Fail(c, ErrUnauthorized)
			return
		}
		c.Set(userContextKey, AuthUser{ID: userID, Role: claims.Role})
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
