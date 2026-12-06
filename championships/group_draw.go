package championships

import (
	crand "crypto/rand"
	"fmt"
	"io"
	"math"
	"math/big"
	"slices"
	"strings"
)

var cryptoRandReader io.Reader = crand.Reader

// GroupDrawPlanner implements pure group-draw validation, seeded snake-draft draw,
// and Berger round-robin fixture generation.
type GroupDrawPlanner struct{}

// ValidateExplicitGroups mirrors GroupDrawPlanner::validateExplicitGroups.
func (p GroupDrawPlanner) ValidateExplicitGroups(
	teams []Team,
	explicitGroups map[string][]int64,
	rules Rules,
) (map[string][]Team, []string, error) {
	if err := validateTeamsUniquePositive(teams); err != nil {
		return nil, nil, err
	}
	if rules.GroupsCount < 1 || rules.GroupsCount > MaxGroups {
		return nil, nil, newError(KindInvalidRules, "O número de grupos deve estar entre 1 e 8.")
	}
	if len(explicitGroups) != rules.GroupsCount {
		return nil, nil, newError(KindGroupDraw, fmt.Sprintf("O sorteio exige exatamente %d grupo(s).", rules.GroupsCount))
	}

	teamByID := make(map[int64]Team, len(teams))
	for _, team := range teams {
		teamByID[team.ID] = team
	}

	rawKeys := make([]string, 0, len(explicitGroups))
	for k := range explicitGroups {
		rawKeys = append(rawKeys, k)
	}
	slices.Sort(rawKeys)

	seenIDs := make(map[int64]struct{}, len(teams))
	result := make(map[string][]Team, len(explicitGroups))
	order := make([]string, 0, len(explicitGroups))

	for _, rawCode := range rawKeys {
		normalizedCode := strings.TrimSpace(rawCode)
		if normalizedCode == "" || !IsValidGroupCode(normalizedCode) {
			return nil, nil, newError(KindGroupDraw, "Estrutura de grupos inválida.")
		}
		if _, dupCode := result[normalizedCode]; dupCode {
			return nil, nil, newError(KindGroupDraw, "Estrutura de grupos inválida.")
		}

		teamIDs := explicitGroups[rawCode]
		if len(teamIDs) > MaxTeamsPerGroup {
			return nil, nil, newError(KindInvalidInput, fmt.Sprintf("O grupo %s excede o máximo de %d equipes.", normalizedCode, MaxTeamsPerGroup))
		}

		groupTeams := make([]Team, 0, len(teamIDs))
		for _, teamID := range teamIDs {
			team, exists := teamByID[teamID]
			if !exists {
				return nil, nil, newError(KindGroupDraw, fmt.Sprintf("A equipe #%d não pertence a este campeonato.", teamID))
			}
			if _, alreadySeen := seenIDs[teamID]; alreadySeen {
				return nil, nil, newError(KindGroupDraw, fmt.Sprintf("A equipe #%d foi atribuída a mais de um grupo.", teamID))
			}
			seenIDs[teamID] = struct{}{}
			groupTeams = append(groupTeams, team)
		}

		result[normalizedCode] = groupTeams
		order = append(order, normalizedCode)
	}

	if len(seenIDs) != len(teams) {
		return nil, nil, newError(KindGroupDraw, "Todas as equipes inscritas devem participar do sorteio dos grupos.")
	}

	slices.Sort(order)
	return result, order, nil
}

// RandomSeededDraw mirrors GroupDrawPlanner::randomSeededDraw with injectable rnd.
// When rnd is nil, crypto/rand.Int is used without panicking on reader failures.
func (p GroupDrawPlanner) RandomSeededDraw(
	teams []Team,
	groupsCount int,
	rnd func(min, max int) int,
) (map[string][]Team, []string, error) {
	if groupsCount < 1 || groupsCount > MaxGroupLetters {
		return nil, nil, newError(KindGroupDraw, fmt.Sprintf("O número de grupos deve estar entre 1 e %d.", MaxGroupLetters))
	}
	if len(teams) == 0 {
		return nil, nil, newError(KindGroupDraw, "Nenhuma equipe inscrita para o sorteio.")
	}
	if err := validateTeamsUniquePositive(teams); err != nil {
		return nil, nil, err
	}
	if (len(teams)+groupsCount-1)/groupsCount > MaxTeamsPerGroup {
		return nil, nil, newError(KindInvalidInput, fmt.Sprintf("O tamanho do grupo excede o máximo de %d equipes.", MaxTeamsPerGroup))
	}

	pots := make(map[int][]Team)
	potKeys := make([]int, 0)
	for _, team := range teams {
		potKey := math.MaxInt
		if team.SeedPot != nil && *team.SeedPot > 0 {
			potKey = *team.SeedPot
		}
		if _, exists := pots[potKey]; !exists {
			potKeys = append(potKeys, potKey)
		}
		pots[potKey] = append(pots[potKey], team)
	}
	slices.Sort(potKeys)

	orderedPool := make([]Team, 0, len(teams))
	for _, potKey := range potKeys {
		shuffled, err := cryptoShuffle(pots[potKey], rnd)
		if err != nil {
			return nil, nil, err
		}
		orderedPool = append(orderedPool, shuffled...)
	}

	groupCodes := make([]string, groupsCount)
	groups := make(map[string][]Team, groupsCount)
	for i := 0; i < groupsCount; i++ {
		code := string(rune('A' + (i % MaxGroupLetters)))
		groupCodes[i] = code
		groups[code] = make([]Team, 0)
	}

	for index, team := range orderedPool {
		pass := index / groupsCount
		offset := index % groupsCount
		groupIndex := offset
		if pass%2 != 0 {
			groupIndex = groupsCount - 1 - offset
		}
		code := groupCodes[groupIndex]
		groups[code] = append(groups[code], team)
	}

	return groups, groupCodes, nil
}

// BuildRoundRobinFixtures mirrors GroupDrawPlanner::buildRoundRobinFixtures with
// identical Berger rotation and deterministic slot_key formatting.
func (p GroupDrawPlanner) BuildRoundRobinFixtures(
	groupCode string,
	groupTeams []Team,
	doubleRoundRobin bool,
) ([]GroupFixture, error) {
	if !IsValidGroupCode(groupCode) {
		return nil, newError(KindInvalidInput, fmt.Sprintf("Código de grupo inválido: %q.", groupCode))
	}
	if len(groupTeams) < 2 {
		return nil, newError(KindGroupDraw, "São necessárias pelo menos 2 equipes por grupo para gerar jogos.")
	}
	if len(groupTeams) > MaxTeamsPerGroup {
		return nil, newError(KindInvalidInput, fmt.Sprintf("O grupo %s excede o máximo de %d equipes.", groupCode, MaxTeamsPerGroup))
	}
	if err := validateTeamsUniquePositive(groupTeams); err != nil {
		return nil, err
	}

	rotation := make([]*Team, len(groupTeams), len(groupTeams)+1)
	for i := range groupTeams {
		t := groupTeams[i]
		rotation[i] = &t
	}
	if len(rotation)%2 == 1 {
		rotation = append(rotation, nil)
	}

	n := len(rotation)
	roundsPerLeg := n - 1
	half := n / 2
	leg1Fixtures := make([]GroupFixture, 0, roundsPerLeg*half)

	for round := 1; round <= roundsPerLeg; round++ {
		for i := 0; i < half; i++ {
			first := rotation[i]
			second := rotation[n-1-i]
			if first == nil || second == nil {
				continue
			}

			swapHomeAway := (i == 0 && round%2 == 0) || (i > 0 && (round+i)%2 == 1)
			home := first
			away := second
			if swapHomeAway {
				home = second
				away = first
			}

			minID, maxID := home.ID, away.ID
			if minID > maxID {
				minID, maxID = maxID, minID
			}
			slotKey := fmt.Sprintf("G-%s-L1-%d-%d", groupCode, minID, maxID)
			if !IsValidSlotKey(slotKey) {
				return nil, newError(KindInvalidInput, fmt.Sprintf("slot_key excede %d caracteres: %q.", MaxSlotKeyLen, slotKey))
			}

			leg1Fixtures = append(leg1Fixtures, GroupFixture{
				RoundNumber: round,
				LegNumber:   1,
				SlotKey:     slotKey,
				HomeSource:  fmt.Sprintf("team:%d", home.ID),
				AwaySource:  fmt.Sprintf("team:%d", away.ID),
				HomeTeamID:  home.ID,
				AwayTeamID:  away.ID,
			})
		}

		// Rotate all elements except index 0 clockwise: move last element to index 1.
		last := rotation[n-1]
		copy(rotation[2:], rotation[1:n-1])
		rotation[1] = last
	}

	if !doubleRoundRobin {
		return leg1Fixtures, nil
	}

	allFixtures := make([]GroupFixture, 0, len(leg1Fixtures)*2)
	allFixtures = append(allFixtures, leg1Fixtures...)
	for _, leg1 := range leg1Fixtures {
		homeID := leg1.AwayTeamID
		awayID := leg1.HomeTeamID
		minID, maxID := homeID, awayID
		if minID > maxID {
			minID, maxID = maxID, minID
		}
		slotKey := fmt.Sprintf("G-%s-L2-%d-%d", groupCode, minID, maxID)
		if !IsValidSlotKey(slotKey) {
			return nil, newError(KindInvalidInput, fmt.Sprintf("slot_key excede %d caracteres: %q.", MaxSlotKeyLen, slotKey))
		}
		allFixtures = append(allFixtures, GroupFixture{
			RoundNumber: roundsPerLeg + leg1.RoundNumber,
			LegNumber:   2,
			SlotKey:     slotKey,
			HomeSource:  fmt.Sprintf("team:%d", homeID),
			AwaySource:  fmt.Sprintf("team:%d", awayID),
			HomeTeamID:  homeID,
			AwayTeamID:  awayID,
		})
	}

	return allFixtures, nil
}

// CurrentGroupMap mirrors GroupDrawPlanner::currentGroupMap.
func (p GroupDrawPlanner) CurrentGroupMap(teams []Team) map[string][]int64 {
	byGroup := make(map[string][]Team)
	codes := make([]string, 0)
	for _, team := range teams {
		if team.GroupCode == "" {
			continue
		}
		if _, exists := byGroup[team.GroupCode]; !exists {
			codes = append(codes, team.GroupCode)
		}
		byGroup[team.GroupCode] = append(byGroup[team.GroupCode], team)
	}
	slices.Sort(codes)

	result := make(map[string][]int64, len(codes))
	for _, code := range codes {
		groupTeams := slices.Clone(byGroup[code])
		slices.SortStableFunc(groupTeams, compareTeamsByDrawOrder)
		ids := make([]int64, len(groupTeams))
		for i, t := range groupTeams {
			ids[i] = t.ID
		}
		result[code] = ids
	}
	return result
}

// MatchesCurrentAssignment mirrors GroupDrawPlanner::matchesCurrentAssignment.
func (p GroupDrawPlanner) MatchesCurrentAssignment(teams []Team, explicitGroups map[string][]int64) bool {
	current := p.CurrentGroupMap(teams)
	if len(current) != len(explicitGroups) {
		return false
	}
	for rawCode, ids := range explicitGroups {
		normalized := strings.TrimSpace(rawCode)
		curIDs, ok := current[normalized]
		if !ok || !slices.Equal(curIDs, ids) {
			return false
		}
	}
	return true
}

// PlanGroupDraw extracts the pure draw planning rules from TournamentEngine::drawGroups.
func (p GroupDrawPlanner) PlanGroupDraw(
	rules Rules,
	teams []Team,
	state DrawState,
	opts DrawOptions,
	rnd func(min, max int) int,
) (GroupDrawPlan, error) {
	if err := rules.Validate(); err != nil {
		return GroupDrawPlan{}, err
	}
	if err := validateTeamsUniquePositive(teams); err != nil {
		return GroupDrawPlan{}, err
	}
	if err := ValidateGames(state.ExistingGames); err != nil {
		return GroupDrawPlan{}, err
	}

	minRequiredTeams := max(rules.GroupsCount*2, rules.TotalQualifiers())
	if len(teams) < minRequiredTeams {
		return GroupDrawPlan{}, newError(KindGroupDraw, fmt.Sprintf("O sorteio exige pelo menos %d equipes inscritas para %d grupo(s).", minRequiredTeams, rules.GroupsCount))
	}

	hasGroupGame := false
	hasNonGroupOrStarted := false
	for _, g := range state.ExistingGames {
		if g.Phase == GamePhaseGroup {
			hasGroupGame = true
		}
		if g.Phase != GamePhaseGroup || g.Status != GameStatusScheduled {
			hasNonGroupOrStarted = true
		}
	}

	isAlreadyDrawn := state.Status != ChampionshipStatusDraft || hasGroupGame
	if isAlreadyDrawn {
		if !opts.Redraw {
			if opts.ExplicitGroups == nil || p.MatchesCurrentAssignment(teams, opts.ExplicitGroups) {
				return GroupDrawPlan{NoOp: true}, nil
			}
			return GroupDrawPlan{}, newError(KindGroupDraw, "Os grupos já foram sorteados. Confirme a opção de refazer sorteio e informe o motivo.")
		}

		if state.Status != ChampionshipStatusGroupStage || state.BracketGenerated || hasNonGroupOrStarted || state.HasRecordedEvents {
			return GroupDrawPlan{}, newError(KindGroupDraw, "Não é possível refazer o sorteio após o início dos jogos.")
		}

		if strings.TrimSpace(opts.Reason) == "" {
			return GroupDrawPlan{}, newError(KindGroupDraw, "Informe o motivo para refazer o sorteio dos grupos.")
		}
	}

	var (
		assignedGroups map[string][]Team
		groupOrder     []string
		err            error
	)
	if opts.ExplicitGroups != nil {
		assignedGroups, groupOrder, err = p.ValidateExplicitGroups(teams, opts.ExplicitGroups, rules)
	} else {
		assignedGroups, groupOrder, err = p.RandomSeededDraw(teams, rules.GroupsCount, rnd)
	}
	if err != nil {
		return GroupDrawPlan{}, err
	}

	minGroupSize := math.MaxInt
	for _, code := range groupOrder {
		if n := len(assignedGroups[code]); n < minGroupSize {
			minGroupSize = n
		}
	}
	if minGroupSize < 2 || rules.QualifiersPerGroup > minGroupSize {
		return GroupDrawPlan{}, newError(KindGroupDraw, "O número de classificados por grupo excede o tamanho do menor grupo.")
	}

	assignments := make([]TeamAssignment, 0, len(teams))
	fixturesByGroup := make(map[string][]GroupFixture, len(groupOrder))
	for _, code := range groupOrder {
		groupTeams := assignedGroups[code]
		for idx, team := range groupTeams {
			assignments = append(assignments, TeamAssignment{
				TeamID:         team.ID,
				GroupCode:      code,
				GroupDrawOrder: idx + 1,
			})
		}
		fixtures, err := p.BuildRoundRobinFixtures(code, groupTeams, rules.DoubleRoundRobin)
		if err != nil {
			return GroupDrawPlan{}, err
		}
		fixturesByGroup[code] = fixtures
	}

	return GroupDrawPlan{
		NoOp:            false,
		ShouldResetOld:  isAlreadyDrawn,
		Assignments:     assignments,
		FixturesByGroup: fixturesByGroup,
		GroupOrder:      groupOrder,
	}, nil
}

func cryptoShuffle[T any](items []T, rnd func(min, max int) int) ([]T, error) {
	out := slices.Clone(items)
	for i := len(out) - 1; i > 0; i-- {
		j, err := randomInt(0, i, rnd)
		if err != nil {
			return nil, err
		}
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

func randomInt(minVal, maxVal int, rnd func(min, max int) int) (int, error) {
	if rnd != nil {
		n := rnd(minVal, maxVal)
		if n < minVal || n > maxVal {
			return 0, newError(KindRandomSource, fmt.Sprintf("gerador aleatório retornou %d fora do intervalo [%d, %d]", n, minVal, maxVal))
		}
		return n, nil
	}
	return cryptoRandomInt(minVal, maxVal)
}

func cryptoRandomInt(minVal, maxVal int) (int, error) {
	if maxVal <= minVal {
		return minVal, nil
	}
	span := int64(maxVal - minVal + 1)
	n, err := crand.Int(cryptoRandReader, big.NewInt(span))
	if err != nil {
		return 0, newError(KindRandomSource, fmt.Sprintf("falha ao gerar número aleatório: %v", err))
	}
	return minVal + int(n.Int64()), nil
}
