package championships

import "fmt"

const (
	// MaxGroups matches UpdateChampionshipRulesRequest ('between:1,8').
	MaxGroups = 8
	// MaxGroupLetters matches the A-Z single-letter group code bound.
	MaxGroupLetters = 26
	// MaxTeams caps total teams per championship to keep round-robin and bracket work bounded.
	MaxTeams = 64
	// MaxTeamsPerGroup caps teams within any single group.
	MaxTeamsPerGroup = 16
	// MaxSlotKeyLen matches championship_games.slot_key string(32).
	MaxSlotKeyLen = 32
)

// Team represents a championship-enrolled team in pure domain computations.
type Team struct {
	ID             int64   `json:"id"`
	Name           string  `json:"name"`
	LogoURL        *string `json:"logo_url"`
	PrimaryColor   string  `json:"primary_color"`
	GroupCode      string  `json:"group_code"`
	GroupDrawOrder *int    `json:"group_draw_order"`
	SeedPot        *int    `json:"seed_pot"`
}

// Player represents a championship player used in pure summary calculations.
type Player struct {
	ID           int64          `json:"id"`
	TeamID       int64          `json:"team_id"`
	Name         string         `json:"name"`
	JerseyNumber int            `json:"jersey_number"`
	Position     PlayerPosition `json:"position"`
	IsGoalkeeper bool           `json:"is_goalkeeper"`
}

// Game represents a championship match in pure domain computations.
type Game struct {
	ID                int64      `json:"id"`
	Phase             GamePhase  `json:"phase"`
	GroupCode         string     `json:"group_code"`
	RoundNumber       int        `json:"round_number"`
	LegNumber         int        `json:"leg_number"`
	SlotKey           string     `json:"slot_key"`
	BracketPosition   *int       `json:"bracket_position"`
	HomeSource        string     `json:"home_source"`
	AwaySource        string     `json:"away_source"`
	HomeTeamID        *int64     `json:"home_team_id"`
	AwayTeamID        *int64     `json:"away_team_id"`
	Status            GameStatus `json:"status"`
	IsBye             bool       `json:"is_bye"`
	HomeRegularScore  int        `json:"home_regular_score"`
	AwayRegularScore  int        `json:"away_regular_score"`
	WentToOvertime    bool       `json:"went_to_overtime"`
	WentToShootout    bool       `json:"went_to_shootout"`
	HomeShootoutScore int        `json:"home_shootout_score"`
	AwayShootoutScore int        `json:"away_shootout_score"`
	WinnerTeamID      *int64     `json:"winner_team_id"`
}

// GameEvent represents an event recorded on a championship game.
type GameEvent struct {
	GameID               int64         `json:"game_id"`
	Type                 GameEventType `json:"type"`
	Side                 TeamSide      `json:"side"`
	PrimaryPlayerID      *int64        `json:"primary_player_id"`
	FirstAssistPlayerID  *int64        `json:"first_assist_player_id"`
	SecondAssistPlayerID *int64        `json:"second_assist_player_id"`
	IsOvertime           bool          `json:"is_overtime"`
	ShootoutScored       bool          `json:"shootout_scored"`
	PeriodMarkType       string        `json:"period_mark_type"`
	Deleted              bool          `json:"deleted"`
}

// GameScoreSummary holds recomputed scores and period flags from active game events.
type GameScoreSummary struct {
	HomeRegularScore  int  `json:"home_regular_score"`
	AwayRegularScore  int  `json:"away_regular_score"`
	HomeShootoutScore int  `json:"home_shootout_score"`
	AwayShootoutScore int  `json:"away_shootout_score"`
	WentToOvertime    bool `json:"went_to_overtime"`
	WentToShootout    bool `json:"went_to_shootout"`
}

// GameDecision holds the resolved winner and loser team IDs for a finished game (nil on draw).
type GameDecision struct {
	WinnerTeamID *int64 `json:"winner_team_id"`
	LoserTeamID  *int64 `json:"loser_team_id"`
}

// StandingRow mirrors App\Championships\Data\StandingRow.
type StandingRow struct {
	Position            int     `json:"position"`
	TeamID              int64   `json:"team_id"`
	TeamName            string  `json:"team_name"`
	TeamLogoURL         *string `json:"team_logo_url"`
	PrimaryColor        string  `json:"primary_color"`
	GroupCode           string  `json:"group_code"`
	Points              int     `json:"points"`
	Played              int     `json:"played"`
	Wins                int     `json:"wins"`
	Draws               int     `json:"draws"`
	Losses              int     `json:"losses"`
	GoalsFor            int     `json:"goals_for"`
	GoalsAgainst        int     `json:"goals_against"`
	GoalDifference      int     `json:"goal_difference"`
	Qualifies           bool    `json:"qualifies"`
	TiedWithNext        bool    `json:"tied_with_next"`
	ResolvedByCriterion *string `json:"resolved_by_criterion"`
}

// GroupStandings mirrors App\Championships\Data\GroupStandings.
type GroupStandings struct {
	GroupCode           string        `json:"group_code"`
	Rows                []StandingRow `json:"rows"`
	AllGamesFinished    bool          `json:"all_games_finished"`
	UnresolvedTieGroups [][]int64     `json:"unresolved_tie_groups"`
}

// GroupFixture represents a generated round-robin group game specification.
type GroupFixture struct {
	RoundNumber int    `json:"round_number"`
	LegNumber   int    `json:"leg_number"`
	SlotKey     string `json:"slot_key"`
	HomeSource  string `json:"home_source"`
	AwaySource  string `json:"away_source"`
	HomeTeamID  int64  `json:"home_team_id"`
	AwayTeamID  int64  `json:"away_team_id"`
}

// KnockoutSlot represents a knockout bracket slot specification.
type KnockoutSlot struct {
	Phase           GamePhase `json:"phase"`
	RoundNumber     int       `json:"round_number"`
	SlotKey         string    `json:"slot_key"`
	BracketPosition int       `json:"bracket_position"`
	HomeSource      string    `json:"home_source"`
	AwaySource      string    `json:"away_source"`
	HomeTeamID      *int64    `json:"home_team_id"`
	AwayTeamID      *int64    `json:"away_team_id"`
	IsBye           bool      `json:"is_bye"`
}

// Podium mirrors App\Championships\Data\Podium.
type Podium struct {
	ChampionTeamID   *int64 `json:"champion_team_id"`
	RunnerUpTeamID   *int64 `json:"runner_up_team_id"`
	ThirdPlaceTeamID *int64 `json:"third_place_team_id"`
}

// PlayerLeaderRow mirrors App\Championships\Data\PlayerLeaderRow.
type PlayerLeaderRow struct {
	PlayerID     int64   `json:"player_id"`
	PlayerName   string  `json:"player_name"`
	JerseyNumber int     `json:"jersey_number"`
	TeamID       int64   `json:"team_id"`
	TeamName     string  `json:"team_name"`
	TeamLogoURL  *string `json:"team_logo_url"`
	Goals        int     `json:"goals"`
	Assists      int     `json:"assists"`
	Points       int     `json:"points"`
	GamesPlayed  int     `json:"games_played"`
}

// Summary mirrors App\Championships\Data\ChampionshipSummary.
type Summary struct {
	StandingsByGroup map[string]GroupStandings `json:"standings_by_group"`
	StandingsOrder   []string                  `json:"standings_order"`
	Podium           Podium                    `json:"podium"`
	TotalGames       int                       `json:"total_games"`
	FinishedGames    int                       `json:"finished_games"`
	TotalGoals       int                       `json:"total_goals"`
	TopScorers       []PlayerLeaderRow         `json:"top_scorers"`
	TopAssists       []PlayerLeaderRow         `json:"top_assists"`
	TopPointLeaders  []PlayerLeaderRow         `json:"top_point_leaders"`
}

// ManualTieResolutions stores ordered tie-break lists per group code.
type ManualTieResolutions map[string][][]int64

// DrawState captures existing persisted group-draw state for pure planning.
type DrawState struct {
	Status            ChampionshipStatus
	BracketGenerated  bool
	ExistingGames     []Game
	HasRecordedEvents bool
}

// DrawOptions captures inputs for PlanGroupDraw.
type DrawOptions struct {
	Redraw         bool
	Reason         string
	ExplicitGroups map[string][]int64
}

// TeamAssignment records a team's assigned group and draw order.
type TeamAssignment struct {
	TeamID         int64
	GroupCode      string
	GroupDrawOrder int
}

// GroupDrawPlan describes the deterministic outcome of planning a group draw.
type GroupDrawPlan struct {
	NoOp            bool
	ShouldResetOld  bool
	Assignments     []TeamAssignment
	FixturesByGroup map[string][]GroupFixture
	GroupOrder      []string
}

// ReopenState captures championship state needed to evaluate reopening a game.
type ReopenState struct {
	Status             ChampionshipStatus
	BracketGenerated   bool
	KnockoutHasEvents  bool
	DependentHasEvents bool
}

// DependentSlotClear records which team slots should be cleared in a dependent knockout game.
type DependentSlotClear struct {
	SlotKey   string
	ClearHome bool
	ClearAway bool
}

// ReopenPlan describes the pure validation and side-effect plan of reopening a finished game.
type ReopenPlan struct {
	ShouldResetBracket    bool
	DependentClears       []DependentSlotClear
	NewChampionshipStatus ChampionshipStatus
	ClearCompletedAt      bool
}

// IsValidGroupCode checks that group_code matches ^[A-Z]$.
func IsValidGroupCode(code string) bool {
	return len(code) == 1 && code[0] >= 'A' && code[0] <= 'Z'
}

// IsValidSlotKey checks that slot_key is non-empty and within the 32-char schema limit.
func IsValidSlotKey(key string) bool {
	return len(key) > 0 && len(key) <= MaxSlotKeyLen
}

func validateTeamsUniquePositive(teams []Team) error {
	if len(teams) > MaxTeams {
		return newError(KindInvalidInput, fmt.Sprintf("O campeonato suporta no máximo %d equipes.", MaxTeams))
	}
	seen := make(map[int64]struct{}, len(teams))
	for _, team := range teams {
		if team.ID <= 0 {
			return newError(KindInvalidInput, "ID de equipe inválido.")
		}
		if _, exists := seen[team.ID]; exists {
			return newError(KindInvalidInput, fmt.Sprintf("Equipe #%d duplicada na entrada.", team.ID))
		}
		seen[team.ID] = struct{}{}
	}
	return nil
}

func int64Ptr(v int64) *int64 {
	return &v
}

func stringPtr(v string) *string {
	return &v
}
