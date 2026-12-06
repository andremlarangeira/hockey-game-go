package championships

import (
	"errors"
	"testing"
)

func twoGroupStandings(a, b []StandingRow) map[string]GroupStandings {
	return map[string]GroupStandings{
		"A": {GroupCode: "A", AllGamesFinished: true, Rows: a},
		"B": {GroupCode: "B", AllGamesFinished: true, Rows: b},
	}
}

func twoByTwoRules() Rules {
	rules := DefaultRules()
	rules.GroupsCount = 2
	rules.QualifiersPerGroup = 2
	rules.ExtraBestQualifiers = 0
	return rules
}

// The domain model must not allow one team to occupy two seats or mismatched group codes:
// BuildKnockoutSlots rejects the standings at the entry instead of relying on ValidateKnockoutSlots.
func TestBuildKnockoutSlotsRejectsInconsistentStandingsIdentity(t *testing.T) {
	planner := BracketPlanner{}
	row := makeTestStandingRow

	cases := map[string]map[string]GroupStandings{
		"mesmo_time_em_dois_grupos": twoGroupStandings(
			[]StandingRow{row(1, 101, "A", 9, 3, 6, 8, 2, true), row(2, 102, "A", 6, 2, 2, 5, 3, true)},
			[]StandingRow{row(1, 201, "B", 9, 3, 6, 8, 2, true), row(2, 101, "B", 6, 2, 2, 5, 3, true)},
		),
		"mesmo_time_duas_vezes_no_grupo": twoGroupStandings(
			[]StandingRow{row(1, 101, "A", 9, 3, 6, 8, 2, true), row(2, 101, "A", 6, 2, 2, 5, 3, true)},
			[]StandingRow{row(1, 201, "B", 9, 3, 6, 8, 2, true), row(2, 202, "B", 6, 2, 2, 5, 3, true)},
		),
		"posicao_repetida_no_grupo": twoGroupStandings(
			[]StandingRow{row(1, 101, "A", 9, 3, 6, 8, 2, true), row(1, 102, "A", 6, 2, 2, 5, 3, true)},
			[]StandingRow{row(1, 201, "B", 9, 3, 6, 8, 2, true), row(2, 202, "B", 6, 2, 2, 5, 3, true)},
		),
		"posicao_zero": twoGroupStandings(
			[]StandingRow{row(0, 101, "A", 9, 3, 6, 8, 2, true), row(2, 102, "A", 6, 2, 2, 5, 3, true)},
			[]StandingRow{row(1, 201, "B", 9, 3, 6, 8, 2, true), row(2, 202, "B", 6, 2, 2, 5, 3, true)},
		),
		"id_nao_positivo_em_linha_nao_classificada": twoGroupStandings(
			[]StandingRow{row(1, 101, "A", 9, 3, 6, 8, 2, true), row(2, 102, "A", 6, 2, 2, 5, 3, true), row(3, 0, "A", 0, 0, -8, 1, 9, false)},
			[]StandingRow{row(1, 201, "B", 9, 3, 6, 8, 2, true), row(2, 202, "B", 6, 2, 2, 5, 3, true)},
		),
		"mesmo_time_classificado_e_eliminado_em_grupos_diferentes": twoGroupStandings(
			[]StandingRow{row(1, 101, "A", 9, 3, 6, 8, 2, true), row(2, 102, "A", 6, 2, 2, 5, 3, true)},
			[]StandingRow{row(1, 201, "B", 9, 3, 6, 8, 2, true), row(2, 202, "B", 6, 2, 2, 5, 3, true), row(3, 101, "B", 0, 0, -8, 1, 9, false)},
		),
		"group_code_divergente_na_linha": twoGroupStandings(
			[]StandingRow{row(1, 101, "B", 9, 3, 6, 8, 2, true), row(2, 102, "A", 6, 2, 2, 5, 3, true)},
			[]StandingRow{row(1, 201, "B", 9, 3, 6, 8, 2, true), row(2, 202, "B", 6, 2, 2, 5, 3, true)},
		),
		"group_code_vazio_na_linha": twoGroupStandings(
			[]StandingRow{row(1, 101, "", 9, 3, 6, 8, 2, true), row(2, 102, "A", 6, 2, 2, 5, 3, true)},
			[]StandingRow{row(1, 201, "B", 9, 3, 6, 8, 2, true), row(2, 202, "B", 6, 2, 2, 5, 3, true)},
		),
		"group_code_divergente_no_grupo": {
			"A": {GroupCode: "B", AllGamesFinished: true, Rows: []StandingRow{row(1, 101, "A", 9, 3, 6, 8, 2, true), row(2, 102, "A", 6, 2, 2, 5, 3, true)}},
			"B": {GroupCode: "B", AllGamesFinished: true, Rows: []StandingRow{row(1, 201, "B", 9, 3, 6, 8, 2, true), row(2, 202, "B", 6, 2, 2, 5, 3, true)}},
		},
	}

	for name, standings := range cases {
		t.Run(name, func(t *testing.T) {
			slots, err := planner.BuildKnockoutSlots(twoByTwoRules(), standings)
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("err = %v, want ErrInvalidInput", err)
			}
			if slots != nil {
				t.Fatalf("slots = %v, want nil on error", slots)
			}
		})
	}
}

func TestValidateBracketPreconditionsRejectsInconsistentStandingsIdentity(t *testing.T) {
	row := makeTestStandingRow
	rules := twoByTwoRules()

	cases := map[string]map[string]GroupStandings{
		"group_code_invalido_chave": {
			"AA": {GroupCode: "AA", AllGamesFinished: true},
		},
		"row_group_code_divergente": twoGroupStandings(
			[]StandingRow{row(1, 101, "B", 9, 3, 6, 8, 2, true)},
			[]StandingRow{row(1, 201, "B", 9, 3, 6, 8, 2, true)},
		),
		"mesmo_time_em_dois_grupos": twoGroupStandings(
			[]StandingRow{row(1, 101, "A", 9, 3, 6, 8, 2, true)},
			[]StandingRow{row(1, 101, "B", 9, 3, 6, 8, 2, true)},
		),
		"group_code_divergente_no_grupo": {
			"A": {GroupCode: "Z", AllGamesFinished: true},
		},
	}

	for name, standings := range cases {
		t.Run(name, func(t *testing.T) {
			err := ValidateBracketPreconditions(ChampionshipStatusGroupStage, rules, standings, nil, false)
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("err = %v, want ErrInvalidInput", err)
			}
		})
	}
}

// Keeps ValidateKnockoutSlots wired as the last line of defense inside bracket generation:
// pairings that entry validation would never emit must still be refused by assembleBracket.
func TestAssembleBracketRunsKnockoutGuard(t *testing.T) {
	pair := func(home, away int64) plannedFirstRound {
		return plannedFirstRound{
			homeSource: "group:A:1", awaySource: "group:B:2",
			homeTeamID: int64Ptr(home), awayTeamID: int64Ptr(away),
		}
	}
	rules := twoByTwoRules()

	t.Run("mesma_equipe_em_dois_confrontos_da_rodada", func(t *testing.T) {
		_, err := assembleBracket(rules, 4, []plannedFirstRound{pair(1, 2), pair(1, 3)})
		if !errors.Is(err, ErrTeamTwiceInRound) {
			t.Fatalf("err = %v, want ErrTeamTwiceInRound", err)
		}
	})

	t.Run("autoconfronto", func(t *testing.T) {
		_, err := assembleBracket(rules, 4, []plannedFirstRound{pair(1, 1), pair(3, 4)})
		if !errors.Is(err, ErrSelfPairing) {
			t.Fatalf("err = %v, want ErrSelfPairing", err)
		}
	})

	t.Run("chave_valida_passa", func(t *testing.T) {
		slots, err := assembleBracket(rules, 4, []plannedFirstRound{pair(1, 2), pair(3, 4)})
		if err != nil || len(slots) != 4 {
			t.Fatalf("slots=%d err=%v, want 4 slots (SF1, SF2, 3RD, FINAL) and nil", len(slots), err)
		}
	})
}

func TestAdvanceKnockoutRejectsSameWinnerAndLoserWithErrSelfPairing(t *testing.T) {
	t.Run("with_third_place_match", func(t *testing.T) {
		slots := []KnockoutSlot{
			{Phase: GamePhaseSemiFinal, RoundNumber: 1, SlotKey: "SF1", HomeTeamID: int64Ptr(1), AwayTeamID: int64Ptr(2)},
			{Phase: GamePhaseSemiFinal, RoundNumber: 1, SlotKey: "SF2", HomeTeamID: int64Ptr(3), AwayTeamID: int64Ptr(4)},
			{Phase: GamePhaseThirdPlace, RoundNumber: 2, SlotKey: "3RD", HomeSource: "loser:SF1", AwaySource: "loser:SF2"},
			{Phase: GamePhaseFinal, RoundNumber: 2, SlotKey: "FINAL", HomeSource: "winner:SF1", AwaySource: "winner:SF2"},
		}
		_, err := AdvanceKnockout(slots, "SF1", 1, int64Ptr(1))
		if !errors.Is(err, ErrSelfPairing) {
			t.Fatalf("err = %v, want ErrSelfPairing", err)
		}
		if errors.Is(err, ErrTeamTwiceInRound) {
			t.Fatalf("err = %v, should fail directly with ErrSelfPairing before ValidateKnockoutSlots", err)
		}
		if err.Error() != "Vencedor e perdedor não podem ser a mesma equipe." {
			t.Fatalf("err message = %q", err.Error())
		}
	})

	t.Run("without_third_place_match", func(t *testing.T) {
		slots := []KnockoutSlot{
			{Phase: GamePhaseSemiFinal, RoundNumber: 1, SlotKey: "SF1", HomeTeamID: int64Ptr(1), AwayTeamID: int64Ptr(2)},
			{Phase: GamePhaseFinal, RoundNumber: 2, SlotKey: "FINAL", HomeSource: "winner:SF1", AwaySource: "winner:SF2"},
		}
		_, err := AdvanceKnockout(slots, "SF1", 2, int64Ptr(2))
		if !errors.Is(err, ErrSelfPairing) {
			t.Fatalf("err = %v, want ErrSelfPairing", err)
		}
	})
}
