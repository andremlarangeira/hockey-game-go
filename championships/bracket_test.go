package championships

import (
	"errors"
	"testing"
)

func makeTestStandingRow(
	pos int,
	teamID int64,
	groupCode string,
	points, wins, gd, gf, ga int,
	qualifies bool,
) StandingRow {
	return StandingRow{
		Position:       pos,
		TeamID:         teamID,
		TeamName:       "Time",
		PrimaryColor:   "#2563eb",
		GroupCode:      groupCode,
		Points:         points,
		Played:         3,
		Wins:           wins,
		Draws:          0,
		Losses:         3 - wins,
		GoalsFor:       gf,
		GoalsAgainst:   ga,
		GoalDifference: gd,
		Qualifies:      qualifies,
	}
}

// Ported from BracketPlannerTest.php:
// 1. "gera chave de 4 classificados com cruzamento 1A x 2B e 1B x 2A mais 3RD e FINAL"
// 2. "gera chave de 8 classificados (4 grupos x 2) com quartas, semifinais, 3º lugar e final"
// 3. "arredonda para próxima potência de 2 e atribui byes aos melhores seeds evitando confronto do mesmo grupo"
// 4. "rejeita tamanhos inválidos de chave ou empates pendentes com DomainException em português"
func TestBracketPlannerPHPUnitCases(t *testing.T) {
	planner := BracketPlanner{}

	t.Run("gera_chave_4_classificados_cruzamento_1Ax2B_1Bx2A_3RD_FINAL", func(t *testing.T) {
		rules := DefaultRules()
		rules.GroupsCount = 2
		rules.QualifiersPerGroup = 2
		rules.HasThirdPlaceMatch = true

		standings := map[string]GroupStandings{
			"A": {
				GroupCode:        "A",
				AllGamesFinished: true,
				Rows: []StandingRow{
					makeTestStandingRow(1, 101, "A", 9, 3, 6, 8, 2, true),
					makeTestStandingRow(2, 102, "A", 6, 2, 2, 5, 3, true),
					makeTestStandingRow(3, 103, "A", 0, 0, -8, 1, 9, false),
				},
			},
			"B": {
				GroupCode:        "B",
				AllGamesFinished: true,
				Rows: []StandingRow{
					makeTestStandingRow(1, 201, "B", 9, 3, 5, 7, 2, true),
					makeTestStandingRow(2, 202, "B", 6, 2, 1, 4, 3, true),
					makeTestStandingRow(3, 203, "B", 0, 0, -6, 1, 7, false),
				},
			},
		}

		slots, err := planner.BuildKnockoutSlots(rules, standings)
		if err != nil {
			t.Fatalf("BuildKnockoutSlots failed: %v", err)
		}
		if len(slots) != 4 {
			t.Fatalf("slots len = %d, want 4", len(slots))
		}

		// SF1: 1A (101) vs 2B (202)
		if slots[0].SlotKey != "SF1" || slots[0].Phase != GamePhaseSemiFinal || slots[0].RoundNumber != 1 ||
			slots[0].HomeSource != "group:A:1" || slots[0].AwaySource != "group:B:2" ||
			*slots[0].HomeTeamID != 101 || *slots[0].AwayTeamID != 202 || slots[0].IsBye {
			t.Fatalf("SF1 = %+v", slots[0])
		}
		// SF2: 1B (201) vs 2A (102)
		if slots[1].SlotKey != "SF2" || slots[1].Phase != GamePhaseSemiFinal || slots[1].RoundNumber != 1 ||
			slots[1].HomeSource != "group:B:1" || slots[1].AwaySource != "group:A:2" ||
			*slots[1].HomeTeamID != 201 || *slots[1].AwayTeamID != 102 || slots[1].IsBye {
			t.Fatalf("SF2 = %+v", slots[1])
		}
		// 3RD: loser:SF1 vs loser:SF2
		if slots[2].SlotKey != "3RD" || slots[2].Phase != GamePhaseThirdPlace || slots[2].RoundNumber != 2 ||
			slots[2].HomeSource != "loser:SF1" || slots[2].AwaySource != "loser:SF2" ||
			slots[2].HomeTeamID != nil || slots[2].AwayTeamID != nil {
			t.Fatalf("3RD = %+v", slots[2])
		}
		// FINAL: winner:SF1 vs winner:SF2
		if slots[3].SlotKey != "FINAL" || slots[3].Phase != GamePhaseFinal || slots[3].RoundNumber != 2 ||
			slots[3].HomeSource != "winner:SF1" || slots[3].AwaySource != "winner:SF2" {
			t.Fatalf("FINAL = %+v", slots[3])
		}
	})

	t.Run("gera_chave_8_classificados_4_grupos_x2", func(t *testing.T) {
		rules := DefaultRules()
		rules.GroupsCount = 4
		rules.QualifiersPerGroup = 2
		rules.HasThirdPlaceMatch = true

		standings := map[string]GroupStandings{
			"A": {GroupCode: "A", AllGamesFinished: true, Rows: []StandingRow{
				makeTestStandingRow(1, 11, "A", 9, 3, 6, 8, 2, true),
				makeTestStandingRow(2, 12, "A", 6, 2, 2, 5, 3, true),
			}},
			"B": {GroupCode: "B", AllGamesFinished: true, Rows: []StandingRow{
				makeTestStandingRow(1, 21, "B", 9, 3, 5, 7, 2, true),
				makeTestStandingRow(2, 22, "B", 6, 2, 1, 4, 3, true),
			}},
			"C": {GroupCode: "C", AllGamesFinished: true, Rows: []StandingRow{
				makeTestStandingRow(1, 31, "C", 9, 3, 4, 6, 2, true),
				makeTestStandingRow(2, 32, "C", 6, 2, 1, 3, 2, true),
			}},
			"D": {GroupCode: "D", AllGamesFinished: true, Rows: []StandingRow{
				makeTestStandingRow(1, 41, "D", 9, 3, 3, 5, 2, true),
				makeTestStandingRow(2, 42, "D", 6, 2, 0, 3, 3, true),
			}},
		}

		slots, err := planner.BuildKnockoutSlots(rules, standings)
		if err != nil {
			t.Fatalf("BuildKnockoutSlots failed: %v", err)
		}
		if len(slots) != 8 {
			t.Fatalf("slots len = %d, want 8", len(slots))
		}
		byKey := make(map[string]KnockoutSlot, len(slots))
		for _, s := range slots {
			byKey[s.SlotKey] = s
		}
		checks := []struct {
			key, homeSrc, awaySrc string
		}{
			{"QF1", "group:A:1", "group:B:2"},
			{"QF2", "group:C:1", "group:D:2"},
			{"QF3", "group:B:1", "group:A:2"},
			{"QF4", "group:D:1", "group:C:2"},
			{"SF1", "winner:QF1", "winner:QF2"},
			{"SF2", "winner:QF3", "winner:QF4"},
			{"3RD", "loser:SF1", "loser:SF2"},
			{"FINAL", "winner:SF1", "winner:SF2"},
		}
		for _, c := range checks {
			s := byKey[c.key]
			if s.HomeSource != c.homeSrc || s.AwaySource != c.awaySrc {
				t.Errorf("%s: got (%s, %s), want (%s, %s)", c.key, s.HomeSource, s.AwaySource, c.homeSrc, c.awaySrc)
			}
		}
	})

	t.Run("byes_para_melhores_seeds_evitando_confronto_mesmo_grupo", func(t *testing.T) {
		rules := DefaultRules()
		rules.GroupsCount = 3
		rules.QualifiersPerGroup = 2
		rules.HasThirdPlaceMatch = false

		standings := map[string]GroupStandings{
			"A": {GroupCode: "A", AllGamesFinished: true, Rows: []StandingRow{
				makeTestStandingRow(1, 1, "A", 9, 3, 8, 9, 1, true),
				makeTestStandingRow(2, 2, "A", 6, 2, 4, 6, 2, true),
			}},
			"B": {GroupCode: "B", AllGamesFinished: true, Rows: []StandingRow{
				makeTestStandingRow(1, 3, "B", 9, 3, 6, 7, 1, true),
				makeTestStandingRow(2, 4, "B", 6, 2, 2, 5, 3, true),
			}},
			"C": {GroupCode: "C", AllGamesFinished: true, Rows: []StandingRow{
				makeTestStandingRow(1, 5, "C", 7, 2, 3, 5, 2, true),
				makeTestStandingRow(2, 6, "C", 4, 1, 1, 3, 2, true),
			}},
		}

		slots, err := planner.BuildKnockoutSlots(rules, standings)
		if err != nil {
			t.Fatalf("BuildKnockoutSlots failed: %v", err)
		}
		if len(slots) != 7 {
			t.Fatalf("slots len = %d, want 7", len(slots))
		}
		byKey := make(map[string]KnockoutSlot, len(slots))
		for _, s := range slots {
			byKey[s.SlotKey] = s
		}
		if _, has3rd := byKey["3RD"]; has3rd {
			t.Fatal("did not expect 3RD slot")
		}
		if !byKey["QF1"].IsBye || *byKey["QF1"].HomeTeamID != 1 || byKey["QF1"].AwaySource != "bye" || byKey["QF1"].AwayTeamID != nil {
			t.Fatalf("QF1 = %+v", byKey["QF1"])
		}
		if !byKey["QF2"].IsBye || *byKey["QF2"].HomeTeamID != 3 || byKey["QF2"].AwaySource != "bye" || byKey["QF2"].AwayTeamID != nil {
			t.Fatalf("QF2 = %+v", byKey["QF2"])
		}
		if byKey["QF3"].IsBye || *byKey["QF3"].HomeTeamID != 5 || *byKey["QF3"].AwayTeamID != 4 {
			t.Fatalf("QF3 = %+v, want 5 vs 4", byKey["QF3"])
		}
		if byKey["QF4"].IsBye || *byKey["QF4"].HomeTeamID != 2 || *byKey["QF4"].AwayTeamID != 6 {
			t.Fatalf("QF4 = %+v, want 2 vs 6", byKey["QF4"])
		}
	})

	t.Run("rejeita_tamanhos_invalidos_e_empate_pendente_em_portugues", func(t *testing.T) {
		small := DefaultRules()
		small.GroupsCount = 1
		small.QualifiersPerGroup = 1
		_, err := planner.BuildKnockoutSlots(small, nil)
		if !errors.Is(err, ErrBracket) || err.Error() != "O mata-mata exige entre 2 e 16 equipes classificadas." {
			t.Fatalf("small err = %v", err)
		}

		large := DefaultRules()
		large.GroupsCount = 4
		large.QualifiersPerGroup = 4
		large.ExtraBestQualifiers = 2
		_, err = planner.BuildKnockoutSlots(large, nil)
		if !errors.Is(err, ErrBracket) || err.Error() != "O mata-mata exige entre 2 e 16 equipes classificadas." {
			t.Fatalf("large err = %v", err)
		}

		rules := DefaultRules()
		rules.GroupsCount = 2
		rules.QualifiersPerGroup = 2
		unresolved := map[string]GroupStandings{
			"A": {
				GroupCode:           "A",
				AllGamesFinished:    true,
				UnresolvedTieGroups: [][]int64{{10, 20}},
				Rows: []StandingRow{
					makeTestStandingRow(1, 10, "A", 6, 2, 2, 4, 2, true),
					makeTestStandingRow(2, 20, "A", 6, 2, 2, 4, 2, true),
				},
			},
			"B": {
				GroupCode:        "B",
				AllGamesFinished: true,
				Rows: []StandingRow{
					makeTestStandingRow(1, 30, "B", 6, 2, 2, 4, 2, true),
					makeTestStandingRow(2, 40, "B", 3, 1, 0, 2, 2, true),
				},
			},
		}
		_, err = planner.BuildKnockoutSlots(rules, unresolved)
		if !errors.Is(err, ErrBracket) || err.Error() != "Há um empate técnico pendente de definição manual no grupo A." {
			t.Fatalf("unresolved err = %v", err)
		}
	})
}

func TestKnockoutIntegrityGuards(t *testing.T) {
	t.Run("ErrDuplicateSlotKey", func(t *testing.T) {
		slots := []KnockoutSlot{
			{Phase: GamePhaseSemiFinal, RoundNumber: 1, SlotKey: "SF1", HomeTeamID: int64Ptr(1), AwayTeamID: int64Ptr(2)},
			{Phase: GamePhaseSemiFinal, RoundNumber: 1, SlotKey: "SF1", HomeTeamID: int64Ptr(3), AwayTeamID: int64Ptr(4)},
		}
		err := ValidateKnockoutSlots(slots)
		if !errors.Is(err, ErrDuplicateSlotKey) {
			t.Fatalf("got err=%v, want ErrDuplicateSlotKey", err)
		}
	})

	t.Run("ErrSelfPairing", func(t *testing.T) {
		slots := []KnockoutSlot{
			{Phase: GamePhaseFinal, RoundNumber: 1, SlotKey: "FINAL", HomeTeamID: int64Ptr(7), AwayTeamID: int64Ptr(7)},
		}
		err := ValidateKnockoutSlots(slots)
		if !errors.Is(err, ErrSelfPairing) {
			t.Fatalf("got err=%v, want ErrSelfPairing", err)
		}
	})

	t.Run("ErrDuplicateKnockoutPairing_same_and_swapped_order", func(t *testing.T) {
		slots := []KnockoutSlot{
			{Phase: GamePhaseQuarterFinal, RoundNumber: 1, SlotKey: "QF1", HomeTeamID: int64Ptr(10), AwayTeamID: int64Ptr(20)},
			{Phase: GamePhaseQuarterFinal, RoundNumber: 2, SlotKey: "QF2", HomeTeamID: int64Ptr(20), AwayTeamID: int64Ptr(10)},
		}
		err := ValidateKnockoutSlots(slots)
		if !errors.Is(err, ErrDuplicateKnockoutPairing) {
			t.Fatalf("got err=%v, want ErrDuplicateKnockoutPairing", err)
		}
	})

	t.Run("ErrTeamTwiceInRound_including_3RD_and_FINAL", func(t *testing.T) {
		slots := []KnockoutSlot{
			{Phase: GamePhaseThirdPlace, RoundNumber: 2, SlotKey: "3RD", HomeSource: "loser:SF1", AwaySource: "loser:SF2", HomeTeamID: int64Ptr(1), AwayTeamID: int64Ptr(3)},
			{Phase: GamePhaseFinal, RoundNumber: 2, SlotKey: "FINAL", HomeSource: "winner:SF1", AwaySource: "winner:SF2", HomeTeamID: int64Ptr(1), AwayTeamID: int64Ptr(4)},
		}
		err := ValidateKnockoutSlots(slots)
		if !errors.Is(err, ErrTeamTwiceInRound) {
			t.Fatalf("got err=%v, want ErrTeamTwiceInRound", err)
		}
	})

	t.Run("AdvanceKnockout_enforces_guard_when_same_team_sent_to_FINAL_and_3RD", func(t *testing.T) {
		slots := []KnockoutSlot{
			{Phase: GamePhaseSemiFinal, RoundNumber: 1, SlotKey: "SF1", HomeTeamID: int64Ptr(1), AwayTeamID: int64Ptr(2)},
			{Phase: GamePhaseSemiFinal, RoundNumber: 1, SlotKey: "SF2", HomeTeamID: int64Ptr(3), AwayTeamID: int64Ptr(4)},
			{Phase: GamePhaseThirdPlace, RoundNumber: 2, SlotKey: "3RD", HomeSource: "loser:SF1", AwaySource: "loser:SF2", AwayTeamID: int64Ptr(4)},
			{Phase: GamePhaseFinal, RoundNumber: 2, SlotKey: "FINAL", HomeSource: "winner:SF1", AwaySource: "winner:SF2", AwayTeamID: int64Ptr(3)},
		}
		// Sending winner=3 as loser of SF1 collides with FINAL AwayTeamID=3 in round 2
		_, err := AdvanceKnockout(slots, "SF1", 1, int64Ptr(3))
		if !errors.Is(err, ErrTeamTwiceInRound) {
			t.Fatalf("got err=%v, want ErrTeamTwiceInRound", err)
		}
	})
}

func TestValidateBracketPreconditions(t *testing.T) {
	rules := DefaultRules()
	validStandings := map[string]GroupStandings{
		"A": {GroupCode: "A", AllGamesFinished: true},
		"B": {GroupCode: "B", AllGamesFinished: true},
	}

	cases := []struct {
		name              string
		status            ChampionshipStatus
		rules             Rules
		standings         map[string]GroupStandings
		existingKnockout  []Game
		knockoutHasEvents bool
		wantMsg           string
	}{
		{
			name:      "draft_rejected",
			status:    ChampionshipStatusDraft,
			rules:     rules,
			standings: validStandings,
			wantMsg:   "Realize o sorteio dos grupos e conclua a fase de grupos antes de gerar o mata-mata.",
		},
		{
			name:              "knockout_events_rejected",
			status:            ChampionshipStatusKnockoutStage,
			rules:             rules,
			standings:         validStandings,
			knockoutHasEvents: true,
			wantMsg:           "A chave do mata-mata já possui partidas iniciadas e não pode ser gerada novamente.",
		},
		{
			name:      "knockout_live_game_rejected",
			status:    ChampionshipStatusKnockoutStage,
			rules:     rules,
			standings: validStandings,
			existingKnockout: []Game{
				{Phase: GamePhaseFinal, Status: GameStatusLive, IsBye: false},
			},
			wantMsg: "A chave do mata-mata já possui partidas iniciadas e não pode ser gerada novamente.",
		},
		{
			name:      "empty_standings_rejected",
			status:    ChampionshipStatusGroupStage,
			rules:     rules,
			standings: nil,
			wantMsg:   "Não há grupos disponíveis para gerar a chave do mata-mata.",
		},
		{
			name:   "pending_group_games_rejected",
			status: ChampionshipStatusGroupStage,
			rules:  rules,
			standings: map[string]GroupStandings{
				"A": {GroupCode: "A", AllGamesFinished: true},
				"B": {GroupCode: "B", AllGamesFinished: false},
			},
			wantMsg: "Todas as partidas da fase de grupos devem estar encerradas antes de gerar o mata-mata (grupo B pendente).",
		},
		{
			name:   "unresolved_extra_tier_tie_rejected",
			status: ChampionshipStatusGroupStage,
			rules: func() Rules {
				r := DefaultRules()
				r.ExtraBestQualifiers = 1
				return r
			}(),
			standings: map[string]GroupStandings{
				"A": {
					GroupCode:           "A",
					AllGamesFinished:    true,
					UnresolvedTieGroups: [][]int64{{3, 4}},
					Rows: []StandingRow{
						makeTestStandingRow(1, 1, "A", 9, 3, 4, 5, 1, true),
						makeTestStandingRow(2, 2, "A", 6, 2, 1, 3, 2, true),
						makeTestStandingRow(3, 3, "A", 1, 0, -2, 1, 3, false),
						makeTestStandingRow(4, 4, "A", 1, 0, -2, 1, 3, false),
					},
				},
			},
			wantMsg: "Há um empate técnico pendente de definição manual no grupo A.",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateBracketPreconditions(tc.status, tc.rules, tc.standings, tc.existingKnockout, tc.knockoutHasEvents)
			if !errors.Is(err, ErrBracket) || err.Error() != tc.wantMsg {
				t.Fatalf("got err=%v, want %q", err, tc.wantMsg)
			}
		})
	}
}
