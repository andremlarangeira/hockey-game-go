package publicchampionships

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/head"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	champdomain "app/championships"
	"app/handlers/matches"
	"app/models"
	"app/services"
	championshipsvc "app/services/championships"
	"app/shareimage"
	"app/support"
	"app/tenancy"
)

func Show(r *web.Request) *web.Response {
	token := r.PathValue("token")
	data, err := tenancy.ResolvePublicChampionship(r, token)
	if err != nil {
		if errors.Is(err, tenancy.ErrPublicLinkNotFound) {
			return web.Abort(http.StatusNotFound)
		}
		return web.Fail(err)
	}

	summary, err := championshipsvc.SummaryFromModels(
		r,
		data.Championship,
		data.Teams,
		data.Players,
		data.Games,
		data.Events,
	)
	if err != nil {
		return web.Fail(err)
	}

	props := buildShowProps(r, data, summary)

	publicURL, err := support.AppRouteURL(r, "public.championships.show", "token", token)
	if err != nil {
		return web.Fail(err)
	}
	imageURL, err := support.AppRouteURL(r, "public.championships.image", "token", token)
	if err != nil {
		return web.Fail(err)
	}

	description := buildChampionshipDescription(data, summary)

	head.Merge(r, head.Head{
		Title:         data.Championship.Name,
		TitleTemplate: "%s - Hockey Game",
		Description:   description,
		Robots:        "noindex, nofollow",
		Type:          "website",
		TwitterCard:   "summary_large_image",
		Images: []head.Image{
			{URL: imageURL, Width: shareimage.Width, Height: shareimage.Height},
		},
		Meta: map[string]string{
			"og:url": publicURL,
		},
	})

	return inertia.Render("public/championships/Show", props).
		WithHeader("X-Robots-Tag", "noindex, nofollow").
		WithHeader("Referrer-Policy", "no-referrer")
}

func Game(r *web.Request) *web.Response {
	token := r.PathValue("token")
	gameID, ok := parseGameID(r.PathValue("game"))
	if !ok {
		return web.Abort(http.StatusNotFound)
	}

	data, err := tenancy.ResolvePublicChampionshipGame(r, token, gameID)
	if err != nil {
		if errors.Is(err, tenancy.ErrPublicLinkNotFound) {
			return web.Abort(http.StatusNotFound)
		}
		return web.Fail(err)
	}

	props := buildGameProps(r, data)

	publicURL, err := support.AppRouteURL(r, "public.championships.games.show", "token", token, "game", gameID)
	if err != nil {
		return web.Fail(err)
	}
	imageURL, err := support.AppRouteURL(r, "public.championships.games.image", "token", token, "game", gameID)
	if err != nil {
		return web.Fail(err)
	}

	homeName, awayName := resolveGameSideNames(data)
	title := fmt.Sprintf("%s %d x %d %s — %s", homeName, data.Game.HomeRegularScore, data.Game.AwayRegularScore, awayName, data.Championship.Name)
	if data.Game.IsBye {
		title = fmt.Sprintf("%s (BYE) — %s", homeName, data.Championship.Name)
	}
	description := buildGameDescription(data)

	head.Merge(r, head.Head{
		Title:         title,
		TitleTemplate: "%s",
		Description:   description,
		Robots:        "noindex, nofollow",
		Type:          "website",
		TwitterCard:   "summary_large_image",
		Images: []head.Image{
			{URL: imageURL, Width: shareimage.Width, Height: shareimage.Height},
		},
		Meta: map[string]string{
			"og:url": publicURL,
		},
	})

	return inertia.Render("public/championships/Game", props).
		WithHeader("X-Robots-Tag", "noindex, nofollow").
		WithHeader("Referrer-Policy", "no-referrer")
}

func Image(r *web.Request) *web.Response {
	token := r.PathValue("token")
	data, err := tenancy.ResolvePublicChampionship(r, token)
	if err != nil {
		if errors.Is(err, tenancy.ErrPublicLinkNotFound) {
			return web.Abort(http.StatusNotFound)
		}
		return web.Fail(err)
	}

	imgData, err := BuildImageData(r, data)
	if err != nil {
		return web.Fail(err)
	}

	etag := shareimage.ChampionshipETag(imgData)
	if support.IfNoneMatchMatches(r.Header.Get("If-None-Match"), etag) {
		return support.NotModifiedImageResponse(etag)
	}

	pngBytes, _, err := services.ShareImageRenderer(r).RenderChampionship(r, imgData)
	if err != nil {
		if errors.Is(err, shareimage.ErrRenderBusy) {
			return support.ImageServiceUnavailableResponse()
		}
		return web.Fail(err)
	}

	return support.PNGImageResponse(pngBytes, etag)
}

func GameImage(r *web.Request) *web.Response {
	token := r.PathValue("token")
	gameID, ok := parseGameID(r.PathValue("game"))
	if !ok {
		return web.Abort(http.StatusNotFound)
	}

	data, err := tenancy.ResolvePublicChampionshipGame(r, token, gameID)
	if err != nil {
		if errors.Is(err, tenancy.ErrPublicLinkNotFound) {
			return web.Abort(http.StatusNotFound)
		}
		return web.Fail(err)
	}

	loc := support.LoadDisplayLocation(services.DisplayTimezoneName(r))
	imgData := BuildGameImageData(data, loc)
	etag := shareimage.ChampionshipGameETag(imgData)
	if support.IfNoneMatchMatches(r.Header.Get("If-None-Match"), etag) {
		return support.NotModifiedImageResponse(etag)
	}

	pngBytes, _, err := services.ShareImageRenderer(r).RenderChampionshipGame(r, imgData)
	if err != nil {
		if errors.Is(err, shareimage.ErrRenderBusy) {
			return support.ImageServiceUnavailableResponse()
		}
		return web.Fail(err)
	}

	return support.PNGImageResponse(pngBytes, etag)
}

// BuildImageData maps resolved public championship data into the pure shareimage payload.
func BuildImageData(ctx context.Context, data tenancy.PublicChampionshipData) (shareimage.ChampionshipData, error) {
	summary, err := championshipsvc.SummaryFromModels(
		ctx,
		data.Championship,
		data.Teams,
		data.Players,
		data.Games,
		data.Events,
	)
	if err != nil {
		return shareimage.ChampionshipData{}, err
	}

	teamsByID := make(map[int64]models.ChampionshipTeam, len(data.Teams))
	for _, t := range data.Teams {
		teamsByID[t.ID] = t
	}

	championName := ""
	if summary.Podium.ChampionTeamID != nil {
		if t, ok := teamsByID[*summary.Podium.ChampionTeamID]; ok {
			championName = t.Name
		}
	}

	hasLive := false
	for _, g := range data.Games {
		if g.Status == champdomain.GameStatusLive {
			hasLive = true
			break
		}
	}

	var ownerForTheme *models.User
	if data.OwnerExists {
		ownerForTheme = &models.User{
			PrimaryColor:   data.PrimaryColor,
			SecondaryColor: data.SecondaryColor,
		}
	}
	theme := support.ResolveTeamTheme(ownerForTheme)

	venue := ""
	if data.Championship.Venue != nil {
		venue = *data.Championship.Venue
	}

	return shareimage.ChampionshipData{
		Name:           data.Championship.Name,
		City:           data.Championship.City,
		Venue:          venue,
		StatusLabel:    data.Championship.Status.Label(),
		PrimaryColor:   theme.Primary,
		SecondaryColor: theme.Secondary,
		TeamsCount:     len(data.Teams),
		TotalGames:     summary.TotalGames,
		FinishedGames:  summary.FinishedGames,
		TotalGoals:     summary.TotalGoals,
		ChampionName:   championName,
		HasLiveGame:    hasLive,
	}, nil
}

// BuildGameImageData maps resolved public championship game data into the pure shareimage payload.
func BuildGameImageData(data tenancy.PublicChampionshipGameData, loc *time.Location) shareimage.ChampionshipGameData {
	if loc == nil {
		loc = time.UTC
	}

	teamsByID := make(map[int64]models.ChampionshipTeam, len(data.Teams))
	for _, t := range data.Teams {
		teamsByID[t.ID] = t
	}
	playersByID := make(map[int64]models.ChampionshipPlayer, len(data.Players))
	for _, p := range data.Players {
		playersByID[p.ID] = p
	}

	homeName, awayName := resolveGameSideNames(data)
	homeColor := shareimage.DefaultPrimaryHex
	awayColor := shareimage.DefaultSecondaryHex
	if data.Game.HomeTeamID != nil {
		if t, ok := teamsByID[*data.Game.HomeTeamID]; ok && t.PrimaryColor != "" {
			homeColor = t.PrimaryColor
		}
	}
	if data.Game.AwayTeamID != nil {
		if t, ok := teamsByID[*data.Game.AwayTeamID]; ok && t.PrimaryColor != "" {
			awayColor = t.PrimaryColor
		}
	}

	groupCode := ""
	if data.Game.GroupCode != nil {
		groupCode = *data.Game.GroupCode
	}

	var dateLabel string
	if formatted := matches.FormatDisplayDateTime(data.Game.FinishedAt, loc); formatted != nil {
		dateLabel = *formatted
	} else if formatted := matches.FormatDisplayDateTime(data.Game.StartedAt, loc); formatted != nil {
		dateLabel = *formatted
	} else if formatted := matches.FormatDisplayDateTime(data.Game.ScheduledAt, loc); formatted != nil {
		dateLabel = *formatted
	} else if data.Game.Venue != nil && strings.TrimSpace(*data.Game.Venue) != "" {
		dateLabel = strings.TrimSpace(*data.Game.Venue)
	}

	scorers := extractUniqueGoalScorers(data.Events, playersByID, shareimage.MaxMatchScorers)

	return shareimage.ChampionshipGameData{
		ChampionshipName:  data.Championship.Name,
		PhaseLabel:        data.Game.Phase.Label(),
		GroupCode:         groupCode,
		StatusLabel:       gameStatusLabel(data.Game.Status),
		HomeName:          homeName,
		HomeColor:         homeColor,
		HomeScore:         data.Game.HomeRegularScore,
		AwayName:          awayName,
		AwayColor:         awayColor,
		AwayScore:         data.Game.AwayRegularScore,
		IsBye:             data.Game.IsBye,
		WentToOvertime:    data.Game.WentToOvertime,
		WentToShootout:    data.Game.WentToShootout,
		HomeShootoutScore: data.Game.HomeShootoutScore,
		AwayShootoutScore: data.Game.AwayShootoutScore,
		DateLabel:         dateLabel,
		Scorers:           scorers,
	}
}

func buildShowProps(ctx context.Context, data tenancy.PublicChampionshipData, summary champdomain.Summary) inertia.Props {
	teamsByID := make(map[int64]models.ChampionshipTeam, len(data.Teams))
	formattedTeams := make([]map[string]any, len(data.Teams))
	for i, t := range data.Teams {
		teamsByID[t.ID] = t
		formattedTeams[i] = formatPublicTeam(ctx, t)
	}

	sortedGames := slices.Clone(data.Games)
	slices.SortStableFunc(sortedGames, func(a, b models.ChampionshipGame) int {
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

	formattedGames := make([]map[string]any, len(sortedGames))
	for i, g := range sortedGames {
		formattedGames[i] = formatPublicGame(ctx, g, teamsByID)
	}

	return inertia.Props{
		"championship": formatPublicChampionship(data.Championship),
		"teams":        formattedTeams,
		"games":        formattedGames,
		"standings":    formatPublicStandings(summary.StandingsByGroup, summary.StandingsOrder),
		"stats":        formatPublicStats(summary, teamsByID),
	}
}

func buildGameProps(ctx context.Context, data tenancy.PublicChampionshipGameData) inertia.Props {
	teamsByID := make(map[int64]models.ChampionshipTeam, len(data.Teams))
	for _, t := range data.Teams {
		teamsByID[t.ID] = t
	}
	playersByID := make(map[int64]models.ChampionshipPlayer, len(data.Players))
	for _, p := range data.Players {
		playersByID[p.ID] = p
	}

	formattedEvents := make([]map[string]any, len(data.Events))
	for i, ev := range data.Events {
		formattedEvents[i] = formatPublicEvent(ev, playersByID)
	}

	var pollInterval any
	if data.Game.Status == champdomain.GameStatusLive {
		pollInterval = 5000
	}

	return inertia.Props{
		"championship":     formatPublicChampionship(data.Championship),
		"game":             formatPublicGame(ctx, data.Game, teamsByID),
		"events":           formattedEvents,
		"poll_interval_ms": pollInterval,
	}
}

func formatPublicChampionship(c models.Championship) map[string]any {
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

	return map[string]any{
		"name":         c.Name,
		"city":         c.City,
		"venue":        c.Venue,
		"starts_on":    startsOn,
		"ends_on":      endsOn,
		"status":       string(c.Status),
		"status_label": c.Status.Label(),
	}
}

func formatPublicTeam(ctx context.Context, t models.ChampionshipTeam) map[string]any {
	return map[string]any{
		"id":              t.ID,
		"name":            t.Name,
		"short_name":      t.ShortName,
		"primary_color":   t.PrimaryColor,
		"secondary_color": t.SecondaryColor,
		"logo_url":        t.LogoURL(ctx),
		"group_code":      t.GroupCode,
	}
}

func formatPublicGame(ctx context.Context, g models.ChampionshipGame, teamsByID map[int64]models.ChampionshipTeam) map[string]any {
	var homeTeamObj, awayTeamObj any
	var homeSource, awaySource *string

	if g.HomeTeamID != nil {
		if t, ok := teamsByID[*g.HomeTeamID]; ok {
			homeTeamObj = formatPublicTeam(ctx, t)
		}
	}
	if homeTeamObj == nil {
		label := sourceLabel(g.HomeSource)
		homeSource = &label
	}

	if g.AwayTeamID != nil {
		if t, ok := teamsByID[*g.AwayTeamID]; ok {
			awayTeamObj = formatPublicTeam(ctx, t)
		}
	}
	if awayTeamObj == nil {
		label := sourceLabel(g.AwaySource)
		awaySource = &label
	}

	return map[string]any{
		"id":                  g.ID,
		"phase":               string(g.Phase),
		"phase_label":         g.Phase.Label(),
		"group_code":          g.GroupCode,
		"round_number":        g.RoundNumber,
		"leg_number":          g.LegNumber,
		"bracket_position":    g.BracketPosition,
		"home_source":         homeSource,
		"away_source":         awaySource,
		"home_team":           homeTeamObj,
		"away_team":           awayTeamObj,
		"status":              string(g.Status),
		"is_bye":              g.IsBye,
		"home_regular_score":  g.HomeRegularScore,
		"away_regular_score":  g.AwayRegularScore,
		"went_to_overtime":    g.WentToOvertime,
		"went_to_shootout":    g.WentToShootout,
		"home_shootout_score": g.HomeShootoutScore,
		"away_shootout_score": g.AwayShootoutScore,
		"winner_team_id":      g.WinnerTeamID,
		"venue":               g.Venue,
		"scheduled_at":        formatISO(g.ScheduledAt),
		"started_at":          formatISO(g.StartedAt),
		"finished_at":         formatISO(g.FinishedAt),
	}
}

func formatPublicStandings(standingsMap map[string]champdomain.GroupStandings, order []string) map[string]any {
	keys := order
	if len(keys) == 0 && len(standingsMap) > 0 {
		keys = make([]string, 0, len(standingsMap))
		for k := range standingsMap {
			keys = append(keys, k)
		}
		slices.Sort(keys)
	}

	formatted := make(map[string]any, len(keys))
	for _, code := range keys {
		gs, ok := standingsMap[code]
		if !ok {
			continue
		}
		rows := make([]map[string]any, len(gs.Rows))
		for i, row := range gs.Rows {
			rows[i] = map[string]any{
				"position":        row.Position,
				"team_id":         row.TeamID,
				"team_name":       row.TeamName,
				"team_logo_url":   row.TeamLogoURL,
				"primary_color":   row.PrimaryColor,
				"points":          row.Points,
				"played":          row.Played,
				"wins":            row.Wins,
				"draws":           row.Draws,
				"losses":          row.Losses,
				"goals_for":       row.GoalsFor,
				"goals_against":   row.GoalsAgainst,
				"goal_difference": row.GoalDifference,
				"qualifies":       row.Qualifies,
			}
		}
		formatted[code] = map[string]any{
			"group_code":         gs.GroupCode,
			"all_games_finished": gs.AllGamesFinished,
			"rows":               rows,
		}
	}
	return formatted
}

func formatPublicStats(summary champdomain.Summary, teamsByID map[int64]models.ChampionshipTeam) map[string]any {
	mapLeaders := func(src []champdomain.PlayerLeaderRow) []map[string]any {
		out := make([]map[string]any, len(src))
		for i, row := range src {
			out[i] = map[string]any{
				"player_id":     row.PlayerID,
				"player_name":   row.PlayerName,
				"jersey_number": row.JerseyNumber,
				"team_id":       row.TeamID,
				"team_name":     row.TeamName,
				"team_logo_url": row.TeamLogoURL,
				"goals":         row.Goals,
				"assists":       row.Assists,
				"points":        row.Points,
			}
		}
		return out
	}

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

	return map[string]any{
		"podium": map[string]any{
			"champion_team_id":      summary.Podium.ChampionTeamID,
			"champion_team_name":    teamNamePtr(summary.Podium.ChampionTeamID),
			"runner_up_team_id":     summary.Podium.RunnerUpTeamID,
			"runner_up_team_name":   teamNamePtr(summary.Podium.RunnerUpTeamID),
			"third_place_team_id":   summary.Podium.ThirdPlaceTeamID,
			"third_place_team_name": teamNamePtr(summary.Podium.ThirdPlaceTeamID),
		},
		"top_scorers":       mapLeaders(summary.TopScorers),
		"top_assists":       mapLeaders(summary.TopAssists),
		"top_point_leaders": mapLeaders(summary.TopPointLeaders),
		"total_games":       summary.TotalGames,
		"finished_games":    summary.FinishedGames,
		"total_goals":       summary.TotalGoals,
	}
}

func formatPublicEvent(ev models.ChampionshipGameEvent, playersByID map[int64]models.ChampionshipPlayer) map[string]any {
	playerName := func(id *int64) *string {
		if id == nil {
			return nil
		}
		if p, ok := playersByID[*id]; ok {
			name := p.Name
			return &name
		}
		return nil
	}

	var side *string
	if ev.Side != nil {
		s := string(*ev.Side)
		side = &s
	}

	return map[string]any{
		"id":                        ev.ID,
		"type":                      string(ev.Type),
		"side":                      side,
		"team_id":                   ev.TeamID,
		"primary_player_name":       playerName(ev.PrimaryPlayerID),
		"first_assist_player_name":  playerName(ev.FirstAssistPlayerID),
		"second_assist_player_name": playerName(ev.SecondAssistPlayerID),
		"period":                    ev.Period,
		"is_overtime":               ev.IsOvertime,
		"elapsed_seconds":           ev.ElapsedSeconds,
		"shootout_round":            ev.ShootoutRound,
		"shootout_scored":           ev.ShootoutScored,
		"period_mark_type":          ev.PeriodMarkType,
	}
}

func sourceLabel(source string) string {
	if strings.HasPrefix(source, "winner:") {
		return "Vencedor de " + strings.TrimPrefix(source, "winner:")
	}
	if strings.HasPrefix(source, "loser:") {
		return "Perdedor de " + strings.TrimPrefix(source, "loser:")
	}
	return source
}

func resolveGameSideNames(data tenancy.PublicChampionshipGameData) (string, string) {
	teamsByID := make(map[int64]models.ChampionshipTeam, len(data.Teams))
	for _, t := range data.Teams {
		teamsByID[t.ID] = t
	}

	homeName := sourceLabel(data.Game.HomeSource)
	if homeName == "" {
		homeName = "A definir"
	}
	if data.Game.HomeTeamID != nil {
		if t, ok := teamsByID[*data.Game.HomeTeamID]; ok {
			homeName = t.Name
		}
	}

	awayName := sourceLabel(data.Game.AwaySource)
	if awayName == "" {
		awayName = "A definir"
	}
	if data.Game.AwayTeamID != nil {
		if t, ok := teamsByID[*data.Game.AwayTeamID]; ok {
			awayName = t.Name
		}
	}

	return homeName, awayName
}

func extractUniqueGoalScorers(events []models.ChampionshipGameEvent, playersByID map[int64]models.ChampionshipPlayer, maxScorers int) []string {
	if maxScorers <= 0 {
		return nil
	}
	seen := make(map[int64]struct{}, maxScorers)
	out := make([]string, 0, maxScorers)
	for _, ev := range events {
		if ev.Type != champdomain.GameEventTypeGoal || ev.PrimaryPlayerID == nil {
			continue
		}
		if _, exists := seen[*ev.PrimaryPlayerID]; exists {
			continue
		}
		p, ok := playersByID[*ev.PrimaryPlayerID]
		if !ok || strings.TrimSpace(p.Name) == "" {
			continue
		}
		seen[*ev.PrimaryPlayerID] = struct{}{}
		out = append(out, strings.TrimSpace(p.Name))
		if len(out) == maxScorers {
			break
		}
	}
	return out
}

func buildChampionshipDescription(data tenancy.PublicChampionshipData, summary champdomain.Summary) string {
	location := data.Championship.City
	if data.Championship.Venue != nil && strings.TrimSpace(*data.Championship.Venue) != "" {
		location += " · " + strings.TrimSpace(*data.Championship.Venue)
	}
	return fmt.Sprintf(
		"%s · %s · %d equipes · %d/%d jogos · %d gols.",
		location,
		data.Championship.Status.Label(),
		len(data.Teams),
		summary.FinishedGames,
		summary.TotalGames,
		summary.TotalGoals,
	)
}

func buildGameDescription(data tenancy.PublicChampionshipGameData) string {
	parts := []string{data.Championship.Name, data.Game.Phase.Label()}
	if data.Game.GroupCode != nil && strings.TrimSpace(*data.Game.GroupCode) != "" {
		parts = append(parts, "Grupo "+strings.TrimSpace(*data.Game.GroupCode))
	}
	parts = append(parts, gameStatusLabel(data.Game.Status))
	if data.Game.WentToShootout {
		parts = append(parts, fmt.Sprintf("Pênaltis %d-%d", data.Game.HomeShootoutScore, data.Game.AwayShootoutScore))
	}
	return strings.Join(parts, " · ") + "."
}

func gameStatusLabel(status champdomain.GameStatus) string {
	switch status {
	case champdomain.GameStatusLive:
		return "Ao vivo"
	case champdomain.GameStatusFinished:
		return "Encerrado"
	default:
		return "Agendado"
	}
}

func parseGameID(raw string) (int64, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false
	}
	id, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func formatISO(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}
