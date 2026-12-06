package matches

import (
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"go.laravel.com/numeric"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/rules"
	"app/support/playernames"
	"app/tenancy"
)

type StoreMatchInput struct {
	ClientUUID *string              `json:"client_uuid"`
	StartedAt  *string              `json:"started_at"`
	FinishedAt *string              `json:"finished_at"`
	HomeScore  int                  `json:"home_score"`
	AwayScore  int                  `json:"away_score"`
	Settings   *MatchSettingsInput  `json:"settings"`
	Roster     *MatchRosterInput    `json:"roster"`
	Timeline   []TimelineEventInput `json:"timeline"`
	Goals      []GoalInput          `json:"goals"`
}

func (f *StoreMatchInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ClientUUID, rules.UUID()).Label("identificador da partida"),
		rule.Field(&f.StartedAt, rules.DateTimeLike()).Label("início"),
		rule.Field(&f.FinishedAt, rules.DateTimeLike()).Label("término"),
		rule.Field(&f.HomeScore, rules.Required(), rules.BetweenInt(0, 255)).
			Label("placar da casa").
			Invalid("Informe um número inteiro válido para o placar da casa."),
		rule.Field(&f.AwayScore, rules.Required(), rules.BetweenInt(0, 255)).
			Label("placar visitante").
			Invalid("Informe um número inteiro válido para o placar visitante."),
		rule.Field(&f.Settings, rules.Required()).Label("configurações"),
		rule.Field(&f.Roster, rules.Required()).Label("elenco"),
		rule.Field(&f.Timeline, rules.Present(), rules.MaxItems(10000)).Label("linha do tempo"),
		rule.Field(&f.Goals, rules.Present(), rules.MaxItems(500)).Label("gols"),
	)
}

type MatchSettingsInput struct {
	Minutes          int `json:"minutes"`
	Periods          int `json:"periods"`
	RestSeconds      int `json:"rest_seconds"`
	CountdownSeconds int `json:"countdown_seconds"`
	Sounds           any `json:"sounds"`
}

func (s *MatchSettingsInput) Rules() validation.Rules {
	return validation.For(s,
		rule.Field(&s.Minutes, rules.Required(), rules.BetweenInt(1, 120)).
			Label("minutos").
			Invalid("Informe um número inteiro válido para os minutos."),
		rule.Field(&s.Periods, rules.Required(), rules.BetweenInt(1, 6)).
			Label("tempos").
			Invalid("Informe um número inteiro válido para os tempos."),
		rule.Field(&s.RestSeconds, rules.Required(), rules.BetweenInt(1, 3600)).
			Label("descanso").
			Invalid("Informe um número inteiro válido para o descanso."),
		rule.Field(&s.CountdownSeconds, rules.Required(), rules.BetweenInt(0, 120)).
			Label("contagem regressiva").
			Invalid("Informe um número inteiro válido para a contagem regressiva."),
	)
}

type MatchRosterInput struct {
	Home *RosterTeamInput `json:"home"`
	Away *RosterTeamInput `json:"away"`
}

func (r *MatchRosterInput) Rules() validation.Rules {
	return validation.For(r,
		rule.Field(&r.Home, rules.Required()).Label("equipe da casa"),
		rule.Field(&r.Away, rules.Required()).Label("equipe visitante"),
	)
}

func (r *MatchRosterInput) team(side string) *RosterTeamInput {
	if r == nil {
		return nil
	}
	switch side {
	case "home":
		return r.Home
	case "away":
		return r.Away
	default:
		return nil
	}
}

type RosterTeamInput struct {
	Name    string              `json:"name"`
	Color   string              `json:"color"`
	Players []RosterPlayerInput `json:"players"`
}

func (t *RosterTeamInput) Rules() validation.Rules {
	return validation.For(t,
		rule.Field(&t.Name, rules.Required(), rules.Max(100)).Label("nome da equipe"),
		rule.Field(&t.Color, rules.Required(), rules.HexColor()).Label("cor da equipe"),
		rule.Field(&t.Players, rules.Required(), rules.MinItems(1), rules.MaxItems(100)).Label("jogadores"),
	)
}

type RosterPlayerInput struct {
	ID           int64           `json:"id"`
	Name         string          `json:"name"`
	JerseyNumber int             `json:"jersey_number"`
	Level        numeric.Decimal `json:"level"`
	PhotoURL     *string         `json:"photo_url"`
}

func (p *RosterPlayerInput) Rules() validation.Rules {
	return validation.For(p,
		rule.Field(&p.ID, rules.Required()).
			Label("jogador").
			Invalid("Informe um identificador inteiro válido para o jogador."),
		rule.Field(&p.Name, rules.Required(), rules.Max(100)).Label("nome do jogador"),
		rule.Field(&p.JerseyNumber, rules.Required()).
			Label("número da camisa").
			Invalid("Informe um número inteiro válido para a camisa."),
		rule.Field(&p.Level, rules.Required(), rules.BetweenNum(1, 5)).
			Label("nível").
			Invalid("Informe um nível numérico válido."),
		rule.Field(&p.PhotoURL, rules.Max(2048)).Label("foto"),
	)
}

type TimelineEventInput struct {
	At             string `json:"at"`
	Type           string `json:"type"`
	Period         *int   `json:"period"`
	ElapsedSeconds int    `json:"elapsed_seconds"`
	Details        any    `json:"details"`
}

func (e *TimelineEventInput) Rules() validation.Rules {
	return validation.For(e,
		rule.Field(&e.At, rules.Required(), rules.DateTimeLike()).Label("horário"),
		rule.Field(&e.Type, rules.Required(), rules.In(
			"pre_start",
			"start",
			"pause",
			"resume",
			"period_start",
			"period_end",
			"rest_start",
			"rest_end",
			"finish",
			"goal_added",
			"goal_removed",
		)).Label("tipo do evento"),
		rule.Field(&e.Period, rules.BetweenInt(1, 6)).
			Label("tempo").
			Invalid("Informe um número inteiro válido para o tempo."),
		rule.Field(&e.ElapsedSeconds, rules.Required(), rules.MinInt(0)).
			Label("tempo decorrido").
			Invalid("Informe um número inteiro válido para o tempo decorrido."),
	)
}

type GoalInput struct {
	ID               any     `json:"id"`
	Team             string  `json:"team"`
	ScorerID         int64   `json:"scorer_id"`
	ScorerName       string  `json:"scorer_name"`
	AssistID         *int64  `json:"assist_id"`
	AssistName       *string `json:"assist_name"`
	Period           int     `json:"period"`
	ElapsedSeconds   int     `json:"elapsed_seconds"`
	RemainingSeconds int     `json:"remaining_seconds"`
	RecordedAt       string  `json:"recorded_at"`
}

func (g *GoalInput) Rules() validation.Rules {
	return validation.For(g,
		rule.Field(&g.ID, rules.Required()).Label("identificador do gol"),
		rule.Field(&g.Team, rules.Required(), rules.In("home", "away")).Label("equipe"),
		rule.Field(&g.ScorerID, rules.Required()).
			Label("autor do gol").
			Invalid("Informe um identificador inteiro válido para o autor do gol."),
		rule.Field(&g.ScorerName, rules.Required(), rules.Max(100)).Label("nome do autor do gol"),
		rule.Field(&g.AssistID).
			Label("assistência").
			Invalid("Informe um identificador inteiro válido para a assistência."),
		rule.Field(&g.AssistName, rules.Max(100)).Label("nome da assistência"),
		rule.Field(&g.Period, rules.Required(), rules.BetweenInt(1, 6)).
			Label("tempo").
			Invalid("Informe um número inteiro válido para o tempo."),
		rule.Field(&g.ElapsedSeconds, rules.Required(), rules.MinInt(0)).
			Label("tempo decorrido").
			Invalid("Informe um número inteiro válido para o tempo decorrido."),
		rule.Field(&g.RemainingSeconds, rules.Required(), rules.MinInt(0)).
			Label("tempo restante").
			Invalid("Informe um número inteiro válido para o tempo restante."),
		rule.Field(&g.RecordedAt, rules.Required(), rules.DateTimeLike()).Label("data do gol"),
	)
}

type validatedMatchData struct {
	ClientUUID *uuid.UUID
	StartedAt  *time.Time
	FinishedAt *time.Time
	Settings   models.MatchSettings
	Roster     models.MatchRoster
	Timeline   []models.TimelineEvent
}

func validateMatchSemantics(r *web.Request, form StoreMatchInput) (validatedMatchData, *validation.Errors, error) {
	var errs validation.Errors
	var out validatedMatchData

	if form.ClientUUID != nil && strings.TrimSpace(*form.ClientUUID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(*form.ClientUUID))
		if err != nil {
			errs.Add("client_uuid", "O campo identificador da partida deve ser um UUID válido.")
		} else {
			out.ClientUUID = &parsed
		}
	}

	if form.StartedAt != nil && strings.TrimSpace(*form.StartedAt) != "" {
		if parsed, ok := rules.ParseFlexibleDateTime(*form.StartedAt); ok {
			out.StartedAt = &parsed
		}
	}
	if form.FinishedAt != nil && strings.TrimSpace(*form.FinishedAt) != "" {
		if parsed, ok := rules.ParseFlexibleDateTime(*form.FinishedAt); ok {
			out.FinishedAt = &parsed
		}
	}
	if out.StartedAt != nil && out.FinishedAt != nil && out.FinishedAt.Before(*out.StartedAt) {
		errs.Add("finished_at", "O campo término deve ser uma data posterior ou igual a início.")
	}

	sounds, soundErrs := parseAndValidateSounds(form.Settings.Sounds)
	for _, fe := range soundErrs {
		for _, msg := range fe.Messages {
			errs.Add(fe.Field, msg)
		}
	}

	out.Settings = models.MatchSettings{
		Minutes:          form.Settings.Minutes,
		Periods:          form.Settings.Periods,
		RestSeconds:      form.Settings.RestSeconds,
		CountdownSeconds: form.Settings.CountdownSeconds,
		Sounds:           sounds,
	}

	out.Roster = models.MatchRoster{
		Home: toRosterTeam(form.Roster.Home),
		Away: toRosterTeam(form.Roster.Away),
	}

	out.Timeline = make([]models.TimelineEvent, len(form.Timeline))
	for i, ev := range form.Timeline {
		var details map[string]any
		if m, ok := ev.Details.(map[string]any); ok {
			details = m
		}
		out.Timeline[i] = models.TimelineEvent{
			At:             ev.At,
			Type:           ev.Type,
			Period:         ev.Period,
			ElapsedSeconds: ev.ElapsedSeconds,
			Details:        details,
		}
	}

	// Duplicate roster ID check across both teams.
	totalRosterPlayers := len(form.Roster.Home.Players) + len(form.Roster.Away.Players)
	ids := make([]int64, 0, totalRosterPlayers)
	seenRosterIDs := make(map[int64]struct{}, totalRosterPlayers)
	hasDuplicateRosterID := false
	for _, p := range form.Roster.Home.Players {
		ids = append(ids, p.ID)
		if _, dup := seenRosterIDs[p.ID]; dup {
			hasDuplicateRosterID = true
		}
		seenRosterIDs[p.ID] = struct{}{}
	}
	for _, p := range form.Roster.Away.Players {
		ids = append(ids, p.ID)
		if _, dup := seenRosterIDs[p.ID]; dup {
			hasDuplicateRosterID = true
		}
		seenRosterIDs[p.ID] = struct{}{}
	}
	if hasDuplicateRosterID {
		errs.Add("roster", "Um jogador não pode estar nas duas equipes.")
	}

	// Reject any player ID owned by another tenant (even if archived).
	hasForeign, err := tenancy.HasForeignIDs[models.Player](r, ids)
	if err != nil {
		return validatedMatchData{}, nil, err
	}
	if hasForeign {
		errs.Add("roster", "O elenco contém um jogador que não pertence ao seu time.")
	}

	homeGoals := 0
	awayGoals := 0
	for i, goal := range form.Goals {
		side := form.Roster.team(goal.Team)
		hasScorer := side != nil && hasRosterPlayerID(side.Players, goal.ScorerID)
		if !hasScorer {
			errs.Add(fmt.Sprintf("goals.%d.scorer_id", i), "O autor do gol não está nessa equipe.")
		}
		if goal.AssistID != nil {
			hasAssist := side != nil && hasRosterPlayerID(side.Players, *goal.AssistID)
			if !hasAssist || *goal.AssistID == goal.ScorerID {
				errs.Add(fmt.Sprintf("goals.%d.assist_id", i), "A assistência precisa ser de outro jogador da mesma equipe.")
			}
		}
		switch goal.Team {
		case "home":
			homeGoals++
		case "away":
			awayGoals++
		}
	}

	if homeGoals != form.HomeScore || awayGoals != form.AwayScore {
		errs.Add("goals", "O placar precisa ser igual ao número de gols registrados.")
	}

	if len(errs) > 0 {
		return validatedMatchData{}, &errs, nil
	}

	return out, nil, nil
}

func hasRosterPlayerID(players []RosterPlayerInput, id int64) bool {
	for _, p := range players {
		if p.ID == id {
			return true
		}
	}
	return false
}

func toRosterTeam(in *RosterTeamInput) models.RosterTeam {
	players := make([]models.RosterPlayer, len(in.Players))
	for i, p := range in.Players {
		players[i] = models.RosterPlayer{
			ID:           p.ID,
			Name:         p.Name,
			JerseyNumber: p.JerseyNumber,
			Level:        p.Level.Float64(),
			PhotoURL:     p.PhotoURL,
		}
	}
	return models.RosterTeam{
		Name:    in.Name,
		Color:   in.Color,
		Players: players,
	}
}

func parseAndValidateSounds(raw any) (models.SoundSettings, validation.Errors) {
	var errs validation.Errors
	if raw == nil {
		return models.SoundSettings{}, errs
	}

	if arr, ok := raw.([]any); ok {
		if len(arr) == 0 {
			return models.SoundSettings{}, errs
		}
		errs.Add("settings.sounds", "O campo sons deve ser um objeto válido.")
		return models.SoundSettings{}, errs
	}

	m, ok := raw.(map[string]any)
	if !ok {
		errs.Add("settings.sounds", "O campo sons deve ser um objeto válido.")
		return models.SoundSettings{}, errs
	}

	var out models.SoundSettings
	for slotKey, slotVal := range m {
		if slotVal == nil {
			errs.Add("settings.sounds."+slotKey, "O campo som deve ser um objeto válido.")
			continue
		}
		slotMap, ok := slotVal.(map[string]any)
		if !ok {
			errs.Add("settings.sounds."+slotKey, "O campo som deve ser um objeto válido.")
			continue
		}

		pref, slotErrs := parseSoundSlot("settings.sounds."+slotKey, slotMap)
		for _, fe := range slotErrs {
			for _, msg := range fe.Messages {
				errs.Add(fe.Field, msg)
			}
		}
		if len(slotErrs) == 0 {
			switch slotKey {
			case "start":
				out.Start = pref
			case "end":
				out.End = pref
			case "rest_end":
				out.RestEnd = pref
			}
		}
	}

	return out, errs
}

func parseSoundSlot(prefix string, slot map[string]any) (*models.SoundPreference, validation.Errors) {
	var errs validation.Errors

	rawType, hasType := slot["type"]
	soundType, isStr := rawType.(string)
	if !hasType || !isStr || strings.TrimSpace(soundType) == "" {
		errs.Add(prefix+".type", "O campo tipo de som é obrigatório.")
	} else {
		switch soundType {
		case "builtin", "custom", "none":
		default:
			errs.Add(prefix+".type", "O valor selecionado para tipo de som é inválido.")
		}
	}

	var audioURL *string
	if rawURL, exists := slot["audio_url"]; exists && rawURL != nil {
		u, ok := rawURL.(string)
		if !ok {
			errs.Add(prefix+".audio_url", "O campo URL do áudio deve ser uma URL válida.")
		} else if trimmed := strings.TrimSpace(u); trimmed != "" {
			if utf8.RuneCountInString(trimmed) > 2048 {
				errs.Add(prefix+".audio_url", "O campo URL do áudio não pode ter mais de 2048 caracteres.")
			} else if !isValidHTTPURL(trimmed) {
				errs.Add(prefix+".audio_url", "O campo URL do áudio deve ser uma URL válida.")
			} else {
				audioURL = &trimmed
			}
		}
	}

	var file *string
	if rawFile, exists := slot["file"]; exists && rawFile != nil {
		f, ok := rawFile.(string)
		if !ok {
			errs.Add(prefix+".file", "O campo arquivo de som deve ser um texto válido.")
		} else if trimmed := strings.TrimSpace(f); trimmed != "" {
			if utf8.RuneCountInString(trimmed) > 255 {
				errs.Add(prefix+".file", "O campo arquivo de som não pode ter mais de 255 caracteres.")
			} else {
				file = &trimmed
			}
		}
	}

	var name *string
	if rawName, exists := slot["name"]; exists && rawName != nil {
		if n, ok := rawName.(string); ok {
			if trimmed := strings.TrimSpace(n); trimmed != "" {
				name = &trimmed
			}
		}
	}

	if len(errs) > 0 {
		return nil, errs
	}

	return &models.SoundPreference{
		Type:     soundType,
		File:     file,
		Name:     name,
		AudioURL: audioURL,
	}, errs
}

func isValidHTTPURL(raw string) bool {
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.Host == "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return scheme == "http" || scheme == "https"
}

func loadPlayerLookup(r *web.Request) (map[int64]bool, map[string]int64, error) {
	ownPlayers, err := tenancy.Query[models.Player](r, nil).
		Select("id", "name").
		OrderBy("id").
		Get(r)
	if err != nil {
		return nil, nil, err
	}

	ownLookup := make(map[int64]bool, len(ownPlayers))
	records := make([]playernames.PlayerRecord, len(ownPlayers))
	for i, p := range ownPlayers {
		ownLookup[p.ID] = true
		records[i] = playernames.PlayerRecord{ID: p.ID, Name: p.Name}
	}
	return ownLookup, playernames.UniquePlayerMap(records), nil
}

func buildGoalModels(
	matchID int64,
	goalsInput []GoalInput,
	roster models.MatchRoster,
	ownPlayerLookup map[int64]bool,
	uniquePlayersByName map[string]int64,
) ([]models.Goal, error) {
	goals := make([]models.Goal, 0, len(goalsInput))
	for _, g := range goalsInput {
		side := roster.Team(g.Team)
		rosterPlayers := make(map[int64]models.RosterPlayer)
		if side != nil {
			for _, p := range side.Players {
				rosterPlayers[p.ID] = p
			}
		}

		rawScorerID := g.ScorerID
		scorerExists := ownPlayerLookup[rawScorerID]
		rosterScorer, hasRosterScorer := rosterPlayers[rawScorerID]
		scorerName := g.ScorerName
		if !scorerExists && hasRosterScorer && strings.TrimSpace(rosterScorer.Name) != "" {
			scorerName = rosterScorer.Name
		}

		var scorerID *int64
		if scorerExists {
			idCopy := rawScorerID
			scorerID = &idCopy
		} else if relinkedID, ok := uniquePlayersByName[playernames.NormalizeName(scorerName)]; ok {
			idCopy := relinkedID
			scorerID = &idCopy
		}

		var assistName *string
		var assistID *int64
		if g.AssistID != nil {
			rawAssistID := *g.AssistID
			assistExists := ownPlayerLookup[rawAssistID]
			rosterAssist, hasRosterAssist := rosterPlayers[rawAssistID]

			if !assistExists && hasRosterAssist && strings.TrimSpace(rosterAssist.Name) != "" {
				nameCopy := rosterAssist.Name
				assistName = &nameCopy
			} else if g.AssistName != nil {
				nameCopy := *g.AssistName
				assistName = &nameCopy
			} else if hasRosterAssist {
				nameCopy := rosterAssist.Name
				assistName = &nameCopy
			}

			if assistExists {
				idCopy := rawAssistID
				assistID = &idCopy
			} else if assistName != nil {
				if relinkedID, ok := uniquePlayersByName[playernames.NormalizeName(*assistName)]; ok {
					idCopy := relinkedID
					assistID = &idCopy
				}
			}
		} else if g.AssistName != nil {
			nameCopy := *g.AssistName
			assistName = &nameCopy
			if relinkedID, ok := uniquePlayersByName[playernames.NormalizeName(nameCopy)]; ok {
				idCopy := relinkedID
				assistID = &idCopy
			}
		}

		recordedAt, ok := rules.ParseFlexibleDateTime(g.RecordedAt)
		if !ok {
			return nil, fmt.Errorf("matches: invalid recorded_at %q", g.RecordedAt)
		}

		goals = append(goals, models.Goal{
			MatchID:          matchID,
			Team:             g.Team,
			ScorerID:         scorerID,
			AssistID:         assistID,
			ScorerName:       scorerName,
			AssistName:       assistName,
			Period:           g.Period,
			ElapsedSeconds:   g.ElapsedSeconds,
			RemainingSeconds: g.RemainingSeconds,
			RecordedAt:       recordedAt,
		})
	}

	return goals, nil
}

func buildMatchPlayerModels(
	matchID int64,
	roster models.MatchRoster,
	ownPlayerLookup map[int64]bool,
	uniquePlayersByName map[string]int64,
) []models.MatchPlayer {
	reservedPlayerIDs := make(map[int64]bool)
	for _, players := range [][]models.RosterPlayer{roster.Home.Players, roster.Away.Players} {
		for _, p := range players {
			if ownPlayerLookup[p.ID] {
				reservedPlayerIDs[p.ID] = true
			}
		}
	}

	seenPlayerIDs := make(map[int64]bool)
	out := make([]models.MatchPlayer, 0, len(roster.Home.Players)+len(roster.Away.Players))

	sides := []struct {
		side    string
		players []models.RosterPlayer
	}{
		{side: "home", players: roster.Home.Players},
		{side: "away", players: roster.Away.Players},
	}

	for _, s := range sides {
		for _, p := range s.players {
			rawID := p.ID
			name := strings.TrimSpace(p.Name)
			playerExists := ownPlayerLookup[rawID]

			var playerID *int64
			if playerExists {
				if seenPlayerIDs[rawID] {
					continue
				}
				idCopy := rawID
				playerID = &idCopy
				seenPlayerIDs[rawID] = true
			} else {
				if name != "" {
					if candidateID, ok := uniquePlayersByName[playernames.NormalizeName(name)]; ok &&
						!reservedPlayerIDs[candidateID] && !seenPlayerIDs[candidateID] {
						idCopy := candidateID
						playerID = &idCopy
						seenPlayerIDs[candidateID] = true
					}
				}
			}

			playerName := name
			if playerName == "" {
				playerName = removedPlayerLabel
			}

			mp := models.NewMatchPlayer(matchID, playerName, s.side)
			mp.PlayerID = playerID
			out = append(out, mp)
		}
	}

	return out
}
