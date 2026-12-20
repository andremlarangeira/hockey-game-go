package championships

import (
	"cmp"
	"context"
	"slices"
	"time"

	"go.laravel.com/inertia"

	champdomain "app/championships"
	"app/models"
	championshipsvc "app/services/championships"
	"app/tenancy"
)

// FormatChampionship mirrors ChampionshipPresenter::formatChampionship.
func FormatChampionship(c models.Championship) map[string]any {
	var startsOn *string
	if c.StartsOn != nil {
		s := c.StartsOn.String()
		startsOn = &s
	}
	var endsOn *string
	if c.EndsOn != nil {
		s := c.EndsOn.String()
		endsOn = &s
	}

	var manualRes any = []any{}
	if c.ManualTieResolutions != nil && len(c.ManualTieResolutions.V) > 0 {
		manualRes = c.ManualTieResolutions.V
	}

	return map[string]any{
		"id":                     c.ID,
		"name":                   c.Name,
		"city":                   c.City,
		"venue":                  c.Venue,
		"starts_on":              startsOn,
		"ends_on":                endsOn,
		"status":                 string(c.Status),
		"rules":                  c.Rules.V,
		"manual_tie_resolutions": manualRes,
		"drawn_at":               formatISO(c.DrawnAt),
		"bracket_generated_at":   formatISO(c.BracketGeneratedAt),
		"completed_at":           formatISO(c.CompletedAt),
	}
}

// ShowProps builds the exact props expected by championships/Show.vue and ChampionshipHttpTest.
func ShowProps(ctx context.Context, engine *championshipsvc.Engine, c models.Championship, publicLink map[string]any) (inertia.Props, error) {
	teams, players, playersByTeam, teamsByID, err := loadTeamsWithPlayers(ctx, c.ID)
	if err != nil {
		return nil, err
	}

	allGames, err := loadSortedGames(ctx, c.ID)
	if err != nil {
		return nil, err
	}

	engineSummary, err := engine.SummaryFromLoaded(ctx, c, teams, players, allGames)
	if err != nil {
		return nil, err
	}

	formattedStandings := formatStandingsMap(engineSummary.StandingsByGroup, engineSummary.StandingsOrder)
	statusFlags := computeStatusFlags(c, len(teams), allGames, engineSummary.StandingsByGroup)

	formattedGames := make([]map[string]any, len(allGames))
	gamesByPhase := map[string][]map[string]any{}
	bracket := make([]map[string]any, 0)

	for i, game := range allGames {
		fg := formatGame(ctx, game, teamsByID)
		formattedGames[i] = fg
		phaseKey := string(game.Phase)
		gamesByPhase[phaseKey] = append(gamesByPhase[phaseKey], fg)
		if game.Phase != champdomain.GamePhaseGroup {
			bracket = append(bracket, fg)
		}
	}

	formattedTeams := make([]map[string]any, len(teams))
	for i, team := range teams {
		formattedTeams[i] = formatTeam(ctx, team, playersByTeam[team.ID])
	}

	auditLogs, err := loadAuditLogs(ctx, c.ID)
	if err != nil {
		return nil, err
	}

	summary := formatSummary(engineSummary, teamsByID)
	champMap := FormatChampionship(c)
	champMap["can_edit_rules"] = statusFlags["can_edit_rules"]
	champMap["can_draw"] = statusFlags["can_draw"]
	champMap["can_generate_bracket"] = statusFlags["can_generate_bracket"]

	if publicLink == nil {
		publicLink = map[string]any{
			"enabled": false,
			"url":     nil,
		}
	}

	return inertia.Props{
		"championship":         champMap,
		"teams":                formattedTeams,
		"standings":            formattedStandings,
		"games":                gamesByPhase,
		"all_games":            formattedGames,
		"bracket":              bracket,
		"audit_logs":           auditLogs,
		"audit_log":            auditLogs,
		"status_flags":         statusFlags,
		"can_edit_rules":       statusFlags["can_edit_rules"],
		"can_draw":             statusFlags["can_draw"],
		"can_generate_bracket": statusFlags["can_generate_bracket"],
		"summary":              summary,
		"public_link":          publicLink,
	}, nil
}

// SummaryProps builds the exact props expected by championships/Summary.vue and ChampionshipHttpTest.
func SummaryProps(ctx context.Context, engine *championshipsvc.Engine, c models.Championship) (inertia.Props, error) {
	teams, players, _, teamsByID, err := loadTeamsWithPlayers(ctx, c.ID)
	if err != nil {
		return nil, err
	}

	allGames, err := loadSortedGames(ctx, c.ID)
	if err != nil {
		return nil, err
	}

	bracket := make([]map[string]any, 0)
	results := make([]map[string]any, 0)
	for _, game := range allGames {
		fg := formatGame(ctx, game, teamsByID)
		if game.Phase != champdomain.GamePhaseGroup {
			bracket = append(bracket, fg)
		}
		if !game.IsBye && game.Status == champdomain.GameStatusFinished {
			results = append(results, fg)
		}
	}

	engineSummary, err := engine.SummaryFromLoaded(ctx, c, teams, players, allGames)
	if err != nil {
		return nil, err
	}

	formattedSummary := formatSummary(engineSummary, teamsByID)
	formattedStandings := formatStandingsMap(engineSummary.StandingsByGroup, engineSummary.StandingsOrder)

	auditLogs, err := loadAuditLogs(ctx, c.ID)
	if err != nil {
		return nil, err
	}

	return inertia.Props{
		"championship":      FormatChampionship(c),
		"summary":           formattedSummary,
		"podium":            formattedSummary["podium"],
		"top_scorers":       formattedSummary["top_scorers"],
		"topScorers":        formattedSummary["topScorers"],
		"top_assists":       formattedSummary["top_assists"],
		"topAssists":        formattedSummary["topAssists"],
		"top_point_leaders": formattedSummary["top_point_leaders"],
		"topPointLeaders":   formattedSummary["topPointLeaders"],
		"total_games":       formattedSummary["total_games"],
		"finished_games":    formattedSummary["finished_games"],
		"total_goals":       formattedSummary["total_goals"],
		"standings":         formattedStandings,
		"bracket":           bracket,
		"results":           results,
		"audit_logs":        auditLogs,
		"audit_log":         auditLogs,
	}, nil
}

// LiveGameProps builds the exact props expected by championships/GameLive.vue (parity with ChampionshipPresenter::liveGameProps).
func LiveGameProps(ctx context.Context, c models.Championship, game models.ChampionshipGame) (inertia.Props, error) {
	teamIDSet := map[int64]struct{}{}
	teamIDs := make([]int64, 0, 3)
	addTeamID := func(id *int64) {
		if id == nil {
			return
		}
		if _, ok := teamIDSet[*id]; ok {
			return
		}
		teamIDSet[*id] = struct{}{}
		teamIDs = append(teamIDs, *id)
	}
	addTeamID(game.HomeTeamID)
	addTeamID(game.AwayTeamID)
	addTeamID(game.WinnerTeamID)

	teamsByID := make(map[int64]models.ChampionshipTeam, len(teamIDs))
	playersByTeam := make(map[int64][]models.ChampionshipPlayer, len(teamIDs))
	playersByID := make(map[int64]models.ChampionshipPlayer)

	if len(teamIDs) > 0 {
		teams, err := tenancy.Query[models.ChampionshipTeam](ctx, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
			return q.WhereEq("championship_id", c.ID).WhereIn("id", teamIDs)
		}).OrderBy("id").Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, t := range teams {
			teamsByID[t.ID] = t
		}

		teamPlayers, err := tenancy.Query[models.ChampionshipPlayer](ctx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
			return q.WhereEq("championship_id", c.ID).WhereIn("championship_team_id", teamIDs)
		}).OrderBy("jersey_number").OrderBy("name").OrderBy("id").Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, p := range teamPlayers {
			playersByTeam[p.ChampionshipTeamID] = append(playersByTeam[p.ChampionshipTeamID], p)
			playersByID[p.ID] = p
		}
	}

	events, err := tenancy.Query[models.ChampionshipGameEvent](ctx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_id", c.ID).WhereEq("championship_game_id", game.ID)
	}).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}

	var missingPlayerIDs []int64
	missingSeen := map[int64]struct{}{}
	trackMissingPlayer := func(id *int64) {
		if id == nil {
			return
		}
		if _, ok := playersByID[*id]; ok {
			return
		}
		if _, seen := missingSeen[*id]; seen {
			return
		}
		missingSeen[*id] = struct{}{}
		missingPlayerIDs = append(missingPlayerIDs, *id)
	}
	for _, ev := range events {
		trackMissingPlayer(ev.PrimaryPlayerID)
		trackMissingPlayer(ev.FirstAssistPlayerID)
		trackMissingPlayer(ev.SecondAssistPlayerID)
	}
	if len(missingPlayerIDs) > 0 {
		extraPlayers, err := tenancy.Query[models.ChampionshipPlayer](ctx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
			return q.WhereEq("championship_id", c.ID).WhereIn("id", missingPlayerIDs)
		}).Get(ctx)
		if err != nil {
			return nil, err
		}
		for _, p := range extraPlayers {
			playersByID[p.ID] = p
		}
	}

	formattedEvents := make([]map[string]any, len(events))
	for i, ev := range events {
		formattedEvents[i] = formatEvent(ev, playersByID)
	}

	rulesCfg := c.Rules.V
	clockSettings := map[string]any{
		"minutes":           rulesCfg.PeriodMinutes,
		"periods":           rulesCfg.PeriodsCount,
		"rest_seconds":      rulesCfg.RestSeconds,
		"countdown_seconds": rulesCfg.CountdownSeconds,
	}

	var homeTeamData, awayTeamData any
	homeRoster := make([]map[string]any, 0)
	awayRoster := make([]map[string]any, 0)
	if game.HomeTeamID != nil {
		if t, ok := teamsByID[*game.HomeTeamID]; ok {
			formatted := formatTeam(ctx, t, playersByTeam[t.ID])
			homeTeamData = formatted
			if roster, ok := formatted["players"].([]map[string]any); ok {
				homeRoster = roster
			}
		}
	}
	if game.AwayTeamID != nil {
		if t, ok := teamsByID[*game.AwayTeamID]; ok {
			formatted := formatTeam(ctx, t, playersByTeam[t.ID])
			awayTeamData = formatted
			if roster, ok := formatted["players"].([]map[string]any); ok {
				awayRoster = roster
			}
		}
	}

	gameData := formatGame(ctx, game, teamsByID)
	gameData["home_team"] = homeTeamData
	gameData["away_team"] = awayTeamData
	gameData["events"] = formattedEvents
	gameData["clock_settings"] = clockSettings
	gameData["overtime_minutes"] = rulesCfg.OvertimeMinutes
	gameData["max_assists"] = rulesCfg.MaxAssistsPerGoal
	gameData["max_assists_per_goal"] = rulesCfg.MaxAssistsPerGoal

	return inertia.Props{
		"championship": FormatChampionship(c),
		"game":         gameData,
		"teams": map[string]any{
			"home": homeTeamData,
			"away": awayTeamData,
		},
		"rosters": map[string]any{
			"home": homeRoster,
			"away": awayRoster,
		},
		"events":           formattedEvents,
		"clock_settings":   clockSettings,
		"overtime_minutes": rulesCfg.OvertimeMinutes,
		"max_assists":      rulesCfg.MaxAssistsPerGoal,
		"sounds": map[string]any{
			"start":    map[string]any{"type": "builtin", "file": "/sons/apito-inicio.wav"},
			"end":      map[string]any{"type": "builtin", "file": "/sons/buzzer-fim.wav"},
			"rest_end": map[string]any{"type": "builtin", "file": "/sons/bip-fim-descanso.wav"},
		},
	}, nil
}

func formatEvent(ev models.ChampionshipGameEvent, playersByID map[int64]models.ChampionshipPlayer) map[string]any {
	var sidePtr *string
	if ev.Side != nil {
		s := string(*ev.Side)
		sidePtr = &s
	}
	playerName := func(id *int64) *string {
		if id == nil {
			return nil
		}
		if p, ok := playersByID[*id]; ok {
			n := p.Name
			return &n
		}
		return nil
	}

	return map[string]any{
		"id":                        ev.ID,
		"championship_game_id":      ev.ChampionshipGameID,
		"type":                      string(ev.Type),
		"side":                      sidePtr,
		"team_id":                   ev.TeamID,
		"primary_player_id":         ev.PrimaryPlayerID,
		"primary_player_name":       playerName(ev.PrimaryPlayerID),
		"first_assist_player_id":    ev.FirstAssistPlayerID,
		"first_assist_player_name":  playerName(ev.FirstAssistPlayerID),
		"second_assist_player_id":   ev.SecondAssistPlayerID,
		"second_assist_player_name": playerName(ev.SecondAssistPlayerID),
		"period":                    ev.Period,
		"is_overtime":               ev.IsOvertime,
		"elapsed_seconds":           ev.ElapsedSeconds,
		"remaining_seconds":         ev.RemainingSeconds,
		"shootout_round":            ev.ShootoutRound,
		"shootout_scored":           ev.ShootoutScored,
		"period_mark_type":          ev.PeriodMarkType,
		"recorded_at":               ev.RecordedAt.UTC().Format(time.RFC3339),
	}
}

func loadTeamsWithPlayers(ctx context.Context, championshipID int64) ([]models.ChampionshipTeam, []models.ChampionshipPlayer, map[int64][]models.ChampionshipPlayer, map[int64]models.ChampionshipTeam, error) {
	teams, err := tenancy.Query[models.ChampionshipTeam](ctx, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
		return q.WhereEq("championship_id", championshipID)
	}).OrderBy("name").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, nil, nil, nil, err
	}

	players, err := tenancy.Query[models.ChampionshipPlayer](ctx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
		return q.WhereEq("championship_id", championshipID)
	}).OrderBy("jersey_number").OrderBy("name").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, nil, nil, nil, err
	}

	teamsByID := make(map[int64]models.ChampionshipTeam, len(teams))
	for _, t := range teams {
		teamsByID[t.ID] = t
	}

	playersByTeam := make(map[int64][]models.ChampionshipPlayer, len(teams))
	for _, p := range players {
		playersByTeam[p.ChampionshipTeamID] = append(playersByTeam[p.ChampionshipTeamID], p)
	}

	return teams, players, playersByTeam, teamsByID, nil
}

func loadSortedGames(ctx context.Context, championshipID int64) ([]models.ChampionshipGame, error) {
	games, err := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", championshipID)
	}).OrderBy("round_number").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}

	slices.SortStableFunc(games, func(a, b models.ChampionshipGame) int {
		if c := cmp.Compare(a.RoundNumber, b.RoundNumber); c != 0 {
			return c
		}
		if a.BracketPosition != nil && b.BracketPosition != nil {
			if c := cmp.Compare(*a.BracketPosition, *b.BracketPosition); c != 0 {
				return c
			}
		} else if a.BracketPosition == nil && b.BracketPosition != nil {
			return -1
		} else if a.BracketPosition != nil && b.BracketPosition == nil {
			return 1
		}
		return cmp.Compare(a.ID, b.ID)
	})

	return games, nil
}

func loadAuditLogs(ctx context.Context, championshipID int64) ([]map[string]any, error) {
	logs, err := tenancy.Query[models.ChampionshipAuditLog](ctx, func(q *tenancy.Filter[models.ChampionshipAuditLog]) *tenancy.Filter[models.ChampionshipAuditLog] {
		return q.WhereEq("championship_id", championshipID)
	}).With("actor").OrderByDesc("recorded_at").OrderByDesc("id").Limit(50).Get(ctx)
	if err != nil {
		return nil, err
	}

	current := models.CurrentUser(ctx)
	out := make([]map[string]any, len(logs))
	for i, l := range logs {
		var actorName *string
		if l.Actor != nil {
			name := l.Actor.Name
			actorName = &name
		} else if current != nil && current.ID == l.ActorUserID {
			name := current.Name
			actorName = &name
		}

		var beforeSnap any
		if l.BeforeSnapshot != nil && l.BeforeSnapshot.V != nil {
			beforeSnap = l.BeforeSnapshot.V
		}
		var afterSnap any
		if l.AfterSnapshot != nil && l.AfterSnapshot.V != nil {
			afterSnap = l.AfterSnapshot.V
		}

		out[i] = map[string]any{
			"id":                   l.ID,
			"championship_id":      l.ChampionshipID,
			"championship_game_id": l.ChampionshipGameID,
			"actor_user_id":        l.ActorUserID,
			"actor_name":           actorName,
			"action":               l.Action,
			"reason":               l.Reason,
			"before_snapshot":      beforeSnap,
			"after_snapshot":       afterSnap,
			"recorded_at":          l.RecordedAt.UTC().Format(time.RFC3339),
		}
	}
	return out, nil
}

func formatTeam(ctx context.Context, team models.ChampionshipTeam, players []models.ChampionshipPlayer) map[string]any {
	formattedPlayers := make([]map[string]any, len(players))
	for i, p := range players {
		formattedPlayers[i] = map[string]any{
			"id":                   p.ID,
			"championship_team_id": p.ChampionshipTeamID,
			"name":                 p.Name,
			"jersey_number":        p.JerseyNumber,
			"position":             string(p.Position),
			"is_goalkeeper":        p.IsGoalkeeper,
		}
	}

	return map[string]any{
		"id":               team.ID,
		"championship_id":  team.ChampionshipID,
		"name":             team.Name,
		"short_name":       team.ShortName,
		"primary_color":    team.PrimaryColor,
		"secondary_color":  team.SecondaryColor,
		"logo_path":        team.LogoPath,
		"logo_url":         team.LogoURL(ctx),
		"group_code":       team.GroupCode,
		"group_draw_order": team.GroupDrawOrder,
		"seed_pot":         team.SeedPot,
		"players":          formattedPlayers,
	}
}

func formatGame(ctx context.Context, game models.ChampionshipGame, teamsByID map[int64]models.ChampionshipTeam) map[string]any {
	var homeTeamPtr, awayTeamPtr, winnerTeamPtr *models.ChampionshipTeam
	if game.HomeTeamID != nil {
		if t, ok := teamsByID[*game.HomeTeamID]; ok {
			homeTeamPtr = &t
		}
	}
	if game.AwayTeamID != nil {
		if t, ok := teamsByID[*game.AwayTeamID]; ok {
			awayTeamPtr = &t
		}
	}
	if game.WinnerTeamID != nil {
		if t, ok := teamsByID[*game.WinnerTeamID]; ok {
			winnerTeamPtr = &t
		}
	}

	var homeName, awayName, winnerName *string
	var homeTeamObj, awayTeamObj any
	if homeTeamPtr != nil {
		n := homeTeamPtr.Name
		homeName = &n
		homeTeamObj = formatGameTeamSummary(ctx, *homeTeamPtr)
	}
	if awayTeamPtr != nil {
		n := awayTeamPtr.Name
		awayName = &n
		awayTeamObj = formatGameTeamSummary(ctx, *awayTeamPtr)
	}
	if winnerTeamPtr != nil {
		n := winnerTeamPtr.Name
		winnerName = &n
	}

	return map[string]any{
		"id":                  game.ID,
		"championship_id":     game.ChampionshipID,
		"phase":               string(game.Phase),
		"phase_label":         game.Phase.Label(),
		"group_code":          game.GroupCode,
		"round_number":        game.RoundNumber,
		"leg_number":          game.LegNumber,
		"slot_key":            game.SlotKey,
		"bracket_position":    game.BracketPosition,
		"home_source":         game.HomeSource,
		"away_source":         game.AwaySource,
		"home_team_id":        game.HomeTeamID,
		"away_team_id":        game.AwayTeamID,
		"home_team_name":      homeName,
		"away_team_name":      awayName,
		"home_team":           homeTeamObj,
		"away_team":           awayTeamObj,
		"winner_team_id":      game.WinnerTeamID,
		"winner_team_name":    winnerName,
		"venue":               game.Venue,
		"scheduled_at":        formatISO(game.ScheduledAt),
		"started_at":          formatISO(game.StartedAt),
		"finished_at":         formatISO(game.FinishedAt),
		"status":              string(game.Status),
		"is_bye":              game.IsBye,
		"home_regular_score":  game.HomeRegularScore,
		"away_regular_score":  game.AwayRegularScore,
		"went_to_overtime":    game.WentToOvertime,
		"went_to_shootout":    game.WentToShootout,
		"home_shootout_score": game.HomeShootoutScore,
		"away_shootout_score": game.AwayShootoutScore,
	}
}

func formatGameTeamSummary(ctx context.Context, team models.ChampionshipTeam) map[string]any {
	return map[string]any{
		"id":              team.ID,
		"name":            team.Name,
		"short_name":      team.ShortName,
		"primary_color":   team.PrimaryColor,
		"secondary_color": team.SecondaryColor,
		"logo_url":        team.LogoURL(ctx),
	}
}

func formatStandingsMap(standingsMap map[string]champdomain.GroupStandings, order []string) map[string]any {
	keys := order
	if len(keys) == 0 && len(standingsMap) > 0 {
		keys = make([]string, 0, len(standingsMap))
		for k := range standingsMap {
			keys = append(keys, k)
		}
		slices.Sort(keys)
	}

	formatted := make(map[string]any, len(keys))
	for _, groupCode := range keys {
		gs, ok := standingsMap[groupCode]
		if !ok {
			continue
		}

		rows := make([]map[string]any, len(gs.Rows))
		for i, row := range gs.Rows {
			rows[i] = map[string]any{
				"position":              row.Position,
				"team_id":               row.TeamID,
				"teamId":                row.TeamID,
				"team_name":             row.TeamName,
				"teamName":              row.TeamName,
				"team_logo_url":         row.TeamLogoURL,
				"teamLogoUrl":           row.TeamLogoURL,
				"primary_color":         row.PrimaryColor,
				"primaryColor":          row.PrimaryColor,
				"group_code":            row.GroupCode,
				"groupCode":             row.GroupCode,
				"points":                row.Points,
				"played":                row.Played,
				"wins":                  row.Wins,
				"draws":                 row.Draws,
				"losses":                row.Losses,
				"goals_for":             row.GoalsFor,
				"goalsFor":              row.GoalsFor,
				"goals_against":         row.GoalsAgainst,
				"goalsAgainst":          row.GoalsAgainst,
				"goal_difference":       row.GoalDifference,
				"goalDifference":        row.GoalDifference,
				"qualifies":             row.Qualifies,
				"tied_with_next":        row.TiedWithNext,
				"tiedWithNext":          row.TiedWithNext,
				"resolved_by_criterion": row.ResolvedByCriterion,
				"resolvedByCriterion":   row.ResolvedByCriterion,
			}
		}

		unresolved := gs.UnresolvedTieGroups
		if unresolved == nil {
			unresolved = [][]int64{}
		}

		formatted[groupCode] = map[string]any{
			"group_code":            gs.GroupCode,
			"groupCode":             gs.GroupCode,
			"all_games_finished":    gs.AllGamesFinished,
			"allGamesFinished":      gs.AllGamesFinished,
			"unresolved_tie_groups": unresolved,
			"unresolvedTieGroups":   unresolved,
			"rows":                  rows,
		}
	}

	return formatted
}

func formatSummary(summary champdomain.Summary, teamsByID map[int64]models.ChampionshipTeam) map[string]any {
	mapLeaders := func(src []champdomain.PlayerLeaderRow) []map[string]any {
		out := make([]map[string]any, len(src))
		for i, row := range src {
			out[i] = map[string]any{
				"player_id":     row.PlayerID,
				"playerId":      row.PlayerID,
				"player_name":   row.PlayerName,
				"playerName":    row.PlayerName,
				"jersey_number": row.JerseyNumber,
				"jerseyNumber":  row.JerseyNumber,
				"team_id":       row.TeamID,
				"teamId":        row.TeamID,
				"team_name":     row.TeamName,
				"teamName":      row.TeamName,
				"team_logo_url": row.TeamLogoURL,
				"teamLogoUrl":   row.TeamLogoURL,
				"goals":         row.Goals,
				"assists":       row.Assists,
				"points":        row.Points,
				"games_played":  row.GamesPlayed,
				"gamesPlayed":   row.GamesPlayed,
			}
		}
		return out
	}

	topScorers := mapLeaders(summary.TopScorers)
	topAssists := mapLeaders(summary.TopAssists)
	topPointLeaders := mapLeaders(summary.TopPointLeaders)

	teamNamePtr := func(id *int64) *string {
		if id == nil {
			return nil
		}
		if t, ok := teamsByID[*id]; ok {
			name := t.Name
			return &name
		}
		return nil
	}

	podium := map[string]any{
		"champion_team_id":      summary.Podium.ChampionTeamID,
		"championTeamId":        summary.Podium.ChampionTeamID,
		"champion_team_name":    teamNamePtr(summary.Podium.ChampionTeamID),
		"runner_up_team_id":     summary.Podium.RunnerUpTeamID,
		"runnerUpTeamId":        summary.Podium.RunnerUpTeamID,
		"runner_up_team_name":   teamNamePtr(summary.Podium.RunnerUpTeamID),
		"third_place_team_id":   summary.Podium.ThirdPlaceTeamID,
		"thirdPlaceTeamId":      summary.Podium.ThirdPlaceTeamID,
		"third_place_team_name": teamNamePtr(summary.Podium.ThirdPlaceTeamID),
	}

	standingsByGroup := formatStandingsMap(summary.StandingsByGroup, summary.StandingsOrder)

	return map[string]any{
		"standings_by_group": standingsByGroup,
		"standingsByGroup":   standingsByGroup,
		"podium":             podium,
		"total_games":        summary.TotalGames,
		"totalGames":         summary.TotalGames,
		"finished_games":     summary.FinishedGames,
		"finishedGames":      summary.FinishedGames,
		"total_goals":        summary.TotalGoals,
		"totalGoals":         summary.TotalGoals,
		"top_scorers":        topScorers,
		"topScorers":         topScorers,
		"top_assists":        topAssists,
		"topAssists":         topAssists,
		"top_point_leaders":  topPointLeaders,
		"topPointLeaders":    topPointLeaders,
	}
}

func computeStatusFlags(
	c models.Championship,
	teamsCount int,
	allGames []models.ChampionshipGame,
	standingsMap map[string]champdomain.GroupStandings,
) map[string]bool {
	rules := c.Rules.V
	minRequiredTeams := max(rules.GroupsCount*2, rules.TotalQualifiers())

	canEditRules := c.Status == champdomain.ChampionshipStatusDraft

	hasNonScheduledGames := false
	hasStartedKnockout := false
	for _, g := range allGames {
		if g.Status != champdomain.GameStatusScheduled {
			hasNonScheduledGames = true
		}
		if g.Phase != champdomain.GamePhaseGroup && !g.IsBye && g.Status != champdomain.GameStatusScheduled {
			hasStartedKnockout = true
		}
	}

	canDraw := (c.Status == champdomain.ChampionshipStatusDraft && teamsCount >= minRequiredTeams) ||
		(c.Status == champdomain.ChampionshipStatusGroupStage && c.BracketGeneratedAt == nil && !hasNonScheduledGames)

	allGroupsFinished := len(standingsMap) > 0
	for _, gs := range standingsMap {
		if !gs.AllGamesFinished {
			allGroupsFinished = false
			break
		}
	}

	canGenerateBracket := c.Status != champdomain.ChampionshipStatusDraft &&
		allGroupsFinished &&
		!hasStartedKnockout

	return map[string]bool{
		"can_edit_rules":       canEditRules,
		"can_draw":             canDraw,
		"can_generate_bracket": canGenerateBracket,
	}
}

func formatISO(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}
