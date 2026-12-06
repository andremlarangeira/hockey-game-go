package draw

import (
	"encoding/json/v2"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type goldenScenario struct {
	Players []Player `json:"players"`
	Mode    string   `json:"mode"`
	Size    int      `json:"size"`
	Seed    int      `json:"seed"`
	Result  Result   `json:"result"`
}

func loadGoldenScenarios(t *testing.T) []goldenScenario {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join("..", "tests", "testdata", "balanced_draw_golden.json"))
	if err != nil {
		t.Fatalf("read golden json: %v", err)
	}

	var scenarios []goldenScenario
	if err := json.Unmarshal(raw, &scenarios); err != nil {
		t.Fatalf("unmarshal golden json: %v", err)
	}
	if len(scenarios) != 8 {
		t.Fatalf("expected 8 golden scenarios, got %d", len(scenarios))
	}

	return scenarios
}

func lcg(seed int) func(min, max int) int {
	state := seed
	return func(min, max int) int {
		state = (state*73 + 19) % 1000003
		return min + (state % (max - min + 1))
	}
}

func TestBalancedDrawMatchesGoldenScenarios(t *testing.T) {
	scenarios := loadGoldenScenarios(t)

	for i, sc := range scenarios {
		name := fmt.Sprintf("scenario_%d_%s_size_%d_seed_%d", i+1, sc.Mode, sc.Size, sc.Seed)
		t.Run(name, func(t *testing.T) {
			got, err := Draw(sc.Players, sc.Mode, sc.Size, lcg(sc.Seed), "", "")
			if err != nil {
				t.Fatalf("Draw returned error: %v", err)
			}

			assertResultMatchesGolden(t, got, sc.Result)

			encoded, err := json.Marshal(got)
			if err != nil {
				t.Fatalf("marshal result: %v", err)
			}
			encodedStr := string(encoded)
			if strings.Contains(encodedStr, `"reserves":null`) {
				t.Fatalf("expected reserves to serialize as [] rather than null: %s", encodedStr)
			}
			if strings.Contains(encodedStr, `"teams":null`) {
				t.Fatalf("expected teams to serialize as array rather than null: %s", encodedStr)
			}
		})
	}
}

func TestBalancedDrawGoldenIsSeedSensitive(t *testing.T) {
	scenarios := loadGoldenScenarios(t)

	changed := 0
	for _, sc := range scenarios {
		alt, err := Draw(sc.Players, sc.Mode, sc.Size, lcg(sc.Seed+1), "", "")
		if err != nil {
			t.Fatalf("Draw with alt seed %d: %v", sc.Seed+1, err)
		}
		if !resultsEqual(alt, sc.Result) {
			changed++
		}
	}

	if changed == 0 {
		t.Fatal("changing seed did not alter any golden scenario result; golden test is not discriminating")
	}
}

func TestBalancedDrawConsumesExpectedRndCalls(t *testing.T) {
	scenarios := loadGoldenScenarios(t)
	// Scenario index 5 (#6 1-based): n=24, all levels=3.0, mode=players, size=4, seed=4242.
	sc := scenarios[5]
	n := len(sc.Players)
	teamCount := n / sc.Size
	participantCount := teamCount * sc.Size

	base := lcg(sc.Seed)
	calls := 0
	countingRnd := func(min, max int) int {
		calls++
		return base(min, max)
	}

	got, err := Draw(sc.Players, sc.Mode, sc.Size, countingRnd, "", "")
	if err != nil {
		t.Fatalf("Draw failed: %v", err)
	}
	assertResultMatchesGolden(t, got, sc.Result)

	// Exact rnd consumption for all-equal levels:
	// - Per attempt (240 total):
	//   1) Fisher-Yates shuffle(present) loops i = n-1 down to 1 -> (n - 1) rnd calls.
	//   2) Scoring draws 1 random noise per participant -> participantCount rnd calls.
	// - Team order shuffle: since all levels are equal, attempt 0 achieves spread score 0
	//   and score < bestScore (0 < 0) is false for attempts 1..239, so shuffle(teams)
	//   executes exactly once -> (teamCount - 1) rnd calls.
	if drawAttempts != 240 {
		t.Fatalf("drawAttempts = %d, want 240", drawAttempts)
	}
	wantCalls := 240*((n-1)+participantCount) + (teamCount - 1)
	if calls != wantCalls {
		t.Fatalf("rnd call count = %d, want %d (240*((%d-1)+%d)+(%d-1))", calls, wantCalls, n, participantCount, teamCount)
	}
}

func assertResultMatchesGolden(t *testing.T, got, want Result) {
	t.Helper()

	if got.Teams == nil {
		t.Fatal("got.Teams is nil")
	}
	if got.Reserves == nil {
		t.Fatal("got.Reserves is nil")
	}
	if len(got.Teams) != len(want.Teams) {
		t.Fatalf("teams len = %d, want %d", len(got.Teams), len(want.Teams))
	}
	for i := range want.Teams {
		gt := got.Teams[i]
		wt := want.Teams[i]
		if gt.ID != wt.ID {
			t.Errorf("team[%d].ID = %q, want %q", i, gt.ID, wt.ID)
		}
		if gt.Name != wt.Name {
			t.Errorf("team[%d].Name = %q, want %q", i, gt.Name, wt.Name)
		}
		if gt.Color != wt.Color {
			t.Errorf("team[%d].Color = %q, want %q", i, gt.Color, wt.Color)
		}
		if math.Abs(gt.Total-wt.Total) > 1e-9 {
			t.Errorf("team[%d].Total = %v, want %v", i, gt.Total, wt.Total)
		}
		if math.Abs(gt.Average-wt.Average) > 1e-9 {
			t.Errorf("team[%d].Average = %v, want %v", i, gt.Average, wt.Average)
		}
		if len(gt.Players) != len(wt.Players) {
			t.Fatalf("team[%d].Players len = %d, want %d", i, len(gt.Players), len(wt.Players))
		}
		for j := range wt.Players {
			assertPlayerEqual(t, fmt.Sprintf("team[%d].players[%d]", i, j), gt.Players[j], wt.Players[j])
		}
	}

	if len(got.Reserves) != len(want.Reserves) {
		t.Fatalf("reserves len = %d, want %d", len(got.Reserves), len(want.Reserves))
	}
	for i := range want.Reserves {
		assertPlayerEqual(t, fmt.Sprintf("reserves[%d]", i), got.Reserves[i], want.Reserves[i])
	}
}

func assertPlayerEqual(t *testing.T, label string, got, want Player) {
	t.Helper()

	if got.ID != want.ID ||
		got.Name != want.Name ||
		got.JerseyNumber != want.JerseyNumber ||
		math.Abs(got.Level-want.Level) > 1e-9 ||
		got.Present != want.Present ||
		!stringPtrEqual(got.PhotoURL, want.PhotoURL) {
		t.Errorf("%s = %+v, want %+v", label, got, want)
	}
}

func stringPtrEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func resultsEqual(a, b Result) bool {
	if len(a.Teams) != len(b.Teams) || len(a.Reserves) != len(b.Reserves) {
		return false
	}
	for i := range a.Teams {
		if a.Teams[i].ID != b.Teams[i].ID ||
			a.Teams[i].Name != b.Teams[i].Name ||
			a.Teams[i].Color != b.Teams[i].Color ||
			len(a.Teams[i].Players) != len(b.Teams[i].Players) {
			return false
		}
		for j := range a.Teams[i].Players {
			if a.Teams[i].Players[j].ID != b.Teams[i].Players[j].ID {
				return false
			}
		}
	}
	for i := range a.Reserves {
		if a.Reserves[i].ID != b.Reserves[i].ID {
			return false
		}
	}
	return true
}
