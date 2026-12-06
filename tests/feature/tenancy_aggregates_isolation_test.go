package feature_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/numeric"
	"go.laravel.com/pagination"

	"app/database/factories"
	"app/models"
	"app/tenancy"
	"app/tests"
)

// tenancyCorePrimitives lists the generic tenancy CRUD/filter primitives in tenancy/tenancy.go
// already covered by TestTenant* and TestTenancy* in tenant_isolation_test.go and
// model_tenant_isolation_test.go. Every other exported function in tenancy/*.go MUST be
// registered in tenancyAggregateIsolationRegistry with a TestCrossTenantAggregate_* test.
var tenancyCorePrimitives = map[string]string{
	"Owned":             "helper de filtro Filter[T] por user_id, coberto por TestTenantIsolation_*",
	"ActivePlayers":     "escopo Filter[models.Player] archived_at IS NULL, coberto por players_test.go",
	"ArchivedPlayers":   "escopo Filter[models.Player] archived_at IS NOT NULL, coberto por players_test.go",
	"Query":             "leitura genérica escopada por user_id + SoftDeletes, coberta por TestTenantCannotListOrReadOtherTenantRecords e TestTenantIsolation_*",
	"QueryWithTrashed":  "leitura genérica escopada por user_id incluindo soft-deleted, coberta por TestTenancyDeleteWhereAndHasForeignIDs",
	"Find":              "resolução de rota escopada por user_id, coberta por TestTenantIsolation_*",
	"FindByID":          "busca por ID escopada por user_id, coberta por TestTenantIsolation_*",
	"Create":            "inserção escopada forçando user_id + TenantRefs, coberta por TestTenantIsolation_*",
	"Update":            "atualização por ID com allowlist + TenantRefs, coberta por TestTenancyUpdateAllowlist e TestTenantIsolation_*",
	"UpdateWhere":       "atualização filtrada em lote escopada por user_id, coberta por TestTenancyUpdateWhereAndUpdateCurrentUser",
	"UpdateCurrentUser": "atualização do perfil do usuário autenticado com allowlist, coberta por TestTenancyUpdateWhereAndUpdateCurrentUser",
	"Delete":            "remoção/soft-delete por ID escopada por user_id, coberta por TestTenantIsolation_*",
	"SoftDelete":        "alias explícito de Delete para SoftDeletes, coberto por TestTenantIsolation_ChampionshipGameEvent",
	"DeleteWhere":       "remoção/soft-delete filtrada em lote escopada por user_id, coberta por TestTenancyDeleteWhereAndHasForeignIDs",
	"HasForeignIDs":     "detecção de IDs pertencentes a outro tenant, coberta por TestTenancyDeleteWhereAndHasForeignIDs",
	"Restore":           "restauração de SoftDeletes escopada por user_id, coberta por TestTenantIsolation_ChampionshipGameEvent",
}

var tenancyAggregateIsolationRegistry = map[string]string{
	"ReadPlayerCardAggregates":          "TestCrossTenantAggregate_PlayerStats",
	"PaginatePlayerMatches":             "TestCrossTenantAggregate_PlayerStats",
	"ReadPlayerTrendEntries":            "TestCrossTenantAggregate_PlayerStats",
	"CountGoalsByMatchID":               "TestCrossTenantAggregate_PlayerStats",
	"ReadTeamRankingAggregates":         "TestCrossTenantAggregate_PlayerStats",
	"ReadTeamAttendanceAggregates":      "TestCrossTenantAggregate_PlayerStats",
	"ReadAvailableYearTimestamps":       "TestCrossTenantAggregate_PlayerStats",
	"InsertPlayerRelinks":               "TestCrossTenantAggregate_RelinkerAndBackfill",
	"ReadPlayerRelinksForCurrentUser":   "TestCrossTenantAggregate_RelinkerAndBackfill",
	"DeletePlayerRelinksForCurrentUser": "TestCrossTenantAggregate_RelinkerAndBackfill",
	"InsertMatchPlayersOrIgnore":        "TestCrossTenantAggregate_RelinkerAndBackfill",
}

func TestCrossTenantAggregate_PlayerStats(t *testing.T) {
	client := tests.New(t)
	teamA := client.Create(factories.User)
	ctxA := client.ActingAs(&teamA).Context()

	a1 := client.Create(factories.Player.For("user", teamA), func(p *models.Player) {
		p.Name = "Ana A"
		p.JerseyNumber = 10
		p.Level = numeric.MustParse("4.5")
	})
	a2 := client.Create(factories.Player.For("user", teamA), func(p *models.Player) {
		p.Name = "Bia A"
		p.JerseyNumber = 11
		p.Level = numeric.MustParse("4.0")
	})
	aArchAt := time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC)
	aArch := client.Create(factories.Player.For("user", teamA), func(p *models.Player) {
		p.Name = "Vet A"
		p.JerseyNumber = 90
		p.Level = numeric.MustParse("3.5")
		p.ArchivedAt = &aArchAt
		p.Present = false
	})

	tsA2025 := time.Date(2025, 6, 15, 20, 0, 0, 0, time.UTC)
	tsA2026 := time.Date(2026, 3, 10, 20, 0, 0, 0, time.UTC)

	matchA2025 := client.Create(factories.HockeyMatch.For("user", teamA), func(m *models.HockeyMatch) {
		m.HomeScore = 2
		m.AwayScore = 0
		m.StartedAt = new(tsA2025.Add(-30 * time.Minute))
		m.FinishedAt = &tsA2025
	})
	matchA2026 := client.Create(factories.HockeyMatch.For("user", teamA), func(m *models.HockeyMatch) {
		m.HomeScore = 1
		m.AwayScore = 1
		m.StartedAt = new(tsA2026.Add(-30 * time.Minute))
		m.FinishedAt = &tsA2026
	})

	createMPWithCreatedAt := func(owner models.User, match models.HockeyMatch, player *models.Player, name, side string, createdAt time.Time) {
		t.Helper()
		var pid *int64
		if player != nil {
			idCopy := player.ID
			pid = &idCopy
		}
		mp := client.Create(factories.MatchPlayer.For("hockey_match", match), func(mp *models.MatchPlayer) {
			mp.UserID = owner.ID
			mp.PlayerID = pid
			mp.PlayerName = name
			mp.Team = side
			mp.Present = true
		})
		if _, err := db.Table("match_players").WhereEq("id", mp.ID).Update(client.Context(), db.Values{
			"created_at": createdAt,
		}); err != nil {
			t.Fatalf("update match_players.created_at: %v", err)
		}
	}

	createMPWithCreatedAt(teamA, matchA2025, &a1, a1.Name, string(models.TeamSideHome), tsA2025)
	createMPWithCreatedAt(teamA, matchA2025, &a2, a2.Name, string(models.TeamSideHome), tsA2025)
	createMPWithCreatedAt(teamA, matchA2025, nil, "Fantasma A", string(models.TeamSideAway), tsA2025)

	createMPWithCreatedAt(teamA, matchA2026, &a1, a1.Name, string(models.TeamSideHome), tsA2026)
	createMPWithCreatedAt(teamA, matchA2026, &aArch, aArch.Name, string(models.TeamSideAway), tsA2026)
	createMPWithCreatedAt(teamA, matchA2026, nil, "Fantasma A", string(models.TeamSideAway), tsA2026)

	// Goals for teamA (player + orphan scorer/assist).
	client.Create(factories.Goal.For("hockey_match", matchA2025), func(g *models.Goal) {
		g.UserID = teamA.ID
		g.Team = string(models.TeamSideHome)
		g.ScorerID = &a1.ID
		g.ScorerName = a1.Name
		g.AssistID = &a2.ID
		g.AssistName = &a2.Name
		g.RecordedAt = tsA2025
	})
	client.Create(factories.Goal.For("hockey_match", matchA2025), func(g *models.Goal) {
		g.UserID = teamA.ID
		g.Team = string(models.TeamSideHome)
		g.ScorerID = &a2.ID
		g.ScorerName = a2.Name
		g.AssistID = &a1.ID
		g.AssistName = &a1.Name
		g.RecordedAt = tsA2025
	})
	orphanAssistNameA := "Garcom Orfao A"
	client.Create(factories.Goal.For("hockey_match", matchA2026), func(g *models.Goal) {
		g.UserID = teamA.ID
		g.Team = string(models.TeamSideAway)
		g.ScorerID = nil
		g.ScorerName = "Fantasma A"
		g.AssistID = nil
		g.AssistName = &orphanAssistNameA
		g.RecordedAt = tsA2026
	})
	client.Create(factories.Goal.For("hockey_match", matchA2026), func(g *models.Goal) {
		g.UserID = teamA.ID
		g.Team = string(models.TeamSideHome)
		g.ScorerID = &a1.ID
		g.ScorerName = a1.Name
		g.AssistID = nil
		g.AssistName = nil
		g.RecordedAt = tsA2026
	})

	start2026 := time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC)
	end2026 := time.Date(2027, 1, 1, 2, 59, 59, 999999999, time.UTC)
	page1 := pagination.Page{Number: 1, Size: 12}

	type playerMatchPageSnap struct {
		Total int
		Items []tenancy.PlayerMatchPageRow
	}
	type aggregateSnapshot struct {
		CardAll         tenancy.PlayerCardAggregates
		Card2026        tenancy.PlayerCardAggregates
		MatchesAll      playerMatchPageSnap
		Matches2026     playerMatchPageSnap
		TrendAll        []tenancy.PlayerTrendEntry
		Trend2026       []tenancy.PlayerTrendEntry
		GoalCounts      map[int64]int
		RankingAll      tenancy.TeamRankingAggregates
		Ranking2026     tenancy.TeamRankingAggregates
		AttendanceAll   tenancy.TeamAttendanceAggregates
		Attendance2026  tenancy.TeamAttendanceAggregates
		YearsMatches    []time.Time
		YearsMP         []time.Time
		HTTPPropsByPath map[string]string
	}

	httpPaths := []string{
		"/estatisticas",
		"/estatisticas?period=year&year=2026",
		"/estatisticas?period=month&month=2026-03",
		"/estatisticas?aba=presenca",
		"/estatisticas?aba=presenca&period=year&year=2026",
		fmt.Sprintf("/estatisticas/jogadores/%d", a1.ID),
		fmt.Sprintf("/estatisticas/jogadores/%d?period=year&year=2026", a1.ID),
	}

	takeSnapshot := func(t *testing.T) aggregateSnapshot {
		t.Helper()

		cardAll, err := tenancy.ReadPlayerCardAggregates(ctxA, a1.ID, nil, nil)
		if err != nil {
			t.Fatalf("ReadPlayerCardAggregates(all): %v", err)
		}
		card2026, err := tenancy.ReadPlayerCardAggregates(ctxA, a1.ID, &start2026, &end2026)
		if err != nil {
			t.Fatalf("ReadPlayerCardAggregates(2026): %v", err)
		}

		pmAll, err := tenancy.PaginatePlayerMatches(ctxA, a1.ID, nil, nil, page1)
		if err != nil {
			t.Fatalf("PaginatePlayerMatches(all): %v", err)
		}
		pm2026, err := tenancy.PaginatePlayerMatches(ctxA, a1.ID, &start2026, &end2026, page1)
		if err != nil {
			t.Fatalf("PaginatePlayerMatches(2026): %v", err)
		}

		trendAll, err := tenancy.ReadPlayerTrendEntries(ctxA, a1.ID, nil, nil)
		if err != nil {
			t.Fatalf("ReadPlayerTrendEntries(all): %v", err)
		}
		trend2026, err := tenancy.ReadPlayerTrendEntries(ctxA, a1.ID, &start2026, &end2026)
		if err != nil {
			t.Fatalf("ReadPlayerTrendEntries(2026): %v", err)
		}

		goalCounts, err := tenancy.CountGoalsByMatchID(ctxA, []int64{matchA2025.ID, matchA2026.ID})
		if err != nil {
			t.Fatalf("CountGoalsByMatchID: %v", err)
		}

		rankAll, err := tenancy.ReadTeamRankingAggregates(ctxA, nil, nil)
		if err != nil {
			t.Fatalf("ReadTeamRankingAggregates(all): %v", err)
		}
		rank2026, err := tenancy.ReadTeamRankingAggregates(ctxA, &start2026, &end2026)
		if err != nil {
			t.Fatalf("ReadTeamRankingAggregates(2026): %v", err)
		}

		attAll, err := tenancy.ReadTeamAttendanceAggregates(ctxA, nil, nil)
		if err != nil {
			t.Fatalf("ReadTeamAttendanceAggregates(all): %v", err)
		}
		att2026, err := tenancy.ReadTeamAttendanceAggregates(ctxA, &start2026, &end2026)
		if err != nil {
			t.Fatalf("ReadTeamAttendanceAggregates(2026): %v", err)
		}

		yearsM, err := tenancy.ReadAvailableYearTimestamps(ctxA, true)
		if err != nil {
			t.Fatalf("ReadAvailableYearTimestamps(true): %v", err)
		}
		yearsMP, err := tenancy.ReadAvailableYearTimestamps(ctxA, false)
		if err != nil {
			t.Fatalf("ReadAvailableYearTimestamps(false): %v", err)
		}

		propsMap := make(map[string]string, len(httpPaths))
		for _, path := range httpPaths {
			res := client.ActingAs(&teamA).Get(path).AssertOK()
			propsMap[path] = extractCanonicalInertiaProps(t, res.Body)
		}

		return aggregateSnapshot{
			CardAll:         cardAll,
			Card2026:        card2026,
			MatchesAll:      playerMatchPageSnap{Total: pmAll.Total(), Items: pmAll.Items()},
			Matches2026:     playerMatchPageSnap{Total: pm2026.Total(), Items: pm2026.Items()},
			TrendAll:        trendAll,
			Trend2026:       trend2026,
			GoalCounts:      goalCounts,
			RankingAll:      rankAll,
			Ranking2026:     rank2026,
			AttendanceAll:   attAll,
			Attendance2026:  att2026,
			YearsMatches:    yearsM,
			YearsMP:         yearsMP,
			HTTPPropsByPath: propsMap,
		}
	}

	before := takeSnapshot(t)

	// Seed tenant B with different years (2023, 2024), overlapping month (2026-03),
	// player goals, orphan goals/assists (including colliding names), and match_players.
	teamB := client.Create(factories.User)
	b1 := client.Create(factories.Player.For("user", teamB), func(p *models.Player) {
		p.Name = "Carlos B"
		p.JerseyNumber = 10
	})
	b2 := client.Create(factories.Player.For("user", teamB), func(p *models.Player) {
		p.Name = "Duda B"
		p.JerseyNumber = 11
	})
	bArchAt := time.Date(2026, 1, 6, 12, 0, 0, 0, time.UTC)
	_ = client.Create(factories.Player.For("user", teamB), func(p *models.Player) {
		p.Name = "Vet B"
		p.JerseyNumber = 90
		p.ArchivedAt = &bArchAt
		p.Present = false
	})

	tsB2023 := time.Date(2023, 2, 10, 20, 0, 0, 0, time.UTC)
	tsB2024 := time.Date(2024, 8, 20, 20, 0, 0, 0, time.UTC)
	tsB2026 := time.Date(2026, 3, 15, 20, 0, 0, 0, time.UTC)

	matchB2023 := client.Create(factories.HockeyMatch.For("user", teamB), func(m *models.HockeyMatch) {
		m.StartedAt = new(tsB2023.Add(-30 * time.Minute))
		m.FinishedAt = &tsB2023
	})
	matchB2024 := client.Create(factories.HockeyMatch.For("user", teamB), func(m *models.HockeyMatch) {
		m.StartedAt = new(tsB2024.Add(-30 * time.Minute))
		m.FinishedAt = &tsB2024
	})
	matchB2026 := client.Create(factories.HockeyMatch.For("user", teamB), func(m *models.HockeyMatch) {
		m.StartedAt = new(tsB2026.Add(-30 * time.Minute))
		m.FinishedAt = &tsB2026
	})

	createMPWithCreatedAt(teamB, matchB2023, &b1, b1.Name, string(models.TeamSideHome), tsB2023)
	createMPWithCreatedAt(teamB, matchB2024, &b2, b2.Name, string(models.TeamSideAway), tsB2024)
	createMPWithCreatedAt(teamB, matchB2026, &b1, b1.Name, string(models.TeamSideHome), tsB2026)
	createMPWithCreatedAt(teamB, matchB2026, nil, "Fantasma A", string(models.TeamSideAway), tsB2026)

	for _, pair := range []struct {
		m      models.HockeyMatch
		ts     time.Time
		scorer *models.Player
		sName  string
		assist *models.Player
		aName  *string
	}{
		{matchB2023, tsB2023, &b1, b1.Name, &b2, &b2.Name},
		{matchB2024, tsB2024, nil, "Fantasma B", nil, &orphanAssistNameA},
		{matchB2026, tsB2026, nil, "Fantasma A", &b1, &b1.Name},
		{matchB2026, tsB2026, &b1, b1.Name, nil, nil},
	} {
		client.Create(factories.Goal.For("hockey_match", pair.m), func(g *models.Goal) {
			g.UserID = teamB.ID
			g.Team = string(models.TeamSideHome)
			if pair.scorer != nil {
				id := pair.scorer.ID
				g.ScorerID = &id
			} else {
				g.ScorerID = nil
			}
			g.ScorerName = pair.sName
			if pair.assist != nil {
				id := pair.assist.ID
				g.AssistID = &id
			} else {
				g.AssistID = nil
			}
			g.AssistName = pair.aName
			g.RecordedAt = pair.ts
		})
	}

	after := takeSnapshot(t)

	if !reflect.DeepEqual(before.CardAll, after.CardAll) {
		t.Fatalf("CardAll changed after seeding B:\nbefore=%+v\nafter =%+v", before.CardAll, after.CardAll)
	}
	if !reflect.DeepEqual(before.Card2026, after.Card2026) {
		t.Fatalf("Card2026 changed after seeding B:\nbefore=%+v\nafter =%+v", before.Card2026, after.Card2026)
	}
	if !reflect.DeepEqual(before.MatchesAll, after.MatchesAll) {
		t.Fatalf("MatchesAll changed after seeding B:\nbefore=%+v\nafter =%+v", before.MatchesAll, after.MatchesAll)
	}
	if !reflect.DeepEqual(before.Matches2026, after.Matches2026) {
		t.Fatalf("Matches2026 changed after seeding B:\nbefore=%+v\nafter =%+v", before.Matches2026, after.Matches2026)
	}
	if !reflect.DeepEqual(before.TrendAll, after.TrendAll) {
		t.Fatalf("TrendAll changed after seeding B:\nbefore=%+v\nafter =%+v", before.TrendAll, after.TrendAll)
	}
	if !reflect.DeepEqual(before.Trend2026, after.Trend2026) {
		t.Fatalf("Trend2026 changed after seeding B:\nbefore=%+v\nafter =%+v", before.Trend2026, after.Trend2026)
	}
	if !reflect.DeepEqual(before.GoalCounts, after.GoalCounts) {
		t.Fatalf("GoalCounts changed after seeding B:\nbefore=%+v\nafter =%+v", before.GoalCounts, after.GoalCounts)
	}
	if !reflect.DeepEqual(before.RankingAll, after.RankingAll) {
		t.Fatalf("RankingAll changed after seeding B:\nbefore=%+v\nafter =%+v", before.RankingAll, after.RankingAll)
	}
	if !reflect.DeepEqual(before.Ranking2026, after.Ranking2026) {
		t.Fatalf("Ranking2026 changed after seeding B:\nbefore=%+v\nafter =%+v", before.Ranking2026, after.Ranking2026)
	}
	if !reflect.DeepEqual(before.AttendanceAll, after.AttendanceAll) {
		t.Fatalf("AttendanceAll changed after seeding B:\nbefore=%+v\nafter =%+v", before.AttendanceAll, after.AttendanceAll)
	}
	if !reflect.DeepEqual(before.Attendance2026, after.Attendance2026) {
		t.Fatalf("Attendance2026 changed after seeding B:\nbefore=%+v\nafter =%+v", before.Attendance2026, after.Attendance2026)
	}
	if !reflect.DeepEqual(before.YearsMatches, after.YearsMatches) {
		t.Fatalf("YearsMatches changed after seeding B:\nbefore=%+v\nafter =%+v", before.YearsMatches, after.YearsMatches)
	}
	if !reflect.DeepEqual(before.YearsMP, after.YearsMP) {
		t.Fatalf("YearsMP changed after seeding B:\nbefore=%+v\nafter =%+v", before.YearsMP, after.YearsMP)
	}
	for _, path := range httpPaths {
		if before.HTTPPropsByPath[path] != after.HTTPPropsByPath[path] {
			t.Fatalf("HTTP Inertia props for %s changed after seeding B:\nbefore=%s\nafter =%s",
				path, before.HTTPPropsByPath[path], after.HTTPPropsByPath[path])
		}
	}

	// CountGoalsByMatchID(ctxA, [B match IDs]) must return empty map.
	foreignCounts, err := tenancy.CountGoalsByMatchID(ctxA, []int64{matchB2023.ID, matchB2024.ID, matchB2026.ID})
	if err != nil {
		t.Fatalf("CountGoalsByMatchID foreign IDs: %v", err)
	}
	if len(foreignCounts) != 0 {
		t.Fatalf("expected empty map for foreign match IDs, got %v", foreignCounts)
	}
	mixedCounts, err := tenancy.CountGoalsByMatchID(ctxA, []int64{matchA2025.ID, matchB2023.ID})
	if err != nil {
		t.Fatalf("CountGoalsByMatchID mixed IDs: %v", err)
	}
	if len(mixedCounts) != 1 || mixedCounts[matchA2025.ID] != 2 {
		t.Fatalf("expected only matchA2025=2 in mixed Counts, got %v", mixedCounts)
	}

	// Unauthenticated context must fail with auth.ErrUnauthenticated.
	guestCtx := client.Context()
	if _, err := tenancy.ReadPlayerCardAggregates(guestCtx, a1.ID, nil, nil); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest ReadPlayerCardAggregates err=%v", err)
	}
	if _, err := tenancy.PaginatePlayerMatches(guestCtx, a1.ID, nil, nil, page1); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest PaginatePlayerMatches err=%v", err)
	}
	if _, err := tenancy.ReadPlayerTrendEntries(guestCtx, a1.ID, nil, nil); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest ReadPlayerTrendEntries err=%v", err)
	}
	if _, err := tenancy.CountGoalsByMatchID(guestCtx, []int64{matchA2025.ID}); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest CountGoalsByMatchID err=%v", err)
	}
	if _, err := tenancy.ReadTeamRankingAggregates(guestCtx, nil, nil); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest ReadTeamRankingAggregates err=%v", err)
	}
	if _, err := tenancy.ReadTeamAttendanceAggregates(guestCtx, nil, nil); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest ReadTeamAttendanceAggregates err=%v", err)
	}
	if _, err := tenancy.ReadAvailableYearTimestamps(guestCtx, true); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest ReadAvailableYearTimestamps err=%v", err)
	}
}

func extractCanonicalInertiaProps(t *testing.T, body string) string {
	t.Helper()
	matches := inertiaDataPageRe.FindStringSubmatch(body)
	if len(matches) != 2 {
		t.Fatalf("missing inertia data-page in response")
	}
	var page struct {
		Component string         `json:"component"`
		Props     map[string]any `json:"props"`
	}
	if err := json.Unmarshal([]byte(matches[1]), &page); err != nil {
		t.Fatalf("unmarshal inertia data-page: %v", err)
	}
	raw, err := json.Marshal(map[string]any{
		"component": page.Component,
		"props":     page.Props,
	})
	if err != nil {
		t.Fatalf("marshal canonical props: %v", err)
	}
	return string(raw)
}

func TestAllTenancyAggregatesHaveCrossTenantTests(t *testing.T) {
	for name, reason := range tenancyCorePrimitives {
		if strings.TrimSpace(reason) == "" {
			t.Fatalf("tenancyCorePrimitives[%q] must have a non-empty justification", name)
		}
		if _, dup := tenancyAggregateIsolationRegistry[name]; dup {
			t.Fatalf("function %q cannot be in both tenancyCorePrimitives and tenancyAggregateIsolationRegistry", name)
		}
	}

	root := findRepoRoot(t)
	exportedFuncs := collectExportedTenancyFuncs(t, filepath.Join(root, "tenancy"))
	if len(exportedFuncs) == 0 {
		t.Fatal("expected exported functions in tenancy/")
	}

	for _, fnName := range exportedFuncs {
		if _, isCore := tenancyCorePrimitives[fnName]; isCore {
			continue
		}
		testName, ok := tenancyAggregateIsolationRegistry[fnName]
		if !ok {
			t.Fatalf("exported tenancy function %q is missing a cross-tenant test entry in tenancyAggregateIsolationRegistry", fnName)
		}
		if !strings.HasPrefix(testName, "TestCrossTenantAggregate_") {
			t.Fatalf("registered test %q for tenancy.%s must start with TestCrossTenantAggregate_", testName, fnName)
		}
	}

	exportedSet := make(map[string]bool, len(exportedFuncs))
	for _, fnName := range exportedFuncs {
		exportedSet[fnName] = true
	}
	for name := range tenancyCorePrimitives {
		if !exportedSet[name] {
			t.Fatalf("tenancyCorePrimitives lists non-existent function %q", name)
		}
	}
	for name := range tenancyAggregateIsolationRegistry {
		if !exportedSet[name] {
			t.Fatalf("tenancyAggregateIsolationRegistry lists non-existent function %q", name)
		}
	}

	featureFuncs, fileAliases := parseFeatureTestFuncsWithTenancyAliases(t, filepath.Join(root, "tests", "feature"))

	for fnName, testName := range tenancyAggregateIsolationRegistry {
		fn, ok := featureFuncs[testName]
		if !ok {
			t.Fatalf("tenancy.%s isolation test %q not found in tests/feature/*_test.go", fnName, testName)
		}
		if skipCall, hasSkip := funcHasSkip(fn, featureFuncs, map[string]bool{}); hasSkip {
			t.Fatalf("tenancy.%s isolation test %q must not call %s", fnName, testName, skipCall)
		}
		if !funcCallsTenancyMethod(fn, fnName, featureFuncs, fileAliases, map[string]bool{}) {
			t.Fatalf("tenancy.%s isolation test %q does not invoke tenancy.%s", fnName, testName, fnName)
		}
	}
}

func collectExportedTenancyFuncs(t *testing.T, tenancyDir string) []string {
	t.Helper()

	entries, err := os.ReadDir(tenancyDir)
	if err != nil {
		t.Fatalf("read tenancy dir: %v", err)
	}
	fset := token.NewFileSet()
	var funcs []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(fset, filepath.Join(tenancyDir, entry.Name()), nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", entry.Name(), err)
		}
		for _, decl := range parsed.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !ast.IsExported(fn.Name.Name) {
				continue
			}
			funcs = append(funcs, fn.Name.Name)
		}
	}
	slices.Sort(funcs)
	return funcs
}

func parseFeatureTestFuncsWithTenancyAliases(t *testing.T, dir string) (map[string]*ast.FuncDecl, map[*ast.FuncDecl]map[string]bool) {
	t.Helper()

	funcs := map[string]*ast.FuncDecl{}
	aliasesByFunc := map[*ast.FuncDecl]map[string]bool{}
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
		tenancyAliases := map[string]bool{}
		for _, imp := range file.Imports {
			if strings.Trim(imp.Path.Value, `"`) != "app/tenancy" {
				continue
			}
			name := "tenancy"
			if imp.Name != nil {
				name = imp.Name.Name
			}
			if name != "_" && name != "." {
				tenancyAliases[name] = true
			}
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Body == nil {
				continue
			}
			funcs[fn.Name.Name] = fn
			aliasesByFunc[fn] = tenancyAliases
		}
		return nil
	})
	if err != nil {
		t.Fatalf("parse feature tests: %v", err)
	}
	return funcs, aliasesByFunc
}

func funcCallsTenancyMethod(
	fn *ast.FuncDecl,
	targetMethod string,
	all map[string]*ast.FuncDecl,
	aliasesByFunc map[*ast.FuncDecl]map[string]bool,
	visited map[string]bool,
) bool {
	if fn == nil || fn.Body == nil || visited[fn.Name.Name] {
		return false
	}
	visited[fn.Name.Name] = true
	aliases := aliasesByFunc[fn]

	found := false
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel := unwrapSelector(call.Fun); sel != nil {
			if pkgIdent, ok := sel.X.(*ast.Ident); ok && aliases[pkgIdent.Name] && sel.Sel.Name == targetMethod {
				found = true
				return false
			}
		}
		if helperName := calledIdentName(call.Fun); helperName != "" {
			if helper, exists := all[helperName]; exists && funcCallsTenancyMethod(helper, targetMethod, all, aliasesByFunc, visited) {
				found = true
				return false
			}
		}
		return true
	})
	return found
}
