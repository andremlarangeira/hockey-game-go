package feature_test

import (
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/bootstrap"
)

func randomAppKeyForTest(t *testing.T) string {
	t.Helper()
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("rand read: %v", err)
	}
	return "base64:" + base64.StdEncoding.EncodeToString(buf)
}

func TestPublicDiskRootRejectedInProductionWithoutLeakingValue(t *testing.T) {
	const forbiddenPath = "/tmp/secret-prod-path-123"
	opts := bootstrap.Options()
	opts.Env = config.NewEnv(map[string]string{
		"APP_ENV":          "production",
		"APP_URL":          "https://example.test",
		"APP_KEY":          randomAppKeyForTest(t),
		"DATABASE_URL":     "sqlite::memory:",
		"SESSION_DRIVER":   "memory",
		"CACHE_STORE":      "memory",
		"PUBLIC_DISK_ROOT": forbiddenPath,
	})

	app, err := laravel.New(opts)
	if err == nil {
		_ = app.Close()
		t.Fatal("expected boot failure when PUBLIC_DISK_ROOT is set in production")
	}
	if !strings.Contains(err.Error(), "PUBLIC_DISK_ROOT") {
		t.Fatalf("expected error mentioning PUBLIC_DISK_ROOT, got %v", err)
	}
	if strings.Contains(err.Error(), forbiddenPath) {
		t.Fatalf("error must not leak PUBLIC_DISK_ROOT value, got %v", err)
	}

	localOpts := bootstrap.Options()
	localOpts.Env = config.NewEnv(map[string]string{
		"APP_ENV":          "local",
		"APP_URL":          "http://127.0.0.1:8000",
		"APP_KEY":          randomAppKeyForTest(t),
		"DATABASE_URL":     "sqlite::memory:",
		"SESSION_DRIVER":   "memory",
		"CACHE_STORE":      "memory",
		"PUBLIC_DISK_ROOT": t.TempDir(),
	})
	localApp, err := laravel.New(localOpts)
	if err != nil {
		t.Fatalf("expected local boot with PUBLIC_DISK_ROOT to succeed, got %v", err)
	}
	_ = localApp.Close()
}
