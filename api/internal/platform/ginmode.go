package platform

import (
	"log"

	"github.com/gin-gonic/gin"
)

func ApplyGinMode(requested string) {
	switch requested {
	case "":
		gin.SetMode(gin.ReleaseMode)
	case gin.DebugMode, gin.ReleaseMode, gin.TestMode:
		gin.SetMode(requested)
	default:
		log.Printf("unknown GIN_MODE %q, using release mode", requested)
		gin.SetMode(gin.ReleaseMode)
	}
}
