package feature_test

import (
	"net/url"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/rules"
	"app/support/teamcolors"
	"app/tests"
)

func TestTeamLogoUploadInitial(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	user := client.Create(factories.User, func(u *models.User) {
		u.LogoPath = nil
	})

	client.ActingAs(&user).
		From("/time").
		Upload("/time", url.Values{
			"_method":         {"patch"},
			"name":            {"Time Sem Escudo"},
			"email":           {user.Email},
			"primary_color":   {"#166534"},
			"secondary_color": {"#f59e0b"},
		}, webtest.FakeImage("logo", "escudo.png", 64, 64)).
		AssertRedirect("/time").
		AssertValid().
		AssertSessionHas("success", rules.TeamUpdatedMessage)

	fresh, err := modelsReloadUser(client, user.ID)
	if err != nil {
		t.Fatalf("reload user: %v", err)
	}
	if fresh.LogoPath == nil || *fresh.LogoPath == "" {
		t.Fatal("expected logo_path to be set after upload")
	}
	client.Disk("public").AssertExists(*fresh.LogoPath)
}

func TestTeamLogoReplaceDeletesPreviousFile(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	user := client.Create(factories.User, func(u *models.User) {
		u.LogoPath = nil
	})

	client.ActingAs(&user).
		From("/time").
		Upload("/time", url.Values{
			"_method":         {"patch"},
			"name":            {"Time Com Escudo Antigo"},
			"email":           {user.Email},
			"primary_color":   {"#166534"},
			"secondary_color": {"#f59e0b"},
		}, webtest.FakeImage("logo", "antigo.png", 32, 32)).
		AssertRedirect("/time").
		AssertValid()

	afterFirst, _ := modelsReloadUser(client, user.ID)
	oldPath := *afterFirst.LogoPath
	client.Disk("public").AssertExists(oldPath)

	client.ActingAs(&afterFirst).
		From("/time").
		Upload("/time", url.Values{
			"_method":         {"patch"},
			"name":            {"Time Com Escudo Novo"},
			"email":           {user.Email},
			"primary_color":   {"#1d4ed8"},
			"secondary_color": {"#ffffff"},
		}, webtest.FakeImage("logo", "novo.png", 64, 64)).
		AssertRedirect("/time").
		AssertValid()

	afterSecond, _ := modelsReloadUser(client, user.ID)
	if afterSecond.LogoPath == nil || *afterSecond.LogoPath == "" || *afterSecond.LogoPath == oldPath {
		t.Fatalf("expected new logo_path different from %q, got %v", oldPath, afterSecond.LogoPath)
	}
	client.Disk("public").AssertMissing(oldPath)
	client.Disk("public").AssertExists(*afterSecond.LogoPath)
}

func TestTeamLogoStoresOnConfiguredMediaDiskInsteadOfPublic(t *testing.T) {
	client := tests.New(t,
		laraveltest.Env(map[string]string{
			"MEDIA_DISK": "s3",
			"AWS_BUCKET": "hockey-test-bucket",
		}),
		laraveltest.FakeDisk("s3", "public"),
	)
	user := client.Create(factories.User, func(u *models.User) {
		u.LogoPath = nil
	})

	client.ActingAs(&user).
		From("/time").
		Upload("/time", url.Values{
			"_method":         {"patch"},
			"name":            {"Time Cloud S3"},
			"email":           {user.Email},
			"primary_color":   {"#166534"},
			"secondary_color": {"#f59e0b"},
		}, webtest.FakeImage("logo", "cloud.png", 32, 32)).
		AssertRedirect("/time").
		AssertValid()

	fresh, err := modelsReloadUser(client, user.ID)
	if err != nil {
		t.Fatalf("reload user: %v", err)
	}
	if fresh.LogoPath == nil || *fresh.LogoPath == "" {
		t.Fatal("expected logo_path on s3 upload")
	}
	client.Disk("s3").AssertExists(*fresh.LogoPath)
	client.Disk("public").AssertMissing(*fresh.LogoPath)

	// Shared props logo_url should also resolve against s3 mount (/s3/...).
	client.ActingAs(&fresh).
		Get("/time").
		AssertOK().
		AssertInertia("settings/Team").
		AssertProp("team.logo_url", "http://example.com/s3/"+*fresh.LogoPath).
		AssertProp("auth.user.logo_url", "http://example.com/s3/"+*fresh.LogoPath)
}

func TestTeamRemoveLogoDeletesFileAndUpdatesShare(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	user := client.Create(factories.User)

	client.Post("/login", url.Values{
		"email":    {user.Email},
		"password": {"password"},
	}).AssertAuthenticatedAs(&user)

	client.From("/time").
		Upload("/time", url.Values{
			"_method":         {"patch"},
			"name":            {"Com Escudo"},
			"email":           {user.Email},
			"primary_color":   {"#166534"},
			"secondary_color": {"#f59e0b"},
		}, webtest.FakeImage("logo", "escudo.png", 32, 32)).
		AssertRedirect("/time")

	first, _ := modelsReloadUser(client, user.ID)
	logoPath := *first.LogoPath
	client.Disk("public").AssertExists(logoPath)

	res := client.From("/time").
		Patch("/time", url.Values{
			"name":            {"Sem Escudo Agora"},
			"email":           {user.Email},
			"primary_color":   {"#fef08a"},
			"secondary_color": {"#0ea5e9"},
			"remove_logo":     {"true"},
		}).
		AssertRedirect("/time").
		AssertValid().
		AssertOK().
		AssertInertia("settings/Team")

	after, _ := modelsReloadUser(client, user.ID)
	if after.LogoPath != nil {
		t.Fatalf("expected nil logo_path after removal, got %v", *after.LogoPath)
	}
	client.Disk("public").AssertMissing(logoPath)

	// Verify page team prop (raw colors) AND shared auth.user / team reflect updates immediately.
	res.AssertProp("team.name", "Sem Escudo Agora").
		AssertProp("team.email", user.Email).
		AssertProp("team.logo_url", nil).
		AssertProp("team.primary_color", "#fef08a").
		AssertProp("team.secondary_color", "#0ea5e9").
		AssertProp("auth.user.name", "Sem Escudo Agora").
		AssertProp("auth.user.logo_url", nil).
		AssertProp("flash.success", rules.TeamUpdatedMessage)

	// Shared theme on subsequent /jogadores request reflects adjusted primary_color.
	client.Get("/jogadores").
		AssertOK().
		AssertProp("team.name", "Sem Escudo Agora").
		AssertProp("team.logo_url", nil).
		AssertProp("team.primary_color", teamcolors.AdjustForLightText("#fef08a")).
		AssertProp("team.secondary_color", "#0ea5e9")
}

func TestTeamValidationRejectsInvalidColorsDuplicateEmailAndBadLogos(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	user := client.Create(factories.User)
	other := client.Create(factories.User)

	client.ActingAs(&user).
		From("/time").
		Patch("/time", url.Values{
			"name":            {"Time Cores Ruins"},
			"email":           {other.Email},
			"primary_color":   {"#fff"},
			"secondary_color": {"#12345g"},
		}).
		AssertRedirectBackWithErrors("email", "primary_color", "secondary_color").
		AssertInvalidMessage("primary_color", "#RRGGBB").
		AssertInvalidMessage("secondary_color", "#RRGGBB")

	for _, badFile := range []webtest.File{
		{Field: "logo", Name: "bad.gif", Content: minimalGIFBytes()},
		{Field: "logo", Name: "xss.svg", Content: []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)},
		{Field: "logo", Name: "hack.php", Content: []byte("<?php system('id'); ?>")},
		oversizedPNGFile("logo", "huge.png"),
	} {
		t.Run(badFile.Name, func(t *testing.T) {
			client.ActingAs(&user).
				From("/time").
				Upload("/time", url.Values{
					"_method":         {"patch"},
					"name":            {user.Name},
					"email":           {user.Email},
					"primary_color":   {"#166534"},
					"secondary_color": {"#f59e0b"},
				}, badFile).
				AssertRedirectBackWithErrors("logo")
		})
	}
}

func TestTeamRedirectsAndGuestProtection(t *testing.T) {
	client := tests.New(t)

	for _, path := range []string{"/time", "/settings", "/settings/profile"} {
		client.WithoutRedirects().Get(path).AssertFound().AssertRedirect("/login")
		client.GetJSON(path).AssertUnauthorized()
	}

	user := client.Create(factories.User)
	client.ActingAs(&user).WithoutRedirects().Get("/settings").AssertFound().AssertRedirect("/time")
	client.ActingAs(&user).WithoutRedirects().Get("/settings/profile").AssertFound().AssertRedirect("/time")

	res := client.ActingAs(&user).Get("/time").AssertOK().AssertInertia("settings/Team")
	res.AssertInertiaMatches(func(props *webtest.JSON) {
		props.Scope("team", func(tm *webtest.JSON) {
			tm.Equals("name", user.Name).
				Equals("email", user.Email).
				Equals("primary_color", user.PrimaryColor).
				Equals("secondary_color", user.SecondaryColor).
				Has("logo_url").
				Missing("password").
				Missing("remember_token").
				Etc()
		}).Etc()
	})
}

func modelsReloadUser(client *laraveltest.Client, id int64) (models.User, error) {
	return model.Find[models.User](client.Context(), id)
}
