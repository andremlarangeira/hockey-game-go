package models

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"app/championships"
)

func TestChampionshipEnumsParity(t *testing.T) {
	t.Run("ChampionshipStatus", func(t *testing.T) {
		mVals := []ChampionshipStatus{
			ChampionshipStatusDraft,
			ChampionshipStatusGroupStage,
			ChampionshipStatusKnockoutStage,
			ChampionshipStatusCompleted,
		}
		cVals := championships.AllChampionshipStatuses()
		if len(mVals) != len(cVals) {
			t.Fatalf("count mismatch: models=%d championships=%d", len(mVals), len(cVals))
		}
		for i := range mVals {
			if string(mVals[i]) != string(cVals[i]) {
				t.Errorf("value[%d]: models=%q championships=%q", i, mVals[i], cVals[i])
			}
			if mVals[i].IsValid() != cVals[i].IsValid() {
				t.Errorf("IsValid(%q): models=%v championships=%v", mVals[i], mVals[i].IsValid(), cVals[i].IsValid())
			}
			if mVals[i].Label() != cVals[i].Label() {
				t.Errorf("Label(%q): models=%q championships=%q", mVals[i], mVals[i].Label(), cVals[i].Label())
			}
		}
		if ChampionshipStatus("invalid").IsValid() || championships.ChampionshipStatus("invalid").IsValid() {
			t.Error("expected invalid status to be rejected")
		}
	})

	t.Run("GamePhase", func(t *testing.T) {
		mVals := []GamePhase{
			GamePhaseGroup,
			GamePhaseRoundOf16,
			GamePhaseQuarterFinal,
			GamePhaseSemiFinal,
			GamePhaseThirdPlace,
			GamePhaseFinal,
		}
		cVals := championships.AllGamePhases()
		if len(mVals) != len(cVals) {
			t.Fatalf("count mismatch: models=%d championships=%d", len(mVals), len(cVals))
		}
		for i := range mVals {
			if string(mVals[i]) != string(cVals[i]) {
				t.Errorf("value[%d]: models=%q championships=%q", i, mVals[i], cVals[i])
			}
			if mVals[i].IsValid() != cVals[i].IsValid() {
				t.Errorf("IsValid(%q): models=%v championships=%v", mVals[i], mVals[i].IsValid(), cVals[i].IsValid())
			}
			if mVals[i].IsKnockout() != cVals[i].IsKnockout() {
				t.Errorf("IsKnockout(%q): models=%v championships=%v", mVals[i], mVals[i].IsKnockout(), cVals[i].IsKnockout())
			}
			if mVals[i].Label() != cVals[i].Label() {
				t.Errorf("Label(%q): models=%q championships=%q", mVals[i], mVals[i].Label(), cVals[i].Label())
			}
		}
	})

	t.Run("GameStatus", func(t *testing.T) {
		mVals := []GameStatus{GameStatusScheduled, GameStatusLive, GameStatusFinished}
		cVals := championships.AllGameStatuses()
		if len(mVals) != len(cVals) {
			t.Fatalf("count mismatch: models=%d championships=%d", len(mVals), len(cVals))
		}
		for i := range mVals {
			if string(mVals[i]) != string(cVals[i]) || mVals[i].IsValid() != cVals[i].IsValid() || mVals[i].Label() != cVals[i].Label() {
				t.Errorf("mismatch at %d: models=(%q,%v,%q) championships=(%q,%v,%q)",
					i, mVals[i], mVals[i].IsValid(), mVals[i].Label(), cVals[i], cVals[i].IsValid(), cVals[i].Label())
			}
		}
	})

	t.Run("GameEventType", func(t *testing.T) {
		mVals := []GameEventType{GameEventTypeGoal, GameEventTypeShootoutAttempt, GameEventTypePeriodMark}
		cVals := championships.AllGameEventTypes()
		if len(mVals) != len(cVals) {
			t.Fatalf("count mismatch: models=%d championships=%d", len(mVals), len(cVals))
		}
		for i := range mVals {
			if string(mVals[i]) != string(cVals[i]) || mVals[i].IsValid() != cVals[i].IsValid() {
				t.Errorf("mismatch at %d", i)
			}
		}
	})

	t.Run("PlayerPosition", func(t *testing.T) {
		mVals := []PlayerPosition{
			PlayerPositionGoalkeeper,
			PlayerPositionDefender,
			PlayerPositionForward,
			PlayerPositionUniversal,
		}
		cVals := championships.AllPlayerPositions()
		if len(mVals) != len(cVals) {
			t.Fatalf("count mismatch: models=%d championships=%d", len(mVals), len(cVals))
		}
		for i := range mVals {
			if string(mVals[i]) != string(cVals[i]) || mVals[i].IsValid() != cVals[i].IsValid() || mVals[i].Label() != cVals[i].Label() {
				t.Errorf("mismatch at %d", i)
			}
		}
	})

	t.Run("TeamSide", func(t *testing.T) {
		mVals := []TeamSide{TeamSideHome, TeamSideAway}
		cVals := championships.AllTeamSides()
		if len(mVals) != len(cVals) {
			t.Fatalf("count mismatch: models=%d championships=%d", len(mVals), len(cVals))
		}
		for i := range mVals {
			if string(mVals[i]) != string(cVals[i]) || mVals[i].IsValid() != cVals[i].IsValid() {
				t.Errorf("mismatch at %d", i)
			}
		}
	})

	t.Run("KnockoutTieResolution", func(t *testing.T) {
		mVals := []KnockoutTieResolution{
			KnockoutTieResolutionOvertimeThenShootout,
			KnockoutTieResolutionShootoutOnly,
		}
		cVals := championships.AllKnockoutTieResolutions()
		if len(mVals) != len(cVals) {
			t.Fatalf("count mismatch: models=%d championships=%d", len(mVals), len(cVals))
		}
		for i := range mVals {
			if string(mVals[i]) != string(cVals[i]) || mVals[i].IsValid() != cVals[i].IsValid() || mVals[i].Label() != cVals[i].Label() {
				t.Errorf("mismatch at %d", i)
			}
		}
	})

	t.Run("TieBreakCriterion", func(t *testing.T) {
		mVals := []TieBreakCriterion{
			TieBreakPoints,
			TieBreakHeadToHead,
			TieBreakWins,
			TieBreakGoalDifference,
			TieBreakGoalsFor,
			TieBreakFewestGoalsAgainst,
			TieBreakManualDraw,
		}
		cVals := championships.AllTieBreakCriteria()
		if len(mVals) != len(cVals) {
			t.Fatalf("count mismatch: models=%d championships=%d", len(mVals), len(cVals))
		}
		for i := range mVals {
			if string(mVals[i]) != string(cVals[i]) || mVals[i].IsValid() != cVals[i].IsValid() || mVals[i].Label() != cVals[i].Label() {
				t.Errorf("mismatch at %d", i)
			}
		}
	})
}

func TestChampionshipRulesJSONAndDefaultsParity(t *testing.T) {
	mRules := DefaultChampionshipRules()
	cRules := championships.DefaultRules()

	mJSON, err := json.Marshal(mRules)
	if err != nil {
		t.Fatalf("marshal models rules: %v", err)
	}
	cJSON, err := cRules.MarshalJSON()
	if err != nil {
		t.Fatalf("marshal championships rules: %v", err)
	}

	if string(mJSON) != string(cJSON) {
		t.Fatalf("default rules JSON mismatch:\nmodels:        %s\nchampionships: %s", string(mJSON), string(cJSON))
	}

	expectedKeys := []string{
		`"groups_count"`,
		`"qualifiers_per_group"`,
		`"extra_best_qualifiers"`,
		`"double_round_robin"`,
		`"points_win"`,
		`"points_draw"`,
		`"points_loss"`,
		`"allow_group_overtime_or_shootout"`,
		`"points_overtime_win"`,
		`"points_overtime_loss"`,
		`"tie_break_order"`,
		`"period_minutes"`,
		`"periods_count"`,
		`"rest_seconds"`,
		`"countdown_seconds"`,
		`"overtime_minutes"`,
		`"knockout_tie_resolution"`,
		`"has_third_place_match"`,
		`"max_assists_per_goal"`,
	}

	lastIdx := -1
	s := string(cJSON)
	for _, key := range expectedKeys {
		idx := strings.Index(s, key)
		if idx <= lastIdx {
			t.Fatalf("key %s out of order in %s", key, s)
		}
		lastIdx = idx
	}

	if mRules.TotalQualifiers() != cRules.TotalQualifiers() {
		t.Fatalf("TotalQualifiers mismatch: models=%d championships=%d", mRules.TotalQualifiers(), cRules.TotalQualifiers())
	}
}
