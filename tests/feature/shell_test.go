package feature_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"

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

func TestShellPagesRenderInertiaHTMLAndJSON(t *testing.T) {
	client := tests.New(t)

	for _, path := range []string{"/", "/login"} {
		res := client.Get(path).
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
			t.Fatalf("%s: expected <script data-page=\"app\"> in HTML", path)
		}

		var page inertiaPayload
		if err := json.Unmarshal([]byte(matches[1]), &page); err != nil {
			t.Fatalf("%s: decode embedded Inertia page JSON: %v", path, err)
		}

		client.WithHeader("X-Inertia", "true").
			WithHeader("X-Inertia-Version", page.Version).
			GetJSON(path).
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
}

func TestTestsDoNotModifyDevSQLiteFile(t *testing.T) {
	sqlitePath, ok := findDevSQLitePath(t)
	if !ok {
		t.Skip("storage/database.sqlite does not exist")
	}

	before, err := os.Stat(sqlitePath)
	if err != nil {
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

func findDevSQLitePath(t *testing.T) (string, bool) {
	t.Helper()

	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}

	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			path := filepath.Join(dir, "storage", "database.sqlite")
			_, statErr := os.Stat(path)
			return path, statErr == nil
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not locate go.mod")
		}
		dir = parent
	}
}
