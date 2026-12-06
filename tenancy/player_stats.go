package tenancy

import (
	"context"
	"fmt"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/pagination"

	"app/models"
)

// PlayerCardAggregates holds SQL-computed totals for a player's profile card.
type PlayerCardAggregates struct {
	TotalMatches int
	Games        int
	Goals        int
	Assists      int
	LastPlayedAt *time.Time
}

// PlayerMatchPageRow holds one paginated match participation row with per-match goal counts.
type PlayerMatchPageRow struct {
	ID         int64
	FinishedAt *time.Time
	StartedAt  *time.Time
	CreatedAt  time.Time
	HomeScore  int
	AwayScore  int
	Roster     db.JSON[models.MatchRoster]
	PlayerSide string
	Goals      int
	Assists    int
}

// PlayerTrendEntry holds minimal columns needed to aggregate a player's monthly trend.
type PlayerTrendEntry struct {
	ScorerID   *int64
	AssistID   *int64
	FinishedAt *time.Time
	StartedAt  *time.Time
	CreatedAt  time.Time
}

func applyMatchPeriod(q *db.Query, table string, startUTC, endUTC *time.Time) *db.Query {
	if startUTC == nil || endUTC == nil {
		return q
	}
	expr := fmt.Sprintf("coalesce(%s.finished_at, %s.started_at, %s.created_at)", table, table, table)
	return q.WhereRaw(expr+" >= ?", startUTC.UTC()).WhereRaw(expr+" <= ?", endUTC.UTC())
}

// ReadPlayerCardAggregates computes match count, player appearances, goals, assists,
// and latest match timestamp using tenant-scoped SQL queries.
func ReadPlayerCardAggregates(ctx context.Context, playerID int64, startUTC, endUTC *time.Time) (PlayerCardAggregates, error) {
	user := currentUser(ctx)
	if user == nil {
		return PlayerCardAggregates{}, auth.ErrUnauthenticated
	}

	matchesQ := applyMatchPeriod(
		db.Table("matches").WhereEq("matches.user_id", user.ID),
		"matches",
		startUTC,
		endUTC,
	)
	totalMatches, err := matchesQ.Count(ctx)
	if err != nil {
		return PlayerCardAggregates{}, err
	}

	appearancesBase := applyMatchPeriod(
		db.Table("match_players").
			Join("matches", "matches.id", "=", "match_players.match_id").
			WhereEq("match_players.user_id", user.ID).
			WhereEq("matches.user_id", user.ID).
			WhereEq("match_players.player_id", playerID).
			WhereEq("match_players.present", true),
		"matches",
		startUTC,
		endUTC,
	)
	games, err := appearancesBase.Count(ctx)
	if err != nil {
		return PlayerCardAggregates{}, err
	}

	var lastPlayedAt *time.Time
	if games > 0 {
		type lastRow struct {
			FinishedAt *time.Time
			StartedAt  *time.Time
			CreatedAt  time.Time
		}
		lastRows, err := appearancesBase.
			Select("matches.finished_at", "matches.started_at", "matches.created_at").
			OrderByRaw("coalesce(matches.finished_at, matches.started_at, matches.created_at) desc").
			OrderByDesc("matches.id").
			Limit(1).
			Get[lastRow](ctx)
		if err != nil {
			return PlayerCardAggregates{}, err
		}
		if len(lastRows) > 0 {
			ts := lastRows[0].CreatedAt
			if lastRows[0].FinishedAt != nil && !lastRows[0].FinishedAt.IsZero() {
				ts = *lastRows[0].FinishedAt
			} else if lastRows[0].StartedAt != nil && !lastRows[0].StartedAt.IsZero() {
				ts = *lastRows[0].StartedAt
			}
			lastPlayedAt = &ts
		}
	}

	goalsQ := db.Table("goals").
		WhereEq("goals.user_id", user.ID).
		WhereGroup(func(sub *db.Query) *db.Query {
			return sub.WhereEq("goals.scorer_id", playerID).OrWhereEq("goals.assist_id", playerID)
		})
	if startUTC != nil && endUTC != nil {
		goalsQ = applyMatchPeriod(
			goalsQ.Join("matches", "matches.id", "=", "goals.match_id").
				WhereEq("matches.user_id", user.ID),
			"matches",
			startUTC,
			endUTC,
		)
	}

	type goalSums struct {
		Goals   int
		Assists int
	}
	sumRow, err := goalsQ.
		SelectRaw(
			"coalesce(sum(case when goals.scorer_id = ? then 1 else 0 end), 0) as goals, "+
				"coalesce(sum(case when goals.assist_id = ? then 1 else 0 end), 0) as assists",
			playerID,
			playerID,
		).
		First[goalSums](ctx)
	if err != nil {
		return PlayerCardAggregates{}, err
	}

	return PlayerCardAggregates{
		TotalMatches: totalMatches,
		Games:        games,
		Goals:        sumRow.Goals,
		Assists:      sumRow.Assists,
		LastPlayedAt: lastPlayedAt,
	}, nil
}

// PaginatePlayerMatches runs SQL-level pagination over matches where playerID participated
// within the optional UTC window and hydrates goal/assist counts only for the page's matches.
func PaginatePlayerMatches(ctx context.Context, playerID int64, startUTC, endUTC *time.Time, page pagination.Page) (*pagination.Paginator[PlayerMatchPageRow], error) {
	user := currentUser(ctx)
	if user == nil {
		return nil, auth.ErrUnauthenticated
	}

	type matchSQLRow struct {
		ID         int64
		FinishedAt *time.Time
		StartedAt  *time.Time
		CreatedAt  time.Time
		HomeScore  int
		AwayScore  int
		Roster     db.JSON[models.MatchRoster]
		PlayerSide string
	}

	q := applyMatchPeriod(
		db.Table("matches").
			Join("match_players", "match_players.match_id", "=", "matches.id").
			WhereEq("matches.user_id", user.ID).
			WhereEq("match_players.user_id", user.ID).
			WhereEq("match_players.player_id", playerID).
			WhereEq("match_players.present", true).
			Select(
				"matches.id",
				"matches.finished_at",
				"matches.started_at",
				"matches.created_at",
				"matches.home_score",
				"matches.away_score",
				"matches.roster",
				"match_players.team as player_side",
			).
			OrderByRaw("coalesce(matches.finished_at, matches.started_at, matches.created_at) desc").
			OrderByDesc("matches.id"),
		"matches",
		startUTC,
		endUTC,
	)

	paged, err := q.Paginate[matchSQLRow](ctx, page)
	if err != nil {
		return nil, err
	}

	pagedItems := paged.Items()
	matchIDs := make([]int64, len(pagedItems))
	for i, item := range pagedItems {
		matchIDs[i] = item.ID
	}

	type matchGoalAgg struct {
		MatchID int64
		Goals   int
		Assists int
	}
	byMatch := make(map[int64]matchGoalAgg, len(matchIDs))
	if len(matchIDs) > 0 {
		aggs, err := db.Table("goals").
			WhereEq("user_id", user.ID).
			WhereIn("match_id", matchIDs).
			WhereGroup(func(sub *db.Query) *db.Query {
				return sub.WhereEq("scorer_id", playerID).OrWhereEq("assist_id", playerID)
			}).
			Select("match_id").
			SelectRaw(
				"coalesce(sum(case when scorer_id = ? then 1 else 0 end), 0) as goals, "+
					"coalesce(sum(case when assist_id = ? then 1 else 0 end), 0) as assists",
				playerID,
				playerID,
			).
			GroupBy("match_id").
			Get[matchGoalAgg](ctx)
		if err != nil {
			return nil, err
		}
		for _, a := range aggs {
			byMatch[a.MatchID] = a
		}
	}

	rows := make([]PlayerMatchPageRow, len(pagedItems))
	for i, item := range pagedItems {
		agg := byMatch[item.ID]
		rows[i] = PlayerMatchPageRow{
			ID:         item.ID,
			FinishedAt: item.FinishedAt,
			StartedAt:  item.StartedAt,
			CreatedAt:  item.CreatedAt,
			HomeScore:  item.HomeScore,
			AwayScore:  item.AwayScore,
			Roster:     item.Roster,
			PlayerSide: item.PlayerSide,
			Goals:      agg.Goals,
			Assists:    agg.Assists,
		}
	}

	return pagination.New(rows, paged.Total(), page).WithQueryString(), nil
}

// ReadPlayerTrendEntries loads only the minimal goal and match timestamp columns
// needed to build the monthly points trend for playerID.
func ReadPlayerTrendEntries(ctx context.Context, playerID int64, startUTC, endUTC *time.Time) ([]PlayerTrendEntry, error) {
	user := currentUser(ctx)
	if user == nil {
		return nil, auth.ErrUnauthenticated
	}

	q := applyMatchPeriod(
		db.Table("matches").
			Join("goals", "goals.match_id", "=", "matches.id").
			WhereEq("matches.user_id", user.ID).
			WhereEq("goals.user_id", user.ID).
			WhereGroup(func(sub *db.Query) *db.Query {
				return sub.WhereEq("goals.scorer_id", playerID).OrWhereEq("goals.assist_id", playerID)
			}).
			Select(
				"goals.scorer_id",
				"goals.assist_id",
				"matches.finished_at",
				"matches.started_at",
				"matches.created_at",
			),
		"matches",
		startUTC,
		endUTC,
	)

	return q.Get[PlayerTrendEntry](ctx)
}
