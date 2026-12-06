package championships

import (
	"errors"
	"fmt"
	"slices"
	"testing"
)

type errReader struct{}

func (errReader) Read([]byte) (int, error) {
	return 0, errors.New("entropy failure")
}

func TestGroupDrawPlanner(t *testing.T) {
	planner := GroupDrawPlanner{}

	t.Run("RandomSeededDraw_with_pots_and_snake_draft", func(t *testing.T) {
		pot1, pot2, pot3 := 1, 2, 3
		teams := []Team{
			{ID: 1, Name: "C1", SeedPot: &pot1},
			{ID: 2, Name: "C2", SeedPot: &pot1},
			{ID: 3, Name: "P2A", SeedPot: &pot2},
			{ID: 4, Name: "P2B", SeedPot: &pot2},
			{ID: 5, Name: "P3A", SeedPot: &pot3},
			{ID: 6, Name: "P3B", SeedPot: &pot3},
		}

		// Ported from TournamentEngineLifecycleTest:
		// "sorteia grupos com potes, gera turno e returno sem duplicatas invertidas..."
		groups, order, err := planner.RandomSeededDraw(teams, 2, nil)
		if err != nil {
			t.Fatalf("RandomSeededDraw failed: %v", err)
		}
		if !slices.Equal(order, []string{"A", "B"}) {
			t.Fatalf("order = %v, want [A B]", order)
		}
		if len(groups["A"]) != 3 || len(groups["B"]) != 3 {
			t.Fatalf("group sizes = (%d, %d), want (3, 3)", len(groups["A"]), len(groups["B"]))
		}

		groupOf := map[int64]string{}
		for code, list := range groups {
			for _, team := range list {
				groupOf[team.ID] = code
			}
		}
		if groupOf[1] == groupOf[2] {
			t.Errorf("pot 1 teams ended up in same group %s", groupOf[1])
		}
		if groupOf[3] == groupOf[4] {
			t.Errorf("pot 2 teams ended up in same group %s", groupOf[3])
		}
		if groupOf[5] == groupOf[6] {
			t.Errorf("pot 3 teams ended up in same group %s", groupOf[5])
		}
	})

	t.Run("RandomSeededDraw_errors_and_no_panic", func(t *testing.T) {
		teams := []Team{{ID: 1, Name: "T1"}, {ID: 2, Name: "T2"}}

		if _, _, err := planner.RandomSeededDraw(teams, 0, nil); !errors.Is(err, ErrGroupDraw) {
			t.Fatalf("groupsCount=0 err=%v", err)
		}
		if _, _, err := planner.RandomSeededDraw(teams, 27, nil); !errors.Is(err, ErrGroupDraw) {
			t.Fatalf("groupsCount=27 err=%v", err)
		}
		if _, _, err := planner.RandomSeededDraw(nil, 2, nil); !errors.Is(err, ErrGroupDraw) {
			t.Fatalf("empty teams err=%v", err)
		}
		if _, _, err := planner.RandomSeededDraw(teams, 1, func(min, max int) int { return max + 1 }); !errors.Is(err, ErrRandomSource) {
			t.Fatalf("out-of-range rnd err=%v", err)
		}

		orig := cryptoRandReader
		cryptoRandReader = errReader{}
		defer func() { cryptoRandReader = orig }()
		if _, _, err := planner.RandomSeededDraw(teams, 1, nil); !errors.Is(err, ErrRandomSource) {
			t.Fatalf("cryptoRandReader failure err=%v", err)
		}
	})

	t.Run("BuildRoundRobinFixtures_single_and_double_determinism", func(t *testing.T) {
		teams := []Team{
			{ID: 10, Name: "T10"},
			{ID: 20, Name: "T20"},
			{ID: 30, Name: "T30"},
		}
		fixtures, err := planner.BuildRoundRobinFixtures("A", teams, true)
		if err != nil {
			t.Fatalf("BuildRoundRobinFixtures failed: %v", err)
		}
		if len(fixtures) != 6 {
			t.Fatalf("fixtures len = %d, want 6", len(fixtures))
		}

		leg1BySlot := map[string]GroupFixture{}
		leg2BySlot := map[string]GroupFixture{}
		for _, f := range fixtures {
			if f.LegNumber == 1 {
				leg1BySlot[f.SlotKey] = f
			} else {
				leg2BySlot[f.SlotKey] = f
			}
		}
		if len(leg1BySlot) != 3 || len(leg2BySlot) != 3 {
			t.Fatalf("leg counts = (%d, %d), want (3, 3)", len(leg1BySlot), len(leg2BySlot))
		}
		for slot, l1 := range leg1BySlot {
			minID := min(l1.HomeTeamID, l1.AwayTeamID)
			maxID := max(l1.HomeTeamID, l1.AwayTeamID)
			wantL1 := fmt.Sprintf("G-A-L1-%d-%d", minID, maxID)
			if slot != wantL1 {
				t.Errorf("L1 slot_key = %q, want %q", slot, wantL1)
			}
			wantL2 := fmt.Sprintf("G-A-L2-%d-%d", minID, maxID)
			l2, ok := leg2BySlot[wantL2]
			if !ok {
				t.Fatalf("missing leg 2 slot %q", wantL2)
			}
			if l2.HomeTeamID != l1.AwayTeamID || l2.AwayTeamID != l1.HomeTeamID {
				t.Errorf("leg 2 %q did not swap home/away: L1=(%d,%d) L2=(%d,%d)", wantL2, l1.HomeTeamID, l1.AwayTeamID, l2.HomeTeamID, l2.AwayTeamID)
			}
		}
	})

	t.Run("PlanGroupDraw_minTeams_idempotency_redraw_and_locks", func(t *testing.T) {
		rules := DefaultRules()
		rules.GroupsCount = 2
		rules.QualifiersPerGroup = 2

		teams3 := []Team{{ID: 1}, {ID: 2}, {ID: 3}}
		_, err := planner.PlanGroupDraw(rules, teams3, DrawState{Status: ChampionshipStatusDraft}, DrawOptions{}, nil)
		if !errors.Is(err, ErrGroupDraw) || err.Error() != "O sorteio exige pelo menos 4 equipes inscritas para 2 grupo(s)." {
			t.Fatalf("3 teams err = %v", err)
		}

		o1, o2 := 1, 2
		teams4 := []Team{
			{ID: 1, GroupCode: "A", GroupDrawOrder: &o1},
			{ID: 2, GroupCode: "A", GroupDrawOrder: &o2},
			{ID: 3, GroupCode: "B", GroupDrawOrder: &o1},
			{ID: 4, GroupCode: "B", GroupDrawOrder: &o2},
		}
		existingGames := []Game{{Phase: GamePhaseGroup, Status: GameStatusScheduled}}
		stateDrawn := DrawState{Status: ChampionshipStatusGroupStage, ExistingGames: existingGames}

		// Idempotent when redraw=false and explicit matches current assignment
		planNoOp, err := planner.PlanGroupDraw(rules, teams4, stateDrawn, DrawOptions{
			Redraw:         false,
			ExplicitGroups: map[string][]int64{"A": {1, 2}, "B": {3, 4}},
		}, nil)
		if err != nil || !planNoOp.NoOp {
			t.Fatalf("expected NoOp plan, got plan=%+v err=%v", planNoOp, err)
		}

		// Different explicit assignment with redraw=false is rejected
		_, err = planner.PlanGroupDraw(rules, teams4, stateDrawn, DrawOptions{
			Redraw:         false,
			ExplicitGroups: map[string][]int64{"A": {1, 3}, "B": {2, 4}},
		}, nil)
		if !errors.Is(err, ErrGroupDraw) || err.Error() != "Os grupos já foram sorteados. Confirme a opção de refazer sorteio e informe o motivo." {
			t.Fatalf("different explicit without redraw err = %v", err)
		}

		// Redraw without reason is rejected
		_, err = planner.PlanGroupDraw(rules, teams4, stateDrawn, DrawOptions{Redraw: true, Reason: "   "}, nil)
		if !errors.Is(err, ErrGroupDraw) || err.Error() != "Informe o motivo para refazer o sorteio dos grupos." {
			t.Fatalf("redraw without reason err = %v", err)
		}

		// Redraw with valid reason before games start succeeds with ShouldResetOld=true
		planRedraw, err := planner.PlanGroupDraw(rules, teams4, stateDrawn, DrawOptions{Redraw: true, Reason: "Novo sorteio"}, nil)
		if err != nil || planRedraw.NoOp || !planRedraw.ShouldResetOld {
			t.Fatalf("expected valid redraw plan, got %+v err=%v", planRedraw, err)
		}

		// Redraw blocked once a game is live
		stateLive := DrawState{
			Status:        ChampionshipStatusGroupStage,
			ExistingGames: []Game{{Phase: GamePhaseGroup, Status: GameStatusLive}},
		}
		_, err = planner.PlanGroupDraw(rules, teams4, stateLive, DrawOptions{Redraw: true, Reason: "Tentativa"}, nil)
		if !errors.Is(err, ErrGroupDraw) || err.Error() != "Não é possível refazer o sorteio após o início dos jogos." {
			t.Fatalf("redraw after start err = %v", err)
		}

		// Unbalanced explicit groups where minGroupSize < qualifiersPerGroup (1 team vs 3 teams when qualifiersPerGroup=2)
		_, err = planner.PlanGroupDraw(rules, teams4, DrawState{Status: ChampionshipStatusDraft}, DrawOptions{
			ExplicitGroups: map[string][]int64{"A": {1}, "B": {2, 3, 4}},
		}, nil)
		if !errors.Is(err, ErrGroupDraw) || err.Error() != "O número de classificados por grupo excede o tamanho do menor grupo." {
			t.Fatalf("minGroupSize err = %v", err)
		}
	})

	t.Run("CurrentGroupMap_and_MatchesCurrentAssignment", func(t *testing.T) {
		o1, o2 := 1, 2
		teams := []Team{
			{ID: 5, GroupCode: "B", GroupDrawOrder: &o2},
			{ID: 3, GroupCode: "B", GroupDrawOrder: &o1},
			{ID: 2, GroupCode: "A", GroupDrawOrder: &o2},
			{ID: 1, GroupCode: "A", GroupDrawOrder: &o1},
			{ID: 9, GroupCode: ""},
		}
		got := planner.CurrentGroupMap(teams)
		if !slices.Equal(got["A"], []int64{1, 2}) || !slices.Equal(got["B"], []int64{3, 5}) || len(got) != 2 {
			t.Fatalf("CurrentGroupMap = %v", got)
		}
		if !planner.MatchesCurrentAssignment(teams, map[string][]int64{"A": {1, 2}, "B": {3, 5}}) {
			t.Fatal("expected MatchesCurrentAssignment true")
		}
		if planner.MatchesCurrentAssignment(teams, map[string][]int64{"A": {2, 1}, "B": {3, 5}}) {
			t.Fatal("expected MatchesCurrentAssignment false for reordered IDs")
		}
	})
}

func TestGroupDrawPlannerBoundaryMutants(t *testing.T) {
	planner := GroupDrawPlanner{}

	makeTeams := func(n int) []Team {
		out := make([]Team, n)
		for i := range out {
			out[i] = Team{ID: int64(i + 1), Name: fmt.Sprintf("T%d", i+1)}
		}
		return out
	}

	t.Run("g06_minRequiredTeams_max_of_2g_and_totalQualifiers", func(t *testing.T) {
		// Case 1: groupsCount*2 dominates (4*2=8 > 4*1+0=4)
		r1 := DefaultRules()
		r1.GroupsCount = 4
		r1.QualifiersPerGroup = 1
		r1.ExtraBestQualifiers = 0
		if _, err := planner.PlanGroupDraw(r1, makeTeams(7), DrawState{Status: ChampionshipStatusDraft}, DrawOptions{}, nil); !errors.Is(err, ErrGroupDraw) {
			t.Fatalf("7 teams for 4 groups err=%v, want ErrGroupDraw", err)
		}
		if _, err := planner.PlanGroupDraw(r1, makeTeams(8), DrawState{Status: ChampionshipStatusDraft}, DrawOptions{}, nil); err != nil {
			t.Fatalf("8 teams for 4 groups unexpected err=%v", err)
		}

		// Case 2: TotalQualifiers dominates (2*2+2=6 > 2*2=4)
		r2 := DefaultRules()
		r2.GroupsCount = 2
		r2.QualifiersPerGroup = 2
		r2.ExtraBestQualifiers = 2
		if _, err := planner.PlanGroupDraw(r2, makeTeams(5), DrawState{Status: ChampionshipStatusDraft}, DrawOptions{}, nil); !errors.Is(err, ErrGroupDraw) {
			t.Fatalf("5 teams when totalQualifiers=6 err=%v, want ErrGroupDraw", err)
		}
		if _, err := planner.PlanGroupDraw(r2, makeTeams(6), DrawState{Status: ChampionshipStatusDraft}, DrawOptions{}, nil); err != nil {
			t.Fatalf("6 teams when totalQualifiers=6 unexpected err=%v", err)
		}

		// Case 3: TotalQualifiers dominates (2*3+1=7 > 2*2=4)
		r3 := DefaultRules()
		r3.GroupsCount = 2
		r3.QualifiersPerGroup = 3
		r3.ExtraBestQualifiers = 1
		if _, err := planner.PlanGroupDraw(r3, makeTeams(6), DrawState{Status: ChampionshipStatusDraft}, DrawOptions{}, nil); !errors.Is(err, ErrGroupDraw) {
			t.Fatalf("6 teams when totalQualifiers=7 err=%v, want ErrGroupDraw", err)
		}
		if _, err := planner.PlanGroupDraw(r3, makeTeams(7), DrawState{Status: ChampionshipStatusDraft}, DrawOptions{}, nil); err != nil {
			t.Fatalf("7 teams when totalQualifiers=7 unexpected err=%v", err)
		}
	})

	t.Run("g08_qualifiersPerGroup_vs_minGroupSize_and_minGroupSize_lt_2", func(t *testing.T) {
		r3 := DefaultRules()
		r3.GroupsCount = 2
		r3.QualifiersPerGroup = 3

		// minGroupSize=2 < QualifiersPerGroup=3 -> ErrGroupDraw
		_, err := planner.PlanGroupDraw(r3, makeTeams(6), DrawState{Status: ChampionshipStatusDraft}, DrawOptions{
			ExplicitGroups: map[string][]int64{"A": {1, 2}, "B": {3, 4, 5, 6}},
		}, nil)
		if !errors.Is(err, ErrGroupDraw) {
			t.Fatalf("minGroupSize=2 < 3 err=%v, want ErrGroupDraw", err)
		}

		// minGroupSize=3 == QualifiersPerGroup=3 -> ok
		if _, err := planner.PlanGroupDraw(r3, makeTeams(6), DrawState{Status: ChampionshipStatusDraft}, DrawOptions{
			ExplicitGroups: map[string][]int64{"A": {1, 2, 3}, "B": {4, 5, 6}},
		}, nil); err != nil {
			t.Fatalf("minGroupSize=3 == 3 unexpected err=%v", err)
		}

		// minGroupSize=1 < 2 even when QualifiersPerGroup=1 -> ErrGroupDraw
		r1 := DefaultRules()
		r1.GroupsCount = 2
		r1.QualifiersPerGroup = 1
		_, err = planner.PlanGroupDraw(r1, makeTeams(4), DrawState{Status: ChampionshipStatusDraft}, DrawOptions{
			ExplicitGroups: map[string][]int64{"A": {1}, "B": {2, 3, 4}},
		}, nil)
		if !errors.Is(err, ErrGroupDraw) {
			t.Fatalf("minGroupSize=1 < 2 err=%v, want ErrGroupDraw", err)
		}
	})

	t.Run("g10_RandomSeededDraw_group_size_ceiling_16_per_group", func(t *testing.T) {
		cases := []struct {
			groups int
			okN    int
			badN   int
		}{
			{1, 16, 17},
			{2, 32, 33},
			{3, 48, 49},
		}
		for _, tc := range cases {
			if _, _, err := planner.RandomSeededDraw(makeTeams(tc.okN), tc.groups, nil); err != nil {
				t.Fatalf("RandomSeededDraw(%d teams, %d groups) unexpected err=%v", tc.okN, tc.groups, err)
			}
			if _, _, err := planner.RandomSeededDraw(makeTeams(tc.badN), tc.groups, nil); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("RandomSeededDraw(%d teams, %d groups) err=%v, want ErrInvalidInput", tc.badN, tc.groups, err)
			}
		}
	})

	t.Run("g09b_hasGroupGame_even_when_status_is_draft", func(t *testing.T) {
		rules := DefaultRules()
		rules.GroupsCount = 2
		rules.QualifiersPerGroup = 2

		o1, o2 := 1, 2
		teams := []Team{
			{ID: 1, GroupCode: "A", GroupDrawOrder: &o1},
			{ID: 2, GroupCode: "A", GroupDrawOrder: &o2},
			{ID: 3, GroupCode: "B", GroupDrawOrder: &o1},
			{ID: 4, GroupCode: "B", GroupDrawOrder: &o2},
		}

		draftWithGames := DrawState{
			Status:        ChampionshipStatusDraft,
			ExistingGames: []Game{{Phase: GamePhaseGroup, Status: GameStatusScheduled}},
		}

		// Redraw=false and nil explicit -> NoOp because hasGroupGame marks isAlreadyDrawn
		noOp, err := planner.PlanGroupDraw(rules, teams, draftWithGames, DrawOptions{Redraw: false}, nil)
		if err != nil || !noOp.NoOp {
			t.Fatalf("expected NoOp when draft has group games, got %+v err=%v", noOp, err)
		}

		// Redraw=false with different explicit -> ErrGroupDraw (already drawn)
		if _, err := planner.PlanGroupDraw(rules, teams, draftWithGames, DrawOptions{
			Redraw:         false,
			ExplicitGroups: map[string][]int64{"A": {1, 3}, "B": {2, 4}},
		}, nil); !errors.Is(err, ErrGroupDraw) {
			t.Fatalf("different explicit in draft with group games err=%v, want ErrGroupDraw", err)
		}

		// Redraw=true while status is still Draft -> blocked (cannot redraw unless GroupStage)
		if _, err := planner.PlanGroupDraw(rules, teams, draftWithGames, DrawOptions{Redraw: true, Reason: "Refazer"}, nil); !errors.Is(err, ErrGroupDraw) {
			t.Fatalf("redraw in draft with group games err=%v, want ErrGroupDraw", err)
		}

		// Knockout game present blocks redraw even if all games are scheduled
		groupStageWithKO := DrawState{
			Status: ChampionshipStatusGroupStage,
			ExistingGames: []Game{
				{Phase: GamePhaseGroup, Status: GameStatusScheduled},
				{Phase: GamePhaseFinal, Status: GameStatusScheduled},
			},
		}
		if _, err := planner.PlanGroupDraw(rules, teams, groupStageWithKO, DrawOptions{Redraw: true, Reason: "Refazer"}, nil); !errors.Is(err, ErrGroupDraw) {
			t.Fatalf("redraw with knockout game err=%v, want ErrGroupDraw", err)
		}
	})
}
