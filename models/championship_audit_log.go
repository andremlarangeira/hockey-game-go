package models

import (
	"time"

	"go.laravel.com/db"
)

type ChampionshipAuditLog struct {
	ID                 int64                   `json:"id"`
	UserID             int64                   `json:"user_id"`
	ChampionshipID     int64                   `json:"championship_id"`
	ChampionshipGameID *int64                  `json:"championship_game_id"`
	ActorUserID        int64                   `json:"actor_user_id"`
	Action             string                  `json:"action"`
	Reason             *string                 `json:"reason"`
	BeforeSnapshot     *db.JSON[AuditSnapshot] `json:"before_snapshot"`
	AfterSnapshot      *db.JSON[AuditSnapshot] `json:"after_snapshot"`
	RecordedAt         time.Time               `json:"recorded_at"`
	CreatedAt          time.Time               `json:"created_at"`
	UpdatedAt          time.Time               `json:"updated_at"`

	User         *User             `json:"user,omitzero" model:"belongs_to"`
	Championship *Championship     `json:"championship,omitzero" model:"belongs_to"`
	Game         *ChampionshipGame `json:"game,omitzero" model:"belongs_to,foreign_key=championship_game_id"`
	Actor        *User             `json:"actor,omitzero" model:"belongs_to,foreign_key=actor_user_id"`
}

func (l *ChampionshipAuditLog) SetUserID(userID int64) {
	l.UserID = userID
}

func (l *ChampionshipAuditLog) SetActorUserID(userID int64) {
	l.ActorUserID = userID
}

func (ChampionshipAuditLog) TenantRefs() map[string]string {
	return map[string]string{
		"championship_id":      "championships",
		"championship_game_id": "championship_games",
	}
}

func (ChampionshipAuditLog) UpdatableColumns() []string {
	return []string{
		"championship_id",
		"championship_game_id",
		"action",
		"reason",
		"before_snapshot",
		"after_snapshot",
		"recorded_at",
	}
}
