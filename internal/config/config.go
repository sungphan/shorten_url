package config

import (
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

func publicOriginHost(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Path != "" || strings.ContainsAny(raw, "?#") || strings.HasSuffix(u.Host, ":") {
		return "", fmt.Errorf("PUBLIC_BASE_URL must be an origin like https://example.com")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return "", fmt.Errorf("invalid PUBLIC_BASE_URL port")
		}
	}
	return u.Hostname(), nil
}

type Config struct {
	// PostgresDSN is the connection string the app uses at runtime. On Supabase this
	// is normally the pooler URL (session mode :5432 or transaction mode :6543).
	PostgresDSN string
	// MigrationDSN is used only for schema migrations. On Supabase use the direct
	// connection or the session pooler; defaults to PostgresDSN.
	MigrationDSN string
	// DBMaxOpenConns caps the pool; keep it small on Supabase's shared pooler.
	DBMaxOpenConns int
	// DBSlowQuery is the duration above which a query is logged as slow.
	DBSlowQuery time.Duration
	// DBAutoMigrate runs the schema migration on startup (default true).
	DBAutoMigrate bool
	PORT          string
	JWTSecret     string
	// RedisURL (redis:// or rediss://) takes precedence over RedisHost/User/Pass/TLS.
	RedisURL  string
	RedisHost string
	RedisUser string
	RedisPass string
	RedisTLS  bool
	Email     EmailConfig

	// AllowedOrigins is the CORS allow list. Empty disables CORS (same-origin only).
	AllowedOrigins []string
	// TrustedProxies is the list of proxy IPs/CIDRs whose X-Forwarded-For is trusted.
	// Empty means no proxy is trusted.
	TrustedProxies []string
	// ClientIPHeader names a header set by the hosting platform's edge that
	// holds the client IP and cannot be forged by callers, e.g. CF-Connecting-IP
	// on Render. Empty means X-Forwarded-For from TrustedProxies, or the peer.
	ClientIPHeader string
	// FirebaseCredentials is a service account key (JSON) for hosts outside
	// Google Cloud. Empty means Application Default Credentials.
	FirebaseCredentials []byte
	// BlockedHosts are destination hosts that may not be shortened (e.g. our own domains).
	BlockedHosts []string
	// PublicBaseURL is the origin short links are built on, e.g. "https://example.com".
	// Empty means the Host of the incoming request, which is wrong behind a proxy
	// that rewrites Host.
	PublicBaseURL string
	// Firebase web configuration is public; all three enable Google sign-in.
	FirebaseProjectID  string
	FirebaseAPIKey     string
	FirebaseAuthDomain string
	// StaticDir is the frontend build (vite build output) served on the same origin.
	// Empty means API only.
	StaticDir string
}

type EmailConfig struct {
	SenderEmail   string
	SMTPHost      string
	SMTPUser      string
	SMTPPass      string
	SMTPPort      int
	BaseVerifyURL string
}

// NewConfig gets environment variable with fallback, fatal if required and missing.
func NewConfig(key string, fallback string) string {
	if value, ok := os.LookupEnv(key); ok && (fallback != "" || strings.TrimSpace(value) != "") {
		return value
	}
	if fallback != "" {
		// Never log the value: it may be a secret.
		log.Printf("Using fallback for %s", key)
		return fallback
	}
	log.Fatalf("Required environment variable %s is missing", key)
	return ""
}

// GetConfigOptional gets environment variable with fallback, returns empty string if missing.
func GetConfigOptional(key string, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}

func getEnvAsInt(name string, defaultVal int) int {
	valueStr := os.Getenv(name)
	if value, err := strconv.Atoi(valueStr); err == nil {
		return value
	}
	return defaultVal
}

func getEnvAsList(name string, fallback string) []string {
	raw := GetConfigOptional(name, fallback)
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// MigrationDSNFromEnv reads only the database configuration for the migrate command.
func MigrationDSNFromEnv() string {
	_ = godotenv.Load(".env")
	if dsn := strings.TrimSpace(GetConfigOptional("DIRECT_URL", "")); dsn != "" {
		return dsn
	}
	if dsn := strings.TrimSpace(GetConfigOptional("DATABASE_URL", "")); dsn != "" {
		return dsn
	}
	return NewConfig("POSTGRES_DB", "")
}

func NewConfigFromEnv() *Config {
	if err := godotenv.Load(".env"); err != nil {
		log.Println("No .env file loaded, using process environment")
	}

	// REDIS_URL (e.g. Render Key Value's connection string) or REDIS_HOST.
	redisURL := strings.TrimSpace(GetConfigOptional("REDIS_URL", ""))
	redisHost := ""
	if redisURL == "" {
		redisHost = NewConfig("REDIS_HOST", "")
	}

	// DATABASE_URL is the Supabase convention; POSTGRES_DB is kept for old .env files.
	dsn := GetConfigOptional("DATABASE_URL", "")
	if dsn == "" {
		dsn = NewConfig("POSTGRES_DB", "")
	}

	publicBaseURL := strings.TrimSuffix(strings.TrimSpace(GetConfigOptional("PUBLIC_BASE_URL", "")), "/")
	blockedHosts := getEnvAsList("BLOCKED_HOSTS", "")
	if renderHost := strings.TrimSpace(GetConfigOptional("RENDER_EXTERNAL_HOSTNAME", "")); renderHost != "" {
		blockedHosts = append(blockedHosts, renderHost)
	}
	if publicBaseURL != "" {
		host, err := publicOriginHost(publicBaseURL)
		if err != nil {
			log.Fatal(err)
		}
		// Never allow shortening links that point back at ourselves.
		blockedHosts = append(blockedHosts, host)
	}

	return &Config{
		// Required variables
		PostgresDSN:    dsn,
		MigrationDSN:   GetConfigOptional("DIRECT_URL", dsn),
		DBMaxOpenConns: getEnvAsInt("DB_MAX_OPEN_CONNS", 10),
		DBSlowQuery:    time.Duration(getEnvAsInt("DB_SLOW_QUERY_MS", 1000)) * time.Millisecond,
		DBAutoMigrate:  !strings.EqualFold(strings.TrimSpace(GetConfigOptional("DB_AUTO_MIGRATE", "true")), "false"),
		PORT:           NewConfig("PORT", "8080"),
		JWTSecret:      NewConfig("JWT_SECRET", ""),

		// Redis - credentials are optional (can be empty for local Redis)
		RedisURL:  redisURL,
		RedisHost: redisHost,
		RedisUser: GetConfigOptional("REDIS_USER", ""),
		RedisPass: GetConfigOptional("REDIS_PASSWORD", ""),
		RedisTLS:  strings.EqualFold(strings.TrimSpace(GetConfigOptional("REDIS_TLS", "false")), "true"),

		Email: EmailConfig{
			SenderEmail:   GetConfigOptional("SENDER_EMAIL", ""),
			SMTPHost:      GetConfigOptional("SMTP_HOST", ""),
			SMTPUser:      GetConfigOptional("SMTP_USER", ""),
			SMTPPass:      GetConfigOptional("SMTP_PASS", ""),
			SMTPPort:      getEnvAsInt("SMTP_PORT", 587),
			BaseVerifyURL: GetConfigOptional("BASE_VERIFY_URL", ""),
		},

		AllowedOrigins:      getEnvAsList("CORS_ALLOWED_ORIGINS", ""),
		TrustedProxies:      getEnvAsList("TRUSTED_PROXIES", ""),
		ClientIPHeader:      strings.TrimSpace(GetConfigOptional("CLIENT_IP_HEADER", "")),
		FirebaseCredentials: firebaseCredentials(GetConfigOptional("FIREBASE_SERVICE_ACCOUNT_JSON", "")),
		BlockedHosts:        blockedHosts,
		PublicBaseURL:       publicBaseURL,
		StaticDir:           GetConfigOptional("STATIC_DIR", ""),
		FirebaseProjectID:   strings.TrimSpace(GetConfigOptional("FIREBASE_PROJECT_ID", "")),
		FirebaseAPIKey:      strings.TrimSpace(GetConfigOptional("FIREBASE_API_KEY", "")),
		FirebaseAuthDomain:  strings.TrimSpace(GetConfigOptional("FIREBASE_AUTH_DOMAIN", "")),
	}
}

// firebaseCredentials checks that raw is a service account key and returns it.
// A bad value stops startup: Google sign-in would otherwise fail on every request.
func firebaseCredentials(raw string) []byte {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var key struct {
		Type        string `json:"type"`
		ClientEmail string `json:"client_email"`
		PrivateKey  string `json:"private_key"`
	}
	if err := json.Unmarshal([]byte(raw), &key); err != nil {
		log.Fatal("FIREBASE_SERVICE_ACCOUNT_JSON is not valid JSON")
	}
	if key.Type != "service_account" || key.ClientEmail == "" || key.PrivateKey == "" {
		log.Fatal(`FIREBASE_SERVICE_ACCOUNT_JSON must be a service account key ("type": "service_account")`)
	}
	return []byte(raw)
}
