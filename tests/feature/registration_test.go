package feature_test

import (
	"net/url"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/models"
	"app/support"
	"app/tests"
)

func TestRegistrationScreenCanBeRendered(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"REGISTRATION_ENABLED": "true",
	}))

	client.Get("/register").
		AssertOK().
		AssertInertia("auth/Register")
}

func TestNewUsersCanRegister(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"REGISTRATION_ENABLED": "true",
	}))

	client.WithoutRedirects().
		Post("/register", url.Values{
			"name":                  {"Test User"},
			"email":                 {"Test@Example.com"},
			"password":              {"password"},
			"password_confirmation": {"password"},
		}).
		AssertFound().
		AssertRedirect("/dashboard").
		AssertAuthenticated()

	client.AssertDatabaseHas("users", db.Values{
		"name":            "Test User",
		"email":           "test@example.com",
		"primary_color":   support.DefaultPrimary,
		"secondary_color": support.DefaultSecondary,
	})
}

func TestRegistrationValidationUsesPortugueseMessages(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"REGISTRATION_ENABLED": "true",
	}))
	existing := client.Create(factories.User, func(u *models.User) {
		u.Email = "taken@example.com"
	})

	client.From("/register").
		Post("/register", url.Values{
			"name":                  {""},
			"email":                 {existing.Email},
			"password":              {"short"},
			"password_confirmation": {"different"},
		}).
		AssertInvalid("name", "email", "password").
		AssertInvalidMessage("name", "obrigatório").
		AssertInvalidMessage("email", "já está em uso").
		AssertInvalidMessage("password", "pelo menos 8")
}

func TestLoginScreenSharesCanRegisterTrueWhenEnabled(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"REGISTRATION_ENABLED": "true",
	}))

	client.Get("/login").
		AssertOK().
		AssertInertia("auth/Login").
		AssertProp("canRegister", true).
		AssertProp("canResetPassword", false)
}

func TestRegistrationDefaultsToDisabledAndRespectsEnvOverride(t *testing.T) {
	for _, tc := range []struct {
		name    string
		env     map[string]string
		enabled bool
	}{
		{
			name:    "local defaults to disabled",
			env:     map[string]string{"APP_ENV": "local", "REGISTRATION_ENABLED": "", "PUBLIC_DISK_ROOT": "", "DEMO_SEED_ALLOW": "", "DEMO_SEED_PASSWORD": ""},
			enabled: false,
		},
		{
			name:    "testing defaults to disabled",
			env:     map[string]string{"APP_ENV": "testing", "REGISTRATION_ENABLED": "", "PUBLIC_DISK_ROOT": "", "DEMO_SEED_ALLOW": "", "DEMO_SEED_PASSWORD": ""},
			enabled: false,
		},
		{
			name:    "production defaults to disabled",
			env:     map[string]string{"APP_ENV": "production", "APP_URL": "http://example.com", "REGISTRATION_ENABLED": "", "PUBLIC_DISK_ROOT": "", "DEMO_SEED_ALLOW": "", "DEMO_SEED_PASSWORD": ""},
			enabled: false,
		},
		{
			name:    "explicit true enables registration in production",
			env:     map[string]string{"APP_ENV": "production", "APP_URL": "http://example.com", "REGISTRATION_ENABLED": "true", "PUBLIC_DISK_ROOT": "", "DEMO_SEED_ALLOW": "", "DEMO_SEED_PASSWORD": ""},
			enabled: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := tests.New(t, laraveltest.Env(tc.env))

			if tc.enabled {
				client.Get("/register").AssertOK()
			} else {
				client.Get("/register").AssertNotFound()
			}

			client.Get("/login").
				AssertOK().
				AssertProp("canRegister", tc.enabled)
		})
	}
}

func TestRegistrationRoutesReturn404AndLoginHidesRegisterLinkWhenDisabled(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"REGISTRATION_ENABLED": "false",
	}))

	client.Get("/register").AssertNotFound()

	client.Post("/register", url.Values{
		"name":                  {"Bloqueado"},
		"email":                 {"bloqueado@example.com"},
		"password":              {"password"},
		"password_confirmation": {"password"},
	}).AssertNotFound()

	client.AssertDatabaseMissing("users", db.Values{
		"email": "bloqueado@example.com",
	})

	client.Get("/login").
		AssertOK().
		AssertGuest().
		AssertInertia("auth/Login").
		AssertProp("canRegister", false).
		AssertProp("canResetPassword", false)

	// Password reset routes remain unregistered per decision.
	client.Get("/forgot-password").AssertNotFound()

	user := client.Create(factories.User)
	client.WithoutRedirects().
		Post("/login", url.Values{
			"email":    {user.Email},
			"password": {"password"},
		}).
		AssertFound().
		AssertRedirect("/dashboard").
		AssertAuthenticatedAs(&user)
}

func TestRegistrationPasswordPolicyInProduction(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_ENV":              "production",
		"APP_URL":              "http://example.com",
		"REGISTRATION_ENABLED": "true",
		"PUBLIC_DISK_ROOT":     "",
		"DEMO_SEED_ALLOW":      "",
		"DEMO_SEED_PASSWORD":   "",
	}))

	client.From("/register").
		Post("/register", url.Values{
			"name":                  {"Time Prod"},
			"email":                 {"prod-weak1@example.com"},
			"password":              {"12345678"},
			"password_confirmation": {"12345678"},
		}).
		AssertInvalid("password").
		AssertInvalidMessage("password", "pelo menos 12")

	client.From("/register").
		Post("/register", url.Values{
			"name":                  {"Time Prod"},
			"email":                 {"prod-weak2@example.com"},
			"password":              {"Abcdefgh1234"},
			"password_confirmation": {"Abcdefgh1234"},
		}).
		AssertInvalid("password").
		AssertInvalidMessage("password", "símbolo")

	client.WithoutRedirects().
		Post("/register", url.Values{
			"name":                  {"Time Prod"},
			"email":                 {"prod-strong@example.com"},
			"password":              {"Abcdefgh12!@"},
			"password_confirmation": {"Abcdefgh12!@"},
		}).
		AssertFound().
		AssertRedirect("/dashboard").
		AssertAuthenticated()
}
