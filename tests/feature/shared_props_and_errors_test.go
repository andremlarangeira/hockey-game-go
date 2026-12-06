package feature_test

import (
	"encoding/json"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/support/teamcolors"
	"app/tests"
)

func TestSharedPropsForGuestAndAuthenticatedUser(t *testing.T) {
	client := tests.New(t,
		laraveltest.Env(map[string]string{
			"APP_NAME": "Hockey Game",
		}),
		laraveltest.FakeDisk("public"),
	)

	client.Get("/login").
		AssertOK().
		AssertProp("name", "Hockey Game").
		AssertProp("canRegister", false).
		AssertProp("auth.user", nil).
		AssertProp("team", nil).
		AssertProp("flash.success", nil)

	logoPath := "logos/time-teste.png"
	user := client.Create(factories.User, func(u *models.User) {
		u.Name = "Time Teste"
		u.LogoPath = &logoPath
		u.PrimaryColor = "#2563eb"
		u.SecondaryColor = "#dc2626"
	})

	res := client.ActingAs(&user).
		Get("/jogadores").
		AssertOK().
		AssertInertia("players/Index").
		AssertProp("name", "Hockey Game").
		AssertProp("canRegister", false).
		AssertProp("auth.user.id", user.ID).
		AssertProp("auth.user.name", "Time Teste").
		AssertProp("auth.user.email", user.Email).
		AssertPropMissing("auth.user.password").
		AssertPropMissing("auth.user.remember_token").
		AssertProp("team.id", user.ID).
		AssertProp("team.name", "Time Teste").
		AssertProp("team.primary_color", teamcolors.AdjustForLightText("#2563eb")).
		AssertProp("team.secondary_color", "#dc2626").
		AssertProp("team.primary_text", "#ffffff").
		AssertProp("flash.success", nil)

	res.AssertInertiaMatches(func(props *webtest.JSON) {
		props.Scope("auth.user", func(u *webtest.JSON) {
			u.Where("logo_url", func(url string) bool {
				return strings.Contains(url, "/storage/logos/time-teste.png")
			}).Etc()
		}).Scope("team", func(tm *webtest.JSON) {
			tm.Where("logo_url", func(url string) bool {
				return strings.Contains(url, "/storage/logos/time-teste.png")
			}).Etc()
		})
	})
}

func TestRootHTMLTeamColorsNeverEmitZgotmplZOrXSS(t *testing.T) {
	client := tests.New(t)

	// Guest falls back to default green/amber CSS variables.
	client.Get("/login").
		AssertOK().
		AssertDontSeeHTML("ZgotmplZ").
		AssertSeeHTML("--team-primary: #166534;").
		AssertSeeHTML("--team-primary-text: #ffffff;").
		AssertSeeHTML("--team-secondary: #f59e0b;")

	user := client.Create(factories.User, func(u *models.User) {
		// Keep invalid values within varchar(7) so PostgreSQL accepts the row like SQLite.
		u.PrimaryColor = "red;}"
		u.SecondaryColor = "blue;}"
	})

	client.ActingAs(&user).
		Get("/jogadores").
		AssertOK().
		AssertDontSeeHTML("ZgotmplZ").
		AssertDontSeeHTML("--team-primary: red;}").
		AssertDontSeeHTML("--team-secondary: blue;}").
		AssertSeeHTML("--team-primary: #2563eb;").
		AssertSeeHTML("--team-primary-text: #ffffff;").
		AssertSeeHTML("--team-secondary: #dc2626;")

	lightUser := client.Create(factories.User, func(u *models.User) {
		u.PrimaryColor = "#fef08a"
		u.SecondaryColor = "#0ea5e9"
	})
	wantAdjusted := teamcolors.AdjustForLightText("#fef08a")

	client.ActingAs(&lightUser).
		Get("/jogadores").
		AssertOK().
		AssertDontSeeHTML("ZgotmplZ").
		AssertSeeHTML("--team-primary: " + wantAdjusted + ";").
		AssertSeeHTML("--team-secondary: #0ea5e9;")
}

func TestErrorPageHTMLInertiaAndJSON404(t *testing.T) {
	client := tests.New(t)

	htmlRes := client.Get("/rota-inexistente").
		AssertNotFound().
		AssertInertia("Error").
		AssertProp("error.status", 404).
		AssertProp("error.message", "Not Found")

	matches := inertiaDataPageRe.FindStringSubmatch(htmlRes.Body)
	if len(matches) != 2 {
		t.Fatal("expected <script data-page=\"app\"> in 404 Error HTML response")
	}
	var page inertiaPayload
	if err := json.Unmarshal([]byte(matches[1]), &page); err != nil {
		t.Fatalf("decode embedded Inertia page JSON: %v", err)
	}

	client.WithHeader("X-Inertia", "true").
		WithHeader("X-Inertia-Version", page.Version).
		Get("/rota-inexistente").
		AssertNotFound().
		AssertHeader("X-Inertia", "true").
		AssertJSON(map[string]any{
			"component": "Error",
			"props": map[string]any{
				"error": map[string]any{
					"status":  404,
					"message": "Not Found",
				},
			},
		})

	client.GetJSON("/rota-inexistente").
		AssertNotFound().
		AssertJSON(map[string]any{
			"message": "Not Found",
		})
}
