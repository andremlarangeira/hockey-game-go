package championships

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type goldenDataset struct {
	Standings  []goldenStandingsScenario  `json:"standings"`
	Bracket    []goldenBracketScenario    `json:"bracket"`
	RoundRobin []goldenRoundRobinScenario `json:"round_robin"`
	SeededDraw []goldenSeededDrawScenario `json:"seeded_draw"`
	Podium     []goldenPodiumScenario     `json:"podium"`
	RulesParse []goldenRulesParseScenario `json:"rules_parse"`
	Errors     []goldenErrorScenario      `json:"errors"`
}

type goldenStandingsScenario struct {
	Name              string                    `json:"name"`
	Rules             Rules                     `json:"rules"`
	Teams             []Team                    `json:"teams"`
	Games             []Game                    `json:"games"`
	ManualResolutions ManualTieResolutions      `json:"manual_resolutions"`
	Expected          map[string]GroupStandings `json:"expected"`
}

type goldenBracketScenario struct {
	Name      string                    `json:"name"`
	Rules     Rules                     `json:"rules"`
	Standings map[string]GroupStandings `json:"standings"`
	Expected  []KnockoutSlot            `json:"expected"`
}

type goldenRoundRobinScenario struct {
	Name             string         `json:"name"`
	GroupCode        string         `json:"group_code"`
	Teams            []Team         `json:"teams"`
	DoubleRoundRobin bool           `json:"double_round_robin"`
	Expected         []GroupFixture `json:"expected"`
}

type goldenSeededDrawScenario struct {
	Name        string             `json:"name"`
	Teams       []Team             `json:"teams"`
	GroupsCount int                `json:"groups_count"`
	Seed        int                `json:"seed"`
	RndCalls    int                `json:"rnd_calls"`
	Expected    map[string][]int64 `json:"expected"`
}

type goldenPodiumScenario struct {
	Name     string `json:"name"`
	Games    []Game `json:"games"`
	Expected Podium `json:"expected"`
}

type goldenRulesParseScenario struct {
	Name                    string         `json:"name"`
	Input                   map[string]any `json:"input"`
	ExpectedJSON            string         `json:"expected_json"`
	ExpectedTotalQualifiers int            `json:"expected_total_qualifiers"`
}

type goldenErrorScenario struct {
	Name           string                    `json:"name"`
	Op             string                    `json:"op"`
	Rules          Rules                     `json:"rules"`
	Standings      map[string]GroupStandings `json:"standings"`
	Teams          []Team                    `json:"teams"`
	ExplicitGroups map[string][]int64        `json:"explicit_groups"`
	ExpectedError  string                    `json:"expected_error"`
}

func TestChampionshipsPackageOnlyImportsStdlib(t *testing.T) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read championships dir: %v", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(fset, entry.Name(), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", entry.Name(), err)
		}
		for _, imp := range parsed.Imports {
			importPath := strings.Trim(imp.Path.Value, `"`)
			if !isStdlibImport(importPath) {
				t.Fatalf("%s imports non-stdlib package %q", entry.Name(), importPath)
			}
		}
	}

	out, err := exec.Command("go", "list", "-f", `{{join .Imports "\n"}}`, ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list imports failed: %v\n%s", err, string(out))
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		if !isStdlibImport(line) {
			t.Fatalf("go list reported non-stdlib import %q", line)
		}
	}
}

func isStdlibImport(importPath string) bool {
	if strings.HasPrefix(importPath, "app/") || importPath == "app" {
		return false
	}
	firstSegment := importPath
	if idx := strings.IndexByte(importPath, '/'); idx >= 0 {
		firstSegment = importPath[:idx]
	}
	return !strings.Contains(firstSegment, ".")
}

func lcg(seed int) (func(min, max int) int, *int) {
	state := seed
	calls := 0
	return func(min, max int) int {
		calls++
		state = (state*73 + 19) % 1000003
		return min + (state % (max - min + 1))
	}, &calls
}

func loadGoldenDataset(t *testing.T, path string) goldenDataset {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden file %s: %v", path, err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var ds goldenDataset
	if err := dec.Decode(&ds); err != nil {
		t.Fatalf("decode golden file %s: %v", path, err)
	}
	return ds
}

func (d goldenDataset) totalCount() int {
	return len(d.Standings) + len(d.Bracket) + len(d.RoundRobin) + len(d.SeededDraw) + len(d.Podium) + len(d.RulesParse) + len(d.Errors)
}

func TestGoldenScenarios(t *testing.T) {
	path := filepath.Join("..", "tests", "testdata", "championships_golden.json")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat golden file: %v", err)
	}
	if info.Size() > 2*1024*1024 {
		t.Fatalf("championships_golden.json size = %d bytes, exceeds 2 MiB limit", info.Size())
	}

	ds := loadGoldenDataset(t, path)
	if total := ds.totalCount(); total < 300 {
		t.Fatalf("expected >= 300 golden scenarios, got %d", total)
	}

	verifyGoldenDataset(t, ds)
}

func TestGoldenBig(t *testing.T) {
	bigPath := os.Getenv("CHAMPIONSHIP_GOLDEN_BIG")
	if bigPath == "" {
		t.Skip("CHAMPIONSHIP_GOLDEN_BIG not set")
	}

	ds := loadGoldenDataset(t, bigPath)
	if total := ds.totalCount(); total < 5000 {
		t.Fatalf("expected >= 5000 big golden scenarios, got %d", total)
	}

	verifyGoldenDataset(t, ds)
}

func verifyGoldenDataset(t *testing.T, ds goldenDataset) {
	t.Helper()

	t.Run("standings", func(t *testing.T) {
		calc := StandingsCalculator{}
		for _, sc := range ds.Standings {
			got, order, err := calc.Calculate(sc.Rules, sc.Teams, sc.Games, sc.ManualResolutions)
			if err != nil {
				t.Fatalf("%s: Calculate failed: %v", sc.Name, err)
			}
			if len(got) != len(sc.Expected) || len(order) != len(sc.Expected) {
				t.Fatalf("%s: group count mismatch: got=%d want=%d", sc.Name, len(got), len(sc.Expected))
			}
			for _, code := range order {
				wantGS, ok := sc.Expected[code]
				if !ok {
					t.Fatalf("%s: unexpected group %s", sc.Name, code)
				}
				assertGroupStandingsEqual(t, sc.Name+"/"+code, got[code], wantGS)
			}
		}
	})

	t.Run("bracket", func(t *testing.T) {
		planner := BracketPlanner{}
		for _, sc := range ds.Bracket {
			got, err := planner.BuildKnockoutSlots(sc.Rules, sc.Standings)
			if err != nil {
				t.Fatalf("%s: BuildKnockoutSlots failed: %v", sc.Name, err)
			}
			if len(got) != len(sc.Expected) {
				t.Fatalf("%s: slots count = %d, want %d", sc.Name, len(got), len(sc.Expected))
			}
			for i := range sc.Expected {
				if !knockoutSlotEqual(got[i], sc.Expected[i]) {
					t.Fatalf("%s: slot[%d] = %+v, want %+v", sc.Name, i, got[i], sc.Expected[i])
				}
			}
		}
	})

	t.Run("round_robin", func(t *testing.T) {
		planner := GroupDrawPlanner{}
		for _, sc := range ds.RoundRobin {
			got, err := planner.BuildRoundRobinFixtures(sc.GroupCode, sc.Teams, sc.DoubleRoundRobin)
			if err != nil {
				t.Fatalf("%s: BuildRoundRobinFixtures failed: %v", sc.Name, err)
			}
			if !slices.Equal(got, sc.Expected) {
				t.Fatalf("%s: fixtures mismatch:\ngot:  %+v\nwant: %+v", sc.Name, got, sc.Expected)
			}
		}
	})

	t.Run("seeded_draw", func(t *testing.T) {
		planner := GroupDrawPlanner{}
		for _, sc := range ds.SeededDraw {
			rnd, calls := lcg(sc.Seed)
			got, order, err := planner.RandomSeededDraw(sc.Teams, sc.GroupsCount, rnd)
			if err != nil {
				t.Fatalf("%s: RandomSeededDraw failed: %v", sc.Name, err)
			}
			if *calls != sc.RndCalls {
				t.Fatalf("%s: rnd calls = %d, want %d", sc.Name, *calls, sc.RndCalls)
			}
			if len(order) != len(sc.Expected) {
				t.Fatalf("%s: group count = %d, want %d", sc.Name, len(order), len(sc.Expected))
			}
			for _, code := range order {
				gotIDs := make([]int64, len(got[code]))
				for i, team := range got[code] {
					gotIDs[i] = team.ID
				}
				if !slices.Equal(gotIDs, sc.Expected[code]) {
					t.Fatalf("%s group %s: got IDs %v, want %v", sc.Name, code, gotIDs, sc.Expected[code])
				}
			}
		}
	})

	t.Run("podium", func(t *testing.T) {
		resolver := PodiumResolver{}
		for _, sc := range ds.Podium {
			got := resolver.Resolve(sc.Games)
			if !int64PtrEqual(got.ChampionTeamID, sc.Expected.ChampionTeamID) ||
				!int64PtrEqual(got.RunnerUpTeamID, sc.Expected.RunnerUpTeamID) ||
				!int64PtrEqual(got.ThirdPlaceTeamID, sc.Expected.ThirdPlaceTeamID) {
				t.Fatalf("%s: got %+v, want %+v", sc.Name, got, sc.Expected)
			}
		}
	})

	t.Run("rules_parse", func(t *testing.T) {
		for _, sc := range ds.RulesParse {
			gotFromMap, err := RulesFromMap(sc.Input)
			if err != nil {
				t.Fatalf("%s: RulesFromMap failed: %v", sc.Name, err)
			}
			gotJSONBytes, err := json.Marshal(gotFromMap)
			if err != nil {
				t.Fatalf("%s: Marshal failed: %v", sc.Name, err)
			}
			if string(gotJSONBytes) != sc.ExpectedJSON {
				t.Fatalf("%s: JSON mismatch:\ngot:  %s\nwant: %s", sc.Name, string(gotJSONBytes), sc.ExpectedJSON)
			}
			if gotFromMap.TotalQualifiers() != sc.ExpectedTotalQualifiers {
				t.Fatalf("%s: TotalQualifiers = %d, want %d", sc.Name, gotFromMap.TotalQualifiers(), sc.ExpectedTotalQualifiers)
			}

			inputBytes, err := json.Marshal(sc.Input)
			if err != nil {
				t.Fatalf("%s: marshal input: %v", sc.Name, err)
			}
			var unmarshaled Rules
			if err := json.Unmarshal(inputBytes, &unmarshaled); err != nil {
				t.Fatalf("%s: UnmarshalJSON failed: %v", sc.Name, err)
			}
			unmarshaledJSON, err := json.Marshal(unmarshaled)
			if err != nil {
				t.Fatalf("%s: marshal unmarshaled: %v", sc.Name, err)
			}
			if string(unmarshaledJSON) != sc.ExpectedJSON {
				t.Fatalf("%s: roundtrip JSON mismatch:\ngot:  %s\nwant: %s", sc.Name, string(unmarshaledJSON), sc.ExpectedJSON)
			}
		}
	})

	t.Run("errors", func(t *testing.T) {
		bracketPlanner := BracketPlanner{}
		drawPlanner := GroupDrawPlanner{}
		for _, sc := range ds.Errors {
			var err error
			switch sc.Op {
			case "validate_rules":
				err = sc.Rules.Validate()
			case "bracket":
				_, err = bracketPlanner.BuildKnockoutSlots(sc.Rules, sc.Standings)
			case "validate_explicit_groups":
				_, _, err = drawPlanner.ValidateExplicitGroups(sc.Teams, sc.ExplicitGroups, sc.Rules)
			default:
				t.Fatalf("%s: unknown op %q", sc.Name, sc.Op)
			}
			if err == nil {
				t.Fatalf("%s: expected error %q, got nil", sc.Name, sc.ExpectedError)
			}
			if err.Error() != sc.ExpectedError {
				t.Fatalf("%s: error = %q, want %q", sc.Name, err.Error(), sc.ExpectedError)
			}
		}
	})
}

func assertGroupStandingsEqual(t *testing.T, label string, got, want GroupStandings) {
	t.Helper()
	if got.GroupCode != want.GroupCode {
		t.Fatalf("%s: GroupCode = %q, want %q", label, got.GroupCode, want.GroupCode)
	}
	if got.AllGamesFinished != want.AllGamesFinished {
		t.Fatalf("%s: AllGamesFinished = %v, want %v", label, got.AllGamesFinished, want.AllGamesFinished)
	}
	if len(got.UnresolvedTieGroups) != len(want.UnresolvedTieGroups) {
		t.Fatalf("%s: UnresolvedTieGroups = %v, want %v", label, got.UnresolvedTieGroups, want.UnresolvedTieGroups)
	}
	for i := range want.UnresolvedTieGroups {
		if !slices.Equal(got.UnresolvedTieGroups[i], want.UnresolvedTieGroups[i]) {
			t.Fatalf("%s: UnresolvedTieGroups[%d] = %v, want %v", label, i, got.UnresolvedTieGroups[i], want.UnresolvedTieGroups[i])
		}
	}
	if len(got.Rows) != len(want.Rows) {
		t.Fatalf("%s: rows len = %d, want %d", label, len(got.Rows), len(want.Rows))
	}
	for i := range want.Rows {
		if !standingRowEqual(got.Rows[i], want.Rows[i]) {
			t.Fatalf("%s: row[%d] = %+v, want %+v", label, i, got.Rows[i], want.Rows[i])
		}
	}
}

func standingRowEqual(a, b StandingRow) bool {
	return a.Position == b.Position &&
		a.TeamID == b.TeamID &&
		a.TeamName == b.TeamName &&
		stringPtrEqual(a.TeamLogoURL, b.TeamLogoURL) &&
		a.PrimaryColor == b.PrimaryColor &&
		a.GroupCode == b.GroupCode &&
		a.Points == b.Points &&
		a.Played == b.Played &&
		a.Wins == b.Wins &&
		a.Draws == b.Draws &&
		a.Losses == b.Losses &&
		a.GoalsFor == b.GoalsFor &&
		a.GoalsAgainst == b.GoalsAgainst &&
		a.GoalDifference == b.GoalDifference &&
		a.Qualifies == b.Qualifies &&
		a.TiedWithNext == b.TiedWithNext &&
		stringPtrEqual(a.ResolvedByCriterion, b.ResolvedByCriterion)
}

func knockoutSlotEqual(a, b KnockoutSlot) bool {
	return a.Phase == b.Phase &&
		a.RoundNumber == b.RoundNumber &&
		a.SlotKey == b.SlotKey &&
		a.BracketPosition == b.BracketPosition &&
		a.HomeSource == b.HomeSource &&
		a.AwaySource == b.AwaySource &&
		int64PtrEqual(a.HomeTeamID, b.HomeTeamID) &&
		int64PtrEqual(a.AwayTeamID, b.AwayTeamID) &&
		a.IsBye == b.IsBye
}

func int64PtrEqual(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func stringPtrEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (g goldenBracketScenario) String() string {
	return fmt.Sprintf("bracket:%s", g.Name)
}
