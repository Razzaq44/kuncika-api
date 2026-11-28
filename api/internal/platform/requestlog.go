package platform

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"regexp"
	"runtime/debug"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	requestIDHeader = "X-Request-ID"
	requestIDKey    = "request_id"
)

var acceptableRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{8,64}$`)

func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader(requestIDHeader)
		if !acceptableRequestID.MatchString(id) {
			raw := make([]byte, 8)
			_, _ = rand.Read(raw)
			id = hex.EncodeToString(raw)
		}
		c.Set(requestIDKey, id)
		c.Header(requestIDHeader, id)
		c.Next()
	}
}

func RequestIDOf(c *gin.Context) string {
	return c.GetString(requestIDKey)
}

func RequestLogger(out io.Writer) gin.HandlerFunc {
	return func(c *gin.Context) {
		started := time.Now()
		c.Next()
		fmt.Fprintf(out, "%s %s %s %d %s ip=%s user=%d id=%s\n",
			started.Format(time.RFC3339), c.Request.Method, c.Request.URL.Path, c.Writer.Status(),
			time.Since(started).Round(time.Microsecond), c.ClientIP(), CurrentUser(c).ID, RequestIDOf(c))
	}
}

func Recovery(out io.Writer) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			recovered := recover()
			if recovered == nil {
				return
			}
			fmt.Fprintf(out, "panic [%s] %s %s: %v\n%s", RequestIDOf(c), c.Request.Method, c.Request.URL.Path, recovered, debug.Stack())
			if c.Writer.Written() {
				c.Abort()
				return
			}
			Fail(c, ErrInternal)
		}()
		c.Next()
	}
}
