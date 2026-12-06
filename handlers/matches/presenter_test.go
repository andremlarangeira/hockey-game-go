package matches

import (
	"slices"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/models"
)

func TestExtractUniqueScorersFromGoalsParityAndOrder(t *testing.T) {
	p1ID := int64(101)
	p2ID := int64(102)
	roster := models.MatchRoster{
		Home: models.RosterTeam{
			Name:  "Verdes",
			Color: "#166534",
			Players: []models.RosterPlayer{
				{ID: p1ID, Name: "Roster Um", JerseyNumber: 7},
			},
		},
		Away: models.RosterTeam{
			Name:  "Azuis",
			Color: "#2563eb",
			Players: []models.RosterPlayer{
				{ID: p2ID, Name: "Roster Dois", JerseyNumber: 9},
			},
		},
	}

	match := models.HockeyMatch{
		HomeScore: 4,
		AwayScore: 2,
		Roster:    db.NewJSON(roster),
	}

	goals := []models.Goal{
		{ID: 1, Team: "home", ScorerName: "  João   Silva  "},
		{ID: 2, Team: "home", ScorerName: "João Silva"},
		{ID: 3, Team: "away", ScorerID: &p2ID, ScorerName: "   "},
		{ID: 4, Team: "home", ScorerName: "Pedro"},
		{ID: 5, Team: "away", ScorerName: "Quarto Ignorado"},
	}

	got := ExtractUniqueScorersFromGoals(roster, goals, 3)
	want := []string{"João Silva", "Roster Dois", "Pedro"}
	if !slices.Equal(got, want) {
		t.Fatalf("ExtractUniqueScorersFromGoals = %v, want %v", got, want)
	}

	props := BuildPublicProps(match, goals, time.UTC)
	showGoals := props["goals"].([]ShowGoalView)
	fromProps := ExtractUniqueScorers(showGoals, 3)
	if !slices.Equal(got, fromProps) {
		t.Fatalf("parity mismatch: direct=%v vs props=%v", got, fromProps)
	}

	// Empty ScorerName without roster match falls back to "Jogador removido".
	orphanGoals := []models.Goal{
		{ID: 10, Team: "home", ScorerName: "   "},
	}
	gotOrphan := ExtractUniqueScorersFromGoals(roster, orphanGoals, 3)
	if !slices.Equal(gotOrphan, []string{removedPlayerLabel}) {
		t.Fatalf("orphan fallback = %v, want [%q]", gotOrphan, removedPlayerLabel)
	}
}
