package models

import (
	"time"
	"uuid"

	"go.laravel.com/model"
)

type ChampionshipGameEvent struct {
	ID                   int64         `json:"id"`
	UserID               int64         `json:"user_id"`
	ChampionshipID       int64         `json:"championship_id"`
	ChampionshipGameID   int64         `json:"championship_game_id"`
	ClientUUID           *uuid.UUID    `json:"client_uuid"`
	Type                 GameEventType `json:"type"`
	Side                 *TeamSide     `json:"side"`
	TeamID               *int64        `json:"team_id"`
	PrimaryPlayerID      *int64        `json:"primary_player_id"`
	FirstAssistPlayerID  *int64        `json:"first_assist_player_id"`
	SecondAssistPlayerID *int64        `json:"second_assist_player_id"`
	Period               *int          `json:"period"`
	IsOvertime           bool          `json:"is_overtime" db:",default"`
	ElapsedSeconds       int           `json:"elapsed_seconds" db:",default"`
	RemainingSeconds     int           `json:"remaining_seconds" db:",default"`
	ShootoutRound        *int          `json:"shootout_round"`
	ShootoutScored       *bool         `json:"shootout_scored"`
	PeriodMarkType       *string       `json:"period_mark_type"`
	RecordedAt           time.Time     `json:"recorded_at"`
	DeletedAt            *time.Time    `json:"deleted_at"`
	CreatedAt            time.Time     `json:"created_at"`
	UpdatedAt            time.Time     `json:"updated_at"`

	User               *User               `json:"user,omitzero" model:"belongs_to"`
	Championship       *Championship       `json:"championship,omitzero" model:"belongs_to"`
	Game               *ChampionshipGame   `json:"game,omitzero" model:"belongs_to,foreign_key=championship_game_id"`
	Team               *ChampionshipTeam   `json:"team,omitzero" model:"belongs_to,foreign_key=team_id"`
	PrimaryPlayer      *ChampionshipPlayer `json:"primary_player,omitzero" model:"belongs_to,foreign_key=primary_player_id"`
	FirstAssistPlayer  *ChampionshipPlayer `json:"first_assist_player,omitzero" model:"belongs_to,foreign_key=first_assist_player_id"`
	SecondAssistPlayer *ChampionshipPlayer `json:"second_assist_player,omitzero" model:"belongs_to,foreign_key=second_assist_player_id"`
}

func (e *ChampionshipGameEvent) SetUserID(userID int64) {
	e.UserID = userID
}

func (ChampionshipGameEvent) SoftDeleteColumn() string {
	return "deleted_at"
}

func (ChampionshipGameEvent) TenantRefs() map[string]string {
	return map[string]string{
		"championship_id":         "championships",
		"championship_game_id":    "championship_games",
		"team_id":                 "championship_teams",
		"primary_player_id":       "championship_players",
		"first_assist_player_id":  "championship_players",
		"second_assist_player_id": "championship_players",
	}
}

func (ChampionshipGameEvent) UpdatableColumns() []string {
	return []string{
		"championship_id",
		"championship_game_id",
		"client_uuid",
		"type",
		"side",
		"team_id",
		"primary_player_id",
		"first_assist_player_id",
		"second_assist_player_id",
		"period",
		"is_overtime",
		"elapsed_seconds",
		"remaining_seconds",
		"shootout_round",
		"shootout_scored",
		"period_mark_type",
		"recorded_at",
	}
}

// WithoutDeleted filters out soft-deleted events when used as a relation scope
// or passed directly to model queries.
func (ChampionshipGameEvent) WithoutDeleted(q *model.Builder[ChampionshipGameEvent]) *model.Builder[ChampionshipGameEvent] {
	return q.WhereNull("deleted_at")
}

// WithoutDeletedEvents is a package-level scope alias for ChampionshipGameEvent.WithoutDeleted.
func WithoutDeletedEvents(q *model.Builder[ChampionshipGameEvent]) *model.Builder[ChampionshipGameEvent] {
	return ChampionshipGameEvent{}.WithoutDeleted(q)
}

func (e *ChampionshipGameEvent) IsDeleted() bool {
	return e != nil && e.DeletedAt != nil
}
