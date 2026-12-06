package championships

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// PodiumResolver resolves champion, runner-up, and third-place team IDs from championship games.
type PodiumResolver struct{}

// Resolve mirrors PodiumResolver::resolve.
func (PodiumResolver) Resolve(allGames []Game) Podium {
	var finalGame *Game
	var thirdPlaceGame *Game

	for i := range allGames {
		g := &allGames[i]
		if g.Phase == GamePhaseFinal || g.SlotKey == "FINAL" {
			finalGame = g
		} else if g.Phase == GamePhaseThirdPlace || g.SlotKey == "3RD" {
			thirdPlaceGame = g
		}
	}

	var podium Podium
	if finalGame != nil &&
		finalGame.Status == GameStatusFinished &&
		finalGame.WinnerTeamID != nil &&
		finalGame.HomeTeamID != nil &&
		finalGame.AwayTeamID != nil {
		champ := *finalGame.WinnerTeamID
		podium.ChampionTeamID = int64Ptr(champ)
		if champ == *finalGame.HomeTeamID {
			podium.RunnerUpTeamID = int64Ptr(*finalGame.AwayTeamID)
		} else {
			podium.RunnerUpTeamID = int64Ptr(*finalGame.HomeTeamID)
		}
	}

	if thirdPlaceGame != nil &&
		thirdPlaceGame.Status == GameStatusFinished &&
		thirdPlaceGame.WinnerTeamID != nil {
		podium.ThirdPlaceTeamID = int64Ptr(*thirdPlaceGame.WinnerTeamID)
	}

	return podium
}

// ComputeGameScores mirrors TournamentEngine::recomputeGameScores from active (non-deleted) events.
func ComputeGameScores(events []GameEvent) GameScoreSummary {
	var summary GameScoreSummary
	for _, ev := range events {
		if ev.Deleted {
			continue
		}
		if ev.IsOvertime || ev.PeriodMarkType == "overtime_start" {
			summary.WentToOvertime = true
		}
		switch ev.Type {
		case GameEventTypeGoal:
			switch ev.Side {
			case TeamSideHome:
				summary.HomeRegularScore++
			case TeamSideAway:
				summary.AwayRegularScore++
			}
		case GameEventTypeShootoutAttempt:
			summary.WentToShootout = true
			if ev.ShootoutScored {
				switch ev.Side {
				case TeamSideHome:
					summary.HomeShootoutScore++
				case TeamSideAway:
					summary.AwayShootoutScore++
				}
			}
		default:
			if ev.PeriodMarkType == "shootout_start" {
				summary.WentToShootout = true
			}
		}
	}
	return summary
}

// DecideWinner extracts the winner/loser decision and validation errors from TournamentEngine::finishGame.
func DecideWinner(game Game, rules Rules) (GameDecision, error) {
	if game.HomeTeamID == nil || game.AwayTeamID == nil {
		return GameDecision{}, newError(KindGameFinish, "A partida precisa ter as duas equipes definidas para ser encerrada.")
	}
	homeID := *game.HomeTeamID
	awayID := *game.AwayTeamID
	if homeID <= 0 || awayID <= 0 {
		return GameDecision{}, newError(KindInvalidInput, "ID de equipe inválido na partida.")
	}
	if homeID == awayID {
		return GameDecision{}, newError(KindSelfPairing, "Uma equipe não pode enfrentar a si mesma.")
	}
	if !game.Phase.IsValid() {
		return GameDecision{}, newError(KindInvalidInput, fmt.Sprintf("Fase de jogo inválida: %q.", game.Phase))
	}

	if game.HomeRegularScore > game.AwayRegularScore {
		return GameDecision{
			WinnerTeamID: int64Ptr(homeID),
			LoserTeamID:  int64Ptr(awayID),
		}, nil
	}
	if game.AwayRegularScore > game.HomeRegularScore {
		return GameDecision{
			WinnerTeamID: int64Ptr(awayID),
			LoserTeamID:  int64Ptr(homeID),
		}, nil
	}

	requiresWinnerOnTie := game.Phase.IsKnockout() || rules.AllowGroupOvertimeOrShootout
	if !requiresWinnerOnTie {
		return GameDecision{}, nil
	}

	if !game.WentToShootout || game.HomeShootoutScore == game.AwayShootoutScore {
		if game.Phase.IsKnockout() {
			return GameDecision{}, newError(KindGameFinish, "Jogos do mata-mata exigem um vencedor (no tempo normal, prorrogação ou disputa de shootout).")
		}
		return GameDecision{}, newError(KindGameFinish, "As regras deste campeonato não permitem empate na fase de grupos; defina o vencedor na prorrogação ou shootout.")
	}

	if game.HomeShootoutScore > game.AwayShootoutScore {
		return GameDecision{
			WinnerTeamID: int64Ptr(homeID),
			LoserTeamID:  int64Ptr(awayID),
		}, nil
	}
	return GameDecision{
		WinnerTeamID: int64Ptr(awayID),
		LoserTeamID:  int64Ptr(homeID),
	}, nil
}

// AdvanceKnockout mirrors TournamentEngine::advanceKnockoutSlot purely over bracket slots
// and runs ValidateKnockoutSlots to reject duplicate pairings or same-round team collisions.
func AdvanceKnockout(
	slots []KnockoutSlot,
	slotKey string,
	winnerTeamID int64,
	loserTeamID *int64,
) ([]KnockoutSlot, error) {
	if !IsValidSlotKey(slotKey) {
		return nil, newError(KindInvalidInput, fmt.Sprintf("slot_key inválido: %q.", slotKey))
	}
	if winnerTeamID <= 0 {
		return nil, newError(KindInvalidInput, "ID do vencedor inválido.")
	}
	if loserTeamID != nil {
		if *loserTeamID <= 0 {
			return nil, newError(KindInvalidInput, "ID do perdedor inválido.")
		}
		if *loserTeamID == winnerTeamID {
			return nil, newError(KindSelfPairing, "Vencedor e perdedor não podem ser a mesma equipe.")
		}
	}

	updated := cloneKnockoutSlots(slots)
	winnerSource := "winner:" + slotKey
	loserSource := "loser:" + slotKey

	for i := range updated {
		if updated[i].HomeSource == winnerSource {
			updated[i].HomeTeamID = int64Ptr(winnerTeamID)
		}
		if updated[i].AwaySource == winnerSource {
			updated[i].AwayTeamID = int64Ptr(winnerTeamID)
		}
		if loserTeamID != nil {
			if updated[i].HomeSource == loserSource {
				updated[i].HomeTeamID = int64Ptr(*loserTeamID)
			}
			if updated[i].AwaySource == loserSource {
				updated[i].AwayTeamID = int64Ptr(*loserTeamID)
			}
		}
	}

	if err := ValidateKnockoutSlots(updated); err != nil {
		return nil, err
	}
	return updated, nil
}

// ResolveByes advances all first-round bye winners into their downstream knockout slots.
func ResolveByes(slots []KnockoutSlot) ([]KnockoutSlot, error) {
	if err := ValidateKnockoutSlots(slots); err != nil {
		return nil, err
	}
	current := cloneKnockoutSlots(slots)
	for _, slot := range slots {
		if slot.IsBye && slot.HomeTeamID != nil {
			var err error
			current, err = AdvanceKnockout(current, slot.SlotKey, *slot.HomeTeamID, nil)
			if err != nil {
				return nil, err
			}
		}
	}
	return current, nil
}

// ValidateGames validates phase, status, team IDs (when set), self-pairing,
// and optional slot_key/group_code for every game in the slice.
func ValidateGames(games []Game) error {
	for _, g := range games {
		if !g.Phase.IsValid() {
			return newError(KindInvalidInput, fmt.Sprintf("Fase de jogo inválida: %q.", g.Phase))
		}
		if !g.Status.IsValid() {
			return newError(KindInvalidInput, fmt.Sprintf("Status de jogo inválido: %q.", g.Status))
		}
		if g.HomeTeamID != nil && *g.HomeTeamID <= 0 {
			return newError(KindInvalidInput, "ID de equipe mandante inválido no jogo.")
		}
		if g.AwayTeamID != nil && *g.AwayTeamID <= 0 {
			return newError(KindInvalidInput, "ID de equipe visitante inválido no jogo.")
		}
		if g.WinnerTeamID != nil && *g.WinnerTeamID <= 0 {
			return newError(KindInvalidInput, "ID de equipe vencedora inválido no jogo.")
		}
		if g.HomeTeamID != nil && g.AwayTeamID != nil && *g.HomeTeamID == *g.AwayTeamID {
			return newError(KindSelfPairing, "Uma equipe não pode enfrentar a si mesma.")
		}
		if g.SlotKey != "" && !IsValidSlotKey(g.SlotKey) {
			return newError(KindInvalidInput, fmt.Sprintf("slot_key inválido: %q.", g.SlotKey))
		}
		if g.GroupCode != "" && !IsValidGroupCode(g.GroupCode) {
			return newError(KindInvalidInput, fmt.Sprintf("Código de grupo inválido no jogo: %q.", g.GroupCode))
		}
	}
	return nil
}

// IsChampionshipComplete mirrors TournamentEngine::checkAndCompleteChampionshipIfDone.
func IsChampionshipComplete(rules Rules, games []Game) (bool, error) {
	if err := ValidateGames(games); err != nil {
		return false, err
	}
	knockoutGames := make([]Game, 0, len(games))
	for _, g := range games {
		if g.Phase != GamePhaseGroup {
			knockoutGames = append(knockoutGames, g)
		}
	}
	if len(knockoutGames) == 0 {
		return false, nil
	}

	var finalGame *Game
	var thirdGame *Game
	for i := range knockoutGames {
		g := &knockoutGames[i]
		if g.Phase == GamePhaseFinal || g.SlotKey == "FINAL" {
			finalGame = g
		}
		if g.Phase == GamePhaseThirdPlace || g.SlotKey == "3RD" {
			thirdGame = g
		}
	}

	if finalGame == nil || finalGame.Status != GameStatusFinished {
		return false, nil
	}
	if rules.HasThirdPlaceMatch && thirdGame != nil && thirdGame.Status != GameStatusFinished {
		return false, nil
	}
	for _, g := range knockoutGames {
		if g.Status != GameStatusFinished {
			return false, nil
		}
	}
	return true, nil
}

// PlanReopenGame extracts the pure dependency checks and slot-clearing plan from TournamentEngine::reopenGame.
func PlanReopenGame(
	target Game,
	allGames []Game,
	state ReopenState,
	reason string,
	resetBracket bool,
) (ReopenPlan, error) {
	if err := ValidateGames([]Game{target}); err != nil {
		return ReopenPlan{}, err
	}
	if err := ValidateGames(allGames); err != nil {
		return ReopenPlan{}, err
	}
	if strings.TrimSpace(reason) == "" {
		return ReopenPlan{}, newError(KindGameReopen, "O motivo é obrigatório para reabrir uma partida.")
	}
	if target.IsBye {
		return ReopenPlan{}, newError(KindGameReopen, "Slots de avanço automático (bye) não podem ser reabertos.")
	}
	if target.Status != GameStatusFinished {
		return ReopenPlan{}, newError(KindGameReopen, "Apenas partidas já encerradas podem ser reabertas.")
	}

	if target.Phase == GamePhaseGroup {
		hasKnockoutGames := false
		knockoutStarted := state.KnockoutHasEvents
		for _, g := range allGames {
			if g.Phase == GamePhaseGroup {
				continue
			}
			hasKnockoutGames = true
			if !g.IsBye && g.Status != GameStatusScheduled {
				knockoutStarted = true
			}
		}

		if knockoutStarted {
			return ReopenPlan{}, newError(KindGameReopen, "Não é possível reabrir um jogo da fase de grupos pois o mata-mata já foi iniciado.")
		}

		bracketExists := hasKnockoutGames || state.BracketGenerated || state.Status == ChampionshipStatusKnockoutStage
		if bracketExists {
			if !resetBracket {
				return ReopenPlan{}, newError(KindGameReopen, "A chave do mata-mata já foi gerada. Confirme o reinício da chave para reabrir este jogo.")
			}
			return ReopenPlan{
				ShouldResetBracket:    true,
				NewChampionshipStatus: ChampionshipStatusGroupStage,
				ClearCompletedAt:      true,
			}, nil
		}

		return ReopenPlan{
			NewChampionshipStatus: state.Status,
		}, nil
	}

	winnerSource := "winner:" + target.SlotKey
	loserSource := "loser:" + target.SlotKey
	dependentClears := make([]DependentSlotClear, 0)
	dependentStarted := state.DependentHasEvents

	for _, g := range allGames {
		clearHome := g.HomeSource == winnerSource || g.HomeSource == loserSource
		clearAway := g.AwaySource == winnerSource || g.AwaySource == loserSource
		if !clearHome && !clearAway {
			continue
		}
		if g.Status != GameStatusScheduled {
			dependentStarted = true
		}
		dependentClears = append(dependentClears, DependentSlotClear{
			SlotKey:   g.SlotKey,
			ClearHome: clearHome,
			ClearAway: clearAway,
		})
	}

	if dependentStarted {
		return ReopenPlan{}, newError(KindGameReopen, "Não é possível reabrir esta partida pois a fase seguinte já foi iniciada.")
	}

	newStatus := state.Status
	clearCompletedAt := false
	if state.Status == ChampionshipStatusCompleted {
		newStatus = ChampionshipStatusKnockoutStage
		clearCompletedAt = true
	}

	return ReopenPlan{
		DependentClears:       dependentClears,
		NewChampionshipStatus: newStatus,
		ClearCompletedAt:      clearCompletedAt,
	}, nil
}

// BuildSummary mirrors TournamentEngine::summary purely over in-memory slices.
func BuildSummary(
	rules Rules,
	teams []Team,
	players []Player,
	games []Game,
	events []GameEvent,
	manualResolutions ManualTieResolutions,
) (Summary, error) {
	if err := ValidateGames(games); err != nil {
		return Summary{}, err
	}
	standingsByGroup, standingsOrder, err := StandingsCalculator{}.Calculate(rules, teams, games, manualResolutions)
	if err != nil {
		return Summary{}, err
	}

	teamMap := make(map[int64]Team, len(teams))
	for _, t := range teams {
		teamMap[t.ID] = t
	}

	totalGames := 0
	finishedGames := 0
	gamesPlayedByTeam := make(map[int64]int)
	finishedGameIDs := make(map[int64]struct{})

	for _, g := range games {
		if g.IsBye {
			continue
		}
		totalGames++
		if g.Status == GameStatusFinished {
			finishedGames++
			if g.ID > 0 {
				finishedGameIDs[g.ID] = struct{}{}
			}
			if g.HomeTeamID != nil {
				gamesPlayedByTeam[*g.HomeTeamID]++
			}
			if g.AwayTeamID != nil {
				gamesPlayedByTeam[*g.AwayTeamID]++
			}
		}
	}

	totalGoals := 0
	goalsByPlayer := make(map[int64]int)
	assistsByPlayer := make(map[int64]int)

	for _, ev := range events {
		if ev.Deleted || ev.Type != GameEventTypeGoal {
			continue
		}
		if len(finishedGameIDs) > 0 && ev.GameID > 0 {
			if _, ok := finishedGameIDs[ev.GameID]; !ok {
				continue
			}
		} else if finishedGames == 0 {
			continue
		}

		totalGoals++
		if ev.PrimaryPlayerID != nil {
			goalsByPlayer[*ev.PrimaryPlayerID]++
		}
		if ev.FirstAssistPlayerID != nil {
			assistsByPlayer[*ev.FirstAssistPlayerID]++
		}
		if ev.SecondAssistPlayerID != nil {
			assistsByPlayer[*ev.SecondAssistPlayerID]++
		}
	}

	sortedPlayers := slices.Clone(players)
	slices.SortStableFunc(sortedPlayers, func(a, b Player) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})

	leaderRows := make([]PlayerLeaderRow, 0, len(sortedPlayers))
	for _, player := range sortedPlayers {
		goals := goalsByPlayer[player.ID]
		assists := assistsByPlayer[player.ID]
		points := goals + assists
		if points == 0 {
			continue
		}
		team := teamMap[player.TeamID]
		leaderRows = append(leaderRows, PlayerLeaderRow{
			PlayerID:     player.ID,
			PlayerName:   player.Name,
			JerseyNumber: player.JerseyNumber,
			TeamID:       player.TeamID,
			TeamName:     team.Name,
			TeamLogoURL:  team.LogoURL,
			Goals:        goals,
			Assists:      assists,
			Points:       points,
			GamesPlayed:  gamesPlayedByTeam[player.TeamID],
		})
	}

	topScorers := make([]PlayerLeaderRow, 0, len(leaderRows))
	for _, row := range leaderRows {
		if row.Goals > 0 {
			topScorers = append(topScorers, row)
		}
	}
	slices.SortStableFunc(topScorers, func(a, b PlayerLeaderRow) int {
		if c := cmp.Compare(b.Goals, a.Goals); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Assists, a.Assists); c != 0 {
			return c
		}
		if c := cmp.Compare(a.GamesPlayed, b.GamesPlayed); c != 0 {
			return c
		}
		return strings.Compare(a.PlayerName, b.PlayerName)
	})

	topAssists := make([]PlayerLeaderRow, 0, len(leaderRows))
	for _, row := range leaderRows {
		if row.Assists > 0 {
			topAssists = append(topAssists, row)
		}
	}
	slices.SortStableFunc(topAssists, func(a, b PlayerLeaderRow) int {
		if c := cmp.Compare(b.Assists, a.Assists); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Goals, a.Goals); c != 0 {
			return c
		}
		if c := cmp.Compare(a.GamesPlayed, b.GamesPlayed); c != 0 {
			return c
		}
		return strings.Compare(a.PlayerName, b.PlayerName)
	})

	topPointLeaders := slices.Clone(leaderRows)
	slices.SortStableFunc(topPointLeaders, func(a, b PlayerLeaderRow) int {
		if c := cmp.Compare(b.Points, a.Points); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Goals, a.Goals); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Assists, a.Assists); c != 0 {
			return c
		}
		if c := cmp.Compare(a.GamesPlayed, b.GamesPlayed); c != 0 {
			return c
		}
		return strings.Compare(a.PlayerName, b.PlayerName)
	})

	podium := PodiumResolver{}.Resolve(games)

	return Summary{
		StandingsByGroup: standingsByGroup,
		StandingsOrder:   standingsOrder,
		Podium:           podium,
		TotalGames:       totalGames,
		FinishedGames:    finishedGames,
		TotalGoals:       totalGoals,
		TopScorers:       topScorers,
		TopAssists:       topAssists,
		TopPointLeaders:  topPointLeaders,
	}, nil
}

func cloneKnockoutSlots(slots []KnockoutSlot) []KnockoutSlot {
	out := make([]KnockoutSlot, len(slots))
	for i, s := range slots {
		out[i] = s
		if s.HomeTeamID != nil {
			out[i].HomeTeamID = int64Ptr(*s.HomeTeamID)
		}
		if s.AwayTeamID != nil {
			out[i].AwayTeamID = int64Ptr(*s.AwayTeamID)
		}
	}
	return out
}
