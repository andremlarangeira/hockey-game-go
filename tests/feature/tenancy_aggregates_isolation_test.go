package feature_test

import (
	"context"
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
	"Owned":              "helper de filtro Filter[T] por user_id, coberto por TestTenantIsolation_*",
	"ActivePlayers":      "escopo Filter[models.Player] archived_at IS NULL, coberto por players_test.go",
	"ArchivedPlayers":    "escopo Filter[models.Player] archived_at IS NOT NULL, coberto por players_test.go",
	"Query":              "leitura genérica escopada por user_id + SoftDeletes, coberta por TestTenantCannotListOrReadOtherTenantRecords e TestTenantIsolation_*",
	"QueryWithTrashed":   "leitura genérica escopada por user_id incluindo soft-deleted, coberta por TestTenancyDeleteWhereAndHasForeignIDs",
	"Find":               "resolução de rota escopada por user_id, coberta por TestTenantIsolation_*",
	"FindByID":           "busca por ID escopada por user_id, coberta por TestTenantIsolation_*",
	"Create":             "inserção escopada forçando user_id + TenantRefs, coberta por TestTenantIsolation_*",
	"Update":             "atualização por ID com allowlist + TenantRefs, coberta por TestTenancyUpdateAllowlist e TestTenantIsolation_*",
	"UpdateWhere":        "atualização filtrada em lote escopada por user_id, coberta por TestTenancyUpdateWhereAndUpdateCurrentUser",
	"UpdateCurrentUser":  "atualização do perfil do usuário autenticado com allowlist, coberta por TestTenancyUpdateWhereAndUpdateCurrentUser",
	"Delete":             "remoção/soft-delete por ID escopada por user_id, coberta por TestTenantIsolation_*",
	"SoftDelete":         "alias explícito de Delete para SoftDeletes, coberto por TestTenantIsolation_ChampionshipGameEvent",
	"DeleteWhere":        "remoção/soft-delete filtrada em lote escopada por user_id, coberta por TestTenancyDeleteWhereAndHasForeignIDs",
	"HasForeignIDs":      "detecção de IDs pertencentes a outro tenant, coberta por TestTenancyDeleteWhereAndHasForeignIDs",
	"Restore":            "restauração de SoftDeletes escopada por user_id, coberta por TestTenantIsolation_ChampionshipGameEvent",
	"HashPublicToken":    "helper criptográfico puro de hash SHA-256 para tokens públicos, sem acesso ao banco",
	"EncryptPublicToken": "helper criptográfico de cifra crypt.Encrypted[string] para tokens públicos, sem acesso ao banco",
}

var tenancyAggregateIsolationRegistry = map[string]string{
	"ReadPlayerCardAggregates":             "TestCrossTenantAggregate_PlayerStats",
	"PaginatePlayerMatches":                "TestCrossTenantAggregate_PlayerStats",
	"ReadPlayerTrendEntries":               "TestCrossTenantAggregate_PlayerStats",
	"CountGoalsByMatchID":                  "TestCrossTenantAggregate_PlayerStats",
	"ReadTeamRankingAggregates":            "TestCrossTenantAggregate_PlayerStats",
	"ReadTeamAttendanceAggregates":         "TestCrossTenantAggregate_PlayerStats",
	"ReadAvailableYearTimestamps":          "TestCrossTenantAggregate_PlayerStats",
	"InsertPlayerRelinks":                  "TestCrossTenantAggregate_RelinkerAndBackfill",
	"ReadPlayerRelinksForCurrentUser":      "TestCrossTenantAggregate_RelinkerAndBackfill",
	"DeletePlayerRelinksForCurrentUser":    "TestCrossTenantAggregate_RelinkerAndBackfill",
	"InsertMatchPlayersOrIgnore":           "TestCrossTenantAggregate_RelinkerAndBackfill",
	"ForEachTenant":                        "TestCrossTenantAggregate_ForEachTenant",
	"EnableMatchPublicLink":                "TestCrossTenantAggregate_PublicLinks",
	"RegenerateMatchPublicLink":            "TestCrossTenantAggregate_PublicLinks",
	"DisableMatchPublicLink":               "TestCrossTenantAggregate_PublicLinks",
	"EnablePlayerPublicLink":               "TestCrossTenantAggregate_PublicLinks",
	"RegeneratePlayerPublicLink":           "TestCrossTenantAggregate_PublicLinks",
	"DisablePlayerPublicLink":              "TestCrossTenantAggregate_PublicLinks",
	"EnableChampionshipPublicLink":         "TestCrossTenantAggregate_PublicLinks",
	"RegenerateChampionshipPublicLink":     "TestCrossTenantAggregate_PublicLinks",
	"DisableChampionshipPublicLink":        "TestCrossTenantAggregate_PublicLinks",
	"ResolvePublicMatch":                   "TestCrossTenantAggregate_PublicLinks",
	"ResolvePublicPlayer":                  "TestCrossTenantAggregate_PublicLinks",
	"ResolvePublicChampionship":            "TestCrossTenantAggregate_PublicLinks",
	"ResolvePublicChampionshipGame":        "TestCrossTenantAggregate_PublicLinks",
	"LockChampionship":                     "TestCrossTenantAggregate_ChampionshipLocks",
	"LockChampionshipTeam":                 "TestCrossTenantAggregate_ChampionshipLocks",
	"LockChampionshipTeams":                "TestCrossTenantAggregate_ChampionshipLocks",
	"LockChampionshipPlayer":               "TestCrossTenantAggregate_ChampionshipLocks",
	"LockChampionshipGame":                 "TestCrossTenantAggregate_ChampionshipLocks",
	"LockChampionshipGames":                "TestCrossTenantAggregate_ChampionshipLocks",
	"LockChampionshipGameEventWithTrashed": "TestCrossTenantAggregate_ChampionshipLocks",
}

func TestCrossTenantAggregate_PlayerStats(t *testing.T) {
	client := tests.New(t)
	teamA := client.Create(factories.User)
	ctxA := client.ActingAs(&teamA).Context()

	a1 := client.Create(factories.Player.For(teamA, "user"), func(p *models.Player) {
		p.Name = "Ana A"
		p.JerseyNumber = 10
		p.Level = numeric.MustParse("4.5")
	})
	a2 := client.Create(factories.Player.For(teamA, "user"), func(p *models.Player) {
		p.Name = "Bia A"
		p.JerseyNumber = 11
		p.Level = numeric.MustParse("4.0")
	})
	aArchAt := time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC)
	aArch := client.Create(factories.Player.For(teamA, "user"), func(p *models.Player) {
		p.Name = "Vet A"
		p.JerseyNumber = 90
		p.Level = numeric.MustParse("3.5")
		p.ArchivedAt = &aArchAt
		p.Present = false
	})

	tsA2025 := time.Date(2025, 6, 15, 20, 0, 0, 0, time.UTC)
	tsA2026 := time.Date(2026, 3, 10, 20, 0, 0, 0, time.UTC)

	matchA2025 := client.Create(factories.HockeyMatch.For(teamA, "user"), func(m *models.HockeyMatch) {
		m.HomeScore = 2
		m.AwayScore = 0
		m.StartedAt = new(tsA2025.Add(-30 * time.Minute))
		m.FinishedAt = &tsA2025
	})
	matchA2026 := client.Create(factories.HockeyMatch.For(teamA, "user"), func(m *models.HockeyMatch) {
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
		mp := client.Create(factories.MatchPlayer.For(match, "hockey_match"), func(mp *models.MatchPlayer) {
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
	client.Create(factories.Goal.For(matchA2025, "hockey_match"), func(g *models.Goal) {
		g.UserID = teamA.ID
		g.Team = string(models.TeamSideHome)
		g.ScorerID = &a1.ID
		g.ScorerName = a1.Name
		g.AssistID = &a2.ID
		g.AssistName = &a2.Name
		g.RecordedAt = tsA2025
	})
	client.Create(factories.Goal.For(matchA2025, "hockey_match"), func(g *models.Goal) {
		g.UserID = teamA.ID
		g.Team = string(models.TeamSideHome)
		g.ScorerID = &a2.ID
		g.ScorerName = a2.Name
		g.AssistID = &a1.ID
		g.AssistName = &a1.Name
		g.RecordedAt = tsA2025
	})
	orphanAssistNameA := "Garcom Orfao A"
	client.Create(factories.Goal.For(matchA2026, "hockey_match"), func(g *models.Goal) {
		g.UserID = teamA.ID
		g.Team = string(models.TeamSideAway)
		g.ScorerID = nil
		g.ScorerName = "Fantasma A"
		g.AssistID = nil
		g.AssistName = &orphanAssistNameA
		g.RecordedAt = tsA2026
	})
	client.Create(factories.Goal.For(matchA2026, "hockey_match"), func(g *models.Goal) {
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
	b1 := client.Create(factories.Player.For(teamB, "user"), func(p *models.Player) {
		p.Name = "Carlos B"
		p.JerseyNumber = 10
	})
	b2 := client.Create(factories.Player.For(teamB, "user"), func(p *models.Player) {
		p.Name = "Duda B"
		p.JerseyNumber = 11
	})
	bArchAt := time.Date(2026, 1, 6, 12, 0, 0, 0, time.UTC)
	_ = client.Create(factories.Player.For(teamB, "user"), func(p *models.Player) {
		p.Name = "Vet B"
		p.JerseyNumber = 90
		p.ArchivedAt = &bArchAt
		p.Present = false
	})

	tsB2023 := time.Date(2023, 2, 10, 20, 0, 0, 0, time.UTC)
	tsB2024 := time.Date(2024, 8, 20, 20, 0, 0, 0, time.UTC)
	tsB2026 := time.Date(2026, 3, 15, 20, 0, 0, 0, time.UTC)

	matchB2023 := client.Create(factories.HockeyMatch.For(teamB, "user"), func(m *models.HockeyMatch) {
		m.StartedAt = new(tsB2023.Add(-30 * time.Minute))
		m.FinishedAt = &tsB2023
	})
	matchB2024 := client.Create(factories.HockeyMatch.For(teamB, "user"), func(m *models.HockeyMatch) {
		m.StartedAt = new(tsB2024.Add(-30 * time.Minute))
		m.FinishedAt = &tsB2024
	})
	matchB2026 := client.Create(factories.HockeyMatch.For(teamB, "user"), func(m *models.HockeyMatch) {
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
		client.Create(factories.Goal.For(pair.m, "hockey_match"), func(g *models.Goal) {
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

	// Foreign playerID (b1, who has matches/appearances/goals/assists in 2023 and 2026)
	// queried in ctxA must yield zero games/goals/assists/matches/trend in both all and windowed queries.
	for _, periodCase := range []struct {
		name             string
		startUTC, endUTC *time.Time
		wantTotalMatches int
	}{
		{name: "all", startUTC: nil, endUTC: nil, wantTotalMatches: before.CardAll.TotalMatches},
		{name: "2026", startUTC: &start2026, endUTC: &end2026, wantTotalMatches: before.Card2026.TotalMatches},
	} {
		foreignCard, err := tenancy.ReadPlayerCardAggregates(ctxA, b1.ID, periodCase.startUTC, periodCase.endUTC)
		if err != nil {
			t.Fatalf("ReadPlayerCardAggregates foreign player (%s): %v", periodCase.name, err)
		}
		if foreignCard.TotalMatches != periodCase.wantTotalMatches ||
			foreignCard.Games != 0 ||
			foreignCard.Goals != 0 ||
			foreignCard.Assists != 0 ||
			foreignCard.LastPlayedAt != nil {
			t.Fatalf("foreign player ReadPlayerCardAggregates (%s) leaked data: got %+v (want TotalMatches=%d, zeros, nil LastPlayedAt)",
				periodCase.name, foreignCard, periodCase.wantTotalMatches)
		}

		foreignMatches, err := tenancy.PaginatePlayerMatches(ctxA, b1.ID, periodCase.startUTC, periodCase.endUTC, page1)
		if err != nil {
			t.Fatalf("PaginatePlayerMatches foreign player (%s): %v", periodCase.name, err)
		}
		if foreignMatches.Total() != 0 || len(foreignMatches.Items()) != 0 {
			t.Fatalf("foreign player PaginatePlayerMatches (%s) leaked matches: total=%d items=%+v",
				periodCase.name, foreignMatches.Total(), foreignMatches.Items())
		}

		foreignTrend, err := tenancy.ReadPlayerTrendEntries(ctxA, b1.ID, periodCase.startUTC, periodCase.endUTC)
		if err != nil {
			t.Fatalf("ReadPlayerTrendEntries foreign player (%s): %v", periodCase.name, err)
		}
		if len(foreignTrend) != 0 {
			t.Fatalf("foreign player ReadPlayerTrendEntries (%s) leaked trend entries: %+v",
				periodCase.name, foreignTrend)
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

func TestCrossTenantAggregate_ForEachTenant(t *testing.T) {
	client := tests.New(t)
	logoPath := "logos/tenant-a.png"
	teamA := client.Create(factories.User, func(u *models.User) {
		u.Name = "Time A"
		u.Email = "a-foreach@example.test"
		u.LogoPath = &logoPath
		u.PrimaryColor = "#166534"
		u.SecondaryColor = "#f59e0b"
	})
	teamB := client.Create(factories.User, func(u *models.User) {
		u.Name = "Time B"
		u.Email = "b-foreach@example.test"
		u.PrimaryColor = "#2563eb"
		u.SecondaryColor = "#dc2626"
	})

	playerA := client.Create(factories.Player.For(teamA, "user"), func(p *models.Player) {
		p.Name = "Jogador A"
		p.JerseyNumber = 10
	})
	playerB := client.Create(factories.Player.For(teamB, "user"), func(p *models.Player) {
		p.Name = "Jogador B"
		p.JerseyNumber = 20
	})

	var seenIDs []int64
	seenPlayersByTenant := map[int64][]int64{}

	if err := tenancy.ForEachTenant(client.Context(), func(tenantCtx context.Context) error {
		u := models.CurrentUser(tenantCtx)
		if u == nil {
			t.Fatal("expected current user inside ForEachTenant callback")
		}
		if u.Name != "" || u.Email != "" || u.Password != "" || u.LogoPath != nil || u.RememberToken != nil || u.PrimaryColor != "" || u.SecondaryColor != "" {
			t.Fatalf("expected ForEachTenant to load ONLY users.id, got populated fields: %+v", u)
		}

		seenIDs = append(seenIDs, u.ID)
		players, err := tenancy.Query[models.Player](tenantCtx, nil).OrderBy("id").Get(tenantCtx)
		if err != nil {
			return err
		}
		for _, p := range players {
			seenPlayersByTenant[u.ID] = append(seenPlayersByTenant[u.ID], p.ID)
		}
		return nil
	}); err != nil {
		t.Fatalf("ForEachTenant: %v", err)
	}

	wantIDs := []int64{teamA.ID, teamB.ID}
	slices.Sort(wantIDs)
	if !slices.Equal(seenIDs, wantIDs) {
		t.Fatalf("seen tenant IDs = %v, want %v", seenIDs, wantIDs)
	}
	if !slices.Equal(seenPlayersByTenant[teamA.ID], []int64{playerA.ID}) {
		t.Fatalf("tenant A players inside ForEachTenant = %v, want [%d]", seenPlayersByTenant[teamA.ID], playerA.ID)
	}
	if !slices.Equal(seenPlayersByTenant[teamB.ID], []int64{playerB.ID}) {
		t.Fatalf("tenant B players inside ForEachTenant = %v, want [%d]", seenPlayersByTenant[teamB.ID], playerB.ID)
	}

	// Returning an error from fn must stop iteration immediately.
	sentinelErr := errors.New("stop after first tenant")
	calls := 0
	err := tenancy.ForEachTenant(client.Context(), func(tenantCtx context.Context) error {
		calls++
		return sentinelErr
	})
	if !errors.Is(err, sentinelErr) {
		t.Fatalf("ForEachTenant error = %v, want sentinelErr", err)
	}
	if calls != 1 {
		t.Fatalf("expected ForEachTenant to stop at first error (calls=1), got %d", calls)
	}
}

func TestCrossTenantAggregate_PublicLinks(t *testing.T) {
	client := tests.New(t)
	teamA := client.Create(factories.User, func(u *models.User) {
		u.PrimaryColor = "#0f766e"
		u.SecondaryColor = "#eab308"
	})
	teamB := client.Create(factories.User, func(u *models.User) {
		u.PrimaryColor = "#dc2626"
		u.SecondaryColor = "#2563eb"
	})

	ctxA := client.ActingAs(&teamA).Context()
	ctxB := client.ActingAs(&teamB).Context()
	guestCtx := client.Context()

	pA := client.Create(factories.Player.For(teamA, "user"), func(p *models.Player) {
		p.Name = "Craque Igual"
		p.JerseyNumber = 10
	})
	pB := client.Create(factories.Player.For(teamB, "user"), func(p *models.Player) {
		p.Name = "Craque Igual"
		p.JerseyNumber = 10
	})

	matchA := client.Create(factories.HockeyMatch.For(teamA, "user"), func(m *models.HockeyMatch) {
		m.HomeScore = 2
		m.AwayScore = 1
	})
	matchB := client.Create(factories.HockeyMatch.For(teamB, "user"), func(m *models.HockeyMatch) {
		m.HomeScore = 5
		m.AwayScore = 0
	})

	client.Create(factories.MatchPlayer.For(matchA, "hockey_match"), func(mp *models.MatchPlayer) {
		mp.UserID = teamA.ID
		mp.PlayerID = &pA.ID
		mp.PlayerName = pA.Name
		mp.Team = string(models.TeamSideHome)
		mp.Present = true
	})
	client.Create(factories.MatchPlayer.For(matchB, "hockey_match"), func(mp *models.MatchPlayer) {
		mp.UserID = teamB.ID
		mp.PlayerID = &pB.ID
		mp.PlayerName = pB.Name
		mp.Team = string(models.TeamSideHome)
		mp.Present = true
	})

	client.Create(factories.Goal.For(matchA, "hockey_match"), func(g *models.Goal) {
		g.UserID = teamA.ID
		g.Team = string(models.TeamSideHome)
		g.ScorerID = &pA.ID
		g.ScorerName = pA.Name
	})
	for range 4 {
		client.Create(factories.Goal.For(matchB, "hockey_match"), func(g *models.Goal) {
			g.UserID = teamB.ID
			g.Team = string(models.TeamSideHome)
			g.ScorerID = &pB.ID
			g.ScorerName = pB.Name
		})
	}

	// Unauthenticated writes must fail with auth.ErrUnauthenticated.
	if _, err := tenancy.EnableMatchPublicLink(guestCtx, matchA.ID); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest EnableMatchPublicLink err=%v", err)
	}
	if _, err := tenancy.RegenerateMatchPublicLink(guestCtx, matchA.ID); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest RegenerateMatchPublicLink err=%v", err)
	}
	if err := tenancy.DisableMatchPublicLink(guestCtx, matchA.ID); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest DisableMatchPublicLink err=%v", err)
	}
	if _, err := tenancy.EnablePlayerPublicLink(guestCtx, pA.ID); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest EnablePlayerPublicLink err=%v", err)
	}
	if _, err := tenancy.RegeneratePlayerPublicLink(guestCtx, pA.ID); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest RegeneratePlayerPublicLink err=%v", err)
	}
	if err := tenancy.DisablePlayerPublicLink(guestCtx, pA.ID); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest DisablePlayerPublicLink err=%v", err)
	}

	// Tenant B cannot enable, regenerate, or disable tenant A's match or player links.
	if _, err := tenancy.EnableMatchPublicLink(ctxB, matchA.ID); !db.IsNotFound(err) {
		t.Fatalf("cross-tenant EnableMatchPublicLink err=%v, want not found", err)
	}
	if _, err := tenancy.RegenerateMatchPublicLink(ctxB, matchA.ID); !db.IsNotFound(err) {
		t.Fatalf("cross-tenant RegenerateMatchPublicLink err=%v, want not found", err)
	}
	if err := tenancy.DisableMatchPublicLink(ctxB, matchA.ID); !db.IsNotFound(err) {
		t.Fatalf("cross-tenant DisableMatchPublicLink err=%v, want not found", err)
	}
	if _, err := tenancy.EnablePlayerPublicLink(ctxB, pA.ID); !db.IsNotFound(err) {
		t.Fatalf("cross-tenant EnablePlayerPublicLink err=%v, want not found", err)
	}
	if _, err := tenancy.RegeneratePlayerPublicLink(ctxB, pA.ID); !db.IsNotFound(err) {
		t.Fatalf("cross-tenant RegeneratePlayerPublicLink err=%v, want not found", err)
	}
	if err := tenancy.DisablePlayerPublicLink(ctxB, pA.ID); !db.IsNotFound(err) {
		t.Fatalf("cross-tenant DisablePlayerPublicLink err=%v, want not found", err)
	}

	// Owner enables match & player public links, reusing on second Enable, and changing on Regenerate.
	matchTok1, err := tenancy.EnableMatchPublicLink(ctxA, matchA.ID)
	if err != nil {
		t.Fatalf("EnableMatchPublicLink: %v", err)
	}
	if len(matchTok1) != tenancy.PublicTokenLength {
		t.Fatalf("match token len = %d, want %d", len(matchTok1), tenancy.PublicTokenLength)
	}
	matchTokReuse, err := tenancy.EnableMatchPublicLink(ctxA, matchA.ID)
	if err != nil || matchTokReuse != matchTok1 {
		t.Fatalf("expected EnableMatchPublicLink to reuse existing token, err=%v", err)
	}

	playerTok1, err := tenancy.EnablePlayerPublicLink(ctxA, pA.ID)
	if err != nil {
		t.Fatalf("EnablePlayerPublicLink: %v", err)
	}
	if len(playerTok1) != tenancy.PublicTokenLength {
		t.Fatalf("player token len = %d, want %d", len(playerTok1), tenancy.PublicTokenLength)
	}

	// Verify DB columns store SHA-256 hash (64 hex chars) and encrypted ciphertext (not plaintext).
	type rawTokenCols struct {
		PublicTokenHash *string
		PublicTokenEnc  *string
		PublicEnabledAt *time.Time
	}
	rawMatch, err := db.Table("matches").
		Select("public_token_hash", "public_token_enc", "public_enabled_at").
		WhereEq("id", matchA.ID).
		First[rawTokenCols](guestCtx)
	if err != nil {
		t.Fatalf("read raw match token columns: %v", err)
	}
	if rawMatch.PublicTokenHash == nil || len(*rawMatch.PublicTokenHash) != 64 {
		t.Fatalf("expected 64-char SHA-256 match hash, got %v", rawMatch.PublicTokenHash)
	}
	if rawMatch.PublicTokenEnc == nil || *rawMatch.PublicTokenEnc == "" || *rawMatch.PublicTokenEnc == matchTok1 {
		t.Fatal("expected match public_token_enc to store ciphertext distinct from plaintext token")
	}
	if rawMatch.PublicEnabledAt == nil {
		t.Fatal("expected match public_enabled_at to be set")
	}

	// ResolvePublicMatch returns only tenant A's match & goals, even if called from guest or ctxB.
	resolvedMatch, err := tenancy.ResolvePublicMatch(ctxB, matchTok1)
	if err != nil {
		t.Fatalf("ResolvePublicMatch: %v", err)
	}
	if resolvedMatch.Match.ID != matchA.ID || resolvedMatch.Match.UserID != teamA.ID || len(resolvedMatch.Goals) != 1 {
		t.Fatalf("unexpected resolved match: id=%d user=%d goals=%d", resolvedMatch.Match.ID, resolvedMatch.Match.UserID, len(resolvedMatch.Goals))
	}

	// ResolvePublicPlayer returns only tenant A's player, stats (1 goal, 1 game), and colors, ignoring tenant B's 4 goals.
	resolvedPlayer, err := tenancy.ResolvePublicPlayer(ctxB, playerTok1)
	if err != nil {
		t.Fatalf("ResolvePublicPlayer: %v", err)
	}
	if resolvedPlayer.Player.ID != pA.ID ||
		resolvedPlayer.Player.UserID != teamA.ID ||
		resolvedPlayer.Aggregates.Goals != 1 ||
		resolvedPlayer.Aggregates.Games != 1 ||
		resolvedPlayer.Aggregates.TotalMatches != 1 ||
		resolvedPlayer.PrimaryColor != "#0f766e" ||
		resolvedPlayer.SecondaryColor != "#eab308" {
		t.Fatalf("unexpected resolved player isolation: %+v", resolvedPlayer)
	}

	// Cross-type token (match token on player resolver and vice-versa) and invalid formats fail with ErrPublicLinkNotFound.
	if _, err := tenancy.ResolvePublicPlayer(guestCtx, matchTok1); !errors.Is(err, tenancy.ErrPublicLinkNotFound) {
		t.Fatalf("match token on ResolvePublicPlayer err=%v, want ErrPublicLinkNotFound", err)
	}
	if _, err := tenancy.ResolvePublicMatch(guestCtx, playerTok1); !errors.Is(err, tenancy.ErrPublicLinkNotFound) {
		t.Fatalf("player token on ResolvePublicMatch err=%v, want ErrPublicLinkNotFound", err)
	}
	for _, bad := range []string{"", "short", strings.Repeat("!", 40), strings.Repeat("Z", 40)} {
		if _, err := tenancy.ResolvePublicMatch(guestCtx, bad); !errors.Is(err, tenancy.ErrPublicLinkNotFound) {
			t.Fatalf("bad token len=%d on ResolvePublicMatch err=%v", len(bad), err)
		}
		if _, err := tenancy.ResolvePublicPlayer(guestCtx, bad); !errors.Is(err, tenancy.ErrPublicLinkNotFound) {
			t.Fatalf("bad token len=%d on ResolvePublicPlayer err=%v", len(bad), err)
		}
	}

	// Regenerating invalidates old token and activates new token.
	matchTok2, err := tenancy.RegenerateMatchPublicLink(ctxA, matchA.ID)
	if err != nil || matchTok2 == matchTok1 || len(matchTok2) != tenancy.PublicTokenLength {
		t.Fatalf("RegenerateMatchPublicLink failed: err=%v same=%v", err, matchTok2 == matchTok1)
	}
	if _, err := tenancy.ResolvePublicMatch(guestCtx, matchTok1); !errors.Is(err, tenancy.ErrPublicLinkNotFound) {
		t.Fatalf("old match token still resolved after regenerate: err=%v", err)
	}
	if _, err := tenancy.ResolvePublicMatch(guestCtx, matchTok2); err != nil {
		t.Fatalf("new match token did not resolve: %v", err)
	}

	playerTok2, err := tenancy.RegeneratePlayerPublicLink(ctxA, pA.ID)
	if err != nil || playerTok2 == playerTok1 || len(playerTok2) != tenancy.PublicTokenLength {
		t.Fatalf("RegeneratePlayerPublicLink failed: err=%v same=%v", err, playerTok2 == playerTok1)
	}
	if _, err := tenancy.ResolvePublicPlayer(guestCtx, playerTok1); !errors.Is(err, tenancy.ErrPublicLinkNotFound) {
		t.Fatalf("old player token still resolved after regenerate: err=%v", err)
	}
	if _, err := tenancy.ResolvePublicPlayer(guestCtx, playerTok2); err != nil {
		t.Fatalf("new player token did not resolve: %v", err)
	}

	// Disabling clears tokens and makes resolvers return ErrPublicLinkNotFound.
	if err := tenancy.DisableMatchPublicLink(ctxA, matchA.ID); err != nil {
		t.Fatalf("DisableMatchPublicLink: %v", err)
	}
	if _, err := tenancy.ResolvePublicMatch(guestCtx, matchTok2); !errors.Is(err, tenancy.ErrPublicLinkNotFound) {
		t.Fatalf("disabled match token still resolved: err=%v", err)
	}

	if err := tenancy.DisablePlayerPublicLink(ctxA, pA.ID); err != nil {
		t.Fatalf("DisablePlayerPublicLink: %v", err)
	}
	if _, err := tenancy.ResolvePublicPlayer(guestCtx, playerTok2); !errors.Is(err, tenancy.ErrPublicLinkNotFound) {
		t.Fatalf("disabled player token still resolved: err=%v", err)
	}

	// Championship public links: guest/cross-tenant blocked, owner enable/reuse/regenerate/disable,
	// cross-championship and cross-tenant games blocked uniformly.
	champA := client.Create(factories.Championship.For(teamA, "user"), func(c *models.Championship) {
		c.Name = "Copa A"
	})
	teamChampA1 := client.Create(factories.ChampionshipTeam.For(champA, "championship"), func(tm *models.ChampionshipTeam) {
		tm.UserID = teamA.ID
		tm.Name = "Lobos A"
	})
	teamChampA2 := client.Create(factories.ChampionshipTeam.For(champA, "championship"), func(tm *models.ChampionshipTeam) {
		tm.UserID = teamA.ID
		tm.Name = "Tigres A"
	})
	gameA := client.Create(factories.ChampionshipGame.For(champA, "championship"), func(g *models.ChampionshipGame) {
		g.UserID = teamA.ID
		g.HomeTeamID = &teamChampA1.ID
		g.AwayTeamID = &teamChampA2.ID
		g.SlotKey = "G-A-1-2"
	})

	champB := client.Create(factories.Championship.For(teamB, "user"), func(c *models.Championship) {
		c.Name = "Copa B"
	})
	gameB := client.Create(factories.ChampionshipGame.For(champB, "championship"), func(g *models.ChampionshipGame) {
		g.UserID = teamB.ID
		g.SlotKey = "G-B-1-2"
	})

	if _, err := tenancy.EnableChampionshipPublicLink(guestCtx, champA.ID); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest EnableChampionshipPublicLink err=%v", err)
	}
	if _, err := tenancy.RegenerateChampionshipPublicLink(guestCtx, champA.ID); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest RegenerateChampionshipPublicLink err=%v", err)
	}
	if err := tenancy.DisableChampionshipPublicLink(guestCtx, champA.ID); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest DisableChampionshipPublicLink err=%v", err)
	}

	if _, err := tenancy.EnableChampionshipPublicLink(ctxB, champA.ID); !db.IsNotFound(err) {
		t.Fatalf("cross-tenant EnableChampionshipPublicLink err=%v, want not found", err)
	}
	if _, err := tenancy.RegenerateChampionshipPublicLink(ctxB, champA.ID); !db.IsNotFound(err) {
		t.Fatalf("cross-tenant RegenerateChampionshipPublicLink err=%v, want not found", err)
	}
	if err := tenancy.DisableChampionshipPublicLink(ctxB, champA.ID); !db.IsNotFound(err) {
		t.Fatalf("cross-tenant DisableChampionshipPublicLink err=%v, want not found", err)
	}

	champTok1, err := tenancy.EnableChampionshipPublicLink(ctxA, champA.ID)
	if err != nil || len(champTok1) != tenancy.PublicTokenLength {
		t.Fatalf("EnableChampionshipPublicLink failed: len=%d err=%v", len(champTok1), err)
	}
	champTokReuse, err := tenancy.EnableChampionshipPublicLink(ctxA, champA.ID)
	if err != nil || champTokReuse != champTok1 {
		t.Fatalf("expected EnableChampionshipPublicLink reuse, err=%v", err)
	}

	resolvedChamp, err := tenancy.ResolvePublicChampionship(ctxB, champTok1)
	if err != nil {
		t.Fatalf("ResolvePublicChampionship: %v", err)
	}
	if resolvedChamp.Championship.ID != champA.ID || resolvedChamp.Championship.UserID != teamA.ID ||
		len(resolvedChamp.Teams) != 2 || len(resolvedChamp.Games) != 1 ||
		resolvedChamp.PrimaryColor != "#0f766e" || resolvedChamp.SecondaryColor != "#eab308" {
		t.Fatalf("unexpected resolved championship isolation: %+v", resolvedChamp)
	}

	resolvedGame, err := tenancy.ResolvePublicChampionshipGame(ctxB, champTok1, gameA.ID)
	if err != nil {
		t.Fatalf("ResolvePublicChampionshipGame: %v", err)
	}
	if resolvedGame.Championship.ID != champA.ID || resolvedGame.Game.ID != gameA.ID || len(resolvedGame.Teams) != 2 {
		t.Fatalf("unexpected resolved championship game: %+v", resolvedGame)
	}

	// Foreign game ID and invalid IDs must fail with ErrPublicLinkNotFound.
	if _, err := tenancy.ResolvePublicChampionshipGame(guestCtx, champTok1, gameB.ID); !errors.Is(err, tenancy.ErrPublicLinkNotFound) {
		t.Fatalf("foreign game on ResolvePublicChampionshipGame err=%v, want ErrPublicLinkNotFound", err)
	}
	if _, err := tenancy.ResolvePublicChampionshipGame(guestCtx, champTok1, 0); !errors.Is(err, tenancy.ErrPublicLinkNotFound) {
		t.Fatalf("zero game on ResolvePublicChampionshipGame err=%v, want ErrPublicLinkNotFound", err)
	}
	if _, err := tenancy.ResolvePublicMatch(guestCtx, champTok1); !errors.Is(err, tenancy.ErrPublicLinkNotFound) {
		t.Fatalf("championship token on ResolvePublicMatch err=%v", err)
	}
	if _, err := tenancy.ResolvePublicPlayer(guestCtx, champTok1); !errors.Is(err, tenancy.ErrPublicLinkNotFound) {
		t.Fatalf("championship token on ResolvePublicPlayer err=%v", err)
	}

	champTok2, err := tenancy.RegenerateChampionshipPublicLink(ctxA, champA.ID)
	if err != nil || champTok2 == champTok1 || len(champTok2) != tenancy.PublicTokenLength {
		t.Fatalf("RegenerateChampionshipPublicLink failed: err=%v same=%v", err, champTok2 == champTok1)
	}
	if _, err := tenancy.ResolvePublicChampionship(guestCtx, champTok1); !errors.Is(err, tenancy.ErrPublicLinkNotFound) {
		t.Fatalf("old championship token still resolved: err=%v", err)
	}
	if _, err := tenancy.ResolvePublicChampionship(guestCtx, champTok2); err != nil {
		t.Fatalf("new championship token did not resolve: %v", err)
	}

	if err := tenancy.DisableChampionshipPublicLink(ctxA, champA.ID); err != nil {
		t.Fatalf("DisableChampionshipPublicLink: %v", err)
	}
	if _, err := tenancy.ResolvePublicChampionship(guestCtx, champTok2); !errors.Is(err, tenancy.ErrPublicLinkNotFound) {
		t.Fatalf("disabled championship token still resolved: err=%v", err)
	}
	if _, err := tenancy.ResolvePublicChampionshipGame(guestCtx, champTok2, gameA.ID); !errors.Is(err, tenancy.ErrPublicLinkNotFound) {
		t.Fatalf("disabled championship token game still resolved: err=%v", err)
	}
}

func TestCrossTenantAggregate_ChampionshipLocks(t *testing.T) {
	client := tests.New(t)
	tenantA := client.Create(factories.User)
	tenantB := client.Create(factories.User)
	ctxA := client.ActingAs(&tenantA).Context()
	ctxB := client.ActingAs(&tenantB).Context()
	guestCtx := client.Context()

	champA := client.Create(factories.Championship.For(tenantA, "user"))
	teamA := client.Create(factories.ChampionshipTeam.For(champA, "championship"), func(tm *models.ChampionshipTeam) { tm.UserID = tenantA.ID })
	playerA := client.Create(factories.ChampionshipPlayer.For(teamA, "team"), func(p *models.ChampionshipPlayer) {
		p.UserID = tenantA.ID
		p.ChampionshipID = champA.ID
	})
	gameA := client.Create(factories.ChampionshipGame.For(champA, "championship"), func(g *models.ChampionshipGame) {
		g.UserID = tenantA.ID
		g.SlotKey = "G-A-L1-1-2"
	})
	eventA := client.Create(factories.ChampionshipGameEvent.For(gameA, "game"), func(e *models.ChampionshipGameEvent) {
		e.UserID = tenantA.ID
		e.ChampionshipID = champA.ID
	})

	champB := client.Create(factories.Championship.For(tenantB, "user"))
	teamB := client.Create(factories.ChampionshipTeam.For(champB, "championship"), func(tm *models.ChampionshipTeam) { tm.UserID = tenantB.ID })
	playerB := client.Create(factories.ChampionshipPlayer.For(teamB, "team"), func(p *models.ChampionshipPlayer) {
		p.UserID = tenantB.ID
		p.ChampionshipID = champB.ID
	})
	gameB := client.Create(factories.ChampionshipGame.For(champB, "championship"), func(g *models.ChampionshipGame) {
		g.UserID = tenantB.ID
		g.SlotKey = "G-B-L1-3-4"
	})
	eventB := client.Create(factories.ChampionshipGameEvent.For(gameB, "game"), func(e *models.ChampionshipGameEvent) {
		e.UserID = tenantB.ID
		e.ChampionshipID = champB.ID
	})
	if affected, err := tenancy.SoftDelete[models.ChampionshipGameEvent](ctxA, eventA.ID); err != nil || affected != 1 {
		t.Fatalf("soft delete eventA: affected=%d err=%v", affected, err)
	}
	if affected, err := tenancy.SoftDelete[models.ChampionshipGameEvent](ctxB, eventB.ID); err != nil || affected != 1 {
		t.Fatalf("soft delete eventB: affected=%d err=%v", affected, err)
	}

	// Unauthenticated context must fail with auth.ErrUnauthenticated.
	if _, err := tenancy.LockChampionship(guestCtx, champA.ID); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest LockChampionship err=%v", err)
	}
	if _, err := tenancy.LockChampionshipTeam(guestCtx, champA.ID, teamA.ID); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest LockChampionshipTeam err=%v", err)
	}
	if _, err := tenancy.LockChampionshipTeams(guestCtx, champA.ID); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest LockChampionshipTeams err=%v", err)
	}
	if _, err := tenancy.LockChampionshipPlayer(guestCtx, champA.ID, playerA.ID); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest LockChampionshipPlayer err=%v", err)
	}
	if _, err := tenancy.LockChampionshipGame(guestCtx, champA.ID, gameA.ID); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest LockChampionshipGame err=%v", err)
	}
	if _, err := tenancy.LockChampionshipGames(guestCtx, champA.ID, nil); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest LockChampionshipGames err=%v", err)
	}
	if _, err := tenancy.LockChampionshipGameEventWithTrashed(guestCtx, champA.ID, gameA.ID, eventA.ID); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest LockChampionshipGameEventWithTrashed err=%v", err)
	}

	// Cross-tenant reads under ctxA must fail or return empty.
	if _, err := tenancy.LockChampionship(ctxA, champB.ID); !db.IsNotFound(err) {
		t.Fatalf("cross-tenant LockChampionship err=%v, want not found", err)
	}
	if _, err := tenancy.LockChampionshipTeam(ctxA, champB.ID, teamB.ID); !db.IsNotFound(err) {
		t.Fatalf("cross-tenant LockChampionshipTeam err=%v, want not found", err)
	}
	if _, err := tenancy.LockChampionshipTeam(ctxA, champA.ID, teamB.ID); !db.IsNotFound(err) {
		t.Fatalf("mixed-tenant LockChampionshipTeam err=%v, want not found", err)
	}
	if teamsB, err := tenancy.LockChampionshipTeams(ctxA, champB.ID); err != nil || len(teamsB) != 0 {
		t.Fatalf("cross-tenant LockChampionshipTeams got %d err=%v, want 0", len(teamsB), err)
	}
	if _, err := tenancy.LockChampionshipPlayer(ctxA, champB.ID, playerB.ID); !db.IsNotFound(err) {
		t.Fatalf("cross-tenant LockChampionshipPlayer err=%v, want not found", err)
	}
	if _, err := tenancy.LockChampionshipGame(ctxA, champB.ID, gameB.ID); !db.IsNotFound(err) {
		t.Fatalf("cross-tenant LockChampionshipGame err=%v, want not found", err)
	}
	if gamesB, err := tenancy.LockChampionshipGames(ctxA, champB.ID, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.OrWhereEq("slot_key", gameB.SlotKey)
	}); err != nil || len(gamesB) != 0 {
		t.Fatalf("cross-tenant LockChampionshipGames OrWhereEq leaked %d games err=%v", len(gamesB), err)
	}
	if _, err := tenancy.LockChampionshipGameEventWithTrashed(ctxA, champB.ID, gameB.ID, eventB.ID); !db.IsNotFound(err) {
		t.Fatalf("cross-tenant LockChampionshipGameEventWithTrashed err=%v, want not found", err)
	}

	// Owner reads succeed (including soft-deleted event).
	if got, err := tenancy.LockChampionship(ctxA, champA.ID); err != nil || got.ID != champA.ID {
		t.Fatalf("owner LockChampionship: got=%+v err=%v", got, err)
	}
	if got, err := tenancy.LockChampionshipTeam(ctxA, champA.ID, teamA.ID); err != nil || got.ID != teamA.ID {
		t.Fatalf("owner LockChampionshipTeam: got=%+v err=%v", got, err)
	}
	if got, err := tenancy.LockChampionshipTeams(ctxA, champA.ID); err != nil || len(got) != 1 || got[0].ID != teamA.ID {
		t.Fatalf("owner LockChampionshipTeams: got=%+v err=%v", got, err)
	}
	if got, err := tenancy.LockChampionshipPlayer(ctxA, champA.ID, playerA.ID); err != nil || got.ID != playerA.ID {
		t.Fatalf("owner LockChampionshipPlayer: got=%+v err=%v", got, err)
	}
	if got, err := tenancy.LockChampionshipGame(ctxA, champA.ID, gameA.ID); err != nil || got.ID != gameA.ID {
		t.Fatalf("owner LockChampionshipGame: got=%+v err=%v", got, err)
	}
	if got, err := tenancy.LockChampionshipGames(ctxA, champA.ID, nil); err != nil || len(got) != 1 || got[0].ID != gameA.ID {
		t.Fatalf("owner LockChampionshipGames: got=%+v err=%v", got, err)
	}
	if got, err := tenancy.LockChampionshipGameEventWithTrashed(ctxA, champA.ID, gameA.ID, eventA.ID); err != nil || got.ID != eventA.ID || got.DeletedAt == nil {
		t.Fatalf("owner LockChampionshipGameEventWithTrashed: got=%+v err=%v", got, err)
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
