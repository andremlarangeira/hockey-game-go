package feature_test

import (
	"context"
	"fmt"
	"regexp"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/numeric"

	"app/bootstrap"
	"app/database/factories"
	"app/models"
	"app/tenancy"
	"app/tests"
)

func statsRankingByID(rows []map[string]any) map[int64]map[string]any {
	out := make(map[int64]map[string]any, len(rows))
	for _, r := range rows {
		out[int64(r["id"].(float64))] = r
	}
	return out
}

func statsRankingByName(rows []map[string]any) map[string]map[string]any {
	out := make(map[string]map[string]any, len(rows))
	for _, r := range rows {
		out[r["name"].(string)] = r
	}
	return out
}

func TestStatsIndexSumsGoalsAssistsAndOrdersByPointsGoalsAssistsName(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	first := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Ana"
		p.JerseyNumber = 10
	})
	second := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Bia"
		p.JerseyNumber = 11
	})
	third := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Caio"
		p.JerseyNumber = 12
	})

	payload := makeMatchPayload(t, client, team, first, &second)
	homePlayers := payload["roster"].(map[string]any)["home"].(map[string]any)["players"].([]any)
	homePlayers = append(homePlayers, matchSnakePlayer(third))
	payload["roster"].(map[string]any)["home"].(map[string]any)["players"] = homePlayers
	payload["home_score"] = 6
	goals := make([]any, 0, 6)
	for i, pair := range [][2]*models.Player{
		{&first, nil},
		{&first, nil},
		{&second, nil},
		{&third, &second},
		{&third, &second},
		{&third, &second},
	} {
		var assistID any
		var assistName any
		if pair[1] != nil {
			assistID = pair[1].ID
			assistName = pair[1].Name
		}
		goals = append(goals, map[string]any{
			"id":                fmt.Sprintf("g-%d", i+1),
			"team":              "home",
			"scorer_id":         pair[0].ID,
			"scorer_name":       pair[0].Name,
			"assist_id":         assistID,
			"assist_name":       assistName,
			"period":            1,
			"elapsed_seconds":   30 + i*10,
			"remaining_seconds": 570 - i*10,
			"recorded_at":       time.Now().UTC().Add(-time.Duration(10-i) * time.Minute).Format(time.RFC3339),
		})
	}
	payload["goals"] = goals
	client.ActingAs(&team).PostJSON("/partidas", payload).AssertCreated()

	players := client.ActingAs(&team).
		Get("/estatisticas").
		AssertOK().
		AssertInertia("stats/Index").
		Prop[[]map[string]any]("players")

	if len(players) < 3 {
		t.Fatalf("expected at least 3 players, got %d", len(players))
	}
	gotOrder := []int64{
		int64(players[0]["id"].(float64)),
		int64(players[1]["id"].(float64)),
		int64(players[2]["id"].(float64)),
	}
	wantOrder := []int64{second.ID, third.ID, first.ID}
	for i := range wantOrder {
		if gotOrder[i] != wantOrder[i] {
			t.Fatalf("ranking order = %v, want %v", gotOrder, wantOrder)
		}
	}

	byID := statsRankingByID(players)
	if int(byID[second.ID]["points"].(float64)) != 4 || int(byID[second.ID]["goals"].(float64)) != 1 || int(byID[second.ID]["assists"].(float64)) != 3 {
		t.Fatalf("unexpected Bia row: %v", byID[second.ID])
	}
	if int(byID[third.ID]["points"].(float64)) != 3 || int(byID[third.ID]["goals"].(float64)) != 3 {
		t.Fatalf("unexpected Caio row: %v", byID[third.ID])
	}
	if int(byID[first.ID]["points"].(float64)) != 2 || int(byID[first.ID]["goals"].(float64)) != 2 {
		t.Fatalf("unexpected Ana row: %v", byID[first.ID])
	}
	for _, pid := range []int64{first.ID, second.ID, third.ID} {
		row := byID[pid]
		if int(row["points"].(float64)) != int(row["goals"].(float64))+int(row["assists"].(float64)) {
			t.Fatalf("points != goals + assists for %d: %v", pid, row)
		}
	}
}

func TestStatsIndexTiebreakersByGoalsAssistsAndAlphabeticalName(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	carlos := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Carlos"
		p.JerseyNumber = 10
	})
	bruno := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Bruno"
		p.JerseyNumber = 11
	})
	diego := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Diego"
		p.JerseyNumber = 12
	})
	eduardo := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Eduardo"
		p.JerseyNumber = 13
	})

	payload := makeMatchPayload(t, client, team, carlos, &bruno)
	homePlayers := payload["roster"].(map[string]any)["home"].(map[string]any)["players"].([]any)
	homePlayers = append(homePlayers, matchSnakePlayer(diego), matchSnakePlayer(eduardo))
	payload["roster"].(map[string]any)["home"].(map[string]any)["players"] = homePlayers
	payload["home_score"] = 4

	goals := make([]any, 0, 4)
	for i, pair := range [][2]models.Player{
		{diego, eduardo},
		{diego, eduardo},
		{bruno, carlos},
		{carlos, bruno},
	} {
		goals = append(goals, map[string]any{
			"id":                fmt.Sprintf("tb-%d", i+1),
			"team":              "home",
			"scorer_id":         pair[0].ID,
			"scorer_name":       pair[0].Name,
			"assist_id":         pair[1].ID,
			"assist_name":       pair[1].Name,
			"period":            1,
			"elapsed_seconds":   30 + i*15,
			"remaining_seconds": 570 - i*15,
			"recorded_at":       time.Now().UTC().Add(-time.Duration(10-i) * time.Minute).Format(time.RFC3339),
		})
	}
	payload["goals"] = goals
	client.ActingAs(&team).PostJSON("/partidas", payload).AssertCreated()

	players := client.ActingAs(&team).Get("/estatisticas").AssertOK().Prop[[]map[string]any]("players")
	gotTop4 := []int64{
		int64(players[0]["id"].(float64)),
		int64(players[1]["id"].(float64)),
		int64(players[2]["id"].(float64)),
		int64(players[3]["id"].(float64)),
	}
	wantTop4 := []int64{diego.ID, bruno.ID, carlos.ID, eduardo.ID}
	for i := range wantTop4 {
		if gotTop4[i] != wantTop4[i] {
			t.Fatalf("tiebreaker top4 = %v, want %v", gotTop4, wantTop4)
		}
	}
}

func TestStatsIndexCharacterizationGamesGoalsAssistsArchivedRemovedBenchAndIsolation(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	ana := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Ana"
		p.JerseyNumber = 10
		p.Level = numeric.MustParse("4.5")
		p.Present = true
	})
	bia := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Bia"
		p.JerseyNumber = 11
		p.Level = numeric.MustParse("4.0")
		p.Present = true
	})
	archived := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Veterano"
		p.JerseyNumber = 99
		p.Level = numeric.MustParse("3.5")
		p.Present = true
	})
	bench := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Sem Jogo"
		p.JerseyNumber = 50
		p.Level = numeric.MustParse("2.0")
		p.Present = false
	})

	now := time.Now().UTC()
	match1Payload := map[string]any{
		"started_at":  now.Add(-time.Hour).Format(time.RFC3339),
		"finished_at": now.Add(-40 * time.Minute).Format(time.RFC3339),
		"home_score":  2,
		"away_score":  1,
		"settings": map[string]any{
			"minutes": 10, "periods": 2, "rest_seconds": 120, "countdown_seconds": 5,
		},
		"roster": map[string]any{
			"home": map[string]any{"name": "Verdes", "color": "#166534", "players": []any{matchSnakePlayer(ana), matchSnakePlayer(bia)}},
			"away": map[string]any{"name": "Azuis", "color": "#2563eb", "players": []any{matchSnakePlayer(archived)}},
		},
		"timeline": []any{
			map[string]any{"at": now.Add(-time.Hour).Format(time.RFC3339), "type": "start", "period": 1, "elapsed_seconds": 0},
			map[string]any{"at": now.Add(-40 * time.Minute).Format(time.RFC3339), "type": "finish", "period": 2, "elapsed_seconds": 600},
		},
		"goals": []any{
			map[string]any{
				"id": "g1", "team": "home",
				"scorer_id": ana.ID, "scorer_name": ana.Name,
				"assist_id": bia.ID, "assist_name": bia.Name,
				"period": 1, "elapsed_seconds": 30, "remaining_seconds": 570,
				"recorded_at": now.Add(-55 * time.Minute).Format(time.RFC3339),
			},
			map[string]any{
				"id": "g2", "team": "home",
				"scorer_id": bia.ID, "scorer_name": bia.Name,
				"assist_id": ana.ID, "assist_name": ana.Name,
				"period": 1, "elapsed_seconds": 90, "remaining_seconds": 510,
				"recorded_at": now.Add(-50 * time.Minute).Format(time.RFC3339),
			},
			map[string]any{
				"id": "g3", "team": "away",
				"scorer_id": archived.ID, "scorer_name": archived.Name,
				"assist_id": nil, "assist_name": nil,
				"period": 2, "elapsed_seconds": 120, "remaining_seconds": 480,
				"recorded_at": now.Add(-45 * time.Minute).Format(time.RFC3339),
			},
		},
	}
	client.ActingAs(&team).PostJSON("/partidas", match1Payload).AssertCreated()

	ctx := client.ActingAs(&team).Context()
	if _, err := tenancy.Update[models.Player](ctx, archived.ID, db.Values{
		"archived_at": now,
		"present":     false,
	}); err != nil {
		t.Fatalf("archive Veterano: %v", err)
	}

	const removedID = int64(888888)
	match2Payload := map[string]any{
		"started_at":  now.Add(-30 * time.Minute).Format(time.RFC3339),
		"finished_at": now.Add(-10 * time.Minute).Format(time.RFC3339),
		"home_score":  1,
		"away_score":  1,
		"settings": map[string]any{
			"minutes": 10, "periods": 2, "rest_seconds": 120, "countdown_seconds": 5,
		},
		"roster": map[string]any{
			"home": map[string]any{"name": "Verdes", "color": "#166534", "players": []any{matchSnakePlayer(ana)}},
			"away": map[string]any{
				"name":  "Azuis",
				"color": "#2563eb",
				"players": []any{
					map[string]any{"id": removedID, "name": "Lenda Removida", "jersey_number": 77, "level": 4.0, "photo_url": nil},
				},
			},
		},
		"timeline": []any{
			map[string]any{"at": now.Add(-30 * time.Minute).Format(time.RFC3339), "type": "start", "period": 1, "elapsed_seconds": 0},
			map[string]any{"at": now.Add(-10 * time.Minute).Format(time.RFC3339), "type": "finish", "period": 2, "elapsed_seconds": 600},
		},
		"goals": []any{
			map[string]any{
				"id": "g4", "team": "home",
				"scorer_id": ana.ID, "scorer_name": ana.Name,
				"assist_id": nil, "assist_name": nil,
				"period": 1, "elapsed_seconds": 40, "remaining_seconds": 560,
				"recorded_at": now.Add(-25 * time.Minute).Format(time.RFC3339),
			},
			map[string]any{
				"id": "g5", "team": "away",
				"scorer_id": removedID, "scorer_name": "Lenda Removida",
				"assist_id": nil, "assist_name": nil,
				"period": 2, "elapsed_seconds": 200, "remaining_seconds": 400,
				"recorded_at": now.Add(-15 * time.Minute).Format(time.RFC3339),
			},
		},
	}
	client.ActingAs(&team).PostJSON("/partidas", match2Payload).AssertCreated()

	otherTeam := client.Create(factories.User)
	otherPlayer := client.Create(factories.Player.For(otherTeam, "user"), func(p *models.Player) {
		p.Name = "Invasor"
	})
	client.ActingAs(&otherTeam).PostJSON("/partidas", makeMatchPayload(t, client, otherTeam, otherPlayer, nil)).AssertCreated()

	players := client.ActingAs(&team).Get("/estatisticas").AssertOK().Prop[[]map[string]any]("players")
	if len(players) != 5 {
		t.Fatalf("expected 5 ranking rows, got %d (%v)", len(players), players)
	}
	gotNames := make([]string, len(players))
	for i, p := range players {
		gotNames[i] = p["name"].(string)
	}
	wantNames := []string{"Ana", "Bia", "Lenda Removida", "Veterano", "Sem Jogo"}
	for i := range wantNames {
		if gotNames[i] != wantNames[i] {
			t.Fatalf("ranking names = %v, want %v", gotNames, wantNames)
		}
	}

	byName := statsRankingByName(players)
	if _, leaked := byName["Invasor"]; leaked {
		t.Fatalf("foreign player Invasor leaked into ranking")
	}

	anaRow := byName["Ana"]
	if int64(anaRow["id"].(float64)) != ana.ID || int(anaRow["goals"].(float64)) != 2 || int(anaRow["assists"].(float64)) != 1 ||
		int(anaRow["points"].(float64)) != 3 || int(anaRow["games"].(float64)) != 2 {
		t.Fatalf("unexpected Ana row: %v", anaRow)
	}
	biaRow := byName["Bia"]
	if int64(biaRow["id"].(float64)) != bia.ID || int(biaRow["goals"].(float64)) != 1 || int(biaRow["assists"].(float64)) != 1 ||
		int(biaRow["points"].(float64)) != 2 || int(biaRow["games"].(float64)) != 1 {
		t.Fatalf("unexpected Bia row: %v", biaRow)
	}
	archivedRow := byName["Veterano"]
	if int64(archivedRow["id"].(float64)) != archived.ID || int(archivedRow["goals"].(float64)) != 1 ||
		int(archivedRow["assists"].(float64)) != 0 || int(archivedRow["points"].(float64)) != 1 || int(archivedRow["games"].(float64)) != 1 {
		t.Fatalf("unexpected Veterano row: %v", archivedRow)
	}
	removedRow := byName["Lenda Removida"]
	if int64(removedRow["id"].(float64)) >= 0 || int(removedRow["goals"].(float64)) != 1 || int(removedRow["assists"].(float64)) != 0 ||
		int(removedRow["points"].(float64)) != 1 || int(removedRow["games"].(float64)) != 1 || removedRow["present"].(bool) || removedRow["photo_url"] != nil {
		t.Fatalf("unexpected Lenda Removida row: %v", removedRow)
	}
	benchRow := byName["Sem Jogo"]
	if int64(benchRow["id"].(float64)) != bench.ID || int(benchRow["goals"].(float64)) != 0 || int(benchRow["assists"].(float64)) != 0 ||
		int(benchRow["points"].(float64)) != 0 || int(benchRow["games"].(float64)) != 0 {
		t.Fatalf("unexpected Sem Jogo row: %v", benchRow)
	}
}

func TestStatsIndexAllPeriodAggregatesWithoutQueryingMatchesTable(t *testing.T) {
	var mu sync.Mutex
	var listening bool
	var queriesOnMatches []string
	fromMatchesRe := regexp.MustCompile(`(?i)\bfrom\s+["'\x60]?matches["'\x60]?\b`)

	opts := bootstrap.Options()
	opts.QueryListener = func(_ context.Context, q db.ExecutedQuery) {
		mu.Lock()
		defer mu.Unlock()
		if listening && fromMatchesRe.MatchString(q.SQL) {
			queriesOnMatches = append(queriesOnMatches, q.SQL)
		}
	}

	client := laraveltest.New(t, opts, laraveltest.Env(map[string]string{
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
	}), laraveltest.RefreshDatabase)

	team := client.Create(factories.User)
	first := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Ana"
		p.JerseyNumber = 10
	})
	second := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Bia"
		p.JerseyNumber = 11
	})
	client.ActingAs(&team).PostJSON("/partidas", makeMatchPayload(t, client, team, first, &second)).AssertCreated()

	mu.Lock()
	listening = true
	queriesOnMatches = nil
	mu.Unlock()

	client.ActingAs(&team).Get("/estatisticas").AssertOK().AssertInertia("stats/Index")

	mu.Lock()
	captured := append([]string(nil), queriesOnMatches...)
	listening = false
	mu.Unlock()

	if len(captured) > 0 {
		t.Fatalf("GET /estatisticas?period=all should not query FROM matches, got: %v", captured)
	}
}

func TestStatsIndexMonthlyFilterRespectsDisplayTimezoneUTCBoundary(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	player := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Paulista"
		p.JerseyNumber = 7
	})

	janPayload := makeMatchPayload(t, client, team, player, nil)
	janPayload["started_at"] = "2026-02-01T02:30:00Z"
	janPayload["finished_at"] = "2026-02-01T02:59:59Z" // 31/01 23:59:59 -03:00
	janPayload["goals"].([]any)[0].(map[string]any)["recorded_at"] = "2026-02-01T02:45:00Z"
	janCreated := client.ActingAs(&team).PostJSON("/partidas", janPayload).AssertCreated().JSON[struct {
		ID int64 `json:"id"`
	}]()

	febPayload := makeMatchPayload(t, client, team, player, nil)
	febPayload["started_at"] = "2026-02-01T02:55:00Z"
	febPayload["finished_at"] = "2026-02-01T03:00:00Z" // 01/02 00:00:00 -03:00
	febPayload["goals"].([]any)[0].(map[string]any)["recorded_at"] = "2026-02-01T02:58:00Z"
	_ = client.ActingAs(&team).PostJSON("/partidas", febPayload).AssertCreated()

	res := client.ActingAs(&team).
		Get("/estatisticas?period=month&month=2026-01").
		AssertOK().
		AssertInertia("stats/Index").
		AssertProp("period.utc_from", "2026-01-01 03:00:00").
		AssertProp("period.utc_to", "2026-02-01 02:59:59")

	players := res.Prop[[]map[string]any]("players")
	row := statsRankingByID(players)[player.ID]
	if int(row["games"].(float64)) != 1 || int(row["goals"].(float64)) != 1 {
		t.Fatalf("unexpected Jan ranking stats for boundary match: %v", row)
	}

	client.ActingAs(&team).
		Get(fmt.Sprintf("/estatisticas/jogadores/%d?period=month&month=2026-01", player.ID)).
		AssertOK().
		AssertInertia("stats/Player").
		AssertProp("player.games", 1).
		AssertProp("matches.data.0.id", janCreated.ID)
}

func TestStatsIndexAttendanceTabCalculatesFrequencyAndMissingPlayers(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	present := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Assíduo"
		p.JerseyNumber = 10
	})
	absent := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Ausente"
		p.JerseyNumber = 82
	})
	archivedNow := time.Now().UTC()
	archived := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Arquivado Fora"
		p.JerseyNumber = 91
		p.ArchivedAt = &archivedNow
	})

	// Send match where only present (on home) and an opponent play; absent does not play.
	payload := makeMatchPayload(t, client, team, present, nil)
	payload["roster"].(map[string]any)["home"].(map[string]any)["players"] = []any{matchSnakePlayer(present)}
	client.ActingAs(&team).PostJSON("/partidas", payload).AssertCreated()

	res := client.ActingAs(&team).
		Get("/estatisticas?aba=presenca").
		AssertOK().
		AssertInertia("stats/Index").
		AssertProp("attendance.total_games", 1)

	attPlayers := res.Prop[[]map[string]any]("attendance.players")
	attByID := statsRankingByID(attPlayers)
	if _, hasArchived := attByID[archived.ID]; hasArchived {
		t.Fatalf("archived player should not appear in attendance tab")
	}
	if int(attByID[present.ID]["games"].(float64)) != 1 || attByID[present.ID]["percentage"].(float64) != 100.0 {
		t.Fatalf("unexpected present attendance row: %v", attByID[present.ID])
	}
	if int(attByID[absent.ID]["games"].(float64)) != 0 || int(attByID[absent.ID]["games_since"].(float64)) != 1 {
		t.Fatalf("unexpected absent attendance row: %v", attByID[absent.ID])
	}

	missing := res.Prop[[]map[string]any]("attendance.missing")
	if len(missing) == 0 || int64(missing[0]["id"].(float64)) != absent.ID {
		t.Fatalf("expected Ausente first in attendance.missing, got %v", missing)
	}
}

func TestStatsIndexRejectsInvalidPeriodWith422(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)

	client.ActingAs(&team).
		GetJSON("/estatisticas?period=invalido").
		AssertUnprocessable().
		AssertInvalid("period")
}

func TestStatsAndMatchesDeterministicOrderingWithTies(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)

	// Seed intentionally in the "wrong" order:
	// - "ana" BEFORE "Ana" (smaller ID for lowercase so O4 must break ties case-sensitively)
	// - registered "Carlos" (positive ID) scored 1 goal, tying with orphan "Carlos" (negative ID, testing O3)
	// - orphan "Zeca" seeded BEFORE "andré" so SQL ORDER BY returns Zeca first (testing O1 slices.Sort(orphanOrder))
	pAnaLower := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "ana"
		p.JerseyNumber = 10
	})
	pAnaUpper := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Ana"
		p.JerseyNumber = 11
	})
	pBentoLower := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "bento"
		p.JerseyNumber = 12
	})
	pCarlos := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Carlos"
		p.JerseyNumber = 15
	})

	tieTime := time.Date(2026, 6, 10, 21, 0, 0, 0, time.UTC)
	m1 := client.Create(factories.HockeyMatch.For(team, "user"), func(m *models.HockeyMatch) {
		m.HomeScore = 3
		m.AwayScore = 1
		m.StartedAt = new(tieTime.Add(-30 * time.Minute))
		m.FinishedAt = &tieTime
	})
	m2 := client.Create(factories.HockeyMatch.For(team, "user"), func(m *models.HockeyMatch) {
		m.HomeScore = 1
		m.AwayScore = 0
		m.StartedAt = new(tieTime.Add(-30 * time.Minute))
		m.FinishedAt = &tieTime
	})
	// Force identical created_at so /partidas tie-breaker must fall back to id desc.
	for _, mid := range []int64{m1.ID, m2.ID} {
		if _, err := db.Table("matches").WhereEq("id", mid).Update(client.Context(), db.Values{
			"created_at": tieTime,
		}); err != nil {
			t.Fatalf("update match created_at: %v", err)
		}
	}

	// Registered pCarlos: 1 goal, 0 assists (1 pt).
	client.Create(factories.Goal.For(m1, "hockey_match"), func(g *models.Goal) {
		g.UserID = team.ID
		g.Team = string(models.TeamSideHome)
		g.ScorerID = &pCarlos.ID
		g.ScorerName = pCarlos.Name
		g.AssistID = nil
		g.AssistName = nil
		g.RecordedAt = tieTime
	})

	// Orphan "Zeca" seeded before "andré" (and 'Z' < 'a' in ASCII, so OrphanGoals orders "Zeca" before "andré").
	// Orphan "Carlos" (1 goal) ties pCarlos on Points/Goals/Assists/Name, testing final ID tie-breaker (negative ID < positive ID).
	client.Create(factories.Goal.For(m1, "hockey_match"), func(g *models.Goal) {
		g.UserID = team.ID
		g.Team = string(models.TeamSideAway)
		g.ScorerID = nil
		g.ScorerName = "Zeca"
		g.AssistID = nil
		g.AssistName = new("André")
		g.RecordedAt = tieTime
	})
	client.Create(factories.Goal.For(m1, "hockey_match"), func(g *models.Goal) {
		g.UserID = team.ID
		g.Team = string(models.TeamSideHome)
		g.ScorerID = nil
		g.ScorerName = "Carlos"
		g.AssistID = nil
		g.AssistName = new("ANDRÉ")
		g.RecordedAt = tieTime
	})
	client.Create(factories.Goal.For(m1, "hockey_match"), func(g *models.Goal) {
		g.UserID = team.ID
		g.Team = string(models.TeamSideHome)
		g.ScorerID = nil
		g.ScorerName = "andré"
		g.AssistID = nil
		g.AssistName = nil
		g.RecordedAt = tieTime
	})

	// Attendance: pAnaLower and pBentoLower never played (nil last_played_at);
	// pAnaUpper and pCarlos played in m1 (m2 also has tieTime for pAnaUpper).
	client.Create(factories.MatchPlayer.For(m1, "hockey_match"), func(mp *models.MatchPlayer) {
		mp.UserID = team.ID
		mp.PlayerID = &pAnaUpper.ID
		mp.PlayerName = pAnaUpper.Name
		mp.Team = string(models.TeamSideHome)
		mp.Present = true
	})
	client.Create(factories.MatchPlayer.For(m2, "hockey_match"), func(mp *models.MatchPlayer) {
		mp.UserID = team.ID
		mp.PlayerID = &pAnaUpper.ID
		mp.PlayerName = pAnaUpper.Name
		mp.Team = string(models.TeamSideHome)
		mp.Present = true
	})
	client.Create(factories.MatchPlayer.For(m1, "hockey_match"), func(mp *models.MatchPlayer) {
		mp.UserID = team.ID
		mp.PlayerID = &pCarlos.ID
		mp.PlayerName = pCarlos.Name
		mp.Team = string(models.TeamSideHome)
		mp.Present = true
	})

	// 1) Ranking deterministic order and deterministic orphan display name + IDs.
	// Sorted orphan keys: "andre" (-1, "ANDRÉ", 3 pts), "carlos" (-2, "Carlos", 1 pt), "zeca" (-3, "Zeca", 1 pt).
	rankPlayers := client.ActingAs(&team).Get("/estatisticas").AssertOK().Prop[[]map[string]any]("players")
	if len(rankPlayers) != 7 {
		t.Fatalf("expected 7 ranking rows, got %d (%v)", len(rankPlayers), rankPlayers)
	}
	if rankPlayers[0]["name"] != "ANDRÉ" || int64(rankPlayers[0]["id"].(float64)) != -1 {
		t.Fatalf("expected deterministic orphan row 0 {name: ANDRÉ, id: -1}, got %v", rankPlayers[0])
	}
	// Tied at 1 pt with identical name "Carlos": orphan (-2) MUST precede registered pCarlos (positive ID) -> kills O3.
	if rankPlayers[1]["name"] != "Carlos" || int64(rankPlayers[1]["id"].(float64)) != -2 {
		t.Fatalf("expected deterministic orphan row 1 {name: Carlos, id: -2} before registered Carlos, got %v", rankPlayers[1])
	}
	if int64(rankPlayers[2]["id"].(float64)) != pCarlos.ID {
		t.Fatalf("expected registered Carlos (id=%d) at row 2, got %v", pCarlos.ID, rankPlayers[2])
	}
	if rankPlayers[3]["name"] != "Zeca" || int64(rankPlayers[3]["id"].(float64)) != -3 {
		t.Fatalf("expected deterministic orphan row 3 {name: Zeca, id: -3}, got %v", rankPlayers[3])
	}
	// Tied registered players (0 pts): "Ana" (pAnaUpper, larger ID) MUST precede "ana" (pAnaLower, smaller ID) -> kills O4.
	gotZeroPts := []int64{
		int64(rankPlayers[4]["id"].(float64)),
		int64(rankPlayers[5]["id"].(float64)),
		int64(rankPlayers[6]["id"].(float64)),
	}
	wantZeroPts := []int64{pAnaUpper.ID, pAnaLower.ID, pBentoLower.ID}
	for i := range wantZeroPts {
		if gotZeroPts[i] != wantZeroPts[i] {
			t.Fatalf("zero-points deterministic order = %v, want %v", gotZeroPts, wantZeroPts)
		}
	}

	// 2) Attendance deterministic order (both players and missing).
	attRes := client.ActingAs(&team).Get("/estatisticas?aba=presenca").AssertOK()
	attPlayers := attRes.Prop[[]map[string]any]("attendance.players")
	gotAttIDs := []int64{
		int64(attPlayers[0]["id"].(float64)),
		int64(attPlayers[1]["id"].(float64)),
		int64(attPlayers[2]["id"].(float64)),
		int64(attPlayers[3]["id"].(float64)),
	}
	wantAttIDs := []int64{pAnaUpper.ID, pAnaLower.ID, pBentoLower.ID, pCarlos.ID}
	for i := range wantAttIDs {
		if gotAttIDs[i] != wantAttIDs[i] {
			t.Fatalf("attendance.players order = %v, want %v", gotAttIDs, wantAttIDs)
		}
	}
	missing := attRes.Prop[[]map[string]any]("attendance.missing")
	gotMissingIDs := []int64{
		int64(missing[0]["id"].(float64)),
		int64(missing[1]["id"].(float64)),
		int64(missing[2]["id"].(float64)),
		int64(missing[3]["id"].(float64)),
	}
	wantMissingIDs := []int64{pAnaLower.ID, pBentoLower.ID, pAnaUpper.ID, pCarlos.ID}
	for i := range wantMissingIDs {
		if gotMissingIDs[i] != wantMissingIDs[i] {
			t.Fatalf("attendance.missing order = %v, want %v", gotMissingIDs, wantMissingIDs)
		}
	}

	// 3) Matches index ties broken by id desc.
	matchItems := client.ActingAs(&team).Get("/partidas").AssertOK().Prop[[]map[string]any]("matches")
	if len(matchItems) != 2 || int64(matchItems[0]["id"].(float64)) != m2.ID || int64(matchItems[1]["id"].(float64)) != m1.ID {
		t.Fatalf("expected matches ordered [%d, %d] on timestamp tie, got %v", m2.ID, m1.ID, matchItems)
	}
}

func TestStatsAttendanceNeverPlayedCaseTieBreaker(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)

	// Create in exact order ana, Bento, Ana with zero matches.
	p1 := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "ana"
		p.JerseyNumber = 10
	})
	p2 := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Bento"
		p.JerseyNumber = 11
	})
	p3 := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Ana"
		p.JerseyNumber = 12
	})

	res := client.ActingAs(&team).
		Get("/estatisticas?aba=presenca").
		AssertOK().
		AssertInertia("stats/Index")

	wantNames := []string{"Ana", "ana", "Bento"}
	wantIDs := []int64{p3.ID, p1.ID, p2.ID}

	for _, propKey := range []string{"attendance.players", "attendance.missing"} {
		rows := res.Prop[[]map[string]any](propKey)
		if len(rows) != len(wantNames) {
			t.Fatalf("%s len = %d, want %d", propKey, len(rows), len(wantNames))
		}
		for i := range wantNames {
			gotName, _ := rows[i]["name"].(string)
			gotID := int64(rows[i]["id"].(float64))
			if gotName != wantNames[i] || gotID != wantIDs[i] {
				t.Fatalf("%s[%d] = {id:%d, name:%q}, want {id:%d, name:%q}", propKey, i, gotID, gotName, wantIDs[i], wantNames[i])
			}
		}
	}
}
