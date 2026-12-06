package models

import (
	"time"
	"uuid"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
)

type HockeyMatch struct {
	ID              int64                     `json:"id"`
	UserID          int64                     `json:"user_id"`
	ClientUUID      *uuid.UUID                `json:"client_uuid"`
	HomeScore       int                       `json:"home_score" db:",default"`
	AwayScore       int                       `json:"away_score" db:",default"`
	Settings        db.JSON[MatchSettings]    `json:"settings"`
	Roster          db.JSON[MatchRoster]      `json:"roster"`
	Timeline        *db.JSON[[]TimelineEvent] `json:"timeline"`
	StartedAt       *time.Time                `json:"started_at"`
	FinishedAt      *time.Time                `json:"finished_at"`
	PublicTokenHash *string                   `json:"-"`
	PublicTokenEnc  *crypt.Encrypted[string]  `json:"-"`
	PublicEnabledAt *time.Time                `json:"-"`
	CreatedAt       time.Time                 `json:"created_at"`
	UpdatedAt       time.Time                 `json:"updated_at"`

	User         *User         `json:"user,omitzero" model:"belongs_to"`
	Goals        []Goal        `json:"goals,omitzero" model:"has_many,foreign_key=match_id"`
	MatchPlayers []MatchPlayer `json:"match_players,omitzero" model:"has_many,foreign_key=match_id"`
	GoalsCount   *int          `json:"goals_count,omitzero" model:"count"`
}

func (HockeyMatch) TableName() string {
	return "matches"
}

func (m *HockeyMatch) SetUserID(userID int64) {
	m.UserID = userID
}

func (HockeyMatch) UpdatableColumns() []string {
	return []string{
		"client_uuid",
		"home_score",
		"away_score",
		"settings",
		"roster",
		"timeline",
		"started_at",
		"finished_at",
	}
}
