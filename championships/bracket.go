package championships

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// BracketPlanner builds single-elimination knockout brackets from group standings.
type BracketPlanner struct{}

type seededEntry struct {
	row    StandingRow
	source string
	tier   int
}

type firstRoundPair struct {
	home *seededEntry
	away *seededEntry
}

type plannedFirstRound struct {
	homeSource string
	awaySource string
	homeTeamID *int64
	awayTeamID *int64
	isBye      bool
}

// BuildKnockoutSlots mirrors BracketPlanner::buildKnockoutSlots and enforces
// ValidateKnockoutSlots on the generated bracket.
func (p BracketPlanner) BuildKnockoutSlots(
	rules Rules,
	standingsByGroup map[string]GroupStandings,
) ([]KnockoutSlot, error) {
	expectedQualifiers := rules.TotalQualifiers()
	if expectedQualifiers < 2 || expectedQualifiers > 16 {
		return nil, newError(KindBracket, "O mata-mata exige entre 2 e 16 equipes classificadas.")
	}
	if rules.GroupsCount < 1 || rules.GroupsCount > MaxGroups || rules.QualifiersPerGroup < 1 || rules.ExtraBestQualifiers < 0 {
		return nil, newError(KindInvalidRules, "Regras de classificação inválidas para o mata-mata.")
	}
	if len(standingsByGroup) == 0 {
		return nil, newError(KindBracket, "Não há grupos disponíveis para gerar a chave do mata-mata.")
	}

	groupCodes := make([]string, 0, len(standingsByGroup))
	for code := range standingsByGroup {
		if !IsValidGroupCode(code) {
			return nil, newError(KindInvalidInput, fmt.Sprintf("Código de grupo inválido: %q.", code))
		}
		groupCodes = append(groupCodes, code)
	}
	slices.Sort(groupCodes)

	if err := validateStandingsIdentity(groupCodes, standingsByGroup); err != nil {
		return nil, err
	}

	directByGroupAndPos := make(map[string]map[int]StandingRow, len(groupCodes))
	directRows := make([]StandingRow, 0)
	extraRows := make([]StandingRow, 0)

	for _, groupCode := range groupCodes {
		groupStandings := standingsByGroup[groupCode]
		qualifiedSet := make(map[int64]struct{})

		for _, row := range groupStandings.Rows {
			if !row.Qualifies {
				continue
			}
			qualifiedSet[row.TeamID] = struct{}{}
			if row.Position <= rules.QualifiersPerGroup {
				if directByGroupAndPos[groupCode] == nil {
					directByGroupAndPos[groupCode] = make(map[int]StandingRow)
				}
				directByGroupAndPos[groupCode][row.Position] = row
				directRows = append(directRows, row)
			} else {
				extraRows = append(extraRows, row)
			}
		}

		for _, tieGroup := range groupStandings.UnresolvedTieGroups {
			for _, id := range tieGroup {
				if _, ok := qualifiedSet[id]; ok {
					return nil, newError(KindBracket, fmt.Sprintf("Há um empate técnico pendente de definição manual no grupo %s.", groupCode))
				}
			}
		}
	}

	totalQualifiedCount := len(directRows) + len(extraRows)
	if totalQualifiedCount < 2 || totalQualifiedCount > 16 {
		return nil, newError(KindBracket, "O mata-mata exige entre 2 e 16 equipes classificadas.")
	}
	if totalQualifiedCount != expectedQualifiers {
		return nil, newError(KindBracket, "O número de equipes classificadas nos grupos não corresponde às regras do campeonato.")
	}

	bracketSize := 16
	switch {
	case totalQualifiedCount <= 2:
		bracketSize = 2
	case totalQualifiedCount <= 4:
		bracketSize = 4
	case totalQualifiedCount <= 8:
		bracketSize = 8
	}

	firstRoundPairings := planFirstRoundPairings(rules, bracketSize, groupCodes, directByGroupAndPos, directRows, extraRows)

	return assembleBracket(rules, bracketSize, firstRoundPairings)
}

// assembleBracket expands the first-round pairings into the full single-elimination tree and
// runs ValidateKnockoutSlots as the last line of defense.
func assembleBracket(rules Rules, bracketSize int, firstRoundPairings []plannedFirstRound) ([]KnockoutSlot, error) {
	phases := phasesForBracketSize(bracketSize)
	firstPhase := phases[0]

	allSlots := make([]KnockoutSlot, 0, bracketSize)
	previousRoundSlots := make([]string, 0, len(firstRoundPairings))

	for idx, pair := range firstRoundPairings {
		position := idx + 1
		slotKey := slotKeyFor(firstPhase, position)
		allSlots = append(allSlots, KnockoutSlot{
			Phase:           firstPhase,
			RoundNumber:     1,
			SlotKey:         slotKey,
			BracketPosition: position,
			HomeSource:      pair.homeSource,
			AwaySource:      pair.awaySource,
			HomeTeamID:      pair.homeTeamID,
			AwayTeamID:      pair.awayTeamID,
			IsBye:           pair.isBye,
		})
		previousRoundSlots = append(previousRoundSlots, slotKey)
	}

	roundCount := len(phases)
	for roundIndex := 1; roundIndex < roundCount; roundIndex++ {
		phase := phases[roundIndex]
		roundNumber := roundIndex + 1

		if phase == GamePhaseFinal {
			sf1Key := previousRoundSlots[0]
			sf2Key := previousRoundSlots[1]

			if rules.HasThirdPlaceMatch {
				allSlots = append(allSlots, KnockoutSlot{
					Phase:           GamePhaseThirdPlace,
					RoundNumber:     roundNumber,
					SlotKey:         "3RD",
					BracketPosition: 1,
					HomeSource:      "loser:" + sf1Key,
					AwaySource:      "loser:" + sf2Key,
					HomeTeamID:      nil,
					AwayTeamID:      nil,
					IsBye:           false,
				})
			}

			finalPos := 1
			if rules.HasThirdPlaceMatch {
				finalPos = 2
			}
			allSlots = append(allSlots, KnockoutSlot{
				Phase:           GamePhaseFinal,
				RoundNumber:     roundNumber,
				SlotKey:         "FINAL",
				BracketPosition: finalPos,
				HomeSource:      "winner:" + sf1Key,
				AwaySource:      "winner:" + sf2Key,
				HomeTeamID:      nil,
				AwayTeamID:      nil,
				IsBye:           false,
			})
			break
		}

		nextRoundSlots := make([]string, 0, len(previousRoundSlots)/2)
		matchesInRound := len(previousRoundSlots) / 2
		for i := 1; i <= matchesInRound; i++ {
			prevHomeKey := previousRoundSlots[(2*i)-2]
			prevAwayKey := previousRoundSlots[(2*i)-1]
			slotKey := slotKeyFor(phase, i)

			allSlots = append(allSlots, KnockoutSlot{
				Phase:           phase,
				RoundNumber:     roundNumber,
				SlotKey:         slotKey,
				BracketPosition: i,
				HomeSource:      "winner:" + prevHomeKey,
				AwaySource:      "winner:" + prevAwayKey,
				HomeTeamID:      nil,
				AwayTeamID:      nil,
				IsBye:           false,
			})
			nextRoundSlots = append(nextRoundSlots, slotKey)
		}
		previousRoundSlots = nextRoundSlots
	}

	if err := ValidateKnockoutSlots(allSlots); err != nil {
		return nil, err
	}
	return allSlots, nil
}

// ValidateKnockoutSlots guards knockout bracket integrity against duplicate slot keys,
// self-pairings, duplicate pairings within a phase, and a team appearing twice in a round.
func ValidateKnockoutSlots(slots []KnockoutSlot) error {
	type phasePairKey struct {
		phase GamePhase
		low   int64
		high  int64
	}
	type roundTeamKey struct {
		round  int
		teamID int64
	}

	seenSlotKeys := make(map[string]struct{}, len(slots))
	seenPhasePairs := make(map[phasePairKey]struct{}, len(slots))
	seenRoundTeams := make(map[roundTeamKey]struct{}, len(slots)*2)

	for _, slot := range slots {
		if !IsValidSlotKey(slot.SlotKey) {
			return newError(KindInvalidInput, fmt.Sprintf("slot_key inválido: %q.", slot.SlotKey))
		}
		if _, dup := seenSlotKeys[slot.SlotKey]; dup {
			return newError(KindDuplicateSlotKey, fmt.Sprintf("Slot duplicado no mata-mata: %s.", slot.SlotKey))
		}
		seenSlotKeys[slot.SlotKey] = struct{}{}

		if slot.HomeTeamID != nil && *slot.HomeTeamID <= 0 {
			return newError(KindInvalidInput, fmt.Sprintf("ID de equipe mandante inválido no slot %s.", slot.SlotKey))
		}
		if slot.AwayTeamID != nil && *slot.AwayTeamID <= 0 {
			return newError(KindInvalidInput, fmt.Sprintf("ID de equipe visitante inválido no slot %s.", slot.SlotKey))
		}

		if slot.HomeTeamID != nil && slot.AwayTeamID != nil {
			h := *slot.HomeTeamID
			a := *slot.AwayTeamID
			if h == a {
				return newError(KindSelfPairing, fmt.Sprintf("A equipe #%d não pode enfrentar a si mesma no slot %s.", h, slot.SlotKey))
			}
			low, high := h, a
			if low > high {
				low, high = high, low
			}
			pk := phasePairKey{phase: slot.Phase, low: low, high: high}
			if _, dup := seenPhasePairs[pk]; dup {
				return newError(KindDuplicateKnockoutPairing, fmt.Sprintf("Confronto repetido na fase %s entre as equipes #%d e #%d.", slot.Phase, low, high))
			}
			seenPhasePairs[pk] = struct{}{}
		}

		if slot.HomeTeamID != nil {
			rk := roundTeamKey{round: slot.RoundNumber, teamID: *slot.HomeTeamID}
			if _, dup := seenRoundTeams[rk]; dup {
				return newError(KindTeamTwiceInRound, fmt.Sprintf("A equipe #%d aparece em mais de um confronto na rodada %d.", *slot.HomeTeamID, slot.RoundNumber))
			}
			seenRoundTeams[rk] = struct{}{}
		}
		if slot.AwayTeamID != nil {
			rk := roundTeamKey{round: slot.RoundNumber, teamID: *slot.AwayTeamID}
			if _, dup := seenRoundTeams[rk]; dup {
				return newError(KindTeamTwiceInRound, fmt.Sprintf("A equipe #%d aparece em mais de um confronto na rodada %d.", *slot.AwayTeamID, slot.RoundNumber))
			}
			seenRoundTeams[rk] = struct{}{}
		}
	}

	return nil
}

// ValidateBracketPreconditions extracts the pure preconditions of TournamentEngine::generateBracket.
func ValidateBracketPreconditions(
	status ChampionshipStatus,
	rules Rules,
	standings map[string]GroupStandings,
	existingKnockout []Game,
	knockoutHasEvents bool,
) error {
	if err := ValidateGames(existingKnockout); err != nil {
		return err
	}
	if status == ChampionshipStatusDraft {
		return newError(KindBracket, "Realize o sorteio dos grupos e conclua a fase de grupos antes de gerar o mata-mata.")
	}

	if knockoutHasEvents {
		return newError(KindBracket, "A chave do mata-mata já possui partidas iniciadas e não pode ser gerada novamente.")
	}
	for _, koGame := range existingKnockout {
		if !koGame.IsBye && koGame.Status != GameStatusScheduled {
			return newError(KindBracket, "A chave do mata-mata já possui partidas iniciadas e não pode ser gerada novamente.")
		}
	}

	if len(standings) == 0 {
		return newError(KindBracket, "Não há grupos disponíveis para gerar a chave do mata-mata.")
	}

	groupCodes := make([]string, 0, len(standings))
	for code := range standings {
		if !IsValidGroupCode(code) {
			return newError(KindInvalidInput, fmt.Sprintf("Código de grupo inválido: %q.", code))
		}
		groupCodes = append(groupCodes, code)
	}
	slices.Sort(groupCodes)

	if err := validateStandingsIdentity(groupCodes, standings); err != nil {
		return err
	}

	for _, groupCode := range groupCodes {
		gs := standings[groupCode]
		if !gs.AllGamesFinished {
			return newError(KindBracket, fmt.Sprintf("Todas as partidas da fase de grupos devem estar encerradas antes de gerar o mata-mata (grupo %s pendente).", groupCode))
		}
	}

	if rules.ExtraBestQualifiers > 0 {
		extraTier := rules.QualifiersPerGroup + 1
		for _, groupCode := range groupCodes {
			gs := standings[groupCode]
			extraCandidateSet := make(map[int64]struct{})
			for _, row := range gs.Rows {
				if row.Position == extraTier {
					extraCandidateSet[row.TeamID] = struct{}{}
				}
			}
			for _, tieGroup := range gs.UnresolvedTieGroups {
				for _, id := range tieGroup {
					if _, ok := extraCandidateSet[id]; ok {
						return newError(KindBracket, fmt.Sprintf("Há um empate técnico pendente de definição manual no grupo %s.", groupCode))
					}
				}
			}
		}
	}

	return nil
}

func planFirstRoundPairings(
	rules Rules,
	bracketSize int,
	groupCodes []string,
	directByGroupAndPos map[string]map[int]StandingRow,
	directRows []StandingRow,
	extraRows []StandingRow,
) []plannedFirstRound {
	if rules.ExtraBestQualifiers == 0 && len(groupCodes) == rules.GroupsCount {
		if rules.GroupsCount == 2 && rules.QualifiersPerGroup == 2 && bracketSize == 4 {
			gA, gB := groupCodes[0], groupCodes[1]
			rA1, ok1 := directByGroupAndPos[gA][1]
			rA2, ok2 := directByGroupAndPos[gA][2]
			rB1, ok3 := directByGroupAndPos[gB][1]
			rB2, ok4 := directByGroupAndPos[gB][2]
			if ok1 && ok2 && ok3 && ok4 {
				return []plannedFirstRound{
					makeDirectPair(rA1, rB2),
					makeDirectPair(rB1, rA2),
				}
			}
		}

		if rules.GroupsCount == 2 && rules.QualifiersPerGroup == 4 && bracketSize == 8 {
			gA, gB := groupCodes[0], groupCodes[1]
			rA1, ok1 := directByGroupAndPos[gA][1]
			rA2, ok2 := directByGroupAndPos[gA][2]
			rA3, ok3 := directByGroupAndPos[gA][3]
			rA4, ok4 := directByGroupAndPos[gA][4]
			rB1, ok5 := directByGroupAndPos[gB][1]
			rB2, ok6 := directByGroupAndPos[gB][2]
			rB3, ok7 := directByGroupAndPos[gB][3]
			rB4, ok8 := directByGroupAndPos[gB][4]
			if ok1 && ok2 && ok3 && ok4 && ok5 && ok6 && ok7 && ok8 {
				return []plannedFirstRound{
					makeDirectPair(rA1, rB4),
					makeDirectPair(rB2, rA3),
					makeDirectPair(rB1, rA4),
					makeDirectPair(rA2, rB3),
				}
			}
		}

		if rules.GroupsCount == 4 && rules.QualifiersPerGroup == 2 && bracketSize == 8 {
			gA, gB, gC, gD := groupCodes[0], groupCodes[1], groupCodes[2], groupCodes[3]
			rA1, ok1 := directByGroupAndPos[gA][1]
			rA2, ok2 := directByGroupAndPos[gA][2]
			rB1, ok3 := directByGroupAndPos[gB][1]
			rB2, ok4 := directByGroupAndPos[gB][2]
			rC1, ok5 := directByGroupAndPos[gC][1]
			rC2, ok6 := directByGroupAndPos[gC][2]
			rD1, ok7 := directByGroupAndPos[gD][1]
			rD2, ok8 := directByGroupAndPos[gD][2]
			if ok1 && ok2 && ok3 && ok4 && ok5 && ok6 && ok7 && ok8 {
				return []plannedFirstRound{
					makeDirectPair(rA1, rB2),
					makeDirectPair(rC1, rD2),
					makeDirectPair(rB1, rA2),
					makeDirectPair(rD1, rC2),
				}
			}
		}
	}

	seeds := make([]seededEntry, 0, len(directRows)+len(extraRows))
	for pos := 1; pos <= rules.QualifiersPerGroup; pos++ {
		tierRows := make([]StandingRow, 0)
		for _, row := range directRows {
			if row.Position == pos {
				tierRows = append(tierRows, row)
			}
		}
		sortRowsByCampaign(tierRows)
		for _, row := range tierRows {
			seeds = append(seeds, seededEntry{
				row:    row,
				source: fmt.Sprintf("group:%s:%d", row.GroupCode, row.Position),
				tier:   pos,
			})
		}
	}

	if len(extraRows) > 0 {
		sortedExtras := slices.Clone(extraRows)
		sortRowsByCampaign(sortedExtras)
		for idx, row := range sortedExtras {
			rank := idx + 1
			seeds = append(seeds, seededEntry{
				row:    row,
				source: fmt.Sprintf("best:%d", rank),
				tier:   rules.QualifiersPerGroup + 1,
			})
		}
	}

	matchesCount := bracketSize / 2
	pairs := make([]firstRoundPair, 0, matchesCount)
	for seedNumber := 1; seedNumber <= matchesCount; seedNumber++ {
		homeSeed := seeds[seedNumber-1]
		opponentSeedNumber := bracketSize + 1 - seedNumber
		var awaySeed *seededEntry
		if opponentSeedNumber <= len(seeds) {
			s := seeds[opponentSeedNumber-1]
			awaySeed = &s
		}
		pairs = append(pairs, firstRoundPair{
			home: &homeSeed,
			away: awaySeed,
		})
	}

	if len(groupCodes) > 1 {
		pairs = avoidSameGroupClashes(pairs)
	}

	result := make([]plannedFirstRound, 0, len(pairs))
	for _, pair := range pairs {
		if pair.away == nil {
			result = append(result, plannedFirstRound{
				homeSource: pair.home.source,
				awaySource: "bye",
				homeTeamID: int64Ptr(pair.home.row.TeamID),
				awayTeamID: nil,
				isBye:      true,
			})
		} else {
			result = append(result, plannedFirstRound{
				homeSource: pair.home.source,
				awaySource: pair.away.source,
				homeTeamID: int64Ptr(pair.home.row.TeamID),
				awayTeamID: int64Ptr(pair.away.row.TeamID),
				isBye:      false,
			})
		}
	}
	return result
}

func makeDirectPair(home, away StandingRow) plannedFirstRound {
	return plannedFirstRound{
		homeSource: fmt.Sprintf("group:%s:%d", home.GroupCode, home.Position),
		awaySource: fmt.Sprintf("group:%s:%d", away.GroupCode, away.Position),
		homeTeamID: int64Ptr(home.TeamID),
		awayTeamID: int64Ptr(away.TeamID),
		isBye:      false,
	}
}

func sortRowsByCampaign(rows []StandingRow) {
	slices.SortStableFunc(rows, func(a, b StandingRow) int {
		if c := cmp.Compare(b.Points, a.Points); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Wins, a.Wins); c != 0 {
			return c
		}
		if c := cmp.Compare(b.GoalDifference, a.GoalDifference); c != 0 {
			return c
		}
		if c := cmp.Compare(b.GoalsFor, a.GoalsFor); c != 0 {
			return c
		}
		if c := cmp.Compare(a.GoalsAgainst, b.GoalsAgainst); c != 0 {
			return c
		}
		return strings.Compare(a.GroupCode, b.GroupCode)
	})
}

func avoidSameGroupClashes(pairs []firstRoundPair) []firstRoundPair {
	count := len(pairs)
	for i := 0; i < count; i++ {
		awayI := pairs[i].away
		if awayI == nil {
			continue
		}
		homeGroupI := pairs[i].home.row.GroupCode
		if homeGroupI != awayI.row.GroupCode {
			continue
		}

		swapped := false
		for _, sameTierOnly := range []bool{true, false} {
			for j := 0; j < count; j++ {
				if i == j {
					continue
				}
				awayJ := pairs[j].away
				if awayJ == nil {
					continue
				}
				if sameTierOnly && awayJ.tier != awayI.tier {
					continue
				}
				homeGroupJ := pairs[j].home.row.GroupCode
				if homeGroupI != awayJ.row.GroupCode && homeGroupJ != awayI.row.GroupCode {
					pairs[i].away = awayJ
					pairs[j].away = awayI
					swapped = true
					break
				}
			}
			if swapped {
				break
			}
		}
	}
	return pairs
}

func phasesForBracketSize(bracketSize int) []GamePhase {
	switch bracketSize {
	case 16:
		return []GamePhase{GamePhaseRoundOf16, GamePhaseQuarterFinal, GamePhaseSemiFinal, GamePhaseFinal}
	case 8:
		return []GamePhase{GamePhaseQuarterFinal, GamePhaseSemiFinal, GamePhaseFinal}
	case 4:
		return []GamePhase{GamePhaseSemiFinal, GamePhaseFinal}
	default:
		return []GamePhase{GamePhaseFinal}
	}
}

func slotKeyFor(phase GamePhase, position int) string {
	switch phase {
	case GamePhaseRoundOf16:
		return fmt.Sprintf("R16-%d", position)
	case GamePhaseQuarterFinal:
		return fmt.Sprintf("QF%d", position)
	case GamePhaseSemiFinal:
		return fmt.Sprintf("SF%d", position)
	case GamePhaseThirdPlace:
		return "3RD"
	case GamePhaseFinal:
		return "FINAL"
	default:
		return fmt.Sprintf("G-%d", position)
	}
}

// validateStandingsIdentity rejects standings that put the same team in two groups,
// repeat a team or position inside a group, have non-positive IDs/positions, or
// disagree on GroupCode with the map key.
func validateStandingsIdentity(groupCodes []string, standingsByGroup map[string]GroupStandings) error {
	teamGroup := make(map[int64]string)
	for _, code := range groupCodes {
		gs := standingsByGroup[code]
		if gs.GroupCode != "" && gs.GroupCode != code {
			return newError(KindInvalidInput, fmt.Sprintf("Código de grupo (%q) diverge da chave %s.", gs.GroupCode, code))
		}
		positions := make(map[int]struct{}, len(gs.Rows))
		for _, row := range gs.Rows {
			if row.TeamID <= 0 {
				return newError(KindInvalidInput, "ID de equipe inválido na classificação.")
			}
			if row.GroupCode != code {
				return newError(KindInvalidInput, fmt.Sprintf("Código de grupo da linha (%q) diverge do grupo %s.", row.GroupCode, code))
			}
			if other, dup := teamGroup[row.TeamID]; dup {
				if other == code {
					return newError(KindInvalidInput, fmt.Sprintf("A equipe #%d aparece mais de uma vez na classificação do grupo %s.", row.TeamID, code))
				}
				return newError(KindInvalidInput, fmt.Sprintf("A equipe #%d aparece na classificação dos grupos %s e %s.", row.TeamID, other, code))
			}
			teamGroup[row.TeamID] = code
			if row.Position < 1 {
				return newError(KindInvalidInput, fmt.Sprintf("Posição inválida na classificação do grupo %s.", code))
			}
			if _, dup := positions[row.Position]; dup {
				return newError(KindInvalidInput, fmt.Sprintf("Posição %d repetida na classificação do grupo %s.", row.Position, code))
			}
			positions[row.Position] = struct{}{}
		}
	}
	return nil
}
