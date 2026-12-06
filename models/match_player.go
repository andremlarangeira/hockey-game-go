package models

import "time"

type MatchPlayer struct {
	ID         int64     `json:"id"`
	MatchID    int64     `json:"match_id"`
	UserID     int64     `json:"user_id"`
	PlayerID   *int64    `json:"player_id"`
	PlayerName string    `json:"player_name"`
	Team       string    `json:"team"`
	Present    bool      `json:"present"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`

	User        *User        `json:"user,omitzero" model:"belongs_to"`
	HockeyMatch *HockeyMatch `json:"hockey_match,omitzero" model:"belongs_to,foreign_key=match_id"`
	Player      *Player      `json:"player,omitzero" model:"belongs_to"`
}

func (MatchPlayer) TableName() string {
	return "match_players"
}

// NewMatchPlayer constructs a MatchPlayer with Present defaulting to true.
// Always use NewMatchPlayer in handlers, seeders, and factories because MatchPlayer.Present
// omits db:",default" (a zero-value MatchPlayer{} writes present=false).
func NewMatchPlayer(matchID int64, playerName, team string) MatchPlayer {
	return MatchPlayer{
		MatchID:    matchID,
		PlayerName: playerName,
		Team:       team,
		Present:    true,
	}
}

func (mp *MatchPlayer) SetUserID(userID int64) {
	mp.UserID = userID
}

func (MatchPlayer) TenantRefs() map[string]string {
	return map[string]string{
		"match_id":  "matches",
		"player_id": "players",
	}
}

func (MatchPlayer) UpdatableColumns() []string {
	return []string{
		"match_id",
		"player_id",
		"player_name",
		"team",
		"present",
	}
}
