package models

import "time"

type ChampionshipGame struct {
	ID                int64      `json:"id"`
	UserID            int64      `json:"user_id"`
	ChampionshipID    int64      `json:"championship_id"`
	Phase             GamePhase  `json:"phase"`
	GroupCode         *string    `json:"group_code"`
	RoundNumber       int        `json:"round_number" db:",default"`
	LegNumber         int        `json:"leg_number" db:",default"`
	SlotKey           string     `json:"slot_key"`
	BracketPosition   *int       `json:"bracket_position"`
	HomeSource        string     `json:"home_source"`
	AwaySource        string     `json:"away_source"`
	HomeTeamID        *int64     `json:"home_team_id"`
	AwayTeamID        *int64     `json:"away_team_id"`
	Venue             *string    `json:"venue"`
	ScheduledAt       *time.Time `json:"scheduled_at"`
	Status            GameStatus `json:"status" db:",default"`
	IsBye             bool       `json:"is_bye" db:",default"`
	HomeRegularScore  int        `json:"home_regular_score" db:",default"`
	AwayRegularScore  int        `json:"away_regular_score" db:",default"`
	WentToOvertime    bool       `json:"went_to_overtime" db:",default"`
	WentToShootout    bool       `json:"went_to_shootout" db:",default"`
	HomeShootoutScore int        `json:"home_shootout_score" db:",default"`
	AwayShootoutScore int        `json:"away_shootout_score" db:",default"`
	WinnerTeamID      *int64     `json:"winner_team_id"`
	StartedAt         *time.Time `json:"started_at"`
	FinishedAt        *time.Time `json:"finished_at"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`

	User         *User                   `json:"user,omitzero" model:"belongs_to"`
	Championship *Championship           `json:"championship,omitzero" model:"belongs_to"`
	HomeTeam     *ChampionshipTeam       `json:"home_team,omitzero" model:"belongs_to,foreign_key=home_team_id"`
	AwayTeam     *ChampionshipTeam       `json:"away_team,omitzero" model:"belongs_to,foreign_key=away_team_id"`
	WinnerTeam   *ChampionshipTeam       `json:"winner_team,omitzero" model:"belongs_to,foreign_key=winner_team_id"`
	Events       []ChampionshipGameEvent `json:"events,omitzero" model:"has_many,scope=WithoutDeleted"`
	AllEvents    []ChampionshipGameEvent `json:"all_events,omitzero" model:"has_many,foreign_key=championship_game_id"`
}

func (g *ChampionshipGame) SetUserID(userID int64) {
	g.UserID = userID
}

func (ChampionshipGame) TenantRefs() map[string]string {
	return map[string]string{
		"championship_id": "championships",
		"home_team_id":    "championship_teams",
		"away_team_id":    "championship_teams",
		"winner_team_id":  "championship_teams",
	}
}

func (ChampionshipGame) UpdatableColumns() []string {
	return []string{
		"championship_id",
		"phase",
		"group_code",
		"round_number",
		"leg_number",
		"slot_key",
		"bracket_position",
		"home_source",
		"away_source",
		"home_team_id",
		"away_team_id",
		"venue",
		"scheduled_at",
		"status",
		"is_bye",
		"home_regular_score",
		"away_regular_score",
		"went_to_overtime",
		"went_to_shootout",
		"home_shootout_score",
		"away_shootout_score",
		"winner_team_id",
		"started_at",
		"finished_at",
	}
}
