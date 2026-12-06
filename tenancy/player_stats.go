package tenancy

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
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
			WhereEq("match_players.user_id", user.ID). // redundante pelo invariante I1 (user_id do filho = user_id da partida); defesa contra dado legado
			WhereEq("matches.user_id", user.ID).       // redundante pelo invariante I1 (user_id do filho = user_id da partida); defesa contra dado legado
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
				WhereEq("matches.user_id", user.ID), // redundante pelo invariante I1 (user_id do filho = user_id da partida); defesa contra dado legado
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
			WhereEq("matches.user_id", user.ID).       // redundante pelo invariante I1 (user_id do filho = user_id da partida); defesa contra dado legado
			WhereEq("match_players.user_id", user.ID). // redundante pelo invariante I1 (user_id do filho = user_id da partida); defesa contra dado legado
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
			WhereEq("matches.user_id", user.ID). // redundante pelo invariante I1 (user_id do filho = user_id da partida); defesa contra dado legado
			WhereEq("goals.user_id", user.ID).   // redundante pelo invariante I1 (user_id do filho = user_id da partida); defesa contra dado legado
			WhereGroup(func(sub *db.Query) *db.Query {
				return sub.WhereEq("goals.scorer_id", playerID).OrWhereEq("goals.assist_id", playerID)
			}).
			Select(
				"goals.scorer_id",
				"goals.assist_id",
				"matches.finished_at",
				"matches.started_at",
				"matches.created_at",
			).
			OrderBy("matches.id").
			OrderBy("goals.id"),
		"matches",
		startUTC,
		endUTC,
	)

	return q.Get[PlayerTrendEntry](ctx)
}

// OrphanCountRow holds an aggregated count for orphan goals/assists/appearances grouped by trimmed name.
type OrphanCountRow struct {
	PlayerName string
	Total      int
}

// TeamRankingAggregates holds all tenant-scoped data needed to build the /estatisticas ranking.
type TeamRankingAggregates struct {
	Players        []models.Player
	GoalsByPlayer  map[int64]int
	AssistByPlayer map[int64]int
	GamesByPlayer  map[int64]int
	OrphanGoals    []OrphanCountRow
	OrphanAssists  []OrphanCountRow
	OrphanGames    []OrphanCountRow
}

// TeamAttendanceRow holds per-player attendance SQL aggregates.
type TeamAttendanceRow struct {
	Games        int
	LastPlayedAt *time.Time
}

// TeamAttendanceAggregates holds all tenant-scoped data needed to build the /estatisticas?aba=presenca tab.
type TeamAttendanceAggregates struct {
	TotalGames    int
	ActivePlayers []models.Player
	ByPlayer      map[int64]TeamAttendanceRow
}

// CountGoalsByMatchID counts goals grouped by match_id within the authenticated user's scope.
func CountGoalsByMatchID(ctx context.Context, matchIDs []int64) (map[int64]int, error) {
	user := currentUser(ctx)
	if user == nil {
		return nil, auth.ErrUnauthenticated
	}

	counts := make(map[int64]int, len(matchIDs))
	if len(matchIDs) == 0 {
		return counts, nil
	}

	type matchGoalCount struct {
		MatchID int64
		Total   int
	}
	rows, err := db.Table("goals").
		WhereEq("user_id", user.ID).
		WhereIn("match_id", matchIDs).
		Select("match_id").
		SelectRaw("count(*) as total").
		GroupBy("match_id").
		Get[matchGoalCount](ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		counts[r.MatchID] = r.Total
	}
	return counts, nil
}

// ReadTeamRankingAggregates aggregates player goals, assists, appearances, and orphan stats
// for the authenticated tenant. When startUTC/endUTC are nil (period=all), it queries only
// players, goals, and match_players without touching the matches table.
func ReadTeamRankingAggregates(ctx context.Context, startUTC, endUTC *time.Time) (TeamRankingAggregates, error) {
	user := currentUser(ctx)
	if user == nil {
		return TeamRankingAggregates{}, auth.ErrUnauthenticated
	}

	players, err := model.Query[models.Player]().
		WhereEq("user_id", user.ID).
		OrderBy("name").
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return TeamRankingAggregates{}, err
	}

	goalsByPlayer, err := readGoalCountsByPlayer(ctx, user.ID, "scorer_id", startUTC, endUTC)
	if err != nil {
		return TeamRankingAggregates{}, err
	}
	assistByPlayer, err := readGoalCountsByPlayer(ctx, user.ID, "assist_id", startUTC, endUTC)
	if err != nil {
		return TeamRankingAggregates{}, err
	}
	gamesByPlayer, err := readAppearanceCountsByPlayer(ctx, user.ID, startUTC, endUTC)
	if err != nil {
		return TeamRankingAggregates{}, err
	}

	orphanGoals, err := readOrphanGoalCounts(ctx, user.ID, "scorer_name", "scorer_id", startUTC, endUTC)
	if err != nil {
		return TeamRankingAggregates{}, err
	}
	orphanAssists, err := readOrphanGoalCounts(ctx, user.ID, "assist_name", "assist_id", startUTC, endUTC)
	if err != nil {
		return TeamRankingAggregates{}, err
	}

	var orphanGames []OrphanCountRow
	if len(orphanGoals) > 0 || len(orphanAssists) > 0 {
		orphanGamesQ := db.Table("match_players").
			Select("match_players.player_name as player_name").
			SelectRaw("count(*) as total").
			WhereEq("match_players.user_id", user.ID).
			WhereEq("match_players.present", true).
			WhereNull("match_players.player_id")
		if startUTC != nil && endUTC != nil {
			orphanGamesQ = applyMatchPeriod(
				orphanGamesQ.Join("matches as stat_matches", "stat_matches.id", "=", "match_players.match_id").
					WhereEq("stat_matches.user_id", user.ID),
				"stat_matches",
				startUTC,
				endUTC,
			)
		}
		orphanGames, err = orphanGamesQ.GroupBy("match_players.player_name").OrderBy("match_players.player_name").Get[OrphanCountRow](ctx)
		if err != nil {
			return TeamRankingAggregates{}, err
		}
		slices.SortFunc(orphanGames, func(a, b OrphanCountRow) int {
			return strings.Compare(a.PlayerName, b.PlayerName)
		})
	}

	return TeamRankingAggregates{
		Players:        players,
		GoalsByPlayer:  goalsByPlayer,
		AssistByPlayer: assistByPlayer,
		GamesByPlayer:  gamesByPlayer,
		OrphanGoals:    orphanGoals,
		OrphanAssists:  orphanAssists,
		OrphanGames:    orphanGames,
	}, nil
}

func readGoalCountsByPlayer(ctx context.Context, userID int64, column string, startUTC, endUTC *time.Time) (map[int64]int, error) {
	colRef := "goals.scorer_id"
	if column == "assist_id" {
		colRef = "goals.assist_id"
	}

	q := db.Table("goals").
		SelectRaw(colRef+" as player_id, count(*) as total").
		WhereNotNull(colRef).
		WhereEq("goals.user_id", userID)
	if startUTC != nil && endUTC != nil {
		q = applyMatchPeriod(
			q.Join("matches as stat_matches", "stat_matches.id", "=", "goals.match_id").
				WhereEq("stat_matches.user_id", userID),
			"stat_matches",
			startUTC,
			endUTC,
		)
	}

	type countRow struct {
		PlayerID int64
		Total    int
	}
	rows, err := q.GroupBy(colRef).Get[countRow](ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]int, len(rows))
	for _, r := range rows {
		out[r.PlayerID] = r.Total
	}
	return out, nil
}

func readAppearanceCountsByPlayer(ctx context.Context, userID int64, startUTC, endUTC *time.Time) (map[int64]int, error) {
	q := db.Table("match_players").
		SelectRaw("match_players.player_id as player_id, count(*) as total").
		WhereEq("match_players.user_id", userID).
		WhereEq("match_players.present", true).
		WhereNotNull("match_players.player_id")
	if startUTC != nil && endUTC != nil {
		q = applyMatchPeriod(
			q.Join("matches as stat_matches", "stat_matches.id", "=", "match_players.match_id").
				WhereEq("stat_matches.user_id", userID),
			"stat_matches",
			startUTC,
			endUTC,
		)
	}

	type countRow struct {
		PlayerID int64
		Total    int
	}
	rows, err := q.GroupBy("match_players.player_id").Get[countRow](ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]int, len(rows))
	for _, r := range rows {
		out[r.PlayerID] = r.Total
	}
	return out, nil
}

func readOrphanGoalCounts(ctx context.Context, userID int64, nameCol, idCol string, startUTC, endUTC *time.Time) ([]OrphanCountRow, error) {
	nameRef := "goals.scorer_name"
	idRef := "goals.scorer_id"
	if nameCol == "assist_name" && idCol == "assist_id" {
		nameRef = "goals.assist_name"
		idRef = "goals.assist_id"
	}

	q := db.Table("goals").
		Select(nameRef+" as player_name").
		SelectRaw("count(*) as total").
		WhereNull(idRef).
		WhereNotNull(nameRef).
		WhereEq("goals.user_id", userID)
	if startUTC != nil && endUTC != nil {
		q = applyMatchPeriod(
			q.Join("matches as stat_matches", "stat_matches.id", "=", "goals.match_id").
				WhereEq("stat_matches.user_id", userID),
			"stat_matches",
			startUTC,
			endUTC,
		)
	}

	rows, err := q.GroupBy(nameRef).OrderBy(nameRef).Get[OrphanCountRow](ctx)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(rows, func(a, b OrphanCountRow) int {
		return strings.Compare(a.PlayerName, b.PlayerName)
	})
	return rows, nil
}

// ReadTeamAttendanceAggregates computes active players, total matches, per-player games,
// and latest played timestamp within the optional UTC window.
func ReadTeamAttendanceAggregates(ctx context.Context, startUTC, endUTC *time.Time) (TeamAttendanceAggregates, error) {
	user := currentUser(ctx)
	if user == nil {
		return TeamAttendanceAggregates{}, auth.ErrUnauthenticated
	}

	totalGames, err := applyMatchPeriod(
		db.Table("matches").WhereEq("matches.user_id", user.ID),
		"matches",
		startUTC,
		endUTC,
	).Count(ctx)
	if err != nil {
		return TeamAttendanceAggregates{}, err
	}

	counts, err := readAppearanceCountsByPlayer(ctx, user.ID, startUTC, endUTC)
	if err != nil {
		return TeamAttendanceAggregates{}, err
	}

	type lastRow struct {
		PlayerID     int64
		LastPlayedAt any
	}
	lastRows, err := applyMatchPeriod(
		db.Table("match_players").
			Join("matches", "matches.id", "=", "match_players.match_id").
			WhereEq("match_players.user_id", user.ID).
			WhereEq("match_players.present", true).
			WhereNotNull("match_players.player_id").
			WhereEq("matches.user_id", user.ID).
			Select("match_players.player_id").
			SelectRaw("max(coalesce(matches.finished_at, matches.started_at, matches.created_at)) as last_played_at").
			GroupBy("match_players.player_id"),
		"matches",
		startUTC,
		endUTC,
	).Get[lastRow](ctx)
	if err != nil {
		return TeamAttendanceAggregates{}, err
	}

	activePlayers, err := model.Query[models.Player]().
		WhereEq("user_id", user.ID).
		WhereNull("archived_at").
		OrderBy("name").
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return TeamAttendanceAggregates{}, err
	}

	byPlayer := make(map[int64]TeamAttendanceRow, len(activePlayers))
	for playerID, games := range counts {
		byPlayer[playerID] = TeamAttendanceRow{Games: games}
	}
	for _, lr := range lastRows {
		ts, err := parseDBTimestamp(lr.LastPlayedAt)
		if err != nil {
			return TeamAttendanceAggregates{}, err
		}
		entry := byPlayer[lr.PlayerID]
		entry.LastPlayedAt = ts
		byPlayer[lr.PlayerID] = entry
	}

	return TeamAttendanceAggregates{
		TotalGames:    totalGames,
		ActivePlayers: activePlayers,
		ByPlayer:      byPlayer,
	}, nil
}

// ReadAvailableYearTimestamps loads match reference timestamps when fromMatches is true,
// or match_players.created_at when false (preserving zero queries on matches for period=all).
func ReadAvailableYearTimestamps(ctx context.Context, fromMatches bool) ([]time.Time, error) {
	user := currentUser(ctx)
	if user == nil {
		return nil, auth.ErrUnauthenticated
	}

	if !fromMatches {
		type mpRow struct {
			CreatedAt time.Time
		}
		rows, err := db.Table("match_players").
			WhereEq("user_id", user.ID).
			Select("created_at").
			OrderBy("id").
			Get[mpRow](ctx)
		if err != nil {
			return nil, err
		}
		out := make([]time.Time, 0, len(rows))
		for _, r := range rows {
			if !r.CreatedAt.IsZero() {
				out = append(out, r.CreatedAt)
			}
		}
		return out, nil
	}

	type matchDateRow struct {
		FinishedAt *time.Time
		StartedAt  *time.Time
		CreatedAt  time.Time
	}
	rows, err := db.Table("matches").
		WhereEq("user_id", user.ID).
		Select("finished_at", "started_at", "created_at").
		OrderBy("id").
		Get[matchDateRow](ctx)
	if err != nil {
		return nil, err
	}
	out := make([]time.Time, 0, len(rows))
	for _, r := range rows {
		if r.FinishedAt != nil && !r.FinishedAt.IsZero() {
			out = append(out, *r.FinishedAt)
		} else if r.StartedAt != nil && !r.StartedAt.IsZero() {
			out = append(out, *r.StartedAt)
		} else if !r.CreatedAt.IsZero() {
			out = append(out, r.CreatedAt)
		}
	}
	return out, nil
}

func parseDBTimestamp(raw any) (*time.Time, error) {
	if raw == nil {
		return nil, nil
	}
	switch v := raw.(type) {
	case time.Time:
		if v.IsZero() {
			return nil, nil
		}
		utc := v.UTC()
		return &utc, nil
	case *time.Time:
		if v == nil || v.IsZero() {
			return nil, nil
		}
		utc := v.UTC()
		return &utc, nil
	case []byte:
		return parseDBTimestamp(string(v))
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return nil, nil
		}
		layouts := []string{
			time.RFC3339Nano,
			time.RFC3339,
			"2006-01-02 15:04:05.999999999Z07:00",
			"2006-01-02 15:04:05.999999999-07:00",
			"2006-01-02 15:04:05.999999999",
			"2006-01-02 15:04:05",
			"2006-01-02T15:04:05.999999999",
			"2006-01-02T15:04:05",
		}
		for _, layout := range layouts {
			if parsed, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
				utc := parsed.UTC()
				return &utc, nil
			}
		}
		return nil, fmt.Errorf("tenancy: unsupported timestamp format %q", s)
	default:
		return nil, fmt.Errorf("tenancy: unsupported timestamp type %T", raw)
	}
}
