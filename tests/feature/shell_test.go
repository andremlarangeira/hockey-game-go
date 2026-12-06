package feature_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"app/database/factories"
	"app/tests"
)

var inertiaDataPageRe = regexp.MustCompile(`(?s)<script data-page="app" type="application/json">(.*?)</script>`)

type inertiaPayload struct {
	Component string `json:"component"`
	Version   string `json:"version"`
}

func TestHealthEndpointReturnsOK(t *testing.T) {
	client := tests.New(t)

	client.Get("/up").AssertOK()
}

func TestHomeRedirectsGuestToLoginAndAuthenticatedToPlayers(t *testing.T) {
	client := tests.New(t)

	client.WithoutRedirects().
		Get("/").
		AssertFound().
		AssertRedirect("/login")

	user := client.Create(factories.User)
	client.ActingAs(&user).
		WithoutRedirects().
		Get("/").
		AssertFound().
		AssertRedirect("/jogadores")
}

func TestLoginPageRendersInertiaHTMLAndJSON(t *testing.T) {
	client := tests.New(t)

	res := client.Get("/login").
		AssertOK().
		AssertSeeHTML(`<div id="app"`).
		AssertSeeHTML(`data-page="app"`).
		AssertInertia("auth/Login").
		AssertProp("status", "").
		AssertProp("canResetPassword", false).
		AssertProp("canRegister", false).
		AssertProp("auth.user", nil).
		AssertProp("team", nil)

	matches := inertiaDataPageRe.FindStringSubmatch(res.Body)
	if len(matches) != 2 {
		t.Fatalf("/login: expected <script data-page=\"app\"> in HTML")
	}

	var page inertiaPayload
	if err := json.Unmarshal([]byte(matches[1]), &page); err != nil {
		t.Fatalf("/login: decode embedded Inertia page JSON: %v", err)
	}

	client.WithHeader("X-Inertia", "true").
		WithHeader("X-Inertia-Version", page.Version).
		GetJSON("/login").
		AssertOK().
		AssertHeader("X-Inertia", "true").
		AssertJSON(map[string]any{
			"component": "auth/Login",
			"props": map[string]any{
				"status":           "",
				"canResetPassword": false,
				"canRegister":      false,
				"auth": map[string]any{
					"user": nil,
				},
				"team": nil,
			},
		})
}

func TestBuiltStaticAssetsAreServed(t *testing.T) {
	root := findRepoRoot(t)
	manifestBytes, err := os.ReadFile(filepath.Join(root, "public", "build", "manifest.json"))
	if err != nil {
		t.Fatalf("read public/build/manifest.json: %v", err)
	}

	var manifest map[string]struct {
		File string `json:"file"`
	}
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatalf("decode manifest.json: %v", err)
	}

	entry, ok := manifest["resources/js/app.ts"]
	if !ok || entry.File == "" {
		t.Fatalf("manifest.json missing resources/js/app.ts entry")
	}

	client := tests.New(t)
	assetPath := "/build/" + strings.TrimPrefix(entry.File, "/")
	client.Get(assetPath).AssertOK()
}

func TestTestsDoNotModifyDevSQLiteFile(t *testing.T) {
	sqlitePath := filepath.Join(findRepoRoot(t), "storage", "database.sqlite")
	before, err := os.Stat(sqlitePath)
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("storage/database.sqlite does not exist")
		}
		t.Fatalf("stat %s before test: %v", sqlitePath, err)
	}

	client := tests.New(t)
	client.Get("/up").AssertOK()
	client.Get("/").AssertOK()
	client.Get("/login").AssertOK()

	after, err := os.Stat(sqlitePath)
	if err != nil {
		t.Fatalf("stat %s after test: %v", sqlitePath, err)
	}

	if before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		t.Fatalf("dev SQLite file changed during tests: size %d->%d, mtime %s->%s",
			before.Size(), after.Size(), before.ModTime(), after.ModTime())
	}
}

func findRepoRoot(t *testing.T) string {
	t.Helper()

	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}

	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not locate go.mod")
		}
		dir = parent
	}
}
