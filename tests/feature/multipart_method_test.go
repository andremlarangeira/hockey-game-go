package feature_test

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/tenancy"
	"app/tests"
)

type rawMultipartPart struct {
	name     string
	value    string
	filename string
	content  []byte
	mimeType string
}

// buildRawMultipart writes text fields and file parts in the exact slice order
// so tests can exercise SpoofMethods' 64 KiB peek / first-file-part cutoff.
func buildRawMultipart(t *testing.T, parts []rawMultipartPart) (string, []byte) {
	t.Helper()

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, p := range parts {
		if p.filename != "" {
			hdr := make(textproto.MIMEHeader)
			hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, p.name, p.filename))
			if p.mimeType != "" {
				hdr.Set("Content-Type", p.mimeType)
			} else {
				hdr.Set("Content-Type", "image/png")
			}
			fw, err := mw.CreatePart(hdr)
			if err != nil {
				t.Fatalf("create multipart file part %s: %v", p.name, err)
			}
			if _, err := fw.Write(p.content); err != nil {
				t.Fatalf("write multipart file part %s: %v", p.name, err)
			}
			continue
		}

		if err := mw.WriteField(p.name, p.value); err != nil {
			t.Fatalf("write multipart field %s: %v", p.name, err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}

	return mw.FormDataContentType(), buf.Bytes()
}

func doRawMultipart(client *laraveltest.Client, user *models.User, method, target, referer, contentType string, body []byte) *webtest.Response {
	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	return client.ActingAs(user).From(referer).Do(req)
}

func TestMultipartMethodRealPatchAfterFileAndQueryOverride(t *testing.T) {
	pngBytes := webtest.FakeImage("file", "photo.png", 32, 32).Content

	t.Run("player update", func(t *testing.T) {
		client := tests.New(t, laraveltest.FakeDisk("public"))
		user := client.Create(factories.User)
		player := client.Create(factories.Player.For(user, "user"), func(p *models.Player) {
			p.Name = "Original"
			p.JerseyNumber = 10
		})
		ctx := client.ActingAs(&user).Context()
		target := fmt.Sprintf("/jogadores/%d", player.ID)

		// 1. Real PATCH with file and no _method succeeds and stores file.
		ct1, body1 := buildRawMultipart(t, []rawMultipartPart{
			{name: "photo", filename: "real-patch.png", content: pngBytes},
			{name: "name", value: "Via PATCH Real"},
			{name: "jersey_number", value: "10"},
			{name: "level", value: "4"},
			{name: "present", value: "true"},
		})
		doRawMultipart(client, &user, http.MethodPatch, target, "/jogadores", ct1, body1).
			AssertRedirect("/jogadores").
			AssertValid()

		afterPatch, _ := tenancy.FindByID[models.Player](ctx, player.ID)
		if afterPatch.Name != "Via PATCH Real" || afterPatch.PhotoPath == nil {
			t.Fatalf("expected updated player with photo_path, got %+v", afterPatch)
		}
		firstPhoto := *afterPatch.PhotoPath
		client.Disk("public").AssertExists(firstPhoto)

		// 2. POST with file BEFORE _method=PATCH returns 405 (SpoofMethods stops at first file) and mutates nothing.
		ct2, body2 := buildRawMultipart(t, []rawMultipartPart{
			{name: "photo", filename: "after-file.png", content: pngBytes},
			{name: "_method", value: "PATCH"},
			{name: "name", value: "Nao Deve Salvar"},
			{name: "jersey_number", value: "99"},
			{name: "level", value: "3"},
			{name: "present", value: "false"},
		})
		doRawMultipart(client, &user, http.MethodPost, target, "/jogadores", ct2, body2).
			AssertStatus(http.StatusMethodNotAllowed)

		stillFirst, _ := tenancy.FindByID[models.Player](ctx, player.ID)
		if stillFirst.Name != "Via PATCH Real" || stillFirst.JerseyNumber != 10 || stillFirst.PhotoPath == nil || *stillFirst.PhotoPath != firstPhoto {
			t.Fatalf("player mutated on 405 POST with late _method: %+v", stillFirst)
		}
		client.Disk("public").AssertExists(firstPhoto)

		// 3. POST ?_method=PATCH with file first succeeds, updates DB, and replaces old photo.
		ct3, body3 := buildRawMultipart(t, []rawMultipartPart{
			{name: "photo", filename: "query-override.png", content: pngBytes},
			{name: "name", value: "Via Query Override"},
			{name: "jersey_number", value: "11"},
			{name: "level", value: "4.5"},
			{name: "present", value: "false"},
		})
		doRawMultipart(client, &user, http.MethodPost, target+"?_method=PATCH", "/jogadores", ct3, body3).
			AssertRedirect("/jogadores").
			AssertValid()

		afterQuery, _ := tenancy.FindByID[models.Player](ctx, player.ID)
		if afterQuery.Name != "Via Query Override" || afterQuery.JerseyNumber != 11 || afterQuery.PhotoPath == nil || *afterQuery.PhotoPath == firstPhoto {
			t.Fatalf("expected updated player with new photo after ?_method=PATCH, got %+v", afterQuery)
		}
		client.Disk("public").AssertMissing(firstPhoto)
		client.Disk("public").AssertExists(*afterQuery.PhotoPath)
	})

	t.Run("team update", func(t *testing.T) {
		client := tests.New(t, laraveltest.FakeDisk("public"))
		user := client.Create(factories.User, func(u *models.User) {
			u.Name = "Time Inicial"
			u.LogoPath = nil
		})

		// 1. Real PATCH with logo file and no _method succeeds.
		ct1, body1 := buildRawMultipart(t, []rawMultipartPart{
			{name: "logo", filename: "real-logo.png", content: pngBytes},
			{name: "name", value: "Time PATCH Real"},
			{name: "email", value: user.Email},
			{name: "primary_color", value: "#166534"},
			{name: "secondary_color", value: "#f59e0b"},
		})
		doRawMultipart(client, &user, http.MethodPatch, "/time", "/time", ct1, body1).
			AssertRedirect("/time").
			AssertValid()

		afterPatch, _ := modelsReloadUser(client, user.ID)
		if afterPatch.Name != "Time PATCH Real" || afterPatch.LogoPath == nil {
			t.Fatalf("expected updated team with logo_path, got %+v", afterPatch)
		}
		firstLogo := *afterPatch.LogoPath
		client.Disk("public").AssertExists(firstLogo)

		// 2. POST with logo BEFORE _method=PATCH returns 405 and mutates nothing.
		ct2, body2 := buildRawMultipart(t, []rawMultipartPart{
			{name: "logo", filename: "late-method.png", content: pngBytes},
			{name: "_method", value: "PATCH"},
			{name: "name", value: "Invasao POST"},
			{name: "email", value: user.Email},
			{name: "primary_color", value: "#000000"},
			{name: "secondary_color", value: "#ffffff"},
		})
		doRawMultipart(client, &afterPatch, http.MethodPost, "/time", "/time", ct2, body2).
			AssertStatus(http.StatusMethodNotAllowed)

		stillFirst, _ := modelsReloadUser(client, user.ID)
		if stillFirst.Name != "Time PATCH Real" || stillFirst.LogoPath == nil || *stillFirst.LogoPath != firstLogo {
			t.Fatalf("team mutated on 405 POST with late _method: %+v", stillFirst)
		}
		client.Disk("public").AssertExists(firstLogo)

		// 3. POST ?_method=PATCH with logo first succeeds and replaces previous logo.
		ct3, body3 := buildRawMultipart(t, []rawMultipartPart{
			{name: "logo", filename: "query-logo.png", content: pngBytes},
			{name: "name", value: "Time Query Override"},
			{name: "email", value: user.Email},
			{name: "primary_color", value: "#1d4ed8"},
			{name: "secondary_color", value: "#facc15"},
		})
		doRawMultipart(client, &stillFirst, http.MethodPost, "/time?_method=PATCH", "/time", ct3, body3).
			AssertRedirect("/time").
			AssertValid()

		afterQuery, _ := modelsReloadUser(client, user.ID)
		if afterQuery.Name != "Time Query Override" || afterQuery.LogoPath == nil || *afterQuery.LogoPath == firstLogo {
			t.Fatalf("expected updated team with new logo after ?_method=PATCH, got %+v", afterQuery)
		}
		client.Disk("public").AssertMissing(firstLogo)
		client.Disk("public").AssertExists(*afterQuery.LogoPath)
	})
}
