package feature_test

import (
	"testing"

	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/tests"
)

func TestDemoAccountPropVisibilityByEnvironment(t *testing.T) {
	t.Run("testing env hides demoAccount even with DEMO_SEED_PASSWORD", func(t *testing.T) {
		client := tests.New(t, laraveltest.Env(map[string]string{
			"APP_ENV":            "testing",
			"PUBLIC_DISK_ROOT":   "",
			"DEMO_SEED_ALLOW":    "",
			"DEMO_SEED_PASSWORD": "local-only-secret",
		}))

		client.Get("/login").
			AssertOK().
			AssertInertia("auth/Login").
			AssertProp("demoAccount", nil).
			AssertDontSee("local-only-secret")
	})

	t.Run("production env hides demoAccount even with DEMO_SEED_PASSWORD", func(t *testing.T) {
		client := tests.New(t, laraveltest.Env(map[string]string{
			"APP_ENV":            "production",
			"APP_URL":            "http://example.com",
			"PUBLIC_DISK_ROOT":   "",
			"DEMO_SEED_ALLOW":    "",
			"DEMO_SEED_PASSWORD": "prod-should-never-leak",
		}))

		client.Get("/login").
			AssertOK().
			AssertInertia("auth/Login").
			AssertProp("demoAccount", nil).
			AssertDontSee("prod-should-never-leak")
	})

	t.Run("local env without DEMO_SEED_PASSWORD shares only email", func(t *testing.T) {
		client := tests.New(t, laraveltest.Env(map[string]string{
			"APP_ENV":            "local",
			"PUBLIC_DISK_ROOT":   "",
			"DEMO_SEED_ALLOW":    "",
			"DEMO_SEED_PASSWORD": "",
		}))

		client.Get("/login").
			AssertOK().
			AssertInertia("auth/Login").
			AssertProp("demoAccount.email", "demo@naquadra.test").
			AssertPropMissing("demoAccount.password")
	})

	t.Run("local env with DEMO_SEED_PASSWORD shares email and password", func(t *testing.T) {
		const pw = "local-dev-pass-987"
		client := tests.New(t, laraveltest.Env(map[string]string{
			"APP_ENV":            "local",
			"PUBLIC_DISK_ROOT":   "",
			"DEMO_SEED_ALLOW":    "",
			"DEMO_SEED_PASSWORD": pw,
		}))

		client.Get("/login").
			AssertOK().
			AssertInertia("auth/Login").
			AssertProp("demoAccount.email", "demo@naquadra.test").
			AssertProp("demoAccount.password", pw)

		user := client.Create(factories.User)
		for _, authPage := range []string{"/jogadores", "/time"} {
			client.ActingAs(&user).
				Get(authPage).
				AssertOK().
				AssertPropMissing("demoAccount").
				AssertDontSee(pw)
		}
	})
}
