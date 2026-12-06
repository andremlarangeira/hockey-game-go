package stats

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/services"
	"app/support"
	"app/support/playernames"
	"app/tenancy"
)

// StatsRankingRow mirrors each entry in StatsController@__invoke's "players" prop.
type StatsRankingRow struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	JerseyNumber int     `json:"jersey_number"`
	Level        any     `json:"level"`
	Present      bool    `json:"present"`
	PhotoURL     *string `json:"photo_url"`
	Goals        int     `json:"goals"`
	Assists      int     `json:"assists"`
	Points       int     `json:"points"`
	Games        int     `json:"games"`
}

// AttendancePlayerView mirrors each entry in StatsController@attendance's "players" and "missing" lists.
type AttendancePlayerView struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	JerseyNumber int     `json:"jersey_number"`
	PhotoURL     *string `json:"photo_url"`
	Games        int     `json:"games"`
	TotalGames   int     `json:"total_games"`
	Percentage   float64 `json:"percentage"`
	LastMatchAt  *string `json:"last_match_at"`
	DaysSince    *int    `json:"days_since"`
	GamesSince   int     `json:"games_since"`
}

// AttendancePayload mirrors StatsController@attendance's return structure.
type AttendancePayload struct {
	TotalGames int                    `json:"total_games"`
	Players    []AttendancePlayerView `json:"players"`
	Missing    []AttendancePlayerView `json:"missing"`
}

func Index(r *web.Request) *web.Response {
	tz := services.DisplayTimezoneName(r)
	loc := support.LoadDisplayLocation(tz)
	period, invalid := support.ParsePeriod(r.URL.Query(), tz)
	if invalid != nil {
		return web.InvalidErrors(*invalid)
	}
	startUTC, endUTC := period.BoundsUTC()
	showAttendance := r.URL.Query().Get("aba") == "presenca"

	rankingRows, err := buildRanking(r, startUTC, endUTC)
	if err != nil {
		return web.Fail(err)
	}

	attendance := AttendancePayload{
		TotalGames: 0,
		Players:    []AttendancePlayerView{},
		Missing:    []AttendancePlayerView{},
	}
	if showAttendance {
		attendance, err = buildAttendance(r, startUTC, endUTC, loc)
		if err != nil {
			return web.Fail(err)
		}
	}

	yearTimestamps, err := tenancy.ReadAvailableYearTimestamps(r, period.Key != "all" || showAttendance)
	if err != nil {
		return web.Fail(err)
	}
	availableYears := extractYearsFromTimestamps(yearTimestamps, loc)

	return inertia.Render("stats/Index", inertia.Props{
		"players":        rankingRows,
		"attendance":     attendance,
		"period":         period,
		"availableYears": availableYears,
	})
}

func buildRanking(r *web.Request, startUTC, endUTC *time.Time) ([]StatsRankingRow, error) {
	agg, err := tenancy.ReadTeamRankingAggregates(r, startUTC, endUTC)
	if err != nil {
		return nil, err
	}

	rows := make([]StatsRankingRow, 0, len(agg.Players))
	for _, p := range agg.Players {
		g := agg.GoalsByPlayer[p.ID]
		a := agg.AssistByPlayer[p.ID]
		rows = append(rows, StatsRankingRow{
			ID:           p.ID,
			Name:         p.Name,
			JerseyNumber: p.JerseyNumber,
			Level:        p.Level.Float64(),
			Present:      p.Present,
			PhotoURL:     p.PhotoURL(r),
			Goals:        g,
			Assists:      a,
			Points:       g + a,
			Games:        agg.GamesByPlayer[p.ID],
		})
	}

	type orphanEntry struct {
		name    string
		goals   int
		assists int
	}
	orphans := make(map[string]*orphanEntry)
	orphanOrder := make([]string, 0)

	addOrphan := func(rawName string, goalsDelta, assistsDelta int) {
		trimmed := strings.TrimSpace(rawName)
		key := playernames.NormalizeName(trimmed)
		if key == "" {
			return
		}
		entry, ok := orphans[key]
		if !ok {
			entry = &orphanEntry{name: trimmed}
			orphans[key] = entry
			orphanOrder = append(orphanOrder, key)
		} else if strings.Compare(trimmed, entry.name) < 0 {
			// Regra determinística para nome de exibição de órfão: entre grafias que normalizam
			// para a mesma chave (ex.: "andré", "André", "ANDRÉ"), vence a menor lexicográfica
			// em código UTF-8, independente da ordem em que o GROUP BY do dialeto retorna grupos.
			entry.name = trimmed
		}
		entry.goals += goalsDelta
		entry.assists += assistsDelta
	}

	for _, og := range agg.OrphanGoals {
		addOrphan(og.PlayerName, og.Total, 0)
	}
	for _, oa := range agg.OrphanAssists {
		addOrphan(oa.PlayerName, 0, oa.Total)
	}

	if len(orphans) > 0 {
		gamesByName := make(map[string]int, len(agg.OrphanGames))
		for _, g := range agg.OrphanGames {
			key := playernames.NormalizeName(strings.TrimSpace(g.PlayerName))
			if key != "" {
				gamesByName[key] += g.Total
			}
		}

		slices.Sort(orphanOrder)

		nextID := int64(-1)
		for _, key := range orphanOrder {
			orphan := orphans[key]
			games := 1
			if g, ok := gamesByName[key]; ok {
				games = g
			}
			rows = append(rows, StatsRankingRow{
				ID:           nextID,
				Name:         orphan.name,
				JerseyNumber: 0,
				Level:        "3.0",
				Present:      false,
				PhotoURL:     nil,
				Goals:        orphan.goals,
				Assists:      orphan.assists,
				Points:       orphan.goals + orphan.assists,
				Games:        games,
			})
			nextID--
		}
	}

	slices.SortStableFunc(rows, func(a, b StatsRankingRow) int {
		if c := cmp.Compare(b.Points, a.Points); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Goals, a.Goals); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Assists, a.Assists); c != 0 {
			return c
		}
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})

	return rows, nil
}

type sortableAttendance struct {
	view   AttendancePlayerView
	lastAt *time.Time
}

func compareAttendancePlayers(a, b AttendancePlayerView) int {
	if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
		return c
	}
	if c := strings.Compare(a.Name, b.Name); c != 0 {
		return c
	}
	return cmp.Compare(a.ID, b.ID)
}

func compareMissing(a, b sortableAttendance) int {
	if a.lastAt == nil && b.lastAt != nil {
		return -1
	}
	if a.lastAt != nil && b.lastAt == nil {
		return 1
	}
	if a.lastAt != nil && b.lastAt != nil {
		if a.lastAt.Before(*b.lastAt) {
			return -1
		}
		if a.lastAt.After(*b.lastAt) {
			return 1
		}
	}
	if c := strings.Compare(strings.ToLower(a.view.Name), strings.ToLower(b.view.Name)); c != 0 {
		return c
	}
	if c := strings.Compare(a.view.Name, b.view.Name); c != 0 {
		return c
	}
	return cmp.Compare(a.view.ID, b.view.ID)
}

func buildAttendance(r *web.Request, startUTC, endUTC *time.Time, loc *time.Location) (AttendancePayload, error) {
	agg, err := tenancy.ReadTeamAttendanceAggregates(r, startUTC, endUTC)
	if err != nil {
		return AttendancePayload{}, err
	}

	nowLocal := date.Now(r).In(loc)
	nowDay := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)

	entries := make([]sortableAttendance, 0, len(agg.ActivePlayers))
	players := make([]AttendancePlayerView, 0, len(agg.ActivePlayers))

	for _, p := range agg.ActivePlayers {
		row := agg.ByPlayer[p.ID]
		var percentage float64
		if agg.TotalGames > 0 {
			percentage = math.Round((float64(row.Games)/float64(agg.TotalGames))*1000) / 10
		}

		var lastFormatted *string
		var daysSince *int
		if row.LastPlayedAt != nil {
			lastLocal := row.LastPlayedAt.In(loc)
			formatted := lastLocal.Format("02/01/2006 15:04")
			lastFormatted = &formatted
			lastDay := time.Date(lastLocal.Year(), lastLocal.Month(), lastLocal.Day(), 0, 0, 0, 0, loc)
			diff := int(math.Round(nowDay.Sub(lastDay).Hours() / 24))
			if diff < 0 {
				diff = 0
			}
			daysSince = &diff
		}

		gamesSince := agg.TotalGames - row.Games
		if gamesSince < 0 {
			gamesSince = 0
		}

		view := AttendancePlayerView{
			ID:           p.ID,
			Name:         p.Name,
			JerseyNumber: p.JerseyNumber,
			PhotoURL:     p.PhotoURL(r),
			Games:        row.Games,
			TotalGames:   agg.TotalGames,
			Percentage:   percentage,
			LastMatchAt:  lastFormatted,
			DaysSince:    daysSince,
			GamesSince:   gamesSince,
		}
		players = append(players, view)
		entries = append(entries, sortableAttendance{view: view, lastAt: row.LastPlayedAt})
	}

	slices.SortStableFunc(players, compareAttendancePlayers)

	slices.SortStableFunc(entries, compareMissing)

	limit := min(8, len(entries))
	missing := make([]AttendancePlayerView, limit)
	for i := range limit {
		missing[i] = entries[i].view
	}

	return AttendancePayload{
		TotalGames: agg.TotalGames,
		Players:    players,
		Missing:    missing,
	}, nil
}

func extractYearsFromTimestamps(timestamps []time.Time, loc *time.Location) []int {
	seen := make(map[int]struct{})
	years := make([]int, 0)
	for _, ts := range timestamps {
		if ts.IsZero() {
			continue
		}
		y := ts.In(loc).Year()
		if _, ok := seen[y]; !ok {
			seen[y] = struct{}{}
			years = append(years, y)
		}
	}
	slices.SortFunc(years, func(a, b int) int {
		return b - a
	})
	return years
}
