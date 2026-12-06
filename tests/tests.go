package tests

import (
	"net/url"
	"os"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"app/bootstrap"
)

const sqliteMemoryURL = "sqlite::memory:"

func isLocalPostgresHost(host string) bool {
	if host == "" || strings.Contains(host, ",") {
		return false
	}
	if strings.HasPrefix(host, "/") {
		return true
	}
	switch strings.ToLower(host) {
	case "127.0.0.1", "localhost":
		return true
	default:
		return false
	}
}

// ResolveDatabaseURL returns raw when it is a PostgreSQL URL targeting only
// 127.0.0.1, localhost, or a Unix socket; any remote host, invalid URL, or
// non-PostgreSQL DSN falls back to sqlite::memory:.
func ResolveDatabaseURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return sqliteMemoryURL
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return sqliteMemoryURL
	}

	switch strings.ToLower(u.Scheme) {
	case "postgres", "postgresql":
	default:
		return sqliteMemoryURL
	}

	query := u.Query()
	for _, addr := range query["hostaddr"] {
		if addr != "127.0.0.1" {
			return sqliteMemoryURL
		}
	}

	queryHosts := query["host"]
	if len(queryHosts) > 0 {
		for _, qh := range queryHosts {
			if !isLocalPostgresHost(qh) {
				return sqliteMemoryURL
			}
		}
		if host := u.Hostname(); host != "" && !isLocalPostgresHost(host) {
			return sqliteMemoryURL
		}
		return trimmed
	}

	if !isLocalPostgresHost(u.Hostname()) {
		return sqliteMemoryURL
	}

	return trimmed
}

// DatabaseURL returns DATABASE_URL when it points to a local PostgreSQL
// instance (127.0.0.1, localhost, or Unix socket); otherwise it forces
// sqlite::memory: so tests never touch storage/database.sqlite or remote DBs.
func DatabaseURL() string {
	return ResolveDatabaseURL(os.Getenv("DATABASE_URL"))
}

func New(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	with = append([]laraveltest.Option{
		laraveltest.Env(map[string]string{
			"APP_NAME":             "Hockey Game",
			"APP_ENV":              "testing",
			"APP_DEBUG":            "true",
			"APP_URL":              "http://example.com",
			"BCRYPT_ROUNDS":        "4",
			"BROADCAST_CONNECTION": "discard",
			"CACHE_STORE":          "memory",
			"DATABASE_URL":         DatabaseURL(),
			"DEMO_SEED_ALLOW":      "",
			"DEMO_SEED_PASSWORD":   "",
			"FEATURE_STORE":        "memory",
			"INERTIA_SSR":          "false",
			"MAIL_MAILER":          "log",
			"OTEL_SDK_DISABLED":    "true",
			"PUBLIC_DISK_ROOT":     "",
			"QUEUE_CONNECTION":     "sync",
			"REGISTRATION_ENABLED": "false",
			"SEARCH_ENGINE":        "database",
			"SESSION_DRIVER":       "memory",
			"SMS_SENDER":           "log",
			"WORKFLOW_STORE":       "memory",
		}),
		laraveltest.RefreshDatabase,
	}, with...)

	return laraveltest.New(t, bootstrap.Options(), with...)
}
