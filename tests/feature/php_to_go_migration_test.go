package feature_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
	"uuid"

	laravel "go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/bootstrap"
	"app/database/migrations"
	"app/database/phpmigration"
	"app/models"
	"app/tenancy"
	"app/tests"
)

func TestPhpToGoMigrationRejectsNonPostgresDatabase(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"DATABASE_URL": "sqlite::memory:",
	}))

	if _, err := phpmigration.Run(client.Context(), phpmigration.Options{DryRun: true}); !errors.Is(err, phpmigration.ErrUnsupportedDialect) {
		t.Fatalf("dry-run on sqlite err = %v, want ErrUnsupportedDialect", err)
	}
	if _, err := phpmigration.Run(client.Context(), phpmigration.Options{DryRun: false}); !errors.Is(err, phpmigration.ErrUnsupportedDialect) {
		t.Fatalf("run on sqlite err = %v, want ErrUnsupportedDialect", err)
	}

	client.Command("migrate:from-php --dry-run").
		AssertFailed().
		AssertErrorOutputContains("suporta apenas PostgreSQL")

	client.Command("migrate:from-php").
		AssertFailed().
		AssertErrorOutputContains("suporta apenas PostgreSQL")
}

func TestPhpToGoMigrationPostgresGuardrails(t *testing.T) {
	basePG := localPostgresURLForMigrationTest(t)

	// 1. Invalid APP_KEY rejected before touching schema.
	invalidKeySchema, invalidKeyURL := createIsolatedPostgresSchema(t, basePG)
	_ = invalidKeySchema
	invalidKeyClient := newRawPostgresTestClient(t, invalidKeyURL, "not-a-valid-app-key")
	if _, err := phpmigration.Run(invalidKeyClient.Context(), phpmigration.Options{DryRun: true}); !errors.Is(err, phpmigration.ErrInvalidAppKey) {
		t.Fatalf("invalid APP_KEY err = %v, want ErrInvalidAppKey", err)
	}
	invalidKeyClient.Command("migrate:from-php --dry-run").
		AssertFailed().
		AssertErrorOutputContains("APP_KEY")

	// 2. Empty APP_KEY rejected cleanly via raw laravel.New (without laraveltest auto-fill).
	emptyKeyOpts := bootstrap.Options()
	emptyKeyOpts.Env = config.NewEnv(map[string]string{
		"APP_NAME":             "Hockey Game",
		"APP_ENV":              "local",
		"APP_URL":              "http://example.com",
		"APP_KEY":              "",
		"DATABASE_URL":         invalidKeyURL,
		"SESSION_DRIVER":       "memory",
		"CACHE_STORE":          "memory",
		"QUEUE_CONNECTION":     "sync",
		"BROADCAST_CONNECTION": "discard",
		"MAIL_MAILER":          "log",
	})
	emptyKeyApp, err := laravel.New(emptyKeyOpts)
	if err != nil {
		t.Fatalf("boot app with empty APP_KEY: %v", err)
	}
	defer func() { _ = emptyKeyApp.Close() }()
	if _, err := phpmigration.Run(emptyKeyApp.Context(t.Context()), phpmigration.Options{DryRun: true}); !errors.Is(err, phpmigration.ErrInvalidAppKey) {
		t.Fatalf("empty APP_KEY err = %v, want ErrInvalidAppKey", err)
	}

	// 3. Empty schema without base Hockey Game tables fails with ErrMissingBaseTables.
	_, emptySchemaURL := createIsolatedPostgresSchema(t, basePG)
	emptyClient := newRawPostgresTestClient(t, emptySchemaURL, randomAppKeyForTest(t))
	if _, err := phpmigration.Run(emptyClient.Context(), phpmigration.Options{DryRun: true}); !errors.Is(err, phpmigration.ErrMissingBaseTables) {
		t.Fatalf("missing base tables err = %v, want ErrMissingBaseTables", err)
	}
	emptyClient.Command("migrate:from-php --dry-run").
		AssertFailed().
		AssertErrorOutputContains("tabelas básicas ausentes")
}

func TestPhpToGoMigrationFullPostgresLifecycle(t *testing.T) {
	basePG := localPostgresURLForMigrationTest(t)
	_, isolatedURL := createIsolatedPostgresSchema(t, basePG)
	appKey := randomAppKeyForTest(t)
	client := newRawPostgresTestClient(t, isolatedURL, appKey)
	ctx := client.Context()

	const (
		matchToken = "MatchToken0123456789AbCdEfGhIjKlMnOpQrSt"
		playerTok  = "PlayrToken0123456789AbCdEfGhIjKlMnOpQrSt"
		champToken = "ChampToken0123456789AbCdEfGhIjKlMnOpQrSt"
		userPass   = "SegredoForte123!"
	)
	if len(matchToken) != tenancy.PublicTokenLength || len(playerTok) != tenancy.PublicTokenLength || len(champToken) != tenancy.PublicTokenLength {
		t.Fatalf("test tokens must be %d chars", tenancy.PublicTokenLength)
	}

	seed := seedLegacyPHPSchemaAndData(t, ctx, matchToken, playerTok, champToken, userPass)

	// 1. --dry-run must report planned work without modifying schema or data, and without leaking secrets.
	dryRes := client.Command("migrate:from-php --dry-run").
		AssertSuccessful().
		AssertOutputContains("Registros preservados:").
		AssertOutputContains("matches").
		AssertOutputContains("players").
		AssertOutputContains("championships").
		AssertOutputContains("matches_client_uuid_unique").
		AssertOutputContains("goals_match_id_index").
		AssertErrorOutputContains("Dry-run concluído")

	assertNoSecretLeakedInCommandResult(t, dryRes, []string{matchToken, playerTok, champToken, userPass, appKey})

	// Verify nothing was altered by --dry-run.
	for _, tbl := range []string{"matches", "players", "championships"} {
		if !pgColumnExists(t, ctx, tbl, "public_token") {
			t.Fatalf("dry-run unexpectedly dropped %s.public_token", tbl)
		}
		if pgColumnExists(t, ctx, tbl, "public_token_hash") || pgColumnExists(t, ctx, tbl, "public_token_enc") {
			t.Fatalf("dry-run unexpectedly added hash/enc columns to %s", tbl)
		}
	}
	if got := pgColumnDataType(t, ctx, "sessions", "last_activity"); got != "integer" {
		t.Fatalf("dry-run altered sessions.last_activity type to %q", got)
	}
	if got := pgColumnDataType(t, ctx, "cache", "expiration"); got != "bigint" {
		t.Fatalf("dry-run altered cache.expiration type to %q", got)
	}
	if got := pgColumnDataType(t, ctx, "cache_locks", "expiration"); got != "bigint" {
		t.Fatalf("dry-run altered cache_locks.expiration type to %q", got)
	}
	if got := pgTableCount(t, ctx, "sessions"); got != 1 {
		t.Fatalf("dry-run altered sessions count to %d, want 1", got)
	}
	if !pgConstraintExists(t, ctx, "matches", "matches_client_uuid_unique") {
		t.Fatal("dry-run dropped matches_client_uuid_unique")
	}
	if pgIndexExists(t, ctx, "goals", "goals_match_id_index") {
		t.Fatal("dry-run created goals_match_id_index")
	}
	if got := pgTableCount(t, ctx, "migrations"); got != seed.phpMigrationsCount {
		t.Fatalf("dry-run altered migrations count to %d, want %d", got, seed.phpMigrationsCount)
	}

	// 2. Real execution converts schema and data inside one PostgreSQL transaction.
	runRes := client.Command("migrate:from-php").
		AssertSuccessful().
		AssertOutputContains("Registros preservados:").
		AssertErrorOutputContains("Migração PHP -> Go concluída com sucesso.")

	assertNoSecretLeakedInCommandResult(t, runRes, []string{matchToken, playerTok, champToken, userPass, appKey})

	// Domain counts preserved.
	wantCounts := map[string]int64{
		"users":         2,
		"players":       2,
		"matches":       2,
		"match_players": 2,
		"goals":         1,
		"championships": 2,
	}
	for tbl, want := range wantCounts {
		if got := pgTableCount(t, ctx, tbl); got != want {
			t.Fatalf("table %s count = %d, want %d", tbl, got, want)
		}
	}

	// Extra PHP tables and columns preserved intact.
	for _, extraTable := range []string{"jobs", "job_batches", "failed_jobs", "passkeys", "password_reset_tokens"} {
		if !pgTableExists(t, ctx, extraTable) {
			t.Fatalf("extra PHP table %s was unexpectedly dropped", extraTable)
		}
	}
	if got := pgTableCount(t, ctx, "jobs"); got != 1 {
		t.Fatalf("extra PHP table jobs count = %d, want 1", got)
	}
	for _, extraCol := range []string{"two_factor_secret", "two_factor_recovery_codes", "two_factor_confirmed_at"} {
		if !pgColumnExists(t, ctx, "users", extraCol) {
			t.Fatalf("extra PHP column users.%s was unexpectedly dropped", extraCol)
		}
	}
	saved2FA, err := db.SelectOne[*string](ctx, "SELECT two_factor_secret FROM users WHERE id = ?", seed.userID)
	if err != nil || saved2FA == nil || *saved2FA != "legacy-2fa-secret" {
		t.Fatalf("users.two_factor_secret not preserved: got=%v err=%v", saved2FA, err)
	}

	// Public links schema and converted token values verified.
	for _, tbl := range []string{"matches", "players", "championships"} {
		if pgColumnExists(t, ctx, tbl, "public_token") {
			t.Fatalf("%s.public_token should have been dropped", tbl)
		}
		if !pgColumnExists(t, ctx, tbl, "public_token_hash") || !pgColumnExists(t, ctx, tbl, "public_token_enc") {
			t.Fatalf("%s missing public_token_hash or public_token_enc", tbl)
		}
		if !pgConstraintExists(t, ctx, tbl, tbl+"_public_token_hash_unique") {
			t.Fatalf("%s missing unique constraint %s_public_token_hash_unique", tbl, tbl)
		}
		if pgConstraintExists(t, ctx, tbl, tbl+"_public_token_unique") || pgIndexExists(t, ctx, tbl, tbl+"_public_token_unique") {
			t.Fatalf("%s still has legacy unique %s_public_token_unique", tbl, tbl)
		}
	}

	// Assert exact hash & decrypt round-trip for active rows and NULL preservation for inactive rows.
	matchModel, err := model.Find[models.HockeyMatch](ctx, seed.activeMatchID)
	if err != nil {
		t.Fatalf("load migrated match: %v", err)
	}
	if matchModel.PublicTokenHash == nil || *matchModel.PublicTokenHash != tenancy.HashPublicToken(matchToken) {
		t.Fatalf("match public_token_hash mismatch: got=%v", matchModel.PublicTokenHash)
	}
	if matchModel.PublicTokenEnc == nil || matchModel.PublicTokenEnc.Value != matchToken {
		t.Fatalf("match public_token_enc decrypt mismatch: got=%#v", matchModel.PublicTokenEnc)
	}

	nullMatch, err := model.Find[models.HockeyMatch](ctx, seed.nullMatchID)
	if err != nil {
		t.Fatalf("load null match: %v", err)
	}
	if nullMatch.PublicTokenHash != nil || nullMatch.PublicTokenEnc != nil {
		t.Fatalf("expected NULL public token columns on inactive match, got hash=%v enc=%v", nullMatch.PublicTokenHash, nullMatch.PublicTokenEnc)
	}

	playerModel, err := model.Find[models.Player](ctx, seed.activePlayerID)
	if err != nil {
		t.Fatalf("load migrated player: %v", err)
	}
	if playerModel.PublicTokenHash == nil || *playerModel.PublicTokenHash != tenancy.HashPublicToken(playerTok) {
		t.Fatalf("player public_token_hash mismatch: got=%v", playerModel.PublicTokenHash)
	}
	if playerModel.PublicTokenEnc == nil || playerModel.PublicTokenEnc.Value != playerTok {
		t.Fatalf("player public_token_enc decrypt mismatch: got=%#v", playerModel.PublicTokenEnc)
	}

	nullPlayer, err := model.Find[models.Player](ctx, seed.nullPlayerID)
	if err != nil {
		t.Fatalf("load null player: %v", err)
	}
	if nullPlayer.PublicTokenHash != nil || nullPlayer.PublicTokenEnc != nil {
		t.Fatalf("expected NULL public token columns on inactive player, got hash=%v enc=%v", nullPlayer.PublicTokenHash, nullPlayer.PublicTokenEnc)
	}

	champModel, err := model.Find[models.Championship](ctx, seed.activeChampID)
	if err != nil {
		t.Fatalf("load migrated championship: %v", err)
	}
	if champModel.PublicTokenHash == nil || *champModel.PublicTokenHash != tenancy.HashPublicToken(champToken) {
		t.Fatalf("championship public_token_hash mismatch: got=%v", champModel.PublicTokenHash)
	}
	if champModel.PublicTokenEnc == nil || champModel.PublicTokenEnc.Value != champToken {
		t.Fatalf("championship public_token_enc decrypt mismatch: got=%#v", champModel.PublicTokenEnc)
	}

	nullChamp, err := model.Find[models.Championship](ctx, seed.nullChampID)
	if err != nil {
		t.Fatalf("load null championship: %v", err)
	}
	if nullChamp.PublicTokenHash != nil || nullChamp.PublicTokenEnc != nil {
		t.Fatalf("expected NULL public token columns on inactive championship")
	}

	// Capture raw ciphertexts to assert idempotency (no re-encryption on 2nd run) and verify raw ciphertext never leaked.
	matchCipher1, err := db.SelectOne[string](ctx, "SELECT public_token_enc FROM matches WHERE id = ?", seed.activeMatchID)
	if err != nil {
		t.Fatalf("read match raw cipher: %v", err)
	}
	playerCipher1, err := db.SelectOne[string](ctx, "SELECT public_token_enc FROM players WHERE id = ?", seed.activePlayerID)
	if err != nil {
		t.Fatalf("read player raw cipher: %v", err)
	}
	champCipher1, err := db.SelectOne[string](ctx, "SELECT public_token_enc FROM championships WHERE id = ?", seed.activeChampID)
	if err != nil {
		t.Fatalf("read championship raw cipher: %v", err)
	}
	assertNoSecretLeakedInCommandResult(t, runRes, []string{matchCipher1, playerCipher1, champCipher1})

	// Also verify direct crypt.DecryptString matches original tokens.
	if plain, err := crypt.DecryptString(ctx, matchCipher1); err != nil || plain != matchToken {
		t.Fatalf("crypt.DecryptString(matchCipher1) failed: err=%v matched=%v", err, plain == matchToken)
	}

	// Sessions and cache schema + indexes verified.
	for _, tc := range []struct {
		table string
		col   string
	}{
		{"sessions", "last_activity"},
		{"cache", "expiration"},
		{"cache_locks", "expiration"},
	} {
		if got := pgColumnDataType(t, ctx, tc.table, tc.col); got != "timestamp without time zone" {
			t.Fatalf("%s.%s type = %q, want timestamp without time zone", tc.table, tc.col, got)
		}
		if nullable := pgColumnIsNullable(t, ctx, tc.table, tc.col); nullable != "NO" {
			t.Fatalf("%s.%s is_nullable = %q, want NO", tc.table, tc.col, nullable)
		}
		if got := pgTableCount(t, ctx, tc.table); got != 0 {
			t.Fatalf("expected legacy rows cleared in %s, got %d", tc.table, got)
		}
	}
	for _, idx := range [][2]string{
		{"sessions", "sessions_last_activity_index"},
		{"sessions", "sessions_user_id_index"},
		{"cache", "cache_expiration_index"},
		{"cache_locks", "cache_locks_expiration_index"},
	} {
		if !pgIndexExists(t, ctx, idx[0], idx[1]) {
			t.Fatalf("missing expected index %s on %s", idx[1], idx[0])
		}
	}

	// Matches client_uuid unique scoped by user_id, goals_match_id_index created, and divergent names renamed.
	if pgConstraintExists(t, ctx, "matches", "matches_client_uuid_unique") || pgIndexExists(t, ctx, "matches", "matches_client_uuid_unique") {
		t.Fatal("global matches_client_uuid_unique still exists")
	}
	if !pgConstraintExists(t, ctx, "matches", "matches_user_id_client_uuid_unique") {
		t.Fatal("missing matches_user_id_client_uuid_unique")
	}
	// Verify two different tenants can now reuse the exact same client_uuid.
	if _, err := db.Exec(ctx,
		`INSERT INTO matches (user_id, client_uuid, home_score, away_score, settings, roster, timeline, created_at, updated_at)
		 VALUES (?, ?, 0, 0, '{}', '{"home":{"name":"A","color":"#166534","players":[]},"away":{"name":"B","color":"#2563eb","players":[]}}', '[]', NOW(), NOW())`,
		seed.otherUserID, seed.matchClientUUID,
	); err != nil {
		t.Fatalf("expected second tenant to insert same client_uuid after migration: %v", err)
	}
	if _, err := db.Exec(ctx, "DELETE FROM matches WHERE user_id = ? AND client_uuid = ?", seed.otherUserID, seed.matchClientUUID); err != nil {
		t.Fatalf("cleanup cross-tenant client_uuid probe: %v", err)
	}

	if !pgIndexExists(t, ctx, "goals", "goals_match_id_index") {
		t.Fatal("missing goals_match_id_index")
	}

	renamedChecks := []struct {
		table   string
		oldName string
		newName string
		isCon   bool
	}{
		{"championship_audit_logs", "championship_audit_logs_championship_id_recorded_at_index", "champ_audit_logs_champ_recorded_idx", false},
		{"championship_games", "championship_games_championship_id_group_code_status_index", "champ_games_champ_group_status_idx", false},
		{"championship_games", "championship_games_championship_id_phase_status_index", "champ_games_champ_phase_status_idx", false},
		{"championship_players", "championship_players_championship_id_championship_team_id_index", "champ_players_champ_team_idx", false},
		{"championship_players", "championship_players_championship_team_id_jersey_number_unique", "champ_players_team_jersey_unique", true},
		{"player_relinks", "player_relinks_table_name_row_id_column_name_unique", "player_relinks_target_unique", true},
	}
	for _, rc := range renamedChecks {
		if rc.isCon {
			if !pgConstraintExists(t, ctx, rc.table, rc.newName) {
				t.Fatalf("missing renamed constraint %s on %s", rc.newName, rc.table)
			}
			if pgConstraintExists(t, ctx, rc.table, rc.oldName) {
				t.Fatalf("legacy constraint %s still exists on %s", rc.oldName, rc.table)
			}
		} else {
			if !pgIndexExists(t, ctx, rc.table, rc.newName) {
				t.Fatalf("missing renamed index %s on %s", rc.newName, rc.table)
			}
			if pgIndexExists(t, ctx, rc.table, rc.oldName) {
				t.Fatalf("legacy index %s still exists on %s", rc.oldName, rc.table)
			}
		}
	}

	// All migrations.All entries recorded in migrations table (with batch = max(2)+1 = 3).
	recordedNames, err := db.Select[string](ctx, "SELECT migration FROM migrations")
	if err != nil {
		t.Fatalf("read migrations table: %v", err)
	}
	recordedSet := make(map[string]bool, len(recordedNames))
	for _, name := range recordedNames {
		recordedSet[name] = true
	}
	for _, m := range migrations.All {
		if !recordedSet[m.Name] {
			t.Fatalf("expected Go migration %q to be registered in migrations table", m.Name)
		}
	}
	migrationsCountAfterFirstRun := int64(len(recordedNames))
	if migrationsCountAfterFirstRun != seed.phpMigrationsCount+int64(len(migrations.All)) {
		t.Fatalf("migrations count = %d, want %d", migrationsCountAfterFirstRun, seed.phpMigrationsCount+int64(len(migrations.All)))
	}

	// 3. Public routes respond HTTP 200 for migrated tokens.
	client.Get("/p/partidas/" + matchToken).
		AssertOK().
		AssertInertia("public/matches/Show")
	client.Get("/p/jogadores/" + playerTok).
		AssertOK().
		AssertInertia("public/players/Show")
	client.Get("/p/campeonatos/" + champToken).
		AssertOK()

	// 4. Database cache & session drivers work seamlessly after migration.
	if err := cache.Put(ctx, "php_mig_smoke_key", "ok-after-migration", 10*time.Minute); err != nil {
		t.Fatalf("cache.Put with database store: %v", err)
	}
	gotCache, ok, err := cache.Get[string](ctx, "php_mig_smoke_key")
	if err != nil || !ok || gotCache != "ok-after-migration" {
		t.Fatalf("cache.Get with database store: got=%q ok=%v err=%v", gotCache, ok, err)
	}
	lock := cache.Lock("php_mig_smoke_lock", 30*time.Second)
	acquired, err := lock.Acquire(ctx)
	if err != nil || !acquired {
		t.Fatalf("cache.Lock.Acquire with database store: acquired=%v err=%v", acquired, err)
	}
	if _, err := lock.Release(ctx); err != nil {
		t.Fatalf("cache.Lock.Release: %v", err)
	}

	// Login creates a real DB session in sessions table and persists across requests.
	client.Post("/login", url.Values{
		"email":    {seed.userEmail},
		"password": {userPass},
	}).AssertRedirect("/dashboard").AssertOK()
	client.Get("/jogadores").AssertOK()

	sessionsBeforeSecondRun := pgTableCount(t, ctx, "sessions")
	cacheBeforeSecondRun := pgTableCount(t, ctx, "cache")
	if sessionsBeforeSecondRun < 1 {
		t.Fatalf("expected at least 1 active DB session after login, got %d", sessionsBeforeSecondRun)
	}
	if cacheBeforeSecondRun < 1 {
		t.Fatalf("expected at least 1 active DB cache row after cache.Put, got %d", cacheBeforeSecondRun)
	}

	// 5. Second execution (idempotency): succeeds, does NOT re-encrypt tokens, does NOT clear active sessions/cache.
	client.Command("migrate:from-php").
		AssertSuccessful().
		AssertErrorOutputContains("nenhuma alteração necessária")

	matchCipher2, _ := db.SelectOne[string](ctx, "SELECT public_token_enc FROM matches WHERE id = ?", seed.activeMatchID)
	playerCipher2, _ := db.SelectOne[string](ctx, "SELECT public_token_enc FROM players WHERE id = ?", seed.activePlayerID)
	champCipher2, _ := db.SelectOne[string](ctx, "SELECT public_token_enc FROM championships WHERE id = ?", seed.activeChampID)
	if matchCipher2 != matchCipher1 || playerCipher2 != playerCipher1 || champCipher2 != champCipher1 {
		t.Fatal("second run re-encrypted already converted public tokens")
	}
	if got := pgTableCount(t, ctx, "sessions"); got != sessionsBeforeSecondRun {
		t.Fatalf("second run cleared active sessions: got=%d want=%d", got, sessionsBeforeSecondRun)
	}
	if got := pgTableCount(t, ctx, "cache"); got != cacheBeforeSecondRun {
		t.Fatalf("second run cleared active cache entries: got=%d want=%d", got, cacheBeforeSecondRun)
	}
	if gotVal, found, err := cache.Get[string](ctx, "php_mig_smoke_key"); err != nil || !found || gotVal != "ok-after-migration" {
		t.Fatalf("cached entry lost after second run: val=%q found=%v err=%v", gotVal, found, err)
	}
	client.Get("/jogadores").AssertOK()
	if got := pgTableCount(t, ctx, "migrations"); got != migrationsCountAfterFirstRun {
		t.Fatalf("second run altered migrations count: got=%d want=%d", got, migrationsCountAfterFirstRun)
	}

	// 6. Subsequent migrate:status shows 0 pending and migrate --force is a no-op.
	client.Command("migrate:status").
		AssertSuccessful().
		AssertOutputMissing("pending")

	client.Command("migrate --force").
		AssertSuccessful()

	if got := pgTableCount(t, ctx, "migrations"); got != migrationsCountAfterFirstRun {
		t.Fatalf("migrate --force unexpectedly ran migrations: count=%d want=%d", got, migrationsCountAfterFirstRun)
	}
}

func TestPhpToGoMigrationDisabledPublicTokensReturn404(t *testing.T) {
	basePG := localPostgresURLForMigrationTest(t)
	_, isolatedURL := createIsolatedPostgresSchema(t, basePG)
	appKey := randomAppKeyForTest(t)
	client := newRawPostgresTestClient(t, isolatedURL, appKey)
	ctx := client.Context()

	const (
		enabledMatchToken  = "MatchToken0123456789AbCdEfGhIjKlMnOpQrSt"
		enabledPlayerToken = "PlayrToken0123456789AbCdEfGhIjKlMnOpQrSt"
		enabledChampToken  = "ChampToken0123456789AbCdEfGhIjKlMnOpQrSt"
		disabledMatchToken = "DisabledMt0123456789AbCdEfGhIjKlMnOpQrSt"
		disabledPlayerTok  = "DisabledPl0123456789AbCdEfGhIjKlMnOpQrSt"
		disabledChampToken = "DisabledCh0123456789AbCdEfGhIjKlMnOpQrSt"
		userPass           = "SegredoForte123!"
	)
	for _, tok := range []string{
		enabledMatchToken, enabledPlayerToken, enabledChampToken,
		disabledMatchToken, disabledPlayerTok, disabledChampToken,
	} {
		if len(tok) != tenancy.PublicTokenLength {
			t.Fatalf("test token %q len = %d, want %d", tok, len(tok), tenancy.PublicTokenLength)
		}
	}

	seed := seedLegacyPHPSchemaAndData(t, ctx, enabledMatchToken, enabledPlayerToken, enabledChampToken, userPass)
	now := time.Date(2026, 11, 21, 18, 0, 0, 0, time.UTC)

	// Insert legacy records with public_token IS NOT NULL AND public_enabled_at IS NULL.
	disabledPlayerID, err := db.SelectOne[int64](ctx,
		`INSERT INTO players (user_id, name, jersey_number, level, present, public_token, public_enabled_at, created_at, updated_at)
		 VALUES (?, 'Jogador Revogado', 22, 4.0, true, ?, NULL, ?, ?) RETURNING id`,
		seed.userID, disabledPlayerTok, now, now,
	)
	if err != nil {
		t.Fatalf("insert disabled-link player: %v", err)
	}

	settingsJSON := `{"minutes":10,"periods":2,"rest_seconds":120,"countdown_seconds":5}`
	rosterJSON := fmt.Sprintf(
		`{"home":{"name":"Verdes","color":"#166534","players":[{"id":%d,"name":"Jogador Revogado","jersey_number":22,"level":4.0}]},"away":{"name":"Azuis","color":"#2563eb","players":[]}}`,
		disabledPlayerID,
	)
	disabledMatchID, err := db.SelectOne[int64](ctx,
		`INSERT INTO matches (user_id, client_uuid, home_score, away_score, settings, roster, timeline, started_at, finished_at, public_token, public_enabled_at, created_at, updated_at)
		 VALUES (?, ?, 2, 1, ?::jsonb, ?::jsonb, '[]'::jsonb, ?, ?, ?, NULL, ?, ?) RETURNING id`,
		seed.userID, uuid.NewV7(), settingsJSON, rosterJSON, now, now.Add(20*time.Minute), disabledMatchToken, now, now,
	)
	if err != nil {
		t.Fatalf("insert disabled-link match: %v", err)
	}

	rulesJSON := db.NewJSON(models.DefaultChampionshipRules())
	disabledChampID, err := db.SelectOne[int64](ctx,
		`INSERT INTO championships (user_id, name, city, status, rules, public_token, public_enabled_at, created_at, updated_at)
		 VALUES (?, 'Copa Revogada', 'Campinas', 'draft', ?, ?, NULL, ?, ?) RETURNING id`,
		seed.userID, rulesJSON, disabledChampToken, now, now,
	)
	if err != nil {
		t.Fatalf("insert disabled-link championship: %v", err)
	}

	client.Command("migrate:from-php").AssertSuccessful()

	// Verify tokens were converted while public_enabled_at remained NULL.
	disabledMatch, err := model.Find[models.HockeyMatch](ctx, disabledMatchID)
	if err != nil {
		t.Fatalf("load disabled match: %v", err)
	}
	if disabledMatch.PublicTokenHash == nil || *disabledMatch.PublicTokenHash != tenancy.HashPublicToken(disabledMatchToken) {
		t.Fatalf("disabled match hash mismatch: got=%v", disabledMatch.PublicTokenHash)
	}
	if disabledMatch.PublicTokenEnc == nil || disabledMatch.PublicTokenEnc.Value != disabledMatchToken {
		t.Fatalf("disabled match enc mismatch: got=%#v", disabledMatch.PublicTokenEnc)
	}
	if disabledMatch.PublicEnabledAt != nil {
		t.Fatalf("expected disabled match public_enabled_at to remain nil, got %v", disabledMatch.PublicEnabledAt)
	}

	disabledPlayer, err := model.Find[models.Player](ctx, disabledPlayerID)
	if err != nil {
		t.Fatalf("load disabled player: %v", err)
	}
	if disabledPlayer.PublicTokenHash == nil || *disabledPlayer.PublicTokenHash != tenancy.HashPublicToken(disabledPlayerTok) {
		t.Fatalf("disabled player hash mismatch: got=%v", disabledPlayer.PublicTokenHash)
	}
	if disabledPlayer.PublicTokenEnc == nil || disabledPlayer.PublicTokenEnc.Value != disabledPlayerTok {
		t.Fatalf("disabled player enc mismatch: got=%#v", disabledPlayer.PublicTokenEnc)
	}
	if disabledPlayer.PublicEnabledAt != nil {
		t.Fatalf("expected disabled player public_enabled_at to remain nil, got %v", disabledPlayer.PublicEnabledAt)
	}

	disabledChamp, err := model.Find[models.Championship](ctx, disabledChampID)
	if err != nil {
		t.Fatalf("load disabled championship: %v", err)
	}
	if disabledChamp.PublicTokenHash == nil || *disabledChamp.PublicTokenHash != tenancy.HashPublicToken(disabledChampToken) {
		t.Fatalf("disabled championship hash mismatch: got=%v", disabledChamp.PublicTokenHash)
	}
	if disabledChamp.PublicEnabledAt != nil {
		t.Fatalf("expected disabled championship public_enabled_at to remain nil, got %v", disabledChamp.PublicEnabledAt)
	}

	// Disabled links (public_enabled_at IS NULL) must return 404.
	client.Get("/p/partidas/" + disabledMatchToken).AssertNotFound()
	client.Get("/p/partidas/" + disabledMatchToken + "/imagem.png").AssertNotFound()
	client.Get("/p/jogadores/" + disabledPlayerTok).AssertNotFound()
	client.Get("/p/jogadores/" + disabledPlayerTok + "/imagem.png").AssertNotFound()
	client.Get("/p/campeonatos/" + disabledChampToken).AssertNotFound()

	// Enabled links must continue returning 200.
	client.Get("/p/partidas/" + enabledMatchToken).
		AssertOK().
		AssertInertia("public/matches/Show")
	client.Get("/p/jogadores/" + enabledPlayerToken).
		AssertOK().
		AssertInertia("public/players/Show")
	client.Get("/p/campeonatos/" + enabledChampToken).
		AssertOK()
}

func TestPhpToGoMigrationRollbackOnUniqueViolation(t *testing.T) {
	basePG := localPostgresURLForMigrationTest(t)

	const (
		matchToken = "MatchToken0123456789AbCdEfGhIjKlMnOpQrSt"
		playerTok  = "PlayrToken0123456789AbCdEfGhIjKlMnOpQrSt"
		champToken = "ChampToken0123456789AbCdEfGhIjKlMnOpQrSt"
		userPass   = "SegredoForte123!"
	)

	trackedTables := []string{
		"users",
		"players",
		"matches",
		"match_players",
		"goals",
		"championships",
		"sessions",
		"cache",
		"cache_locks",
		"migrations",
	}

	assertLegacyStateIntact := func(t *testing.T, ctx context.Context, beforeCounts map[string]int64, beforeMigrations []string) {
		t.Helper()

		for _, tbl := range []string{"matches", "players", "championships"} {
			if !pgColumnExists(t, ctx, tbl, "public_token") {
				t.Fatalf("rollback failed: %s.public_token was dropped", tbl)
			}
			if pgColumnExists(t, ctx, tbl, "public_token_hash") || pgColumnExists(t, ctx, tbl, "public_token_enc") {
				t.Fatalf("rollback failed: hash/enc columns remain on %s", tbl)
			}
			if pgConstraintExists(t, ctx, tbl, tbl+"_public_token_hash_unique") {
				t.Fatalf("rollback failed: %s_public_token_hash_unique constraint remains", tbl)
			}
		}

		if got := pgColumnDataType(t, ctx, "sessions", "last_activity"); got != "integer" {
			t.Fatalf("rollback failed: sessions.last_activity type = %q, want integer", got)
		}
		if got := pgColumnDataType(t, ctx, "cache", "expiration"); got != "bigint" {
			t.Fatalf("rollback failed: cache.expiration type = %q, want bigint", got)
		}
		if got := pgColumnDataType(t, ctx, "cache_locks", "expiration"); got != "bigint" {
			t.Fatalf("rollback failed: cache_locks.expiration type = %q, want bigint", got)
		}

		if pgConstraintExists(t, ctx, "matches", "matches_user_id_client_uuid_unique") {
			t.Fatal("rollback failed: matches_user_id_client_uuid_unique constraint remains")
		}
		if pgIndexExists(t, ctx, "goals", "goals_match_id_index") {
			t.Fatal("rollback failed: goals_match_id_index remains")
		}

		for _, tbl := range trackedTables {
			if got := pgTableCount(t, ctx, tbl); got != beforeCounts[tbl] {
				t.Fatalf("rollback failed: table %s count = %d, want %d", tbl, got, beforeCounts[tbl])
			}
		}

		afterMigrations, err := db.Select[string](ctx, "SELECT migration FROM migrations ORDER BY id")
		if err != nil {
			t.Fatalf("read migrations after rollback: %v", err)
		}
		if len(afterMigrations) != len(beforeMigrations) {
			t.Fatalf("rollback failed: migrations rows = %d, want %d", len(afterMigrations), len(beforeMigrations))
		}
		for i := range beforeMigrations {
			if afterMigrations[i] != beforeMigrations[i] {
				t.Fatalf("rollback failed: migration[%d] = %q, want %q", i, afterMigrations[i], beforeMigrations[i])
			}
		}
	}

	t.Run("duplicate_user_client_uuid", func(t *testing.T) {
		_, isolatedURL := createIsolatedPostgresSchema(t, basePG)
		client := newRawPostgresTestClient(t, isolatedURL, randomAppKeyForTest(t))
		ctx := client.Context()

		seed := seedLegacyPHPSchemaAndData(t, ctx, matchToken, playerTok, champToken, userPass)

		// Remove global unique constraint and insert a duplicate (user_id, client_uuid) pair
		// so applySchemaAdjustments fails AFTER public_token and runtime-table DDL ran in the tx.
		if _, err := db.Exec(ctx, "ALTER TABLE matches DROP CONSTRAINT matches_client_uuid_unique"); err != nil {
			t.Fatalf("drop legacy matches_client_uuid_unique: %v", err)
		}
		if _, err := db.Exec(ctx,
			`INSERT INTO matches (user_id, client_uuid, home_score, away_score, settings, roster, timeline, created_at, updated_at)
			 VALUES (?, ?, 0, 0, '{}'::jsonb, '{"home":{"name":"A","color":"#166534","players":[]},"away":{"name":"B","color":"#2563eb","players":[]}}'::jsonb, '[]'::jsonb, NOW(), NOW())`,
			seed.userID, seed.matchClientUUID,
		); err != nil {
			t.Fatalf("insert duplicate (user_id, client_uuid) match: %v", err)
		}

		beforeCounts := make(map[string]int64, len(trackedTables))
		for _, tbl := range trackedTables {
			beforeCounts[tbl] = pgTableCount(t, ctx, tbl)
		}
		beforeMigrations, err := db.Select[string](ctx, "SELECT migration FROM migrations ORDER BY id")
		if err != nil {
			t.Fatalf("read baseline migrations: %v", err)
		}

		client.Command("migrate:from-php").
			AssertFailed().
			AssertErrorOutputContains("matches_user_id_client_uuid_unique")

		assertLegacyStateIntact(t, ctx, beforeCounts, beforeMigrations)
	})

	t.Run("duplicate_public_token", func(t *testing.T) {
		_, isolatedURL := createIsolatedPostgresSchema(t, basePG)
		client := newRawPostgresTestClient(t, isolatedURL, randomAppKeyForTest(t))
		ctx := client.Context()

		seed := seedLegacyPHPSchemaAndData(t, ctx, matchToken, playerTok, champToken, userPass)

		// Remove players_public_token_unique and insert a duplicate public_token on players
		// so players fails AFTER matches was already converted inside the same tx.
		if _, err := db.Exec(ctx, "ALTER TABLE players DROP CONSTRAINT players_public_token_unique"); err != nil {
			t.Fatalf("drop legacy players_public_token_unique: %v", err)
		}
		if _, err := db.Exec(ctx,
			`INSERT INTO players (user_id, name, jersey_number, level, present, public_token, public_enabled_at, created_at, updated_at)
			 VALUES (?, 'Duplicado', 99, 3.0, true, ?, NOW(), NOW(), NOW())`,
			seed.userID, playerTok,
		); err != nil {
			t.Fatalf("insert duplicate public_token player: %v", err)
		}

		beforeCounts := make(map[string]int64, len(trackedTables))
		for _, tbl := range trackedTables {
			beforeCounts[tbl] = pgTableCount(t, ctx, tbl)
		}
		beforeMigrations, err := db.Select[string](ctx, "SELECT migration FROM migrations ORDER BY id")
		if err != nil {
			t.Fatalf("read baseline migrations: %v", err)
		}

		client.Command("migrate:from-php").
			AssertFailed().
			AssertErrorOutputContains("players_public_token_hash_unique")

		assertLegacyStateIntact(t, ctx, beforeCounts, beforeMigrations)
	})
}

func localPostgresURLForMigrationTest(t *testing.T) string {
	t.Helper()
	raw := tests.DatabaseURL()
	lower := strings.ToLower(raw)
	if !strings.HasPrefix(lower, "postgres://") && !strings.HasPrefix(lower, "postgresql://") {
		if strings.EqualFold(os.Getenv("DB_CONNECTION"), "pgsql") {
			t.Fatal("DB_CONNECTION=pgsql definido, mas DATABASE_URL não aponta para PostgreSQL local válido")
		}
		t.Skip("teste completo de PostgreSQL ignorado: defina DATABASE_URL apontando para PostgreSQL local")
	}
	return raw
}

func createIsolatedPostgresSchema(t *testing.T, basePG string) (string, string) {
	t.Helper()

	var suffix [6]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatalf("rand schema suffix: %v", err)
	}
	schemaName := "php_mig_test_" + hex.EncodeToString(suffix[:])

	adminClient := newRawPostgresTestClient(t, basePG, randomAppKeyForTest(t))
	if _, err := db.Exec(adminClient.Context(), fmt.Sprintf("CREATE SCHEMA %s", schemaName)); err != nil {
		t.Fatalf("create isolated postgres schema %s: %v", schemaName, err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec(adminClient.Context(), fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schemaName))
	})

	u, err := url.Parse(basePG)
	if err != nil {
		t.Fatalf("parse postgres URL: %v", err)
	}
	q := u.Query()
	q.Set("search_path", schemaName)
	u.RawQuery = q.Encode()

	return schemaName, u.String()
}

func newRawPostgresTestClient(t *testing.T, databaseURL, appKey string) *laraveltest.Client {
	t.Helper()
	return laraveltest.New(t, bootstrap.Options(), laraveltest.Env(map[string]string{
		"APP_NAME":             "Hockey Game",
		"APP_ENV":              "testing",
		"APP_DEBUG":            "true",
		"APP_URL":              "http://example.com",
		"APP_KEY":              appKey,
		"BCRYPT_ROUNDS":        "4",
		"BROADCAST_CONNECTION": "discard",
		"CACHE_STORE":          "database",
		"DATABASE_URL":         databaseURL,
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
		"SESSION_DRIVER":       "database",
		"SMS_SENDER":           "log",
		"WORKFLOW_STORE":       "memory",
	}))
}

type legacyPHPSeed struct {
	userID             int64
	otherUserID        int64
	userEmail          string
	activePlayerID     int64
	nullPlayerID       int64
	activeMatchID      int64
	nullMatchID        int64
	matchClientUUID    uuid.UUID
	activeChampID      int64
	nullChampID        int64
	phpMigrationsCount int64
}

func seedLegacyPHPSchemaAndData(t *testing.T, ctx context.Context, matchToken, playerToken, champToken, password string) legacyPHPSeed {
	t.Helper()

	ddl := []string{
		`CREATE TABLE migrations (
			id serial PRIMARY KEY,
			migration varchar(255) NOT NULL,
			batch integer NOT NULL
		)`,
		`CREATE TABLE users (
			id bigserial PRIMARY KEY,
			name varchar(255) NOT NULL,
			email varchar(255) NOT NULL UNIQUE,
			email_verified_at timestamp(0) without time zone NULL,
			password varchar(255) NOT NULL,
			remember_token varchar(100) NULL,
			logo_path varchar(255) NULL,
			primary_color varchar(7) NOT NULL DEFAULT '#166534',
			secondary_color varchar(7) NOT NULL DEFAULT '#f59e0b',
			two_factor_secret text NULL,
			two_factor_recovery_codes text NULL,
			two_factor_confirmed_at timestamp(0) without time zone NULL,
			created_at timestamp(0) without time zone NULL,
			updated_at timestamp(0) without time zone NULL
		)`,
		`CREATE TABLE sessions (
			id varchar(255) PRIMARY KEY,
			user_id bigint NULL,
			ip_address varchar(45) NULL,
			user_agent text NULL,
			payload text NOT NULL,
			last_activity integer NOT NULL
		)`,
		`CREATE TABLE cache (
			key varchar(255) PRIMARY KEY,
			value text NOT NULL,
			expiration bigint NOT NULL
		)`,
		`CREATE TABLE cache_locks (
			key varchar(255) PRIMARY KEY,
			owner varchar(255) NOT NULL,
			expiration bigint NOT NULL
		)`,
		`CREATE TABLE jobs (
			id bigserial PRIMARY KEY,
			queue varchar(255) NOT NULL,
			payload text NOT NULL,
			attempts smallint NOT NULL DEFAULT 0,
			reserved_at integer NULL,
			available_at integer NOT NULL,
			created_at integer NOT NULL
		)`,
		`CREATE TABLE job_batches (
			id varchar(255) PRIMARY KEY,
			name varchar(255) NOT NULL
		)`,
		`CREATE TABLE failed_jobs (
			id bigserial PRIMARY KEY,
			uuid varchar(255) NOT NULL UNIQUE,
			payload text NOT NULL
		)`,
		`CREATE TABLE passkeys (
			id bigserial PRIMARY KEY,
			user_id bigint NOT NULL,
			name varchar(255) NOT NULL
		)`,
		`CREATE TABLE password_reset_tokens (
			email varchar(255) PRIMARY KEY,
			token varchar(255) NOT NULL
		)`,
		`CREATE TABLE players (
			id bigserial PRIMARY KEY,
			user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			name varchar(255) NOT NULL,
			jersey_number smallint NOT NULL,
			photo_path varchar(255) NULL,
			level numeric(2,1) NOT NULL,
			present boolean NOT NULL DEFAULT true,
			presence_changed_at timestamp(0) without time zone NULL,
			archived_at timestamp(0) without time zone NULL,
			public_token varchar(40) NULL,
			public_enabled_at timestamp(0) without time zone NULL,
			created_at timestamp(0) without time zone NULL,
			updated_at timestamp(0) without time zone NULL,
			CONSTRAINT players_public_token_unique UNIQUE (public_token),
			CONSTRAINT players_user_id_jersey_number_unique UNIQUE (user_id, jersey_number)
		)`,
		`CREATE TABLE matches (
			id bigserial PRIMARY KEY,
			user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			client_uuid uuid NULL,
			home_score smallint NOT NULL DEFAULT 0,
			away_score smallint NOT NULL DEFAULT 0,
			settings jsonb NOT NULL,
			roster jsonb NOT NULL,
			timeline jsonb NULL,
			started_at timestamp(0) without time zone NULL,
			finished_at timestamp(0) without time zone NULL,
			public_token varchar(64) NULL,
			public_enabled_at timestamp(0) without time zone NULL,
			created_at timestamp(0) without time zone NULL,
			updated_at timestamp(0) without time zone NULL,
			CONSTRAINT matches_client_uuid_unique UNIQUE (client_uuid),
			CONSTRAINT matches_public_token_unique UNIQUE (public_token)
		)`,
		`CREATE TABLE match_players (
			id bigserial PRIMARY KEY,
			match_id bigint NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
			user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			player_id bigint NULL REFERENCES players(id) ON DELETE SET NULL,
			player_name varchar(255) NOT NULL,
			team varchar(16) NOT NULL,
			present boolean NOT NULL DEFAULT true,
			created_at timestamp(0) without time zone NULL,
			updated_at timestamp(0) without time zone NULL,
			CONSTRAINT match_players_match_id_player_id_unique UNIQUE (match_id, player_id)
		)`,
		`CREATE TABLE goals (
			id bigserial PRIMARY KEY,
			user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			match_id bigint NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
			team varchar(255) NOT NULL,
			scorer_id bigint NULL REFERENCES players(id) ON DELETE SET NULL,
			assist_id bigint NULL REFERENCES players(id) ON DELETE SET NULL,
			scorer_name varchar(255) NOT NULL,
			assist_name varchar(255) NULL,
			period smallint NOT NULL,
			elapsed_seconds integer NOT NULL,
			remaining_seconds integer NOT NULL,
			recorded_at timestamp(0) without time zone NOT NULL,
			created_at timestamp(0) without time zone NULL,
			updated_at timestamp(0) without time zone NULL
		)`,
		`CREATE TABLE championships (
			id bigserial PRIMARY KEY,
			user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			name varchar(120) NOT NULL,
			city varchar(100) NOT NULL,
			venue varchar(140) NULL,
			starts_on date NULL,
			ends_on date NULL,
			status varchar(24) NOT NULL DEFAULT 'draft',
			rules jsonb NOT NULL,
			manual_tie_resolutions jsonb NULL,
			drawn_at timestamp(0) without time zone NULL,
			bracket_generated_at timestamp(0) without time zone NULL,
			completed_at timestamp(0) without time zone NULL,
			public_token varchar(64) NULL,
			public_enabled_at timestamp(0) without time zone NULL,
			created_at timestamp(0) without time zone NULL,
			updated_at timestamp(0) without time zone NULL,
			CONSTRAINT championships_public_token_unique UNIQUE (public_token)
		)`,
		`CREATE TABLE championship_teams (
			id bigserial PRIMARY KEY,
			user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			championship_id bigint NOT NULL REFERENCES championships(id) ON DELETE CASCADE,
			name varchar(100) NOT NULL,
			short_name varchar(24) NULL,
			primary_color char(7) NOT NULL DEFAULT '#2563eb',
			secondary_color char(7) NOT NULL DEFAULT '#ffffff',
			logo_path varchar(255) NULL,
			group_code varchar(8) NULL,
			group_draw_order smallint NULL,
			seed_pot smallint NULL,
			created_at timestamp(0) without time zone NULL,
			updated_at timestamp(0) without time zone NULL
		)`,
		`CREATE TABLE championship_players (
			id bigserial PRIMARY KEY,
			user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			championship_id bigint NOT NULL REFERENCES championships(id) ON DELETE CASCADE,
			championship_team_id bigint NOT NULL REFERENCES championship_teams(id) ON DELETE CASCADE,
			name varchar(100) NOT NULL,
			jersey_number smallint NOT NULL,
			position varchar(24) NOT NULL DEFAULT 'universal',
			is_goalkeeper boolean NOT NULL DEFAULT false,
			created_at timestamp(0) without time zone NULL,
			updated_at timestamp(0) without time zone NULL,
			CONSTRAINT championship_players_championship_team_id_jersey_number_unique UNIQUE (championship_team_id, jersey_number)
		)`,
		`CREATE INDEX championship_players_championship_id_championship_team_id_index ON championship_players (championship_id, championship_team_id)`,
		`CREATE TABLE championship_games (
			id bigserial PRIMARY KEY,
			user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			championship_id bigint NOT NULL REFERENCES championships(id) ON DELETE CASCADE,
			phase varchar(24) NOT NULL,
			group_code varchar(8) NULL,
			round_number smallint NOT NULL DEFAULT 1,
			leg_number smallint NOT NULL DEFAULT 1,
			slot_key varchar(32) NOT NULL,
			bracket_position smallint NULL,
			home_source varchar(48) NOT NULL,
			away_source varchar(48) NOT NULL,
			home_team_id bigint NULL REFERENCES championship_teams(id) ON DELETE SET NULL,
			away_team_id bigint NULL REFERENCES championship_teams(id) ON DELETE SET NULL,
			venue varchar(140) NULL,
			scheduled_at timestamp(0) without time zone NULL,
			status varchar(24) NOT NULL DEFAULT 'scheduled',
			is_bye boolean NOT NULL DEFAULT false,
			home_regular_score smallint NOT NULL DEFAULT 0,
			away_regular_score smallint NOT NULL DEFAULT 0,
			went_to_overtime boolean NOT NULL DEFAULT false,
			went_to_shootout boolean NOT NULL DEFAULT false,
			home_shootout_score smallint NOT NULL DEFAULT 0,
			away_shootout_score smallint NOT NULL DEFAULT 0,
			winner_team_id bigint NULL REFERENCES championship_teams(id) ON DELETE SET NULL,
			started_at timestamp(0) without time zone NULL,
			finished_at timestamp(0) without time zone NULL,
			created_at timestamp(0) without time zone NULL,
			updated_at timestamp(0) without time zone NULL
		)`,
		`CREATE INDEX championship_games_championship_id_group_code_status_index ON championship_games (championship_id, group_code, status)`,
		`CREATE INDEX championship_games_championship_id_phase_status_index ON championship_games (championship_id, phase, status)`,
		`CREATE TABLE championship_game_events (
			id bigserial PRIMARY KEY,
			user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			championship_id bigint NOT NULL REFERENCES championships(id) ON DELETE CASCADE,
			championship_game_id bigint NOT NULL REFERENCES championship_games(id) ON DELETE CASCADE,
			client_uuid uuid NULL,
			type varchar(24) NOT NULL,
			side varchar(8) NULL,
			team_id bigint NULL REFERENCES championship_teams(id) ON DELETE SET NULL,
			primary_player_id bigint NULL REFERENCES championship_players(id) ON DELETE SET NULL,
			first_assist_player_id bigint NULL REFERENCES championship_players(id) ON DELETE SET NULL,
			second_assist_player_id bigint NULL REFERENCES championship_players(id) ON DELETE SET NULL,
			period smallint NULL,
			is_overtime boolean NOT NULL DEFAULT false,
			elapsed_seconds integer NOT NULL DEFAULT 0,
			remaining_seconds integer NOT NULL DEFAULT 0,
			shootout_round smallint NULL,
			shootout_scored boolean NULL,
			period_mark_type varchar(24) NULL,
			recorded_at timestamp(0) without time zone NOT NULL,
			deleted_at timestamp(0) without time zone NULL,
			created_at timestamp(0) without time zone NULL,
			updated_at timestamp(0) without time zone NULL
		)`,
		`CREATE TABLE championship_audit_logs (
			id bigserial PRIMARY KEY,
			user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			championship_id bigint NOT NULL REFERENCES championships(id) ON DELETE CASCADE,
			championship_game_id bigint NULL REFERENCES championship_games(id) ON DELETE SET NULL,
			actor_user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			action varchar(48) NOT NULL,
			reason varchar(500) NULL,
			before_snapshot jsonb NULL,
			after_snapshot jsonb NULL,
			recorded_at timestamp(0) without time zone NOT NULL,
			created_at timestamp(0) without time zone NULL,
			updated_at timestamp(0) without time zone NULL
		)`,
		`CREATE INDEX championship_audit_logs_championship_id_recorded_at_index ON championship_audit_logs (championship_id, recorded_at)`,
		`CREATE TABLE player_relinks (
			id bigserial PRIMARY KEY,
			table_name varchar(32) NOT NULL,
			row_id bigint NOT NULL,
			column_name varchar(32) NOT NULL,
			player_id bigint NOT NULL,
			created_at timestamp(0) without time zone NULL,
			CONSTRAINT player_relinks_table_name_row_id_column_name_unique UNIQUE (table_name, row_id, column_name)
		)`,
	}

	for _, stmt := range ddl {
		if _, err := db.Exec(ctx, stmt); err != nil {
			t.Fatalf("seed legacy DDL failed: %v\nSQL: %s", err, stmt)
		}
	}

	// Seed PHP migration records (batches 1 and 2).
	phpMigs := []struct {
		name  string
		batch int
	}{
		{"2014_10_12_000000_create_users_table", 1},
		{"2024_11_01_000001_add_public_token_to_matches_table", 2},
		{"2024_11_01_000002_add_public_token_to_players_table", 2},
	}
	for _, m := range phpMigs {
		if _, err := db.Exec(ctx, "INSERT INTO migrations (migration, batch) VALUES (?, ?)", m.name, m.batch); err != nil {
			t.Fatalf("insert php migration %s: %v", m.name, err)
		}
	}

	// Seed legacy sessions, cache, cache_locks, and jobs rows.
	if _, err := db.Exec(ctx, "INSERT INTO sessions (id, user_id, payload, last_activity) VALUES ('legacy-sess-1', NULL, 'php-serialized', 1730000000)"); err != nil {
		t.Fatalf("insert legacy session: %v", err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO cache (key, value, expiration) VALUES ('legacy-cache-1', 'v', 1730000000)"); err != nil {
		t.Fatalf("insert legacy cache: %v", err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO cache_locks (key, owner, expiration) VALUES ('legacy-lock-1', 'php-worker', 1730000000)"); err != nil {
		t.Fatalf("insert legacy cache_lock: %v", err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO jobs (queue, payload, attempts, available_at, created_at) VALUES ('default', '{}', 0, 1730000000, 1730000000)"); err != nil {
		t.Fatalf("insert legacy job: %v", err)
	}

	hashedPass, err := hash.Make(ctx, password)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	now := time.Date(2026, 11, 20, 22, 0, 0, 0, time.UTC)

	userEmail := "migracao@naquadra.test"
	userID, err := db.SelectOne[int64](ctx,
		`INSERT INTO users (name, email, password, primary_color, secondary_color, two_factor_secret, created_at, updated_at)
		 VALUES ('Time Legado', ?, ?, '#0f766e', '#eab308', 'legacy-2fa-secret', ?, ?) RETURNING id`,
		userEmail, hashedPass, now, now,
	)
	if err != nil {
		t.Fatalf("insert primary user: %v", err)
	}
	otherUserID, err := db.SelectOne[int64](ctx,
		`INSERT INTO users (name, email, password, created_at, updated_at)
		 VALUES ('Outro Time', 'outro@naquadra.test', ?, ?, ?) RETURNING id`,
		hashedPass, now, now,
	)
	if err != nil {
		t.Fatalf("insert second user: %v", err)
	}

	activePlayerID, err := db.SelectOne[int64](ctx,
		`INSERT INTO players (user_id, name, jersey_number, level, present, public_token, public_enabled_at, created_at, updated_at)
		 VALUES (?, 'Craque Legado', 10, 4.5, true, ?, ?, ?, ?) RETURNING id`,
		userID, playerToken, now, now, now,
	)
	if err != nil {
		t.Fatalf("insert active player: %v", err)
	}
	nullPlayerID, err := db.SelectOne[int64](ctx,
		`INSERT INTO players (user_id, name, jersey_number, level, present, public_token, public_enabled_at, created_at, updated_at)
		 VALUES (?, 'Sem Link', 11, 3.5, true, NULL, NULL, ?, ?) RETURNING id`,
		userID, now, now,
	)
	if err != nil {
		t.Fatalf("insert null player: %v", err)
	}

	matchUUID := uuid.NewV7()
	settingsJSON := `{"minutes":10,"periods":2,"rest_seconds":120,"countdown_seconds":5}`
	rosterJSON := fmt.Sprintf(
		`{"home":{"name":"Verdes","color":"#166534","players":[{"id":%d,"name":"Craque Legado","jersey_number":10,"level":4.5}]},"away":{"name":"Azuis","color":"#2563eb","players":[{"id":%d,"name":"Sem Link","jersey_number":11,"level":3.5}]}}`,
		activePlayerID, nullPlayerID,
	)
	timelineJSON := `[{"at":"2026-11-20T22:00:00Z","type":"start","period":1,"elapsed_seconds":0}]`

	activeMatchID, err := db.SelectOne[int64](ctx,
		`INSERT INTO matches (user_id, client_uuid, home_score, away_score, settings, roster, timeline, started_at, finished_at, public_token, public_enabled_at, created_at, updated_at)
		 VALUES (?, ?, 1, 0, ?::jsonb, ?::jsonb, ?::jsonb, ?, ?, ?, ?, ?, ?) RETURNING id`,
		userID, matchUUID, settingsJSON, rosterJSON, timelineJSON, now, now.Add(20*time.Minute), matchToken, now, now, now,
	)
	if err != nil {
		t.Fatalf("insert active match: %v", err)
	}
	nullMatchID, err := db.SelectOne[int64](ctx,
		`INSERT INTO matches (user_id, client_uuid, home_score, away_score, settings, roster, timeline, started_at, finished_at, public_token, public_enabled_at, created_at, updated_at)
		 VALUES (?, NULL, 0, 0, ?::jsonb, ?::jsonb, '[]'::jsonb, ?, ?, NULL, NULL, ?, ?) RETURNING id`,
		userID, settingsJSON, rosterJSON, now, now.Add(15*time.Minute), now, now,
	)
	if err != nil {
		t.Fatalf("insert null match: %v", err)
	}

	if _, err := db.Exec(ctx,
		`INSERT INTO match_players (match_id, user_id, player_id, player_name, team, present, created_at, updated_at)
		 VALUES (?, ?, ?, 'Craque Legado', 'home', true, ?, ?), (?, ?, ?, 'Sem Link', 'away', true, ?, ?)`,
		activeMatchID, userID, activePlayerID, now, now,
		activeMatchID, userID, nullPlayerID, now, now,
	); err != nil {
		t.Fatalf("insert match_players: %v", err)
	}

	if _, err := db.Exec(ctx,
		`INSERT INTO goals (user_id, match_id, team, scorer_id, assist_id, scorer_name, assist_name, period, elapsed_seconds, remaining_seconds, recorded_at, created_at, updated_at)
		 VALUES (?, ?, 'home', ?, NULL, 'Craque Legado', NULL, 1, 120, 480, ?, ?, ?)`,
		userID, activeMatchID, activePlayerID, now, now, now,
	); err != nil {
		t.Fatalf("insert goal: %v", err)
	}

	rulesJSON := db.NewJSON(models.DefaultChampionshipRules())
	activeChampID, err := db.SelectOne[int64](ctx,
		`INSERT INTO championships (user_id, name, city, status, rules, public_token, public_enabled_at, created_at, updated_at)
		 VALUES (?, 'Copa Legada', 'São Paulo', 'draft', ?, ?, ?, ?, ?) RETURNING id`,
		userID, rulesJSON, champToken, now, now, now,
	)
	if err != nil {
		t.Fatalf("insert active championship: %v", err)
	}
	nullChampID, err := db.SelectOne[int64](ctx,
		`INSERT INTO championships (user_id, name, city, status, rules, public_token, public_enabled_at, created_at, updated_at)
		 VALUES (?, 'Copa Privada', 'Curitiba', 'draft', ?, NULL, NULL, ?, ?) RETURNING id`,
		userID, rulesJSON, now, now,
	)
	if err != nil {
		t.Fatalf("insert null championship: %v", err)
	}

	return legacyPHPSeed{
		userID:             userID,
		otherUserID:        otherUserID,
		userEmail:          userEmail,
		activePlayerID:     activePlayerID,
		nullPlayerID:       nullPlayerID,
		activeMatchID:      activeMatchID,
		nullMatchID:        nullMatchID,
		matchClientUUID:    matchUUID,
		activeChampID:      activeChampID,
		nullChampID:        nullChampID,
		phpMigrationsCount: int64(len(phpMigs)),
	}
}

func assertNoSecretLeakedInCommandResult(t *testing.T, res *laraveltest.CommandResult, secrets []string) {
	t.Helper()
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		res.AssertOutputMissing(secret)
		res.AssertErrorOutputMissing(secret)
	}
}

func pgTableExists(t *testing.T, ctx context.Context, table string) bool {
	t.Helper()
	ok, err := db.SelectOne[bool](
		ctx,
		"SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = ?)",
		table,
	)
	if err != nil {
		t.Fatalf("pgTableExists(%s): %v", table, err)
	}
	return ok
}

func pgColumnExists(t *testing.T, ctx context.Context, table, col string) bool {
	t.Helper()
	ok, err := db.SelectOne[bool](
		ctx,
		"SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?)",
		table, col,
	)
	if err != nil {
		t.Fatalf("pgColumnExists(%s.%s): %v", table, col, err)
	}
	return ok
}

func pgColumnDataType(t *testing.T, ctx context.Context, table, col string) string {
	t.Helper()
	dt, err := db.SelectOne[string](
		ctx,
		"SELECT data_type FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?",
		table, col,
	)
	if err != nil {
		t.Fatalf("pgColumnDataType(%s.%s): %v", table, col, err)
	}
	return dt
}

func pgColumnIsNullable(t *testing.T, ctx context.Context, table, col string) string {
	t.Helper()
	val, err := db.SelectOne[string](
		ctx,
		"SELECT is_nullable FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?",
		table, col,
	)
	if err != nil {
		t.Fatalf("pgColumnIsNullable(%s.%s): %v", table, col, err)
	}
	return val
}

func pgConstraintExists(t *testing.T, ctx context.Context, table, name string) bool {
	t.Helper()
	ok, err := db.SelectOne[bool](
		ctx,
		`SELECT EXISTS (
			SELECT 1
			FROM pg_constraint con
			JOIN pg_class rel ON rel.oid = con.conrelid
			JOIN pg_namespace nsp ON nsp.oid = rel.relnamespace
			WHERE nsp.nspname = current_schema()
			  AND rel.relname = ?
			  AND con.conname = ?
		)`,
		table, name,
	)
	if err != nil {
		t.Fatalf("pgConstraintExists(%s, %s): %v", table, name, err)
	}
	return ok
}

func pgIndexExists(t *testing.T, ctx context.Context, table, name string) bool {
	t.Helper()
	ok, err := db.SelectOne[bool](
		ctx,
		`SELECT EXISTS (
			SELECT 1
			FROM pg_class idx
			JOIN pg_index ix ON ix.indexrelid = idx.oid
			JOIN pg_class rel ON rel.oid = ix.indrelid
			JOIN pg_namespace nsp ON nsp.oid = rel.relnamespace
			WHERE nsp.nspname = current_schema()
			  AND rel.relname = ?
			  AND idx.relname = ?
		)`,
		table, name,
	)
	if err != nil {
		t.Fatalf("pgIndexExists(%s, %s): %v", table, name, err)
	}
	return ok
}

func pgTableCount(t *testing.T, ctx context.Context, table string) int64 {
	t.Helper()
	n, err := db.SelectOne[int64](ctx, fmt.Sprintf("SELECT COUNT(*) FROM %s", table))
	if err != nil {
		t.Fatalf("pgTableCount(%s): %v", table, err)
	}
	return n
}
