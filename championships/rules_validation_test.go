package championships

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
)

func TestRulesBoundsAndScoringValidation(t *testing.T) {
	boundCases := []struct {
		name   string
		mutate func(*Rules, int)
		minVal int
		maxVal int
	}{
		{"points_win", func(r *Rules, v int) { r.PointsWin = v }, 0, 10},
		{"points_draw", func(r *Rules, v int) { r.PointsDraw = v }, 0, 10},
		{"points_loss", func(r *Rules, v int) { r.PointsLoss = v }, 0, 10},
		{"points_overtime_win", func(r *Rules, v int) { r.PointsOvertimeWin = v }, 0, 10},
		{"points_overtime_loss", func(r *Rules, v int) { r.PointsOvertimeLoss = v }, 0, 10},
		{"period_minutes", func(r *Rules, v int) { r.PeriodMinutes = v }, 1, 120},
		{"periods_count", func(r *Rules, v int) { r.PeriodsCount = v }, 1, 6},
		{"overtime_minutes", func(r *Rules, v int) { r.OvertimeMinutes = v }, 1, 60},
		{"rest_seconds", func(r *Rules, v int) { r.RestSeconds = v }, 0, 3600},
		{"countdown_seconds", func(r *Rules, v int) { r.CountdownSeconds = v }, 0, 120},
	}

	for _, tc := range boundCases {
		t.Run(tc.name, func(t *testing.T) {
			below := DefaultRules()
			tc.mutate(&below, tc.minVal-1)
			if err := below.Validate(); !errors.Is(err, ErrInvalidRules) {
				t.Fatalf("%s=%d: Validate() err = %v, want ErrInvalidRules", tc.name, tc.minVal-1, err)
			}

			atMin := DefaultRules()
			tc.mutate(&atMin, tc.minVal)
			if err := atMin.Validate(); err != nil {
				t.Fatalf("%s=%d: Validate() unexpected err = %v", tc.name, tc.minVal, err)
			}

			atMax := DefaultRules()
			tc.mutate(&atMax, tc.maxVal)
			if err := atMax.Validate(); err != nil {
				t.Fatalf("%s=%d: Validate() unexpected err = %v", tc.name, tc.maxVal, err)
			}

			above := DefaultRules()
			tc.mutate(&above, tc.maxVal+1)
			if err := above.Validate(); !errors.Is(err, ErrInvalidRules) {
				t.Fatalf("%s=%d: Validate() err = %v, want ErrInvalidRules", tc.name, tc.maxVal+1, err)
			}
		})
	}

	t.Run("ValidateScoring_and_Calculate_reject_overflow_and_out_of_range_points", func(t *testing.T) {
		calc := StandingsCalculator{}
		teams := []Team{
			makeTestTeam(1, "A1", "A", 1),
			makeTestTeam(2, "A2", "A", 2),
		}
		games := []Game{
			makeTestGroupGame(1, 2, 3, 1, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(2, 1, 0, 2, "A", GameStatusFinished, false, false, 0, 0),
		}

		// Overflow attempt: MaxInt64 - 1 with 2 wins would wrap to negative without ValidateScoring.
		overflowRules := DefaultRules()
		overflowRules.GroupsCount = 1
		overflowRules.QualifiersPerGroup = 1
		overflowRules.PointsWin = int(math.MaxInt64 - 1)

		if err := overflowRules.ValidateScoring(); !errors.Is(err, ErrInvalidRules) {
			t.Fatalf("ValidateScoring overflow err = %v, want ErrInvalidRules", err)
		}
		res, order, err := calc.Calculate(overflowRules, teams, games, nil)
		if !errors.Is(err, ErrInvalidRules) {
			t.Fatalf("Calculate overflow err = %v, want ErrInvalidRules", err)
		}
		if res != nil || order != nil {
			t.Fatalf("expected nil standings on error, got res=%v order=%v", res, order)
		}

		// Each of the 5 point fields out of [0, 10] is rejected by Calculate (not just Validate).
		pointMutators := []struct {
			name   string
			mutate func(*Rules, int)
		}{
			{"points_win", func(r *Rules, v int) { r.PointsWin = v }},
			{"points_draw", func(r *Rules, v int) { r.PointsDraw = v }},
			{"points_loss", func(r *Rules, v int) { r.PointsLoss = v }},
			{"points_overtime_win", func(r *Rules, v int) { r.PointsOvertimeWin = v }},
			{"points_overtime_loss", func(r *Rules, v int) { r.PointsOvertimeLoss = v }},
		}
		for _, pm := range pointMutators {
			for _, badVal := range []int{-1, 11} {
				r := DefaultRules()
				r.GroupsCount = 1
				r.QualifiersPerGroup = 1
				pm.mutate(&r, badVal)
				if err := r.ValidateScoring(); !errors.Is(err, ErrInvalidRules) {
					t.Fatalf("%s=%d ValidateScoring err = %v, want ErrInvalidRules", pm.name, badVal, err)
				}
				if _, _, err := calc.Calculate(r, teams, games, nil); !errors.Is(err, ErrInvalidRules) {
					t.Fatalf("%s=%d Calculate err = %v, want ErrInvalidRules", pm.name, badVal, err)
				}
			}
		}

		// Calculate still allows non-scoring rule deviations like 1x1 qualifiers (needed by golden scenarios).
		goldenLike := DefaultRules()
		goldenLike.GroupsCount = 1
		goldenLike.QualifiersPerGroup = 1
		resOK, _, err := calc.Calculate(goldenLike, teams, games, nil)
		if err != nil {
			t.Fatalf("Calculate with 1x1 qualifiers failed: %v", err)
		}
		if resOK["A"].Rows[0].Points != 6 {
			t.Fatalf("expected 6 points, got %d", resOK["A"].Rows[0].Points)
		}
	})
}

func TestRulesStrictBoolAndIntegerFractionRejection(t *testing.T) {
	t.Run("bool_accepts_only_bool_0_1_and_string_0_1", func(t *testing.T) {
		boolFields := []string{
			"double_round_robin",
			"has_third_place_match",
			"allow_group_overtime_or_shootout",
		}
		validCases := []struct {
			raw  any
			want bool
		}{
			{true, true},
			{false, false},
			{1, true},
			{0, false},
			{int64(1), true},
			{int64(0), false},
			{float64(1), true},
			{float64(0), false},
			{"1", true},
			{"0", false},
		}
		for _, field := range boolFields {
			for _, tc := range validCases {
				r, err := RulesFromMap(map[string]any{field: tc.raw})
				if err != nil {
					t.Fatalf("RulesFromMap(%s=%#v) unexpected err: %v", field, tc.raw, err)
				}
				var got bool
				switch field {
				case "double_round_robin":
					got = r.DoubleRoundRobin
				case "has_third_place_match":
					got = r.HasThirdPlaceMatch
				case "allow_group_overtime_or_shootout":
					got = r.AllowGroupOvertimeOrShootout
				}
				if got != tc.want {
					t.Fatalf("RulesFromMap(%s=%#v) = %v, want %v", field, tc.raw, got, tc.want)
				}
			}
		}

		rejected := []any{
			"false", "true", "FALSE", "TRUE", "no", "yes", "on", "off", "2", "", " ",
			2, -1, int64(2), uint(2), 0.5, 1.5, json.Number("2"), json.Number("1.0"),
		}
		for _, field := range boolFields {
			for _, bad := range rejected {
				_, err := RulesFromMap(map[string]any{field: bad})
				if !errors.Is(err, ErrInvalidRules) {
					t.Fatalf("RulesFromMap(%s=%#v) err=%v, want ErrInvalidRules", field, bad, err)
				}
				if !strings.Contains(err.Error(), field) {
					t.Fatalf("RulesFromMap(%s=%#v) err=%q missing field name", field, bad, err.Error())
				}
			}
		}

		// Also verify json.Unmarshal rejects string/number non-strict bools with field name.
		jsonRejected := []string{
			`{"double_round_robin":"false"}`,
			`{"double_round_robin":"true"}`,
			`{"double_round_robin":"no"}`,
			`{"double_round_robin":"on"}`,
			`{"double_round_robin":"2"}`,
			`{"double_round_robin":""}`,
			`{"double_round_robin":2}`,
			`{"has_third_place_match":"false"}`,
			`{"allow_group_overtime_or_shootout":"true"}`,
		}
		for _, raw := range jsonRejected {
			var r Rules
			err := json.Unmarshal([]byte(raw), &r)
			if !errors.Is(err, ErrInvalidRules) {
				t.Fatalf("Unmarshal(%s) err=%v, want ErrInvalidRules", raw, err)
			}
			var obj map[string]any
			_ = json.Unmarshal([]byte(raw), &obj)
			for k := range obj {
				if !strings.Contains(err.Error(), k) {
					t.Fatalf("Unmarshal(%s) err=%q missing field name %q", raw, err.Error(), k)
				}
			}
		}
	})

	t.Run("integers_accept_whole_string_and_reject_fractions_with_field_name", func(t *testing.T) {
		r, err := RulesFromMap(map[string]any{"groups_count": "5", "period_minutes": float64(15)})
		if err != nil {
			t.Fatalf("valid integer coercion failed: %v", err)
		}
		if r.GroupsCount != 5 || r.PeriodMinutes != 15 {
			t.Fatalf("unexpected values: %+v", r)
		}

		var rJSON Rules
		if err := json.Unmarshal([]byte(`{"groups_count":"5","periods_count":3}`), &rJSON); err != nil {
			t.Fatalf("Unmarshal whole string failed: %v", err)
		}
		if rJSON.GroupsCount != 5 || rJSON.PeriodsCount != 3 {
			t.Fatalf("unexpected unmarshaled ints: %+v", rJSON)
		}

		badInts := []struct {
			field string
			val   any
			json  string
		}{
			{"groups_count", 5.5, `{"groups_count":5.5}`},
			{"groups_count", "5.5", `{"groups_count":"5.5"}`},
			{"period_minutes", "5.0", `{"period_minutes":"5.0"}`},
			{"points_win", -2.5, `{"points_win":-2.5}`},
			{"overtime_minutes", float32(3.25), ``},
		}
		for _, tc := range badInts {
			_, err := RulesFromMap(map[string]any{tc.field: tc.val})
			if !errors.Is(err, ErrInvalidRules) || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("RulesFromMap(%s=%#v) err=%v, want ErrInvalidRules mentioning %s", tc.field, tc.val, err, tc.field)
			}
			if tc.json != "" {
				var out Rules
				err := json.Unmarshal([]byte(tc.json), &out)
				if !errors.Is(err, ErrInvalidRules) || !strings.Contains(err.Error(), tc.field) {
					t.Fatalf("Unmarshal(%s) err=%v, want ErrInvalidRules mentioning %s", tc.json, err, tc.field)
				}
			}
		}
	})
}

func TestValidateGamesAndAllEntryPointsRejectInvalidGames(t *testing.T) {
	validGroupGame := Game{
		ID:         1,
		Phase:      GamePhaseGroup,
		GroupCode:  "A",
		SlotKey:    "G-A-L1-1-2",
		HomeTeamID: int64Ptr(1),
		AwayTeamID: int64Ptr(2),
		Status:     GameStatusFinished,
	}
	validTeams := []Team{
		makeTestTeam(1, "T1", "A", 1),
		makeTestTeam(2, "T2", "A", 2),
		makeTestTeam(3, "T3", "B", 1),
		makeTestTeam(4, "T4", "B", 2),
	}
	rules := DefaultRules()

	t.Run("ValidateGames_direct", func(t *testing.T) {
		if err := ValidateGames([]Game{validGroupGame}); err != nil {
			t.Fatalf("ValidateGames(valid) err = %v", err)
		}

		badCases := []struct {
			name string
			game Game
			want error
		}{
			{"invalid_phase", Game{Phase: GamePhase("bogus"), Status: GameStatusScheduled}, ErrInvalidInput},
			{"invalid_status", Game{Phase: GamePhaseGroup, Status: GameStatus("paused")}, ErrInvalidInput},
			{"non_positive_home_id", Game{Phase: GamePhaseGroup, Status: GameStatusScheduled, HomeTeamID: int64Ptr(0)}, ErrInvalidInput},
			{"non_positive_away_id", Game{Phase: GamePhaseGroup, Status: GameStatusScheduled, AwayTeamID: int64Ptr(-1)}, ErrInvalidInput},
			{"non_positive_winner_id", Game{Phase: GamePhaseGroup, Status: GameStatusFinished, WinnerTeamID: int64Ptr(0)}, ErrInvalidInput},
			{"self_pairing", Game{Phase: GamePhaseGroup, Status: GameStatusScheduled, HomeTeamID: int64Ptr(5), AwayTeamID: int64Ptr(5)}, ErrSelfPairing},
			{"slot_key_too_long", Game{Phase: GamePhaseGroup, Status: GameStatusScheduled, SlotKey: strings.Repeat("K", 33)}, ErrInvalidInput},
			{"invalid_group_code", Game{Phase: GamePhaseGroup, Status: GameStatusScheduled, GroupCode: "AA"}, ErrInvalidInput},
		}
		for _, tc := range badCases {
			t.Run(tc.name, func(t *testing.T) {
				err := ValidateGames([]Game{tc.game})
				if !errors.Is(err, tc.want) {
					t.Fatalf("ValidateGames(%s) err=%v, want %v", tc.name, err, tc.want)
				}
			})
		}
	})

	invalidPhaseGame := Game{ID: 99, Phase: GamePhase("invalid_phase"), Status: GameStatusScheduled}
	invalidStatusGame := Game{ID: 100, Phase: GamePhaseFinal, Status: GameStatus("invalid_status")}

	for _, bad := range []struct {
		label string
		game  Game
	}{
		{"invalid_phase", invalidPhaseGame},
		{"invalid_status", invalidStatusGame},
	} {
		t.Run("Calculate_"+bad.label, func(t *testing.T) {
			_, _, err := StandingsCalculator{}.Calculate(rules, validTeams, []Game{bad.game}, nil)
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("Calculate(%s) err=%v, want ErrInvalidInput", bad.label, err)
			}
		})

		t.Run("ValidateBracketPreconditions_"+bad.label, func(t *testing.T) {
			st := twoGroupStandings(
				[]StandingRow{makeTestStandingRow(1, 1, "A", 3, 1, 1, 1, 0, true), makeTestStandingRow(2, 2, "A", 0, 0, -1, 0, 1, true)},
				[]StandingRow{makeTestStandingRow(1, 3, "B", 3, 1, 1, 1, 0, true), makeTestStandingRow(2, 4, "B", 0, 0, -1, 0, 1, true)},
			)
			err := ValidateBracketPreconditions(ChampionshipStatusGroupStage, rules, st, []Game{bad.game}, false)
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("ValidateBracketPreconditions(%s) err=%v, want ErrInvalidInput", bad.label, err)
			}
		})

		t.Run("PlanGroupDraw_"+bad.label, func(t *testing.T) {
			_, err := GroupDrawPlanner{}.PlanGroupDraw(rules, validTeams, DrawState{
				Status:        ChampionshipStatusGroupStage,
				ExistingGames: []Game{bad.game},
			}, DrawOptions{Redraw: true, Reason: "motivo"}, nil)
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("PlanGroupDraw(%s) err=%v, want ErrInvalidInput", bad.label, err)
			}
		})

		t.Run("IsChampionshipComplete_"+bad.label, func(t *testing.T) {
			done, err := IsChampionshipComplete(rules, []Game{bad.game})
			if !errors.Is(err, ErrInvalidInput) || done {
				t.Fatalf("IsChampionshipComplete(%s) = (%v, %v), want (false, ErrInvalidInput)", bad.label, done, err)
			}
		})

		t.Run("PlanReopenGame_allGames_"+bad.label, func(t *testing.T) {
			_, err := PlanReopenGame(validGroupGame, []Game{validGroupGame, bad.game}, ReopenState{Status: ChampionshipStatusGroupStage}, "motivo", false)
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("PlanReopenGame allGames(%s) err=%v, want ErrInvalidInput", bad.label, err)
			}
		})

		t.Run("PlanReopenGame_target_"+bad.label, func(t *testing.T) {
			target := bad.game
			target.Status = GameStatusFinished
			if bad.label == "invalid_status" {
				target = bad.game
			}
			_, err := PlanReopenGame(target, []Game{validGroupGame}, ReopenState{Status: ChampionshipStatusGroupStage}, "motivo", false)
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("PlanReopenGame target(%s) err=%v, want ErrInvalidInput", bad.label, err)
			}
		})

		t.Run("BuildSummary_"+bad.label, func(t *testing.T) {
			_, err := BuildSummary(rules, validTeams, nil, []Game{bad.game}, nil, nil)
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("BuildSummary(%s) err=%v, want ErrInvalidInput", bad.label, err)
			}
		})
	}
}

func TestBoundaryLimitsAndRemainingMutants(t *testing.T) {
	t.Run("teams_64_ok_65_err_and_group_16_ok_17_err", func(t *testing.T) {
		calc := StandingsCalculator{}
		draw := GroupDrawPlanner{}

		makeTeams := func(n, groups int) []Team {
			out := make([]Team, n)
			for i := 0; i < n; i++ {
				order := i + 1
				code := string(rune('A' + (i % groups)))
				out[i] = Team{
					ID:             int64(i + 1),
					Name:           "T",
					PrimaryColor:   "#2563eb",
					GroupCode:      code,
					GroupDrawOrder: &order,
				}
			}
			return out
		}

		// 64 teams across 8 groups (8 per group) -> ok in Calculate, PlanGroupDraw, RandomSeededDraw
		rules8 := DefaultRules()
		rules8.GroupsCount = 8
		rules8.QualifiersPerGroup = 2
		teams64 := makeTeams(64, 8)
		if _, _, err := calc.Calculate(rules8, teams64, nil, nil); err != nil {
			t.Fatalf("Calculate(64 teams) unexpected err: %v", err)
		}
		if _, err := draw.PlanGroupDraw(rules8, teams64, DrawState{Status: ChampionshipStatusDraft}, DrawOptions{}, nil); err != nil {
			t.Fatalf("PlanGroupDraw(64 teams) unexpected err: %v", err)
		}
		if _, _, err := draw.RandomSeededDraw(teams64, 8, nil); err != nil {
			t.Fatalf("RandomSeededDraw(64 teams) unexpected err: %v", err)
		}

		// 65 teams across 8 groups -> ErrInvalidInput (t01)
		teams65 := makeTeams(65, 8)
		if _, _, err := calc.Calculate(rules8, teams65, nil, nil); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("Calculate(65 teams) err=%v, want ErrInvalidInput", err)
		}
		if _, err := draw.PlanGroupDraw(rules8, teams65, DrawState{Status: ChampionshipStatusDraft}, DrawOptions{}, nil); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("PlanGroupDraw(65 teams) err=%v, want ErrInvalidInput", err)
		}
		if _, _, err := draw.RandomSeededDraw(teams65, 8, nil); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("RandomSeededDraw(65 teams) err=%v, want ErrInvalidInput", err)
		}

		// 16 teams in group A -> ok; 17 teams in group A -> ErrInvalidInput (t02)
		rules1 := DefaultRules()
		rules1.GroupsCount = 1
		rules1.QualifiersPerGroup = 2
		teams16 := makeTeams(16, 1)
		teams17 := makeTeams(17, 1)
		ids16 := make([]int64, 16)
		ids17 := make([]int64, 17)
		for i := range ids16 {
			ids16[i] = int64(i + 1)
		}
		for i := range ids17 {
			ids17[i] = int64(i + 1)
		}

		if _, _, err := calc.Calculate(rules1, teams16, nil, nil); err != nil {
			t.Fatalf("Calculate(16 in group) unexpected err: %v", err)
		}
		if _, _, err := calc.Calculate(rules1, teams17, nil, nil); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("Calculate(17 in group) err=%v, want ErrInvalidInput", err)
		}
		if _, err := draw.BuildRoundRobinFixtures("A", teams16, false); err != nil {
			t.Fatalf("BuildRoundRobinFixtures(16) unexpected err: %v", err)
		}
		if _, err := draw.BuildRoundRobinFixtures("A", teams17, false); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("BuildRoundRobinFixtures(17) err=%v, want ErrInvalidInput", err)
		}
		if _, _, err := draw.ValidateExplicitGroups(teams16, map[string][]int64{"A": ids16}, rules1); err != nil {
			t.Fatalf("ValidateExplicitGroups(16) unexpected err: %v", err)
		}
		if _, _, err := draw.ValidateExplicitGroups(teams17, map[string][]int64{"A": ids17}, rules1); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("ValidateExplicitGroups(17) err=%v, want ErrInvalidInput", err)
		}
	})

	t.Run("slot_key_32_ok_33_err_and_empty_err", func(t *testing.T) {
		key32 := strings.Repeat("S", 32)
		key33 := strings.Repeat("S", 33)

		if !IsValidSlotKey(key32) {
			t.Fatal("IsValidSlotKey(32) = false, want true")
		}
		if IsValidSlotKey(key33) {
			t.Fatal("IsValidSlotKey(33) = true, want false")
		}
		if IsValidSlotKey("") {
			t.Fatal("IsValidSlotKey(\"\") = true, want false")
		}

		slot32 := []KnockoutSlot{{Phase: GamePhaseFinal, RoundNumber: 1, SlotKey: key32, HomeTeamID: int64Ptr(1), AwayTeamID: int64Ptr(2)}}
		slot33 := []KnockoutSlot{{Phase: GamePhaseFinal, RoundNumber: 1, SlotKey: key33, HomeTeamID: int64Ptr(1), AwayTeamID: int64Ptr(2)}}
		if err := ValidateKnockoutSlots(slot32); err != nil {
			t.Fatalf("ValidateKnockoutSlots(32) unexpected err: %v", err)
		}
		if err := ValidateKnockoutSlots(slot33); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("ValidateKnockoutSlots(33) err=%v, want ErrInvalidInput", err)
		}
		if _, err := AdvanceKnockout(slot32, key33, 1, int64Ptr(2)); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("AdvanceKnockout(33) err=%v, want ErrInvalidInput", err)
		}
		if err := ValidateGames([]Game{{Phase: GamePhaseFinal, Status: GameStatusScheduled, SlotKey: key32}}); err != nil {
			t.Fatalf("ValidateGames(32) unexpected err: %v", err)
		}
		if err := ValidateGames([]Game{{Phase: GamePhaseFinal, Status: GameStatusScheduled, SlotKey: key33}}); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("ValidateGames(33) err=%v, want ErrInvalidInput", err)
		}

		// BuildRoundRobinFixtures rejects slot_key > 32 chars (e.g. G-A-L1-<13d>-<13d> = 34 chars).
		bigTeams := []Team{{ID: 1000000000000}, {ID: 2000000000000}}
		if _, err := (GroupDrawPlanner{}).BuildRoundRobinFixtures("A", bigTeams, false); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("BuildRoundRobinFixtures huge IDs err=%v, want ErrInvalidInput", err)
		}
	})

	t.Run("group_code_valid_and_invalid_boundaries", func(t *testing.T) {
		for _, valid := range []string{"A", "Z"} {
			if !IsValidGroupCode(valid) {
				t.Fatalf("IsValidGroupCode(%q) = false, want true", valid)
			}
		}
		badCodes := []string{"a", "AA", "", "[", "@"}
		for _, bad := range badCodes {
			if IsValidGroupCode(bad) {
				t.Fatalf("IsValidGroupCode(%q) = true, want false", bad)
			}
			if _, _, err := (StandingsCalculator{}).Calculate(DefaultRules(), []Team{makeTestTeam(1, "T", bad, 1)}, nil, nil); bad != "" && !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("Calculate(group=%q) err=%v, want ErrInvalidInput", bad, err)
			}
			if _, err := (GroupDrawPlanner{}).BuildRoundRobinFixtures(bad, []Team{{ID: 1}, {ID: 2}}, false); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("BuildRoundRobinFixtures(group=%q) err=%v, want ErrInvalidInput", bad, err)
			}
			if _, err := (BracketPlanner{}).BuildKnockoutSlots(twoByTwoRules(), map[string]GroupStandings{
				bad: {GroupCode: bad, AllGamesFinished: true},
			}); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("BuildKnockoutSlots(group=%q) err=%v, want ErrInvalidInput", bad, err)
			}
			if _, err := ValidateAndMergeTieResolution(bad, []int64{1, 2}, "motivo", []Team{{ID: 1, GroupCode: "A"}, {ID: 2, GroupCode: "A"}}, nil); !errors.Is(err, ErrTieResolution) {
				t.Fatalf("ValidateAndMergeTieResolution(group=%q) err=%v, want ErrTieResolution", bad, err)
			}
		}
		// ValidateExplicitGroups rejects lowercase/invalid codes with ErrGroupDraw.
		rules1 := DefaultRules()
		rules1.GroupsCount = 1
		for _, bad := range badCodes {
			if _, _, err := (GroupDrawPlanner{}).ValidateExplicitGroups([]Team{{ID: 1}, {ID: 2}}, map[string][]int64{bad: {1, 2}}, rules1); !errors.Is(err, ErrGroupDraw) {
				t.Fatalf("ValidateExplicitGroups(group=%q) err=%v, want ErrGroupDraw", bad, err)
			}
		}
	})

	t.Run("negative_countdown_and_empty_tie_break_order_in_Validate", func(t *testing.T) {
		rNegCountdown := DefaultRules()
		rNegCountdown.CountdownSeconds = -1
		if err := rNegCountdown.Validate(); !errors.Is(err, ErrInvalidRules) {
			t.Fatalf("CountdownSeconds=-1 err=%v, want ErrInvalidRules", err)
		}

		rEmptyTB := DefaultRules()
		rEmptyTB.TieBreakOrder = []TieBreakCriterion{}
		if err := rEmptyTB.Validate(); !errors.Is(err, ErrInvalidRules) {
			t.Fatalf("empty TieBreakOrder err=%v, want ErrInvalidRules", err)
		}

		rNilTB := DefaultRules()
		rNilTB.TieBreakOrder = nil
		if err := rNilTB.Validate(); !errors.Is(err, ErrInvalidRules) {
			t.Fatalf("nil TieBreakOrder err=%v, want ErrInvalidRules", err)
		}
	})

	t.Run("manual_tie_resolution_repeated_id_rejected", func(t *testing.T) {
		teams := []Team{
			makeTestTeam(1, "T1", "A", 1),
			makeTestTeam(2, "T2", "A", 2),
		}
		rules := DefaultRules()
		rules.GroupsCount = 1
		rules.QualifiersPerGroup = 1

		if _, _, err := (StandingsCalculator{}).Calculate(rules, teams, nil, ManualTieResolutions{"A": {{1, 1}}}); !errors.Is(err, ErrTieResolution) {
			t.Fatalf("Calculate repeated manual ID err=%v, want ErrTieResolution", err)
		}
		if _, err := ValidateAndMergeTieResolution("A", []int64{1, 1}, "motivo", teams, nil); !errors.Is(err, ErrTieResolution) {
			t.Fatalf("ValidateAndMergeTieResolution repeated ID err=%v, want ErrTieResolution", err)
		}
	})

	t.Run("DecideWinner_self_pairing_invalid_phase_and_non_positive_id", func(t *testing.T) {
		rules := DefaultRules()
		if _, err := DecideWinner(Game{Phase: GamePhaseGroup, HomeTeamID: int64Ptr(7), AwayTeamID: int64Ptr(7)}, rules); !errors.Is(err, ErrSelfPairing) {
			t.Fatalf("DecideWinner self-pairing err=%v, want ErrSelfPairing", err)
		}
		if _, err := DecideWinner(Game{Phase: GamePhase("bogus"), HomeTeamID: int64Ptr(1), AwayTeamID: int64Ptr(2)}, rules); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("DecideWinner invalid phase err=%v, want ErrInvalidInput", err)
		}
		if _, err := DecideWinner(Game{Phase: GamePhaseGroup, HomeTeamID: int64Ptr(0), AwayTeamID: int64Ptr(2)}, rules); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("DecideWinner id<=0 err=%v, want ErrInvalidInput", err)
		}
	})

	t.Run("ComputeGameScores_shootout_start_mark_without_attempt", func(t *testing.T) {
		got := ComputeGameScores([]GameEvent{
			{Type: GameEventTypePeriodMark, PeriodMarkType: "shootout_start"},
		})
		if !got.WentToShootout || got.WentToOvertime || got.HomeShootoutScore != 0 || got.AwayShootoutScore != 0 || got.HomeRegularScore != 0 || got.AwayRegularScore != 0 {
			t.Fatalf("unexpected score summary for shootout_start mark: %+v", got)
		}

		deleted := ComputeGameScores([]GameEvent{
			{Type: GameEventTypePeriodMark, PeriodMarkType: "shootout_start", Deleted: true},
		})
		if deleted.WentToShootout {
			t.Fatalf("deleted shootout_start should not set WentToShootout: %+v", deleted)
		}
	})
}
