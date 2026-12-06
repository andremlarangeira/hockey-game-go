package feature_test

import (
	"testing"

	"app/database/factories"
	"app/tests"
)

func TestAppearanceDarkCookieRendersDarkClass(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)

	client.SetCookie("appearance", "dark")

	client.ActingAs(&team).
		Get("/settings/security").
		AssertOK().
		AssertSeeHTML(`<html lang="pt-BR" class="dark">`)
}

func TestAppearanceLightCookieDoesNotRenderDarkClass(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)

	client.SetCookie("appearance", "light")

	client.ActingAs(&team).
		Get("/settings/security").
		AssertOK().
		AssertDontSeeHTML(`<html lang="pt-BR" class="dark">`).
		AssertSeeHTML(`<html lang="pt-BR"`)
}

func TestAppearanceMissingOrInvalidFallsBackToSystem(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cookie *string
	}{
		{name: "no cookie", cookie: nil},
		{name: "system cookie", cookie: new("system")},
		{name: "xss payload cookie", cookie: new("<script>alert(1)</script>")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := tests.New(t)
			team := client.Create(factories.User)

			if tc.cookie != nil {
				client.SetCookie("appearance", *tc.cookie)
			}

			client.ActingAs(&team).
				Get("/jogadores").
				AssertOK().
				AssertDontSeeHTML(`<html lang="pt-BR" class="dark">`).
				AssertSeeHTML("const appearance = 'system';").
				AssertDontSeeHTML("<script>alert")
		})
	}
}

func TestAppearanceDarkAppliesToAuthenticatedAndLoginPages(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)

	client.SetCookie("appearance", "dark")

	client.ActingAs(&team).
		Get("/jogadores").
		AssertOK().
		AssertSeeHTML(`<html lang="pt-BR" class="dark">`)

	guest := client.NewBrowser()
	guest.SetCookie("appearance", "dark")
	guest.Get("/login").
		AssertOK().
		AssertSeeHTML(`<html lang="pt-BR" class="dark">`)
}
