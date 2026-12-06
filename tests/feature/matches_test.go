package feature_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/numeric"
	"go.laravel.com/webtest"
	"uuid"

	"app/database/factories"
	"app/handlers/matches"
	"app/models"
	"app/rules"
	"app/support/teamcolors"
	"app/tenancy"
	"app/tests"
)

func matchSnakePlayer(p models.Player) map[string]any {
	return map[string]any{
		"id":            p.ID,
		"name":          p.Name,
		"jersey_number": p.JerseyNumber,
		"level":         p.Level.Float64(),
		"photo_url":     nil,
	}
}

func makeMatchPayload(t *testing.T, client *laraveltest.Client, team models.User, scorer models.Player, other *models.Player) map[string]any {
	t.Helper()

	ctx := client.ActingAs(&team).Context()
	existing, err := tenancy.QueryWithTrashed[models.Player](ctx, nil).Get(ctx)
	if err != nil {
		t.Fatalf("load existing players: %v", err)
	}
	usedNumbers := make(map[int]bool, len(existing))
	for _, p := range existing {
		usedNumbers[p.JerseyNumber] = true
	}

	nextNumber := func(start int) int {
		n := start
		for usedNumbers[n] {
			n++
		}
		usedNumbers[n] = true
		return n
	}

	var secondHome models.Player
	if other != nil {
		secondHome = *other
		usedNumbers[secondHome.JerseyNumber] = true
	} else {
		secondHome = client.Create(factories.Player.For("user", team), func(p *models.Player) {
			p.Name = "Marcador Dois"
			p.JerseyNumber = nextNumber(200)
			p.Level = numeric.MustParse("3.0")
		})
	}

	opponent := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Adversário"
		p.JerseyNumber = nextNumber(100)
		p.Level = numeric.MustParse("2.0")
	})

	now := time.Now().UTC()
	startedAt := now.Add(-25 * time.Minute).Format(time.RFC3339)
	finishedAt := now.Format(time.RFC3339)
	recordedAt := now.Add(-20 * time.Minute).Format(time.RFC3339)

	return map[string]any{
		"started_at":  startedAt,
		"finished_at": finishedAt,
		"home_score":  1,
		"away_score":  0,
		"settings": map[string]any{
			"minutes":           10,
			"periods":           2,
			"rest_seconds":      120,
			"countdown_seconds": 5,
		},
		"roster": map[string]any{
			"home": map[string]any{
				"name":    "Verdes",
				"color":   "#166534",
				"players": []any{matchSnakePlayer(scorer), matchSnakePlayer(secondHome)},
			},
			"away": map[string]any{
				"name":    "Azuis",
				"color":   "#2563eb",
				"players": []any{matchSnakePlayer(opponent)},
			},
		},
		"timeline": []any{
			map[string]any{"at": startedAt, "type": "start", "period": 1, "elapsed_seconds": 0},
			map[string]any{"at": finishedAt, "type": "finish", "period": 2, "elapsed_seconds": 600},
		},
		"goals": []any{
			map[string]any{
				"id":                "gol-1",
				"team":              "home",
				"scorer_id":         scorer.ID,
				"scorer_name":       scorer.Name,
				"assist_id":         nil,
				"assist_name":       nil,
				"period":            1,
				"elapsed_seconds":   32,
				"remaining_seconds": 568,
				"recorded_at":       recordedAt,
			},
		},
	}
}

func assertMatchPropsHaveNoPrivateData(t *testing.T, value any) {
	t.Helper()
	forbidden := map[string]bool{
		"user_id":           true,
		"email":             true,
		"password":          true,
		"client_uuid":       true,
		"public_token":      true,
		"public_token_hash": true,
		"public_token_enc":  true,
		"public_enabled_at": true,
		"settings":          true,
		"photo_url":         true,
		"level":             true,
	}

	switch v := value.(type) {
	case map[string]any:
		for k, item := range v {
			if forbidden[k] {
				t.Fatalf("match prop leaked forbidden private key %q", k)
			}
			assertMatchPropsHaveNoPrivateData(t, item)
		}
	case []any:
		for _, item := range v {
			assertMatchPropsHaveNoPrivateData(t, item)
		}
	}
}

func TestMatchStoreSavesScoreRosterGoalsAndTimelineToTeam(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	scorer := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Artilheiro"
		p.JerseyNumber = 9
		p.Level = numeric.MustParse("4.0")
	})
	other := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Marcador Dois"
		p.JerseyNumber = 11
		p.Level = numeric.MustParse("3.0")
	})
	payload := makeMatchPayload(t, client, team, scorer, &other)
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}

	res := client.ActingAs(&team).
		WithoutRedirects().
		WithHeader("Accept", "text/html").
		PostBody("/partidas", "application/json", raw).
		AssertStatus(http.StatusFound)

	ctx := client.ActingAs(&team).Context()
	loadedMatches, err := tenancy.Query[models.HockeyMatch](ctx, nil).Get(ctx)
	if err != nil || len(loadedMatches) != 1 {
		t.Fatalf("load saved matches: len=%d err=%v", len(loadedMatches), err)
	}
	match := loadedMatches[0]
	if match.UserID != team.ID {
		t.Fatalf("match user_id = %d, want %d", match.UserID, team.ID)
	}
	res.AssertHeaderContains("Location", fmt.Sprintf("/partidas/%d", match.ID))

	goals, err := tenancy.Query[models.Goal](ctx, func(q *tenancy.Filter[models.Goal]) *tenancy.Filter[models.Goal] {
		return q.WhereEq("match_id", match.ID)
	}).Get(ctx)
	if err != nil || len(goals) != 1 {
		t.Fatalf("load saved goals: len=%d err=%v", len(goals), err)
	}
	goal := goals[0]
	if goal.UserID != team.ID || goal.ScorerID == nil || *goal.ScorerID != scorer.ID || goal.AssistID != nil || goal.RemainingSeconds != 568 {
		t.Fatalf("unexpected goal saved: %+v", goal)
	}
	if match.Roster.V.Home.Name != "Verdes" || len(match.Roster.V.Home.Players) != 2 {
		t.Fatalf("unexpected saved roster: %+v", match.Roster.V)
	}

	show := client.ActingAs(&team).
		Get(fmt.Sprintf("/partidas/%d", match.ID)).
		AssertOK().
		AssertInertia("matches/Show")
	show.AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("goals", 1).Etc()
	})
	assertMatchPropsHaveNoPrivateData(t, map[string]any{
		"match":        show.Prop[any]("match"),
		"goals":        show.Prop[any]("goals"),
		"player_stats": show.Prop[any]("player_stats"),
		"public_link":  show.Prop[any]("public_link"),
	})
}

func TestMatchStoreCreatesMatchPlayersForWholeRosterWithPresentTrue(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	homePlayer := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Primeiro Casa"
		p.JerseyNumber = 10
	})
	secondHomePlayer := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Segundo jogador da casa"
		p.JerseyNumber = 11
	})
	payload := makeMatchPayload(t, client, team, homePlayer, &secondHomePlayer)
	awayPlayers := payload["roster"].(map[string]any)["away"].(map[string]any)["players"].([]any)
	awayPlayerID := awayPlayers[0].(map[string]any)["id"].(int64)

	client.ActingAs(&team).PostJSON("/partidas", payload).AssertCreated()

	ctx := client.ActingAs(&team).Context()
	match, err := tenancy.Query[models.HockeyMatch](ctx, nil).First(ctx)
	if err != nil {
		t.Fatalf("load match: %v", err)
	}
	mps, err := tenancy.Query[models.MatchPlayer](ctx, func(q *tenancy.Filter[models.MatchPlayer]) *tenancy.Filter[models.MatchPlayer] {
		return q.WhereEq("match_id", match.ID)
	}).OrderBy("team").OrderBy("player_id").Get(ctx)
	if err != nil || len(mps) != 3 {
		t.Fatalf("load match_players: len=%d err=%v", len(mps), err)
	}

	gotIDs := []int64{*mps[0].PlayerID, *mps[1].PlayerID, *mps[2].PlayerID}
	wantIDs := []int64{awayPlayerID, homePlayer.ID, secondHomePlayer.ID}
	for i := range wantIDs {
		if gotIDs[i] != wantIDs[i] {
			t.Fatalf("match_players ids = %v, want %v", gotIDs, wantIDs)
		}
	}
	teamsByID := make(map[int64]string, len(mps))
	for _, mp := range mps {
		if mp.UserID != team.ID || !mp.Present {
			t.Fatalf("unexpected match_player: %+v", mp)
		}
		teamsByID[*mp.PlayerID] = mp.Team
	}
	if teamsByID[homePlayer.ID] != "home" || teamsByID[secondHomePlayer.ID] != "home" || teamsByID[awayPlayerID] != "away" {
		t.Fatalf("unexpected team mapping in match_players: %v", teamsByID)
	}
}

func TestMatchStoreSavesZeroGoalsMatch(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	scorer := client.Create(factories.Player.For("user", team))
	payload := makeMatchPayload(t, client, team, scorer, nil)
	payload["home_score"] = 0
	payload["goals"] = []any{}

	client.ActingAs(&team).PostJSON("/partidas", payload).AssertCreated()

	ctx := client.ActingAs(&team).Context()
	if cnt, err := tenancy.Query[models.HockeyMatch](ctx, nil).Count(ctx); err != nil || cnt != 1 {
		t.Fatalf("match count = %d, err = %v", cnt, err)
	}
	if cnt, err := tenancy.Query[models.Goal](ctx, nil).Count(ctx); err != nil || cnt != 0 {
		t.Fatalf("goal count = %d, err = %v", cnt, err)
	}
}

func TestMatchStoreRejectsInconsistentScoreSelfAssistAndValidationErrorsPtBR(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	scorer := client.Create(factories.Player.For("user", team))
	payload := makeMatchPayload(t, client, team, scorer, nil)

	// Self-assist rejected.
	goals := payload["goals"].([]any)
	goal0 := goals[0].(map[string]any)
	goal0["assist_id"] = scorer.ID
	goal0["assist_name"] = scorer.Name
	client.ActingAs(&team).
		PostJSON("/partidas", payload).
		AssertUnprocessable().
		AssertInvalid("goals.0.assist_id")

	// Inconsistent score + self-assist together returns both errors.
	payload["home_score"] = 2
	client.ActingAs(&team).
		PostJSON("/partidas", payload).
		AssertUnprocessable().
		AssertInvalid("goals", "goals.0.assist_id")

	ctx := client.ActingAs(&team).Context()
	if cnt, err := tenancy.Query[models.HockeyMatch](ctx, nil).Count(ctx); err != nil || cnt != 0 {
		t.Fatalf("match count = %d, err = %v, want 0", cnt, err)
	}

	// Negative home_score -> pt-BR error.
	neg := makeMatchPayload(t, client, team, scorer, nil)
	neg["home_score"] = -1
	client.ActingAs(&team).
		PostJSON("/partidas", neg).
		AssertUnprocessable().
		AssertInvalidMessage("home_score", "placar")

	// Empty roster.home.players -> nested dotted key error.
	emptyRoster := makeMatchPayload(t, client, team, scorer, nil)
	emptyRoster["roster"].(map[string]any)["home"].(map[string]any)["players"] = []any{}
	client.ActingAs(&team).
		PostJSON("/partidas", emptyRoster).
		AssertUnprocessable().
		AssertInvalid("roster.home.players")

	// Invalid hex color fails structural validation; missing roster player fails semantic validation.
	badColor := makeMatchPayload(t, client, team, scorer, nil)
	badColor["roster"].(map[string]any)["home"].(map[string]any)["color"] = "invalida"
	client.ActingAs(&team).
		PostJSON("/partidas", badColor).
		AssertUnprocessable().
		AssertInvalid("roster.home.color")

	missingScorer := makeMatchPayload(t, client, team, scorer, nil)
	missingScorer["goals"].([]any)[0].(map[string]any)["scorer_id"] = int64(999888)
	client.ActingAs(&team).
		PostJSON("/partidas", missingScorer).
		AssertUnprocessable().
		AssertInvalid("goals.0.scorer_id")

	// Malformed JSON -> 400 with pt-BR message.
	client.ActingAs(&team).
		WithHeader("Accept", "application/json").
		PostBody("/partidas", "application/json", []byte(`{"home_score":`)).
		AssertStatus(http.StatusBadRequest).
		AssertJSONPath("message", rules.InvalidJSONBodyMessage)
}

func TestMatchStatsCountGoalsAndAssists(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	scorer := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Artilheiro"
		p.JerseyNumber = 10
	})
	assist := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Assistente"
		p.JerseyNumber = 12
	})
	payload := makeMatchPayload(t, client, team, scorer, &assist)
	goal0 := payload["goals"].([]any)[0].(map[string]any)
	goal0["assist_id"] = assist.ID
	goal0["assist_name"] = assist.Name

	client.ActingAs(&team).PostJSON("/partidas", payload).AssertCreated()

	ctx := client.ActingAs(&team).Context()
	g, err := tenancy.Query[models.Goal](ctx, nil).First(ctx)
	if err != nil || g.AssistID == nil || *g.AssistID != assist.ID {
		t.Fatalf("unexpected goal: g=%+v err=%v", g, err)
	}

	res := client.ActingAs(&team).Get("/estatisticas").AssertOK().AssertInertia("stats/Index")
	players := res.Prop[[]map[string]any]("players")
	byID := map[int64]map[string]any{}
	for _, row := range players {
		byID[int64(row["id"].(float64))] = row
	}
	if int(byID[scorer.ID]["goals"].(float64)) != 1 || int(byID[scorer.ID]["games"].(float64)) != 1 {
		t.Fatalf("unexpected scorer stats: %v", byID[scorer.ID])
	}
	if int(byID[assist.ID]["assists"].(float64)) != 1 || int(byID[assist.ID]["games"].(float64)) != 1 {
		t.Fatalf("unexpected assist stats: %v", byID[assist.ID])
	}
}

func TestMatchCreateDefaultSettingsSoundsWavContentTypeAndTeamColorsWithFallback(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User, func(u *models.User) {
		u.PrimaryColor = "#166534"
		u.SecondaryColor = "#f59e0b"
	})

	client.ActingAs(&team).
		Get("/partida").
		AssertOK().
		AssertInertia("matches/Create").
		AssertProp("settings.minutes", 10).
		AssertProp("settings.periods", 2).
		AssertProp("settings.rest_seconds", 120).
		AssertProp("settings.countdown_seconds", 5).
		AssertProp("sounds.start.type", "builtin").
		AssertProp("sounds.start.file", "/sons/apito-inicio.wav").
		AssertProp("sounds.end.type", "builtin").
		AssertProp("sounds.end.file", "/sons/buzzer-fim.wav").
		AssertProp("sounds.rest_end.type", "builtin").
		AssertProp("sounds.rest_end.file", "/sons/bip-fim-descanso.wav").
		AssertProp("team.primary_color", "#166534").
		AssertProp("team.secondary_color", "#f59e0b")

	for _, wav := range []string{
		"/sons/apito-inicio.wav",
		"/sons/apito-fim.wav",
		"/sons/buzzer-fim.wav",
		"/sons/bip-fim-descanso.wav",
	} {
		client.Get(wav).
			AssertOK().
			AssertHeaderContains("Content-Type", "audio/wav")
	}

	// Custom primary color is adjusted for light text contrast; invalid colors fall back to #2563eb / #dc2626.
	adjustedTeam := client.Create(factories.User, func(u *models.User) {
		u.PrimaryColor = "#0f766e"
		u.SecondaryColor = "#eab308"
	})
	client.ActingAs(&adjustedTeam).
		Get("/partida").
		AssertOK().
		AssertInertia("matches/Create").
		AssertProp("team.primary_color", teamcolors.AdjustForLightText("#0f766e")).
		AssertProp("team.secondary_color", "#eab308")

	invalidTeam := client.Create(factories.User, func(u *models.User) {
		u.PrimaryColor = "invalid"
		u.SecondaryColor = "#zzzzzz"
	})
	client.ActingAs(&invalidTeam).
		Get("/partida").
		AssertOK().
		AssertInertia("matches/Create").
		AssertProp("team.primary_color", "#2563eb").
		AssertProp("team.secondary_color", "#dc2626")
}

func TestMatchStoreSavesCustomPeriodMinutes(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	scorer := client.Create(factories.Player.For("user", team))
	payload := makeMatchPayload(t, client, team, scorer, nil)
	payload["settings"].(map[string]any)["minutes"] = 2
	payload["goals"].([]any)[0].(map[string]any)["remaining_seconds"] = 95

	client.ActingAs(&team).PostJSON("/partidas", payload).AssertCreated()

	ctx := client.ActingAs(&team).Context()
	match, err := tenancy.Query[models.HockeyMatch](ctx, nil).OrderByDesc("id").First(ctx)
	if err != nil {
		t.Fatalf("load match: %v", err)
	}
	if match.Settings.V.Minutes != 2 {
		t.Fatalf("match settings.minutes = %d, want 2", match.Settings.V.Minutes)
	}
}

func TestMatchStoreAcceptsRenamedPlayerInOfflineRoster(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	scorer := client.Create(factories.Player.For("user", team))
	payload := makeMatchPayload(t, client, team, scorer, nil)

	ctx := client.ActingAs(&team).Context()
	if _, err := tenancy.Update[models.Player](ctx, scorer.ID, db.Values{
		"name": "Nome atualizado depois da partida",
	}); err != nil {
		t.Fatalf("rename player: %v", err)
	}

	client.ActingAs(&team).PostJSON("/partidas", payload).AssertCreated()
	if cnt, err := tenancy.Query[models.HockeyMatch](ctx, nil).Count(ctx); err != nil || cnt != 1 {
		t.Fatalf("match count = %d, err = %v", cnt, err)
	}
}

func TestMatchStoreDeduplicatesSameClientUUIDAcrossJSONInertiaAndHTML(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_URL": "http://127.0.0.1:8000",
	}))
	team := client.Create(factories.User)
	scorer := client.Create(factories.Player.For("user", team))

	uuidStr := uuid.New().String()
	payload := makeMatchPayload(t, client, team, scorer, nil)
	payload["client_uuid"] = uuidStr

	// 1. JSON API create -> 201 {id, url}, duplicate key absent.
	res1 := client.ActingAs(&team).
		PostJSON("/partidas", payload).
		AssertCreated().
		AssertJSONMissingPath("duplicate").
		AssertJSONStructure([]string{"id", "url"})

	created := res1.JSON[struct {
		ID  int64  `json:"id"`
		URL string `json:"url"`
	}]()
	wantURL := fmt.Sprintf("http://example.com/partidas/%d", created.ID)
	if created.URL != wantURL {
		t.Fatalf("created.URL = %q, want %q", created.URL, wantURL)
	}

	// 2. JSON retry -> 200 {id, url, duplicate: true} with identical id/url.
	client.ActingAs(&team).
		PostJSON("/partidas", payload).
		AssertOK().
		AssertJSONPath("id", float64(created.ID)).
		AssertJSONPath("url", fmt.Sprintf("http://example.com/partidas/%d", created.ID)).
		AssertJSONPath("duplicate", true)

	// 3. Inertia duplicate -> 409 Conflict with X-Inertia-Location.
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	client.ActingAs(&team).
		WithoutRedirects().
		WithHeader("X-Inertia", "true").
		WithHeader("Accept", "text/html, application/xhtml+xml").
		PostBody("/partidas", "application/json", raw).
		AssertStatus(http.StatusConflict).
		AssertHeader("X-Inertia-Location", fmt.Sprintf("http://example.com/partidas/%d", created.ID))

	// 4. Plain HTML duplicate -> 302 with Location.
	client.ActingAs(&team).
		WithoutRedirects().
		WithHeader("Accept", "text/html").
		PostBody("/partidas", "application/json", raw).
		AssertStatus(http.StatusFound).
		AssertHeader("Location", fmt.Sprintf("http://example.com/partidas/%d", created.ID))

	// 5. Inertia create (new client_uuid) -> 409 with X-Inertia-Location.
	payload2 := makeMatchPayload(t, client, team, scorer, nil)
	payload2["client_uuid"] = uuid.New().String()
	raw2, err := json.Marshal(payload2)
	if err != nil {
		t.Fatalf("marshal payload2: %v", err)
	}
	inertiaCreate := client.ActingAs(&team).
		WithoutRedirects().
		WithHeader("X-Inertia", "true").
		WithHeader("Accept", "text/html, application/xhtml+xml").
		PostBody("/partidas", "application/json", raw2).
		AssertStatus(http.StatusConflict)
	ctx := client.ActingAs(&team).Context()
	latest, err := tenancy.Query[models.HockeyMatch](ctx, nil).OrderByDesc("id").First(ctx)
	if err != nil {
		t.Fatalf("load latest match: %v", err)
	}
	inertiaCreate.AssertHeader("X-Inertia-Location", fmt.Sprintf("http://example.com/partidas/%d", latest.ID))

	// 6. Null client_uuid is never deduplicated.
	payloadNullA := makeMatchPayload(t, client, team, scorer, nil)
	payloadNullB := makeMatchPayload(t, client, team, scorer, nil)
	client.ActingAs(&team).PostJSON("/partidas", payloadNullA).AssertCreated()
	client.ActingAs(&team).PostJSON("/partidas", payloadNullB).AssertCreated()

	if cnt, err := tenancy.Query[models.HockeyMatch](ctx, nil).Count(ctx); err != nil || cnt != 4 {
		t.Fatalf("total matches = %d, err = %v, want 4", cnt, err)
	}
}

func TestMatchStoreClientUUIDRaceConditionViaHook(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_URL": "http://127.0.0.1:8000",
	}))
	team := client.Create(factories.User)
	scorer := client.Create(factories.Player.For("user", team))

	uuidStr := uuid.New().String()
	parsedUUID := uuid.MustParse(uuidStr)
	payload := makeMatchPayload(t, client, team, scorer, nil)
	payload["client_uuid"] = uuidStr

	var raceTriggered bool
	var concurrentMatch models.HockeyMatch
	matches.SetBeforeStoreTransactionHook(func(ctx context.Context) error {
		if raceTriggered {
			return nil
		}
		raceTriggered = true
		now := time.Now().UTC()
		started := now.Add(-20 * time.Minute)
		concurrentMatch = models.HockeyMatch{
			ClientUUID: &parsedUUID,
			HomeScore:  1,
			AwayScore:  0,
			Settings: db.JSON[models.MatchSettings]{V: models.MatchSettings{
				Minutes:          10,
				Periods:          2,
				RestSeconds:      120,
				CountdownSeconds: 5,
			}},
			Roster: db.JSON[models.MatchRoster]{V: models.MatchRoster{
				Home: models.RosterTeam{Name: "Verdes", Color: "#166534"},
				Away: models.RosterTeam{Name: "Azuis", Color: "#2563eb"},
			}},
			StartedAt:  &started,
			FinishedAt: &now,
		}
		return tenancy.Create(ctx, &concurrentMatch)
	})
	t.Cleanup(func() { matches.SetBeforeStoreTransactionHook(nil) })

	wantURL := fmt.Sprintf("http://127.0.0.1:8000/partidas/%d", 1) // ID asserted dynamically below
	_ = wantURL

	res := client.ActingAs(&team).
		PostJSON("/partidas", payload).
		AssertOK().
		AssertJSONPath("duplicate", true)

	if !raceTriggered || concurrentMatch.ID == 0 {
		t.Fatalf("race hook did not trigger: triggered=%v id=%d", raceTriggered, concurrentMatch.ID)
	}
	res.AssertJSONPath("id", float64(concurrentMatch.ID)).
		AssertJSONPath("url", fmt.Sprintf("http://example.com/partidas/%d", concurrentMatch.ID))

	ctx := client.ActingAs(&team).Context()
	cnt, err := tenancy.Query[models.HockeyMatch](ctx, func(q *tenancy.Filter[models.HockeyMatch]) *tenancy.Filter[models.HockeyMatch] {
		return q.WhereEq("client_uuid", parsedUUID)
	}).Count(ctx)
	if err != nil || cnt != 1 {
		t.Fatalf("matches for uuid count = %d, err = %v, want 1", cnt, err)
	}
}

func TestMatchStoreTransactionAtomicityRollbackOnMidFailure(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	scorer := client.Create(factories.Player.For("user", team))
	payload := makeMatchPayload(t, client, team, scorer, nil)
	payload["client_uuid"] = uuid.New().String()

	matches.SetAfterMatchCreateInTxHook(func(_ context.Context, _ models.HockeyMatch) error {
		return errors.New("injected tx failure after match insert")
	})
	t.Cleanup(func() { matches.SetAfterMatchCreateInTxHook(nil) })

	client.ActingAs(&team).
		PostJSON("/partidas", payload).
		AssertServerError()

	ctx := client.ActingAs(&team).Context()
	if cnt, err := tenancy.Query[models.HockeyMatch](ctx, nil).Count(ctx); err != nil || cnt != 0 {
		t.Fatalf("matches count after rollback = %d, err = %v, want 0", cnt, err)
	}
	if cnt, err := tenancy.Query[models.Goal](ctx, nil).Count(ctx); err != nil || cnt != 0 {
		t.Fatalf("goals count after rollback = %d, err = %v, want 0", cnt, err)
	}
	if cnt, err := tenancy.Query[models.MatchPlayer](ctx, nil).Count(ctx); err != nil || cnt != 0 {
		t.Fatalf("match_players count after rollback = %d, err = %v, want 0", cnt, err)
	}
}

func TestMatchStoreLargeRealisticPayloadWithinBodyLimit(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	scorer := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Goleador Maratonista"
		p.JerseyNumber = 99
	})
	assist := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Assistente Maratonista"
		p.JerseyNumber = 98
	})
	payload := makeMatchPayload(t, client, team, scorer, &assist)

	baseTime := time.Date(2026, 11, 20, 22, 0, 0, 0, time.UTC)
	timeline := make([]any, 0, 200)
	for i := range 200 {
		evType := "pause"
		if i == 0 {
			evType = "start"
		} else if i == 199 {
			evType = "finish"
		} else if i%2 == 0 {
			evType = "resume"
		}
		timeline = append(timeline, map[string]any{
			"at":              baseTime.Add(time.Duration(i) * 3 * time.Second).Format(time.RFC3339),
			"type":            evType,
			"period":          (i % 2) + 1,
			"elapsed_seconds": i * 3,
		})
	}

	goals := make([]any, 0, 30)
	for i := range 30 {
		goals = append(goals, map[string]any{
			"id":                fmt.Sprintf("gol-%d", i+1),
			"team":              "home",
			"scorer_id":         scorer.ID,
			"scorer_name":       scorer.Name,
			"assist_id":         assist.ID,
			"assist_name":       assist.Name,
			"period":            (i % 2) + 1,
			"elapsed_seconds":   (i + 1) * 15,
			"remaining_seconds": 600 - (i+1)*15,
			"recorded_at":       baseTime.Add(time.Duration(i+1) * 15 * time.Second).Format(time.RFC3339),
		})
	}
	payload["home_score"] = 30
	payload["away_score"] = 0
	payload["timeline"] = timeline
	payload["goals"] = goals

	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal large payload: %v", err)
	}
	t.Logf("Realistic 200-event + 30-goal payload size = %d bytes (limit = %d bytes)", len(raw), 4<<20)
	if len(raw) >= 4<<20 {
		t.Fatalf("payload %d exceeds 4 MiB limit", len(raw))
	}

	client.ActingAs(&team).
		WithHeader("Accept", "application/json").
		PostBody("/partidas", "application/json", raw).
		AssertCreated()

	ctx := client.ActingAs(&team).Context()
	if cnt, err := tenancy.Query[models.Goal](ctx, nil).Count(ctx); err != nil || cnt != 30 {
		t.Fatalf("saved goals = %d, err = %v, want 30", cnt, err)
	}
}

func TestMatchDestroyDeletesMatchGoalsMatchPlayersAndUpdatesStatsAndProtectsCrossTenant(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	scorer := client.Create(factories.Player.For("user", owner), func(p *models.Player) {
		p.Name = "Goleador"
		p.JerseyNumber = 10
	})
	assist := client.Create(factories.Player.For("user", owner), func(p *models.Player) {
		p.Name = "Assistente"
		p.JerseyNumber = 12
	})
	payload := makeMatchPayload(t, client, owner, scorer, &assist)
	goal0 := payload["goals"].([]any)[0].(map[string]any)
	goal0["assist_id"] = assist.ID
	goal0["assist_name"] = assist.Name

	created := client.ActingAs(&owner).PostJSON("/partidas", payload).AssertCreated().JSON[struct {
		ID int64 `json:"id"`
	}]()

	before := client.ActingAs(&owner).Get("/estatisticas").AssertOK().Prop[[]map[string]any]("players")
	beforeByID := map[int64]map[string]any{}
	for _, r := range before {
		beforeByID[int64(r["id"].(float64))] = r
	}
	if int(beforeByID[scorer.ID]["goals"].(float64)) != 1 || int(beforeByID[scorer.ID]["points"].(float64)) != 1 {
		t.Fatalf("unexpected scorer stats before delete: %v", beforeByID[scorer.ID])
	}
	if int(beforeByID[assist.ID]["assists"].(float64)) != 1 || int(beforeByID[assist.ID]["points"].(float64)) != 1 {
		t.Fatalf("unexpected assist stats before delete: %v", beforeByID[assist.ID])
	}

	// Cross-tenant and guest protection before owner delete.
	other := client.Create(factories.User)
	client.ActingAs(&other).Delete(fmt.Sprintf("/partidas/%d", created.ID)).AssertNotFound()

	ownerCtx := client.ActingAs(&owner).Context()
	if _, err := tenancy.FindByID[models.HockeyMatch](ownerCtx, created.ID); err != nil {
		t.Fatalf("match should still exist after foreign delete attempt: %v", err)
	}
	client.WithoutRedirects().Delete(fmt.Sprintf("/partidas/%d", created.ID)).AssertRedirect("/login")

	// Owner delete removes match, goals, match_players, and resets stats.
	client.ActingAs(&owner).
		WithoutRedirects().
		Delete(fmt.Sprintf("/partidas/%d", created.ID)).
		AssertRedirect("/partidas").
		AssertSessionHas("success", rules.MatchDeletedMessage)

	if _, err := tenancy.FindByID[models.HockeyMatch](ownerCtx, created.ID); !db.IsNotFound(err) {
		t.Fatalf("expected match not found after delete, got %v", err)
	}
	if cnt, err := tenancy.Query[models.Goal](ownerCtx, func(q *tenancy.Filter[models.Goal]) *tenancy.Filter[models.Goal] {
		return q.WhereEq("match_id", created.ID)
	}).Count(ownerCtx); err != nil || cnt != 0 {
		t.Fatalf("goals after delete = %d, err = %v, want 0", cnt, err)
	}
	if cnt, err := tenancy.Query[models.MatchPlayer](ownerCtx, func(q *tenancy.Filter[models.MatchPlayer]) *tenancy.Filter[models.MatchPlayer] {
		return q.WhereEq("match_id", created.ID)
	}).Count(ownerCtx); err != nil || cnt != 0 {
		t.Fatalf("match_players after delete = %d, err = %v, want 0", cnt, err)
	}

	after := client.ActingAs(&owner).Get("/estatisticas").AssertOK().Prop[[]map[string]any]("players")
	afterByID := map[int64]map[string]any{}
	for _, r := range after {
		afterByID[int64(r["id"].(float64))] = r
	}
	if int(afterByID[scorer.ID]["goals"].(float64)) != 0 || int(afterByID[scorer.ID]["points"].(float64)) != 0 ||
		int(afterByID[assist.ID]["assists"].(float64)) != 0 || int(afterByID[assist.ID]["points"].(float64)) != 0 {
		t.Fatalf("stats did not reset to 0 after delete: scorer=%v assist=%v", afterByID[scorer.ID], afterByID[assist.ID])
	}
}

func TestMatchIndexFormatsDisplayTimezoneAndOrdersDesc(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	scorer := client.Create(factories.Player.For("user", team))

	payloadOld := makeMatchPayload(t, client, team, scorer, nil)
	payloadOld["started_at"] = "2026-11-19T00:05:00Z"
	payloadOld["finished_at"] = "2026-11-19T00:30:00Z"
	oldRes := client.ActingAs(&team).PostJSON("/partidas", payloadOld).AssertCreated().JSON[struct {
		ID int64 `json:"id"`
	}]()

	payloadNew := makeMatchPayload(t, client, team, scorer, nil)
	payloadNew["started_at"] = "2026-11-20T00:05:00Z"
	payloadNew["finished_at"] = "2026-11-20T00:30:00Z"
	newRes := client.ActingAs(&team).PostJSON("/partidas", payloadNew).AssertCreated().JSON[struct {
		ID int64 `json:"id"`
	}]()

	ctx := client.ActingAs(&team).Context()
	oldMatch, err := tenancy.FindByID[models.HockeyMatch](ctx, oldRes.ID)
	if err != nil || oldMatch.FinishedAt == nil || oldMatch.FinishedAt.UTC().Format("2006-01-02 15:04:05") != "2026-11-19 00:30:00" {
		t.Fatalf("unexpected stored UTC finished_at: %+v err=%v", oldMatch.FinishedAt, err)
	}

	client.ActingAs(&team).
		Get("/partidas").
		AssertOK().
		AssertInertia("matches/Index").
		AssertProp("matches.0.id", newRes.ID).
		AssertProp("matches.0.finished_at", "19/11/2026 21:30").
		AssertProp("matches.1.id", oldRes.ID).
		AssertProp("matches.1.finished_at", "18/11/2026 21:30").
		AssertProp("matches.1.goals_count", 1).
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("matches", 2).Etc()
		})
}

func TestMatchShowPlayerStatsOrderingEdgeCasesAndZeroGoals(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	alpha := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Alpha"
		p.JerseyNumber = 7
		p.Level = numeric.MustParse("3.0")
	})
	bravo := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Bravo"
		p.JerseyNumber = 11
		p.Level = numeric.MustParse("3.0")
	})
	charlie := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Charlie"
		p.JerseyNumber = 23
		p.Level = numeric.MustParse("3.0")
	})
	awayScorer := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Visitante Artilheiro"
		p.JerseyNumber = 99
		p.Level = numeric.MustParse("2.0")
	})

	payload := map[string]any{
		"started_at":  "2026-11-19T00:05:00Z",
		"finished_at": "2026-11-19T00:30:00Z",
		"home_score":  3,
		"away_score":  1,
		"settings": map[string]any{
			"minutes": 10, "periods": 2, "rest_seconds": 120, "countdown_seconds": 5,
		},
		"roster": map[string]any{
			"home": map[string]any{
				"name":    "Verdes",
				"color":   "#166534",
				"players": []any{matchSnakePlayer(alpha), matchSnakePlayer(bravo), matchSnakePlayer(charlie)},
			},
			"away": map[string]any{
				"name":    "Azuis",
				"color":   "#2563eb",
				"players": []any{matchSnakePlayer(awayScorer)},
			},
		},
		"timeline": []any{
			map[string]any{"at": "2026-11-19T00:05:00Z", "type": "start", "period": 1, "elapsed_seconds": 0},
			map[string]any{"at": "2026-11-19T00:30:00Z", "type": "finish", "period": 2, "elapsed_seconds": 600},
		},
		"goals": []any{
			map[string]any{
				"id": "gol-1", "team": "home",
				"scorer_id": bravo.ID, "scorer_name": bravo.Name,
				"assist_id": alpha.ID, "assist_name": alpha.Name,
				"period": 1, "elapsed_seconds": 30, "remaining_seconds": 570,
				"recorded_at": "2026-11-19T00:06:00Z",
			},
			map[string]any{
				"id": "gol-2", "team": "home",
				"scorer_id": bravo.ID, "scorer_name": bravo.Name,
				"assist_id": charlie.ID, "assist_name": charlie.Name,
				"period": 1, "elapsed_seconds": 90, "remaining_seconds": 510,
				"recorded_at": "2026-11-19T00:10:00Z",
			},
			map[string]any{
				"id": "gol-3", "team": "home",
				"scorer_id": alpha.ID, "scorer_name": alpha.Name,
				"assist_id": charlie.ID, "assist_name": charlie.Name,
				"period": 2, "elapsed_seconds": 120, "remaining_seconds": 480,
				"recorded_at": "2026-11-19T00:20:00Z",
			},
			map[string]any{
				"id": "gol-4", "team": "away",
				"scorer_id": awayScorer.ID, "scorer_name": awayScorer.Name,
				"assist_id": nil, "assist_name": nil,
				"period": 2, "elapsed_seconds": 200, "remaining_seconds": 400,
				"recorded_at": "2026-11-19T00:25:00Z",
			},
		},
	}

	created := client.ActingAs(&team).PostJSON("/partidas", payload).AssertCreated().JSON[struct {
		ID int64 `json:"id"`
	}]()

	show := client.ActingAs(&team).
		Get(fmt.Sprintf("/partidas/%d", created.ID)).
		AssertOK().
		AssertInertia("matches/Show").
		AssertProp("match.finished_at", "18/11/2026 21:30").
		AssertProp("match.timeline.0.at", "21:05:00").
		AssertProp("goals.0.recorded_at", "21:06").
		AssertProp("public_link.enabled", false).
		AssertProp("public_link.url", nil).
		AssertProp("player_stats.home.0.name", "Bravo").
		AssertProp("player_stats.home.0.jersey_number", 11).
		AssertProp("player_stats.home.0.goals", 2).
		AssertProp("player_stats.home.0.assists", 0).
		AssertProp("player_stats.home.0.points", 2).
		AssertProp("player_stats.home.1.name", "Alpha").
		AssertProp("player_stats.home.1.jersey_number", 7).
		AssertProp("player_stats.home.1.goals", 1).
		AssertProp("player_stats.home.1.assists", 1).
		AssertProp("player_stats.home.1.points", 2).
		AssertProp("player_stats.home.2.name", "Charlie").
		AssertProp("player_stats.home.2.jersey_number", 23).
		AssertProp("player_stats.home.2.goals", 0).
		AssertProp("player_stats.home.2.assists", 2).
		AssertProp("player_stats.home.2.points", 2).
		AssertProp("player_stats.away.0.name", "Visitante Artilheiro").
		AssertProp("player_stats.away.0.jersey_number", 99).
		AssertProp("player_stats.away.0.goals", 1).
		AssertProp("player_stats.away.0.assists", 0).
		AssertProp("player_stats.away.0.points", 1)

	show.AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("player_stats.home", 3).
			Count("player_stats.away", 1).
			Etc()
	})
	assertMatchPropsHaveNoPrivateData(t, map[string]any{
		"match":        show.Prop[any]("match"),
		"goals":        show.Prop[any]("goals"),
		"player_stats": show.Prop[any]("player_stats"),
		"public_link":  show.Prop[any]("public_link"),
	})

	// Edge case: removed player (scorer_id null and blank name) renders "Jogador removido".
	ctx := client.ActingAs(&team).Context()
	if _, err := tenancy.UpdateWhere[models.Goal](ctx, func(q *tenancy.Filter[models.Goal]) *tenancy.Filter[models.Goal] {
		return q.WhereEq("match_id", created.ID).WhereEq("team", "away")
	}, db.Values{
		"scorer_id":   nil,
		"scorer_name": "   ",
	}); err != nil {
		t.Fatalf("update away goal blank scorer: %v", err)
	}
	client.ActingAs(&team).
		Get(fmt.Sprintf("/partidas/%d", created.ID)).
		AssertOK().
		AssertProp("player_stats.away.0.name", "Jogador removido").
		AssertProp("player_stats.away.0.goals", 1).
		AssertProp("goals.3.scorer_name", "Jogador removido")

	// Edge case: 0x0 match with 0 goals returns empty player_stats lists.
	zeroPayload := makeMatchPayload(t, client, team, alpha, &bravo)
	zeroPayload["home_score"] = 0
	zeroPayload["away_score"] = 0
	zeroPayload["goals"] = []any{}
	zeroCreated := client.ActingAs(&team).PostJSON("/partidas", zeroPayload).AssertCreated().JSON[struct {
		ID int64 `json:"id"`
	}]()
	client.ActingAs(&team).
		Get(fmt.Sprintf("/partidas/%d", zeroCreated.ID)).
		AssertOK().
		AssertInertia("matches/Show").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("goals", 0).
				Count("player_stats.home", 0).
				Count("player_stats.away", 0).
				Etc()
		})
}

func TestMatchStoreAcceptsOwnArchivedPlayerPreservingLinkAndStats(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	archivedScorer := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Artilheiro Arquivado"
		p.JerseyNumber = 77
	})
	archivedAssist := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Assistente Arquivado"
		p.JerseyNumber = 88
		p.Level = numeric.MustParse("3.0")
	})

	payload := makeMatchPayload(t, client, team, archivedScorer, &archivedAssist)
	goal0 := payload["goals"].([]any)[0].(map[string]any)
	goal0["assist_id"] = archivedAssist.ID
	goal0["assist_name"] = archivedAssist.Name

	ctx := client.ActingAs(&team).Context()
	now := time.Now().UTC()
	for _, pid := range []int64{archivedScorer.ID, archivedAssist.ID} {
		if _, err := tenancy.Update[models.Player](ctx, pid, db.Values{
			"archived_at": now,
			"present":     false,
		}); err != nil {
			t.Fatalf("archive player %d: %v", pid, err)
		}
	}

	client.ActingAs(&team).PostJSON("/partidas", payload).AssertCreated()

	goal, err := tenancy.Query[models.Goal](ctx, nil).OrderByDesc("id").First(ctx)
	if err != nil {
		t.Fatalf("load goal: %v", err)
	}
	if goal.ScorerID == nil || *goal.ScorerID != archivedScorer.ID || goal.AssistID == nil || *goal.AssistID != archivedAssist.ID {
		t.Fatalf("expected archived IDs preserved: %+v", goal)
	}
	if goal.ScorerName != "Artilheiro Arquivado" || goal.AssistName == nil || *goal.AssistName != "Assistente Arquivado" {
		t.Fatalf("unexpected names on goal: %+v", goal)
	}

	stats := client.ActingAs(&team).Get("/estatisticas").AssertOK().Prop[[]map[string]any]("players")
	byID := map[int64]map[string]any{}
	for _, row := range stats {
		byID[int64(row["id"].(float64))] = row
	}
	if int(byID[archivedScorer.ID]["goals"].(float64)) != 1 || int(byID[archivedScorer.ID]["games"].(float64)) != 1 ||
		int(byID[archivedAssist.ID]["assists"].(float64)) != 1 || int(byID[archivedAssist.ID]["games"].(float64)) != 1 {
		t.Fatalf("unexpected archived stats: scorer=%v assist=%v", byID[archivedScorer.ID], byID[archivedAssist.ID])
	}
}

func TestMatchStoreAcceptsNonexistentPlayerIDWithNullIDAndRosterName(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	activePlayer := client.Create(factories.Player.For("user", team))
	payload := makeMatchPayload(t, client, team, activePlayer, nil)

	const removedScorerID = int64(999991)
	const removedAssistID = int64(999992)

	payload["roster"].(map[string]any)["home"].(map[string]any)["players"] = []any{
		map[string]any{"id": removedScorerID, "name": "Goleador Removido", "jersey_number": 91, "level": 4.0, "photo_url": nil},
		map[string]any{"id": removedAssistID, "name": "Passador Removido", "jersey_number": 92, "level": 3.0, "photo_url": nil},
	}
	goal0 := payload["goals"].([]any)[0].(map[string]any)
	goal0["scorer_id"] = removedScorerID
	goal0["scorer_name"] = "Nome Antigo Gol"
	goal0["assist_id"] = removedAssistID
	goal0["assist_name"] = "Nome Antigo Passe"

	created := client.ActingAs(&team).PostJSON("/partidas", payload).AssertCreated().JSON[struct {
		ID int64 `json:"id"`
	}]()

	ctx := client.ActingAs(&team).Context()
	goal, err := tenancy.Query[models.Goal](ctx, func(q *tenancy.Filter[models.Goal]) *tenancy.Filter[models.Goal] {
		return q.WhereEq("match_id", created.ID)
	}).First(ctx)
	if err != nil {
		t.Fatalf("load goal: %v", err)
	}
	if goal.ScorerID != nil || goal.AssistID != nil || goal.ScorerName != "Goleador Removido" || goal.AssistName == nil || *goal.AssistName != "Passador Removido" {
		t.Fatalf("unexpected orphan goal saved: %+v", goal)
	}

	client.ActingAs(&team).
		Get(fmt.Sprintf("/partidas/%d", created.ID)).
		AssertOK().
		AssertInertia("matches/Show").
		AssertProp("goals.0.scorer_name", "Goleador Removido").
		AssertProp("goals.0.assist_name", "Passador Removido").
		AssertProp("player_stats.home.0.name", "Goleador Removido").
		AssertProp("player_stats.home.0.goals", 1).
		AssertProp("player_stats.home.1.name", "Passador Removido").
		AssertProp("player_stats.home.1.assists", 1)

	stats := client.ActingAs(&team).Get("/estatisticas").AssertOK().Prop[[]map[string]any]("players")
	byName := map[string]map[string]any{}
	for _, r := range stats {
		byName[r["name"].(string)] = r
	}
	if int(byName["Goleador Removido"]["goals"].(float64)) != 1 || int(byName["Passador Removido"]["assists"].(float64)) != 1 {
		t.Fatalf("unexpected orphan stats: scorer=%v assist=%v", byName["Goleador Removido"], byName["Passador Removido"])
	}
}

func TestMatchStoreRelinksByUniqueNormalizedNameAndLeavesAmbiguousNull(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	recreatedAndre := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "André"
		p.JerseyNumber = 10
		p.Level = numeric.MustParse("4.5")
	})
	archivedNow := time.Now().UTC()
	archivedUnique := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Garçom Veterano"
		p.JerseyNumber = 8
		p.Level = numeric.MustParse("4.0")
		p.ArchivedAt = &archivedNow
		p.Present = false
	})
	_ = client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Pedro"
		p.JerseyNumber = 20
		p.Level = numeric.MustParse("3.0")
	})
	_ = client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "PEDRO"
		p.JerseyNumber = 21
		p.Level = numeric.MustParse("3.0")
	})

	payload := makeMatchPayload(t, client, team, recreatedAndre, nil)
	const (
		deletedAndreOldID  = int64(999101)
		deletedGarcomOldID = int64(999102)
		deletedPedroOldID  = int64(999103)
	)
	payload["home_score"] = 1
	payload["away_score"] = 1
	payload["roster"].(map[string]any)["home"].(map[string]any)["players"] = []any{
		map[string]any{"id": deletedAndreOldID, "name": "  ANDRE  ", "jersey_number": 10, "level": 4.5, "photo_url": nil},
		map[string]any{"id": deletedGarcomOldID, "name": "garcom   veterano", "jersey_number": 8, "level": 4.0, "photo_url": nil},
	}
	payload["roster"].(map[string]any)["away"].(map[string]any)["players"] = []any{
		map[string]any{"id": deletedPedroOldID, "name": "Pedro", "jersey_number": 20, "level": 3.0, "photo_url": nil},
	}
	now := time.Now().UTC()
	payload["goals"] = []any{
		map[string]any{
			"id": "g-relinked", "team": "home",
			"scorer_id": deletedAndreOldID, "scorer_name": "  ANDRE  ",
			"assist_id": deletedGarcomOldID, "assist_name": "garcom   veterano",
			"period": 1, "elapsed_seconds": 40, "remaining_seconds": 560,
			"recorded_at": now.Add(-15 * time.Minute).Format(time.RFC3339),
		},
		map[string]any{
			"id": "g-ambiguous", "team": "away",
			"scorer_id": deletedPedroOldID, "scorer_name": "Pedro",
			"assist_id": nil, "assist_name": nil,
			"period": 2, "elapsed_seconds": 120, "remaining_seconds": 480,
			"recorded_at": now.Add(-10 * time.Minute).Format(time.RFC3339),
		},
	}

	created := client.ActingAs(&team).PostJSON("/partidas", payload).AssertCreated().JSON[struct {
		ID int64 `json:"id"`
	}]()

	ctx := client.ActingAs(&team).Context()
	homeGoal, err := tenancy.Query[models.Goal](ctx, func(q *tenancy.Filter[models.Goal]) *tenancy.Filter[models.Goal] {
		return q.WhereEq("match_id", created.ID).WhereEq("team", "home")
	}).First(ctx)
	if err != nil {
		t.Fatalf("load home goal: %v", err)
	}
	awayGoal, err := tenancy.Query[models.Goal](ctx, func(q *tenancy.Filter[models.Goal]) *tenancy.Filter[models.Goal] {
		return q.WhereEq("match_id", created.ID).WhereEq("team", "away")
	}).First(ctx)
	if err != nil {
		t.Fatalf("load away goal: %v", err)
	}

	if homeGoal.ScorerID == nil || *homeGoal.ScorerID != recreatedAndre.ID ||
		homeGoal.AssistID == nil || *homeGoal.AssistID != archivedUnique.ID ||
		awayGoal.ScorerID != nil {
		t.Fatalf("unexpected relinked goals: home=%+v away=%+v", homeGoal, awayGoal)
	}

	mps, err := tenancy.Query[models.MatchPlayer](ctx, func(q *tenancy.Filter[models.MatchPlayer]) *tenancy.Filter[models.MatchPlayer] {
		return q.WhereEq("match_id", created.ID)
	}).Get(ctx)
	if err != nil || len(mps) != 3 {
		t.Fatalf("load match_players: len=%d err=%v", len(mps), err)
	}
	var foundAndre, foundGarcom, foundAmbiguousAwayNull bool
	for _, mp := range mps {
		if mp.PlayerID != nil && *mp.PlayerID == recreatedAndre.ID {
			foundAndre = true
		}
		if mp.PlayerID != nil && *mp.PlayerID == archivedUnique.ID {
			foundGarcom = true
		}
		if mp.Team == "away" && mp.PlayerID == nil {
			foundAmbiguousAwayNull = true
		}
	}
	if !foundAndre || !foundGarcom || !foundAmbiguousAwayNull {
		t.Fatalf("unexpected match_players relink results: %+v", mps)
	}
}

func TestMatchStoreRejectsForeignPlayerIDActiveOrArchivedWith422Roster(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	mine := client.Create(factories.Player.For("user", team))
	otherTeam := client.Create(factories.User)
	foreignPlayer := client.Create(factories.Player.For("user", otherTeam))

	// Foreign active player rejected.
	payload := makeMatchPayload(t, client, team, mine, nil)
	payload["roster"].(map[string]any)["away"].(map[string]any)["players"].([]any)[0].(map[string]any)["id"] = foreignPlayer.ID
	client.ActingAs(&team).
		PostJSON("/partidas", payload).
		AssertUnprocessable().
		AssertInvalid("roster")

	// Foreign archived player also rejected.
	otherCtx := client.ActingAs(&otherTeam).Context()
	if _, err := tenancy.Update[models.Player](otherCtx, foreignPlayer.ID, db.Values{
		"archived_at": time.Now().UTC(),
		"present":     false,
	}); err != nil {
		t.Fatalf("archive foreign player: %v", err)
	}
	payload2 := makeMatchPayload(t, client, team, mine, nil)
	payload2["roster"].(map[string]any)["away"].(map[string]any)["players"].([]any)[0].(map[string]any)["id"] = foreignPlayer.ID
	client.ActingAs(&team).
		PostJSON("/partidas", payload2).
		AssertUnprocessable().
		AssertInvalid("roster")

	ownerCtx := client.ActingAs(&team).Context()
	if cnt, err := tenancy.Query[models.HockeyMatch](ownerCtx, nil).Count(ownerCtx); err != nil || cnt != 0 {
		t.Fatalf("owner matches count = %d, err = %v, want 0", cnt, err)
	}
}

func TestMatchPendingScreenRendersAuthenticated(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)

	client.WithoutRedirects().Get("/partidas/pendentes").AssertRedirect("/login")
	client.ActingAs(&team).
		Get("/partidas/pendentes").
		AssertOK().
		AssertInertia("matches/Pending")
}

func TestMatchStoreTimelineLimitAndFieldsLimit(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	scorer := client.Create(factories.Player.For("user", team))

	buildTimeline := func(n int, withDetails bool) []any {
		evTime := time.Date(2026, 5, 10, 20, 0, 0, 0, time.UTC).Format(time.RFC3339)
		events := make([]any, n)
		for i := range n {
			ev := map[string]any{
				"at":              evTime,
				"type":            "pause",
				"period":          1,
				"elapsed_seconds": i,
			}
			if withDetails {
				ev["details"] = map[string]any{
					"motivo": "pausa",
				}
			}
			events[i] = ev
		}
		return events
	}

	buildMaxCeilingPayload := func(timelineLen int) map[string]any {
		baseTime := time.Date(2026, 5, 10, 20, 0, 0, 0, time.UTC)
		homePlayers := make([]any, 100)
		homePlayers[0] = map[string]any{
			"id": scorer.ID, "name": scorer.Name, "jersey_number": scorer.JerseyNumber, "level": 3, "photo_url": nil,
		}
		for i := 1; i < 100; i++ {
			homePlayers[i] = map[string]any{
				"id":            int64(100000 + i),
				"name":          fmt.Sprintf("Home %d", i),
				"jersey_number": i + 10,
				"level":         3,
				"photo_url":     nil,
			}
		}

		awayPlayers := make([]any, 100)
		for i := range 100 {
			awayPlayers[i] = map[string]any{
				"id":            int64(200000 + i),
				"name":          fmt.Sprintf("Away %d", i),
				"jersey_number": i + 10,
				"level":         3,
				"photo_url":     nil,
			}
		}

		goals := make([]any, 500)
		for i := range 250 {
			goals[i] = map[string]any{
				"id":                fmt.Sprintf("gh-%d", i),
				"team":              "home",
				"scorer_id":         scorer.ID,
				"scorer_name":       scorer.Name,
				"assist_id":         nil,
				"assist_name":       nil,
				"period":            1,
				"elapsed_seconds":   i,
				"remaining_seconds": 600 - i,
				"recorded_at":       baseTime.Add(time.Duration(i) * time.Second).Format(time.RFC3339),
			}
		}
		for i := range 250 {
			goals[250+i] = map[string]any{
				"id":                fmt.Sprintf("ga-%d", i),
				"team":              "away",
				"scorer_id":         int64(200000),
				"scorer_name":       "Away 0",
				"assist_id":         nil,
				"assist_name":       nil,
				"period":            2,
				"elapsed_seconds":   i,
				"remaining_seconds": 600 - i,
				"recorded_at":       baseTime.Add(time.Duration(300+i) * time.Second).Format(time.RFC3339),
			}
		}

		payload := makeMatchPayload(t, client, team, scorer, nil)
		payload["home_score"] = 250
		payload["away_score"] = 250
		payload["roster"].(map[string]any)["home"].(map[string]any)["players"] = homePlayers
		payload["roster"].(map[string]any)["away"].(map[string]any)["players"] = awayPlayers
		payload["goals"] = goals
		payload["timeline"] = buildTimeline(timelineLen, true)
		return payload
	}

	// 2000 events with details (1 key, 7 fields/event) + 500 goals + 2x100 players -> 20737 fields < 22000 -> 201 Created.
	client.ActingAs(&team).
		PostJSON("/partidas", buildMaxCeilingPayload(2000)).
		AssertCreated()

	// 2001 events rejected by rules.MaxItems(2000) with 422 pt-BR.
	overTimelinePayload := makeMatchPayload(t, client, team, scorer, nil)
	overTimelinePayload["timeline"] = buildTimeline(2001, true)
	overTimelineRes := client.ActingAs(&team).
		PostJSON("/partidas", overTimelinePayload).
		AssertUnprocessable().
		AssertInvalid("timeline")
	var errBody struct {
		Errors map[string][]string `json:"errors"`
	}
	if err := json.Unmarshal([]byte(overTimelineRes.Body), &errBody); err != nil {
		t.Fatalf("unmarshal 422 body: %v", err)
	}
	if len(errBody.Errors["timeline"]) == 0 || !containsAll(errBody.Errors["timeline"][0], "2000") {
		t.Fatalf("expected pt-BR MaxItems(2000) message on timeline, got %v", errBody.Errors["timeline"])
	}

	// Over matchStoreLimits.Fields (22000): 3200 events × 7 fields/event = 22400+ fields -> 413 Request Entity Too Large.
	overFieldsPayload := makeMatchPayload(t, client, team, scorer, nil)
	overFieldsPayload["timeline"] = buildTimeline(3200, true)
	client.ActingAs(&team).
		PostJSON("/partidas", overFieldsPayload).
		AssertStatus(http.StatusRequestEntityTooLarge)
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}
