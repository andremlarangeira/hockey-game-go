package tenancy

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/numeric"

	"app/database/migrations"
	"app/models"
)

func testLocalDatabaseURL() string {
	raw := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if raw == "" {
		return "sqlite::memory:"
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "sqlite::memory:"
	}
	switch strings.ToLower(u.Scheme) {
	case "postgres", "postgresql":
		host := strings.ToLower(u.Hostname())
		if host == "127.0.0.1" || host == "localhost" || strings.HasPrefix(u.Query().Get("host"), "/") {
			return raw
		}
	}
	return "sqlite::memory:"
}

func randomTestAppKey(t *testing.T) string {
	t.Helper()
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("rand read: %v", err)
	}
	return "base64:" + base64.StdEncoding.EncodeToString(buf)
}

func TestUpdatePublicLinkColumnsRejectsUnauthenticatedAndDisallowedKeys(t *testing.T) {
	if _, err := updatePublicLinkColumns[models.Player](context.Background(), 1, db.Values{
		"public_enabled_at": nil,
	}); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("unauthenticated updatePublicLinkColumns err = %v, want auth.ErrUnauthenticated", err)
	}

	authCtx := auth.WithUser(context.Background(), &models.User{ID: 1})
	badPayloads := []db.Values{
		{"name": "Hack"},
		{"user_id": int64(2)},
		{"id": int64(99)},
		{"public_token_hash": "abc", "level": "5.0"},
	}
	for i, vals := range badPayloads {
		if _, err := updatePublicLinkColumns[models.Player](authCtx, 1, vals); !errors.Is(err, ErrColumnNotAllowed) {
			t.Fatalf("case %d: updatePublicLinkColumns err = %v, want ErrColumnNotAllowed", i, err)
		}
	}
}

func TestUpdatePublicLinkColumnsCrossTenantBlocked(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{
		Drivers:    []db.Driver{postgres.Driver, sqlite.Driver},
		Migrations: migrations.All,
	}, laraveltest.Env(map[string]string{
		"APP_ENV":        "testing",
		"APP_KEY":        randomTestAppKey(t),
		"DATABASE_URL":   testLocalDatabaseURL(),
		"SESSION_DRIVER": "memory",
		"CACHE_STORE":    "memory",
	}), laraveltest.RefreshDatabase)

	ctx := client.Context()

	userA := models.User{Name: "Time A", Email: "tenanta@example.test", Password: "hashed-password"}
	if err := model.Create(ctx, &userA); err != nil {
		t.Fatalf("create userA: %v", err)
	}
	userB := models.User{Name: "Time B", Email: "tenantb@example.test", Password: "hashed-password"}
	if err := model.Create(ctx, &userB); err != nil {
		t.Fatalf("create userB: %v", err)
	}

	ctxA := auth.WithUser(ctx, &userA)
	ctxB := auth.WithUser(ctx, &userB)

	playerB := models.NewPlayer("Atleta B", 10, numeric.MustParse("4.0"))
	playerB.UserID = userB.ID
	if err := model.Create(ctx, &playerB); err != nil {
		t.Fatalf("create playerB: %v", err)
	}
	matchB := models.HockeyMatch{
		UserID:    userB.ID,
		HomeScore: 2,
		AwayScore: 1,
		Roster: db.NewJSON(models.MatchRoster{
			Home: models.RosterTeam{Name: "Casa B", Color: "#166534"},
			Away: models.RosterTeam{Name: "Fora B", Color: "#2563eb"},
		}),
	}
	if err := model.Create(ctx, &matchB); err != nil {
		t.Fatalf("create matchB: %v", err)
	}
	champB := models.Championship{
		UserID: userB.ID,
		Name:   "Copa B",
		City:   "Curitiba",
		Status: models.ChampionshipStatusDraft,
		Rules:  db.NewJSON(models.DefaultChampionshipRules()),
	}
	if err := model.Create(ctx, &champB); err != nil {
		t.Fatalf("create champB: %v", err)
	}

	playerTokB, err := EnablePlayerPublicLink(ctxB, playerB.ID)
	if err != nil {
		t.Fatalf("EnablePlayerPublicLink(B): %v", err)
	}
	matchTokB, err := EnableMatchPublicLink(ctxB, matchB.ID)
	if err != nil {
		t.Fatalf("EnableMatchPublicLink(B): %v", err)
	}
	champTokB, err := EnableChampionshipPublicLink(ctxB, champB.ID)
	if err != nil {
		t.Fatalf("EnableChampionshipPublicLink(B): %v", err)
	}

	type tokenCols struct {
		PublicTokenHash *string
		PublicTokenEnc  *string
		PublicEnabledAt *time.Time
	}
	readCols := func(table string, id int64) tokenCols {
		t.Helper()
		row, err := db.Table(table).
			Select("public_token_hash", "public_token_enc", "public_enabled_at").
			WhereEq("id", id).
			First[tokenCols](ctx)
		if err != nil {
			t.Fatalf("read %s(%d): %v", table, id, err)
		}
		return row
	}
	beforePlayer := readCols("players", playerB.ID)
	beforeMatch := readCols("matches", matchB.ID)
	beforeChamp := readCols("championships", champB.ID)

	// Acting as tenant A with tenant B's resource IDs must affect 0 rows and mutate nothing.
	for _, attempt := range []db.Values{
		{"public_enabled_at": nil},
		{"public_token_hash": strings.Repeat("a", 64), "public_token_enc": "forged", "public_enabled_at": nil},
	} {
		affectedP, err := updatePublicLinkColumns[models.Player](ctxA, playerB.ID, attempt)
		if err != nil || affectedP != 0 {
			t.Fatalf("cross-tenant player updatePublicLinkColumns affected=%d err=%v, want 0/nil", affectedP, err)
		}
		affectedM, err := updatePublicLinkColumns[models.HockeyMatch](ctxA, matchB.ID, attempt)
		if err != nil || affectedM != 0 {
			t.Fatalf("cross-tenant match updatePublicLinkColumns affected=%d err=%v, want 0/nil", affectedM, err)
		}
		affectedC, err := updatePublicLinkColumns[models.Championship](ctxA, champB.ID, attempt)
		if err != nil || affectedC != 0 {
			t.Fatalf("cross-tenant championship updatePublicLinkColumns affected=%d err=%v, want 0/nil", affectedC, err)
		}
	}

	afterPlayer := readCols("players", playerB.ID)
	if *afterPlayer.PublicTokenHash != *beforePlayer.PublicTokenHash ||
		*afterPlayer.PublicTokenEnc != *beforePlayer.PublicTokenEnc ||
		!afterPlayer.PublicEnabledAt.Equal(*beforePlayer.PublicEnabledAt) {
		t.Fatalf("tenant A mutated player B public link columns: before=%+v after=%+v", beforePlayer, afterPlayer)
	}
	afterMatch := readCols("matches", matchB.ID)
	if *afterMatch.PublicTokenHash != *beforeMatch.PublicTokenHash ||
		*afterMatch.PublicTokenEnc != *beforeMatch.PublicTokenEnc ||
		!afterMatch.PublicEnabledAt.Equal(*beforeMatch.PublicEnabledAt) {
		t.Fatalf("tenant A mutated match B public link columns: before=%+v after=%+v", beforeMatch, afterMatch)
	}
	afterChamp := readCols("championships", champB.ID)
	if *afterChamp.PublicTokenHash != *beforeChamp.PublicTokenHash ||
		*afterChamp.PublicTokenEnc != *beforeChamp.PublicTokenEnc ||
		!afterChamp.PublicEnabledAt.Equal(*beforeChamp.PublicEnabledAt) {
		t.Fatalf("tenant A mutated championship B public link columns: before=%+v after=%+v", beforeChamp, afterChamp)
	}

	if _, err := ResolvePublicPlayer(ctx, playerTokB); err != nil {
		t.Fatalf("player B public token stopped resolving after cross-tenant attempt: %v", err)
	}
	if _, err := ResolvePublicMatch(ctx, matchTokB); err != nil {
		t.Fatalf("match B public token stopped resolving after cross-tenant attempt: %v", err)
	}
	if _, err := ResolvePublicChampionship(ctx, champTokB); err != nil {
		t.Fatalf("championship B public token stopped resolving after cross-tenant attempt: %v", err)
	}

	// Positive control: tenant B can clear its own columns via updatePublicLinkColumns.
	affectedOwn, err := updatePublicLinkColumns[models.Player](ctxB, playerB.ID, db.Values{
		"public_enabled_at": nil,
	})
	if err != nil || affectedOwn != 1 {
		t.Fatalf("owner updatePublicLinkColumns affected=%d err=%v, want 1/nil", affectedOwn, err)
	}
}
