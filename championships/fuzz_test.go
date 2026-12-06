package championships

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
)

func FuzzRoundRobin(f *testing.F) {
	f.Add(uint8(2), false, byte('A'))
	f.Add(uint8(3), true, byte('B'))
	f.Add(uint8(8), false, byte('C'))
	f.Add(uint8(12), true, byte('H'))
	f.Add(uint8(16), false, byte('Z'))
	f.Add(uint8(0), false, byte('1'))
	f.Add(uint8(25), true, byte('A'))

	planner := GroupDrawPlanner{}
	f.Fuzz(func(t *testing.T, nRaw uint8, double bool, codeByte byte) {
		n := int(nRaw % 22)
		code := string([]byte{codeByte})
		teams := make([]Team, n)
		for i := 0; i < n; i++ {
			teams[i] = Team{ID: int64(i + 1), Name: fmt.Sprintf("T%d", i+1), GroupCode: code}
		}

		fixtures, err := planner.BuildRoundRobinFixtures(code, teams, double)
		if err != nil {
			return
		}

		legs := 1
		if double {
			legs = 2
		}
		wantTotal := (n * (n - 1) / 2) * legs
		if len(fixtures) != wantTotal {
			t.Fatalf("n=%d double=%v: got %d fixtures, want %d", n, double, len(fixtures), wantTotal)
		}

		roundsPerLeg := n - 1
		if n%2 == 1 {
			roundsPerLeg = n
		}

		slotKeys := make(map[string]struct{}, len(fixtures))
		gamesPerTeam := make(map[int64]int, n)
		pairsByLeg := make(map[int]map[[2]int64]struct{})
		teamsByRound := make(map[int]map[int64]struct{})
		roundsByLeg := make(map[int]map[int]struct{})

		for _, fix := range fixtures {
			if len(fix.SlotKey) == 0 || len(fix.SlotKey) > MaxSlotKeyLen {
				t.Fatalf("invalid slot_key length: %q", fix.SlotKey)
			}
			if _, dup := slotKeys[fix.SlotKey]; dup {
				t.Fatalf("duplicate slot_key: %q", fix.SlotKey)
			}
			slotKeys[fix.SlotKey] = struct{}{}

			gamesPerTeam[fix.HomeTeamID]++
			gamesPerTeam[fix.AwayTeamID]++

			low, high := fix.HomeTeamID, fix.AwayTeamID
			if low > high {
				low, high = high, low
			}
			if pairsByLeg[fix.LegNumber] == nil {
				pairsByLeg[fix.LegNumber] = make(map[[2]int64]struct{})
			}
			pair := [2]int64{low, high}
			if _, dup := pairsByLeg[fix.LegNumber][pair]; dup {
				t.Fatalf("duplicate pair %v in leg %d", pair, fix.LegNumber)
			}
			pairsByLeg[fix.LegNumber][pair] = struct{}{}

			if teamsByRound[fix.RoundNumber] == nil {
				teamsByRound[fix.RoundNumber] = make(map[int64]struct{})
			}
			if _, dup := teamsByRound[fix.RoundNumber][fix.HomeTeamID]; dup {
				t.Fatalf("team %d played twice in round %d", fix.HomeTeamID, fix.RoundNumber)
			}
			if _, dup := teamsByRound[fix.RoundNumber][fix.AwayTeamID]; dup {
				t.Fatalf("team %d played twice in round %d", fix.AwayTeamID, fix.RoundNumber)
			}
			teamsByRound[fix.RoundNumber][fix.HomeTeamID] = struct{}{}
			teamsByRound[fix.RoundNumber][fix.AwayTeamID] = struct{}{}

			if roundsByLeg[fix.LegNumber] == nil {
				roundsByLeg[fix.LegNumber] = make(map[int]struct{})
			}
			roundsByLeg[fix.LegNumber][fix.RoundNumber] = struct{}{}
		}

		for _, team := range teams {
			if gamesPerTeam[team.ID] != (n-1)*legs {
				t.Fatalf("team %d played %d games, want %d", team.ID, gamesPerTeam[team.ID], (n-1)*legs)
			}
		}
		for leg := 1; leg <= legs; leg++ {
			if len(roundsByLeg[leg]) != roundsPerLeg {
				t.Fatalf("leg %d rounds = %d, want %d", leg, len(roundsByLeg[leg]), roundsPerLeg)
			}
		}

		fixtures2, err2 := planner.BuildRoundRobinFixtures(code, teams, double)
		if err2 != nil || !slices.Equal(fixtures, fixtures2) {
			t.Fatalf("BuildRoundRobinFixtures not deterministic")
		}
	})
}

func FuzzStandings(f *testing.F) {
	f.Add([]byte{1, 4, 1, 0, 2, 1, 0, 3, 2, 2, 1, 1})
	f.Add([]byte{2, 6, 3, 1, 0, 0, 1, 1, 2, 2, 0, 1, 3, 0})
	f.Add([]byte{0, 0, 255})
	f.Add([]byte{})

	calc := StandingsCalculator{}
	f.Fuzz(func(t *testing.T, data []byte) {
		readByte := func(idx int) byte {
			if idx < len(data) {
				return data[idx]
			}
			return 0
		}

		rules := DefaultRules()
		rules.GroupsCount = int(readByte(0)%4) + 1
		perGroup := int(readByte(1)%6) + 2
		rules.QualifiersPerGroup = int(readByte(2)%byte(perGroup)) + 1
		rules.AllowGroupOvertimeOrShootout = (readByte(3) & 1) == 1
		rules.DoubleRoundRobin = (readByte(3) & 2) == 2
		if (readByte(3)&4) == 4 && rules.GroupsCount > 1 && rules.QualifiersPerGroup < perGroup {
			rules.ExtraBestQualifiers = 1
		}

		teams := make([]Team, 0, rules.GroupsCount*perGroup)
		expectedPerGroup := make(map[string]int, rules.GroupsCount)
		id := int64(1)
		for g := 0; g < rules.GroupsCount; g++ {
			code := string(rune('A' + g))
			expectedPerGroup[code] = perGroup
			for k := 0; k < perGroup; k++ {
				order := k + 1
				teams = append(teams, Team{
					ID:             id,
					Name:           fmt.Sprintf("T%d", id),
					PrimaryColor:   "#2563eb",
					GroupCode:      code,
					GroupDrawOrder: &order,
				})
				id++
			}
		}

		games := make([]Game, 0)
		bIdx := 4
		gid := int64(1)
		for g := 0; g < rules.GroupsCount; g++ {
			code := string(rune('A' + g))
			start := g * perGroup
			for i := 0; i < perGroup; i++ {
				for j := i + 1; j < perGroup; j++ {
					hID := teams[start+i].ID
					aID := teams[start+j].ID
					flags := readByte(bIdx)
					bIdx++
					st := GameStatusFinished
					if flags&1 == 1 {
						st = GameStatusLive
					} else if flags&2 == 2 {
						st = GameStatusScheduled
					}
					hs := int((flags >> 2) & 3)
					as := int((flags >> 4) & 3)
					wentOT := (flags&64) != 0 && hs == as
					wentSO := (flags&128) != 0 && wentOT
					var soH, soA int
					if wentSO {
						soH, soA = 2, 1
					}
					games = append(games, Game{
						ID:                gid,
						Phase:             GamePhaseGroup,
						GroupCode:         code,
						RoundNumber:       1,
						LegNumber:         1,
						SlotKey:           fmt.Sprintf("G-%s-L1-%d-%d", code, hID, aID),
						HomeTeamID:        &hID,
						AwayTeamID:        &aID,
						Status:            st,
						HomeRegularScore:  hs,
						AwayRegularScore:  as,
						WentToOvertime:    wentOT,
						WentToShootout:    wentSO,
						HomeShootoutScore: soH,
						AwayShootoutScore: soA,
					})
					gid++
				}
			}
		}

		res1, order1, err := calc.Calculate(rules, teams, games, nil)
		if err != nil {
			return
		}
		res2, order2, err2 := calc.Calculate(rules, teams, games, nil)
		if err2 != nil || !slices.Equal(order1, order2) {
			t.Fatalf("StandingsCalculator not deterministic")
		}

		for _, code := range order1 {
			gs := res1[code]
			gs2 := res2[code]
			if len(gs.Rows) != expectedPerGroup[code] || len(gs.Rows) != len(gs2.Rows) {
				t.Fatalf("group %s rows len = %d, want %d", code, len(gs.Rows), expectedPerGroup[code])
			}
			for i, row := range gs.Rows {
				if row.Position != i+1 {
					t.Fatalf("group %s row[%d].Position = %d, want %d", code, i, row.Position, i+1)
				}
				if row.TeamID != gs2.Rows[i].TeamID || row.Points != gs2.Rows[i].Points {
					t.Fatalf("non-deterministic row in %s", code)
				}
			}
			for _, tie := range gs.UnresolvedTieGroups {
				if len(tie) < 2 {
					t.Fatalf("invalid unresolved tie group len %d", len(tie))
				}
			}
		}
	})
}

func FuzzBracket(f *testing.F) {
	f.Add([]byte{1, 2, 0, 1, 10, 5, 2})
	f.Add([]byte{2, 2, 0, 0, 9, 6, 3, 1})
	f.Add([]byte{3, 2, 2, 1, 9, 8, 7, 6})
	f.Add([]byte{4, 4, 0, 1, 9, 6, 3, 0})
	f.Add([]byte{})

	planner := BracketPlanner{}
	f.Fuzz(func(t *testing.T, data []byte) {
		readByte := func(idx int) byte {
			if idx < len(data) {
				return data[idx]
			}
			return 0
		}

		groupsCount := int(readByte(0)%6) + 1
		qualPerGroup := int(readByte(1)%4) + 1
		extraBest := int(readByte(2) % 4)
		hasThird := (readByte(3) & 1) == 1

		rules := DefaultRules()
		rules.GroupsCount = groupsCount
		rules.QualifiersPerGroup = qualPerGroup
		rules.ExtraBestQualifiers = extraBest
		rules.HasThirdPlaceMatch = hasThird

		groupSize := qualPerGroup + 1
		standings := make(map[string]GroupStandings, groupsCount)
		expectedQualified := make(map[int64]struct{})
		extraRows := make([]StandingRow, 0)
		teamID := int64(1)
		bIdx := 4

		for g := 0; g < groupsCount; g++ {
			code := string(rune('A' + g))
			rows := make([]StandingRow, 0, groupSize)
			for pos := 1; pos <= groupSize; pos++ {
				pts := int(readByte(bIdx)%12) + (groupSize-pos)*3
				bIdx++
				qual := pos <= qualPerGroup
				if qual {
					expectedQualified[teamID] = struct{}{}
				}
				row := StandingRow{
					Position:       pos,
					TeamID:         teamID,
					TeamName:       fmt.Sprintf("T%d", teamID),
					PrimaryColor:   "#2563eb",
					GroupCode:      code,
					Points:         pts,
					Played:         groupSize - 1,
					Wins:           pts / 3,
					GoalsFor:       pts + 1,
					GoalsAgainst:   pos,
					GoalDifference: pts + 1 - pos,
					Qualifies:      qual,
				}
				rows = append(rows, row)
				if pos == qualPerGroup+1 {
					extraRows = append(extraRows, row)
				}
				teamID++
			}
			standings[code] = GroupStandings{
				GroupCode:        code,
				Rows:             rows,
				AllGamesFinished: true,
			}
		}

		if extraBest > 0 && len(extraRows) > 0 {
			sortRowsByCampaign(extraRows)
			for i := 0; i < min(extraBest, len(extraRows)); i++ {
				picked := extraRows[i]
				expectedQualified[picked.TeamID] = struct{}{}
				gs := standings[picked.GroupCode]
				for idx := range gs.Rows {
					if gs.Rows[idx].TeamID == picked.TeamID {
						gs.Rows[idx].Qualifies = true
					}
				}
				standings[picked.GroupCode] = gs
			}
		}

		slots, err := planner.BuildKnockoutSlots(rules, standings)
		if err != nil {
			return
		}

		if err := ValidateKnockoutSlots(slots); err != nil {
			t.Fatalf("BuildKnockoutSlots returned invalid bracket: %v", err)
		}

		totalQual := len(expectedQualified)
		bracketSize := 16
		switch {
		case totalQual <= 2:
			bracketSize = 2
		case totalQual <= 4:
			bracketSize = 4
		case totalQual <= 8:
			bracketSize = 8
		}
		wantPhases := len(phasesForBracketSize(bracketSize))
		if hasThird && bracketSize >= 4 {
			wantPhases++
		}

		seenPhases := make(map[GamePhase]struct{})
		seenSlots := make(map[string]struct{})
		round1Teams := make(map[int64]int)
		for _, s := range slots {
			seenPhases[s.Phase] = struct{}{}
			if _, dup := seenSlots[s.SlotKey]; dup {
				t.Fatalf("duplicate slot_key %q", s.SlotKey)
			}
			seenSlots[s.SlotKey] = struct{}{}
			if s.RoundNumber == 1 {
				if s.HomeTeamID != nil {
					round1Teams[*s.HomeTeamID]++
				}
				if s.AwayTeamID != nil {
					round1Teams[*s.AwayTeamID]++
				}
			}
		}
		if len(seenPhases) != wantPhases {
			t.Fatalf("phases = %d, want %d (bracketSize=%d third=%v)", len(seenPhases), wantPhases, bracketSize, hasThird)
		}
		if len(round1Teams) != totalQual {
			t.Fatalf("round1 unique teams = %d, want %d", len(round1Teams), totalQual)
		}
		for tid, count := range round1Teams {
			if count != 1 {
				t.Fatalf("team %d appeared %d times in round 1", tid, count)
			}
			if _, ok := expectedQualified[tid]; !ok {
				t.Fatalf("unqualified team %d in round 1", tid)
			}
		}

		slots2, err2 := planner.BuildKnockoutSlots(rules, standings)
		if err2 != nil || len(slots2) != len(slots) {
			t.Fatalf("BuildKnockoutSlots not deterministic")
		}
	})
}

func FuzzRulesJSON(f *testing.F) {
	f.Add([]byte(`{}`))
	f.Add([]byte(`null`))
	f.Add([]byte(`{"groups_count":4,"qualifiers_per_group":2,"group_tie_mode":"overtime_shootout"}`))
	f.Add([]byte(`{"groupsCount":"3","doubleRoundRobin":true,"tieBreakOrder":["points","wins"]}`))
	f.Add([]byte(`{"groups_count":"not-a-number"}`))
	f.Add([]byte(`[]`))
	f.Add([]byte(`{"tie_break_order":["points","points"]}`))

	f.Fuzz(func(t *testing.T, raw []byte) {
		var r Rules
		err := json.Unmarshal(raw, &r)
		if err != nil {
			return
		}
		_ = r.Validate()
		encoded, err := json.Marshal(r)
		if err != nil {
			t.Fatalf("Marshal failed after successful Unmarshal: %v", err)
		}
		var r2 Rules
		if err := json.Unmarshal(encoded, &r2); err != nil {
			t.Fatalf("round-trip Unmarshal failed: %v", err)
		}
		encoded2, err := json.Marshal(r2)
		if err != nil {
			t.Fatalf("round-trip Marshal failed: %v", err)
		}
		if string(encoded) != string(encoded2) {
			t.Fatalf("round-trip mismatch:\n1: %s\n2: %s", string(encoded), string(encoded2))
		}
	})
}

func FuzzAdvance(f *testing.F) {
	f.Add([]byte{1, 1, 0, 1, 0, 1, 0, 1})
	f.Add([]byte{2, 0, 1, 0, 1, 0, 1, 0, 1})
	f.Add([]byte{3, 1, 1, 1, 0, 0, 1, 1, 0, 1, 0, 1, 0, 1, 0, 1})
	f.Add([]byte{})

	planner := BracketPlanner{}
	f.Fuzz(func(t *testing.T, data []byte) {
		readByte := func(idx int) byte {
			if idx < len(data) {
				return data[idx]
			}
			return 0
		}

		// Bracket sizes: 0->2 (1x2), 1->4 (2x2), 2->8 (4x2), 3->16 (4x4)
		mode := readByte(0) % 4
		hasThird := (readByte(1) & 1) == 1

		var rules Rules
		switch mode {
		case 0:
			rules = DefaultRules()
			rules.GroupsCount = 1
			rules.QualifiersPerGroup = 2
			rules.HasThirdPlaceMatch = hasThird
		case 1:
			rules = DefaultRules()
			rules.GroupsCount = 2
			rules.QualifiersPerGroup = 2
			rules.HasThirdPlaceMatch = hasThird
		case 2:
			rules = DefaultRules()
			rules.GroupsCount = 4
			rules.QualifiersPerGroup = 2
			rules.HasThirdPlaceMatch = hasThird
		default:
			rules = DefaultRules()
			rules.GroupsCount = 4
			rules.QualifiersPerGroup = 4
			rules.HasThirdPlaceMatch = hasThird
		}

		standings := make(map[string]GroupStandings, rules.GroupsCount)
		tid := int64(1)
		for g := 0; g < rules.GroupsCount; g++ {
			code := string(rune('A' + g))
			rows := make([]StandingRow, 0, rules.QualifiersPerGroup)
			for p := 1; p <= rules.QualifiersPerGroup; p++ {
				rows = append(rows, StandingRow{
					Position:     p,
					TeamID:       tid,
					TeamName:     fmt.Sprintf("T%d", tid),
					PrimaryColor: "#2563eb",
					GroupCode:    code,
					Points:       10 - p,
					Qualifies:    true,
				})
				tid++
			}
			standings[code] = GroupStandings{GroupCode: code, Rows: rows, AllGamesFinished: true}
		}

		slots, err := planner.BuildKnockoutSlots(rules, standings)
		if err != nil {
			t.Fatalf("BuildKnockoutSlots failed: %v", err)
		}
		slots, err = ResolveByes(slots)
		if err != nil {
			t.Fatalf("ResolveByes failed: %v", err)
		}

		maxRound := 0
		for _, s := range slots {
			if s.RoundNumber > maxRound {
				maxRound = s.RoundNumber
			}
		}

		bIdx := 2
		for r := 1; r <= maxRound; r++ {
			for i := 0; i < len(slots); i++ {
				s := slots[i]
				if s.RoundNumber != r || s.IsBye || s.HomeTeamID == nil || s.AwayTeamID == nil {
					continue
				}
				homeWins := (readByte(bIdx) & 1) == 0
				bIdx++
				winner := *s.HomeTeamID
				loser := *s.AwayTeamID
				if !homeWins {
					winner = *s.AwayTeamID
					loser = *s.HomeTeamID
				}

				next, err := AdvanceKnockout(slots, s.SlotKey, winner, &loser)
				if err != nil {
					t.Fatalf("AdvanceKnockout(%s) failed: %v", s.SlotKey, err)
				}
				winnerSrc := "winner:" + s.SlotKey
				loserSrc := "loser:" + s.SlotKey
				for _, ns := range next {
					if ns.HomeSource == winnerSrc && (ns.HomeTeamID == nil || *ns.HomeTeamID != winner) {
						t.Fatalf("winner did not advance to home of %s", ns.SlotKey)
					}
					if ns.AwaySource == winnerSrc && (ns.AwayTeamID == nil || *ns.AwayTeamID != winner) {
						t.Fatalf("winner did not advance to away of %s", ns.SlotKey)
					}
					if ns.HomeSource == loserSrc && (ns.HomeTeamID == nil || *ns.HomeTeamID != loser) {
						t.Fatalf("loser did not advance to home of %s", ns.SlotKey)
					}
					if ns.AwaySource == loserSrc && (ns.AwayTeamID == nil || *ns.AwayTeamID != loser) {
						t.Fatalf("loser did not advance to away of %s", ns.SlotKey)
					}
				}
				slots = next
			}
		}

		if err := ValidateKnockoutSlots(slots); err != nil {
			t.Fatalf("final bracket invalid: %v", err)
		}
	})
}

func FuzzBracketDuplicateTeams(f *testing.F) {
	f.Add([]byte{0, 1, 2, 1})
	f.Add([]byte{1, 2, 1, 0})
	f.Add([]byte{2, 1, 2, 1})
	f.Add([]byte{3, 1, 1, 0})
	f.Add([]byte{4, 2, 2, 1})
	f.Add([]byte{5, 1, 1, 0})

	planner := BracketPlanner{}
	f.Fuzz(func(t *testing.T, data []byte) {
		readByte := func(idx int) byte {
			if idx < len(data) {
				return data[idx]
			}
			return 0
		}

		mode := readByte(0) % 6
		rules := DefaultRules()
		rules.GroupsCount = 2
		rules.QualifiersPerGroup = 2
		rules.ExtraBestQualifiers = 0

		row := func(pos int, tid int64, code string, qual bool) StandingRow {
			return StandingRow{
				Position:     pos,
				TeamID:       tid,
				TeamName:     fmt.Sprintf("T%d", tid),
				PrimaryColor: "#2563eb",
				GroupCode:    code,
				Points:       9 - pos,
				Qualifies:    qual,
			}
		}

		dupID := int64(readByte(1)%2) + 101
		rowsA := []StandingRow{row(1, 101, "A", true), row(2, 102, "A", true)}
		rowsB := []StandingRow{row(1, 201, "B", true), row(2, 202, "B", true)}

		switch mode {
		case 0:
			// Same team across two groups (qualified or eliminated extra row)
			if readByte(2)&1 == 0 {
				rowsB[1] = row(2, dupID, "B", true)
			} else {
				rowsB = append(rowsB, row(3, dupID, "B", false))
			}
		case 1:
			// Same team repeated inside the same group
			rowsA[1] = row(2, 101, "A", true)
		case 2:
			// Repeated position in group
			rowsA[1] = row(1, 102, "A", true)
		case 3:
			// Position <= 0
			rowsA[0] = row(0, 101, "A", true)
		case 4:
			// TeamID <= 0 (including eliminated row)
			if readByte(2)&1 == 0 {
				rowsA[0] = row(1, 0, "A", true)
			} else {
				rowsA = append(rowsA, row(3, -int64(readByte(3)%5), "A", false))
			}
		case 5:
			// StandingRow.GroupCode mismatches map key
			rowsA[0] = row(1, 101, "B", true)
		}

		standings := map[string]GroupStandings{
			"A": {GroupCode: "A", AllGamesFinished: true, Rows: rowsA},
			"B": {GroupCode: "B", AllGamesFinished: true, Rows: rowsB},
		}

		slots, err := planner.BuildKnockoutSlots(rules, standings)
		if !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("mode %d: err=%v, want ErrInvalidInput (slots=%v)", mode, err, slots)
		}
		if slots != nil {
			t.Fatalf("mode %d: expected nil slots on error, got %v", mode, slots)
		}
		if err := ValidateBracketPreconditions(ChampionshipStatusGroupStage, rules, standings, nil, false); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("mode %d: ValidateBracketPreconditions err=%v, want ErrInvalidInput", mode, err)
		}
	})
}
