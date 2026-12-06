package support

import (
	"net/url"
	"reflect"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/models"
)

func TestParsePeriod(t *testing.T) {
	cases := []struct {
		name        string
		query       url.Values
		wantKey     string
		wantLabel   string
		wantUTCFrom string
		wantUTCTo   string
		wantErrKey  string
	}{
		{
			name:      "default empty is all",
			query:     url.Values{},
			wantKey:   "all",
			wantLabel: "Tudo",
		},
		{
			name:        "year 2026 in Sao Paulo",
			query:       url.Values{"period": {"year"}, "year": {"2026"}},
			wantKey:     "year",
			wantLabel:   "Temporada 2026",
			wantUTCFrom: "2026-01-01 03:00:00",
			wantUTCTo:   "2027-01-01 02:59:59",
		},
		{
			name:        "month 2026-01 in Sao Paulo",
			query:       url.Values{"period": {"month"}, "month": {"2026-01"}},
			wantKey:     "month",
			wantLabel:   "janeiro de 2026",
			wantUTCFrom: "2026-01-01 03:00:00",
			wantUTCTo:   "2026-02-01 02:59:59",
		},
		{
			name:        "custom range in Sao Paulo",
			query:       url.Values{"period": {"custom"}, "from": {"2026-03-01"}, "to": {"2026-03-15"}},
			wantKey:     "custom",
			wantLabel:   "01/03/2026 a 15/03/2026",
			wantUTCFrom: "2026-03-01 03:00:00",
			wantUTCTo:   "2026-03-16 02:59:59",
		},
		{
			name:       "missing year",
			query:      url.Values{"period": {"year"}},
			wantErrKey: "year",
		},
		{
			name:       "missing month",
			query:      url.Values{"period": {"month"}},
			wantErrKey: "month",
		},
		{
			name:       "missing custom from/to",
			query:      url.Values{"period": {"custom"}, "from": {"2026-03-01"}},
			wantErrKey: "to",
		},
		{
			name:       "custom to before from",
			query:      url.Values{"period": {"custom"}, "from": {"2026-03-10"}, "to": {"2026-03-05"}},
			wantErrKey: "to",
		},
		{
			name:       "invalid period key",
			query:      url.Values{"period": {"quarter"}},
			wantErrKey: "period",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, errs := ParsePeriod(tc.query, "America/Sao_Paulo")
			if tc.wantErrKey != "" {
				if errs == nil || len(errs.Messages(tc.wantErrKey)) == 0 {
					t.Fatalf("expected error on %q, got errs=%v", tc.wantErrKey, errs)
				}
				return
			}
			if errs != nil {
				t.Fatalf("unexpected validation errors: %v", errs)
			}
			if got.Key != tc.wantKey || got.Label != tc.wantLabel {
				t.Fatalf("got key=%q label=%q, want key=%q label=%q", got.Key, got.Label, tc.wantKey, tc.wantLabel)
			}
			if tc.wantUTCFrom != "" {
				if got.UTCFrom == nil || *got.UTCFrom != tc.wantUTCFrom {
					t.Fatalf("utc_from=%v, want %q", got.UTCFrom, tc.wantUTCFrom)
				}
				if got.UTCTo == nil || *got.UTCTo != tc.wantUTCTo {
					t.Fatalf("utc_to=%v, want %q", got.UTCTo, tc.wantUTCTo)
				}
			} else if got.UTCFrom != nil || got.UTCTo != nil {
				t.Fatalf("expected nil utc bounds for all period, got %v..%v", got.UTCFrom, got.UTCTo)
			}
		})
	}
}

func TestPlayerStatsCalculatorTimezoneBoundaryAndAggregations(t *testing.T) {
	loc := LoadDisplayLocation("America/Sao_Paulo")
	playerID := int64(10)
	otherID := int64(20)

	janEndUTC := time.Date(2026, 2, 1, 2, 59, 59, 0, time.UTC) // 31/01 23:59:59 -03:00
	febStartUTC := time.Date(2026, 2, 1, 3, 0, 0, 0, time.UTC) // 01/02 00:00:00 -03:00
	marMatch := time.Date(2026, 3, 10, 22, 0, 0, 0, time.UTC)  // 10/03 19:00:00 -03:00

	roster := db.NewJSON(models.MatchRoster{
		Home: models.RosterTeam{Name: "Verdes", Color: "#166534"},
		Away: models.RosterTeam{Name: "Ouro", Color: "#f59e0b"},
	})

	matches := []models.HockeyMatch{
		{ID: 1, HomeScore: 3, AwayScore: 1, Roster: roster, FinishedAt: &janEndUTC, CreatedAt: janEndUTC},
		{ID: 2, HomeScore: 2, AwayScore: 2, Roster: roster, StartedAt: &febStartUTC, CreatedAt: febStartUTC},
		{ID: 3, HomeScore: 1, AwayScore: 0, Roster: roster, CreatedAt: marMatch},
		{ID: 4, HomeScore: 4, AwayScore: 0, Roster: roster, FinishedAt: new(janEndUTC.Add(-24 * time.Hour)), CreatedAt: janEndUTC},
	}

	appearances := []models.MatchPlayer{
		{ID: 1, MatchID: 1, PlayerID: &playerID, Team: "home", Present: true},
		{ID: 2, MatchID: 2, PlayerID: &playerID, Team: "away", Present: true},
		{ID: 3, MatchID: 3, PlayerID: &playerID, Team: "home", Present: false}, // absent does not count
		{ID: 4, MatchID: 4, PlayerID: &otherID, Team: "home", Present: true},   // other player
	}

	goals := []models.Goal{
		{ID: 1, MatchID: 1, ScorerID: &playerID, AssistID: &otherID},
		{ID: 2, MatchID: 1, ScorerID: &otherID, AssistID: &playerID},
		{ID: 3, MatchID: 2, ScorerID: &playerID, AssistID: &playerID}, // goal + assist in same goal row still counts both
		{ID: 4, MatchID: 4, ScorerID: &otherID},
	}

	t.Run("all period", func(t *testing.T) {
		p := AllPeriod()
		stats := ComputePlayerCardStats(playerID, matches, appearances, goals, p, loc)
		if stats.Games != 2 || stats.Goals != 2 || stats.Assists != 2 || stats.Points != 4 {
			t.Fatalf("unexpected totals: %+v", stats)
		}
		if stats.PointsPerGame == nil || *stats.PointsPerGame != 2.0 {
			t.Fatalf("points_per_game=%v, want 2.0", stats.PointsPerGame)
		}
		if stats.Frequency != 50.0 {
			t.Fatalf("frequency=%v, want 50.0", stats.Frequency)
		}
		if stats.LastMatchAt == nil || *stats.LastMatchAt != "01/02/2026 00:00" {
			t.Fatalf("last_match_at=%v, want 01/02/2026 00:00", stats.LastMatchAt)
		}

		rows := BuildPlayerMatchRows(playerID, matches, appearances, goals, p, loc)
		if len(rows) != 2 {
			t.Fatalf("expected 2 match rows, got %d", len(rows))
		}
		if rows[0].ID != 2 || rows[0].Side != "away" || rows[0].URL != "/partidas/2" || rows[0].Goals != 1 || rows[0].Assists != 1 {
			t.Fatalf("unexpected first row (newest): %+v", rows[0])
		}
		if rows[1].ID != 1 || rows[1].Side != "home" || *rows[1].Date != "31/01/2026 23:59" {
			t.Fatalf("unexpected second row: %+v", rows[1])
		}

		trend := BuildPlayerTrend(playerID, matches, goals, p, loc)
		wantTrend := []PlayerTrendPoint{
			{Month: "2026-01", Label: "janeiro de 2026", Points: 2},
			{Month: "2026-02", Label: "fevereiro de 2026", Points: 2},
		}
		if !reflect.DeepEqual(trend, wantTrend) {
			t.Fatalf("trend=%+v, want %+v", trend, wantTrend)
		}
	})

	t.Run("january Sao Paulo boundary excludes 03:00Z feb 1", func(t *testing.T) {
		p, errs := ParsePeriod(url.Values{"period": {"month"}, "month": {"2026-01"}}, "America/Sao_Paulo")
		if errs != nil {
			t.Fatalf("parse month: %v", errs)
		}
		stats := ComputePlayerCardStats(playerID, matches, appearances, goals, p, loc)
		// 2 matches in Jan (ID 1 and ID 4), player played 1 -> 50.0%, 1 goal, 1 assist, 2 points
		if stats.Games != 1 || stats.Goals != 1 || stats.Assists != 1 || stats.Points != 2 || stats.Frequency != 50.0 {
			t.Fatalf("unexpected jan stats: %+v", stats)
		}
		if stats.LastMatchAt == nil || *stats.LastMatchAt != "31/01/2026 23:59" {
			t.Fatalf("jan last_match_at=%v, want 31/01/2026 23:59", stats.LastMatchAt)
		}
		rows := BuildPlayerMatchRows(playerID, matches, appearances, goals, p, loc)
		if len(rows) != 1 || rows[0].ID != 1 {
			t.Fatalf("expected only match 1 in Jan, got %+v", rows)
		}
	})

	t.Run("zero games yields nil ppg and 0 frequency", func(t *testing.T) {
		stats := ComputePlayerCardStats(999, matches, appearances, goals, AllPeriod(), loc)
		if stats.Games != 0 || stats.Points != 0 || stats.PointsPerGame != nil || stats.Frequency != 0 || stats.LastMatchAt != nil {
			t.Fatalf("unexpected zero-games stats: %+v", stats)
		}
	})

	t.Run("rounding 1 of 6 frequency and 9 of 6 ppg", func(t *testing.T) {
		sixMatches := make([]models.HockeyMatch, 6)
		for i := range 6 {
			ts := time.Date(2026, 5, i+1, 20, 0, 0, 0, time.UTC)
			sixMatches[i] = models.HockeyMatch{ID: int64(i + 1), FinishedAt: &ts, CreatedAt: ts}
		}
		oneApp := []models.MatchPlayer{{ID: 1, MatchID: 1, PlayerID: &playerID, Team: "home", Present: true}}
		twoGoals := []models.Goal{
			{ID: 1, MatchID: 1, ScorerID: &playerID},
			{ID: 2, MatchID: 1, AssistID: &playerID},
		}
		st1 := ComputePlayerCardStats(playerID, sixMatches, oneApp, twoGoals, AllPeriod(), loc)
		if st1.Frequency != 16.7 || st1.PointsPerGame == nil || *st1.PointsPerGame != 2.0 {
			t.Fatalf("unexpected 1/6 rounding: %+v", st1)
		}

		sixApps := make([]models.MatchPlayer, 6)
		for i := range 6 {
			sixApps[i] = models.MatchPlayer{ID: int64(i + 1), MatchID: int64(i + 1), PlayerID: &playerID, Team: "home", Present: true}
		}
		nineGoals := make([]models.Goal, 5)
		for i := range 5 {
			var assist *int64
			if i < 4 {
				assist = &playerID
			}
			nineGoals[i] = models.Goal{ID: int64(i + 1), MatchID: int64(i + 1), ScorerID: &playerID, AssistID: assist}
		}
		st6 := ComputePlayerCardStats(playerID, sixMatches, sixApps, nineGoals, AllPeriod(), loc)
		if st6.Frequency != 100.0 || st6.Points != 9 || st6.PointsPerGame == nil || *st6.PointsPerGame != 1.5 {
			t.Fatalf("unexpected 6/6 stats: %+v", st6)
		}
	})

	t.Run("available years sorted desc", func(t *testing.T) {
		y2025 := time.Date(2025, 12, 31, 23, 0, 0, 0, time.UTC)
		y2026 := time.Date(2026, 1, 1, 2, 0, 0, 0, time.UTC) // 2025-12-31 23:00 in Sao Paulo!
		y2024 := time.Date(2024, 6, 10, 12, 0, 0, 0, time.UTC)
		years := ExtractAvailableYears([]models.HockeyMatch{
			{ID: 1, FinishedAt: &y2025},
			{ID: 2, FinishedAt: &y2026},
			{ID: 3, FinishedAt: &y2024},
			{ID: 4, FinishedAt: &marMatch},
		}, loc)
		want := []int{2026, 2025, 2024}
		if !reflect.DeepEqual(years, want) {
			t.Fatalf("availableYears=%v, want %v", years, want)
		}
	})
}
