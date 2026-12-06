package models

import "time"

type ChampionshipPlayer struct {
	ID                 int64          `json:"id"`
	UserID             int64          `json:"user_id"`
	ChampionshipID     int64          `json:"championship_id"`
	ChampionshipTeamID int64          `json:"championship_team_id"`
	Name               string         `json:"name"`
	JerseyNumber       int            `json:"jersey_number"`
	Position           PlayerPosition `json:"position" db:",default"`
	IsGoalkeeper       bool           `json:"is_goalkeeper" db:",default"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`

	User         *User             `json:"user,omitzero" model:"belongs_to"`
	Championship *Championship     `json:"championship,omitzero" model:"belongs_to"`
	Team         *ChampionshipTeam `json:"team,omitzero" model:"belongs_to,foreign_key=championship_team_id"`
}

func (p *ChampionshipPlayer) SetUserID(userID int64) {
	p.UserID = userID
}

func (ChampionshipPlayer) TenantRefs() map[string]string {
	return map[string]string{
		"championship_id":      "championships",
		"championship_team_id": "championship_teams",
	}
}

func (ChampionshipPlayer) UpdatableColumns() []string {
	return []string{
		"championship_id",
		"championship_team_id",
		"name",
		"jersey_number",
		"position",
		"is_goalkeeper",
	}
}
