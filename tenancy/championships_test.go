package tenancy

import (
	"context"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/db/postgres"

	"app/models"
)

func TestChampionshipLockQueriesEmitForUpdateAndUserScope(t *testing.T) {
	pgConn, err := db.Open(db.Config{URL: "postgres://user:pass@127.0.0.1:1/hockey_test"}, postgres.Driver)
	if err != nil {
		t.Fatalf("open lazy postgres db: %v", err)
	}
	defer func() { _ = pgConn.Close() }()

	ctx := pgConn.Context(context.Background())

	type sqlProvider interface {
		ToSQL(context.Context) (string, []any, error)
	}

	queries := map[string]sqlProvider{
		"LockChampionship":       lockChampionshipQuery(11, 22),
		"LockChampionshipTeam":   lockChampionshipTeamQuery(11, 22, 33),
		"LockChampionshipTeams":  lockChampionshipTeamsQuery(11, 22),
		"LockChampionshipPlayer": lockChampionshipPlayerQuery(11, 22, 44),
		"LockChampionshipGame":   lockChampionshipGameQuery(11, 22, 55),
		"LockChampionshipGames": lockChampionshipGamesQuery(11, 22, func(f *Filter[models.ChampionshipGame]) *Filter[models.ChampionshipGame] {
			return f.WhereEq("phase", "group").OrWhereEq("slot_key", "FINAL")
		}),
		"LockChampionshipGameEventWithTrashed": lockChampionshipGameEventWithTrashedQuery(11, 22, 55, 66),
	}

	for name, q := range queries {
		t.Run(name, func(t *testing.T) {
			sqlStr, _, err := q.ToSQL(ctx)
			if err != nil {
				t.Fatalf("ToSQL(%s): %v", name, err)
			}
			lower := strings.ToLower(sqlStr)
			if !strings.Contains(lower, "for update") {
				t.Fatalf("%s SQL missing FOR UPDATE: %s", name, sqlStr)
			}
			if !strings.Contains(lower, `"user_id"`) && !strings.Contains(lower, "user_id") {
				t.Fatalf("%s SQL missing user_id scope: %s", name, sqlStr)
			}
		})
	}
}
