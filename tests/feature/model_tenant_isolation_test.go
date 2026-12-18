package feature_test

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/numeric"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"go.laravel.com/schema"

	"app/bootstrap"
	"app/database/factories"
	"app/models"
	"app/tenancy"
	"app/tests"
)

type fkCrossTenantCase[T any] struct {
	column     string
	nullable   bool
	updatable  bool
	buildCross func() *T
	buildOwn   func() *T
	buildNil   func() *T
	crossID    func() any
	ownID      func() any
	getRefVal  func(T) *int64
}

type insertOnlyTenantIsolationSpec[T any] struct {
	routeSlug   string
	filterCol   string
	filterMine  any
	filterOther any
	getID       func(T) int64
	getUserID   func(T) int64
	createBoth  func(t *testing.T, client *laraveltest.Client, tenantA, tenantB models.User) (T, T)
	forgedNew   func(tenantA, tenantB models.User, mine T) *T
	fkCases     func() []fkCrossTenantCase[T]
}

type tenantIsolationSpec[T tenancy.Updatable] struct {
	routeSlug   string
	filterCol   string
	filterMine  any
	filterOther any
	updateCol   string
	updateVal   any
	getID       func(T) int64
	getUserID   func(T) int64
	getCheckVal func(T) any
	createBoth  func(t *testing.T, client *laraveltest.Client, tenantA, tenantB models.User) (T, T)
	forgedNew   func(tenantA, tenantB models.User, mine T) *T
	fkCases     func() []fkCrossTenantCase[T]
}

type tenantTableEntry struct {
	table            string
	modelSample      any
	modelType        reflect.Type
	insertOnly       bool
	isolationTestRef string
}

var tenantIsolationRegistry = []tenantTableEntry{
	{table: "players", modelSample: models.Player{}, modelType: reflect.TypeFor[models.Player](), isolationTestRef: "TestTenantIsolation_Player"},
	{table: "matches", modelSample: models.HockeyMatch{}, modelType: reflect.TypeFor[models.HockeyMatch](), isolationTestRef: "TestTenantIsolation_HockeyMatch"},
	{table: "goals", modelSample: models.Goal{}, modelType: reflect.TypeFor[models.Goal](), isolationTestRef: "TestTenantIsolation_Goal"},
	{table: "match_players", modelSample: models.MatchPlayer{}, modelType: reflect.TypeFor[models.MatchPlayer](), isolationTestRef: "TestTenantIsolation_MatchPlayer"},
	{table: "championships", modelSample: models.Championship{}, modelType: reflect.TypeFor[models.Championship](), isolationTestRef: "TestTenantIsolation_Championship"},
	{table: "championship_teams", modelSample: models.ChampionshipTeam{}, modelType: reflect.TypeFor[models.ChampionshipTeam](), isolationTestRef: "TestTenantIsolation_ChampionshipTeam"},
	{table: "championship_players", modelSample: models.ChampionshipPlayer{}, modelType: reflect.TypeFor[models.ChampionshipPlayer](), isolationTestRef: "TestTenantIsolation_ChampionshipPlayer"},
	{table: "championship_games", modelSample: models.ChampionshipGame{}, modelType: reflect.TypeFor[models.ChampionshipGame](), isolationTestRef: "TestTenantIsolation_ChampionshipGame"},
	{table: "championship_game_events", modelSample: models.ChampionshipGameEvent{}, modelType: reflect.TypeFor[models.ChampionshipGameEvent](), isolationTestRef: "TestTenantIsolation_ChampionshipGameEvent"},
	{table: "championship_audit_logs", modelSample: models.ChampionshipAuditLog{}, modelType: reflect.TypeFor[models.ChampionshipAuditLog](), insertOnly: true, isolationTestRef: "TestTenantIsolation_ChampionshipAuditLog"},
}

// nonTenantTables lists every schema table without a user_id column and why it is
// intentionally excluded from tenant ownership. Any un-listed table without user_id
// fails TestAllTenantOwnedTablesHaveIsolationTests.
var nonTenantTables = map[string]string{
	"users":             "tabela raiz de tenants (cada linha representa um time/conta)",
	"sessions":          "sessoes HTTP do framework (session.CreateTable), indexadas por session ID",
	"cache":             "cache interno do framework (cache.CreateTables), sem escopo de tenant",
	"cache_locks":       "locks do cache interno do framework (cache.CreateTables), sem escopo de tenant",
	"migrations":        "controle interno de migrations executadas pelo framework",
	"laraveltest_build": "metadados internos do laraveltest.RefreshDatabase em banco compartilhado (ex.: PostgreSQL)",
	"player_relinks":    "log global de relink de estatisticas orfas (OrphanStatsRelinker), igual ao PHP",
}

// tenantRefExceptions lists *_id columns on tenant-owned tables (other than user_id)
// intentionally omitted from TenantRefs(), with justification.
var tenantRefExceptions = map[string]map[string]string{
	"championship_audit_logs": {
		"actor_user_id": "referencia users (raiz do tenant); sempre forçado para o usuário autenticado via ActorStamped em tenancy.Create e excluído de UpdatableColumns()",
	},
}

func newModelIsolationClient[T any](t *testing.T, routeSlug string) *laraveltest.Client {
	t.Helper()

	opts := bootstrap.Options()
	baseWeb := opts.Routes.Web
	opts.Routes.Web = func(route *routing.Router, cfg *config.Config) {
		baseWeb(route, cfg)

		route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
			route.Get(fmt.Sprintf("/_test/isolation/%s/{record}", routeSlug), func(r *web.Request) *web.Response {
				rec, err := tenancy.Find[T](r, "record")
				if err != nil {
					return web.Fail(err)
				}
				return web.JSON(rec)
			})
		})
	}

	return laraveltest.New(t, opts,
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
}

func runInsertOnlyTenantIsolationSuite[T any, PT interface {
	*T
	tenancy.OwnedResource
}](t *testing.T, spec insertOnlyTenantIsolationSpec[T]) {
	t.Helper()

	client := newModelIsolationClient[T](t, spec.routeSlug)
	tenantA := client.Create(factories.User)
	tenantB := client.Create(factories.User)

	mine, theirs := spec.createBoth(t, client, tenantA, tenantB)
	mineID := spec.getID(mine)
	theirsID := spec.getID(theirs)

	ctxA := client.ActingAs(&tenantA).Context()
	ctxB := client.ActingAs(&tenantB).Context()

	t.Run("read", func(t *testing.T) {
		if _, err := tenancy.FindByID[T](ctxA, theirsID); !db.IsNotFound(err) {
			t.Fatalf("FindByID other tenant: got err=%v, want not found", err)
		}

		client.ActingAs(&tenantA).
			GetJSON(fmt.Sprintf("/_test/isolation/%s/%d", spec.routeSlug, theirsID)).
			AssertNotFound()

		client.ActingAs(&tenantA).
			GetJSON(fmt.Sprintf("/_test/isolation/%s/%d", spec.routeSlug, mineID)).
			AssertOK()

		gotMine, err := tenancy.FindByID[T](ctxA, mineID)
		if err != nil {
			t.Fatalf("FindByID own tenant: %v", err)
		}
		if spec.getID(gotMine) != mineID || spec.getUserID(gotMine) != tenantA.ID {
			t.Fatalf("unexpected FindByID result: id=%d user_id=%d", spec.getID(gotMine), spec.getUserID(gotMine))
		}
	})

	t.Run("list", func(t *testing.T) {
		items, err := tenancy.Query[T](ctxA, nil).Get(ctxA)
		if err != nil {
			t.Fatalf("tenancy.Query nil build: %v", err)
		}
		if len(items) != 1 || spec.getID(items[0]) != mineID {
			t.Fatalf("tenancy.Query expected [id=%d], got %d items", mineID, len(items))
		}

		orItems, err := tenancy.Query[T](ctxA, func(q *tenancy.Filter[T]) *tenancy.Filter[T] {
			return q.WhereEq(spec.filterCol, spec.filterMine).OrWhereEq(spec.filterCol, spec.filterOther)
		}).Get(ctxA)
		if err != nil {
			t.Fatalf("tenancy.Query OrWhereEq: %v", err)
		}
		if len(orItems) != 1 || spec.getID(orItems[0]) != mineID {
			t.Fatalf("tenancy leak via OrWhereEq: got %d items (want 1 with id=%d)", len(orItems), mineID)
		}

		isolatedOr, err := tenancy.Query[T](ctxA, func(q *tenancy.Filter[T]) *tenancy.Filter[T] {
			return q.OrWhereEq(spec.filterCol, spec.filterOther)
		}).Get(ctxA)
		if err != nil {
			t.Fatalf("tenancy.Query isolated OrWhereEq: %v", err)
		}
		if len(isolatedOr) != 0 {
			t.Fatalf("tenancy leak via isolated OrWhereEq: got %d items, want 0", len(isolatedOr))
		}

		unauth, err := tenancy.Query[T](client.Context(), nil).Get(client.Context())
		if err != nil {
			t.Fatalf("unauthenticated tenancy.Query: %v", err)
		}
		if len(unauth) != 0 {
			t.Fatalf("unauthenticated query leaked %d items", len(unauth))
		}
	})

	t.Run("immutable_delete", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			id   int64
		}{
			{name: "own", id: mineID},
			{name: "cross_tenant", id: theirsID},
		} {
			affected, err := tenancy.Delete[T](ctxA, tc.id)
			if !errors.Is(err, tenancy.ErrImmutableModel) || affected != 0 {
				t.Fatalf("Delete %s: affected=%d err=%v, want 0 / ErrImmutableModel", tc.name, affected, err)
			}
		}

		affected, err := tenancy.DeleteWhere[T](ctxA, func(q *tenancy.Filter[T]) *tenancy.Filter[T] {
			return q.WhereEq("id", mineID)
		})
		if !errors.Is(err, tenancy.ErrImmutableModel) || affected != 0 {
			t.Fatalf("DeleteWhere own: affected=%d err=%v, want 0 / ErrImmutableModel", affected, err)
		}

		if _, err := tenancy.FindByID[T](ctxA, mineID); err != nil {
			t.Fatalf("own insert-only record disappeared: %v", err)
		}
		if _, err := tenancy.FindByID[T](ctxB, theirsID); err != nil {
			t.Fatalf("tenant B insert-only record disappeared: %v", err)
		}
	})

	t.Run("input_user_id_ignored", func(t *testing.T) {
		forged := PT(spec.forgedNew(tenantA, tenantB, mine))
		forged.SetUserID(tenantB.ID)
		if err := tenancy.Create[T, PT](ctxA, forged); err != nil {
			t.Fatalf("tenancy.Create with forged user_id: %v", err)
		}
		if spec.getUserID(*forged) != tenantA.ID {
			t.Fatalf("Create stored user_id=%d, want %d", spec.getUserID(*forged), tenantA.ID)
		}
	})

	var zero T
	if tr, hasRefs := any(zero).(tenancy.TenantRefs); hasRefs {
		t.Run("fk_cross_tenant", func(t *testing.T) {
			expectedRefs := tr.TenantRefs()
			if spec.fkCases == nil {
				t.Fatalf("%T implements TenantRefs but spec.fkCases is nil", zero)
			}
			cases := spec.fkCases()
			covered := make(map[string]bool, len(cases))

			for _, fk := range cases {
				if _, ok := expectedRefs[fk.column]; !ok {
					t.Fatalf("fkCase column %q is not declared in %T.TenantRefs()", fk.column, zero)
				}
				covered[fk.column] = true

				t.Run("create_"+fk.column, func(t *testing.T) {
					beforeCount, err := model.Query[T]().Count(client.Context())
					if err != nil {
						t.Fatalf("count before cross-tenant create: %v", err)
					}

					crossRec := PT(fk.buildCross())
					err = tenancy.Create[T, PT](ctxA, crossRec)
					if !errors.Is(err, tenancy.ErrCrossTenantReference) {
						t.Fatalf("Create with cross-tenant %s: err=%v, want ErrCrossTenantReference", fk.column, err)
					}

					afterCount, err := model.Query[T]().Count(client.Context())
					if err != nil {
						t.Fatalf("count after failed create: %v", err)
					}
					if afterCount != beforeCount {
						t.Fatalf("cross-tenant Create wrote row despite error: before=%d after=%d", beforeCount, afterCount)
					}

					ownRec := PT(fk.buildOwn())
					if err := tenancy.Create[T, PT](ctxA, ownRec); err != nil {
						t.Fatalf("Create with own-tenant %s: %v", fk.column, err)
					}
					loaded, err := tenancy.FindByID[T](ctxA, spec.getID(*ownRec))
					if err != nil {
						t.Fatalf("reload own-tenant created record: %v", err)
					}
					if got := fk.getRefVal(loaded); got == nil || *got == 0 {
						t.Fatalf("expected non-nil %s after own-tenant Create, got %v", fk.column, got)
					}

					if fk.nullable {
						nilRec := PT(fk.buildNil())
						if err := tenancy.Create[T, PT](ctxA, nilRec); err != nil {
							t.Fatalf("Create with nil %s: %v", fk.column, err)
						}
						loadedNil, err := tenancy.FindByID[T](ctxA, spec.getID(*nilRec))
						if err != nil {
							t.Fatalf("reload nil-FK created record: %v", err)
						}
						if got := fk.getRefVal(loadedNil); got != nil {
							t.Fatalf("expected nil %s after nil Create, got %v", fk.column, *got)
						}
					}
				})
			}

			for col := range expectedRefs {
				if !covered[col] {
					t.Fatalf("TenantRefs() column %q on %T is missing from fkCases", col, zero)
				}
			}
		})
	}
}

func runTenantIsolationSuite[T tenancy.Updatable, PT interface {
	*T
	tenancy.OwnedResource
}](t *testing.T, spec tenantIsolationSpec[T]) {
	t.Helper()

	client := newModelIsolationClient[T](t, spec.routeSlug)
	tenantA := client.Create(factories.User)
	tenantB := client.Create(factories.User)

	mine, theirs := spec.createBoth(t, client, tenantA, tenantB)
	mineID := spec.getID(mine)
	theirsID := spec.getID(theirs)

	ctxA := client.ActingAs(&tenantA).Context()
	ctxB := client.ActingAs(&tenantB).Context()

	t.Run("read", func(t *testing.T) {
		// Direct FindByID for other tenant returns not found.
		if _, err := tenancy.FindByID[T](ctxA, theirsID); !db.IsNotFound(err) {
			t.Fatalf("FindByID other tenant: got err=%v, want not found", err)
		}

		// Route-bound tenancy.Find returns 404 for other tenant and 200 for owner.
		client.ActingAs(&tenantA).
			GetJSON(fmt.Sprintf("/_test/isolation/%s/%d", spec.routeSlug, theirsID)).
			AssertNotFound()

		client.ActingAs(&tenantA).
			GetJSON(fmt.Sprintf("/_test/isolation/%s/%d", spec.routeSlug, mineID)).
			AssertOK()

		gotMine, err := tenancy.FindByID[T](ctxA, mineID)
		if err != nil {
			t.Fatalf("FindByID own tenant: %v", err)
		}
		if spec.getID(gotMine) != mineID || spec.getUserID(gotMine) != tenantA.ID {
			t.Fatalf("unexpected FindByID result: id=%d user_id=%d", spec.getID(gotMine), spec.getUserID(gotMine))
		}
	})

	t.Run("list", func(t *testing.T) {
		items, err := tenancy.Query[T](ctxA, nil).Get(ctxA)
		if err != nil {
			t.Fatalf("tenancy.Query nil build: %v", err)
		}
		if len(items) != 1 || spec.getID(items[0]) != mineID {
			t.Fatalf("tenancy.Query expected [id=%d], got %d items", mineID, len(items))
		}

		// OrWhereEq inside build must NOT leak tenant B's record.
		orItems, err := tenancy.Query[T](ctxA, func(q *tenancy.Filter[T]) *tenancy.Filter[T] {
			return q.WhereEq(spec.filterCol, spec.filterMine).OrWhereEq(spec.filterCol, spec.filterOther)
		}).Get(ctxA)
		if err != nil {
			t.Fatalf("tenancy.Query OrWhereEq: %v", err)
		}
		if len(orItems) != 1 || spec.getID(orItems[0]) != mineID {
			t.Fatalf("tenancy leak via OrWhereEq: got %d items (want 1 with id=%d)", len(orItems), mineID)
		}

		isolatedOr, err := tenancy.Query[T](ctxA, func(q *tenancy.Filter[T]) *tenancy.Filter[T] {
			return q.OrWhereEq(spec.filterCol, spec.filterOther)
		}).Get(ctxA)
		if err != nil {
			t.Fatalf("tenancy.Query isolated OrWhereEq: %v", err)
		}
		if len(isolatedOr) != 0 {
			t.Fatalf("tenancy leak via isolated OrWhereEq: got %d items, want 0", len(isolatedOr))
		}

		// Unauthenticated context returns 0 rows.
		unauth, err := tenancy.Query[T](client.Context(), nil).Get(client.Context())
		if err != nil {
			t.Fatalf("unauthenticated tenancy.Query: %v", err)
		}
		if len(unauth) != 0 {
			t.Fatalf("unauthenticated query leaked %d items", len(unauth))
		}
	})

	t.Run("update", func(t *testing.T) {
		beforeVal := spec.getCheckVal(theirs)

		affected, err := tenancy.Update[T](ctxA, theirsID, db.Values{spec.updateCol: spec.updateVal})
		if err != nil {
			t.Fatalf("cross-tenant update error: %v", err)
		}
		if affected != 0 {
			t.Fatalf("cross-tenant update affected %d rows, want 0", affected)
		}

		stillTheirs, err := tenancy.FindByID[T](ctxB, theirsID)
		if err != nil {
			t.Fatalf("reload tenant B record: %v", err)
		}
		if spec.getUserID(stillTheirs) != tenantB.ID || spec.getCheckVal(stillTheirs) != beforeVal {
			t.Fatalf("tenant B record mutated by tenant A: got user_id=%d val=%v (want %v)",
				spec.getUserID(stillTheirs), spec.getCheckVal(stillTheirs), beforeVal)
		}
	})

	t.Run("delete", func(t *testing.T) {
		affected, err := tenancy.Delete[T](ctxA, theirsID)
		if err != nil {
			t.Fatalf("cross-tenant delete error: %v", err)
		}
		if affected != 0 {
			t.Fatalf("cross-tenant delete affected %d rows, want 0", affected)
		}

		if _, err := tenancy.FindByID[T](ctxB, theirsID); err != nil {
			t.Fatalf("tenant B record should still exist after tenant A delete attempt: %v", err)
		}
	})

	t.Run("input_user_id_ignored", func(t *testing.T) {
		forged := PT(spec.forgedNew(tenantA, tenantB, mine))
		forged.SetUserID(tenantB.ID)
		if err := tenancy.Create[T, PT](ctxA, forged); err != nil {
			t.Fatalf("tenancy.Create with forged user_id: %v", err)
		}
		forgedID := spec.getID(*forged)
		if spec.getUserID(*forged) != tenantA.ID {
			t.Fatalf("Create stored user_id=%d, want %d", spec.getUserID(*forged), tenantA.ID)
		}

		if _, err := tenancy.Update[T](ctxA, forgedID, db.Values{
			"user_id":      tenantB.ID,
			spec.updateCol: spec.updateVal,
		}); err != nil {
			t.Fatalf("Update with forged user_id: %v", err)
		}

		reloaded, err := tenancy.FindByID[T](ctxA, forgedID)
		if err != nil {
			t.Fatalf("reload forged record: %v", err)
		}
		if spec.getUserID(reloaded) != tenantA.ID || spec.getCheckVal(reloaded) != spec.updateVal {
			t.Fatalf("Update changed owner or skipped column: user_id=%d val=%v", spec.getUserID(reloaded), spec.getCheckVal(reloaded))
		}
	})

	t.Run("allowlist", func(t *testing.T) {
		for _, col := range []string{"id", "created_at", "updated_at", "nonexistent_col"} {
			affected, err := tenancy.Update[T](ctxA, mineID, db.Values{col: "x"})
			if !errors.Is(err, tenancy.ErrColumnNotAllowed) {
				t.Fatalf("column %q: err=%v, want ErrColumnNotAllowed", col, err)
			}
			if affected != 0 {
				t.Fatalf("column %q: affected=%d, want 0", col, affected)
			}
		}
	})

	var zero T
	if tr, hasRefs := any(zero).(tenancy.TenantRefs); hasRefs {
		t.Run("fk_cross_tenant", func(t *testing.T) {
			expectedRefs := tr.TenantRefs()
			if spec.fkCases == nil {
				t.Fatalf("%T implements TenantRefs but spec.fkCases is nil", zero)
			}
			cases := spec.fkCases()
			covered := make(map[string]bool, len(cases))
			updatableCols := zero.UpdatableColumns()

			for _, fk := range cases {
				if _, ok := expectedRefs[fk.column]; !ok {
					t.Fatalf("fkCase column %q is not declared in %T.TenantRefs()", fk.column, zero)
				}
				covered[fk.column] = true

				isUpdatable := slices.Contains(updatableCols, fk.column)
				if fk.updatable != isUpdatable {
					t.Fatalf("fkCase %s updatable=%v does not match UpdatableColumns() (%v)", fk.column, fk.updatable, isUpdatable)
				}

				t.Run("create_"+fk.column, func(t *testing.T) {
					beforeCount, err := model.Query[T]().Count(client.Context())
					if err != nil {
						t.Fatalf("count before cross-tenant create: %v", err)
					}

					crossRec := PT(fk.buildCross())
					err = tenancy.Create[T, PT](ctxA, crossRec)
					if !errors.Is(err, tenancy.ErrCrossTenantReference) {
						t.Fatalf("Create with cross-tenant %s: err=%v, want ErrCrossTenantReference", fk.column, err)
					}

					afterCount, err := model.Query[T]().Count(client.Context())
					if err != nil {
						t.Fatalf("count after failed create: %v", err)
					}
					if afterCount != beforeCount {
						t.Fatalf("cross-tenant Create wrote row despite error: before=%d after=%d", beforeCount, afterCount)
					}

					ownRec := PT(fk.buildOwn())
					if err := tenancy.Create[T, PT](ctxA, ownRec); err != nil {
						t.Fatalf("Create with own-tenant %s: %v", fk.column, err)
					}
					loaded, err := tenancy.FindByID[T](ctxA, spec.getID(*ownRec))
					if err != nil {
						t.Fatalf("reload own-tenant created record: %v", err)
					}
					if got := fk.getRefVal(loaded); got == nil || *got == 0 {
						t.Fatalf("expected non-nil %s after own-tenant Create, got %v", fk.column, got)
					}

					if fk.nullable {
						nilRec := PT(fk.buildNil())
						if err := tenancy.Create[T, PT](ctxA, nilRec); err != nil {
							t.Fatalf("Create with nil %s: %v", fk.column, err)
						}
						loadedNil, err := tenancy.FindByID[T](ctxA, spec.getID(*nilRec))
						if err != nil {
							t.Fatalf("reload nil-FK created record: %v", err)
						}
						if got := fk.getRefVal(loadedNil); got != nil {
							t.Fatalf("expected nil %s after nil Create, got %v", fk.column, *got)
						}
					}
				})

				if fk.updatable {
					t.Run("update_"+fk.column, func(t *testing.T) {
						target := PT(fk.buildOwn())
						if err := tenancy.Create[T, PT](ctxA, target); err != nil {
							t.Fatalf("create target for update_%s: %v", fk.column, err)
						}
						targetID := spec.getID(*target)
						beforeLoaded, err := tenancy.FindByID[T](ctxA, targetID)
						if err != nil {
							t.Fatalf("load target before cross-tenant update: %v", err)
						}
						beforeVal := fk.getRefVal(beforeLoaded)

						affected, err := tenancy.Update[T](ctxA, targetID, db.Values{fk.column: fk.crossID()})
						if !errors.Is(err, tenancy.ErrCrossTenantReference) {
							t.Fatalf("Update %s to cross-tenant ID: err=%v, want ErrCrossTenantReference", fk.column, err)
						}
						if affected != 0 {
							t.Fatalf("cross-tenant Update %s affected %d rows, want 0", fk.column, affected)
						}

						afterCross, err := tenancy.FindByID[T](ctxA, targetID)
						if err != nil {
							t.Fatalf("reload target after rejected update: %v", err)
						}
						afterCrossVal := fk.getRefVal(afterCross)
						if (beforeVal == nil) != (afterCrossVal == nil) || (beforeVal != nil && *beforeVal != *afterCrossVal) {
							t.Fatalf("target %s mutated on rejected update: before=%v after=%v", fk.column, beforeVal, afterCrossVal)
						}

						// Updating to another valid own-tenant reference succeeds.
						affected, err = tenancy.Update[T](ctxA, targetID, db.Values{fk.column: fk.ownID()})
						if err != nil {
							t.Fatalf("Update %s to own-tenant ID: %v", fk.column, err)
						}
						if affected != 1 {
							t.Fatalf("own-tenant Update %s affected %d rows, want 1", fk.column, affected)
						}

						if fk.nullable {
							affected, err = tenancy.Update[T](ctxA, targetID, db.Values{fk.column: nil})
							if err != nil {
								t.Fatalf("Update %s to nil: %v", fk.column, err)
							}
							if affected != 1 {
								t.Fatalf("nil Update %s affected %d rows, want 1", fk.column, affected)
							}
							afterNil, err := tenancy.FindByID[T](ctxA, targetID)
							if err != nil {
								t.Fatalf("reload target after nil update: %v", err)
							}
							if fk.getRefVal(afterNil) != nil {
								t.Fatalf("expected nil %s after nil update, got %v", fk.column, *fk.getRefVal(afterNil))
							}
						}
					})
				}
			}

			for col := range expectedRefs {
				if !covered[col] {
					t.Fatalf("TenantRefs() column %q on %T is missing from fkCases", col, zero)
				}
			}
		})
	}
}

func TestTenantIsolation_Player(t *testing.T) {
	runTenantIsolationSuite[models.Player, *models.Player](t, tenantIsolationSpec[models.Player]{
		routeSlug:   "players",
		filterCol:   "name",
		filterMine:  "Jogador Alpha",
		filterOther: "Jogador Beta",
		updateCol:   "name",
		updateVal:   "Jogador Atualizado",
		getID:       func(m models.Player) int64 { return m.ID },
		getUserID:   func(m models.Player) int64 { return m.UserID },
		getCheckVal: func(m models.Player) any { return m.Name },
		createBoth: func(t *testing.T, client *laraveltest.Client, tenantA, tenantB models.User) (models.Player, models.Player) {
			a := client.Create(factories.Player.For("user", tenantA), func(p *models.Player) {
				p.Name = "Jogador Alpha"
				p.JerseyNumber = 10
			})
			b := client.Create(factories.Player.For("user", tenantB), func(p *models.Player) {
				p.Name = "Jogador Beta"
				p.JerseyNumber = 20
			})
			return a, b
		},
		forgedNew: func(_, _ models.User, _ models.Player) *models.Player {
			p := models.NewPlayer("Jogador Forjado", 77, numeric.MustParse("3.5"))
			return &p
		},
	})
}

func TestTenantIsolation_HockeyMatch(t *testing.T) {
	runTenantIsolationSuite[models.HockeyMatch, *models.HockeyMatch](t, tenantIsolationSpec[models.HockeyMatch]{
		routeSlug:   "matches",
		filterCol:   "home_score",
		filterMine:  3,
		filterOther: 7,
		updateCol:   "home_score",
		updateVal:   9,
		getID:       func(m models.HockeyMatch) int64 { return m.ID },
		getUserID:   func(m models.HockeyMatch) int64 { return m.UserID },
		getCheckVal: func(m models.HockeyMatch) any { return m.HomeScore },
		createBoth: func(t *testing.T, client *laraveltest.Client, tenantA, tenantB models.User) (models.HockeyMatch, models.HockeyMatch) {
			a := client.Create(factories.HockeyMatch.For("user", tenantA), func(m *models.HockeyMatch) { m.HomeScore = 3 })
			b := client.Create(factories.HockeyMatch.For("user", tenantB), func(m *models.HockeyMatch) { m.HomeScore = 7 })
			return a, b
		},
		forgedNew: func(_, _ models.User, mine models.HockeyMatch) *models.HockeyMatch {
			return &models.HockeyMatch{
				HomeScore: 4,
				AwayScore: 2,
				Settings:  mine.Settings,
				Roster:    mine.Roster,
			}
		},
	})
}

func TestTenantIsolation_Goal(t *testing.T) {
	var matchA, matchA2, matchB models.HockeyMatch
	var playerA, playerA2, playerB models.Player
	var recordedAt time.Time

	runTenantIsolationSuite[models.Goal, *models.Goal](t, tenantIsolationSpec[models.Goal]{
		routeSlug:   "goals",
		filterCol:   "scorer_name",
		filterMine:  "Artilheiro Alpha",
		filterOther: "Artilheiro Beta",
		updateCol:   "scorer_name",
		updateVal:   "Artilheiro Editado",
		getID:       func(m models.Goal) int64 { return m.ID },
		getUserID:   func(m models.Goal) int64 { return m.UserID },
		getCheckVal: func(m models.Goal) any { return m.ScorerName },
		createBoth: func(t *testing.T, client *laraveltest.Client, tenantA, tenantB models.User) (models.Goal, models.Goal) {
			matchA = client.Create(factories.HockeyMatch.For("user", tenantA))
			matchA2 = client.Create(factories.HockeyMatch.For("user", tenantA))
			matchB = client.Create(factories.HockeyMatch.For("user", tenantB))
			playerA = client.Create(factories.Player.For("user", tenantA), func(p *models.Player) { p.JerseyNumber = 11 })
			playerA2 = client.Create(factories.Player.For("user", tenantA), func(p *models.Player) { p.JerseyNumber = 12 })
			playerB = client.Create(factories.Player.For("user", tenantB), func(p *models.Player) { p.JerseyNumber = 22 })
			recordedAt = client.Now()

			a := client.Create(factories.Goal.For("hockey_match", matchA), func(g *models.Goal) {
				g.UserID = tenantA.ID
				g.ScorerName = "Artilheiro Alpha"
			})
			b := client.Create(factories.Goal.For("hockey_match", matchB), func(g *models.Goal) {
				g.UserID = tenantB.ID
				g.ScorerName = "Artilheiro Beta"
			})
			return a, b
		},
		forgedNew: func(_, _ models.User, mine models.Goal) *models.Goal {
			return &models.Goal{
				MatchID:          matchA.ID,
				Team:             string(models.TeamSideHome),
				ScorerName:       "Artilheiro Forjado",
				Period:           1,
				ElapsedSeconds:   30,
				RemainingSeconds: 570,
				RecordedAt:       mine.RecordedAt,
			}
		},
		fkCases: func() []fkCrossTenantCase[models.Goal] {
			newGoal := func(mID int64, scorerID, assistID *int64) *models.Goal {
				return &models.Goal{
					MatchID:          mID,
					Team:             string(models.TeamSideHome),
					ScorerID:         scorerID,
					AssistID:         assistID,
					ScorerName:       "Atleta FK",
					Period:           1,
					ElapsedSeconds:   10,
					RemainingSeconds: 590,
					RecordedAt:       recordedAt,
				}
			}
			return []fkCrossTenantCase[models.Goal]{
				{
					column:     "match_id",
					updatable:  true,
					buildCross: func() *models.Goal { return newGoal(matchB.ID, &playerA.ID, nil) },
					buildOwn:   func() *models.Goal { return newGoal(matchA.ID, &playerA.ID, nil) },
					crossID:    func() any { return matchB.ID },
					ownID:      func() any { return matchA2.ID },
					getRefVal:  func(g models.Goal) *int64 { return &g.MatchID },
				},
				{
					column:     "scorer_id",
					nullable:   true,
					updatable:  true,
					buildCross: func() *models.Goal { return newGoal(matchA.ID, &playerB.ID, nil) },
					buildOwn:   func() *models.Goal { return newGoal(matchA.ID, &playerA.ID, nil) },
					buildNil:   func() *models.Goal { return newGoal(matchA.ID, nil, nil) },
					crossID:    func() any { return playerB.ID },
					ownID:      func() any { return playerA2.ID },
					getRefVal:  func(g models.Goal) *int64 { return g.ScorerID },
				},
				{
					column:     "assist_id",
					nullable:   true,
					updatable:  true,
					buildCross: func() *models.Goal { return newGoal(matchA.ID, &playerA.ID, &playerB.ID) },
					buildOwn:   func() *models.Goal { return newGoal(matchA.ID, &playerA.ID, &playerA2.ID) },
					buildNil:   func() *models.Goal { return newGoal(matchA.ID, &playerA.ID, nil) },
					crossID:    func() any { return playerB.ID },
					ownID:      func() any { return playerA.ID },
					getRefVal:  func(g models.Goal) *int64 { return g.AssistID },
				},
			}
		},
	})
}

func TestTenantIsolation_MatchPlayer(t *testing.T) {
	var clientRef *laraveltest.Client
	var userA models.User
	var matchA, matchA2, matchB models.HockeyMatch
	var playerA, playerA2, playerB models.Player

	runTenantIsolationSuite[models.MatchPlayer, *models.MatchPlayer](t, tenantIsolationSpec[models.MatchPlayer]{
		routeSlug:   "match-players",
		filterCol:   "player_name",
		filterMine:  "Atleta Súmula A",
		filterOther: "Atleta Súmula B",
		updateCol:   "player_name",
		updateVal:   "Atleta Súmula Editado",
		getID:       func(m models.MatchPlayer) int64 { return m.ID },
		getUserID:   func(m models.MatchPlayer) int64 { return m.UserID },
		getCheckVal: func(m models.MatchPlayer) any { return m.PlayerName },
		createBoth: func(t *testing.T, client *laraveltest.Client, tenantA, tenantB models.User) (models.MatchPlayer, models.MatchPlayer) {
			clientRef = client
			userA = tenantA
			matchA = client.Create(factories.HockeyMatch.For("user", tenantA))
			matchA2 = client.Create(factories.HockeyMatch.For("user", tenantA))
			matchB = client.Create(factories.HockeyMatch.For("user", tenantB))
			playerA = client.Create(factories.Player.For("user", tenantA), func(p *models.Player) { p.JerseyNumber = 15 })
			playerA2 = client.Create(factories.Player.For("user", tenantA), func(p *models.Player) { p.JerseyNumber = 16 })
			playerB = client.Create(factories.Player.For("user", tenantB), func(p *models.Player) { p.JerseyNumber = 25 })

			a := client.Create(factories.MatchPlayer.For("hockey_match", matchA), func(mp *models.MatchPlayer) {
				mp.UserID = tenantA.ID
				mp.PlayerName = "Atleta Súmula A"
			})
			b := client.Create(factories.MatchPlayer.For("hockey_match", matchB), func(mp *models.MatchPlayer) {
				mp.UserID = tenantB.ID
				mp.PlayerName = "Atleta Súmula B"
			})
			return a, b
		},
		forgedNew: func(_, _ models.User, _ models.MatchPlayer) *models.MatchPlayer {
			mp := models.NewMatchPlayer(matchA.ID, "Atleta Súmula Forjado", string(models.TeamSideAway))
			return &mp
		},
		fkCases: func() []fkCrossTenantCase[models.MatchPlayer] {
			seq := 30
			freshPlayerA := func() int64 {
				seq++
				p := clientRef.Create(factories.Player.For("user", userA), func(pl *models.Player) { pl.JerseyNumber = seq })
				return p.ID
			}
			return []fkCrossTenantCase[models.MatchPlayer]{
				{
					column:    "match_id",
					updatable: true,
					buildCross: func() *models.MatchPlayer {
						mp := models.NewMatchPlayer(matchB.ID, "Cross Match", string(models.TeamSideHome))
						return &mp
					},
					buildOwn: func() *models.MatchPlayer {
						mp := models.NewMatchPlayer(matchA.ID, "Own Match", string(models.TeamSideHome))
						return &mp
					},
					crossID:   func() any { return matchB.ID },
					ownID:     func() any { return matchA2.ID },
					getRefVal: func(mp models.MatchPlayer) *int64 { return &mp.MatchID },
				},
				{
					column:    "player_id",
					nullable:  true,
					updatable: true,
					buildCross: func() *models.MatchPlayer {
						mp := models.NewMatchPlayer(matchA.ID, "Cross Player", string(models.TeamSideHome))
						mp.PlayerID = &playerB.ID
						return &mp
					},
					buildOwn: func() *models.MatchPlayer {
						pID := freshPlayerA()
						mp := models.NewMatchPlayer(matchA.ID, "Own Player", string(models.TeamSideHome))
						mp.PlayerID = &pID
						return &mp
					},
					buildNil: func() *models.MatchPlayer {
						mp := models.NewMatchPlayer(matchA.ID, "Nil Player", string(models.TeamSideHome))
						return &mp
					},
					crossID:   func() any { return playerB.ID },
					ownID:     func() any { _ = playerA2; return playerA.ID },
					getRefVal: func(mp models.MatchPlayer) *int64 { return mp.PlayerID },
				},
			}
		},
	})
}

func TestTenantIsolation_Championship(t *testing.T) {
	runTenantIsolationSuite[models.Championship, *models.Championship](t, tenantIsolationSpec[models.Championship]{
		routeSlug:   "championships",
		filterCol:   "name",
		filterMine:  "Copa Alpha",
		filterOther: "Copa Beta",
		updateCol:   "name",
		updateVal:   "Copa Atualizada",
		getID:       func(m models.Championship) int64 { return m.ID },
		getUserID:   func(m models.Championship) int64 { return m.UserID },
		getCheckVal: func(m models.Championship) any { return m.Name },
		createBoth: func(t *testing.T, client *laraveltest.Client, tenantA, tenantB models.User) (models.Championship, models.Championship) {
			a := client.Create(factories.Championship.For("user", tenantA), func(c *models.Championship) { c.Name = "Copa Alpha" })
			b := client.Create(factories.Championship.For("user", tenantB), func(c *models.Championship) { c.Name = "Copa Beta" })
			return a, b
		},
		forgedNew: func(_, _ models.User, mine models.Championship) *models.Championship {
			return &models.Championship{
				Name:   "Copa Forjada",
				City:   "Curitiba",
				Status: models.ChampionshipStatusDraft,
				Rules:  mine.Rules,
			}
		},
	})
}

func TestTenantIsolation_ChampionshipTeam(t *testing.T) {
	var champA, champA2, champB models.Championship
	seq := 0

	runTenantIsolationSuite[models.ChampionshipTeam, *models.ChampionshipTeam](t, tenantIsolationSpec[models.ChampionshipTeam]{
		routeSlug:   "championship-teams",
		filterCol:   "name",
		filterMine:  "Equipe Alpha HC",
		filterOther: "Equipe Beta HC",
		updateCol:   "name",
		updateVal:   "Equipe Editada HC",
		getID:       func(m models.ChampionshipTeam) int64 { return m.ID },
		getUserID:   func(m models.ChampionshipTeam) int64 { return m.UserID },
		getCheckVal: func(m models.ChampionshipTeam) any { return m.Name },
		createBoth: func(t *testing.T, client *laraveltest.Client, tenantA, tenantB models.User) (models.ChampionshipTeam, models.ChampionshipTeam) {
			champA = client.Create(factories.Championship.For("user", tenantA))
			champA2 = client.Create(factories.Championship.For("user", tenantA))
			champB = client.Create(factories.Championship.For("user", tenantB))
			a := client.Create(factories.ChampionshipTeam.For("championship", champA), func(team *models.ChampionshipTeam) {
				team.UserID = tenantA.ID
				team.Name = "Equipe Alpha HC"
			})
			b := client.Create(factories.ChampionshipTeam.For("championship", champB), func(team *models.ChampionshipTeam) {
				team.UserID = tenantB.ID
				team.Name = "Equipe Beta HC"
			})
			return a, b
		},
		forgedNew: func(_, _ models.User, _ models.ChampionshipTeam) *models.ChampionshipTeam {
			return &models.ChampionshipTeam{
				ChampionshipID: champA.ID,
				Name:           "Equipe Forjada HC",
			}
		},
		fkCases: func() []fkCrossTenantCase[models.ChampionshipTeam] {
			return []fkCrossTenantCase[models.ChampionshipTeam]{
				{
					column:    "championship_id",
					updatable: true,
					buildCross: func() *models.ChampionshipTeam {
						seq++
						return &models.ChampionshipTeam{ChampionshipID: champB.ID, Name: fmt.Sprintf("Cross Team %d", seq)}
					},
					buildOwn: func() *models.ChampionshipTeam {
						seq++
						return &models.ChampionshipTeam{ChampionshipID: champA.ID, Name: fmt.Sprintf("Own Team %d", seq)}
					},
					crossID:   func() any { return champB.ID },
					ownID:     func() any { return champA2.ID },
					getRefVal: func(team models.ChampionshipTeam) *int64 { return &team.ChampionshipID },
				},
			}
		},
	})
}

func TestTenantIsolation_ChampionshipPlayer(t *testing.T) {
	var champA, champA2, champB models.Championship
	var teamA, teamA2, teamB models.ChampionshipTeam
	seq := 30

	runTenantIsolationSuite[models.ChampionshipPlayer, *models.ChampionshipPlayer](t, tenantIsolationSpec[models.ChampionshipPlayer]{
		routeSlug:   "championship-players",
		filterCol:   "name",
		filterMine:  "Inscrito Alpha",
		filterOther: "Inscrito Beta",
		updateCol:   "name",
		updateVal:   "Inscrito Editado",
		getID:       func(m models.ChampionshipPlayer) int64 { return m.ID },
		getUserID:   func(m models.ChampionshipPlayer) int64 { return m.UserID },
		getCheckVal: func(m models.ChampionshipPlayer) any { return m.Name },
		createBoth: func(t *testing.T, client *laraveltest.Client, tenantA, tenantB models.User) (models.ChampionshipPlayer, models.ChampionshipPlayer) {
			champA = client.Create(factories.Championship.For("user", tenantA))
			champA2 = client.Create(factories.Championship.For("user", tenantA))
			champB = client.Create(factories.Championship.For("user", tenantB))
			teamA = client.Create(factories.ChampionshipTeam.For("championship", champA), func(team *models.ChampionshipTeam) { team.UserID = tenantA.ID })
			teamA2 = client.Create(factories.ChampionshipTeam.For("championship", champA2), func(team *models.ChampionshipTeam) { team.UserID = tenantA.ID })
			teamB = client.Create(factories.ChampionshipTeam.For("championship", champB), func(team *models.ChampionshipTeam) { team.UserID = tenantB.ID })
			a := client.Create(factories.ChampionshipPlayer.For("team", teamA), func(p *models.ChampionshipPlayer) {
				p.UserID = tenantA.ID
				p.ChampionshipID = champA.ID
				p.Name = "Inscrito Alpha"
				p.JerseyNumber = 10
			})
			b := client.Create(factories.ChampionshipPlayer.For("team", teamB), func(p *models.ChampionshipPlayer) {
				p.UserID = tenantB.ID
				p.ChampionshipID = champB.ID
				p.Name = "Inscrito Beta"
				p.JerseyNumber = 20
			})
			return a, b
		},
		forgedNew: func(_, _ models.User, _ models.ChampionshipPlayer) *models.ChampionshipPlayer {
			return &models.ChampionshipPlayer{
				ChampionshipID:     champA.ID,
				ChampionshipTeamID: teamA.ID,
				Name:               "Inscrito Forjado",
				JerseyNumber:       88,
			}
		},
		fkCases: func() []fkCrossTenantCase[models.ChampionshipPlayer] {
			return []fkCrossTenantCase[models.ChampionshipPlayer]{
				{
					column:    "championship_id",
					updatable: true,
					buildCross: func() *models.ChampionshipPlayer {
						seq++
						return &models.ChampionshipPlayer{ChampionshipID: champB.ID, ChampionshipTeamID: teamA.ID, Name: "Cross Champ", JerseyNumber: seq}
					},
					buildOwn: func() *models.ChampionshipPlayer {
						seq++
						return &models.ChampionshipPlayer{ChampionshipID: champA.ID, ChampionshipTeamID: teamA.ID, Name: "Own Champ", JerseyNumber: seq}
					},
					crossID:   func() any { return champB.ID },
					ownID:     func() any { return champA2.ID },
					getRefVal: func(p models.ChampionshipPlayer) *int64 { return &p.ChampionshipID },
				},
				{
					column:    "championship_team_id",
					updatable: true,
					buildCross: func() *models.ChampionshipPlayer {
						seq++
						return &models.ChampionshipPlayer{ChampionshipID: champA.ID, ChampionshipTeamID: teamB.ID, Name: "Cross Team", JerseyNumber: seq}
					},
					buildOwn: func() *models.ChampionshipPlayer {
						seq++
						return &models.ChampionshipPlayer{ChampionshipID: champA.ID, ChampionshipTeamID: teamA.ID, Name: "Own Team", JerseyNumber: seq}
					},
					crossID:   func() any { return teamB.ID },
					ownID:     func() any { return teamA2.ID },
					getRefVal: func(p models.ChampionshipPlayer) *int64 { return &p.ChampionshipTeamID },
				},
			}
		},
	})
}

func TestTenantIsolation_ChampionshipGame(t *testing.T) {
	var champA, champA2, champB models.Championship
	var teamA1, teamA2, teamB1 models.ChampionshipTeam
	seq := 0

	runTenantIsolationSuite[models.ChampionshipGame, *models.ChampionshipGame](t, tenantIsolationSpec[models.ChampionshipGame]{
		routeSlug:   "championship-games",
		filterCol:   "slot_key",
		filterMine:  "G-A-L1-ALPHA",
		filterOther: "G-A-L1-BETA",
		updateCol:   "home_regular_score",
		updateVal:   4,
		getID:       func(m models.ChampionshipGame) int64 { return m.ID },
		getUserID:   func(m models.ChampionshipGame) int64 { return m.UserID },
		getCheckVal: func(m models.ChampionshipGame) any { return m.HomeRegularScore },
		createBoth: func(t *testing.T, client *laraveltest.Client, tenantA, tenantB models.User) (models.ChampionshipGame, models.ChampionshipGame) {
			champA = client.Create(factories.Championship.For("user", tenantA))
			champA2 = client.Create(factories.Championship.For("user", tenantA))
			champB = client.Create(factories.Championship.For("user", tenantB))
			teamA1 = client.Create(factories.ChampionshipTeam.For("championship", champA), func(team *models.ChampionshipTeam) { team.UserID = tenantA.ID; team.Name = "Game Team A1" })
			teamA2 = client.Create(factories.ChampionshipTeam.For("championship", champA), func(team *models.ChampionshipTeam) { team.UserID = tenantA.ID; team.Name = "Game Team A2" })
			teamB1 = client.Create(factories.ChampionshipTeam.For("championship", champB), func(team *models.ChampionshipTeam) { team.UserID = tenantB.ID; team.Name = "Game Team B1" })

			a := client.Create(factories.ChampionshipGame.For("championship", champA), func(g *models.ChampionshipGame) {
				g.UserID = tenantA.ID
				g.SlotKey = "G-A-L1-ALPHA"
			})
			b := client.Create(factories.ChampionshipGame.For("championship", champB), func(g *models.ChampionshipGame) {
				g.UserID = tenantB.ID
				g.SlotKey = "G-A-L1-BETA"
			})
			return a, b
		},
		forgedNew: func(_, _ models.User, _ models.ChampionshipGame) *models.ChampionshipGame {
			return &models.ChampionshipGame{
				ChampionshipID: champA.ID,
				Phase:          models.GamePhaseGroup,
				SlotKey:        "G-A-L1-FORGED",
				HomeSource:     "team:1",
				AwaySource:     "team:2",
			}
		},
		fkCases: func() []fkCrossTenantCase[models.ChampionshipGame] {
			newGame := func(cID int64, homeID, awayID, winnerID *int64) *models.ChampionshipGame {
				seq++
				return &models.ChampionshipGame{
					ChampionshipID: cID,
					Phase:          models.GamePhaseSemiFinal,
					SlotKey:        fmt.Sprintf("SF-FK-%d", seq),
					HomeSource:     "1A",
					AwaySource:     "2B",
					HomeTeamID:     homeID,
					AwayTeamID:     awayID,
					WinnerTeamID:   winnerID,
				}
			}
			return []fkCrossTenantCase[models.ChampionshipGame]{
				{
					column:     "championship_id",
					updatable:  true,
					buildCross: func() *models.ChampionshipGame { return newGame(champB.ID, nil, nil, nil) },
					buildOwn:   func() *models.ChampionshipGame { return newGame(champA.ID, nil, nil, nil) },
					crossID:    func() any { return champB.ID },
					ownID:      func() any { return champA2.ID },
					getRefVal:  func(g models.ChampionshipGame) *int64 { return &g.ChampionshipID },
				},
				{
					column:     "home_team_id",
					nullable:   true,
					updatable:  true,
					buildCross: func() *models.ChampionshipGame { return newGame(champA.ID, &teamB1.ID, nil, nil) },
					buildOwn:   func() *models.ChampionshipGame { return newGame(champA.ID, &teamA1.ID, nil, nil) },
					buildNil:   func() *models.ChampionshipGame { return newGame(champA.ID, nil, nil, nil) },
					crossID:    func() any { return teamB1.ID },
					ownID:      func() any { return teamA2.ID },
					getRefVal:  func(g models.ChampionshipGame) *int64 { return g.HomeTeamID },
				},
				{
					column:     "away_team_id",
					nullable:   true,
					updatable:  true,
					buildCross: func() *models.ChampionshipGame { return newGame(champA.ID, nil, &teamB1.ID, nil) },
					buildOwn:   func() *models.ChampionshipGame { return newGame(champA.ID, nil, &teamA2.ID, nil) },
					buildNil:   func() *models.ChampionshipGame { return newGame(champA.ID, nil, nil, nil) },
					crossID:    func() any { return teamB1.ID },
					ownID:      func() any { return teamA1.ID },
					getRefVal:  func(g models.ChampionshipGame) *int64 { return g.AwayTeamID },
				},
				{
					column:     "winner_team_id",
					nullable:   true,
					updatable:  true,
					buildCross: func() *models.ChampionshipGame { return newGame(champA.ID, &teamA1.ID, &teamA2.ID, &teamB1.ID) },
					buildOwn:   func() *models.ChampionshipGame { return newGame(champA.ID, &teamA1.ID, &teamA2.ID, &teamA1.ID) },
					buildNil:   func() *models.ChampionshipGame { return newGame(champA.ID, &teamA1.ID, &teamA2.ID, nil) },
					crossID:    func() any { return teamB1.ID },
					ownID:      func() any { return teamA2.ID },
					getRefVal:  func(g models.ChampionshipGame) *int64 { return g.WinnerTeamID },
				},
			}
		},
	})
}

func TestTenantIsolation_ChampionshipGameEvent(t *testing.T) {
	var champA, champA2, champB models.Championship
	var gameA, gameA2, gameB models.ChampionshipGame
	var teamA, teamA2, teamB models.ChampionshipTeam
	var cpA1, cpA2, cpA3, cpB1 models.ChampionshipPlayer
	var recordedAt time.Time

	runTenantIsolationSuite[models.ChampionshipGameEvent, *models.ChampionshipGameEvent](t, tenantIsolationSpec[models.ChampionshipGameEvent]{
		routeSlug:   "championship-game-events",
		filterCol:   "elapsed_seconds",
		filterMine:  111,
		filterOther: 222,
		updateCol:   "elapsed_seconds",
		updateVal:   333,
		getID:       func(m models.ChampionshipGameEvent) int64 { return m.ID },
		getUserID:   func(m models.ChampionshipGameEvent) int64 { return m.UserID },
		getCheckVal: func(m models.ChampionshipGameEvent) any { return m.ElapsedSeconds },
		createBoth: func(t *testing.T, client *laraveltest.Client, tenantA, tenantB models.User) (models.ChampionshipGameEvent, models.ChampionshipGameEvent) {
			champA = client.Create(factories.Championship.For("user", tenantA))
			champA2 = client.Create(factories.Championship.For("user", tenantA))
			champB = client.Create(factories.Championship.For("user", tenantB))
			teamA = client.Create(factories.ChampionshipTeam.For("championship", champA), func(team *models.ChampionshipTeam) { team.UserID = tenantA.ID; team.Name = "Evt Team A" })
			teamA2 = client.Create(factories.ChampionshipTeam.For("championship", champA2), func(team *models.ChampionshipTeam) { team.UserID = tenantA.ID; team.Name = "Evt Team A2" })
			teamB = client.Create(factories.ChampionshipTeam.For("championship", champB), func(team *models.ChampionshipTeam) { team.UserID = tenantB.ID; team.Name = "Evt Team B" })
			cpA1 = client.Create(factories.ChampionshipPlayer.For("team", teamA), func(p *models.ChampionshipPlayer) {
				p.UserID = tenantA.ID
				p.ChampionshipID = champA.ID
				p.JerseyNumber = 1
			})
			cpA2 = client.Create(factories.ChampionshipPlayer.For("team", teamA), func(p *models.ChampionshipPlayer) {
				p.UserID = tenantA.ID
				p.ChampionshipID = champA.ID
				p.JerseyNumber = 2
			})
			cpA3 = client.Create(factories.ChampionshipPlayer.For("team", teamA), func(p *models.ChampionshipPlayer) {
				p.UserID = tenantA.ID
				p.ChampionshipID = champA.ID
				p.JerseyNumber = 3
			})
			cpB1 = client.Create(factories.ChampionshipPlayer.For("team", teamB), func(p *models.ChampionshipPlayer) {
				p.UserID = tenantB.ID
				p.ChampionshipID = champB.ID
				p.JerseyNumber = 9
			})
			gameA = client.Create(factories.ChampionshipGame.For("championship", champA), func(g *models.ChampionshipGame) { g.UserID = tenantA.ID })
			gameA2 = client.Create(factories.ChampionshipGame.For("championship", champA2), func(g *models.ChampionshipGame) { g.UserID = tenantA.ID })
			gameB = client.Create(factories.ChampionshipGame.For("championship", champB), func(g *models.ChampionshipGame) { g.UserID = tenantB.ID })
			recordedAt = client.Now()

			a := client.Create(factories.ChampionshipGameEvent.For("game", gameA), func(e *models.ChampionshipGameEvent) {
				e.UserID = tenantA.ID
				e.ChampionshipID = champA.ID
				e.ElapsedSeconds = 111
			})
			b := client.Create(factories.ChampionshipGameEvent.For("game", gameB), func(e *models.ChampionshipGameEvent) {
				e.UserID = tenantB.ID
				e.ChampionshipID = champB.ID
				e.ElapsedSeconds = 222
			})
			return a, b
		},
		forgedNew: func(_, _ models.User, mine models.ChampionshipGameEvent) *models.ChampionshipGameEvent {
			return &models.ChampionshipGameEvent{
				ChampionshipID:     champA.ID,
				ChampionshipGameID: gameA.ID,
				Type:               models.GameEventTypeGoal,
				ElapsedSeconds:     444,
				RecordedAt:         mine.RecordedAt,
			}
		},
		fkCases: func() []fkCrossTenantCase[models.ChampionshipGameEvent] {
			newEvt := func(cID, gID int64, tID, p1, p2, p3 *int64) *models.ChampionshipGameEvent {
				return &models.ChampionshipGameEvent{
					ChampionshipID:       cID,
					ChampionshipGameID:   gID,
					Type:                 models.GameEventTypeGoal,
					TeamID:               tID,
					PrimaryPlayerID:      p1,
					FirstAssistPlayerID:  p2,
					SecondAssistPlayerID: p3,
					ElapsedSeconds:       55,
					RecordedAt:           recordedAt,
				}
			}
			return []fkCrossTenantCase[models.ChampionshipGameEvent]{
				{
					column:     "championship_id",
					updatable:  true,
					buildCross: func() *models.ChampionshipGameEvent { return newEvt(champB.ID, gameA.ID, nil, nil, nil, nil) },
					buildOwn:   func() *models.ChampionshipGameEvent { return newEvt(champA.ID, gameA.ID, nil, nil, nil, nil) },
					crossID:    func() any { return champB.ID },
					ownID:      func() any { return champA2.ID },
					getRefVal:  func(e models.ChampionshipGameEvent) *int64 { return &e.ChampionshipID },
				},
				{
					column:     "championship_game_id",
					updatable:  true,
					buildCross: func() *models.ChampionshipGameEvent { return newEvt(champA.ID, gameB.ID, nil, nil, nil, nil) },
					buildOwn:   func() *models.ChampionshipGameEvent { return newEvt(champA.ID, gameA.ID, nil, nil, nil, nil) },
					crossID:    func() any { return gameB.ID },
					ownID:      func() any { return gameA2.ID },
					getRefVal:  func(e models.ChampionshipGameEvent) *int64 { return &e.ChampionshipGameID },
				},
				{
					column:     "team_id",
					nullable:   true,
					updatable:  true,
					buildCross: func() *models.ChampionshipGameEvent { return newEvt(champA.ID, gameA.ID, &teamB.ID, nil, nil, nil) },
					buildOwn:   func() *models.ChampionshipGameEvent { return newEvt(champA.ID, gameA.ID, &teamA.ID, nil, nil, nil) },
					buildNil:   func() *models.ChampionshipGameEvent { return newEvt(champA.ID, gameA.ID, nil, nil, nil, nil) },
					crossID:    func() any { return teamB.ID },
					ownID:      func() any { return teamA2.ID },
					getRefVal:  func(e models.ChampionshipGameEvent) *int64 { return e.TeamID },
				},
				{
					column:    "primary_player_id",
					nullable:  true,
					updatable: true,
					buildCross: func() *models.ChampionshipGameEvent {
						return newEvt(champA.ID, gameA.ID, &teamA.ID, &cpB1.ID, nil, nil)
					},
					buildOwn: func() *models.ChampionshipGameEvent {
						return newEvt(champA.ID, gameA.ID, &teamA.ID, &cpA1.ID, nil, nil)
					},
					buildNil:  func() *models.ChampionshipGameEvent { return newEvt(champA.ID, gameA.ID, &teamA.ID, nil, nil, nil) },
					crossID:   func() any { return cpB1.ID },
					ownID:     func() any { return cpA2.ID },
					getRefVal: func(e models.ChampionshipGameEvent) *int64 { return e.PrimaryPlayerID },
				},
				{
					column:    "first_assist_player_id",
					nullable:  true,
					updatable: true,
					buildCross: func() *models.ChampionshipGameEvent {
						return newEvt(champA.ID, gameA.ID, &teamA.ID, &cpA1.ID, &cpB1.ID, nil)
					},
					buildOwn: func() *models.ChampionshipGameEvent {
						return newEvt(champA.ID, gameA.ID, &teamA.ID, &cpA1.ID, &cpA2.ID, nil)
					},
					buildNil: func() *models.ChampionshipGameEvent {
						return newEvt(champA.ID, gameA.ID, &teamA.ID, &cpA1.ID, nil, nil)
					},
					crossID:   func() any { return cpB1.ID },
					ownID:     func() any { return cpA3.ID },
					getRefVal: func(e models.ChampionshipGameEvent) *int64 { return e.FirstAssistPlayerID },
				},
				{
					column:    "second_assist_player_id",
					nullable:  true,
					updatable: true,
					buildCross: func() *models.ChampionshipGameEvent {
						return newEvt(champA.ID, gameA.ID, &teamA.ID, &cpA1.ID, &cpA2.ID, &cpB1.ID)
					},
					buildOwn: func() *models.ChampionshipGameEvent {
						return newEvt(champA.ID, gameA.ID, &teamA.ID, &cpA1.ID, &cpA2.ID, &cpA3.ID)
					},
					buildNil: func() *models.ChampionshipGameEvent {
						return newEvt(champA.ID, gameA.ID, &teamA.ID, &cpA1.ID, &cpA2.ID, nil)
					},
					crossID:   func() any { return cpB1.ID },
					ownID:     func() any { return cpA1.ID },
					getRefVal: func(e models.ChampionshipGameEvent) *int64 { return e.SecondAssistPlayerID },
				},
			}
		},
	})

	// Automatic soft-delete filtering, Delete/SoftDelete/Restore, Or* safety, and Championship.Events relation scope.
	t.Run("soft_delete_isolation", func(t *testing.T) {
		client := newModelIsolationClient[models.ChampionshipGameEvent](t, "events-sd")
		client.Freeze()
		tenantA := client.Create(factories.User)
		tenantB := client.Create(factories.User)
		champA := client.Create(factories.Championship.For("user", tenantA))
		champB := client.Create(factories.Championship.For("user", tenantB))
		gameA := client.Create(factories.ChampionshipGame.For("championship", champA), func(g *models.ChampionshipGame) { g.UserID = tenantA.ID })
		gameB := client.Create(factories.ChampionshipGame.For("championship", champB), func(g *models.ChampionshipGame) { g.UserID = tenantB.ID })

		activeA := client.Create(factories.ChampionshipGameEvent.For("game", gameA), func(e *models.ChampionshipGameEvent) {
			e.UserID = tenantA.ID
			e.ChampionshipID = champA.ID
			e.ElapsedSeconds = 101
		})
		toDeleteA := client.Create(factories.ChampionshipGameEvent.For("game", gameA), func(e *models.ChampionshipGameEvent) {
			e.UserID = tenantA.ID
			e.ChampionshipID = champA.ID
			e.ElapsedSeconds = 202
		})
		toSoftDeleteA := client.Create(factories.ChampionshipGameEvent.For("game", gameA), func(e *models.ChampionshipGameEvent) {
			e.UserID = tenantA.ID
			e.ChampionshipID = champA.ID
			e.ElapsedSeconds = 303
		})
		activeB := client.Create(factories.ChampionshipGameEvent.For("game", gameB), func(e *models.ChampionshipGameEvent) {
			e.UserID = tenantB.ID
			e.ChampionshipID = champB.ID
			e.ElapsedSeconds = 404
		})
		deletedB := client.Create(factories.ChampionshipGameEvent.For("game", gameB), func(e *models.ChampionshipGameEvent) {
			e.UserID = tenantB.ID
			e.ChampionshipID = champB.ID
			e.ElapsedSeconds = 505
		})

		ctxA := client.ActingAs(&tenantA).Context()
		ctxB := client.ActingAs(&tenantB).Context()

		// tenancy.Delete soft-deletes using framework clock (date.Now(ctx)) and keeps the row.
		affected, err := tenancy.Delete[models.ChampionshipGameEvent](ctxA, toDeleteA.ID)
		if err != nil {
			t.Fatalf("tenancy.Delete soft-delete event: %v", err)
		}
		if affected != 1 {
			t.Fatalf("tenancy.Delete affected = %d, want 1", affected)
		}

		// tenancy.SoftDelete alias works identically.
		affected, err = tenancy.SoftDelete[models.ChampionshipGameEvent](ctxA, toSoftDeleteA.ID)
		if err != nil {
			t.Fatalf("tenancy.SoftDelete event: %v", err)
		}
		if affected != 1 {
			t.Fatalf("tenancy.SoftDelete affected = %d, want 1", affected)
		}

		// Deleting an already soft-deleted row affects 0 rows.
		affected, err = tenancy.Delete[models.ChampionshipGameEvent](ctxA, toDeleteA.ID)
		if err != nil {
			t.Fatalf("second tenancy.Delete on soft-deleted event: %v", err)
		}
		if affected != 0 {
			t.Fatalf("second tenancy.Delete affected = %d, want 0", affected)
		}

		// Soft-delete tenant B's deletedB row under ctxB.
		if affected, err := tenancy.Delete[models.ChampionshipGameEvent](ctxB, deletedB.ID); err != nil || affected != 1 {
			t.Fatalf("soft-delete tenant B event: affected=%d err=%v", affected, err)
		}

		// tenancy.Query excludes soft-deleted rows automatically (even with OrWhereEq).
		visibleA, err := tenancy.Query[models.ChampionshipGameEvent](ctxA, nil).Get(ctxA)
		if err != nil {
			t.Fatalf("tenancy.Query active events for tenant A: %v", err)
		}
		if len(visibleA) != 1 || visibleA[0].ID != activeA.ID {
			t.Fatalf("expected only active event %d for tenant A, got %+v", activeA.ID, visibleA)
		}

		orQueryA, err := tenancy.Query[models.ChampionshipGameEvent](ctxA, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
			return q.WhereEq("elapsed_seconds", activeA.ElapsedSeconds).
				OrWhereEq("elapsed_seconds", toDeleteA.ElapsedSeconds).
				OrWhereEq("elapsed_seconds", activeB.ElapsedSeconds).
				OrWhereEq("elapsed_seconds", deletedB.ElapsedSeconds)
		}).Get(ctxA)
		if err != nil {
			t.Fatalf("tenancy.Query OrWhereEq on soft-delete model: %v", err)
		}
		if len(orQueryA) != 1 || orQueryA[0].ID != activeA.ID {
			t.Fatalf("OrWhereEq leaked deleted or cross-tenant event: %+v", orQueryA)
		}

		// tenancy.FindByID and route-bound tenancy.Find return not found / 404 for soft-deleted row.
		if _, err := tenancy.FindByID[models.ChampionshipGameEvent](ctxA, toDeleteA.ID); !db.IsNotFound(err) {
			t.Fatalf("FindByID on soft-deleted event: got err=%v, want not found", err)
		}
		client.ActingAs(&tenantA).
			GetJSON(fmt.Sprintf("/_test/isolation/events-sd/%d", toDeleteA.ID)).
			AssertNotFound()

		// Update on soft-deleted row affects 0 and does not mutate the row.
		affected, err = tenancy.Update[models.ChampionshipGameEvent](ctxA, toDeleteA.ID, db.Values{"elapsed_seconds": 999})
		if err != nil {
			t.Fatalf("Update on soft-deleted event returned err: %v", err)
		}
		if affected != 0 {
			t.Fatalf("Update on soft-deleted event affected %d, want 0", affected)
		}

		// Attempting to write deleted_at via tenancy.Update is rejected.
		if _, err := tenancy.Update[models.ChampionshipGameEvent](ctxA, activeA.ID, db.Values{"deleted_at": client.Now()}); !errors.Is(err, tenancy.ErrColumnNotAllowed) {
			t.Fatalf("Update deleted_at column: err=%v, want ErrColumnNotAllowed", err)
		}

		// QueryWithTrashed returns A's active + deleted rows (with deleted_at == frozen clock) and NEVER B's rows.
		trashedA, err := tenancy.QueryWithTrashed[models.ChampionshipGameEvent](ctxA, nil).OrderBy("id").Get(ctxA)
		if err != nil {
			t.Fatalf("QueryWithTrashed tenant A: %v", err)
		}
		if len(trashedA) != 3 {
			t.Fatalf("QueryWithTrashed tenant A count = %d, want 3", len(trashedA))
		}
		trashedOrA, err := tenancy.QueryWithTrashed[models.ChampionshipGameEvent](ctxA, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
			return q.WhereEq("elapsed_seconds", toDeleteA.ElapsedSeconds).
				OrWhereEq("elapsed_seconds", activeB.ElapsedSeconds).
				OrWhereEq("elapsed_seconds", deletedB.ElapsedSeconds)
		}).OrderBy("id").Get(ctxA)
		if err != nil {
			t.Fatalf("QueryWithTrashed OrWhereEq tenant A: %v", err)
		}
		if len(trashedOrA) != 1 || trashedOrA[0].ID != toDeleteA.ID {
			t.Fatalf("QueryWithTrashed OrWhereEq leaked tenant B or missed deleted A: %+v", trashedOrA)
		}
		for _, ev := range trashedA {
			if ev.UserID != tenantA.ID {
				t.Fatalf("QueryWithTrashed leaked tenant B row: %+v", ev)
			}
			if ev.ID == toDeleteA.ID {
				if ev.DeletedAt == nil {
					t.Fatalf("expected deleted_at to be populated on %d", toDeleteA.ID)
				}
				if !ev.DeletedAt.Truncate(time.Microsecond).Equal(client.Now().Truncate(time.Microsecond)) {
					t.Fatalf("deleted_at = %v, want frozen clock %v", ev.DeletedAt, client.Now())
				}
				if ev.ElapsedSeconds != 202 {
					t.Fatalf("soft-deleted row mutated by Update: elapsed_seconds=%d, want 202", ev.ElapsedSeconds)
				}
			}
		}

		// Restore on another tenant's soft-deleted row affects 0 and keeps it deleted.
		affected, err = tenancy.Restore[models.ChampionshipGameEvent](ctxA, deletedB.ID)
		if err != nil {
			t.Fatalf("cross-tenant Restore err: %v", err)
		}
		if affected != 0 {
			t.Fatalf("cross-tenant Restore affected %d, want 0", affected)
		}
		if _, err := tenancy.FindByID[models.ChampionshipGameEvent](ctxB, deletedB.ID); !db.IsNotFound(err) {
			t.Fatalf("tenant B deleted event should stay deleted after cross-tenant Restore: err=%v", err)
		}

		// Restore on already-active row affects 0.
		affected, err = tenancy.Restore[models.ChampionshipGameEvent](ctxA, activeA.ID)
		if err != nil {
			t.Fatalf("Restore active event err: %v", err)
		}
		if affected != 0 {
			t.Fatalf("Restore active event affected %d, want 0", affected)
		}

		// Relationships Championship.Events and ChampionshipGame.Events with scope=WithoutDeleted hide deleted events.
		loadedChamp, err := tenancy.Query[models.Championship](ctxA, nil).With("events").First(ctxA)
		if err != nil {
			t.Fatalf("load champA with events: %v", err)
		}
		if len(loadedChamp.Events) != 1 || loadedChamp.Events[0].ID != activeA.ID || loadedChamp.Events[0].UserID != tenantA.ID {
			t.Fatalf("Championship.Events expected [%d], got %+v", activeA.ID, loadedChamp.Events)
		}

		loadedGame, err := tenancy.Query[models.ChampionshipGame](ctxA, nil).With("events").First(ctxA)
		if err != nil {
			t.Fatalf("load gameA with events: %v", err)
		}
		if len(loadedGame.Events) != 1 || loadedGame.Events[0].ID != activeA.ID {
			t.Fatalf("ChampionshipGame.Events expected [%d], got %+v", activeA.ID, loadedGame.Events)
		}

		// Restore brings A's deleted event back.
		affected, err = tenancy.Restore[models.ChampionshipGameEvent](ctxA, toDeleteA.ID)
		if err != nil {
			t.Fatalf("Restore own deleted event: %v", err)
		}
		if affected != 1 {
			t.Fatalf("Restore own deleted event affected = %d, want 1", affected)
		}
		restored, err := tenancy.FindByID[models.ChampionshipGameEvent](ctxA, toDeleteA.ID)
		if err != nil {
			t.Fatalf("FindByID restored event: %v", err)
		}
		if restored.DeletedAt != nil {
			t.Fatalf("expected nil deleted_at after Restore, got %v", restored.DeletedAt)
		}
		afterRestoreChamp, err := tenancy.Query[models.Championship](ctxA, nil).With("events").First(ctxA)
		if err != nil {
			t.Fatalf("reload champA with events after restore: %v", err)
		}
		if len(afterRestoreChamp.Events) != 2 {
			t.Fatalf("Championship.Events after restore count = %d, want 2", len(afterRestoreChamp.Events))
		}
	})
}

func TestTenantIsolation_ChampionshipAuditLog(t *testing.T) {
	var champA, champA2, champB models.Championship
	var gameA, gameA2, gameB models.ChampionshipGame
	var recordedAt time.Time

	runInsertOnlyTenantIsolationSuite[models.ChampionshipAuditLog, *models.ChampionshipAuditLog](t, insertOnlyTenantIsolationSpec[models.ChampionshipAuditLog]{
		routeSlug:   "championship-audit-logs",
		filterCol:   "action",
		filterMine:  "action_alpha",
		filterOther: "action_beta",
		getID:       func(m models.ChampionshipAuditLog) int64 { return m.ID },
		getUserID:   func(m models.ChampionshipAuditLog) int64 { return m.UserID },
		createBoth: func(t *testing.T, client *laraveltest.Client, tenantA, tenantB models.User) (models.ChampionshipAuditLog, models.ChampionshipAuditLog) {
			champA = client.Create(factories.Championship.For("user", tenantA))
			champA2 = client.Create(factories.Championship.For("user", tenantA))
			champB = client.Create(factories.Championship.For("user", tenantB))
			gameA = client.Create(factories.ChampionshipGame.For("championship", champA), func(g *models.ChampionshipGame) { g.UserID = tenantA.ID })
			gameA2 = client.Create(factories.ChampionshipGame.For("championship", champA2), func(g *models.ChampionshipGame) { g.UserID = tenantA.ID })
			gameB = client.Create(factories.ChampionshipGame.For("championship", champB), func(g *models.ChampionshipGame) { g.UserID = tenantB.ID })
			recordedAt = client.Now()

			a := client.Create(factories.ChampionshipAuditLog.For("championship", champA), func(l *models.ChampionshipAuditLog) {
				l.UserID = tenantA.ID
				l.ActorUserID = tenantA.ID
				l.Action = "action_alpha"
				l.Reason = new("Motivo Alpha")
			})
			b := client.Create(factories.ChampionshipAuditLog.For("championship", champB), func(l *models.ChampionshipAuditLog) {
				l.UserID = tenantB.ID
				l.ActorUserID = tenantB.ID
				l.Action = "action_beta"
				l.Reason = new("Motivo Beta")
			})
			return a, b
		},
		forgedNew: func(_, tenantB models.User, mine models.ChampionshipAuditLog) *models.ChampionshipAuditLog {
			return &models.ChampionshipAuditLog{
				ChampionshipID: champA.ID,
				ActorUserID:    tenantB.ID, // intentionally forged; tenancy.Create must stamp tenantA.ID
				Action:         "action_forged",
				Reason:         new("Motivo inicial"),
				RecordedAt:     mine.RecordedAt,
			}
		},
		fkCases: func() []fkCrossTenantCase[models.ChampionshipAuditLog] {
			newAudit := func(cID int64, gID *int64) *models.ChampionshipAuditLog {
				return &models.ChampionshipAuditLog{
					ChampionshipID:     cID,
					ChampionshipGameID: gID,
					Action:             "fk_check",
					RecordedAt:         recordedAt,
				}
			}
			return []fkCrossTenantCase[models.ChampionshipAuditLog]{
				{
					column:     "championship_id",
					buildCross: func() *models.ChampionshipAuditLog { return newAudit(champB.ID, nil) },
					buildOwn:   func() *models.ChampionshipAuditLog { return newAudit(champA.ID, nil) },
					crossID:    func() any { return champB.ID },
					ownID:      func() any { return champA2.ID },
					getRefVal:  func(l models.ChampionshipAuditLog) *int64 { return &l.ChampionshipID },
				},
				{
					column:     "championship_game_id",
					nullable:   true,
					buildCross: func() *models.ChampionshipAuditLog { return newAudit(champA.ID, &gameB.ID) },
					buildOwn:   func() *models.ChampionshipAuditLog { return newAudit(champA.ID, &gameA.ID) },
					buildNil:   func() *models.ChampionshipAuditLog { return newAudit(champA.ID, nil) },
					crossID:    func() any { return gameB.ID },
					ownID:      func() any { return gameA2.ID },
					getRefVal:  func(l models.ChampionshipAuditLog) *int64 { return l.ChampionshipGameID },
				},
			}
		},
	})

	// ActorUserID is forced to the authenticated tenant on Create and ChampionshipAuditLog is strictly insert-only.
	t.Run("actor_user_id_forced_and_insert_only", func(t *testing.T) {
		var sample models.ChampionshipAuditLog
		if _, isUpdatable := any(sample).(tenancy.Updatable); isUpdatable {
			t.Fatal("ChampionshipAuditLog must NOT implement tenancy.Updatable")
		}
		if _, hasMethod := reflect.TypeFor[models.ChampionshipAuditLog]().MethodByName("UpdatableColumns"); hasMethod {
			t.Fatal("ChampionshipAuditLog must NOT expose UpdatableColumns()")
		}
		if !sample.IsInsertOnly() {
			t.Fatal("ChampionshipAuditLog.IsInsertOnly() must be true")
		}

		client := tests.New(t)
		tenantA := client.Create(factories.User)
		tenantB := client.Create(factories.User)
		champA := client.Create(factories.Championship.For("user", tenantA))
		ctxA := client.ActingAs(&tenantA).Context()

		entry := models.ChampionshipAuditLog{
			ChampionshipID: champA.ID,
			ActorUserID:    tenantB.ID,
			Action:         "forged_actor",
			RecordedAt:     client.Now(),
		}
		if err := tenancy.Create(ctxA, &entry); err != nil {
			t.Fatalf("create audit log with forged actor_user_id: %v", err)
		}
		if entry.ActorUserID != tenantA.ID {
			t.Fatalf("stored ActorUserID = %d, want %d", entry.ActorUserID, tenantA.ID)
		}

		reloaded, err := tenancy.FindByID[models.ChampionshipAuditLog](ctxA, entry.ID)
		if err != nil {
			t.Fatalf("reload audit log: %v", err)
		}
		if reloaded.ActorUserID != tenantA.ID {
			t.Fatalf("DB ActorUserID = %d, want %d", reloaded.ActorUserID, tenantA.ID)
		}

		if affected, err := tenancy.Delete[models.ChampionshipAuditLog](ctxA, entry.ID); !errors.Is(err, tenancy.ErrImmutableModel) || affected != 0 {
			t.Fatalf("Delete audit log: affected=%d err=%v, want 0 / ErrImmutableModel", affected, err)
		}
		if affected, err := tenancy.DeleteWhere[models.ChampionshipAuditLog](ctxA, func(q *tenancy.Filter[models.ChampionshipAuditLog]) *tenancy.Filter[models.ChampionshipAuditLog] {
			return q.WhereEq("championship_id", champA.ID)
		}); !errors.Is(err, tenancy.ErrImmutableModel) || affected != 0 {
			t.Fatalf("DeleteWhere audit log: affected=%d err=%v, want 0 / ErrImmutableModel", affected, err)
		}

		stillThere, err := tenancy.FindByID[models.ChampionshipAuditLog](ctxA, entry.ID)
		if err != nil || stillThere.ID != entry.ID {
			t.Fatalf("audit log must remain intact after rejected delete: got=%+v err=%v", stillThere, err)
		}
	})
}

func TestPublicLinkColumnsRejectedByTenancyUpdate(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	ctx := client.ActingAs(&owner).Context()

	player := client.Create(factories.Player.For("user", owner))
	match := client.Create(factories.HockeyMatch.For("user", owner))
	champ := client.Create(factories.Championship.For("user", owner))

	tokenCols := db.Values{
		"public_token_hash": strings.Repeat("a", 64),
		"public_token_enc":  "encrypted-secret",
		"public_enabled_at": client.Now(),
	}

	for col, val := range tokenCols {
		if affected, err := tenancy.Update[models.Player](ctx, player.ID, db.Values{col: val}); !errors.Is(err, tenancy.ErrColumnNotAllowed) || affected != 0 {
			t.Fatalf("Player update %s: affected=%d err=%v, want 0 / ErrColumnNotAllowed", col, affected, err)
		}
		if affected, err := tenancy.Update[models.HockeyMatch](ctx, match.ID, db.Values{col: val}); !errors.Is(err, tenancy.ErrColumnNotAllowed) || affected != 0 {
			t.Fatalf("HockeyMatch update %s: affected=%d err=%v, want 0 / ErrColumnNotAllowed", col, affected, err)
		}
		if affected, err := tenancy.Update[models.Championship](ctx, champ.ID, db.Values{col: val}); !errors.Is(err, tenancy.ErrColumnNotAllowed) || affected != 0 {
			t.Fatalf("Championship update %s: affected=%d err=%v, want 0 / ErrColumnNotAllowed", col, affected, err)
		}
	}

	reloadedPlayer, _ := tenancy.FindByID[models.Player](ctx, player.ID)
	reloadedMatch, _ := tenancy.FindByID[models.HockeyMatch](ctx, match.ID)
	reloadedChamp, _ := tenancy.FindByID[models.Championship](ctx, champ.ID)
	if reloadedPlayer.PublicTokenHash != nil || reloadedPlayer.PublicTokenEnc != nil || reloadedPlayer.PublicEnabledAt != nil {
		t.Fatalf("Player public token columns mutated: %+v", reloadedPlayer)
	}
	if reloadedMatch.PublicTokenHash != nil || reloadedMatch.PublicTokenEnc != nil || reloadedMatch.PublicEnabledAt != nil {
		t.Fatalf("HockeyMatch public token columns mutated: %+v", reloadedMatch)
	}
	if reloadedChamp.PublicTokenHash != nil || reloadedChamp.PublicTokenEnc != nil || reloadedChamp.PublicEnabledAt != nil {
		t.Fatalf("Championship public token columns mutated: %+v", reloadedChamp)
	}
}

func TestAllTenantOwnedTablesHaveIsolationTests(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	tables, err := schema.Tables(ctx)
	if err != nil {
		t.Fatalf("schema.Tables: %v", err)
	}

	for tbl, reason := range nonTenantTables {
		if strings.TrimSpace(reason) == "" {
			t.Fatalf("nonTenantTables[%q] must have a non-empty justification", tbl)
		}
	}

	registered := make(map[string]tenantTableEntry, len(tenantIsolationRegistry))
	for _, entry := range tenantIsolationRegistry {
		if _, exists := registered[entry.table]; exists {
			t.Fatalf("duplicate tenantIsolationRegistry entry for %q", entry.table)
		}
		if _, isNonTenant := nonTenantTables[entry.table]; isNonTenant {
			t.Fatalf("table %q cannot be in both tenantIsolationRegistry and nonTenantTables", entry.table)
		}
		registered[entry.table] = entry
	}

	var tenantTablesFromSchema []string
	for _, tbl := range tables {
		hasUserID, err := schema.HasColumn(ctx, tbl.Name, "user_id")
		if err != nil {
			t.Fatalf("schema.HasColumn(%s, user_id): %v", tbl.Name, err)
		}
		if !hasUserID {
			if _, ok := nonTenantTables[tbl.Name]; !ok {
				t.Fatalf("table %q has no user_id column and is missing from nonTenantTables with a justification", tbl.Name)
			}
			continue
		}
		if tbl.Name == "sessions" {
			if _, ok := nonTenantTables[tbl.Name]; !ok {
				t.Fatalf("sessions must be listed in nonTenantTables")
			}
			continue
		}
		tenantTablesFromSchema = append(tenantTablesFromSchema, tbl.Name)
	}

	for _, tableName := range tenantTablesFromSchema {
		entry, ok := registered[tableName]
		if !ok {
			t.Fatalf("tenant-owned table %q has user_id column but is missing a TestTenantIsolation_* entry in tenantIsolationRegistry", tableName)
		}
		if entry.isolationTestRef == "" {
			t.Fatalf("table %q has empty isolationTestRef", tableName)
		}
	}

	featureFuncs := parseFeatureTestFuncs(t)

	for tableName, entry := range registered {
		if !slices.Contains(tenantTablesFromSchema, tableName) {
			t.Fatalf("registered table %q not found among schema tables with user_id (%v)", tableName, tenantTablesFromSchema)
		}

		fn, ok := featureFuncs[entry.isolationTestRef]
		if !ok {
			t.Fatalf("table %q isolationTestRef %q does not exist in tests/feature/*_test.go", tableName, entry.isolationTestRef)
		}
		if skipCall, hasSkip := funcHasSkip(fn, featureFuncs, map[string]bool{}); hasSkip {
			t.Fatalf("table %q isolation test %q must not call %s", tableName, entry.isolationTestRef, skipCall)
		}

		if entry.insertOnly {
			if _, isUpdatable := entry.modelSample.(tenancy.Updatable); isUpdatable {
				t.Fatalf("insert-only table %q must not implement tenancy.Updatable", tableName)
			}
			io, isInsertOnly := entry.modelSample.(tenancy.InsertOnly)
			if !isInsertOnly || !io.IsInsertOnly() {
				t.Fatalf("insert-only table %q must implement tenancy.InsertOnly with IsInsertOnly() == true", tableName)
			}
			if !funcCallsTarget(fn, "runInsertOnlyTenantIsolationSuite", featureFuncs, map[string]bool{}) {
				t.Fatalf("table %q isolation test %q does not invoke runInsertOnlyTenantIsolationSuite", tableName, entry.isolationTestRef)
			}
			continue
		}

		updatable, ok := entry.modelSample.(tenancy.Updatable)
		if !ok {
			t.Fatalf("table %q model must implement tenancy.Updatable", tableName)
		}
		if !funcCallsTarget(fn, "runTenantIsolationSuite", featureFuncs, map[string]bool{}) {
			t.Fatalf("table %q isolation test %q does not invoke runTenantIsolationSuite", tableName, entry.isolationTestRef)
		}

		cols := updatable.UpdatableColumns()
		if len(cols) == 0 {
			t.Fatalf("table %q UpdatableColumns() must not be empty", tableName)
		}
		sdCol := ""
		if sd, ok := entry.modelSample.(tenancy.SoftDeletes); ok {
			sdCol = sd.SoftDeleteColumn()
		}
		for _, col := range cols {
			switch col {
			case "id", "created_at", "user_id", "updated_at",
				"public_token_hash", "public_token_enc", "public_enabled_at", "actor_user_id":
				t.Fatalf("table %q UpdatableColumns() must not contain protected column %q", tableName, col)
			}
			if sdCol != "" && col == sdCol {
				t.Fatalf("table %q UpdatableColumns() must not contain soft-delete column %q", tableName, col)
			}
			exists, err := schema.HasColumn(ctx, tableName, col)
			if err != nil {
				t.Fatalf("schema.HasColumn(%s, %s): %v", tableName, col, err)
			}
			if !exists {
				t.Fatalf("table %q UpdatableColumns() lists non-existent column %q", tableName, col)
			}
		}
	}
}

func TestAllTenantOwnedTablesHaveTenantRefs(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	tenantTables := make(map[string]bool, len(tenantIsolationRegistry))
	for _, entry := range tenantIsolationRegistry {
		tenantTables[entry.table] = true
	}

	for tbl, cols := range tenantRefExceptions {
		for col, reason := range cols {
			if strings.TrimSpace(reason) == "" {
				t.Fatalf("tenantRefExceptions[%q][%q] must have a non-empty reason", tbl, col)
			}
		}
	}

	for _, entry := range tenantIsolationRegistry {
		cols, err := schema.Columns(ctx, entry.table)
		if err != nil {
			t.Fatalf("schema.Columns(%s): %v", entry.table, err)
		}
		fks, err := schema.ForeignKeys(ctx, entry.table)
		if err != nil {
			t.Fatalf("schema.ForeignKeys(%s): %v", entry.table, err)
		}

		fkTargetByCol := make(map[string]string, len(fks))
		for _, fk := range fks {
			if len(fk.Columns) == 1 {
				fkTargetByCol[fk.Columns[0]] = fk.ForeignTable
			}
		}

		var refs map[string]string
		if tr, ok := entry.modelSample.(tenancy.TenantRefs); ok {
			refs = tr.TenantRefs()
		}

		exceptions := tenantRefExceptions[entry.table]
		for _, col := range cols {
			if col.Name == "user_id" || !strings.HasSuffix(col.Name, "_id") {
				continue
			}
			target, inRefs := refs[col.Name]
			_, inExceptions := exceptions[col.Name]
			if !inRefs && !inExceptions {
				t.Fatalf("tenant-owned table %q has FK column %q without entry in %T.TenantRefs() or tenantRefExceptions",
					entry.table, col.Name, entry.modelSample)
			}
			if inRefs && inExceptions {
				t.Fatalf("column %s.%s cannot be in both TenantRefs() and tenantRefExceptions", entry.table, col.Name)
			}
			if inRefs {
				if !tenantTables[target] {
					t.Fatalf("%s.%s TenantRefs target %q is not a registered tenant-owned table", entry.table, col.Name, target)
				}
				if fkTable, hasFK := fkTargetByCol[col.Name]; hasFK && fkTable != target {
					t.Fatalf("%s.%s TenantRefs target %q does not match schema FK table %q", entry.table, col.Name, target, fkTable)
				}
			}
		}

		for _, col := range slices.Sorted(maps.Keys(refs)) {
			hasCol, err := schema.HasColumn(ctx, entry.table, col)
			if err != nil {
				t.Fatalf("schema.HasColumn(%s, %s): %v", entry.table, col, err)
			}
			if !hasCol {
				t.Fatalf("%T.TenantRefs() declares unknown column %q on table %q", entry.modelSample, col, entry.table)
			}
		}
	}
}

func parseFeatureTestFuncs(t *testing.T) map[string]*ast.FuncDecl {
	t.Helper()

	root := findRepoRoot(t)
	dir := filepath.Join(root, "tests", "feature")
	funcs := map[string]*ast.FuncDecl{}
	fset := token.NewFileSet()

	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, parseErr := parser.ParseFile(fset, path, nil, 0)
		if parseErr != nil {
			return parseErr
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Body == nil {
				continue
			}
			funcs[fn.Name.Name] = fn
		}
		return nil
	})
	if err != nil {
		t.Fatalf("parse feature tests: %v", err)
	}
	return funcs
}

func calledIdentName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.IndexExpr:
		return calledIdentName(e.X)
	case *ast.IndexListExpr:
		return calledIdentName(e.X)
	}
	return ""
}

func funcCallsTarget(fn *ast.FuncDecl, target string, all map[string]*ast.FuncDecl, visited map[string]bool) bool {
	if fn == nil || fn.Body == nil || visited[fn.Name.Name] {
		return false
	}
	visited[fn.Name.Name] = true

	found := false
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		name := calledIdentName(call.Fun)
		if name == "" {
			return true
		}
		if name == target {
			found = true
			return false
		}
		if helper, exists := all[name]; exists && funcCallsTarget(helper, target, all, visited) {
			found = true
			return false
		}
		return true
	})
	return found
}

func funcHasSkip(fn *ast.FuncDecl, all map[string]*ast.FuncDecl, visited map[string]bool) (string, bool) {
	if fn == nil || fn.Body == nil || visited[fn.Name.Name] {
		return "", false
	}
	visited[fn.Name.Name] = true

	var hit string
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if hit != "" {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
			switch sel.Sel.Name {
			case "Skip", "SkipNow", "Skipf":
				hit = sel.Sel.Name
				return false
			}
		}
		if name := calledIdentName(call.Fun); name != "" {
			if helper, exists := all[name]; exists {
				if sub, has := funcHasSkip(helper, all, visited); has {
					hit = sub
					return false
				}
			}
		}
		return true
	})
	return hit, hit != ""
}
