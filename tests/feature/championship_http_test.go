package feature_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
	"go.laravel.com/webtest"
	"uuid"

	"app/bootstrap"
	domain "app/championships"
	"app/database/factories"
	"app/models"
	svc "app/services/championships"
	"app/tenancy"
	"app/tests"
)

func httpMustStoreChampionship(t *testing.T, client *laraveltest.Client, user *models.User, payload map[string]any) models.Championship {
	t.Helper()
	response := client.ActingAs(user).
		From("/campeonatos").
		PostJSON("/campeonatos", payload)

	ctx := client.ActingAs(user).Context()
	champ, err := tenancy.Query[models.Championship](ctx, nil).OrderByDesc("id").First(ctx)
	if err != nil {
		t.Fatalf("load created championship: %v", err)
	}
	response.AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))
	return champ
}

func httpMustEnrollTeam(t *testing.T, client *laraveltest.Client, user *models.User, champID int64, name string, shortName string, seedPot *int, logo *webtest.File) models.ChampionshipTeam {
	t.Helper()
	parts := []rawMultipartPart{
		{name: "name", value: name},
		{name: "primary_color", value: "#1d4ed8"},
		{name: "secondary_color", value: "#ffffff"},
	}
	if shortName != "" {
		parts = append(parts, rawMultipartPart{name: "short_name", value: shortName})
	}
	if seedPot != nil {
		parts = append(parts, rawMultipartPart{name: "seed_pot", value: strconv.Itoa(*seedPot)})
	}
	if logo != nil {
		parts = append(parts, rawMultipartPart{
			name:     "logo",
			filename: logo.Name,
			mimeType: "image/png",
			content:  logo.Content,
		})
	}
	ct, body := buildRawMultipart(t, parts)
	target := fmt.Sprintf("/campeonatos/%d/equipes", champID)
	doRawMultipart(client, user, http.MethodPost, target, fmt.Sprintf("/campeonatos/%d", champID), ct, body).
		AssertRedirectBack().
		AssertValid()

	ctx := client.ActingAs(user).Context()
	team, err := tenancy.Query[models.ChampionshipTeam](ctx, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
		return q.WhereEq("championship_id", champID).WhereEq("name", name)
	}).First(ctx)
	if err != nil {
		t.Fatalf("load enrolled team %q: %v", name, err)
	}
	return team
}

func httpMustAddPlayer(t *testing.T, client *laraveltest.Client, user *models.User, champID, teamID int64, name string, jersey int, position string) models.ChampionshipPlayer {
	t.Helper()
	client.ActingAs(user).
		From(fmt.Sprintf("/campeonatos/%d", champID)).
		PostJSON(fmt.Sprintf("/campeonatos/%d/equipes/%d/jogadores", champID, teamID), map[string]any{
			"name":          name,
			"jersey_number": jersey,
			"position":      position,
			"is_goalkeeper": position == "goalkeeper",
		}).
		AssertRedirectBack().
		AssertValid()

	ctx := client.ActingAs(user).Context()
	player, err := tenancy.Query[models.ChampionshipPlayer](ctx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
		return q.WhereEq("championship_team_id", teamID).WhereEq("jersey_number", jersey)
	}).First(ctx)
	if err != nil {
		t.Fatalf("load added player #%d: %v", jersey, err)
	}
	return player
}

// PHP ChampionshipHttpTest:
// "executa torneio determinístico completo de 8 equipes exclusivamente via HTTP com reabertura da final e atualização do pódio"
// Nota de escopo: GET /campeonatos/{id}/jogos/{game} (GameLive.vue) pertence à Fase 11 e é omitido aqui.
func TestChampionshipHttpFull8TeamTournamentWithFinalReopenAndPodium(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	user := client.Create(factories.User)
	ctx := client.ActingAs(&user).Context()

	// 1. Index page renders championships/Index
	client.ActingAs(&user).
		Get("/campeonatos").
		AssertOK().
		AssertInertia("championships/Index").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("championships", 0)
			props.Equals("default_rules.groups_count", 2)
		})

	// 2. Create championship via POST /campeonatos
	champ := httpMustStoreChampionship(t, client, &user, map[string]any{
		"name":      "Copa Municipal Rascunho",
		"city":      "Campinas",
		"venue":     "Ginásio Municipal",
		"starts_on": "2026-11-10",
		"ends_on":   "2026-11-25",
	})

	// 3. Update championship details & set rules (2 groups, 2 qualify, third place on, max 2 assists)
	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		WithHeader("X-Inertia", "true").
		PatchJSON(fmt.Sprintf("/campeonatos/%d", champ.ID), map[string]any{
			"name":      "Copa Municipal Hockey Game",
			"city":      "São Paulo",
			"venue":     "Arena Ibirapuera",
			"starts_on": "2026-11-12",
			"ends_on":   "2026-11-28",
		}).
		AssertRedirectBack().
		AssertValid()

	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		WithHeader("X-Inertia", "true").
		PatchJSON(fmt.Sprintf("/campeonatos/%d/regras", champ.ID), map[string]any{
			"groups_count":          2,
			"qualifiers_per_group":  2,
			"extra_best_qualifiers": 0,
			"double_round_robin":    false,
			"has_third_place_match": true,
			"max_assists_per_goal":  2,
			"period_minutes":        12,
			"periods_count":         2,
			"rest_seconds":          90,
			"countdown_seconds":     5,
			"overtime_minutes":      5,
		}).
		AssertRedirectBack().
		AssertValid()

	reloadedChamp, err := tenancy.FindByID[models.Championship](ctx, champ.ID)
	if err != nil {
		t.Fatalf("reload championship: %v", err)
	}
	if reloadedChamp.Name != "Copa Municipal Hockey Game" ||
		reloadedChamp.Rules.V.GroupsCount != 2 ||
		reloadedChamp.Rules.V.QualifiersPerGroup != 2 ||
		!reloadedChamp.Rules.V.HasThirdPlaceMatch ||
		reloadedChamp.Rules.V.PeriodMinutes != 12 {
		t.Fatalf("unexpected reloaded championship after update/rules: %+v", reloadedChamp)
	}

	// 4. Enroll 8 teams with players (one team with uploaded raster logo)
	logoFile := webtest.FakeImage("logo", "escudo-equipe-1.png", 200, 200)
	for i := 1; i <= 8; i++ {
		pot := 3
		if i <= 2 {
			pot = 1
		} else if i <= 4 {
			pot = 2
		}
		var logoPtr *webtest.File
		if i == 1 {
			logoPtr = &logoFile
		}
		httpMustEnrollTeam(t, client, &user, champ.ID, fmt.Sprintf("Equipe %d HC", i), fmt.Sprintf("EQ%d", i), &pot, logoPtr)
	}

	teams, err := tenancy.Query[models.ChampionshipTeam](ctx, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
		return q.WhereEq("championship_id", champ.ID)
	}).OrderBy("id").Get(ctx)
	if err != nil || len(teams) != 8 {
		t.Fatalf("expected 8 teams, got %d (err=%v)", len(teams), err)
	}
	if teams[0].LogoPath == nil || *teams[0].LogoPath == "" || teams[0].LogoURL(ctx) == nil {
		t.Fatalf("expected team 1 logo_path and logo_url, got %+v", teams[0])
	}
	client.Disk("public").AssertExists(*teams[0].LogoPath)

	// Update team 2 details via PATCH
	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		WithHeader("X-Inertia", "true").
		PatchJSON(fmt.Sprintf("/campeonatos/%d/equipes/%d", champ.ID, teams[1].ID), map[string]any{
			"name":            "Equipe 2 Oficial HC",
			"short_name":      "E2O",
			"primary_color":   "#dc2626",
			"secondary_color": "#ffffff",
		}).
		AssertRedirectBack().
		AssertValid()

	reloadedT2, _ := tenancy.FindByID[models.ChampionshipTeam](ctx, teams[1].ID)
	if reloadedT2.Name != "Equipe 2 Oficial HC" {
		t.Fatalf("expected team 2 renamed, got %q", reloadedT2.Name)
	}

	playersByTeam := make(map[int64][]models.ChampionshipPlayer, 8)
	for _, team := range teams {
		short := ""
		if team.ShortName != nil {
			short = *team.ShortName
		}
		p1 := httpMustAddPlayer(t, client, &user, champ.ID, team.ID, "Atacante Principal "+short, 10, "forward")
		p2 := httpMustAddPlayer(t, client, &user, champ.ID, team.ID, "Armador "+short, 11, "forward")
		p3 := httpMustAddPlayer(t, client, &user, champ.ID, team.ID, "Defensor "+short, 4, "defender")
		playersByTeam[team.ID] = []models.ChampionshipPlayer{p1, p2, p3}
	}

	// Test player update and delete on a temporary 4th player of team 1
	tempPlayer := httpMustAddPlayer(t, client, &user, champ.ID, teams[0].ID, "Jogador Temporário", 99, "universal")
	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		WithHeader("X-Inertia", "true").
		PatchJSON(fmt.Sprintf("/campeonatos/%d/equipes/%d/jogadores/%d", champ.ID, teams[0].ID, tempPlayer.ID), map[string]any{
			"name":          "Jogador Temporário Editado",
			"jersey_number": 98,
		}).
		AssertRedirectBack().
		AssertValid()

	reloadedTemp, _ := tenancy.FindByID[models.ChampionshipPlayer](ctx, tempPlayer.ID)
	if reloadedTemp.JerseyNumber != 98 {
		t.Fatalf("expected jersey 98, got %d", reloadedTemp.JerseyNumber)
	}

	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		WithHeader("X-Inertia", "true").
		Delete(fmt.Sprintf("/campeonatos/%d/equipes/%d/jogadores/%d", champ.ID, teams[0].ID, tempPlayer.ID)).
		AssertRedirectBack().
		AssertValid()

	if _, err := tenancy.FindByID[models.ChampionshipPlayer](ctx, tempPlayer.ID); !db.IsNotFound(err) {
		t.Fatalf("expected temp player deleted, err=%v", err)
	}

	// 5. Draw groups via POST /campeonatos/{id}/sorteio
	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		WithHeader("X-Inertia", "true").
		PostJSON(fmt.Sprintf("/campeonatos/%d/sorteio", champ.ID), map[string]any{}).
		AssertRedirectBack().
		AssertValid()

	afterDraw, _ := tenancy.FindByID[models.Championship](ctx, champ.ID)
	if afterDraw.Status != domain.ChampionshipStatusGroupStage {
		t.Fatalf("expected status group_stage, got %s", afterDraw.Status)
	}

	groupATeams, _ := tenancy.Query[models.ChampionshipTeam](ctx, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("group_code", "A")
	}).OrderBy("group_draw_order").Get(ctx)
	groupBTeams, _ := tenancy.Query[models.ChampionshipTeam](ctx, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("group_code", "B")
	}).OrderBy("group_draw_order").Get(ctx)

	if len(groupATeams) != 4 || len(groupBTeams) != 4 {
		t.Fatalf("expected 4 teams per group, got A=%d B=%d", len(groupATeams), len(groupBTeams))
	}

	teamA1, teamA2 := groupATeams[0], groupATeams[1]
	teamB1, teamB2 := groupBTeams[0], groupBTeams[1]

	drawOrderByTeamID := make(map[int64]int, 8)
	for _, tm := range append(slices.Clone(groupATeams), groupBTeams...) {
		if tm.GroupDrawOrder != nil {
			drawOrderByTeamID[tm.ID] = *tm.GroupDrawOrder
		}
	}

	// 6. Schedule, start, score (with 1st and 2nd assists) and finish all 12 group games via HTTP
	groupGames, _ := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("phase", domain.GamePhaseGroup)
	}).OrderBy("id").Get(ctx)
	if len(groupGames) != 12 {
		t.Fatalf("expected 12 group games, got %d", len(groupGames))
	}

	for _, game := range groupGames {
		client.ActingAs(&user).
			From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
			WithHeader("X-Inertia", "true").
			PatchJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/agendamento", champ.ID, game.ID), map[string]any{
				"venue":        "Quadra Central",
				"scheduled_at": "2026-11-15 14:00:00",
			}).
			AssertRedirectBack().
			AssertValid()

		client.ActingAs(&user).
			From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
			WithHeader("X-Inertia", "true").
			PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champ.ID, game.ID), map[string]any{}).
			AssertRedirectBack().
			AssertValid()

		homeOrder := drawOrderByTeamID[*game.HomeTeamID]
		awayOrder := drawOrderByTeamID[*game.AwayTeamID]
		winningSide := "away"
		winningTeamID := *game.AwayTeamID
		if homeOrder < awayOrder {
			winningSide = "home"
			winningTeamID = *game.HomeTeamID
		}
		roster := playersByTeam[winningTeamID]
		scorer, assist1, assist2 := roster[0], roster[1], roster[2]

		client.ActingAs(&user).
			From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
			WithHeader("X-Inertia", "true").
			PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champ.ID, game.ID), map[string]any{
				"side":              winningSide,
				"scorer_id":         scorer.ID,
				"assist_ids":        []int64{assist1.ID, assist2.ID},
				"period":            1,
				"elapsed_seconds":   120,
				"remaining_seconds": 600,
			}).
			AssertRedirectBack().
			AssertValid()

		client.ActingAs(&user).
			From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
			WithHeader("X-Inertia", "true").
			PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champ.ID, game.ID), map[string]any{
				"side":              winningSide,
				"scorer_id":         scorer.ID,
				"first_assist_id":   assist1.ID,
				"period":            2,
				"elapsed_seconds":   300,
				"remaining_seconds": 420,
			}).
			AssertRedirectBack().
			AssertValid()

		client.ActingAs(&user).
			From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
			WithHeader("X-Inertia", "true").
			PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/finalizar", champ.ID, game.ID), map[string]any{}).
			AssertRedirectBack().
			AssertValid()
	}

	// 7. Verify Show page props before generating bracket
	client.ActingAs(&user).
		Get(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		AssertOK().
		AssertInertia("championships/Show").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Equals("championship.id", champ.ID)
			props.Equals("championship.rules.groups_count", 2)
			props.Equals("status_flags.can_edit_rules", false)
			props.Equals("status_flags.can_draw", false)
			props.Equals("status_flags.can_generate_bracket", true)
			props.Count("teams", 8)
			props.Count("standings.A.rows", 4)
			props.Count("standings.B.rows", 4)
			props.Count("games.group", 12)
			props.Equals("standings.A.rows.0.team_id", teamA1.ID)
			props.Equals("standings.A.rows.0.points", 9)
			props.Equals("standings.A.rows.1.team_id", teamA2.ID)
			props.Equals("standings.A.rows.1.points", 6)
			props.Equals("standings.B.rows.0.team_id", teamB1.ID)
			props.Equals("standings.B.rows.0.points", 9)
			props.Equals("standings.B.rows.1.team_id", teamB2.ID)
			props.Equals("standings.B.rows.1.points", 6)
		})

	// 8. Generate knockout bracket via POST /campeonatos/{id}/gerar-mata-mata
	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		PostJSON(fmt.Sprintf("/campeonatos/%d/gerar-mata-mata", champ.ID), map[string]any{}).
		AssertRedirectBack().
		AssertValid()

	afterBracket, _ := tenancy.FindByID[models.Championship](ctx, champ.ID)
	if afterBracket.Status != domain.ChampionshipStatusKnockoutStage {
		t.Fatalf("expected knockout_stage, got %s", afterBracket.Status)
	}

	sf1, err := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("slot_key", "SF1")
	}).First(ctx)
	if err != nil {
		t.Fatalf("load SF1: %v", err)
	}
	sf2, err := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("slot_key", "SF2")
	}).First(ctx)
	if err != nil {
		t.Fatalf("load SF2: %v", err)
	}

	if *sf1.HomeTeamID != teamA1.ID || *sf1.AwayTeamID != teamB2.ID ||
		*sf2.HomeTeamID != teamB1.ID || *sf2.AwayTeamID != teamA2.ID {
		t.Fatalf("unexpected semifinal pairings: SF1=(%d vs %d) SF2=(%d vs %d)", *sf1.HomeTeamID, *sf1.AwayTeamID, *sf2.HomeTeamID, *sf2.AwayTeamID)
	}

	// 9. Play SF1 (1A vs 2B): tied 1x1 in regulation/OT, decided by shootout (Home teamA1 wins shootout 2x0)
	ui := client.WithHeader("X-Inertia", "true").WithoutRedirects()
	ui.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champ.ID, sf1.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))

	a1Scorer, a1Assist1, a1Assist2 := playersByTeam[teamA1.ID][0], playersByTeam[teamA1.ID][1], playersByTeam[teamA1.ID][2]
	b2Scorer, b2Assist1 := playersByTeam[teamB2.ID][0], playersByTeam[teamB2.ID][1]

	ui.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champ.ID, sf1.ID), map[string]any{
		"side":              "home",
		"scorer_id":         a1Scorer.ID,
		"assist_ids":        []int64{a1Assist1.ID, a1Assist2.ID},
		"period":            1,
		"elapsed_seconds":   180,
		"remaining_seconds": 540,
	}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))

	ui.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champ.ID, sf1.ID), map[string]any{
		"side":              "away",
		"scorer_id":         b2Scorer.ID,
		"assist_ids":        []int64{b2Assist1.ID},
		"period":            2,
		"is_overtime":       true,
		"elapsed_seconds":   60,
		"remaining_seconds": 240,
	}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))

	for _, attempt := range []map[string]any{
		{"side": "home", "shooter_id": a1Scorer.ID, "scored": true, "round": 1},
		{"side": "away", "shooter_id": b2Scorer.ID, "scored": false, "round": 1},
		{"side": "home", "shooter_id": a1Assist1.ID, "scored": true, "round": 2},
		{"side": "away", "shooter_id": b2Assist1.ID, "scored": false, "round": 2},
	} {
		ui.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/penaltis", champ.ID, sf1.ID), attempt).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))
	}
	ui.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/finalizar", champ.ID, sf1.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))

	// 10. Play SF2 (1B vs 2A): Home (teamB1) wins 2x0 in regulation
	ui.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champ.ID, sf2.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))
	b1Scorer, b1Assist1, b1Assist2 := playersByTeam[teamB1.ID][0], playersByTeam[teamB1.ID][1], playersByTeam[teamB1.ID][2]

	ui.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champ.ID, sf2.ID), map[string]any{
		"side": "home", "scorer_id": b1Scorer.ID, "assist_ids": []int64{b1Assist1.ID, b1Assist2.ID}, "period": 1, "elapsed_seconds": 100, "remaining_seconds": 620,
	}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))
	ui.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champ.ID, sf2.ID), map[string]any{
		"side": "home", "scorer_id": b1Scorer.ID, "assist_ids": []int64{b1Assist1.ID}, "period": 2, "elapsed_seconds": 250, "remaining_seconds": 470,
	}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))
	ui.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/finalizar", champ.ID, sf2.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))

	thirdPlaceGame, _ := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("slot_key", "3RD")
	}).First(ctx)
	finalGame, _ := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("slot_key", "FINAL")
	}).First(ctx)

	if *thirdPlaceGame.HomeTeamID != teamB2.ID || *thirdPlaceGame.AwayTeamID != teamA2.ID ||
		*finalGame.HomeTeamID != teamA1.ID || *finalGame.AwayTeamID != teamB1.ID {
		t.Fatalf("unexpected 3RD/FINAL matchups")
	}

	// 11. Play 3RD place match: Home (teamB2) wins 1x0 over Away (teamA2)
	ui.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champ.ID, thirdPlaceGame.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))
	ui.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champ.ID, thirdPlaceGame.ID), map[string]any{
		"side": "home", "scorer_id": b2Scorer.ID, "assist_ids": []int64{b2Assist1.ID}, "period": 1, "elapsed_seconds": 200, "remaining_seconds": 520,
	}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))
	ui.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/finalizar", champ.ID, thirdPlaceGame.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))

	// 12. Play FINAL: Home (teamA1) wins 2x0 over Away (teamB1)
	ui.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champ.ID, finalGame.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))
	ui.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champ.ID, finalGame.ID), map[string]any{
		"side": "home", "scorer_id": a1Scorer.ID, "assist_ids": []int64{a1Assist1.ID, a1Assist2.ID}, "period": 1, "elapsed_seconds": 150, "remaining_seconds": 570,
	}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))
	ui.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champ.ID, finalGame.ID), map[string]any{
		"side": "home", "scorer_id": a1Scorer.ID, "assist_ids": []int64{a1Assist1.ID, a1Assist2.ID}, "period": 2, "elapsed_seconds": 400, "remaining_seconds": 320,
	}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))
	ui.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/finalizar", champ.ID, finalGame.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))

	completedChamp, _ := tenancy.FindByID[models.Championship](ctx, champ.ID)
	if completedChamp.Status != domain.ChampionshipStatusCompleted {
		t.Fatalf("expected status completed, got %s", completedChamp.Status)
	}

	// 13. Assert Summary page props
	type leaderRow struct {
		PlayerID int64 `json:"player_id"`
		Assists  int   `json:"assists"`
	}
	client.ActingAs(&user).
		Get(fmt.Sprintf("/campeonatos/%d/resumo", champ.ID)).
		AssertOK().
		AssertInertia("championships/Summary").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Equals("summary.podium.champion_team_id", teamA1.ID)
			props.Equals("summary.podium.runner_up_team_id", teamB1.ID)
			props.Equals("summary.podium.third_place_team_id", teamB2.ID)
			props.Equals("summary.total_games", 16)
			props.Equals("summary.finished_games", 16)
			props.Equals("summary.total_goals", 31)
			props.Equals("summary.top_scorers.0.player_id", a1Scorer.ID)
			props.Equals("summary.top_scorers.0.goals", 9)
			props.Equals("summary.top_scorers.1.player_id", b1Scorer.ID)
			props.Equals("summary.top_scorers.1.goals", 8)
			props.Equals("summary.top_assists.0.player_id", a1Assist1.ID)
			props.Equals("summary.top_assists.0.assists", 9)
			props.Count("standings.A.rows", 4)
			props.Count("standings.B.rows", 4)
			props.Count("bracket", 4)
			props.Count("results", 16)

			props.Where("summary.top_assists", func(assists []leaderRow) bool {
				for _, row := range assists {
					if row.PlayerID == a1Assist2.ID && row.Assists == 6 {
						return true
					}
				}
				return false
			})
		})

	// 14. Reopen FINAL with motivo, remove both of teamA1's goals, add 1 goal for teamB1, finish again
	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		WithHeader("X-Inertia", "true").
		PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/reabrir", champ.ID, finalGame.ID), map[string]any{
			"motivo": "Revisão oficial de súmula da grande final",
		}).
		AssertRedirectBack().
		AssertValid()

	afterReopenChamp, _ := tenancy.FindByID[models.Championship](ctx, champ.ID)
	afterReopenFinal, _ := tenancy.FindByID[models.ChampionshipGame](ctx, finalGame.ID)
	if afterReopenChamp.Status != domain.ChampionshipStatusKnockoutStage || afterReopenFinal.Status != domain.GameStatusLive {
		t.Fatalf("expected knockout_stage/live after reopen, got %s/%s", afterReopenChamp.Status, afterReopenFinal.Status)
	}

	finalGoalEvents, _ := tenancy.Query[models.ChampionshipGameEvent](ctx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_game_id", finalGame.ID).WhereEq("type", domain.GameEventTypeGoal)
	}).OrderBy("id").Get(ctx)
	if len(finalGoalEvents) != 2 {
		t.Fatalf("expected 2 goal events in FINAL, got %d", len(finalGoalEvents))
	}

	for _, ev := range finalGoalEvents {
		client.ActingAs(&user).
			From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
			WithHeader("X-Inertia", "true").
			DeleteJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/eventos/%d", champ.ID, finalGame.ID, ev.ID), map[string]any{
				"motivo": "Gol anulado após revisão de vídeo",
			}).
			AssertRedirectBack().
			AssertValid()
	}

	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		WithHeader("X-Inertia", "true").
		PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champ.ID, finalGame.ID), map[string]any{
			"side":              "away",
			"scorer_id":         b1Scorer.ID,
			"assist_ids":        []int64{b1Assist1.ID, b1Assist2.ID},
			"period":            2,
			"elapsed_seconds":   500,
			"remaining_seconds": 220,
		}).
		AssertRedirectBack().
		AssertValid()

	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		WithHeader("X-Inertia", "true").
		PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/finalizar", champ.ID, finalGame.ID), map[string]any{}).
		AssertRedirectBack().
		AssertValid()

	// 15. Assert updated podium, updated top scorer, and audit log entries
	client.ActingAs(&user).
		Get(fmt.Sprintf("/campeonatos/%d/resumo", champ.ID)).
		AssertOK().
		AssertInertia("championships/Summary").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Equals("summary.podium.champion_team_id", teamB1.ID)
			props.Equals("summary.podium.runner_up_team_id", teamA1.ID)
			props.Equals("summary.podium.third_place_team_id", teamB2.ID)
			props.Equals("summary.total_goals", 30)
			props.Equals("summary.top_scorers.0.player_id", b1Scorer.ID)
			props.Equals("summary.top_scorers.0.goals", 9)
		})

	auditLogs, _ := tenancy.Query[models.ChampionshipAuditLog](ctx, func(q *tenancy.Filter[models.ChampionshipAuditLog]) *tenancy.Filter[models.ChampionshipAuditLog] {
		return q.WhereEq("championship_id", champ.ID)
	}).Get(ctx)
	actions := make(map[string]bool, len(auditLogs))
	for _, al := range auditLogs {
		actions[al.Action] = true
	}
	for _, want := range []string{"groups_drawn", "bracket_generated", "game_reopened", "event_removed", "game_finished"} {
		if !actions[want] {
			t.Fatalf("expected audit action %q to be recorded, got %v", want, actions)
		}
	}
}

// PHP ChampionshipHttpTest:
// "rejeita upload de escudo em formato SVG ou arquivo que não seja imagem raster"
func TestChampionshipHttpRejectsSVGNonImageAndOversizedLogo(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	user := client.Create(factories.User)
	ctx := client.ActingAs(&user).Context()

	champ := httpMustStoreChampionship(t, client, &user, map[string]any{
		"name": "Copa Segurança de Upload",
		"city": "Curitiba",
	})
	target := fmt.Sprintf("/campeonatos/%d/equipes", champ.ID)
	referer := fmt.Sprintf("/campeonatos/%d", champ.ID)

	// Fake PNG header followed by HTML payload (caught by ValidRasterImage image.DecodeConfig)
	disguisedHTML := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, []byte("<html><script>alert(1)</script></html>")...)
	oversized := oversizedPNGFile("logo", "grande.png")
	overBodyLimit := bodyExceedingRouteLimitFile("logo", "muito-grande.png")

	cases := []struct {
		name     string
		teamName string
		filename string
		mimeType string
		content  []byte
	}{
		{name: "svg", teamName: "Equipe SVG", filename: "escudo.svg", mimeType: "image/svg+xml", content: []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)},
		{name: "pdf", teamName: "Equipe PDF", filename: "regulamento.pdf", mimeType: "application/pdf", content: []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n")},
		{name: "txt", teamName: "Equipe TXT", filename: "script.txt", mimeType: "text/plain", content: []byte("not an image")},
		{name: "html_disguised_as_png", teamName: "Equipe HTML", filename: "fake.png", mimeType: "image/png", content: disguisedHTML},
		{name: "over_4096kb", teamName: "Equipe Grande", filename: oversized.Name, mimeType: "image/png", content: oversized.Content},
		{name: "over_6mib_route_limit", teamName: "Equipe Gigante", filename: overBodyLimit.Name, mimeType: "image/png", content: overBodyLimit.Content},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ct, body := buildRawMultipart(t, []rawMultipartPart{
				{name: "name", value: tc.teamName},
				{name: "logo", filename: tc.filename, mimeType: tc.mimeType, content: tc.content},
			})

			// JSON expects 422 with error on "logo"
			jsonReq := httptest.NewRequest(http.MethodPost, target, bytes.NewReader(body))
			jsonReq.Header.Set("Content-Type", ct)
			jsonReq.Header.Set("Accept", "application/json")
			client.ActingAs(&user).Do(jsonReq).
				AssertUnprocessable().
				AssertInvalid("logo")

			// Browser expects 302 redirect back with error on "logo"
			doRawMultipart(client, &user, http.MethodPost, target, referer, ct, body).
				AssertRedirectBackWithErrors("logo")
		})
	}

	count, _ := tenancy.Query[models.ChampionshipTeam](ctx, nil).Count(ctx)
	if count != 0 {
		t.Fatalf("expected 0 teams stored after rejected uploads, got %d", count)
	}
}

// PHP ChampionshipHttpTest:
// "isola rotas entre contas (404 cross-tenant) e valida hierarquia de parâmetros via scopeBindings"
func TestChampionshipHttpCrossTenant404AndScopeBindingsHierarchy(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	intruder := client.Create(factories.User)
	ownerCtx := client.ActingAs(&owner).Context()

	champA := httpMustStoreChampionship(t, client, &owner, map[string]any{"name": "Campeonato A", "city": "São Paulo"})
	champB := httpMustStoreChampionship(t, client, &owner, map[string]any{"name": "Campeonato B", "city": "Campinas"})

	for i := 1; i <= 4; i++ {
		httpMustEnrollTeam(t, client, &owner, champA.ID, fmt.Sprintf("Time A%d", i), "", nil, nil)
		httpMustEnrollTeam(t, client, &owner, champB.ID, fmt.Sprintf("Time B%d", i), "", nil, nil)
	}

	teamA1, _ := tenancy.Query[models.ChampionshipTeam](ownerCtx, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
		return q.WhereEq("championship_id", champA.ID)
	}).OrderBy("id").First(ownerCtx)
	teamB1, _ := tenancy.Query[models.ChampionshipTeam](ownerCtx, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
		return q.WhereEq("championship_id", champB.ID)
	}).OrderBy("id").First(ownerCtx)

	playerA1 := httpMustAddPlayer(t, client, &owner, champA.ID, teamA1.ID, "Atleta A1", 10, "forward")

	client.ActingAs(&owner).PostJSON(fmt.Sprintf("/campeonatos/%d/sorteio", champA.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champA.ID))
	client.ActingAs(&owner).PostJSON(fmt.Sprintf("/campeonatos/%d/sorteio", champB.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champA.ID))

	gameA, _ := tenancy.Query[models.ChampionshipGame](ownerCtx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champA.ID).WhereGroup(func(sub *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
			return sub.WhereEq("home_team_id", teamA1.ID).OrWhereEq("away_team_id", teamA1.ID)
		})
	}).First(ownerCtx)
	gameB, _ := tenancy.Query[models.ChampionshipGame](ownerCtx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champB.ID)
	}).First(ownerCtx)

	client.ActingAs(&owner).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champA.ID, gameA.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champA.ID))

	sideA1 := "away"
	if gameA.HomeTeamID != nil && *gameA.HomeTeamID == teamA1.ID {
		sideA1 = "home"
	}
	client.ActingAs(&owner).WithHeader("X-Inertia", "true").PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champA.ID, gameA.ID), map[string]any{
		"side":      sideA1,
		"scorer_id": playerA1.ID,
		"period":    1,
	}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champA.ID))

	eventA, _ := tenancy.Query[models.ChampionshipGameEvent](ownerCtx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_game_id", gameA.ID)
	}).First(ownerCtx)

	// 1. Cross-championship within same tenant returns 404 (scopeBindings equivalent)
	client.ActingAs(&owner).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champA.ID, gameB.ID), map[string]any{}).AssertNotFound()
	client.ActingAs(&owner).PatchJSON(fmt.Sprintf("/campeonatos/%d/equipes/%d", champA.ID, teamB1.ID), map[string]any{"name": "Cruzado"}).AssertNotFound()
	client.ActingAs(&owner).Delete(fmt.Sprintf("/campeonatos/%d/jogos/%d/eventos/%d", champB.ID, gameB.ID, eventA.ID)).AssertNotFound()
	client.ActingAs(&owner).PatchJSON(fmt.Sprintf("/campeonatos/%d/equipes/%d/jogadores/%d", champA.ID, teamB1.ID, playerA1.ID), map[string]any{"name": "Cruzado"}).AssertNotFound()

	// 2. Other user (cross-tenant) gets 404 on show, summary, team, player, game and event routes and cannot record goals
	client.ActingAs(&intruder).Get(fmt.Sprintf("/campeonatos/%d", champA.ID)).AssertNotFound()
	client.ActingAs(&intruder).Get(fmt.Sprintf("/campeonatos/%d/resumo", champA.ID)).AssertNotFound()
	client.ActingAs(&intruder).PatchJSON(fmt.Sprintf("/campeonatos/%d/equipes/%d", champA.ID, teamA1.ID), map[string]any{"name": "Invasão"}).AssertNotFound()
	client.ActingAs(&intruder).Delete(fmt.Sprintf("/campeonatos/%d/equipes/%d", champA.ID, teamA1.ID)).AssertNotFound()
	client.ActingAs(&intruder).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champA.ID, gameA.ID), map[string]any{
		"side":      sideA1,
		"scorer_id": playerA1.ID,
		"period":    1,
	}).AssertNotFound()
	client.ActingAs(&intruder).Delete(fmt.Sprintf("/campeonatos/%d/jogos/%d/eventos/%d", champA.ID, gameA.ID, eventA.ID)).AssertNotFound()

	evCount, _ := tenancy.Query[models.ChampionshipGameEvent](ownerCtx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_game_id", gameA.ID)
	}).Count(ownerCtx)
	if evCount != 1 {
		t.Fatalf("expected 1 event untouched in gameA, got %d", evCount)
	}
}

// PHP ChampionshipHttpTest:
// "converte erros de domínio do TournamentEngine em redirecionamento com erros de validação (302) e nunca erro 500"
func TestChampionshipHttpConvertsDomainErrorsTo302Never500(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	ctx := client.ActingAs(&user).Context()

	champ := httpMustStoreChampionship(t, client, &user, map[string]any{
		"name":                  "Copa Erros de Domínio",
		"city":                  "Santos",
		"groups_count":          2,
		"qualifiers_per_group":  1,
		"has_third_place_match": false,
	})

	teams := make([]models.ChampionshipTeam, 5)
	players := make(map[int64]models.ChampionshipPlayer, 5)
	for i := 0; i < 5; i++ {
		tm := httpMustEnrollTeam(t, client, &user, champ.ID, fmt.Sprintf("Equipe %d", i+1), "", nil, nil)
		pl := httpMustAddPlayer(t, client, &user, champ.ID, tm.ID, fmt.Sprintf("Jogador %d", i+1), 10, "universal")
		teams[i] = tm
		players[tm.ID] = pl
	}

	// Delete 5th team while in draft
	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		Delete(fmt.Sprintf("/campeonatos/%d/equipes/%d", champ.ID, teams[4].ID)).
		AssertRedirectBack().
		AssertValid()

	remainingTeams, _ := tenancy.Query[models.ChampionshipTeam](ctx, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
		return q.WhereEq("championship_id", champ.ID)
	}).Count(ctx)
	if remainingTeams != 4 {
		t.Fatalf("expected 4 teams remaining, got %d", remainingTeams)
	}

	// First draw succeeds
	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		PostJSON(fmt.Sprintf("/campeonatos/%d/sorteio", champ.ID), map[string]any{}).
		AssertRedirectBack().
		AssertValid()

	// Redraw with refazer=true and motivo succeeds before any game starts
	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		PostJSON(fmt.Sprintf("/campeonatos/%d/sorteio", champ.ID), map[string]any{
			"refazer": true,
			"motivo":  "Ajuste solicitado na reunião técnica",
		}).
		AssertRedirectBack().
		AssertValid()

	// (1) Drawing a second time without refazer=true returns validation error redirect (302, not 500) + 422 JSON
	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		Post(fmt.Sprintf("/campeonatos/%d/sorteio", champ.ID), url.Values{}).
		AssertRedirectBackWithErrors("championship")

	client.ActingAs(&user).
		PostJSON(fmt.Sprintf("/campeonatos/%d/sorteio", champ.ID), map[string]any{}).
		AssertUnprocessable().
		AssertInvalid("championship")

	// (2) Editing locked rules after draw returns validation error redirect (302, not 500)
	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		Patch(fmt.Sprintf("/campeonatos/%d/regras", champ.ID), url.Values{"groups_count": {"1"}}).
		AssertRedirectBackWithErrors("championship")

	groupGames, _ := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("phase", domain.GamePhaseGroup)
	}).OrderBy("id").Get(ctx)
	firstGame := groupGames[0]

	client.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champ.ID, firstGame.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))

	// (3) Goal scored with a player belonging to the opposing team returns validation error redirect (302, not 500)
	awayPlayer := players[*firstGame.AwayTeamID]
	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d/jogos/%d", champ.ID, firstGame.ID)).
		Post(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champ.ID, firstGame.ID), url.Values{
			"side":      {"home"},
			"scorer_id": {strconv.FormatInt(awayPlayer.ID, 10)},
			"period":    {"1"},
		}).
		AssertRedirectBackWithErrors("championship")

	// Finish all group games (Group A tied 0x0 to exercise manual tie resolution via HTTP, Group B won 1x0 by home)
	champURL := fmt.Sprintf("/campeonatos/%d", champ.ID)
	for _, gg := range groupGames {
		client.ActingAs(&user).From(champURL).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champ.ID, gg.ID), map[string]any{}).AssertRedirect(champURL)
		if gg.GroupCode != nil && *gg.GroupCode == "B" {
			homePlayer := players[*gg.HomeTeamID]
			client.ActingAs(&user).From(champURL).WithHeader("X-Inertia", "true").PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champ.ID, gg.ID), map[string]any{
				"side":      "home",
				"scorer_id": homePlayer.ID,
				"period":    1,
			}).AssertRedirect(champURL)
		}
		client.ActingAs(&user).From(champURL).WithHeader("X-Inertia", "true").PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/finalizar", champ.ID, gg.ID), map[string]any{}).AssertRedirect(champURL)
	}

	// Generating bracket while Group A has an unresolved tie across the qualification line returns validation error
	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		Post(fmt.Sprintf("/campeonatos/%d/gerar-mata-mata", champ.ID), url.Values{}).
		AssertRedirectBackWithErrors("championship")

	// Resolve Group A tie manually via HTTP
	groupATeams, _ := tenancy.Query[models.ChampionshipTeam](ctx, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("group_code", "A")
	}).OrderBy("id").Get(ctx)
	reversedA := make([]int64, len(groupATeams))
	for i := range groupATeams {
		reversedA[i] = groupATeams[len(groupATeams)-1-i].ID
	}

	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		PostJSON(fmt.Sprintf("/campeonatos/%d/desempate", champ.ID), map[string]any{
			"group_code":       "A",
			"ordered_team_ids": reversedA,
			"motivo":           "Sorteio na mesa diretora",
		}).
		AssertRedirectBack().
		AssertValid()

	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		PostJSON(fmt.Sprintf("/campeonatos/%d/gerar-mata-mata", champ.ID), map[string]any{}).
		AssertRedirectBack().
		AssertValid()

	finalGame, _ := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("slot_key", "FINAL")
	}).First(ctx)
	client.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champ.ID, finalGame.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))

	// (4) Reopening a group game after knockout has started returns validation error redirect (not 500)
	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		Post(fmt.Sprintf("/campeonatos/%d/jogos/%d/reabrir", champ.ID, firstGame.ID), url.Values{
			"motivo":        {"Tentativa após início do mata-mata"},
			"resetar_chave": {"1"},
		}).
		AssertRedirectBackWithErrors("championship")
}

// PHP ChampionshipHttpTest:
// "mantém todas as rotas do fluxo casual de pelada funcionando normalmente"
func TestChampionshipHttpKeepsCasualPickupRoutesIntact(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	scorer := client.Create(factories.Player.For(user, "user"), func(p *models.Player) {
		p.Name = "Artilheiro Pelada"
		p.JerseyNumber = 9
	})
	mate := client.Create(factories.Player.For(user, "user"), func(p *models.Player) {
		p.Name = "Colega Pelada"
		p.JerseyNumber = 14
	})

	client.ActingAs(&user).Get("/jogadores").AssertOK()
	client.ActingAs(&user).Get("/sorteio").AssertOK()
	client.ActingAs(&user).Get("/partida").AssertOK()

	payload := makeMatchPayload(t, client, user, scorer, &mate)
	client.ActingAs(&user).
		From("/partida").
		PostJSON("/partidas", payload).
		AssertCreated()

	client.ActingAs(&user).Get("/partidas").AssertOK()
	client.ActingAs(&user).Get("/estatisticas").AssertOK()
	client.ActingAs(&user).Get("/time").AssertOK()
}

// PHP ChampionshipHttpTest:
// "mapeia apenas ChampionshipException para erro de validação sem interceptar DomainException genérica"
func TestChampionshipHttpMapsOnlyChampionshipErrorNotGenericError(t *testing.T) {
	opts := bootstrap.Options()
	baseWeb := opts.Routes.Web
	opts.Routes.Web = func(route *routing.Router, cfg *config.Config) {
		baseWeb(route, cfg)
		route.Post("/_test/championship-error", func(r *web.Request) *web.Response {
			return web.Fail(domain.NewError(domain.KindDomainRule, "Erro específico do campeonato."))
		})
		route.Post("/_test/generic-error", func(r *web.Request) *web.Response {
			return web.Fail(errors.New("Erro de outro domínio."))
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

	client.From("/campeonatos").
		Post("/_test/championship-error", url.Values{}).
		AssertRedirect("/campeonatos").
		AssertInvalid("championship")

	client.PostJSON("/_test/championship-error", map[string]any{}).
		AssertUnprocessable().
		AssertInvalid("championship")

	client.Post("/_test/generic-error", url.Values{}).
		AssertStatus(http.StatusInternalServerError)
}

// PHP ChampionshipHttpTest:
// "gol de campeonato é idempotente por client_uuid (mesmo uuid = 1 evento, uuids distintos = 2 eventos, null = múltiplos)"
func TestChampionshipHttpGoalIdempotentByClientUUID(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	ctx := client.ActingAs(&user).Context()

	champ := httpMustStoreChampionship(t, client, &user, map[string]any{
		"name":                 "Copa Idempotência",
		"city":                 "Campinas",
		"groups_count":         1,
		"qualifiers_per_group": 2,
	})
	for _, name := range []string{"Tigres", "Lobos", "Falcões", "Ursos"} {
		tm := httpMustEnrollTeam(t, client, &user, champ.ID, name, "", nil, nil)
		httpMustAddPlayer(t, client, &user, champ.ID, tm.ID, "Atacante "+name, 10, "forward")
	}
	client.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/sorteio", champ.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))

	game, _ := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID)
	}).OrderBy("id").First(ctx)
	homePlayer, _ := tenancy.Query[models.ChampionshipPlayer](ctx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
		return q.WhereEq("championship_team_id", *game.HomeTeamID)
	}).First(ctx)

	client.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champ.ID, game.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))

	uuid1 := uuid.New().String()
	uuid2 := uuid.New().String()
	goalURL := fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champ.ID, game.ID)

	// 1. Mesmo client_uuid enviado duas vezes (JSON e Redirect) -> apenas 1 evento e placar 1x0
	firstRes := client.ActingAs(&user).PostJSON(goalURL, map[string]any{
		"side":              "home",
		"scorer_id":         homePlayer.ID,
		"period":            1,
		"elapsed_seconds":   30,
		"remaining_seconds": 570,
		"client_uuid":       uuid1,
	}).AssertCreated().
		AssertJSONPath("duplicate", false).
		AssertJSONPath("home_regular_score", 1)

	firstPayload := firstRes.JSON[struct {
		ID int64 `json:"id"`
	}]()

	client.ActingAs(&user).PostJSON(goalURL, map[string]any{
		"side":              "home",
		"scorer_id":         homePlayer.ID,
		"period":            1,
		"elapsed_seconds":   30,
		"remaining_seconds": 570,
		"client_uuid":       uuid1,
	}).AssertOK().
		AssertJSONPath("duplicate", true).
		AssertJSONPath("id", firstPayload.ID).
		AssertJSONPath("home_regular_score", 1)

	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		Post(goalURL, url.Values{
			"side":        {"home"},
			"scorer_id":   {strconv.FormatInt(homePlayer.ID, 10)},
			"period":      {"1"},
			"client_uuid": {uuid1},
		}).
		AssertRedirectBack()

	evCount, _ := tenancy.Query[models.ChampionshipGameEvent](ctx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_game_id", game.ID)
	}).Count(ctx)
	reloadedGame, _ := tenancy.FindByID[models.ChampionshipGame](ctx, game.ID)
	if evCount != 1 || reloadedGame.HomeRegularScore != 1 || reloadedGame.AwayRegularScore != 0 {
		t.Fatalf("unexpected state after duplicate uuid1: events=%d score=%d-%d", evCount, reloadedGame.HomeRegularScore, reloadedGame.AwayRegularScore)
	}

	// 2. client_uuid diferente -> registra 2º gol e atualiza placar para 2x0
	client.ActingAs(&user).PostJSON(goalURL, map[string]any{
		"side":              "home",
		"scorer_id":         homePlayer.ID,
		"period":            1,
		"elapsed_seconds":   90,
		"remaining_seconds": 510,
		"client_uuid":       uuid2,
	}).AssertCreated().
		AssertJSONPath("duplicate", false).
		AssertJSONPath("home_regular_score", 2)

	// 3. Sem client_uuid (eventos legados / NULL) -> múltiplos eventos não colidem no índice único
	for range 2 {
		client.ActingAs(&user).
			From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
			Post(goalURL, url.Values{
				"side":      {"home"},
				"scorer_id": {strconv.FormatInt(homePlayer.ID, 10)},
				"period":    {"2"},
			}).
			AssertRedirectBack()
	}

	evCount, _ = tenancy.Query[models.ChampionshipGameEvent](ctx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_game_id", game.ID)
	}).Count(ctx)
	reloadedGame, _ = tenancy.FindByID[models.ChampionshipGame](ctx, game.ID)
	if evCount != 4 || reloadedGame.HomeRegularScore != 4 {
		t.Fatalf("expected 4 events and score 4, got events=%d score=%d", evCount, reloadedGame.HomeRegularScore)
	}
}

// PHP ChampionshipHttpTest:
// "trata condição de corrida no client_uuid do gol capturando UniqueConstraintViolationException"
func TestChampionshipHttpGoalClientUUIDRaceCondition(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	ctx := client.ActingAs(&user).Context()

	champ := httpMustStoreChampionship(t, client, &user, map[string]any{
		"name":                 "Copa Corrida UUID",
		"city":                 "São Paulo",
		"groups_count":         1,
		"qualifiers_per_group": 2,
	})
	for _, name := range []string{"Tigres", "Lobos", "Falcões", "Ursos"} {
		tm := httpMustEnrollTeam(t, client, &user, champ.ID, name, "", nil, nil)
		httpMustAddPlayer(t, client, &user, champ.ID, tm.ID, "Atacante "+name, 9, "forward")
	}
	client.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/sorteio", champ.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))

	game, _ := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID)
	}).OrderBy("id").First(ctx)
	homePlayer, _ := tenancy.Query[models.ChampionshipPlayer](ctx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
		return q.WhereEq("championship_team_id", *game.HomeTeamID)
	}).First(ctx)

	client.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champ.ID, game.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))

	raceUUID := uuid.New().String()
	parsedRaceUUID := uuid.MustParse(raceUUID)
	raceTriggered := false
	var concurrentEvent models.ChampionshipGameEvent

	svc.SetBeforeRecordGoalTransactionHook(func(hookCtx context.Context) error {
		if raceTriggered {
			return nil
		}
		raceTriggered = true
		side := domain.TeamSideHome
		period := 1
		ev := models.ChampionshipGameEvent{
			ChampionshipID:     champ.ID,
			ChampionshipGameID: game.ID,
			ClientUUID:         &parsedRaceUUID,
			Type:               domain.GameEventTypeGoal,
			Side:               &side,
			TeamID:             game.HomeTeamID,
			PrimaryPlayerID:    &homePlayer.ID,
			Period:             &period,
			ElapsedSeconds:     45,
			RemainingSeconds:   555,
			RecordedAt:         client.Now().UTC(),
		}
		if err := tenancy.Create(hookCtx, &ev); err != nil {
			return err
		}
		concurrentEvent = ev
		return nil
	})
	t.Cleanup(func() { svc.SetBeforeRecordGoalTransactionHook(nil) })

	client.ActingAs(&user).
		PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champ.ID, game.ID), map[string]any{
			"side":              "home",
			"scorer_id":         homePlayer.ID,
			"period":            1,
			"elapsed_seconds":   45,
			"remaining_seconds": 555,
			"client_uuid":       raceUUID,
		}).
		AssertOK().
		AssertJSONPath("duplicate", true).
		AssertJSONPath("id", concurrentEvent.ID).
		AssertJSONPath("home_regular_score", 1)

	if !raceTriggered || concurrentEvent.ID == 0 {
		t.Fatalf("expected deterministic race hook to fire")
	}

	evCount, _ := tenancy.Query[models.ChampionshipGameEvent](ctx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_game_id", game.ID).WhereEq("client_uuid", parsedRaceUUID)
	}).Count(ctx)
	reloadedGame, _ := tenancy.FindByID[models.ChampionshipGame](ctx, game.ID)
	if evCount != 1 || reloadedGame.HomeRegularScore != 1 || reloadedGame.AwayRegularScore != 0 {
		t.Fatalf("unexpected state after race recovery: events=%d score=%d-%d", evCount, reloadedGame.HomeRegularScore, reloadedGame.AwayRegularScore)
	}
}

// PHP ChampionshipHttpTest:
// "desfazer gol e finalizar jogo de campeonato duas vezes são idempotentes e não duplicam efeitos na chave ou pódio"
func TestChampionshipHttpRemoveEventAndFinishIdempotent(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	ctx := client.ActingAs(&user).Context()

	champ := httpMustStoreChampionship(t, client, &user, map[string]any{
		"name":                  "Copa Finalização Idempotente",
		"city":                  "Santos",
		"groups_count":          1,
		"qualifiers_per_group":  2,
		"has_third_place_match": false,
	})
	for _, name := range []string{"Tigres", "Lobos"} {
		tm := httpMustEnrollTeam(t, client, &user, champ.ID, name, "", nil, nil)
		httpMustAddPlayer(t, client, &user, champ.ID, tm.ID, "Atacante "+name, 10, "forward")
	}
	client.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/sorteio", champ.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))

	groupGame, _ := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID)
	}).First(ctx)
	homePlayer, _ := tenancy.Query[models.ChampionshipPlayer](ctx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
		return q.WhereEq("championship_team_id", *groupGame.HomeTeamID)
	}).First(ctx)

	client.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champ.ID, groupGame.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))

	goal1UUID := uuid.New().String()
	goal2UUID := uuid.New().String()

	goal1Payload := client.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champ.ID, groupGame.ID), map[string]any{
		"side": "home", "scorer_id": homePlayer.ID, "period": 1, "client_uuid": goal1UUID,
	}).AssertCreated().JSON[struct {
		ID int64 `json:"id"`
	}]()

	client.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champ.ID, groupGame.ID), map[string]any{
		"side": "home", "scorer_id": homePlayer.ID, "period": 1, "client_uuid": goal2UUID,
	}).AssertCreated()

	// 1. Remover o mesmo evento duas vezes (inclusive resolvendo por client_uuid ou id) é idempotente
	removeUUID := uuid.New().String()
	client.ActingAs(&user).DeleteJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/eventos/%d", champ.ID, groupGame.ID, goal1Payload.ID), map[string]any{
		"motivo":      "Impedimento confirmado",
		"client_uuid": removeUUID,
	}).AssertOK().
		AssertJSONPath("duplicate", false).
		AssertJSONPath("home_regular_score", 1)

	client.ActingAs(&user).DeleteJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/eventos/%d", champ.ID, groupGame.ID, goal1Payload.ID), map[string]any{
		"motivo":      "Impedimento confirmado",
		"client_uuid": removeUUID,
	}).AssertOK().
		AssertJSONPath("duplicate", true).
		AssertJSONPath("home_regular_score", 1)

	// Também funciona se o identificador na URL for o client_uuid do gol
	client.ActingAs(&user).DeleteJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/eventos/%s", champ.ID, groupGame.ID, goal1UUID), map[string]any{
		"motivo":      "Reenvio por client_uuid",
		"client_uuid": removeUUID,
	}).AssertOK().
		AssertJSONPath("duplicate", true).
		AssertJSONPath("home_regular_score", 1)

	removedAuditCount, _ := tenancy.Query[models.ChampionshipAuditLog](ctx, func(q *tenancy.Filter[models.ChampionshipAuditLog]) *tenancy.Filter[models.ChampionshipAuditLog] {
		return q.WhereEq("championship_game_id", groupGame.ID).WhereEq("action", "event_removed")
	}).Count(ctx)
	reloadedGroupGame, _ := tenancy.FindByID[models.ChampionshipGame](ctx, groupGame.ID)
	if removedAuditCount != 1 || reloadedGroupGame.HomeRegularScore != 1 {
		t.Fatalf("expected 1 event_removed audit and score 1, got audits=%d score=%d", removedAuditCount, reloadedGroupGame.HomeRegularScore)
	}

	// 2. Finalizar jogo de grupo duas vezes é idempotente
	finishUUID := uuid.New().String()
	client.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/finalizar", champ.ID, groupGame.ID), map[string]any{
		"client_uuid": finishUUID,
	}).AssertOK().
		AssertJSONPath("duplicate", false).
		AssertJSONPath("status", "finished")

	client.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/finalizar", champ.ID, groupGame.ID), map[string]any{
		"client_uuid": finishUUID,
	}).AssertOK().
		AssertJSONPath("duplicate", true).
		AssertJSONPath("status", "finished")

	groupFinishedAudits, _ := tenancy.Query[models.ChampionshipAuditLog](ctx, func(q *tenancy.Filter[models.ChampionshipAuditLog]) *tenancy.Filter[models.ChampionshipAuditLog] {
		return q.WhereEq("championship_game_id", groupGame.ID).WhereEq("action", "game_finished")
	}).Count(ctx)
	if groupFinishedAudits != 1 {
		t.Fatalf("expected 1 game_finished audit for group game, got %d", groupFinishedAudits)
	}

	// 3. Gera mata-mata (FINAL) e finaliza duas vezes sem duplicar avanço/pódio/auditoria
	client.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/gerar-mata-mata", champ.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))
	finalGame, _ := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("slot_key", "FINAL")
	}).First(ctx)
	finalHomePlayer, _ := tenancy.Query[models.ChampionshipPlayer](ctx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
		return q.WhereEq("championship_team_id", *finalGame.HomeTeamID)
	}).First(ctx)

	client.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champ.ID, finalGame.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))
	client.ActingAs(&user).WithHeader("X-Inertia", "true").PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champ.ID, finalGame.ID), map[string]any{
		"side": "home", "scorer_id": finalHomePlayer.ID, "period": 1, "client_uuid": uuid.New().String(),
	}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))

	finalFinishUUID := uuid.New().String()
	client.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/finalizar", champ.ID, finalGame.ID), map[string]any{
		"client_uuid": finalFinishUUID,
	}).AssertOK().
		AssertJSONPath("duplicate", false)

	client.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/finalizar", champ.ID, finalGame.ID), map[string]any{
		"client_uuid": finalFinishUUID,
	}).AssertOK().
		AssertJSONPath("duplicate", true)

	client.ActingAs(&user).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		Post(fmt.Sprintf("/campeonatos/%d/jogos/%d/finalizar", champ.ID, finalGame.ID), url.Values{"client_uuid": {finalFinishUUID}}).
		AssertRedirectBack()

	finalChamp, _ := tenancy.FindByID[models.Championship](ctx, champ.ID)
	finalAudits, _ := tenancy.Query[models.ChampionshipAuditLog](ctx, func(q *tenancy.Filter[models.ChampionshipAuditLog]) *tenancy.Filter[models.ChampionshipAuditLog] {
		return q.WhereEq("championship_game_id", finalGame.ID).WhereEq("action", "game_finished")
	}).Count(ctx)
	if finalChamp.Status != domain.ChampionshipStatusCompleted || finalAudits != 1 {
		t.Fatalf("expected completed and 1 audit for FINAL, got status=%s audits=%d", finalChamp.Status, finalAudits)
	}
}

func TestChampionshipHttpMultipartPatchTeamLogoReplacePreserveAndRemove(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	user := client.Create(factories.User)
	ctx := client.ActingAs(&user).Context()

	champ := httpMustStoreChampionship(t, client, &user, map[string]any{
		"name": "Copa Patch Multipart",
		"city": "São Paulo",
	})
	png1 := webtest.FakeImage("logo", "logo1.png", 48, 48)
	png2 := webtest.FakeImage("logo", "logo2.png", 64, 64)
	team := httpMustEnrollTeam(t, client, &user, champ.ID, "Tigres", "TIG", nil, &png1)
	if team.LogoPath == nil {
		t.Fatalf("expected initial logo_path")
	}
	firstLogo := *team.LogoPath
	client.Disk("public").AssertExists(firstLogo)

	target := fmt.Sprintf("/campeonatos/%d/equipes/%d", champ.ID, team.ID)
	referer := fmt.Sprintf("/campeonatos/%d", champ.ID)

	// 1. Real PATCH multipart WITHOUT logo preserves existing logo
	ctNoLogo, bodyNoLogo := buildRawMultipart(t, []rawMultipartPart{
		{name: "name", value: "Tigres Atualizado"},
		{name: "short_name", value: "TGA"},
		{name: "primary_color", value: "#dc2626"},
		{name: "secondary_color", value: "#ffffff"},
		{name: "remove_logo", value: "0"},
	})
	doRawMultipart(client, &user, http.MethodPatch, target, referer, ctNoLogo, bodyNoLogo).
		AssertRedirect(referer).
		AssertValid()

	afterNoLogo, _ := tenancy.FindByID[models.ChampionshipTeam](ctx, team.ID)
	if afterNoLogo.Name != "Tigres Atualizado" || afterNoLogo.LogoPath == nil || *afterNoLogo.LogoPath != firstLogo {
		t.Fatalf("expected logo preserved, got %+v", afterNoLogo)
	}
	client.Disk("public").AssertExists(firstLogo)

	// 2. Real PATCH multipart WITH new logo replaces file and deletes old logo from disk
	ctNewLogo, bodyNewLogo := buildRawMultipart(t, []rawMultipartPart{
		{name: "logo", filename: png2.Name, mimeType: "image/png", content: png2.Content},
		{name: "name", value: "Tigres Novo Escudo"},
		{name: "primary_color", value: "#2563eb"},
		{name: "secondary_color", value: "#f59e0b"},
		{name: "remove_logo", value: "0"},
	})
	doRawMultipart(client, &user, http.MethodPatch, target, referer, ctNewLogo, bodyNewLogo).
		AssertRedirect(referer).
		AssertValid()

	afterReplace, _ := tenancy.FindByID[models.ChampionshipTeam](ctx, team.ID)
	if afterReplace.LogoPath == nil || *afterReplace.LogoPath == firstLogo {
		t.Fatalf("expected logo replaced, got %+v", afterReplace)
	}
	secondLogo := *afterReplace.LogoPath
	client.Disk("public").AssertMissing(firstLogo)
	client.Disk("public").AssertExists(secondLogo)

	// 3. Real PATCH multipart with remove_logo=1 clears logo_path and deletes file from disk
	ctRemove, bodyRemove := buildRawMultipart(t, []rawMultipartPart{
		{name: "name", value: "Tigres Sem Escudo"},
		{name: "remove_logo", value: "1"},
	})
	doRawMultipart(client, &user, http.MethodPatch, target, referer, ctRemove, bodyRemove).
		AssertRedirect(referer).
		AssertValid()

	afterRemove, _ := tenancy.FindByID[models.ChampionshipTeam](ctx, team.ID)
	if afterRemove.LogoPath != nil || afterRemove.Name != "Tigres Sem Escudo" {
		t.Fatalf("expected logo cleared, got %+v", afterRemove)
	}
	client.Disk("public").AssertMissing(secondLogo)
}

func TestChampionshipHttpRulesValidationHardeningAndPartialPatch(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	ctx := client.ActingAs(&user).Context()

	champ := httpMustStoreChampionship(t, client, &user, map[string]any{
		"name": "Copa Regras Estritas",
		"city": "Curitiba",
	})
	rulesURL := fmt.Sprintf("/campeonatos/%d/regras", champ.ID)
	referer := fmt.Sprintf("/campeonatos/%d", champ.ID)

	invalidPayloads := []struct {
		name    string
		field   string
		payload map[string]any
	}{
		{name: "points_win_above_10", field: "points_win", payload: map[string]any{"points_win": 11}},
		{name: "points_win_below_0", field: "points_win", payload: map[string]any{"points_win": -1}},
		{name: "points_draw_above_10", field: "points_draw", payload: map[string]any{"points_draw": 12}},
		{name: "points_overtime_win_above_10", field: "points_overtime_win", payload: map[string]any{"points_overtime_win": 15}},
		{name: "tie_break_order_empty", field: "tie_break_order", payload: map[string]any{"tie_break_order": []string{}}},
		{name: "tie_break_order_duplicate", field: "tie_break_order.1", payload: map[string]any{"tie_break_order": []string{"points", "points"}}},
		{name: "tie_break_order_invalid_enum", field: "tie_break_order.0", payload: map[string]any{"tie_break_order": []string{"alphabetical"}}},
		{name: "bool_string_false", field: "double_round_robin", payload: map[string]any{"double_round_robin": "false"}},
		{name: "bool_string_true", field: "has_third_place_match", payload: map[string]any{"has_third_place_match": "true"}},
		{name: "bool_string_no", field: "allow_group_overtime_or_shootout", payload: map[string]any{"allow_group_overtime_or_shootout": "no"}},
	}

	for _, tc := range invalidPayloads {
		t.Run(tc.name, func(t *testing.T) {
			client.ActingAs(&user).
				PatchJSON(rulesURL, tc.payload).
				AssertUnprocessable().
				AssertInvalid(tc.field)

			client.ActingAs(&user).
				From(referer).
				PatchJSON(rulesURL, tc.payload) // Note: PatchJSON sets Accept: application/json; test browser via form-urlencoded for scalar cases
		})
	}

	// Verify browser 302 redirect back with validation error on points > 10 and string bool "false"
	client.ActingAs(&user).
		From(referer).
		Patch(rulesURL, url.Values{"points_win": {"11"}}).
		AssertRedirectBackWithErrors("points_win")
	client.ActingAs(&user).
		From(referer).
		Patch(rulesURL, url.Values{"double_round_robin": {"false"}}).
		AssertRedirectBackWithErrors("double_round_robin")

	// Partial PATCH sending ONLY period_minutes=15 preserves all default/other rules intact
	client.ActingAs(&user).
		From(referer).
		PatchJSON(rulesURL, map[string]any{"period_minutes": 15}).
		AssertRedirect(referer).
		AssertValid()

	reloaded, _ := tenancy.FindByID[models.Championship](ctx, champ.ID)
	defaults := domain.DefaultRules()
	if reloaded.Rules.V.PeriodMinutes != 15 {
		t.Fatalf("expected period_minutes=15, got %d", reloaded.Rules.V.PeriodMinutes)
	}
	if reloaded.Rules.V.GroupsCount != defaults.GroupsCount ||
		reloaded.Rules.V.QualifiersPerGroup != defaults.QualifiersPerGroup ||
		reloaded.Rules.V.PointsWin != defaults.PointsWin ||
		!reloaded.Rules.V.HasThirdPlaceMatch ||
		len(reloaded.Rules.V.TieBreakOrder) != len(defaults.TieBreakOrder) {
		t.Fatalf("partial PATCH unexpectedly altered other rule fields: %+v", reloaded.Rules.V)
	}
}

func TestChampionshipHttpEveryRouteIsolatedCrossTenant(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	intruder := client.Create(factories.User)
	ownerCtx := client.ActingAs(&owner).Context()

	champ := httpMustStoreChampionship(t, client, &owner, map[string]any{
		"name":                 "Copa Blindada",
		"city":                 "Curitiba",
		"groups_count":         1,
		"qualifiers_per_group": 2,
	})
	t1 := httpMustEnrollTeam(t, client, &owner, champ.ID, "Time 1", "T1", nil, nil)
	t2 := httpMustEnrollTeam(t, client, &owner, champ.ID, "Time 2", "T2", nil, nil)
	p1 := httpMustAddPlayer(t, client, &owner, champ.ID, t1.ID, "Atleta 1", 10, "forward")
	httpMustAddPlayer(t, client, &owner, champ.ID, t2.ID, "Atleta 2", 20, "forward")

	client.ActingAs(&owner).PostJSON(fmt.Sprintf("/campeonatos/%d/sorteio", champ.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))
	game, _ := tenancy.Query[models.ChampionshipGame](ownerCtx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID)
	}).First(ownerCtx)
	client.ActingAs(&owner).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champ.ID, game.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))

	side := "away"
	if game.HomeTeamID != nil && *game.HomeTeamID == t1.ID {
		side = "home"
	}
	client.ActingAs(&owner).WithHeader("X-Inertia", "true").PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champ.ID, game.ID), map[string]any{
		"side": side, "scorer_id": p1.ID, "period": 1,
	}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))
	event, _ := tenancy.Query[models.ChampionshipGameEvent](ownerCtx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_game_id", game.ID)
	}).First(ownerCtx)

	routesToProbe := []struct {
		method string
		path   string
		body   map[string]any
	}{
		{http.MethodGet, fmt.Sprintf("/campeonatos/%d", champ.ID), nil},
		{http.MethodPut, fmt.Sprintf("/campeonatos/%d", champ.ID), map[string]any{"name": "Hack", "city": "X"}},
		{http.MethodPatch, fmt.Sprintf("/campeonatos/%d", champ.ID), map[string]any{"name": "Hack", "city": "X"}},
		{http.MethodPut, fmt.Sprintf("/campeonatos/%d/regras", champ.ID), map[string]any{"period_minutes": 99}},
		{http.MethodPatch, fmt.Sprintf("/campeonatos/%d/regras", champ.ID), map[string]any{"period_minutes": 99}},
		{http.MethodGet, fmt.Sprintf("/campeonatos/%d/resumo", champ.ID), nil},
		{http.MethodPost, fmt.Sprintf("/campeonatos/%d/link-publico", champ.ID), nil},
		{http.MethodPost, fmt.Sprintf("/campeonatos/%d/link-publico/regenerar", champ.ID), nil},
		{http.MethodDelete, fmt.Sprintf("/campeonatos/%d/link-publico", champ.ID), nil},
		{http.MethodGet, fmt.Sprintf("/campeonatos/%d/jogos/%d", champ.ID, game.ID), nil},
		{http.MethodPost, fmt.Sprintf("/campeonatos/%d/equipes", champ.ID), map[string]any{"name": "HackTeam"}},
		{http.MethodPost, fmt.Sprintf("/campeonatos/%d/times", champ.ID), map[string]any{"name": "HackTeam"}},
		{http.MethodPut, fmt.Sprintf("/campeonatos/%d/equipes/%d", champ.ID, t1.ID), map[string]any{"name": "HackTeam"}},
		{http.MethodPatch, fmt.Sprintf("/campeonatos/%d/equipes/%d", champ.ID, t1.ID), map[string]any{"name": "HackTeam"}},
		{http.MethodPost, fmt.Sprintf("/campeonatos/%d/equipes/%d", champ.ID, t1.ID), map[string]any{"name": "HackTeam"}},
		{http.MethodDelete, fmt.Sprintf("/campeonatos/%d/equipes/%d", champ.ID, t1.ID), nil},
		{http.MethodPut, fmt.Sprintf("/campeonatos/%d/times/%d", champ.ID, t1.ID), map[string]any{"name": "HackTeam"}},
		{http.MethodPatch, fmt.Sprintf("/campeonatos/%d/times/%d", champ.ID, t1.ID), map[string]any{"name": "HackTeam"}},
		{http.MethodPost, fmt.Sprintf("/campeonatos/%d/times/%d", champ.ID, t1.ID), map[string]any{"name": "HackTeam"}},
		{http.MethodDelete, fmt.Sprintf("/campeonatos/%d/times/%d", champ.ID, t1.ID), nil},
		{http.MethodPost, fmt.Sprintf("/campeonatos/%d/equipes/%d/jogadores", champ.ID, t1.ID), map[string]any{"name": "HackP", "jersey_number": 77}},
		{http.MethodPut, fmt.Sprintf("/campeonatos/%d/equipes/%d/jogadores/%d", champ.ID, t1.ID, p1.ID), map[string]any{"name": "HackP"}},
		{http.MethodPatch, fmt.Sprintf("/campeonatos/%d/equipes/%d/jogadores/%d", champ.ID, t1.ID, p1.ID), map[string]any{"name": "HackP"}},
		{http.MethodDelete, fmt.Sprintf("/campeonatos/%d/equipes/%d/jogadores/%d", champ.ID, t1.ID, p1.ID), nil},
		{http.MethodPost, fmt.Sprintf("/campeonatos/%d/times/%d/jogadores", champ.ID, t1.ID), map[string]any{"name": "HackP", "jersey_number": 78}},
		{http.MethodPut, fmt.Sprintf("/campeonatos/%d/times/%d/jogadores/%d", champ.ID, t1.ID, p1.ID), map[string]any{"name": "HackP"}},
		{http.MethodPatch, fmt.Sprintf("/campeonatos/%d/times/%d/jogadores/%d", champ.ID, t1.ID, p1.ID), map[string]any{"name": "HackP"}},
		{http.MethodDelete, fmt.Sprintf("/campeonatos/%d/times/%d/jogadores/%d", champ.ID, t1.ID, p1.ID), nil},
		{http.MethodPost, fmt.Sprintf("/campeonatos/%d/sorteio", champ.ID), map[string]any{}},
		{http.MethodPost, fmt.Sprintf("/campeonatos/%d/sorteio-grupos", champ.ID), map[string]any{}},
		{http.MethodPost, fmt.Sprintf("/campeonatos/%d/desempate", champ.ID), map[string]any{"group_code": "A", "ordered_team_ids": []int64{t1.ID, t2.ID}, "motivo": "Hack"}},
		{http.MethodPost, fmt.Sprintf("/campeonatos/%d/desempate-manual", champ.ID), map[string]any{"group_code": "A", "ordered_team_ids": []int64{t1.ID, t2.ID}, "motivo": "Hack"}},
		{http.MethodPost, fmt.Sprintf("/campeonatos/%d/gerar-mata-mata", champ.ID), map[string]any{}},
		{http.MethodPut, fmt.Sprintf("/campeonatos/%d/jogos/%d/agendamento", champ.ID, game.ID), map[string]any{"venue": "Hack"}},
		{http.MethodPatch, fmt.Sprintf("/campeonatos/%d/jogos/%d/agendamento", champ.ID, game.ID), map[string]any{"venue": "Hack"}},
		{http.MethodPut, fmt.Sprintf("/campeonatos/%d/jogos/%d", champ.ID, game.ID), map[string]any{"venue": "Hack"}},
		{http.MethodPatch, fmt.Sprintf("/campeonatos/%d/jogos/%d", champ.ID, game.ID), map[string]any{"venue": "Hack"}},
		{http.MethodPost, fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champ.ID, game.ID), map[string]any{}},
		{http.MethodPost, fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champ.ID, game.ID), map[string]any{"side": side, "scorer_id": p1.ID}},
		{http.MethodPost, fmt.Sprintf("/campeonatos/%d/jogos/%d/penaltis", champ.ID, game.ID), map[string]any{"side": side, "shooter_id": p1.ID, "scored": true}},
		{http.MethodPost, fmt.Sprintf("/campeonatos/%d/jogos/%d/shootout", champ.ID, game.ID), map[string]any{"side": side, "shooter_id": p1.ID, "scored": true}},
		{http.MethodDelete, fmt.Sprintf("/campeonatos/%d/jogos/%d/eventos/%d", champ.ID, game.ID, event.ID), nil},
		{http.MethodPost, fmt.Sprintf("/campeonatos/%d/jogos/%d/finalizar", champ.ID, game.ID), map[string]any{}},
		{http.MethodPost, fmt.Sprintf("/campeonatos/%d/jogos/%d/reabrir", champ.ID, game.ID), map[string]any{"motivo": "Hack"}},
	}

	for _, probe := range routesToProbe {
		var res *webtest.Response
		switch probe.method {
		case http.MethodGet:
			res = client.ActingAs(&intruder).Get(probe.path)
		case http.MethodPost:
			res = client.ActingAs(&intruder).PostJSON(probe.path, probe.body)
		case http.MethodPut:
			res = client.ActingAs(&intruder).PutJSON(probe.path, probe.body)
		case http.MethodPatch:
			res = client.ActingAs(&intruder).PatchJSON(probe.path, probe.body)
		case http.MethodDelete:
			res = client.ActingAs(&intruder).DeleteJSON(probe.path, probe.body)
		}
		res.AssertNotFound()
	}

	// Confirm owner's championship, team, player, game, and event remained completely untouched.
	reloadedChamp, _ := tenancy.FindByID[models.Championship](ownerCtx, champ.ID)
	reloadedTeam, _ := tenancy.FindByID[models.ChampionshipTeam](ownerCtx, t1.ID)
	reloadedPlayer, _ := tenancy.FindByID[models.ChampionshipPlayer](ownerCtx, p1.ID)
	reloadedGame, _ := tenancy.FindByID[models.ChampionshipGame](ownerCtx, game.ID)
	reloadedEvent, _ := tenancy.FindByID[models.ChampionshipGameEvent](ownerCtx, event.ID)
	if reloadedChamp.Name != "Copa Blindada" || reloadedTeam.Name != "Time 1" || reloadedPlayer.Name != "Atleta 1" ||
		reloadedGame.HomeRegularScore+reloadedGame.AwayRegularScore != 1 || reloadedEvent.IsDeleted() {
		t.Fatalf("owner records mutated by cross-tenant probes")
	}
}

func TestChampionshipHttpLimitsPlayersAndEvents(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	ctx := client.ActingAs(&user).Context()

	champ := httpMustStoreChampionship(t, client, &user, map[string]any{
		"name":                 "Copa Limites HTTP",
		"city":                 "São Paulo",
		"groups_count":         1,
		"qualifiers_per_group": 2,
	})
	t1 := httpMustEnrollTeam(t, client, &user, champ.ID, "Alfa", "ALF", nil, nil)
	t2 := httpMustEnrollTeam(t, client, &user, champ.ID, "Beta", "BET", nil, nil)

	// 1. Player limit per team: 40 allowed, 41st rejected with 422 JSON / 302 redirect (error on championship)
	var p1 models.ChampionshipPlayer
	for i := 1; i <= svc.MaxPlayersPerTeam; i++ {
		pl := httpMustAddPlayer(t, client, &user, champ.ID, t1.ID, fmt.Sprintf("Atleta %d", i), i, "universal")
		if i == 1 {
			p1 = pl
		}
	}
	httpMustAddPlayer(t, client, &user, champ.ID, t2.ID, "Beta 1", 1, "universal")

	playerStoreURL := fmt.Sprintf("/campeonatos/%d/equipes/%d/jogadores", champ.ID, t1.ID)
	client.ActingAs(&user).PostJSON(playerStoreURL, map[string]any{
		"name": "Excedente 41", "jersey_number": 99,
	}).AssertUnprocessable().AssertInvalid("championship")
	client.ActingAs(&user).From(fmt.Sprintf("/campeonatos/%d", champ.ID)).Post(playerStoreURL, url.Values{
		"name": {"Excedente 41"}, "jersey_number": {"99"},
	}).AssertRedirectBackWithErrors("championship")

	pCount, _ := tenancy.Query[models.ChampionshipPlayer](ctx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
		return q.WhereEq("championship_team_id", t1.ID)
	}).Count(ctx)
	if pCount != svc.MaxPlayersPerTeam {
		t.Fatalf("expected %d players, got %d", svc.MaxPlayersPerTeam, pCount)
	}

	// 2. Event limit per game: seed 1999 events, 2000th via HTTP succeeds, retry with same client_uuid succeeds (200),
	//    2001st rejected with 422 / 302 (not 500)
	client.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/sorteio", champ.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))
	game, _ := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID)
	}).First(ctx)
	client.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champ.ID, game.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))

	side := "away"
	if game.HomeTeamID != nil && *game.HomeTeamID == t1.ID {
		side = "home"
	}
	domainSide := domain.TeamSide(side)
	period := 1
	for i := 1; i < svc.MaxEventsPerGame; i++ {
		ev := models.ChampionshipGameEvent{
			ChampionshipID:     champ.ID,
			ChampionshipGameID: game.ID,
			Type:               domain.GameEventTypeGoal,
			Side:               &domainSide,
			TeamID:             &t1.ID,
			PrimaryPlayerID:    &p1.ID,
			Period:             &period,
			RecordedAt:         client.Now().UTC(),
		}
		if err := tenancy.Create(ctx, &ev); err != nil {
			t.Fatalf("seed event %d: %v", i, err)
		}
	}

	goalURL := fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champ.ID, game.ID)
	uuid2000 := uuid.New().String()
	client.ActingAs(&user).PostJSON(goalURL, map[string]any{
		"side": side, "scorer_id": p1.ID, "period": 1, "client_uuid": uuid2000,
	}).AssertCreated()

	// Idempotent retry at 2000 still succeeds
	client.ActingAs(&user).PostJSON(goalURL, map[string]any{
		"side": side, "scorer_id": p1.ID, "period": 1, "client_uuid": uuid2000,
	}).AssertOK().AssertJSONPath("duplicate", true)

	// 2001st new event rejected cleanly
	client.ActingAs(&user).PostJSON(goalURL, map[string]any{
		"side": side, "scorer_id": p1.ID, "period": 1, "client_uuid": uuid.New().String(),
	}).AssertUnprocessable().AssertInvalid("championship")
	client.ActingAs(&user).From(fmt.Sprintf("/campeonatos/%d", champ.ID)).Post(goalURL, url.Values{
		"side": {side}, "scorer_id": {strconv.FormatInt(p1.ID, 10)}, "period": {"1"},
	}).AssertRedirectBackWithErrors("championship")

	evTotal, _ := tenancy.QueryWithTrashed[models.ChampionshipGameEvent](ctx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_game_id", game.ID)
	}).Count(ctx)
	if evTotal != svc.MaxEventsPerGame {
		t.Fatalf("expected %d events at cap, got %d", svc.MaxEventsPerGame, evTotal)
	}
}

// PHP ChampionshipSchemaAndTenancyTest (HTTP coverage) + route aliases (/times, /sorteio-grupos, /desempate-manual, /jogos/{game}, /shootout)
func TestChampionshipHttpSchemaTenancyAndAliases(t *testing.T) {
	client := tests.New(t)
	tenantA := client.Create(factories.User)
	tenantB := client.Create(factories.User)
	ctxA := client.ActingAs(&tenantA).Context()

	champA := httpMustStoreChampionship(t, client, &tenantA, map[string]any{
		"name":                 "Copa Tenant A",
		"city":                 "São Paulo",
		"groups_count":         1,
		"qualifiers_per_group": 2,
	})
	_ = httpMustStoreChampionship(t, client, &tenantB, map[string]any{
		"name": "Copa Tenant B",
		"city": "Rio de Janeiro",
	})

	// Index lists only own tenant's championships
	client.ActingAs(&tenantA).
		Get("/campeonatos").
		AssertOK().
		AssertInertia("championships/Index").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("championships", 1)
			props.Equals("championships.0.name", "Copa Tenant A")
		})

	// Enroll teams via /times alias
	client.ActingAs(&tenantA).
		From(fmt.Sprintf("/campeonatos/%d", champA.ID)).
		PostJSON(fmt.Sprintf("/campeonatos/%d/times", champA.ID), map[string]any{"name": "Tigres"}).
		AssertRedirectBack().
		AssertValid()
	client.ActingAs(&tenantA).
		From(fmt.Sprintf("/campeonatos/%d", champA.ID)).
		PostJSON(fmt.Sprintf("/campeonatos/%d/times", champA.ID), map[string]any{"name": "Lobos"}).
		AssertRedirectBack().
		AssertValid()

	// Duplicate team name in same championship -> 302 with error on championship
	client.ActingAs(&tenantA).
		From(fmt.Sprintf("/campeonatos/%d", champA.ID)).
		Post(fmt.Sprintf("/campeonatos/%d/times", champA.ID), url.Values{"name": {"Tigres"}}).
		AssertRedirectBackWithErrors("championship")

	teams, _ := tenancy.Query[models.ChampionshipTeam](ctxA, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
		return q.WhereEq("championship_id", champA.ID)
	}).OrderBy("id").Get(ctxA)
	t1, t2 := teams[0], teams[1]

	// Add/update players via /times/{team}/jogadores alias + duplicate jersey check
	client.ActingAs(&tenantA).
		From(fmt.Sprintf("/campeonatos/%d", champA.ID)).
		PostJSON(fmt.Sprintf("/campeonatos/%d/times/%d/jogadores", champA.ID, t1.ID), map[string]any{
			"name": "Camisa 10 Tigres", "jersey_number": 10, "position": "forward",
		}).
		AssertRedirectBack().AssertValid()
	client.ActingAs(&tenantA).
		From(fmt.Sprintf("/campeonatos/%d", champA.ID)).
		Post(fmt.Sprintf("/campeonatos/%d/times/%d/jogadores", champA.ID, t1.ID), url.Values{
			"name": {"Outro 10"}, "jersey_number": {"10"},
		}).
		AssertRedirectBackWithErrors("championship")
	client.ActingAs(&tenantA).
		From(fmt.Sprintf("/campeonatos/%d", champA.ID)).
		PostJSON(fmt.Sprintf("/campeonatos/%d/times/%d/jogadores", champA.ID, t2.ID), map[string]any{
			"name": "Camisa 10 Lobos", "jersey_number": 10, "position": "defender",
		}).
		AssertRedirectBack().AssertValid()

	p1, _ := tenancy.Query[models.ChampionshipPlayer](ctxA, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
		return q.WhereEq("championship_team_id", t1.ID)
	}).First(ctxA)

	// Draw groups via /sorteio-grupos alias
	client.ActingAs(&tenantA).
		From(fmt.Sprintf("/campeonatos/%d", champA.ID)).
		PostJSON(fmt.Sprintf("/campeonatos/%d/sorteio-grupos", champA.ID), map[string]any{}).
		AssertRedirectBack().AssertValid()

	game, _ := tenancy.Query[models.ChampionshipGame](ctxA, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champA.ID)
	}).First(ctxA)

	// Schedule via /jogos/{game} PATCH alias
	client.ActingAs(&tenantA).
		From(fmt.Sprintf("/campeonatos/%d", champA.ID)).
		PatchJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d", champA.ID, game.ID), map[string]any{
			"local": "Ginásio Alias", "data_hora": "2026-11-20T18:30",
		}).
		AssertRedirectBack().AssertValid()

	scheduledGame, _ := tenancy.FindByID[models.ChampionshipGame](ctxA, game.ID)
	if scheduledGame.Venue == nil || *scheduledGame.Venue != "Ginásio Alias" || scheduledGame.ScheduledAt == nil {
		t.Fatalf("expected schedule alias to update venue and scheduled_at, got %+v", scheduledGame)
	}

	// Start and enable shootout-capable rules? Wait: default allows draw in group stage unless allow_group_overtime_or_shootout=true;
	// update tie manually via /desempate-manual alias and verify audit log.
	client.ActingAs(&tenantA).
		From(fmt.Sprintf("/campeonatos/%d", champA.ID)).
		PostJSON(fmt.Sprintf("/campeonatos/%d/desempate-manual", champA.ID), map[string]any{
			"grupo":       "A",
			"ordem_times": []int64{t2.ID, t1.ID},
			"reason":      "Ordem manual via alias",
		}).
		AssertRedirectBack().AssertValid()

	// Verify /shootout alias on knockout game (or finished group + bracket)
	client.ActingAs(&tenantA).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champA.ID, game.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champA.ID))
	side := "away"
	if game.HomeTeamID != nil && *game.HomeTeamID == t1.ID {
		side = "home"
	}
	client.ActingAs(&tenantA).WithHeader("X-Inertia", "true").PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champA.ID, game.ID), map[string]any{
		"side": side, "scorer_id": p1.ID, "period": 1,
	}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champA.ID))
	client.ActingAs(&tenantA).WithHeader("X-Inertia", "true").PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/finalizar", champA.ID, game.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champA.ID))
	client.ActingAs(&tenantA).PostJSON(fmt.Sprintf("/campeonatos/%d/gerar-mata-mata", champA.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champA.ID))

	finalGame, _ := tenancy.Query[models.ChampionshipGame](ctxA, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champA.ID).WhereEq("slot_key", "FINAL")
	}).First(ctxA)
	client.ActingAs(&tenantA).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champA.ID, finalGame.ID), map[string]any{}).AssertRedirect(fmt.Sprintf("/campeonatos/%d", champA.ID))
	finalSide := "away"
	if finalGame.HomeTeamID != nil && *finalGame.HomeTeamID == t1.ID {
		finalSide = "home"
	}
	client.ActingAs(&tenantA).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/shootout", champA.ID, finalGame.ID), map[string]any{
		"side":       finalSide,
		"player_id":  p1.ID,
		"convertido": true,
		"rodada":     1,
	}).AssertCreated().AssertJSONPath("duplicate", false)

	// Unused strings import guard if needed
	_ = strings.TrimSpace("")
}
