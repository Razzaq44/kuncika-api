package platform

import (
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestValidateJWTSecret(t *testing.T) {
	good := []string{
		strings.Repeat("a", 32),
		"k7Qm2xV9pLr4Zt8WcB1nHs6YdF3gJe0U",
		strings.Repeat("x", 200),
	}
	for _, secret := range good {
		if err := ValidateJWTSecret(secret); err != nil {
			t.Errorf("%q must be accepted: %v", secret, err)
		}
	}
	bad := map[string]string{
		"empty":                   "",
		"one character short":     strings.Repeat("a", 31),
		"short":                   "abc123",
		"the example placeholder": "replace-with-a-long-random-string",
		"placeholder in capitals": "REPLACE-WITH-A-LONG-RANDOM-STRING",
		"the old placeholder":     "ganti-dengan-string-acak-panjang",
	}
	for name, secret := range bad {
		if err := ValidateJWTSecret(secret); err == nil {
			t.Errorf("%s must be rejected", name)
		}
	}
}

func TestApplyGinMode(t *testing.T) {
	previous := gin.Mode()
	defer gin.SetMode(previous)

	cases := []struct {
		requested string
		want      string
	}{
		{"", gin.ReleaseMode},
		{"release", gin.ReleaseMode},
		{"debug", gin.DebugMode},
		{"test", gin.TestMode},
		{"production", gin.ReleaseMode},
		{"DEBUG", gin.ReleaseMode},
		{"nonsense", gin.ReleaseMode},
	}
	for _, tc := range cases {
		gin.SetMode(gin.DebugMode)
		ApplyGinMode(tc.requested)
		if gin.Mode() != tc.want {
			t.Errorf("ApplyGinMode(%q) left mode %q, want %q", tc.requested, gin.Mode(), tc.want)
		}
	}
}

func TestDefaultModeIsReleaseNotDebug(t *testing.T) {
	previous := gin.Mode()
	defer gin.SetMode(previous)
	gin.SetMode(gin.DebugMode)
	ApplyGinMode("")
	if gin.Mode() != gin.ReleaseMode {
		t.Fatal("production must not run with gin's debug mode unless asked for")
	}
}
