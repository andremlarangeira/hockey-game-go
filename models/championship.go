package models

import (
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/championships"
)

type Championship struct {
	ID                   int64                                        `json:"id"`
	UserID               int64                                        `json:"user_id"`
	Name                 string                                       `json:"name"`
	City                 string                                       `json:"city"`
	Venue                *string                                      `json:"venue"`
	StartsOn             *date.Date                                   `json:"starts_on"`
	EndsOn               *date.Date                                   `json:"ends_on"`
	Status               ChampionshipStatus                           `json:"status" db:",default"`
	Rules                db.JSON[championships.Rules]                 `json:"rules"`
	ManualTieResolutions *db.JSON[championships.ManualTieResolutions] `json:"manual_tie_resolutions"`
	DrawnAt              *time.Time                                   `json:"drawn_at"`
	BracketGeneratedAt   *time.Time                                   `json:"bracket_generated_at"`
	CompletedAt          *time.Time                                   `json:"completed_at"`
	PublicTokenHash      *string                                      `json:"-"`
	PublicTokenEnc       *crypt.Encrypted[string]                     `json:"-"`
	PublicEnabledAt      *time.Time                                   `json:"-"`
	CreatedAt            time.Time                                    `json:"created_at"`
	UpdatedAt            time.Time                                    `json:"updated_at"`

	User      *User                   `json:"user,omitzero" model:"belongs_to"`
	Teams     []ChampionshipTeam      `json:"teams,omitzero" model:"has_many"`
	Players   []ChampionshipPlayer    `json:"players,omitzero" model:"has_many"`
	Games     []ChampionshipGame      `json:"games,omitzero" model:"has_many"`
	Events    []ChampionshipGameEvent `json:"events,omitzero" model:"has_many,scope=WithoutDeleted"`
	AuditLogs []ChampionshipAuditLog  `json:"audit_logs,omitzero" model:"has_many"`
}

func (c *Championship) SetUserID(userID int64) {
	c.UserID = userID
}

func (Championship) UpdatableColumns() []string {
	return []string{
		"name",
		"city",
		"venue",
		"starts_on",
		"ends_on",
		"status",
		"rules",
		"manual_tie_resolutions",
		"drawn_at",
		"bracket_generated_at",
		"completed_at",
	}
}
