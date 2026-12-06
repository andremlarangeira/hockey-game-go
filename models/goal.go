package models

import "time"

type Goal struct {
	ID               int64     `json:"id"`
	UserID           int64     `json:"user_id"`
	MatchID          int64     `json:"match_id"`
	Team             string    `json:"team"`
	ScorerID         *int64    `json:"scorer_id"`
	AssistID         *int64    `json:"assist_id"`
	ScorerName       string    `json:"scorer_name"`
	AssistName       *string   `json:"assist_name"`
	Period           int       `json:"period"`
	ElapsedSeconds   int       `json:"elapsed_seconds"`
	RemainingSeconds int       `json:"remaining_seconds"`
	RecordedAt       time.Time `json:"recorded_at"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`

	User        *User        `json:"user,omitzero" model:"belongs_to"`
	HockeyMatch *HockeyMatch `json:"hockey_match,omitzero" model:"belongs_to,foreign_key=match_id"`
	Scorer      *Player      `json:"scorer,omitzero" model:"belongs_to,foreign_key=scorer_id"`
	Assist      *Player      `json:"assist,omitzero" model:"belongs_to,foreign_key=assist_id"`
}

func (g *Goal) SetUserID(userID int64) {
	g.UserID = userID
}

func (Goal) TenantRefs() map[string]string {
	return map[string]string{
		"match_id":  "matches",
		"scorer_id": "players",
		"assist_id": "players",
	}
}

func (Goal) UpdatableColumns() []string {
	return []string{
		"match_id",
		"team",
		"scorer_id",
		"assist_id",
		"scorer_name",
		"assist_name",
		"period",
		"elapsed_seconds",
		"remaining_seconds",
		"recorded_at",
	}
}
