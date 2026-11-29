// Package config loads runtime configuration from the environment.
// Secrets are never embedded in source; production startup fails without them.
package config

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Env                string
	HTTPAddr           string
	PublicURL          string
	DatabaseDSN        string
	DBMaxOpen          int
	DBMaxIdle          int
	JWTSecret          []byte
	JWTIssuer          string
	AccessTTL          time.Duration
	RefreshTTL         time.Duration
	ExtTokenTTL        time.Duration
	CORSOrigins        []string
	RateRPS            float64
	RateBurst          int
	LoginPerMin        int
	WorkerCount        int
	TenantConc         int
	StorageDir         string
	FetchTimeout       time.Duration
	FetchMaxByte       int64
	FetchMaxRedir      int
	ServeWeb           bool
	WebDir             string
	TrustedProxy       bool
	MaxUploadMB        int
	LogLevel           string
	EncryptionKey      []byte
	AutoMigrate        bool
	RunWorkerInAPI     bool
	ShowDevCredentials bool
	// Payment gateway configuration. Adapters remain disabled when credentials
	// are absent; no gateway secret is ever shipped in source.
	PaymentProviders      map[string]string
	PlatformAdminEmail    string
	PlatformAdminPassword string
	PlatformTenantName    string
	SMTPHost              string
	SMTPPort              int
	SMTPUser              string
	SMTPPass              string
	SMTPFrom              string
	SMTPFromName          string
	MetricsToken          string
	// Legal pages are configured at runtime so a buyer does not edit the
	// dashboard source to replace placeholders.
	LegalEntityName    string
	LegalEntityAddress string
	LegalContactEmail  string
	LegalJurisdiction  string
	LegalRetentionDays int
	// Extension distribution. The ZIP is built by `npm run package` in
	// extension/; the store URL stays empty until the listing is published.
	ExtensionZipPath string
	ExtensionRepoURL string
	ChromeStoreURL   string
}

// Load builds a configuration from environment variables, applying safe defaults
// for development and refusing to start in production without real secrets.
func Load() (*Config, error) {
	c := &Config{
		Env:                env("APP_ENV", "development"),
		HTTPAddr:           env("HTTP_ADDR", ":8080"),
		PublicURL:          env("PUBLIC_URL", "http://localhost:8080"),
		DatabaseDSN:        env("DATABASE_DSN", "root@tcp(127.0.0.1:3306)/universal_scraper?parseTime=true&loc=UTC&charset=utf8mb4&multiStatements=false&timeout=10s"),
		DBMaxOpen:          envInt("DB_MAX_OPEN", 25),
		DBMaxIdle:          envInt("DB_MAX_IDLE", 10),
		JWTIssuer:          env("JWT_ISSUER", "universal-scraper"),
		AccessTTL:          envDur("ACCESS_TTL", 20*time.Minute),
		RefreshTTL:         envDur("REFRESH_TTL", 30*24*time.Hour),
		ExtTokenTTL:        envDur("EXTENSION_TOKEN_TTL", 90*24*time.Hour),
		RateRPS:            envFloat("RATE_LIMIT_RPS", 20),
		RateBurst:          envInt("RATE_LIMIT_BURST", 60),
		LoginPerMin:        envInt("LOGIN_RATE_PER_MIN", 10),
		WorkerCount:        envInt("WORKER_COUNT", 4),
		TenantConc:         envInt("TENANT_CONCURRENCY", 4),
		StorageDir:         env("STORAGE_DIR", "./storage"),
		FetchTimeout:       envDur("FETCH_TIMEOUT", 20*time.Second),
		FetchMaxByte:       int64(envInt("FETCH_MAX_BYTES", 8<<20)),
		FetchMaxRedir:      envInt("FETCH_MAX_REDIRECTS", 5),
		ServeWeb:           envBool("SERVE_WEB", true),
		WebDir:             env("WEB_DIR", "../web/dist"),
		TrustedProxy:       envBool("TRUST_PROXY_HEADERS", false),
		MaxUploadMB:        envInt("MAX_UPLOAD_MB", 10),
		LogLevel:           env("LOG_LEVEL", "info"),
		AutoMigrate:        envBool("AUTO_MIGRATE", true),
		RunWorkerInAPI:     envBool("RUN_WORKER_IN_API", env("APP_ENV", "development") != "production"),
		ShowDevCredentials: envBool("SHOW_DEV_CREDENTIALS", env("APP_ENV", "development") != "production"),
		PaymentProviders: map[string]string{
			"midtrans_server_key":    env("MIDTRANS_SERVER_KEY", ""),
			"midtrans_client_key":    env("MIDTRANS_CLIENT_KEY", ""),
			"midtrans_is_production": env("MIDTRANS_IS_PRODUCTION", "false"),
			"xendit_callback_token":  env("XENDIT_CALLBACK_TOKEN", ""),
			"xendit_api_key":         env("XENDIT_API_KEY", ""),
			"hmac_webhook_secret":    env("PAYMENT_WEBHOOK_SECRET", ""),
		},
		PlatformAdminEmail:    env("PLATFORM_ADMIN_EMAIL", ""),
		PlatformAdminPassword: os.Getenv("PLATFORM_ADMIN_PASSWORD"),
		PlatformTenantName:    env("PLATFORM_TENANT_NAME", "Universal Scraper Platform"),
		SMTPHost:              env("SMTP_HOST", ""),
		SMTPPort:              envInt("SMTP_PORT", 587),
		SMTPUser:              env("SMTP_USER", ""),
		SMTPPass:              os.Getenv("SMTP_PASSWORD"),
		SMTPFrom:              env("SMTP_FROM", ""),
		SMTPFromName:          env("SMTP_FROM_NAME", "Universal Scraper"),
		MetricsToken:          env("METRICS_TOKEN", ""),
		LegalEntityName:       env("LEGAL_ENTITY_NAME", ""),
		LegalEntityAddress:    env("LEGAL_ENTITY_ADDRESS", ""),
		LegalContactEmail:     env("LEGAL_CONTACT_EMAIL", ""),
		LegalJurisdiction:     env("LEGAL_JURISDICTION", "Indonesia"),
		LegalRetentionDays:    envInt("LEGAL_RETENTION_DAYS", 30),
		ExtensionZipPath:      env("EXTENSION_ZIP_PATH", "../extension/universal-scraper-1.0.0.zip"),
		ExtensionRepoURL:      env("EXTENSION_REPO_URL", "https://github.com/linducip2208/kromeku"),
		ChromeStoreURL:        env("CHROME_STORE_URL", ""),
		EncryptionKey:         []byte(os.Getenv("ENCRYPTION_KEY")),
	}
	c.CORSOrigins = splitList(env("CORS_ORIGINS", "http://localhost:5173,http://127.0.0.1:5173,http://localhost:8080"))
	c.JWTSecret = []byte(strings.TrimSpace(os.Getenv("JWT_SECRET")))

	if c.MaxUploadMB <= 0 || c.MaxUploadMB > 100 {
		return nil, fmt.Errorf("MAX_UPLOAD_MB must be between 1 and 100")
	}
	if c.WorkerCount <= 0 {
		c.WorkerCount = 4
	}
	if c.TenantConc <= 0 {
		c.TenantConc = 4
	}
	if c.Env == "production" {
		// Credentials are never advertised by a production API, regardless of
		// an accidental environment flag.
		c.ShowDevCredentials = false
		if len(c.JWTSecret) < 32 {
			return nil, fmt.Errorf("JWT_SECRET must be set to at least 32 bytes in production")
		}
		if !strings.HasPrefix(c.PublicURL, "https://") {
			return nil, fmt.Errorf("PUBLIC_URL must use https in production")
		}
		if c.ServeWeb && !c.TrustedProxy && containsAny(c.CORSOrigins, "*") {
			return nil, fmt.Errorf("refusing wildcard CORS in production")
		}
		if c.PlatformAdminEmail != "" && len(c.PlatformAdminPassword) < 12 {
			return nil, fmt.Errorf("PLATFORM_ADMIN_PASSWORD must be at least 12 characters when bootstrapping")
		}
	} else if len(c.JWTSecret) == 0 {
		// Ephemeral development secret: tokens are invalidated on restart, which is
		// intentional. Never used in production (guarded above).
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			return nil, err
		}
		c.JWTSecret = []byte(hex.EncodeToString(buf))
	}
	if len(c.EncryptionKey) == 0 {
		sum := sha256.Sum256(append([]byte("universal-scraper:enc:"), c.JWTSecret...))
		c.EncryptionKey = sum[:]
	}
	return c, nil
}

func (c *Config) IsProd() bool { return c.Env == "production" }

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	}
	return def
}

func envFloat(k string, def float64) float64 {
	if v := os.Getenv(k); v != "" {
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			return f
		}
	}
	return def
}

func envBool(k string, def bool) bool {
	if v := os.Getenv(k); v != "" {
		if b, err := strconv.ParseBool(strings.TrimSpace(v)); err == nil {
			return b
		}
	}
	return def
}

func envDur(k string, def time.Duration) time.Duration {
	if v := os.Getenv(k); v != "" {
		if d, err := time.ParseDuration(strings.TrimSpace(v)); err == nil {
			return d
		}
	}
	return def
}

func splitList(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func containsAny(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}
