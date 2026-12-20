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
	"reflect"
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
			"APP_NAME":             "Hockey Game",
			"APP_ENV":              "testing",
			"APP_DEBUG":            "true",
			"BCRYPT_ROUNDS":        "4",
			"BROADCAST_CONNECTION": "discard",
			"CACHE_STORE":          "memory",
			"DATABASE_URL":         tests.DatabaseURL(),
			"DEMO_SEED_ALLOW":      "",
			"DEMO_SEED_PASSWORD":   "",
			"FEATURE_STORE":        "memory",
			"INERTIA_SSR":          "false",
			"MAIL_MAILER":          "log",
			"OTEL_SDK_DISABLED":    "true",
			"PUBLIC_DISK_ROOT":     "",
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

	items, err := tenancy.Query[tenantItem](ctxA, func(q *tenancy.Filter[tenantItem]) *tenancy.Filter[tenantItem] {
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

	onlyOtherTitle, err := tenancy.Query[tenantItem](ctxA, func(q *tenancy.Filter[tenantItem]) *tenancy.Filter[tenantItem] {
		return q.OrWhereEq("title", theirs.Title)
	}).Get(ctxA)
	if err != nil {
		t.Fatalf("tenancy.Query with isolated OrWhereEq: %v", err)
	}
	if len(onlyOtherTitle) != 0 {
		t.Fatalf("tenancy leak on isolated OrWhereEq: got %d items, want 0 (%+v)", len(onlyOtherTitle), onlyOtherTitle)
	}

	nestedGroupItems, err := tenancy.Query[tenantItem](ctxA, func(q *tenancy.Filter[tenantItem]) *tenancy.Filter[tenantItem] {
		return q.WhereGroup(func(sub *tenancy.Filter[tenantItem]) *tenancy.Filter[tenantItem] {
			return sub.WhereEq("title", mine.Title).OrWhereEq("title", theirs.Title)
		})
	}).Get(ctxA)
	if err != nil {
		t.Fatalf("tenancy.Query with nested WhereGroup: %v", err)
	}
	if len(nestedGroupItems) != 1 || nestedGroupItems[0].ID != mine.ID {
		t.Fatalf("tenancy leak on nested WhereGroup: got %d items (%+v)", len(nestedGroupItems), nestedGroupItems)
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

	champ := client.Create(factories.Championship.For(owner, "user"))
	game := client.Create(factories.ChampionshipGame.For(champ, "championship"), func(g *models.ChampionshipGame) {
		g.UserID = owner.ID
	})
	activeEv := client.Create(factories.ChampionshipGameEvent.For(game, "game"), func(e *models.ChampionshipGameEvent) {
		e.UserID = owner.ID
		e.ChampionshipID = champ.ID
	})
	deletedEv := client.Create(factories.ChampionshipGameEvent.For(game, "game"), func(e *models.ChampionshipGameEvent) {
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

func TestTenancyUpdateWhereAndUpdateCurrentUser(t *testing.T) {
	client := newTenantIsolationClient(t)
	userA := client.Create(factories.User)
	userB := client.Create(factories.User)
	ctxA := client.ActingAs(&userA).Context()
	ctxB := client.ActingAs(&userB).Context()

	a1 := tenantItem{Title: "A1"}
	a2 := tenantItem{Title: "A2"}
	b1 := tenantItem{Title: "B1"}
	if err := tenancy.Create(ctxA, &a1); err != nil {
		t.Fatalf("create a1: %v", err)
	}
	if err := tenancy.Create(ctxA, &a2); err != nil {
		t.Fatalf("create a2: %v", err)
	}
	if err := tenancy.Create(ctxB, &b1); err != nil {
		t.Fatalf("create b1: %v", err)
	}

	// UpdateWhere with OrWhereEq must still stay scoped to userA.
	affected, err := tenancy.UpdateWhere[tenantItem](ctxA, func(q *tenancy.Filter[tenantItem]) *tenancy.Filter[tenantItem] {
		return q.WhereEq("title", "A1").OrWhereEq("title", "B1")
	}, db.Values{"title": "Atualizado A"})
	if err != nil {
		t.Fatalf("UpdateWhere: %v", err)
	}
	if affected != 1 {
		t.Fatalf("UpdateWhere affected=%d, want 1", affected)
	}

	reloadedB, _ := tenancy.FindByID[tenantItem](ctxB, b1.ID)
	if reloadedB.Title != "B1" {
		t.Fatalf("UpdateWhere leaked into tenant B: %+v", reloadedB)
	}

	// UpdateWhere rejects forbidden columns.
	if _, err := tenancy.UpdateWhere[tenantItem](ctxA, nil, db.Values{"id": 999}); !errors.Is(err, tenancy.ErrColumnNotAllowed) {
		t.Fatalf("UpdateWhere id: err=%v, want ErrColumnNotAllowed", err)
	}

	// UpdateCurrentUser updates allowed profile fields and rejects password/id.
	if err := tenancy.UpdateCurrentUser(ctxA, db.Values{"name": "Novo Time A"}); err != nil {
		t.Fatalf("UpdateCurrentUser valid: %v", err)
	}
	freshA, err := model.Find[models.User](ctxA, userA.ID)
	if err != nil {
		t.Fatalf("reload userA: %v", err)
	}
	if freshA.Name != "Novo Time A" {
		t.Fatalf("updated name=%q, want %q", freshA.Name, "Novo Time A")
	}
	if err := tenancy.UpdateCurrentUser(ctxA, db.Values{"password": "hacked"}); !errors.Is(err, tenancy.ErrColumnNotAllowed) {
		t.Fatalf("UpdateCurrentUser password: err=%v, want ErrColumnNotAllowed", err)
	}
	if err := tenancy.UpdateCurrentUser(ctxA, db.Values{"id": userB.ID}); !errors.Is(err, tenancy.ErrColumnNotAllowed) {
		t.Fatalf("UpdateCurrentUser id: err=%v, want ErrColumnNotAllowed", err)
	}
}

func TestTenancyDeleteWhereAndHasForeignIDs(t *testing.T) {
	client := newTenantIsolationClient(t)
	userA := client.Create(factories.User)
	userB := client.Create(factories.User)
	ctxA := client.ActingAs(&userA).Context()
	ctxB := client.ActingAs(&userB).Context()

	// Unauthenticated calls must fail with ErrUnauthenticated.
	if _, err := tenancy.DeleteWhere[tenantItem](client.Context(), nil); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("unauthenticated DeleteWhere: err=%v, want ErrUnauthenticated", err)
	}
	if _, err := tenancy.HasForeignIDs[models.Player](client.Context(), []int64{1}); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("unauthenticated HasForeignIDs: err=%v, want ErrUnauthenticated", err)
	}

	// DeleteWhere with OrWhereEq must stay scoped to userA.
	a1 := tenantItem{Title: "Keep A"}
	a2 := tenantItem{Title: "Drop A"}
	b1 := tenantItem{Title: "Secret B"}
	for _, it := range []*tenantItem{&a1, &a2} {
		if err := tenancy.Create(ctxA, it); err != nil {
			t.Fatalf("create A item: %v", err)
		}
	}
	if err := tenancy.Create(ctxB, &b1); err != nil {
		t.Fatalf("create B item: %v", err)
	}

	deleted, err := tenancy.DeleteWhere[tenantItem](ctxA, func(q *tenancy.Filter[tenantItem]) *tenancy.Filter[tenantItem] {
		return q.WhereEq("title", "Drop A").OrWhereEq("title", "Secret B")
	})
	if err != nil {
		t.Fatalf("DeleteWhere hard-delete: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("DeleteWhere affected=%d, want 1", deleted)
	}
	if _, err := tenancy.FindByID[tenantItem](ctxA, a1.ID); err != nil {
		t.Fatalf("expected Keep A to survive: %v", err)
	}
	if _, err := tenancy.FindByID[tenantItem](ctxA, a2.ID); !db.IsNotFound(err) {
		t.Fatalf("expected Drop A to be deleted, err=%v", err)
	}
	if stillB, err := tenancy.FindByID[tenantItem](ctxB, b1.ID); err != nil || stillB.Title != "Secret B" {
		t.Fatalf("DeleteWhere leaked to tenant B: stillB=%+v err=%v", stillB, err)
	}

	// DeleteWhere on SoftDeletes model soft-deletes only own non-deleted rows.
	champA := client.Create(factories.Championship.For(userA, "user"))
	gameA := client.Create(factories.ChampionshipGame.For(champA, "championship"), func(g *models.ChampionshipGame) {
		g.UserID = userA.ID
	})
	evA := client.Create(factories.ChampionshipGameEvent.For(gameA, "game"), func(e *models.ChampionshipGameEvent) {
		e.UserID = userA.ID
		e.ChampionshipID = champA.ID
	})
	champB := client.Create(factories.Championship.For(userB, "user"))
	gameB := client.Create(factories.ChampionshipGame.For(champB, "championship"), func(g *models.ChampionshipGame) {
		g.UserID = userB.ID
	})
	evB := client.Create(factories.ChampionshipGameEvent.For(gameB, "game"), func(e *models.ChampionshipGameEvent) {
		e.UserID = userB.ID
		e.ChampionshipID = champB.ID
	})

	sdCount, err := tenancy.DeleteWhere[models.ChampionshipGameEvent](ctxA, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereIn("id", []int64{evA.ID, evB.ID})
	})
	if err != nil {
		t.Fatalf("DeleteWhere SoftDeletes: %v", err)
	}
	if sdCount != 1 {
		t.Fatalf("DeleteWhere SoftDeletes count=%d, want 1", sdCount)
	}
	if _, err := tenancy.FindByID[models.ChampionshipGameEvent](ctxA, evA.ID); !db.IsNotFound(err) {
		t.Fatalf("expected evA soft-deleted, err=%v", err)
	}
	trashedA, err := tenancy.QueryWithTrashed[models.ChampionshipGameEvent](ctxA, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("id", evA.ID)
	}).Get(ctxA)
	if err != nil || len(trashedA) != 1 || trashedA[0].DeletedAt == nil {
		t.Fatalf("expected evA soft-deleted (not hard-deleted), got %+v err=%v", trashedA, err)
	}
	if _, err := tenancy.FindByID[models.ChampionshipGameEvent](ctxB, evB.ID); err != nil {
		t.Fatalf("expected evB untouched: %v", err)
	}

	// HasForeignIDs: own active/archived + non-existent = false; foreign active or archived = true.
	ownActive := client.Create(factories.Player.For(userA, "user"), func(p *models.Player) { p.JerseyNumber = 1 })
	now := client.Now()
	ownArchived := client.Create(factories.Player.For(userA, "user"), func(p *models.Player) {
		p.JerseyNumber = 2
		p.ArchivedAt = &now
		p.Present = false
	})
	foreignActive := client.Create(factories.Player.For(userB, "user"), func(p *models.Player) { p.JerseyNumber = 1 })
	foreignArchived := client.Create(factories.Player.For(userB, "user"), func(p *models.Player) {
		p.JerseyNumber = 2
		p.ArchivedAt = &now
		p.Present = false
	})

	if has, err := tenancy.HasForeignIDs[models.Player](ctxA, nil); err != nil || has {
		t.Fatalf("empty ids: has=%v err=%v", has, err)
	}
	if has, err := tenancy.HasForeignIDs[models.Player](ctxA, []int64{ownActive.ID, ownArchived.ID, 999999}); err != nil || has {
		t.Fatalf("own + nonexistent ids: has=%v err=%v, want false", has, err)
	}
	if has, err := tenancy.HasForeignIDs[models.Player](ctxA, []int64{ownActive.ID, foreignActive.ID}); err != nil || !has {
		t.Fatalf("foreign active id: has=%v err=%v, want true", has, err)
	}
	if has, err := tenancy.HasForeignIDs[models.Player](ctxA, []int64{foreignArchived.ID}); err != nil || !has {
		t.Fatalf("foreign archived id: has=%v err=%v, want true", has, err)
	}
}

func TestTenancyReaderExposesNoWriteOrFilterMethods(t *testing.T) {
	readerType := reflect.TypeFor[*tenancy.Reader[models.Player]]()
	builderType := reflect.TypeFor[*model.Builder[models.Player]]()
	queryType := reflect.TypeFor[*db.Query]()

	forbiddenNames := map[string]bool{
		"Update": true, "Delete": true, "ForceDelete": true,
		"Upsert": true, "UpsertSet": true, "Increment": true, "Decrement": true,
		"Insert": true, "InsertOrIgnore": true, "InsertGetID": true, "InsertUsing": true,
		"InsertReturning": true, "UpdateOrInsert": true, "UpdateReturning": true,
		"DeleteReturning": true, "Truncate": true, "Create": true, "Save": true,
		"Destroy": true, "ToSQL": true, "Builder": true, "Query": true,
		"FromRoute": true, "FromRouteBy": true, "Find": true, "FindMany": true, "Sole": true,
	}

	present := make(map[string]bool, readerType.NumMethod())
	for i := range readerType.NumMethod() {
		m := readerType.Method(i)
		present[m.Name] = true

		if forbiddenNames[m.Name] {
			t.Fatalf("tenancy.Reader must not expose write/unsafe method %s", m.Name)
		}
		for _, prefix := range []string{"Where", "OrWhere", "OrHas", "OrDoesntHave", "OrHaving", "Raw", "Join", "Lock"} {
			if strings.HasPrefix(m.Name, prefix) {
				t.Fatalf("tenancy.Reader must not expose post-scope filter/raw method %s", m.Name)
			}
		}
		if strings.Contains(m.Name, "Raw") {
			t.Fatalf("tenancy.Reader must not expose raw method %s", m.Name)
		}

		for outIdx := range m.Type.NumOut() {
			ret := m.Type.Out(outIdx)
			if ret == builderType || ret == queryType {
				t.Fatalf("tenancy.Reader.%s returns raw %v, leaking unscoped builder", m.Name, ret)
			}
		}
	}

	for _, wantRead := range []string{"Select", "OrderBy", "OrderByDesc", "Limit", "Offset", "With", "WithCount", "Get", "First", "Count", "Exists", "Paginate"} {
		if !present[wantRead] {
			t.Fatalf("expected tenancy.Reader to expose safe read method %s", wantRead)
		}
	}
}

func TestTenancyFilterExposesNoWriteOrRawMethods(t *testing.T) {
	filterType := reflect.TypeFor[*tenancy.Filter[models.Player]]()
	builderType := reflect.TypeFor[*model.Builder[models.Player]]()
	queryType := reflect.TypeFor[*db.Query]()
	groupCallbackType := reflect.TypeFor[func(*tenancy.Filter[models.Player]) *tenancy.Filter[models.Player]]()

	forbiddenNames := map[string]bool{
		"Update": true, "Delete": true, "ForceDelete": true,
		"Upsert": true, "UpsertSet": true, "Increment": true, "Decrement": true,
		"Insert": true, "InsertOrIgnore": true, "InsertGetID": true, "InsertUsing": true,
		"InsertReturning": true, "UpdateOrInsert": true, "UpdateReturning": true,
		"DeleteReturning": true, "Truncate": true, "Create": true, "Save": true,
		"Destroy": true, "ToSQL": true, "Builder": true, "Query": true,
		"FromRoute": true, "FromRouteBy": true, "Find": true, "FindMany": true, "Sole": true,
		"Get": true, "First": true, "Count": true, "Exists": true, "Paginate": true,
		"Select": true, "With": true, "WithCount": true, "OrderBy": true, "OrderByDesc": true,
		"Limit": true, "Offset": true, "Scope": true,
		"WhereExists": true, "WhereNotExists": true, "WhereSub": true,
	}

	present := make(map[string]bool, filterType.NumMethod())
	for i := range filterType.NumMethod() {
		m := filterType.Method(i)
		present[m.Name] = true

		if forbiddenNames[m.Name] {
			t.Fatalf("tenancy.Filter must not expose write/exec/raw method %s", m.Name)
		}
		for _, prefix := range []string{"Raw", "Join", "Lock"} {
			if strings.HasPrefix(m.Name, prefix) {
				t.Fatalf("tenancy.Filter must not expose method %s", m.Name)
			}
		}
		if strings.Contains(m.Name, "Raw") {
			t.Fatalf("tenancy.Filter must not expose raw SQL method %s", m.Name)
		}

		for inIdx := 1; inIdx < m.Type.NumIn(); inIdx++ {
			arg := m.Type.In(inIdx)
			if arg == builderType || arg == queryType {
				t.Fatalf("tenancy.Filter.%s accepts raw %v, leaking unscoped builder", m.Name, arg)
			}
		}
		for outIdx := range m.Type.NumOut() {
			ret := m.Type.Out(outIdx)
			if ret == builderType || ret == queryType {
				t.Fatalf("tenancy.Filter.%s returns raw %v, leaking unscoped builder", m.Name, ret)
			}
		}
	}

	for _, groupMethod := range []string{"WhereGroup", "OrWhereGroup"} {
		m, ok := filterType.MethodByName(groupMethod)
		if !ok {
			t.Fatalf("expected tenancy.Filter to expose %s", groupMethod)
		}
		if m.Type.NumIn() != 2 || m.Type.In(1) != groupCallbackType {
			t.Fatalf("tenancy.Filter.%s parameter type = %v, want %v", groupMethod, m.Type.In(1), groupCallbackType)
		}
	}

	for _, wantPred := range []string{"Where", "WhereEq", "OrWhereEq", "WhereIn", "WhereNull", "WhereNotNull", "WhereGroup", "OrWhereGroup"} {
		if !present[wantPred] {
			t.Fatalf("expected tenancy.Filter to expose predicate method %s", wantPred)
		}
	}
}

const forbiddenTenancyMarker = "tenancy:" + "public"

func TestForbiddenTenancyMarkerAbsentRepoWide(t *testing.T) {
	syntheticRoot := t.TempDir()
	mustHitDirs := []string{"tenancy", "models", "database/seeders", "tests/feature", "handlers"}
	for _, dir := range mustHitDirs {
		if err := os.MkdirAll(filepath.Join(syntheticRoot, dir), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	skippedDirs := []string{".git", "node_modules", "vendor", "storage"}
	for _, dir := range skippedDirs {
		if err := os.MkdirAll(filepath.Join(syntheticRoot, dir), 0o755); err != nil {
			t.Fatalf("mkdir skipped %s: %v", dir, err)
		}
		if err := os.WriteFile(filepath.Join(syntheticRoot, dir, "ignored.go"), []byte("// "+forbiddenTenancyMarker+"\n"), 0o644); err != nil {
			t.Fatalf("write skipped fixture: %v", err)
		}
	}

	fixtures := []struct {
		rel     string
		content string
	}{
		{"tenancy/maintenance.go", "package tenancy\n// " + forbiddenTenancyMarker + "\n"},
		{"models/player.go", "package models\n// " + forbiddenTenancyMarker + "\n"},
		{"database/seeders/demo.go", "package seeders\n// " + forbiddenTenancyMarker + "\n"},
		{"tests/feature/sample_test.go", "package feature_test\n// " + forbiddenTenancyMarker + "\n"},
		{"handlers/leak.go", "package handlers\nfunc f() {}\n// " + forbiddenTenancyMarker + "\n"},
	}
	for _, fx := range fixtures {
		if err := os.WriteFile(filepath.Join(syntheticRoot, fx.rel), []byte(fx.content), 0o644); err != nil {
			t.Fatalf("write fixture %s: %v", fx.rel, err)
		}
	}

	synHits, err := lintForbiddenTenancyMarkerRepoWide(syntheticRoot)
	if err != nil {
		t.Fatalf("walk synthetic marker root: %v", err)
	}
	if len(synHits) != len(fixtures) {
		t.Fatalf("expected %d synthetic marker hits, got %d: %v", len(fixtures), len(synHits), synHits)
	}
	synJoined := strings.Join(synHits, "\n")
	for _, want := range []string{
		"tenancy/maintenance.go:2:",
		"models/player.go:2:",
		"database/seeders/demo.go:2:",
		"tests/feature/sample_test.go:2:",
		"handlers/leak.go:3:",
	} {
		if !strings.Contains(synJoined, want) {
			t.Fatalf("expected synthetic marker hits to contain %q, got:\n%s", want, synJoined)
		}
	}

	root := findRepoRoot(t)
	hits, err := lintForbiddenTenancyMarkerRepoWide(root)
	if err != nil {
		t.Fatalf("walk repo for forbidden marker: %v", err)
	}
	for _, h := range hits {
		t.Error(h)
	}
}

func lintForbiddenTenancyMarkerRepoWide(root string) ([]string, error) {
	var hits []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if path == root {
				return nil
			}
			name := d.Name()
			if strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || name == "storage" {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}

		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		relSlash := filepath.ToSlash(rel)
		lines := strings.Split(string(raw), "\n")
		for idx, lineText := range lines {
			if strings.Contains(lineText, forbiddenTenancyMarker) {
				hits = append(hits, fmt.Sprintf("%s:%d: forbidden marker %s; use typed APIs in app/tenancy instead", relSlash, idx+1, forbiddenTenancyMarker))
			}
		}
		return nil
	})
	return hits, err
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
	_, _ = model.Find[models.User](r, 2) // ` + forbiddenTenancyMarker + `
}
`
	fset := token.NewFileSet()
	badAST, err := parser.ParseFile(fset, "bad.go", badSrc, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse self-check snippet: %v", err)
	}
	violations := checkHandlersTenancyAST(fset, badAST, badSrc)
	if len(violations) != 7 {
		t.Fatalf("expected 7 self-check violations (including forbidden %s marker), got %d: %v", forbiddenTenancyMarker, len(violations), violations)
	}
	joined := strings.Join(violations, "\n")
	for _, want := range []string{"model.FromRoute", "model.Query", "model.Find", "model.Delete", "db.Table", forbiddenTenancyMarker} {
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

	// Verify G1/B2 filter/reader mutation methods are caught while disk.Delete stays allowed.
	builderLeakSrc := `package bad
import (
	"go.laravel.com/storage"
	"go.laravel.com/web"
	"app/models"
	"app/tenancy"
)
func LeakViaBuilder(r *web.Request) {
	_, _ = tenancy.Query[models.Player](r, nil).Update(r, nil)
	q := tenancy.Query[models.Player](r, nil)
	_, _ = q.Delete(r)
	_, _ = tenancy.Query[models.Player](r, func(b *tenancy.Filter[models.Player]) *tenancy.Filter[models.Player] {
		_, _ = b.Update(r, nil)
		return b
	}).Get(r)
	_, _ = tenancy.UpdateWhere[models.Player](r, func(b *tenancy.Filter[models.Player]) *tenancy.Filter[models.Player] {
		_, _ = b.Delete(r)
		return b
	}, nil)
	disk := storage.Use("public")
	_ = disk.Delete(r, "jogadores/1/ok.png")
}
`
	bFset := token.NewFileSet()
	bAST, err := parser.ParseFile(bFset, "builder_leak.go", builderLeakSrc, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse builder leak self-check snippet: %v", err)
	}
	bViolations := checkHandlersTenancyAST(bFset, bAST, builderLeakSrc)
	if len(bViolations) != 4 {
		t.Fatalf("expected 4 builder/filter-method self-check violations (and 0 for disk.Delete), got %d: %v", len(bViolations), bViolations)
	}
	bJoined := strings.Join(bViolations, "\n")
	for _, want := range []string{".Update(", ".Delete("} {
		if !strings.Contains(bJoined, want) {
			t.Fatalf("expected builder/filter self-check violations to contain %q, got:\n%s", want, bJoined)
		}
	}

	// Verify broadened directory coverage against synthetic files in services, jobs, listeners, commands, bootstrap.
	expectedCheckedDirs := []string{"handlers", "services", "jobs", "listeners", "commands", "bootstrap"}
	syntheticRoot := t.TempDir()
	for _, dir := range expectedCheckedDirs {
		if err := os.MkdirAll(filepath.Join(syntheticRoot, dir), 0o755); err != nil {
			t.Fatalf("mkdir synthetic %s: %v", dir, err)
		}
		badPath := filepath.Join(syntheticRoot, dir, "leak.go")
		badContent := fmt.Sprintf(`package %s
import (
	"context"
	"app/models"
	"app/tenancy"
)
func Leak(ctx context.Context) {
	_, _ = tenancy.Query[models.Player](ctx, func(q *tenancy.Filter[models.Player]) *tenancy.Filter[models.Player] {
		_, _ = q.Update(ctx, nil)
		return q
	}).Get(ctx)
}
`, dir)
		if err := os.WriteFile(badPath, []byte(badContent), 0o644); err != nil {
			t.Fatalf("write synthetic %s: %v", badPath, err)
		}
	}
	// Excluded dirs and *_test.go must stay ignored.
	for _, excluded := range []string{"tenancy", "models", "database"} {
		if err := os.MkdirAll(filepath.Join(syntheticRoot, excluded), 0o755); err != nil {
			t.Fatalf("mkdir excluded %s: %v", excluded, err)
		}
		if err := os.WriteFile(filepath.Join(syntheticRoot, excluded, "ok.go"), []byte(`package ok
import "go.laravel.com/model"
func Ok() { _ = model.Query[int]() }
`), 0o644); err != nil {
			t.Fatalf("write excluded ok.go: %v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(syntheticRoot, "services", "ignored_test.go"), []byte(`package services
import "go.laravel.com/model"
func TestOk() { _ = model.Query[int]() }
`), 0o644); err != nil {
		t.Fatalf("write ignored_test.go: %v", err)
	}

	synViolations, synVisited, err := lintTenancyRepo(syntheticRoot)
	if err != nil {
		t.Fatalf("walk synthetic repo: %v", err)
	}
	if len(synViolations) != len(expectedCheckedDirs) {
		t.Fatalf("expected %d synthetic violations across %v, got %d: %v", len(expectedCheckedDirs), expectedCheckedDirs, len(synViolations), synViolations)
	}
	for _, dir := range expectedCheckedDirs {
		if !synVisited[dir] {
			t.Fatalf("expected synthetic walk to visit %q", dir)
		}
	}

	// Verify that ANY occurrence of the forbidden public-escape marker causes lintTenancyRepo to fail,
	// even on an isolated comment or a file without model/db/tenancy imports.
	markerPath := filepath.Join(syntheticRoot, "handlers", "forbidden_marker.go")
	markerFixture := `package handlers
import "go.laravel.com/db"
// ` + forbiddenTenancyMarker + ` isolated comment
func PublicLeak() {
	_ = db.Table("users") // ` + forbiddenTenancyMarker + `
}
`
	if err := os.WriteFile(markerPath, []byte(markerFixture), 0o644); err != nil {
		t.Fatalf("write forbidden marker fixture: %v", err)
	}
	markerViolations, _, err := lintTenancyRepo(syntheticRoot)
	if err != nil {
		t.Fatalf("walk synthetic repo with forbidden marker: %v", err)
	}
	markerJoined := strings.Join(markerViolations, "\n")
	if !strings.Contains(markerJoined, forbiddenTenancyMarker) || len(markerViolations) != len(expectedCheckedDirs)+3 {
		t.Fatalf("expected forbidden marker fixture to trigger 3 extra violations (2 markers + db.Table), got %d:\n%s", len(markerViolations), markerJoined)
	}

	root := findRepoRoot(t)
	violations, visitedDirs, err := lintTenancyRepo(root)
	if err != nil {
		t.Fatalf("walk repo: %v", err)
	}
	for _, dir := range expectedCheckedDirs {
		info, statErr := os.Stat(filepath.Join(root, dir))
		if statErr == nil && info.IsDir() && !visitedDirs[dir] {
			t.Fatalf("expected repo tenancy lint walk to visit existing directory %q", dir)
		}
	}
	for _, v := range violations {
		t.Error(v)
	}
}

func lintTenancyRepo(root string) ([]string, map[string]bool, error) {
	var violations []string
	visitedDirs := make(map[string]bool)

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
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
			visitedDirs[filepath.ToSlash(rel)] = true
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
			violations = append(violations, fmt.Sprintf("%s: %s", path, v))
		}
		return nil
	})

	return violations, visitedDirs, err
}

var forbiddenBuilderMethods = map[string]bool{
	"Update":          true,
	"Delete":          true,
	"ForceDelete":     true,
	"Upsert":          true,
	"UpsertSet":       true,
	"Increment":       true,
	"Decrement":       true,
	"Insert":          true,
	"InsertOrIgnore":  true,
	"InsertGetID":     true,
	"InsertUsing":     true,
	"InsertReturning": true,
	"UpdateOrInsert":  true,
	"UpdateReturning": true,
	"DeleteReturning": true,
	"Create":          true,
}

func checkHandlersTenancyAST(fset *token.FileSet, file *ast.File, src string) []string {
	lines := strings.Split(src, "\n")
	var violations []string
	for idx, lineText := range lines {
		if strings.Contains(lineText, forbiddenTenancyMarker) {
			violations = append(violations, fmt.Sprintf("line %d contains forbidden marker %s; use typed APIs in app/tenancy instead", idx+1, forbiddenTenancyMarker))
		}
	}

	modelAliases := map[string]bool{}
	dbAliases := map[string]bool{}
	tenancyAliases := map[string]bool{}
	storageAliases := map[string]bool{}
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
		case "app/tenancy":
			name := "tenancy"
			if imp.Name != nil {
				name = imp.Name.Name
			}
			if name != "_" && name != "." {
				tenancyAliases[name] = true
			}
		case "go.laravel.com/storage":
			name := "storage"
			if imp.Name != nil {
				name = imp.Name.Name
			}
			if name != "_" && name != "." {
				storageAliases[name] = true
			}
		}
	}
	if len(modelAliases) == 0 && len(dbAliases) == 0 && len(tenancyAliases) == 0 {
		return violations
	}

	queryVars, diskVars := collectTrackedVars(file, modelAliases, dbAliases, tenancyAliases, storageAliases)

	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel := unwrapSelector(call.Fun)
		if sel == nil {
			return true
		}

		line := fset.Position(call.Pos()).Line

		if pkgIdent, ok := sel.X.(*ast.Ident); ok {
			if tenancyAliases[pkgIdent.Name] {
				return true
			}
			if storageAliases[pkgIdent.Name] {
				return true
			}
			if modelAliases[pkgIdent.Name] {
				switch sel.Sel.Name {
				case "FromRoute", "FromRouteBy", "Query",
					"Find", "FindMany", "Exists",
					"Update", "Delete", "Destroy",
					"Save", "Upsert", "Increment", "Related":
					violations = append(violations, fmt.Sprintf("line %d calls %s.%s directly; use app/tenancy instead", line, pkgIdent.Name, sel.Sel.Name))
				}
				return true
			}
			if dbAliases[pkgIdent.Name] {
				switch sel.Sel.Name {
				case "Table", "Raw", "Exec", "Rows", "SelectInto", "SelectOneInto":
					violations = append(violations, fmt.Sprintf("line %d calls %s.%s directly; use app/tenancy instead", line, pkgIdent.Name, sel.Sel.Name))
				}
				return true
			}
		}

		if !forbiddenBuilderMethods[sel.Sel.Name] {
			return true
		}
		if isDiskReceiver(sel.X, diskVars, storageAliases) {
			return true
		}

		if isQueryBuilderReceiver(sel.X, queryVars, modelAliases, dbAliases, tenancyAliases) || !isCommonMutationName(sel.Sel.Name) {
			violations = append(violations, fmt.Sprintf("line %d invokes forbidden builder/query method .%s(...); use app/tenancy write helpers instead", line, sel.Sel.Name))
		}
		return true
	})

	return violations
}

func isCommonMutationName(name string) bool {
	return name == "Update" || name == "Delete" || name == "Create"
}

func collectTrackedVars(
	file *ast.File,
	modelAliases, dbAliases, tenancyAliases, storageAliases map[string]bool,
) (map[string]bool, map[string]bool) {
	queryVars := map[string]bool{}
	diskVars := map[string]bool{}

	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.Field:
			if typeMentionsBuilderOrQuery(node.Type, modelAliases, dbAliases, tenancyAliases) {
				for _, name := range node.Names {
					queryVars[name.Name] = true
				}
			}
		case *ast.ValueSpec:
			if typeMentionsBuilderOrQuery(node.Type, modelAliases, dbAliases, tenancyAliases) {
				for _, name := range node.Names {
					queryVars[name.Name] = true
				}
			}
			for i, name := range node.Names {
				if i < len(node.Values) {
					rhs := node.Values[i]
					if isQueryBuilderReceiver(rhs, queryVars, modelAliases, dbAliases, tenancyAliases) {
						queryVars[name.Name] = true
					}
					if isDiskReceiver(rhs, diskVars, storageAliases) {
						diskVars[name.Name] = true
					}
				}
			}
		case *ast.AssignStmt:
			for i, lhs := range node.Lhs {
				ident, ok := lhs.(*ast.Ident)
				if !ok || i >= len(node.Rhs) {
					continue
				}
				rhs := node.Rhs[i]
				if isQueryBuilderReceiver(rhs, queryVars, modelAliases, dbAliases, tenancyAliases) {
					queryVars[ident.Name] = true
				}
				if isDiskReceiver(rhs, diskVars, storageAliases) {
					diskVars[ident.Name] = true
				}
			}
		}
		return true
	})

	return queryVars, diskVars
}

func typeMentionsBuilderOrQuery(expr ast.Expr, modelAliases, dbAliases, tenancyAliases map[string]bool) bool {
	if expr == nil {
		return false
	}
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkgIdent, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		if (tenancyAliases[pkgIdent.Name] && (sel.Sel.Name == "Builder" || sel.Sel.Name == "Reader" || sel.Sel.Name == "Filter")) ||
			(modelAliases[pkgIdent.Name] && sel.Sel.Name == "Builder") ||
			(dbAliases[pkgIdent.Name] && sel.Sel.Name == "Query") {
			found = true
			return false
		}
		return true
	})
	return found
}

func isDiskReceiver(expr ast.Expr, diskVars, storageAliases map[string]bool) bool {
	switch e := expr.(type) {
	case *ast.Ident:
		return diskVars[e.Name]
	case *ast.CallExpr:
		sel := unwrapSelector(e.Fun)
		if sel == nil {
			return false
		}
		if pkgIdent, ok := sel.X.(*ast.Ident); ok && storageAliases[pkgIdent.Name] && (sel.Sel.Name == "Use" || sel.Sel.Name == "From") {
			return true
		}
		return isDiskReceiver(sel.X, diskVars, storageAliases)
	}
	return false
}

func isQueryBuilderReceiver(expr ast.Expr, queryVars, modelAliases, dbAliases, tenancyAliases map[string]bool) bool {
	switch e := expr.(type) {
	case *ast.Ident:
		return queryVars[e.Name]
	case *ast.ParenExpr:
		return isQueryBuilderReceiver(e.X, queryVars, modelAliases, dbAliases, tenancyAliases)
	case *ast.CallExpr:
		sel := unwrapSelector(e.Fun)
		if sel == nil {
			return false
		}
		if pkgIdent, ok := sel.X.(*ast.Ident); ok {
			if tenancyAliases[pkgIdent.Name] && (sel.Sel.Name == "Query" || sel.Sel.Name == "QueryWithTrashed") {
				return true
			}
			if modelAliases[pkgIdent.Name] && sel.Sel.Name == "Query" {
				return true
			}
			if dbAliases[pkgIdent.Name] && sel.Sel.Name == "Table" {
				return true
			}
		}
		return isQueryBuilderReceiver(sel.X, queryVars, modelAliases, dbAliases, tenancyAliases)
	}
	return false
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
