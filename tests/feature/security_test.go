package feature_test

import (
	"net/url"
	"testing"

	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/rules"
	"app/tests"
)

func TestSecurityPageIsDisplayed(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).
		Get("/settings/security").
		AssertOK().
		AssertInertia("settings/Security")
}

func TestPasswordCanBeUpdated(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).
		From("/settings/security").
		WithoutRedirects().
		Put("/settings/password", url.Values{
			"current_password":      {"password"},
			"password":              {"new-password"},
			"password_confirmation": {"new-password"},
		}).
		AssertValid().
		AssertRedirect("/settings/security")

	client.ActingAs(&user).
		Get("/settings/security").
		AssertOK().
		AssertProp("flash.success", rules.PasswordUpdatedMessage)

	fresh, err := model.Find[models.User](client.Context(), user.ID)
	if err != nil {
		t.Fatalf("find refreshed user: %v", err)
	}
	if !hash.Check("new-password", fresh.Password) {
		t.Fatal("expected user password hash to match new-password")
	}
}

func TestCorrectPasswordMustBeProvidedToUpdatePassword(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).
		From("/settings/security").
		Put("/settings/password", url.Values{
			"current_password":      {"wrong-password"},
			"password":              {"new-password"},
			"password_confirmation": {"new-password"},
		}).
		AssertRedirectBackWithErrors("current_password").
		AssertInvalidMessage("current_password", "senha atual está incorreta")
}

func TestGuestsCannotChangeAPassword(t *testing.T) {
	client := tests.New(t)

	client.WithoutRedirects().
		Put("/settings/password", nil).
		AssertFound().
		AssertRedirect("/login")

	client.PutJSON("/settings/password", map[string]any{}).
		AssertUnauthorized()
}

func TestUpdatingPasswordLogsOutOtherSessions(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	creds := url.Values{
		"email":    {user.Email},
		"password": {"password"},
	}

	laptop := client
	laptop.Post("/login", creds).AssertAuthenticatedAs(&user)

	phone := client.NewBrowser()
	phone.Post("/login", creds).AssertAuthenticatedAs(&user)

	laptop.From("/settings/security").
		Put("/settings/password", url.Values{
			"current_password":      {"password"},
			"password":              {"new-password"},
			"password_confirmation": {"new-password"},
		}).
		AssertValid()

	laptop.Get("/jogadores").AssertOK()
	phone.WithoutRedirects().
		Get("/jogadores").
		AssertFound().
		AssertRedirect("/login")
}

func TestPasswordUpdateEnforcesProductionPolicy(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_ENV":          "production",
		"APP_URL":          "http://example.com",
		"PUBLIC_DISK_ROOT": "",
	}))
	user := client.Create(factories.User)

	client.ActingAs(&user).
		From("/settings/security").
		Put("/settings/password", url.Values{
			"current_password":      {"password"},
			"password":              {"Abcdefgh1234"},
			"password_confirmation": {"Abcdefgh1234"},
		}).
		AssertRedirectBackWithErrors("password").
		AssertInvalidMessage("password", "símbolo")

	client.ActingAs(&user).
		From("/settings/security").
		WithoutRedirects().
		Put("/settings/password", url.Values{
			"current_password":      {"password"},
			"password":              {"Abcdefgh12!@"},
			"password_confirmation": {"Abcdefgh12!@"},
		}).
		AssertValid().
		AssertRedirect("/settings/security")
}
