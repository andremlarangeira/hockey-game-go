package championships

import (
	"errors"
	"testing"
)

func TestParseChampionshipEnums(t *testing.T) {
	checkInvalid := func(t *testing.T, name string, err error) {
		t.Helper()
		if !errors.Is(err, ErrInvalidEnum) {
			t.Fatalf("%s invalid: err = %v, want ErrInvalidEnum", name, err)
		}
		var domainErr *Error
		if !errors.As(err, &domainErr) || domainErr.Kind != KindInvalidEnum || domainErr.Message == "" {
			t.Fatalf("%s invalid: expected *Error with KindInvalidEnum and message, got %#v", name, err)
		}
	}

	for _, s := range AllChampionshipStatuses() {
		got, err := ParseChampionshipStatus(string(s))
		if err != nil || got != s {
			t.Fatalf("ParseChampionshipStatus(%q) = (%q, %v)", s, got, err)
		}
	}
	for _, bad := range []string{"", "unknown", "DRAFT", "draft "} {
		_, err := ParseChampionshipStatus(bad)
		checkInvalid(t, "ChampionshipStatus", err)
	}

	for _, p := range AllGamePhases() {
		got, err := ParseGamePhase(string(p))
		if err != nil || got != p {
			t.Fatalf("ParseGamePhase(%q) = (%q, %v)", p, got, err)
		}
	}
	for _, bad := range []string{"", "unknown", "FINAL"} {
		_, err := ParseGamePhase(bad)
		checkInvalid(t, "GamePhase", err)
	}

	for _, s := range AllGameStatuses() {
		got, err := ParseGameStatus(string(s))
		if err != nil || got != s {
			t.Fatalf("ParseGameStatus(%q) = (%q, %v)", s, got, err)
		}
	}
	for _, bad := range []string{"", "cancelled", "LIVE"} {
		_, err := ParseGameStatus(bad)
		checkInvalid(t, "GameStatus", err)
	}

	for _, et := range AllGameEventTypes() {
		got, err := ParseGameEventType(string(et))
		if err != nil || got != et {
			t.Fatalf("ParseGameEventType(%q) = (%q, %v)", et, got, err)
		}
	}
	for _, bad := range []string{"", "penalty", "GOAL"} {
		_, err := ParseGameEventType(bad)
		checkInvalid(t, "GameEventType", err)
	}

	for _, pos := range AllPlayerPositions() {
		got, err := ParsePlayerPosition(string(pos))
		if err != nil || got != pos {
			t.Fatalf("ParsePlayerPosition(%q) = (%q, %v)", pos, got, err)
		}
	}
	for _, bad := range []string{"", "coach", "FORWARD"} {
		_, err := ParsePlayerPosition(bad)
		checkInvalid(t, "PlayerPosition", err)
	}

	for _, side := range AllTeamSides() {
		got, err := ParseTeamSide(string(side))
		if err != nil || got != side {
			t.Fatalf("ParseTeamSide(%q) = (%q, %v)", side, got, err)
		}
	}
	for _, bad := range []string{"", "neutral", "HOME"} {
		_, err := ParseTeamSide(bad)
		checkInvalid(t, "TeamSide", err)
	}

	for _, res := range AllKnockoutTieResolutions() {
		got, err := ParseKnockoutTieResolution(string(res))
		if err != nil || got != res {
			t.Fatalf("ParseKnockoutTieResolution(%q) = (%q, %v)", res, got, err)
		}
	}
	for _, bad := range []string{"", "golden_goal", "SHOOTOUT_ONLY"} {
		_, err := ParseKnockoutTieResolution(bad)
		checkInvalid(t, "KnockoutTieResolution", err)
	}

	for _, crit := range AllTieBreakCriteria() {
		got, err := ParseTieBreakCriterion(string(crit))
		if err != nil || got != crit {
			t.Fatalf("ParseTieBreakCriterion(%q) = (%q, %v)", crit, got, err)
		}
	}
	for _, bad := range []string{"", "coin_flip", "POINTS"} {
		_, err := ParseTieBreakCriterion(bad)
		checkInvalid(t, "TieBreakCriterion", err)
	}
}
