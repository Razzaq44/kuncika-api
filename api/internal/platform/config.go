package platform

import (
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Port        string
	DatabaseURL string
	JWTSecret   string
	AccessTTL   time.Duration
	RefreshTTL  time.Duration
	BcryptCost  int

	MidtransServerKey    string
	MidtransSignatureKey string
	MidtransBaseURL      string
	MidtransAPIURL       string

	SupabaseURL           string
	SupabaseServiceKey    string
	SupabaseBucket        string
	SupabasePrivateBucket string
	PrivateStorageDir     string

	CORSAllowedOrigins []string
	TrustedProxies     []string

	ReadTimeout  time.Duration
	WriteTimeout time.Duration

	AppURL       string
	SMTPHost     string
	SMTPPort     int
	SMTPUser     string
	SMTPPassword string
	SMTPFrom     string

	LoginFailuresAllowed int

	RateLimitAuthPerMinute  int
	RateLimitWritePerMinute int
}

func LoadConfig() Config {
	return Config{
		Port:        getEnv("PORT", "8080"),
		DatabaseURL: mustEnv("DATABASE_URL"),
		JWTSecret:   mustValidSecret(mustEnv("JWT_SECRET")),
		AccessTTL:   15 * time.Minute,
		RefreshTTL:  7 * 24 * time.Hour,

		MidtransServerKey:    getEnv("MIDTRANS_SERVER_KEY", ""),
		MidtransSignatureKey: getEnv("MIDTRANS_SIGNATURE_KEY", ""),
		MidtransBaseURL:      getEnv("MIDTRANS_BASE_URL", "https://app.sandbox.midtrans.com"),
		MidtransAPIURL:       getEnv("MIDTRANS_API_URL", "https://api.sandbox.midtrans.com"),

		SupabaseURL:           getEnv("SUPABASE_URL", ""),
		SupabaseServiceKey:    getEnv("SUPABASE_SERVICE_KEY", ""),
		SupabaseBucket:        getEnv("SUPABASE_BUCKET", "car-photos"),
		SupabasePrivateBucket: getEnv("SUPABASE_PRIVATE_BUCKET", "driver-documents"),
		PrivateStorageDir:     getEnv("PRIVATE_STORAGE_DIR", ""),

		CORSAllowedOrigins: splitList(getEnv("CORS_ALLOWED_ORIGINS", "")),
		TrustedProxies:     splitList(getEnv("TRUSTED_PROXIES", "")),

		ReadTimeout:  time.Duration(getEnvInt("HTTP_READ_TIMEOUT_SECONDS", 30)) * time.Second,
		WriteTimeout: time.Duration(getEnvInt("HTTP_WRITE_TIMEOUT_SECONDS", 90)) * time.Second,

		AppURL:       getEnv("APP_URL", "http://localhost:3000"),
		SMTPHost:     getEnv("SMTP_HOST", ""),
		SMTPPort:     getEnvInt("SMTP_PORT", 587),
		SMTPUser:     getEnv("SMTP_USER", ""),
		SMTPPassword: getEnv("SMTP_PASSWORD", ""),
		SMTPFrom:     getEnv("SMTP_FROM", ""),

		LoginFailuresAllowed: getEnvInt("LOGIN_FAILURES_ALLOWED", 5),

		RateLimitAuthPerMinute:  getEnvInt("RATE_LIMIT_AUTH_PER_MINUTE", 10),
		RateLimitWritePerMinute: getEnvInt("RATE_LIMIT_WRITE_PER_MINUTE", 30),
	}
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		log.Fatalf("environment variable %s must be an integer: %v", key, err)
	}
	return parsed
}

func mustEnv(key string) string {
	value := os.Getenv(key)
	if value == "" {
		log.Fatalf("environment variable %s is required", key)
	}
	return value
}

func splitList(value string) []string {
	items := []string{}
	for _, item := range strings.Split(value, ",") {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			items = append(items, trimmed)
		}
	}
	return items
}

const MinJWTSecretLength = 32

var knownPlaceholderSecrets = []string{"replace-with-a-long-random-string", "changeme", "secret", "ganti-dengan-string-acak-panjang"}

func ValidateJWTSecret(secret string) error {
	if len(secret) < MinJWTSecretLength {
		return fmt.Errorf("JWT_SECRET must be at least %d characters, got %d", MinJWTSecretLength, len(secret))
	}
	for _, placeholder := range knownPlaceholderSecrets {
		if strings.EqualFold(secret, placeholder) {
			return fmt.Errorf("JWT_SECRET is still the placeholder %q", placeholder)
		}
	}
	return nil
}

func mustValidSecret(secret string) string {
	if err := ValidateJWTSecret(secret); err != nil {
		log.Fatal(err)
	}
	return secret
}
