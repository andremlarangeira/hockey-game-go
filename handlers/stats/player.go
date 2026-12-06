package stats

import (
	"fmt"

	"go.laravel.com/inertia"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/support"
	"app/tenancy"
)

// PlayerProfileView merges PlayerView with archived flag and PlayerCardStats,
// matching the PHP StatsController@showPlayer payload.
type PlayerProfileView struct {
	models.PlayerView
	Archived      bool     `json:"archived"`
	Goals         int      `json:"goals"`
	Assists       int      `json:"assists"`
	Points        int      `json:"points"`
	Games         int      `json:"games"`
	PointsPerGame *float64 `json:"points_per_game"`
	Frequency     float64  `json:"frequency"`
	LastMatchAt   *string  `json:"last_match_at"`
}

func ShowPlayer(r *web.Request) *web.Response {
	player, err := tenancy.Find[models.Player](r, "player")
	if err != nil {
		return web.Fail(err)
	}

	tz := services.DisplayTimezoneName(r)
	loc := support.LoadDisplayLocation(tz)
	period, invalid := support.ParsePeriod(r.URL.Query(), tz)
	if invalid != nil {
		return web.InvalidErrors(*invalid)
	}
	startUTC, endUTC := period.BoundsUTC()

	aggs, err := tenancy.ReadPlayerCardAggregates(r, player.ID, startUTC, endUTC)
	if err != nil {
		return web.Fail(err)
	}
	cardStats := support.FormatPlayerCardStats(aggs.TotalMatches, aggs.Games, aggs.Goals, aggs.Assists, aggs.LastPlayedAt, loc)

	pagedRows, err := tenancy.PaginatePlayerMatches(r, player.ID, startUTC, endUTC, r.Page(12))
	if err != nil {
		return web.Fail(err)
	}
	paginator := pagedRows.Map(func(item tenancy.PlayerMatchPageRow) support.PlayerMatchRow {
		ref := support.ReferenceTimeFromParts(item.FinishedAt, item.StartedAt, item.CreatedAt)
		var formattedDate *string
		if !ref.IsZero() {
			s := ref.In(loc).Format("02/01/2006 15:04")
			formattedDate = &s
		}
		side := "home"
		if item.PlayerSide == string(models.TeamSideAway) {
			side = "away"
		}
		return support.PlayerMatchRow{
			ID:        item.ID,
			Date:      formattedDate,
			HomeName:  item.Roster.V.Home.Name,
			AwayName:  item.Roster.V.Away.Name,
			HomeScore: item.HomeScore,
			AwayScore: item.AwayScore,
			Side:      side,
			Goals:     item.Goals,
			Assists:   item.Assists,
			URL:       fmt.Sprintf("/partidas/%d", item.ID),
		}
	}).WithQueryString()

	rawTrend, err := tenancy.ReadPlayerTrendEntries(r, player.ID, startUTC, endUTC)
	if err != nil {
		return web.Fail(err)
	}
	trendInputs := make([]support.PlayerTrendEntryInput, len(rawTrend))
	for i, entry := range rawTrend {
		trendInputs[i] = support.PlayerTrendEntryInput{
			ScorerID:    entry.ScorerID,
			AssistID:    entry.AssistID,
			ReferenceAt: support.ReferenceTimeFromParts(entry.FinishedAt, entry.StartedAt, entry.CreatedAt),
		}
	}
	trend := support.BuildPlayerTrendFromEntries(player.ID, trendInputs, loc)

	matchDates, err := tenancy.Query[models.HockeyMatch](r, nil).
		Select("finished_at", "started_at", "created_at").
		OrderBy("id").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}
	availableYears := support.ExtractAvailableYears(matchDates, loc)

	profile := PlayerProfileView{
		PlayerView:    models.PresentPlayer(r, player),
		Archived:      player.IsArchived(),
		Goals:         cardStats.Goals,
		Assists:       cardStats.Assists,
		Points:        cardStats.Points,
		Games:         cardStats.Games,
		PointsPerGame: cardStats.PointsPerGame,
		Frequency:     cardStats.Frequency,
		LastMatchAt:   cardStats.LastMatchAt,
	}

	publicLink := map[string]any{
		"enabled": false,
		"url":     nil,
	}
	if player.PublicEnabledAt != nil && player.PublicTokenEnc != nil && player.PublicTokenEnc.Value != "" {
		publicURL, err := urls.Route(r, "public.players.show", "token", player.PublicTokenEnc.Value)
		if err != nil {
			return web.Fail(err)
		}
		publicLink = map[string]any{
			"enabled": true,
			"url":     publicURL,
		}
	}

	return inertia.Render("stats/Player", inertia.Props{
		"player":         profile,
		"public_link":    publicLink,
		"matches":        paginator,
		"trend":          trend,
		"period":         period,
		"availableYears": availableYears,
	})
}
