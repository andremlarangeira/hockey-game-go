package players

import (
	"context"
	"errors"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/database/migrations"
	"app/models"
	"app/tenancy"
)

func TestSyncPresenceRollsBackTransactionOnMidBatchFailure(t *testing.T) {
	client := laraveltest.New(t,
		laravel.Options{
			Drivers:    []db.Driver{sqlite.Driver},
			Migrations: migrations.All,
		},
		laraveltest.Env(map[string]string{
			"APP_ENV":        "testing",
			"DATABASE_URL":   "sqlite::memory:",
			"SESSION_DRIVER": "memory",
			"CACHE_STORE":    "memory",
		}),
		laraveltest.RefreshDatabase,
	)

	team := client.Create(factories.User)
	p1 := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.JerseyNumber = 10
		p.Present = true
	})
	p2 := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.JerseyNumber = 20
		p.Present = true
	})

	ctx := client.ActingAs(&team).Context()
	ts := client.Now().Add(time.Minute).UTC()

	calls := 0
	injectedErr := errors.New("simulated mid-batch failure")
	_, _, err := syncPresence(ctx, []SyncPresenceChange{
		{PlayerID: p1.ID, Present: false, ChangedAt: ts},
		{PlayerID: p2.ID, Present: false, ChangedAt: ts},
	}, func(txCtx context.Context, id int64, values db.Values) (int64, error) {
		calls++
		if calls == 2 {
			return 0, injectedErr
		}
		return tenancy.Update[models.Player](txCtx, id, values)
	})
	if !errors.Is(err, injectedErr) {
		t.Fatalf("expected injected error, got %v", err)
	}

	reloaded1, _ := tenancy.FindByID[models.Player](ctx, p1.ID)
	reloaded2, _ := tenancy.FindByID[models.Player](ctx, p2.ID)
	if !reloaded1.Present || reloaded1.PresenceChangedAt != nil {
		t.Fatalf("expected p1 rolled back after mid-batch error, got %+v", reloaded1)
	}
	if !reloaded2.Present || reloaded2.PresenceChangedAt != nil {
		t.Fatalf("expected p2 unchanged after mid-batch error, got %+v", reloaded2)
	}
}
