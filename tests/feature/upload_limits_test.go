package feature_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/tenancy"
	"app/tests"
)

func bodyExceedingRouteLimitFile(field, name string) webtest.File {
	base := webtest.FakeImage(field, name, 10, 10)
	padding := make([]byte, (6*1024*1024+128*1024)-len(base.Content))
	base.Content = append(base.Content, padding...)
	return base
}

func TestUploadLimitsReturn422AndMutateNothing(t *testing.T) {
	t.Run("player store rejects over 4MB and over 6MiB with 422", func(t *testing.T) {
		client := tests.New(t, laraveltest.FakeDisk("public"))
		team := client.Create(factories.User)
		ctx := client.ActingAs(&team).Context()

		for _, tc := range []struct {
			name string
			file webtest.File
		}{
			{name: "over 4MB Rule FileMaxKB", file: oversizedPNGFile("photo", "over-4mb.png")},
			{name: "over 6MiB route body limit", file: bodyExceedingRouteLimitFile("photo", "over-6mb.png")},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ct, body := buildRawMultipart(t, []rawMultipartPart{
					{name: "name", value: "Nao Criado"},
					{name: "jersey_number", value: "77"},
					{name: "level", value: "3"},
					{name: "present", value: "true"},
					{name: "photo", filename: tc.file.Name, content: tc.file.Content},
				})
				req := httptest.NewRequest(http.MethodPost, "/jogadores", bytes.NewReader(body))
				req.Header.Set("Content-Type", ct)
				req.Header.Set("Accept", "application/json")
				client.ActingAs(&team).Do(req).
					AssertUnprocessable().
					AssertInvalid("photo")

				// Inertia/HTML upload also redirects back with flashed error (not 413).
				client.ActingAs(&team).
					From("/jogadores").
					Upload("/jogadores", url.Values{
						"name":          {"Nao Criado Form"},
						"jersey_number": {"78"},
						"level":         {"3"},
						"present":       {"true"},
					}, tc.file).
					AssertRedirectBackWithErrors("photo")
			})
		}

		all, _ := tenancy.Query[models.Player](ctx, nil).Get(ctx)
		if len(all) != 0 {
			t.Fatalf("expected 0 players stored, got %d", len(all))
		}
	})

	t.Run("player update rejects over 4MB and over 6MiB with 422", func(t *testing.T) {
		client := tests.New(t, laraveltest.FakeDisk("public"))
		team := client.Create(factories.User)
		player := client.Create(factories.Player.For("user", team), func(p *models.Player) {
			p.Name = "Intacto"
			p.JerseyNumber = 12
		})
		ctx := client.ActingAs(&team).Context()
		target := fmt.Sprintf("/jogadores/%d", player.ID)

		for _, tc := range []struct {
			name string
			file webtest.File
		}{
			{name: "over 4MB Rule FileMaxKB", file: oversizedPNGFile("photo", "over-4mb.png")},
			{name: "over 6MiB route body limit", file: bodyExceedingRouteLimitFile("photo", "over-6mb.png")},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ct, body := buildRawMultipart(t, []rawMultipartPart{
					{name: "name", value: "Mutado"},
					{name: "jersey_number", value: "12"},
					{name: "level", value: "4"},
					{name: "present", value: "true"},
					{name: "photo", filename: tc.file.Name, content: tc.file.Content},
				})
				req := httptest.NewRequest(http.MethodPatch, target, bytes.NewReader(body))
				req.Header.Set("Content-Type", ct)
				req.Header.Set("Accept", "application/json")
				client.ActingAs(&team).Do(req).
					AssertUnprocessable().
					AssertInvalid("photo")

				doRawMultipart(client, &team, http.MethodPatch, target, "/jogadores", ct, body).
					AssertRedirectBackWithErrors("photo")
			})
		}

		reloaded, _ := tenancy.FindByID[models.Player](ctx, player.ID)
		if reloaded.Name != "Intacto" || reloaded.PhotoPath != nil {
			t.Fatalf("player mutated after rejected upload: %+v", reloaded)
		}
	})

	t.Run("team update rejects over 4MB and over 6MiB with 422", func(t *testing.T) {
		client := tests.New(t, laraveltest.FakeDisk("public"))
		team := client.Create(factories.User, func(u *models.User) {
			u.Name = "Time Intacto"
			u.LogoPath = nil
		})

		for _, tc := range []struct {
			name string
			file webtest.File
		}{
			{name: "over 4MB Rule FileMaxKB", file: oversizedPNGFile("logo", "over-4mb.png")},
			{name: "over 6MiB route body limit", file: bodyExceedingRouteLimitFile("logo", "over-6mb.png")},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ct, body := buildRawMultipart(t, []rawMultipartPart{
					{name: "name", value: "Time Mutado"},
					{name: "email", value: team.Email},
					{name: "primary_color", value: "#166534"},
					{name: "secondary_color", value: "#f59e0b"},
					{name: "logo", filename: tc.file.Name, content: tc.file.Content},
				})
				req := httptest.NewRequest(http.MethodPatch, "/time", bytes.NewReader(body))
				req.Header.Set("Content-Type", ct)
				req.Header.Set("Accept", "application/json")
				client.ActingAs(&team).Do(req).
					AssertUnprocessable().
					AssertInvalid("logo")

				doRawMultipart(client, &team, http.MethodPatch, "/time", "/time", ct, body).
					AssertRedirectBackWithErrors("logo")
			})
		}

		reloaded, _ := modelsReloadUser(client, team.ID)
		if reloaded.Name != "Time Intacto" || reloaded.LogoPath != nil {
			t.Fatalf("team mutated after rejected upload: %+v", reloaded)
		}
	})
}
