package feature_test

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	"app/bootstrap"
	"app/database/seeders"
	"app/tests"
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

func TestSuiteIsHermeticAgainstPollutedShellEnv(t *testing.T) {
	t.Setenv("PUBLIC_DISK_ROOT", "/tmp/polluted-shell-public-root")
	t.Setenv("APP_NAME", "Nome Poluido Do Shell")
	t.Setenv("APP_URL", "https://polluted.example.test")
	t.Setenv("DEMO_SEED_ALLOW", "true")
	t.Setenv("DEMO_SEED_PASSWORD", "polluted-shell-pass")

	defaultClient := tests.New(t)
	if got := config.From(defaultClient.Context()).App.URL; got != "http://example.com" {
		t.Fatalf("expected tests.New to clear polluted shell APP_URL, got %q", got)
	}

	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_ENV": "production",
		"APP_URL": "http://example.com",
	}))

	client.Get("/login").
		AssertOK().
		AssertProp("name", "Hockey Game")

	if err := seeders.RunDemo(client.Context()); !errors.Is(err, seeders.ErrDemoSeederDisabledInProduction) {
		t.Fatalf("expected polluted shell DEMO_SEED_ALLOW to be cleared by tests.New, got err=%v", err)
	}
}

func TestProductionAppURLGuardRejectsMissingInvalidOrLoopbackAndAllowsLocal(t *testing.T) {
	rejectedURLs := []string{
		"",
		"   ",
		"://invalid",
		"ftp://example.test",
		"/relative",
		"http://localhost",
		"http://localhost:8000",
		"http://127.0.0.1:8000",
		"http://[::1]:8000",
	}

	for _, rawURL := range rejectedURLs {
		opts := bootstrap.Options()
		envMap := map[string]string{
			"APP_ENV":        "production",
			"APP_KEY":        randomAppKeyForTest(t),
			"DATABASE_URL":   "sqlite::memory:",
			"SESSION_DRIVER": "memory",
			"CACHE_STORE":    "memory",
		}
		if rawURL != "" {
			envMap["APP_URL"] = rawURL
		}
		opts.Env = config.NewEnv(envMap)

		app, err := laravel.New(opts)
		if err == nil {
			_ = app.Close()
			t.Fatalf("expected production boot to fail when APP_URL=%q", rawURL)
		}
		if !strings.Contains(err.Error(), "APP_URL") {
			t.Fatalf("expected error mentioning APP_URL for APP_URL=%q, got %v", rawURL, err)
		}
	}

	// Production with valid non-loopback https APP_URL succeeds.
	prodOpts := bootstrap.Options()
	prodOpts.Env = config.NewEnv(map[string]string{
		"APP_ENV":        "production",
		"APP_URL":        "https://hockey.example.test",
		"APP_KEY":        randomAppKeyForTest(t),
		"DATABASE_URL":   "sqlite::memory:",
		"SESSION_DRIVER": "memory",
		"CACHE_STORE":    "memory",
	})
	prodApp, err := laravel.New(prodOpts)
	if err != nil {
		t.Fatalf("expected production boot with valid APP_URL to succeed, got %v", err)
	}
	_ = prodApp.Close()

	// Local environment allows empty or loopback APP_URL.
	for _, localURL := range []string{"", "http://127.0.0.1:8000"} {
		localOpts := bootstrap.Options()
		localEnv := map[string]string{
			"APP_ENV":        "local",
			"APP_KEY":        randomAppKeyForTest(t),
			"DATABASE_URL":   "sqlite::memory:",
			"SESSION_DRIVER": "memory",
			"CACHE_STORE":    "memory",
		}
		if localURL != "" {
			localEnv["APP_URL"] = localURL
		}
		localOpts.Env = config.NewEnv(localEnv)
		localApp, err := laravel.New(localOpts)
		if err != nil {
			t.Fatalf("expected local boot with APP_URL=%q to succeed, got %v", localURL, err)
		}
		_ = localApp.Close()
	}
}
