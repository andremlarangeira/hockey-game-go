package feature_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/numeric"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/tenancy"
	"app/tests"
)

func TestPlayerStatsPagePeriodFilteringPaginationAndPropsContract(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	team := client.Create(factories.User)

	photo := fmt.Sprintf("jogadores/%d/craque.png", team.ID)
	scorer := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Craque da Quadra"
		p.JerseyNumber = 10
		p.Level = numeric.MustParse("4.5")
		p.PhotoPath = &photo
	})
	assist := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Garçom"
		p.JerseyNumber = 8
		p.Level = numeric.MustParse("4.0")
	})

	janMatch := client.Create(factories.HockeyMatch.For(team, "user"), func(m *models.HockeyMatch) {
		ts := time.Date(2026, 2, 1, 2, 59, 59, 0, time.UTC) // 31/01 23:59:59 -03:00
		m.HomeScore = 3
		m.AwayScore = 1
		m.StartedAt = new(ts.Add(-30 * time.Minute))
		m.FinishedAt = &ts
	})
	febMatch := client.Create(factories.HockeyMatch.For(team, "user"), func(m *models.HockeyMatch) {
		ts := time.Date(2026, 2, 1, 3, 0, 0, 0, time.UTC) // 01/02 00:00:00 -03:00
		m.HomeScore = 2
		m.AwayScore = 2
		m.StartedAt = new(ts.Add(-30 * time.Minute))
		m.FinishedAt = &ts
	})

	for _, match := range []models.HockeyMatch{janMatch, febMatch} {
		client.Create(factories.MatchPlayer.For(match, "hockey_match"), func(mp *models.MatchPlayer) {
			mp.UserID = team.ID
			mp.PlayerID = &scorer.ID
			mp.PlayerName = scorer.Name
			mp.Team = string(models.TeamSideHome)
			mp.Present = true
		})
		client.Create(factories.MatchPlayer.For(match, "hockey_match"), func(mp *models.MatchPlayer) {
			mp.UserID = team.ID
			mp.PlayerID = &assist.ID
			mp.PlayerName = assist.Name
			mp.Team = string(models.TeamSideAway)
			mp.Present = true
		})
	}

	// Goal 1 in Jan: scorer scores, assist assists.
	client.Create(factories.Goal.For(janMatch, "hockey_match"), func(g *models.Goal) {
		g.UserID = team.ID
		g.ScorerID = &scorer.ID
		g.ScorerName = scorer.Name
		g.AssistID = &assist.ID
		g.AssistName = &assist.Name
		g.RecordedAt = *janMatch.FinishedAt
	})
	// Goal 2 in Feb: scorer scores, assist assists; Goal 3 in Feb: assist scores, scorer assists.
	client.Create(factories.Goal.For(febMatch, "hockey_match"), func(g *models.Goal) {
		g.UserID = team.ID
		g.ScorerID = &scorer.ID
		g.ScorerName = scorer.Name
		g.AssistID = &assist.ID
		g.AssistName = &assist.Name
		g.RecordedAt = *febMatch.FinishedAt
	})
	client.Create(factories.Goal.For(febMatch, "hockey_match"), func(g *models.Goal) {
		g.UserID = team.ID
		g.ScorerID = &assist.ID
		g.ScorerName = assist.Name
		g.AssistID = &scorer.ID
		g.AssistName = &scorer.Name
		g.RecordedAt = *febMatch.FinishedAt
	})

	// Full period: 2 games, 2 goals, 1 assist, 3 points, 1.5 ppg, 100% frequency.
	resAll := client.ActingAs(&team).
		Get(fmt.Sprintf("/estatisticas/jogadores/%d", scorer.ID)).
		AssertOK().
		AssertInertia("stats/Player").
		AssertProp("player.id", scorer.ID).
		AssertProp("player.level", 4.5).
		AssertProp("player.archived", false).
		AssertProp("player.games", 2).
		AssertProp("player.goals", 2).
		AssertProp("player.assists", 1).
		AssertProp("player.points", 3).
		AssertProp("player.points_per_game", 1.5).
		AssertProp("player.frequency", 100.0).
		AssertProp("player.last_match_at", "01/02/2026 00:00").
		AssertProp("public_link.enabled", false).
		AssertProp("public_link.url", nil).
		AssertProp("trend.0.month", "2026-01").
		AssertProp("trend.0.points", 1).
		AssertProp("trend.1.month", "2026-02").
		AssertProp("trend.1.points", 2).
		AssertProp("period.key", "all").
		AssertProp("availableYears.0", 2026)

	resAll.AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("matches.data", 2).
			Count("trend", 2).
			Scope("player", func(p *webtest.JSON) {
				p.Has("id").Has("name").Has("jersey_number").Has("photo_url").Has("level").
					Has("archived").Has("goals").Has("assists").Has("points").Has("games").
					Has("points_per_game").Has("frequency").Has("last_match_at").
					Missing("public_token_hash").Missing("public_token_enc").
					Etc()
			}).Etc()
	})

	// Month filter respecting Sao Paulo timezone boundary (Jan includes janMatch, excludes febMatch).
	client.ActingAs(&team).
		Get(fmt.Sprintf("/estatisticas/jogadores/%d?period=month&month=2026-01", scorer.ID)).
		AssertOK().
		AssertInertia("stats/Player").
		AssertProp("player.games", 1).
		AssertProp("player.goals", 1).
		AssertProp("player.assists", 0).
		AssertProp("player.points", 1).
		AssertProp("player.frequency", 100.0).
		AssertProp("period.utc_from", "2026-01-01 03:00:00").
		AssertProp("period.utc_to", "2026-02-01 02:59:59").
		AssertProp("matches.data.0.id", janMatch.ID).
		AssertProp("matches.data.0.url", fmt.Sprintf("/partidas/%d", janMatch.ID)).
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("matches.data", 1).Etc()
		})

	// Year and custom filters.
	client.ActingAs(&team).
		Get(fmt.Sprintf("/estatisticas/jogadores/%d?period=year&year=2026", scorer.ID)).
		AssertOK().
		AssertProp("period.label", "Temporada 2026").
		AssertProp("player.games", 2)

	client.ActingAs(&team).
		Get(fmt.Sprintf("/estatisticas/jogadores/%d?period=custom&from=2026-02-01&to=2026-02-01", scorer.ID)).
		AssertOK().
		AssertProp("period.label", "01/02/2026 a 01/02/2026").
		AssertProp("player.games", 1).
		AssertProp("matches.data.0.id", febMatch.ID)

	// Invalid period params return 422 on JSON.
	client.ActingAs(&team).
		GetJSON(fmt.Sprintf("/estatisticas/jogadores/%d?period=year", scorer.ID)).
		AssertUnprocessable()
}

func TestPlayerStatsPreservesArchivedPlayerAndPaginatesMatches(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	player := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Artilheiro Eterno"
		p.JerseyNumber = 10
	})

	baseTime := time.Date(2026, 4, 1, 20, 0, 0, 0, time.UTC)
	for i := range 15 {
		ts := baseTime.Add(time.Duration(i) * 24 * time.Hour)
		m := client.Create(factories.HockeyMatch.For(team, "user"), func(hm *models.HockeyMatch) {
			hm.FinishedAt = &ts
			hm.StartedAt = new(ts.Add(-30 * time.Minute))
		})
		client.Create(factories.MatchPlayer.For(m, "hockey_match"), func(mp *models.MatchPlayer) {
			mp.UserID = team.ID
			mp.PlayerID = &player.ID
			mp.PlayerName = player.Name
			mp.Team = string(models.TeamSideHome)
			mp.Present = true
		})
		client.Create(factories.Goal.For(m, "hockey_match"), func(g *models.Goal) {
			g.UserID = team.ID
			g.ScorerID = &player.ID
			g.ScorerName = player.Name
			g.RecordedAt = ts
		})
	}

	// Archive the player.
	ctx := client.ActingAs(&team).Context()
	if _, err := tenancy.Update[models.Player](ctx, player.ID, db.Values{
		"archived_at": baseTime,
		"present":     false,
	}); err != nil {
		t.Fatalf("archive player: %v", err)
	}

	page1 := client.ActingAs(&team).
		Get(fmt.Sprintf("/estatisticas/jogadores/%d?period=all", player.ID)).
		AssertOK().
		AssertInertia("stats/Player").
		AssertProp("player.archived", true).
		AssertProp("player.games", 15).
		AssertProp("player.goals", 15).
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("matches.data", 12).Etc()
		})

	// Verify pagination links preserve query string (?period=all) and page 2 has remaining 3 matches.
	matches := inertiaDataPageRe.FindStringSubmatch(page1.Body)
	if len(matches) != 2 {
		t.Fatal("missing data-page")
	}
	var payload struct {
		Props struct {
			Matches struct {
				NextPageURL *string `json:"next_page_url"`
			} `json:"matches"`
		} `json:"props"`
	}
	if err := json.Unmarshal([]byte(matches[1]), &payload); err != nil {
		t.Fatalf("decode page1: %v", err)
	}
	if payload.Props.Matches.NextPageURL == nil || *payload.Props.Matches.NextPageURL == "" {
		t.Fatal("expected non-empty next_page_url")
	}

	client.ActingAs(&team).
		Get(fmt.Sprintf("/estatisticas/jogadores/%d?period=all&page=2", player.ID)).
		AssertOK().
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("matches.data", 3).Etc()
		})
}

func TestPlayerStatsPageIsIsolatedByTenant(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	other := client.Create(factories.User)
	player := client.Create(factories.Player.For(owner, "user"))

	client.ActingAs(&other).
		Get(fmt.Sprintf("/estatisticas/jogadores/%d", player.ID)).
		AssertNotFound()

	client.ActingAs(&owner).
		Get(fmt.Sprintf("/estatisticas/jogadores/%d", player.ID)).
		AssertOK().
		AssertInertia("stats/Player")
}

func TestPlayerStatsSQLAggregationPaginationAndCrossTenantCounts(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	other := client.Create(factories.User)

	player := client.Create(factories.Player.For(owner, "user"), func(p *models.Player) {
		p.Name = "Regular"
		p.JerseyNumber = 19
	})
	otherPlayer := client.Create(factories.Player.For(other, "user"), func(p *models.Player) {
		p.Name = "Invasor"
		p.JerseyNumber = 19
	})

	// 1) Match where owner's player was absent (present=false) -> counts in totalMatches for frequency, NOT in games/matches page.
	absentTS := time.Date(2026, 3, 10, 20, 0, 0, 0, time.UTC)
	absentMatch := client.Create(factories.HockeyMatch.For(owner, "user"), func(m *models.HockeyMatch) {
		m.FinishedAt = &absentTS
		m.StartedAt = new(absentTS.Add(-30 * time.Minute))
	})
	client.Create(factories.MatchPlayer.For(absentMatch, "hockey_match"), func(mp *models.MatchPlayer) {
		mp.UserID = owner.ID
		mp.PlayerID = &player.ID
		mp.PlayerName = player.Name
		mp.Team = string(models.TeamSideHome)
		mp.Present = false
	})

	// 2) Other tenant's match and goal must never leak into owner's counts or availableYears (2025).
	otherTS := time.Date(2025, 6, 15, 20, 0, 0, 0, time.UTC)
	otherMatch := client.Create(factories.HockeyMatch.For(other, "user"), func(m *models.HockeyMatch) {
		m.FinishedAt = &otherTS
	})
	client.Create(factories.MatchPlayer.For(otherMatch, "hockey_match"), func(mp *models.MatchPlayer) {
		mp.UserID = other.ID
		mp.PlayerID = &otherPlayer.ID
		mp.PlayerName = otherPlayer.Name
		mp.Present = true
	})
	client.Create(factories.Goal.For(otherMatch, "hockey_match"), func(g *models.Goal) {
		g.UserID = other.ID
		g.ScorerID = &otherPlayer.ID
		g.ScorerName = otherPlayer.Name
		g.RecordedAt = otherTS
	})

	// 3) 14 played matches for owner in March 2026 -> 14 played out of 15 March matches = 93.3% frequency;
	// 14 goals + 14 assists = 28 points, 2.0 PPG; page 1 = 12, page 2 = 2.
	for i := range 14 {
		ts := time.Date(2026, 3, 11+i, 21, 0, 0, 0, time.UTC)
		m := client.Create(factories.HockeyMatch.For(owner, "user"), func(hm *models.HockeyMatch) {
			hm.FinishedAt = &ts
			hm.StartedAt = new(ts.Add(-30 * time.Minute))
		})
		client.Create(factories.MatchPlayer.For(m, "hockey_match"), func(mp *models.MatchPlayer) {
			mp.UserID = owner.ID
			mp.PlayerID = &player.ID
			mp.PlayerName = player.Name
			mp.Team = string(models.TeamSideAway)
			mp.Present = true
		})
		client.Create(factories.Goal.For(m, "hockey_match"), func(g *models.Goal) {
			g.UserID = owner.ID
			g.ScorerID = &player.ID
			g.ScorerName = player.Name
			g.RecordedAt = ts
		})
		client.Create(factories.Goal.For(m, "hockey_match"), func(g *models.Goal) {
			g.UserID = owner.ID
			g.AssistID = &player.ID
			g.AssistName = &player.Name
			g.ScorerName = "Colega"
			g.RecordedAt = ts
		})
	}

	page1 := client.ActingAs(&owner).
		Get(fmt.Sprintf("/estatisticas/jogadores/%d?period=month&month=2026-03", player.ID)).
		AssertOK().
		AssertInertia("stats/Player").
		AssertProp("player.games", 14).
		AssertProp("player.goals", 14).
		AssertProp("player.assists", 14).
		AssertProp("player.points", 28).
		AssertProp("player.points_per_game", 2.0).
		AssertProp("player.frequency", 93.3)

	page1.AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("matches.data", 12).
			Equals("matches.total", 14).
			Equals("matches.data.0.side", "away").
			Equals("matches.data.0.goals", 1).
			Equals("matches.data.0.assists", 1).
			Count("availableYears", 1).
			Equals("availableYears.0", 2026).
			Etc()
	})

	client.ActingAs(&owner).
		Get(fmt.Sprintf("/estatisticas/jogadores/%d?period=month&month=2026-03&page=2", player.ID)).
		AssertOK().
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("matches.data", 2).
				Equals("matches.total", 14).
				Etc()
		})
}
