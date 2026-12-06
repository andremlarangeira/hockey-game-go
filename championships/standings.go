package championships

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
)

// StandingsCalculator performs pure group-stage standings and tie-break calculations.
type StandingsCalculator struct{}

type teamStats struct {
	points         int
	played         int
	wins           int
	draws          int
	losses         int
	goalsFor       int
	goalsAgainst   int
	goalDifference int
}

type bucket struct {
	teamIDs    []int64
	resolvedBy *string
}

// Calculate computes ordered GroupStandings for each group present in teams.
// The returned slice of group codes gives the deterministic alphabetical group order.
func (c StandingsCalculator) Calculate(
	rules Rules,
	teams []Team,
	games []Game,
	manualResolutions ManualTieResolutions,
) (map[string]GroupStandings, []string, error) {
	if err := validateTeamsUniquePositive(teams); err != nil {
		return nil, nil, err
	}
	if err := ValidateGames(games); err != nil {
		return nil, nil, err
	}
	if err := rules.ValidateScoring(); err != nil {
		return nil, nil, err
	}
	if err := validateTieBreakOrder(rules.TieBreakOrder); err != nil {
		return nil, nil, err
	}

	teamsByGroup := make(map[string][]Team)
	for _, team := range teams {
		if team.GroupCode == "" {
			continue
		}
		if !IsValidGroupCode(team.GroupCode) {
			return nil, nil, newError(KindInvalidInput, fmt.Sprintf("Código de grupo inválido: %q.", team.GroupCode))
		}
		teamsByGroup[team.GroupCode] = append(teamsByGroup[team.GroupCode], team)
	}

	groupCodes := make([]string, 0, len(teamsByGroup))
	for code, groupTeams := range teamsByGroup {
		if len(groupTeams) > MaxTeamsPerGroup {
			return nil, nil, newError(KindInvalidInput, fmt.Sprintf("O grupo %s excede o máximo de %d equipes.", code, MaxTeamsPerGroup))
		}
		groupCodes = append(groupCodes, code)
	}
	slices.Sort(groupCodes)

	if err := validateManualResolutions(manualResolutions, teamsByGroup); err != nil {
		return nil, nil, err
	}

	groupGamesByGroup := make(map[string][]Game)
	for _, game := range games {
		if game.Phase != GamePhaseGroup || game.IsBye || game.GroupCode == "" {
			continue
		}
		groupGamesByGroup[game.GroupCode] = append(groupGamesByGroup[game.GroupCode], game)
	}

	standingsByGroup := make(map[string]GroupStandings, len(groupCodes))

	for _, groupCode := range groupCodes {
		groupTeams := slices.Clone(teamsByGroup[groupCode])
		slices.SortStableFunc(groupTeams, compareTeamsByDrawOrder)

		allGroupGames := groupGamesByGroup[groupCode]
		finishedGames := make([]Game, 0, len(allGroupGames))
		for _, g := range allGroupGames {
			if g.Status == GameStatusFinished {
				finishedGames = append(finishedGames, g)
			}
		}

		teamCount := len(groupTeams)
		expectedGamesPerLeg := 0
		if teamCount >= 2 {
			expectedGamesPerLeg = (teamCount * (teamCount - 1)) / 2
		}
		legs := 1
		if rules.DoubleRoundRobin {
			legs = 2
		}
		expectedTotalGames := expectedGamesPerLeg * legs
		hasUnfinishedScheduledGames := len(finishedGames) < len(allGroupGames)
		allGamesFinished := teamCount >= 2 &&
			!hasUnfinishedScheduledGames &&
			len(finishedGames) >= expectedTotalGames

		teamMap := make(map[int64]Team, len(groupTeams))
		initialIDs := make([]int64, 0, len(groupTeams))
		for _, team := range groupTeams {
			teamMap[team.ID] = team
			initialIDs = append(initialIDs, team.ID)
		}

		overallStats := accumulateStats(initialIDs, finishedGames, rules)

		groupManual, hasManual := manualResolutions[groupCode]
		criteriaSequence := normalizedCriteria(rules, hasManual)

		buckets := []bucket{
			{teamIDs: initialIDs, resolvedBy: nil},
		}

		for _, criterion := range criteriaSequence {
			nextBuckets := make([]bucket, 0, len(buckets))
			for _, b := range buckets {
				if len(b.teamIDs) <= 1 {
					nextBuckets = append(nextBuckets, b)
					continue
				}
				refined := refineBucket(b.teamIDs, b.resolvedBy, criterion, overallStats, finishedGames, rules, groupManual)
				nextBuckets = append(nextBuckets, refined...)
			}
			buckets = nextBuckets
		}

		rows := make([]StandingRow, 0, len(groupTeams))
		unresolvedTieGroups := make([][]int64, 0)
		position := 1

		for _, b := range buckets {
			bucketTeamIDs := slices.Clone(b.teamIDs)
			isUnresolved := len(bucketTeamIDs) > 1

			if isUnresolved {
				slices.SortStableFunc(bucketTeamIDs, func(idA, idB int64) int {
					return compareTeamsByDrawOrder(teamMap[idA], teamMap[idB])
				})
				unresolvedTieGroups = append(unresolvedTieGroups, slices.Clone(bucketTeamIDs))
			}

			for _, teamID := range bucketTeamIDs {
				team := teamMap[teamID]
				st := overallStats[teamID]
				var resolvedBy *string
				if !isUnresolved && b.resolvedBy != nil {
					v := *b.resolvedBy
					resolvedBy = &v
				}

				rows = append(rows, StandingRow{
					Position:            position,
					TeamID:              teamID,
					TeamName:            team.Name,
					TeamLogoURL:         team.LogoURL,
					PrimaryColor:        team.PrimaryColor,
					GroupCode:           groupCode,
					Points:              st.points,
					Played:              st.played,
					Wins:                st.wins,
					Draws:               st.draws,
					Losses:              st.losses,
					GoalsFor:            st.goalsFor,
					GoalsAgainst:        st.goalsAgainst,
					GoalDifference:      st.goalDifference,
					Qualifies:           position <= rules.QualifiersPerGroup,
					TiedWithNext:        isUnresolved,
					ResolvedByCriterion: resolvedBy,
				})
				position++
			}
		}

		standingsByGroup[groupCode] = GroupStandings{
			GroupCode:           groupCode,
			Rows:                rows,
			AllGamesFinished:    allGamesFinished,
			UnresolvedTieGroups: unresolvedTieGroups,
		}
	}

	if rules.ExtraBestQualifiers > 0 && len(standingsByGroup) > 0 {
		standingsByGroup = applyExtraBestQualifiers(standingsByGroup, groupCodes, rules)
	}

	return standingsByGroup, groupCodes, nil
}

func validateManualResolutions(manualResolutions ManualTieResolutions, teamsByGroup map[string][]Team) error {
	if len(manualResolutions) == 0 {
		return nil
	}
	codes := make([]string, 0, len(manualResolutions))
	for code := range manualResolutions {
		codes = append(codes, code)
	}
	slices.Sort(codes)

	for _, code := range codes {
		if !IsValidGroupCode(code) {
			return newError(KindTieResolution, fmt.Sprintf("Código de grupo inválido no desempate manual: %q.", code))
		}
		groupTeams, ok := teamsByGroup[code]
		if !ok {
			return newError(KindTieResolution, fmt.Sprintf("O grupo %s informado no desempate manual não possui equipes.", code))
		}
		memberSet := make(map[int64]struct{}, len(groupTeams))
		for _, t := range groupTeams {
			memberSet[t.ID] = struct{}{}
		}
		for _, list := range manualResolutions[code] {
			seen := make(map[int64]struct{}, len(list))
			for _, id := range list {
				if id <= 0 {
					return newError(KindTieResolution, "ID de equipe inválido no desempate manual.")
				}
				if _, exists := memberSet[id]; !exists {
					return newError(KindTieResolution, fmt.Sprintf("Todas as equipes informadas no desempate devem pertencer ao grupo %s.", code))
				}
				if _, dup := seen[id]; dup {
					return newError(KindTieResolution, "O desempate manual exige equipes distintas.")
				}
				seen[id] = struct{}{}
			}
		}
	}
	return nil
}

// UnmarshalJSON decodes ManualTieResolutions accepting PHP's empty array [] or null,
// as well as flat, nested, or {"ordered_team_ids": [...]} shapes per group.
func (m *ManualTieResolutions) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || bytes.Equal(trimmed, []byte("[]")) {
		*m = ManualTieResolutions{}
		return nil
	}

	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		return newError(KindTieResolution, fmt.Sprintf("JSON de desempate manual inválido: %v", err))
	}
	parsed, err := ParseManualTieResolutions(raw)
	if err != nil {
		return err
	}
	*m = parsed
	return nil
}

// ParseManualTieResolutions normalizes PHP-compatible manual tie-break payloads
// ([20,10], [[20,10],[30,40]], {"ordered_team_ids":[20,10]}, [{"ordered_team_ids":[20,10]}]).
func ParseManualTieResolutions(raw map[string]any) (ManualTieResolutions, error) {
	if len(raw) == 0 {
		return ManualTieResolutions{}, nil
	}
	codes := make([]string, 0, len(raw))
	for k := range raw {
		codes = append(codes, k)
	}
	slices.Sort(codes)

	out := make(ManualTieResolutions, len(codes))
	for _, code := range codes {
		trimmedCode := strings.TrimSpace(code)
		if !IsValidGroupCode(trimmedCode) {
			return nil, newError(KindTieResolution, fmt.Sprintf("Código de grupo inválido no desempate manual: %q.", code))
		}
		lists, err := extractManualResolutionLists(raw[code])
		if err != nil {
			return nil, err
		}
		if len(lists) > 0 {
			out[trimmedCode] = lists
		}
	}
	return out, nil
}

func extractManualResolutionLists(raw any) ([][]int64, error) {
	if raw == nil {
		return nil, nil
	}
	switch v := raw.(type) {
	case [][]int64:
		out := make([][]int64, 0, len(v))
		for _, entry := range v {
			out = append(out, slices.Clone(entry))
		}
		return out, nil
	case []int64:
		if len(v) == 0 {
			return nil, nil
		}
		return [][]int64{slices.Clone(v)}, nil
	case map[string]any:
		if len(v) == 0 {
			return nil, nil
		}
		if ordered, ok := v["ordered_team_ids"]; ok {
			ids, err := coerceInt64Slice(ordered)
			if err != nil {
				return nil, err
			}
			return [][]int64{ids}, nil
		}
		return nil, newError(KindTieResolution, "Formato de desempate manual inválido.")
	case []any:
		if len(v) == 0 {
			return nil, nil
		}
		switch v[0].(type) {
		case []any, []int64, map[string]any:
			lists := make([][]int64, 0, len(v))
			for _, entry := range v {
				switch e := entry.(type) {
				case map[string]any:
					ordered, ok := e["ordered_team_ids"]
					if !ok {
						return nil, newError(KindTieResolution, "Formato de desempate manual inválido.")
					}
					ids, err := coerceInt64Slice(ordered)
					if err != nil {
						return nil, err
					}
					lists = append(lists, ids)
				default:
					ids, err := coerceInt64Slice(e)
					if err != nil {
						return nil, err
					}
					lists = append(lists, ids)
				}
			}
			return lists, nil
		default:
			ids, err := coerceInt64Slice(v)
			if err != nil {
				return nil, err
			}
			return [][]int64{ids}, nil
		}
	default:
		return nil, newError(KindTieResolution, "Formato de desempate manual inválido.")
	}
}

func coerceInt64Slice(raw any) ([]int64, error) {
	switch v := raw.(type) {
	case []int64:
		for _, id := range v {
			if id <= 0 {
				return nil, newError(KindTieResolution, "ID de equipe inválido no desempate manual.")
			}
		}
		return slices.Clone(v), nil
	case []any:
		ids := make([]int64, 0, len(v))
		for _, item := range v {
			n, err := coerceInt(item)
			if err != nil || n <= 0 {
				return nil, newError(KindTieResolution, "ID de equipe inválido no desempate manual.")
			}
			ids = append(ids, int64(n))
		}
		return ids, nil
	default:
		return nil, newError(KindTieResolution, "Lista de IDs inválida no desempate manual.")
	}
}

func compareTeamsByDrawOrder(a, b Team) int {
	orderA := math.MaxInt
	if a.GroupDrawOrder != nil {
		orderA = *a.GroupDrawOrder
	}
	orderB := math.MaxInt
	if b.GroupDrawOrder != nil {
		orderB = *b.GroupDrawOrder
	}
	if orderA != orderB {
		return cmp.Compare(orderA, orderB)
	}
	return cmp.Compare(a.ID, b.ID)
}

func accumulateStats(teamIDs []int64, finishedGames []Game, rules Rules) map[int64]teamStats {
	stats := make(map[int64]teamStats, len(teamIDs))
	for _, id := range teamIDs {
		stats[id] = teamStats{}
	}

	for _, game := range finishedGames {
		if game.HomeTeamID == nil || game.AwayTeamID == nil {
			continue
		}
		homeID := *game.HomeTeamID
		awayID := *game.AwayTeamID
		if homeID == awayID {
			continue
		}
		home, okHome := stats[homeID]
		away, okAway := stats[awayID]
		if !okHome || !okAway {
			continue
		}

		homeGoals := game.HomeRegularScore
		awayGoals := game.AwayRegularScore

		home.played++
		away.played++

		home.goalsFor += homeGoals
		home.goalsAgainst += awayGoals
		home.goalDifference = home.goalsFor - home.goalsAgainst

		away.goalsFor += awayGoals
		away.goalsAgainst += homeGoals
		away.goalDifference = away.goalsFor - away.goalsAgainst

		decidedInOTOrSO := rules.AllowGroupOvertimeOrShootout && (game.WentToOvertime || game.WentToShootout)
		if decidedInOTOrSO {
			if winnerID, ok := resolveOvertimeOrShootoutWinner(game, homeID, awayID); ok {
				if winnerID == homeID {
					home.wins++
					home.points += rules.PointsOvertimeWin
					away.losses++
					away.points += rules.PointsOvertimeLoss
				} else {
					away.wins++
					away.points += rules.PointsOvertimeWin
					home.losses++
					home.points += rules.PointsOvertimeLoss
				}
				stats[homeID] = home
				stats[awayID] = away
				continue
			}
		}

		if homeGoals > awayGoals {
			home.wins++
			home.points += rules.PointsWin
			away.losses++
			away.points += rules.PointsLoss
		} else if awayGoals > homeGoals {
			away.wins++
			away.points += rules.PointsWin
			home.losses++
			home.points += rules.PointsLoss
		} else {
			home.draws++
			home.points += rules.PointsDraw
			away.draws++
			away.points += rules.PointsDraw
		}

		stats[homeID] = home
		stats[awayID] = away
	}

	return stats
}

func resolveOvertimeOrShootoutWinner(game Game, homeID, awayID int64) (int64, bool) {
	if game.HomeRegularScore > game.AwayRegularScore {
		return homeID, true
	}
	if game.AwayRegularScore > game.HomeRegularScore {
		return awayID, true
	}
	if game.WentToShootout && game.HomeShootoutScore != game.AwayShootoutScore {
		if game.HomeShootoutScore > game.AwayShootoutScore {
			return homeID, true
		}
		return awayID, true
	}
	if game.WinnerTeamID != nil && (*game.WinnerTeamID == homeID || *game.WinnerTeamID == awayID) {
		return *game.WinnerTeamID, true
	}
	return 0, false
}

func normalizedCriteria(rules Rules, hasManualResolutionForGroup bool) []TieBreakCriterion {
	criteria := []TieBreakCriterion{TieBreakPoints}
	seen := map[TieBreakCriterion]struct{}{
		TieBreakPoints: {},
	}
	for _, criterion := range rules.TieBreakOrder {
		if _, exists := seen[criterion]; !exists {
			criteria = append(criteria, criterion)
			seen[criterion] = struct{}{}
		}
	}
	if hasManualResolutionForGroup {
		if _, exists := seen[TieBreakManualDraw]; !exists {
			criteria = append(criteria, TieBreakManualDraw)
		}
	}
	return criteria
}

func refineBucket(
	teamIDs []int64,
	currentResolvedBy *string,
	criterion TieBreakCriterion,
	overallStats map[int64]teamStats,
	finishedGroupGames []Game,
	rules Rules,
	groupManualLists [][]int64,
) []bucket {
	switch criterion {
	case TieBreakPoints:
		return partitionByScalar(teamIDs, currentResolvedBy, nil, func(id int64) int {
			return overallStats[id].points
		})
	case TieBreakWins:
		label := string(TieBreakWins)
		return partitionByScalar(teamIDs, currentResolvedBy, &label, func(id int64) int {
			return overallStats[id].wins
		})
	case TieBreakGoalDifference:
		label := string(TieBreakGoalDifference)
		return partitionByScalar(teamIDs, currentResolvedBy, &label, func(id int64) int {
			return overallStats[id].goalDifference
		})
	case TieBreakGoalsFor:
		label := string(TieBreakGoalsFor)
		return partitionByScalar(teamIDs, currentResolvedBy, &label, func(id int64) int {
			return overallStats[id].goalsFor
		})
	case TieBreakFewestGoalsAgainst:
		label := string(TieBreakFewestGoalsAgainst)
		return partitionByScalar(teamIDs, currentResolvedBy, &label, func(id int64) int {
			return -overallStats[id].goalsAgainst
		})
	case TieBreakHeadToHead:
		return refineByHeadToHead(teamIDs, currentResolvedBy, finishedGroupGames, rules)
	case TieBreakManualDraw:
		return refineByManualDraw(teamIDs, currentResolvedBy, groupManualLists)
	default:
		return []bucket{{teamIDs: teamIDs, resolvedBy: currentResolvedBy}}
	}
}

func partitionByScalar(
	teamIDs []int64,
	currentResolvedBy *string,
	resolvedLabel *string,
	valueFn func(int64) int,
) []bucket {
	grouped := make(map[int][]int64)
	scores := make([]int, 0, len(teamIDs))
	for _, id := range teamIDs {
		score := valueFn(id)
		if _, exists := grouped[score]; !exists {
			scores = append(scores, score)
		}
		grouped[score] = append(grouped[score], id)
	}

	if len(grouped) <= 1 {
		return []bucket{{teamIDs: teamIDs, resolvedBy: currentResolvedBy}}
	}

	sort.Sort(sort.Reverse(sort.IntSlice(scores)))

	subBuckets := make([]bucket, 0, len(scores))
	for _, score := range scores {
		nextResolved := currentResolvedBy
		if resolvedLabel != nil {
			v := *resolvedLabel
			nextResolved = &v
		}
		subBuckets = append(subBuckets, bucket{
			teamIDs:    grouped[score],
			resolvedBy: nextResolved,
		})
	}
	return subBuckets
}

func refineByHeadToHead(
	teamIDs []int64,
	currentResolvedBy *string,
	finishedGroupGames []Game,
	rules Rules,
) []bucket {
	teamSet := make(map[int64]struct{}, len(teamIDs))
	for _, id := range teamIDs {
		teamSet[id] = struct{}{}
	}

	h2hGames := make([]Game, 0, len(finishedGroupGames))
	for _, game := range finishedGroupGames {
		if game.HomeTeamID == nil || game.AwayTeamID == nil {
			continue
		}
		if _, okH := teamSet[*game.HomeTeamID]; !okH {
			continue
		}
		if _, okA := teamSet[*game.AwayTeamID]; !okA {
			continue
		}
		h2hGames = append(h2hGames, game)
	}

	if len(h2hGames) == 0 {
		return []bucket{{teamIDs: teamIDs, resolvedBy: currentResolvedBy}}
	}

	h2hStats := accumulateStats(teamIDs, h2hGames, rules)

	sortedIDs := slices.Clone(teamIDs)
	slices.SortStableFunc(sortedIDs, func(a, b int64) int {
		sa := h2hStats[a]
		sb := h2hStats[b]
		if c := cmp.Compare(sb.points, sa.points); c != 0 {
			return c
		}
		if c := cmp.Compare(sb.goalDifference, sa.goalDifference); c != 0 {
			return c
		}
		if c := cmp.Compare(sb.goalsFor, sa.goalsFor); c != 0 {
			return c
		}
		return cmp.Compare(sb.wins, sa.wins)
	})

	type h2hKey struct {
		points, gd, gf, wins int
	}
	groups := make([][]int64, 0, len(sortedIDs))
	keyIndex := make(map[h2hKey]int, len(sortedIDs))

	for _, id := range sortedIDs {
		st := h2hStats[id]
		k := h2hKey{st.points, st.goalDifference, st.goalsFor, st.wins}
		idx, exists := keyIndex[k]
		if !exists {
			idx = len(groups)
			keyIndex[k] = idx
			groups = append(groups, nil)
		}
		groups[idx] = append(groups[idx], id)
	}

	if len(groups) <= 1 {
		return []bucket{{teamIDs: teamIDs, resolvedBy: currentResolvedBy}}
	}

	h2hLabel := string(TieBreakHeadToHead)
	result := make([]bucket, 0, len(groups))
	for _, subGroup := range groups {
		if len(subGroup) == 1 {
			label := h2hLabel
			result = append(result, bucket{
				teamIDs:    subGroup,
				resolvedBy: &label,
			})
			continue
		}
		label := h2hLabel
		recursivelyRefined := refineByHeadToHead(subGroup, &label, finishedGroupGames, rules)
		result = append(result, recursivelyRefined...)
	}
	return result
}

func refineByManualDraw(
	teamIDs []int64,
	currentResolvedBy *string,
	groupManualLists [][]int64,
) []bucket {
	if len(groupManualLists) == 0 {
		return []bucket{{teamIDs: teamIDs, resolvedBy: currentResolvedBy}}
	}

	expectedSorted := slices.Clone(teamIDs)
	slices.Sort(expectedSorted)

	for _, orderedIDs := range groupManualLists {
		if len(orderedIDs) != len(teamIDs) {
			continue
		}
		candidateSorted := slices.Clone(orderedIDs)
		slices.Sort(candidateSorted)

		if slices.Equal(candidateSorted, expectedSorted) {
			resolved := make([]bucket, 0, len(orderedIDs))
			for _, id := range orderedIDs {
				label := string(TieBreakManualDraw)
				resolved = append(resolved, bucket{
					teamIDs:    []int64{id},
					resolvedBy: &label,
				})
			}
			return resolved
		}
	}

	return []bucket{{teamIDs: teamIDs, resolvedBy: currentResolvedBy}}
}

func applyExtraBestQualifiers(
	standingsByGroup map[string]GroupStandings,
	groupCodes []string,
	rules Rules,
) map[string]GroupStandings {
	maxGroupSize := 0
	for _, code := range groupCodes {
		if n := len(standingsByGroup[code].Rows); n > maxGroupSize {
			maxGroupSize = n
		}
	}

	candidates := make([]StandingRow, 0)
	for tier := rules.QualifiersPerGroup + 1; tier <= maxGroupSize; tier++ {
		tierRows := make([]StandingRow, 0, len(groupCodes))
		for _, code := range groupCodes {
			for _, row := range standingsByGroup[code].Rows {
				if row.Position == tier && !row.Qualifies {
					tierRows = append(tierRows, row)
				}
			}
		}

		slices.SortStableFunc(tierRows, func(a, b StandingRow) int {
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
			playedA := 0
			if a.Played > 0 {
				playedA = 1
			}
			playedB := 0
			if b.Played > 0 {
				playedB = 1
			}
			if c := cmp.Compare(playedB, playedA); c != 0 {
				return c
			}
			return strings.Compare(a.GroupCode, b.GroupCode)
		})

		candidates = append(candidates, tierRows...)
	}

	limit := min(rules.ExtraBestQualifiers, len(candidates))
	extraQualifiedIDs := make(map[int64]struct{}, limit)
	for _, extraRow := range candidates[:limit] {
		extraQualifiedIDs[extraRow.TeamID] = struct{}{}
	}
	if len(extraQualifiedIDs) == 0 {
		return standingsByGroup
	}

	updated := make(map[string]GroupStandings, len(groupCodes))
	for _, code := range groupCodes {
		gs := standingsByGroup[code]
		newRows := make([]StandingRow, len(gs.Rows))
		for i, row := range gs.Rows {
			if _, ok := extraQualifiedIDs[row.TeamID]; ok {
				row.Qualifies = true
			}
			newRows[i] = row
		}
		updated[code] = GroupStandings{
			GroupCode:           gs.GroupCode,
			Rows:                newRows,
			AllGamesFinished:    gs.AllGamesFinished,
			UnresolvedTieGroups: gs.UnresolvedTieGroups,
		}
	}
	return updated
}

// ValidateAndMergeTieResolution implements the pure domain rules of TournamentEngine::resolveTie:
// validates group/reason/distinct team IDs belonging to that group, and merges into a cloned map.
func ValidateAndMergeTieResolution(
	group string,
	orderedTeamIDs []int64,
	reason string,
	teams []Team,
	existing ManualTieResolutions,
) (ManualTieResolutions, error) {
	resolvedGroup := strings.TrimSpace(group)
	if resolvedGroup == "" {
		return nil, newError(KindTieResolution, "Informe o grupo para registrar o desempate manual.")
	}
	if !IsValidGroupCode(resolvedGroup) {
		return nil, newError(KindTieResolution, fmt.Sprintf("Código de grupo inválido: %q.", resolvedGroup))
	}

	trimmedReason := strings.TrimSpace(reason)
	if trimmedReason == "" {
		return nil, newError(KindTieResolution, "O motivo é obrigatório para registrar o desempate manual.")
	}

	if err := validateTeamsUniquePositive(teams); err != nil {
		return nil, err
	}

	if len(orderedTeamIDs) < 2 {
		return nil, newError(KindTieResolution, "O desempate manual exige ao menos duas equipes distintas do grupo.")
	}
	seenIDs := make(map[int64]struct{}, len(orderedTeamIDs))
	for _, id := range orderedTeamIDs {
		if id <= 0 {
			return nil, newError(KindTieResolution, "O desempate manual exige ao menos duas equipes distintas do grupo.")
		}
		if _, dup := seenIDs[id]; dup {
			return nil, newError(KindTieResolution, "O desempate manual exige ao menos duas equipes distintas do grupo.")
		}
		seenIDs[id] = struct{}{}
	}

	groupTeamSet := make(map[int64]struct{})
	for _, t := range teams {
		if t.GroupCode == resolvedGroup {
			groupTeamSet[t.ID] = struct{}{}
		}
	}
	for _, id := range orderedTeamIDs {
		if _, ok := groupTeamSet[id]; !ok {
			return nil, newError(KindTieResolution, fmt.Sprintf("Todas as equipes informadas no desempate devem pertencer ao grupo %s.", resolvedGroup))
		}
	}

	cloned := make(ManualTieResolutions, len(existing)+1)
	for code, lists := range existing {
		copiedLists := make([][]int64, len(lists))
		for i, l := range lists {
			copiedLists[i] = slices.Clone(l)
		}
		cloned[code] = copiedLists
	}

	normalized := slices.Clone(orderedTeamIDs)
	existingForGroup := cloned[resolvedGroup]
	if len(existingForGroup) == 0 {
		cloned[resolvedGroup] = [][]int64{normalized}
		return cloned, nil
	}

	updatedBuckets := make([][]int64, 0, len(existingForGroup)+1)
	for _, bucketIDs := range existingForGroup {
		if !slicesIntersect(bucketIDs, normalized) {
			updatedBuckets = append(updatedBuckets, slices.Clone(bucketIDs))
		}
	}
	updatedBuckets = append(updatedBuckets, normalized)
	cloned[resolvedGroup] = updatedBuckets
	return cloned, nil
}

func slicesIntersect(a, b []int64) bool {
	set := make(map[int64]struct{}, len(a))
	for _, v := range a {
		set[v] = struct{}{}
	}
	for _, v := range b {
		if _, ok := set[v]; ok {
			return true
		}
	}
	return false
}
