package feature_test

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/schema"
	"go.laravel.com/web"

	"app/bootstrap"
	"app/database/factories"
	"app/models"
	"app/tenancy"
	"app/tests"
)

type tenantItem struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (tenantItem) TableName() string {
	return "tenant_items"
}

func (i *tenantItem) SetUserID(userID int64) {
	i.UserID = userID
}

func (tenantItem) UpdatableColumns() []string {
	return []string{"title"}
}

func newTenantIsolationClient(t *testing.T) *laraveltest.Client {
	t.Helper()

	opts := bootstrap.Options()
	baseWeb := opts.Routes.Web
	opts.Routes.Web = func(route *routing.Router, cfg *config.Config) {
		baseWeb(route, cfg)

		route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
			route.Get("/_test/items", func(r *web.Request) *web.Response {
				items, err := tenancy.Query[tenantItem](r, nil).OrderBy("id").Get(r)
				if err != nil {
					return web.Fail(err)
				}
				return web.JSON(map[string]any{"items": items})
			})
			route.Post("/_test/items", func(r *web.Request) *web.Response {
				var input struct {
					UserID int64  `json:"user_id"`
					Title  string `json:"title"`
				}
				if err := r.BindInto(&input); err != nil {
					return web.Fail(err)
				}
				item := tenantItem{
					UserID: input.UserID,
					Title:  input.Title,
				}
				if err := tenancy.Create(r, &item); err != nil {
					return web.Fail(err)
				}
				return web.Created(item)
			})
			route.Get("/_test/items/{item}", func(r *web.Request) *web.Response {
				item, err := tenancy.Find[tenantItem](r, "item")
				if err != nil {
					return web.Fail(err)
				}
				return web.JSON(item)
			})
			route.Patch("/_test/items/{item}", func(r *web.Request) *web.Response {
				item, err := tenancy.Find[tenantItem](r, "item")
				if err != nil {
					return web.Fail(err)
				}
				var input struct {
					UserID int64  `json:"user_id"`
					Title  string `json:"title"`
				}
				if err := r.BindInto(&input); err != nil {
					return web.Fail(err)
				}
				if _, err := tenancy.Update[tenantItem](r, item.ID, db.Values{
					"user_id": input.UserID,
					"title":   input.Title,
				}); err != nil {
					return web.Fail(err)
				}
				updated, err := tenancy.FindByID[tenantItem](r, item.ID)
				if err != nil {
					return web.Fail(err)
				}
				return web.JSON(updated)
			})
			route.Delete("/_test/items/{item}", func(r *web.Request) *web.Response {
				item, err := tenancy.Find[tenantItem](r, "item")
				if err != nil {
					return web.Fail(err)
				}
				if _, err := tenancy.Delete[tenantItem](r, item.ID); err != nil {
					return web.Fail(err)
				}
				return web.NoContent().WithStatus(http.StatusNoContent)
			})
		})
	}

	client := laraveltest.New(t, opts,
		laraveltest.Env(map[string]string{
			"APP_ENV":              "testing",
			"APP_DEBUG":            "true",
			"BCRYPT_ROUNDS":        "4",
			"BROADCAST_CONNECTION": "discard",
			"CACHE_STORE":          "memory",
			"DATABASE_URL":         tests.DatabaseURL(),
			"FEATURE_STORE":        "memory",
			"INERTIA_SSR":          "false",
			"MAIL_MAILER":          "log",
			"OTEL_SDK_DISABLED":    "true",
			"QUEUE_CONNECTION":     "sync",
			"REGISTRATION_ENABLED": "false",
			"SEARCH_ENGINE":        "database",
			"SESSION_DRIVER":       "memory",
			"SMS_SENDER":           "log",
			"WORKFLOW_STORE":       "memory",
		}),
		laraveltest.RefreshDatabase,
	)

	err := schema.Create(client.Context(), "tenant_items", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("title")
		table.Timestamps()
	})
	if err != nil {
		t.Fatalf("create test-only tenant_items table: %v", err)
	}

	return client
}

func TestTenantCannotListOrReadOtherTenantRecords(t *testing.T) {
	client := newTenantIsolationClient(t)
	first := client.Create(factories.User)
	other := client.Create(factories.User)

	mine := tenantItem{Title: "Item do Time A"}
	if err := tenancy.Create(client.ActingAs(&first).Context(), &mine); err != nil {
		t.Fatalf("create first item: %v", err)
	}

	theirs := tenantItem{Title: "Segredo do Time B"}
	if err := tenancy.Create(client.ActingAs(&other).Context(), &theirs); err != nil {
		t.Fatalf("create other item: %v", err)
	}

	client.ActingAs(&first).
		GetJSON("/_test/items").
		AssertOK().
		AssertJSONCount("items", 1).
		AssertJSONPath("items.0.id", mine.ID).
		AssertJSONPath("items.0.title", "Item do Time A")

	client.ActingAs(&first).
		GetJSON(fmt.Sprintf("/_test/items/%d", theirs.ID)).
		AssertNotFound()

	// Unauthenticated direct Query returns 0 records.
	unauthItems, err := tenancy.Query[tenantItem](client.Context(), nil).Get(client.Context())
	if err != nil {
		t.Fatalf("unauthenticated tenancy.Query: %v", err)
	}
	if len(unauthItems) != 0 {
		t.Fatalf("expected 0 items without auth user, got %d", len(unauthItems))
	}
}

func TestTenantCannotUpdateOrDeleteOtherTenantRecords(t *testing.T) {
	client := newTenantIsolationClient(t)
	first := client.Create(factories.User)
	other := client.Create(factories.User)

	theirs := tenantItem{Title: "Original B"}
	if err := tenancy.Create(client.ActingAs(&other).Context(), &theirs); err != nil {
		t.Fatalf("create other item: %v", err)
	}

	client.ActingAs(&first).
		PatchJSON(fmt.Sprintf("/_test/items/%d", theirs.ID), map[string]any{
			"title":   "Invasão",
			"user_id": first.ID,
		}).
		AssertNotFound()

	client.ActingAs(&first).
		DeleteJSON(fmt.Sprintf("/_test/items/%d", theirs.ID)).
		AssertNotFound()

	stillTheirs, err := tenancy.FindByID[tenantItem](client.ActingAs(&other).Context(), theirs.ID)
	if err != nil {
		t.Fatalf("find other item as owner: %v", err)
	}
	if stillTheirs.Title != "Original B" || stillTheirs.UserID != other.ID {
		t.Fatalf("other tenant record mutated: %+v", stillTheirs)
	}
}

func TestTenantCreateAndUpdateIgnoreUserIDFromInput(t *testing.T) {
	client := newTenantIsolationClient(t)
	first := client.Create(factories.User)
	other := client.Create(factories.User)

	created := client.ActingAs(&first).
		PostJSON("/_test/items", map[string]any{
			"user_id": other.ID,
			"title":   "Forçado para A",
		}).
		AssertCreated().
		AssertJSONPath("user_id", first.ID).
		JSON[tenantItem]()

	if created.UserID != first.ID {
		t.Fatalf("created UserID = %d, want %d", created.UserID, first.ID)
	}

	// Updating own item cannot reassign user_id to another tenant.
	client.ActingAs(&first).
		PatchJSON(fmt.Sprintf("/_test/items/%d", created.ID), map[string]any{
			"user_id": other.ID,
			"title":   "Atualizado para A",
		}).
		AssertOK().
		AssertJSONPath("user_id", first.ID).
		AssertJSONPath("title", "Atualizado para A")
}

func TestTenantQueryOrWhereDoesNotLeakOtherTenants(t *testing.T) {
	client := newTenantIsolationClient(t)
	first := client.Create(factories.User)
	other := client.Create(factories.User)

	mine := tenantItem{Title: "Item do Time A"}
	if err := tenancy.Create(client.ActingAs(&first).Context(), &mine); err != nil {
		t.Fatalf("create first item: %v", err)
	}

	theirs := tenantItem{Title: "Segredo do Time B"}
	if err := tenancy.Create(client.ActingAs(&other).Context(), &theirs); err != nil {
		t.Fatalf("create other item: %v", err)
	}

	ctxA := client.ActingAs(&first).Context()

	items, err := tenancy.Query[tenantItem](ctxA, func(q *model.Builder[tenantItem]) *model.Builder[tenantItem] {
		return q.WhereEq("title", mine.Title).OrWhereEq("title", theirs.Title)
	}).Get(ctxA)
	if err != nil {
		t.Fatalf("tenancy.Query with OrWhereEq: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("tenancy leak: got %d items, want 1 (%+v)", len(items), items)
	}
	if items[0].ID != mine.ID || items[0].UserID != first.ID || items[0].Title != mine.Title {
		t.Fatalf("unexpected item returned: %+v", items[0])
	}

	onlyOtherTitle, err := tenancy.Query[tenantItem](ctxA, func(q *model.Builder[tenantItem]) *model.Builder[tenantItem] {
		return q.OrWhereEq("title", theirs.Title)
	}).Get(ctxA)
	if err != nil {
		t.Fatalf("tenancy.Query with isolated OrWhereEq: %v", err)
	}
	if len(onlyOtherTitle) != 0 {
		t.Fatalf("tenancy leak on isolated OrWhereEq: got %d items, want 0 (%+v)", len(onlyOtherTitle), onlyOtherTitle)
	}
}

type badAllowlistItem struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (badAllowlistItem) TableName() string {
	return "tenant_items"
}

func (i *badAllowlistItem) SetUserID(userID int64) {
	i.UserID = userID
}

func (badAllowlistItem) UpdatableColumns() []string {
	// Intentionally misconfigured to verify tenancy.Update still blocks id/created_at/user_id/updated_at.
	return []string{"id", "created_at", "user_id", "updated_at", "title"}
}

func TestTenancyUpdateAllowlist(t *testing.T) {
	client := newTenantIsolationClient(t)
	owner := client.Create(factories.User)
	other := client.Create(factories.User)
	ctx := client.ActingAs(&owner).Context()

	item := tenantItem{Title: "Original"}
	if err := tenancy.Create(ctx, &item); err != nil {
		t.Fatalf("create item: %v", err)
	}

	// Valid column succeeds and silently discards user_id.
	affected, err := tenancy.Update[tenantItem](ctx, item.ID, db.Values{
		"title":   "Permitido",
		"user_id": other.ID,
	})
	if err != nil {
		t.Fatalf("valid update failed: %v", err)
	}
	if affected != 1 {
		t.Fatalf("affected = %d, want 1", affected)
	}
	reloaded, err := tenancy.FindByID[tenantItem](ctx, item.ID)
	if err != nil {
		t.Fatalf("reload item: %v", err)
	}
	if reloaded.Title != "Permitido" || reloaded.UserID != owner.ID {
		t.Fatalf("unexpected reloaded item: %+v", reloaded)
	}

	// user_id alone is silently discarded and does not mutate the owner.
	affected, err = tenancy.Update[tenantItem](ctx, item.ID, db.Values{"user_id": other.ID})
	if err != nil {
		t.Fatalf("user_id-only update returned error: %v", err)
	}
	if affected != 0 {
		t.Fatalf("user_id-only affected = %d, want 0", affected)
	}

	// Protected and unknown columns are rejected with ErrColumnNotAllowed.
	for _, col := range []string{"id", "created_at", "updated_at", "unknown_col"} {
		affected, err := tenancy.Update[tenantItem](ctx, item.ID, db.Values{col: "x"})
		if !errors.Is(err, tenancy.ErrColumnNotAllowed) {
			t.Fatalf("column %q: err = %v, want ErrColumnNotAllowed", col, err)
		}
		if affected != 0 {
			t.Fatalf("column %q: affected = %d, want 0", col, affected)
		}
	}

	// Defense in depth: even if a model mistakenly puts id/created_at/user_id/updated_at in UpdatableColumns,
	// tenancy.Update still blocks id/created_at/updated_at and strips user_id.
	for _, col := range []string{"id", "created_at", "updated_at"} {
		if _, err := tenancy.Update[badAllowlistItem](ctx, item.ID, db.Values{col: 123}); !errors.Is(err, tenancy.ErrColumnNotAllowed) {
			t.Fatalf("badAllowlistItem column %q: err = %v, want ErrColumnNotAllowed", col, err)
		}
	}
	if _, err := tenancy.Update[badAllowlistItem](ctx, item.ID, db.Values{"user_id": other.ID, "title": "Seguro"}); err != nil {
		t.Fatalf("badAllowlistItem safe update: %v", err)
	}
	afterDefense, err := tenancy.FindByID[tenantItem](ctx, item.ID)
	if err != nil {
		t.Fatalf("reload after defense check: %v", err)
	}
	if afterDefense.UserID != owner.ID || afterDefense.Title != "Seguro" {
		t.Fatalf("defense-in-depth failed: %+v", afterDefense)
	}
}

type tenantEventNote struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	EventID   int64     `json:"event_id"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (tenantEventNote) TableName() string          { return "tenant_event_notes" }
func (n *tenantEventNote) SetUserID(userID int64)  { n.UserID = userID }
func (tenantEventNote) UpdatableColumns() []string { return []string{"event_id", "note"} }
func (tenantEventNote) TenantRefs() map[string]string {
	return map[string]string{"event_id": "championship_game_events"}
}

func TestTenancyRejectsForeignKeyToSoftDeletedRecord(t *testing.T) {
	client := tests.New(t)
	if err := schema.Create(client.Context(), "tenant_event_notes", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.ForeignID("event_id").References("championship_game_events").CascadeOnDelete()
		table.String("note")
		table.Timestamps()
	}); err != nil {
		t.Fatalf("create tenant_event_notes table: %v", err)
	}

	owner := client.Create(factories.User)
	ctx := client.ActingAs(&owner).Context()

	champ := client.Create(factories.Championship.For("user", owner))
	game := client.Create(factories.ChampionshipGame.For("championship", champ), func(g *models.ChampionshipGame) {
		g.UserID = owner.ID
	})
	activeEv := client.Create(factories.ChampionshipGameEvent.For("game", game), func(e *models.ChampionshipGameEvent) {
		e.UserID = owner.ID
		e.ChampionshipID = champ.ID
	})
	deletedEv := client.Create(factories.ChampionshipGameEvent.For("game", game), func(e *models.ChampionshipGameEvent) {
		e.UserID = owner.ID
		e.ChampionshipID = champ.ID
	})

	// Active event reference works on Create.
	note := tenantEventNote{EventID: activeEv.ID, Note: "ativo"}
	if err := tenancy.Create(ctx, &note); err != nil {
		t.Fatalf("create note for active event: %v", err)
	}

	// Soft-delete deletedEv via tenancy.Delete.
	if affected, err := tenancy.Delete[models.ChampionshipGameEvent](ctx, deletedEv.ID); err != nil || affected != 1 {
		t.Fatalf("soft-delete event: affected=%d err=%v", affected, err)
	}

	// Create referencing soft-deleted event must fail with ErrCrossTenantReference and write nothing.
	badNote := tenantEventNote{EventID: deletedEv.ID, Note: "apontando para deletado"}
	if err := tenancy.Create(ctx, &badNote); !errors.Is(err, tenancy.ErrCrossTenantReference) {
		t.Fatalf("Create referencing soft-deleted event: err=%v, want ErrCrossTenantReference", err)
	}
	count, err := tenancy.Query[tenantEventNote](ctx, nil).Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("expected 1 note after rejected Create, got count=%d err=%v", count, err)
	}

	// Update referencing soft-deleted event must also fail with ErrCrossTenantReference and leave note untouched.
	affected, err := tenancy.Update[tenantEventNote](ctx, note.ID, db.Values{"event_id": deletedEv.ID, "note": "mutado"})
	if !errors.Is(err, tenancy.ErrCrossTenantReference) {
		t.Fatalf("Update referencing soft-deleted event: err=%v, want ErrCrossTenantReference", err)
	}
	if affected != 0 {
		t.Fatalf("rejected Update affected=%d, want 0", affected)
	}
	reloaded, err := tenancy.FindByID[tenantEventNote](ctx, note.ID)
	if err != nil {
		t.Fatalf("reload note: %v", err)
	}
	if reloaded.EventID != activeEv.ID || reloaded.Note != "ativo" {
		t.Fatalf("note mutated after rejected Update: %+v", reloaded)
	}
}

func TestHandlersDoNotBypassTenancy(t *testing.T) {
	// Verify AST detector itself catches model.* and db.* violations.
	badSrc := `package bad
import (
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"
	"app/models"
)
func Show(r *web.Request) {
	_, _ = model.FromRoute[models.User](r, "user")
	_, _ = model.Query[models.User]().Get(r)
	_, _ = model.Find[models.User](r, 1)
	_, _ = model.Delete[models.User](r, 1)
	_ = db.Table("users")
	_, _ = model.Find[models.User](r, 2) // tenancy:public
}
`
	fset := token.NewFileSet()
	badAST, err := parser.ParseFile(fset, "bad.go", badSrc, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse self-check snippet: %v", err)
	}
	violations := checkHandlersTenancyAST(fset, badAST, badSrc)
	if len(violations) != 5 {
		t.Fatalf("expected 5 self-check violations, got %d: %v", len(violations), violations)
	}
	joined := strings.Join(violations, "\n")
	for _, want := range []string{"model.FromRoute", "model.Query", "model.Find", "model.Delete", "db.Table"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected self-check violations to contain %q, got:\n%s", want, joined)
		}
	}

	// Verify db.* calls are caught even when go.laravel.com/model is not imported.
	dbOnlySrc := `package bad
import (
	"context"
	sqldb "go.laravel.com/db"
)
func RawLeak(ctx context.Context) {
	_ = sqldb.Table("users")
	_ = sqldb.Raw("select 1")
}
`
	dbFset := token.NewFileSet()
	dbAST, err := parser.ParseFile(dbFset, "db_only.go", dbOnlySrc, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse db-only self-check snippet: %v", err)
	}
	dbViolations := checkHandlersTenancyAST(dbFset, dbAST, dbOnlySrc)
	if len(dbViolations) != 2 {
		t.Fatalf("expected 2 db-only self-check violations, got %d: %v", len(dbViolations), dbViolations)
	}
	dbJoined := strings.Join(dbViolations, "\n")
	for _, want := range []string{"sqldb.Table", "sqldb.Raw"} {
		if !strings.Contains(dbJoined, want) {
			t.Fatalf("expected db-only self-check violations to contain %q, got:\n%s", want, dbJoined)
		}
	}

	root := findRepoRoot(t)
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if path == root {
				return nil
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			name := d.Name()
			if strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || name == "storage" {
				return fs.SkipDir
			}
			switch rel {
			case "tenancy", "models", "database":
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		src := string(raw)
		fileSet := token.NewFileSet()
		parsed, parseErr := parser.ParseFile(fileSet, path, src, parser.ParseComments)
		if parseErr != nil {
			return parseErr
		}
		for _, v := range checkHandlersTenancyAST(fileSet, parsed, src) {
			t.Errorf("%s: %s", path, v)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repo: %v", err)
	}
}

func checkHandlersTenancyAST(fset *token.FileSet, file *ast.File, src string) []string {
	modelAliases := map[string]bool{}
	dbAliases := map[string]bool{}
	for _, imp := range file.Imports {
		importPath := strings.Trim(imp.Path.Value, `"`)
		switch importPath {
		case "go.laravel.com/model":
			name := "model"
			if imp.Name != nil {
				name = imp.Name.Name
			}
			if name != "_" && name != "." {
				modelAliases[name] = true
			}
		case "go.laravel.com/db":
			name := "db"
			if imp.Name != nil {
				name = imp.Name.Name
			}
			if name != "_" && name != "." {
				dbAliases[name] = true
			}
		}
	}
	if len(modelAliases) == 0 && len(dbAliases) == 0 {
		return nil
	}

	lines := strings.Split(src, "\n")
	var violations []string
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel := unwrapSelector(call.Fun)
		if sel == nil {
			return true
		}
		pkgIdent, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}

		forbidden := false
		switch {
		case modelAliases[pkgIdent.Name]:
			switch sel.Sel.Name {
			case "FromRoute", "FromRouteBy", "Query",
				"Find", "FindMany", "Exists",
				"Update", "Delete", "Destroy",
				"Save", "Upsert", "Increment", "Related":
				forbidden = true
			}
		case dbAliases[pkgIdent.Name]:
			switch sel.Sel.Name {
			case "Table", "Raw", "Exec", "Rows", "SelectInto", "SelectOneInto":
				forbidden = true
			}
		}
		if !forbidden {
			return true
		}

		line := fset.Position(call.Pos()).Line
		if line > 0 && line <= len(lines) && strings.Contains(lines[line-1], "tenancy:public") {
			return true
		}
		violations = append(violations, fmt.Sprintf("line %d calls %s.%s directly; use app/tenancy instead (or mark // tenancy:public if intentionally public)", line, pkgIdent.Name, sel.Sel.Name))
		return true
	})

	return violations
}

func unwrapSelector(expr ast.Expr) *ast.SelectorExpr {
	switch fn := expr.(type) {
	case *ast.SelectorExpr:
		return fn
	case *ast.IndexExpr:
		if sel, ok := fn.X.(*ast.SelectorExpr); ok {
			return sel
		}
	case *ast.IndexListExpr:
		if sel, ok := fn.X.(*ast.SelectorExpr); ok {
			return sel
		}
	}
	return nil
}

// Keep unused context import guard unnecessary; ensure tests.New reference works.
var _ = context.Background
var _ = tests.New
var _ = laravel.Options{}
