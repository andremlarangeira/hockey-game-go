package models

import (
	"context"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/model"
	"go.laravel.com/numeric"
	"go.laravel.com/storage"
)

type Player struct {
	ID                int64                    `json:"id"`
	UserID            int64                    `json:"user_id"`
	Name              string                   `json:"name"`
	JerseyNumber      int                      `json:"jersey_number"`
	PhotoPath         *string                  `json:"photo_path"`
	Level             numeric.Decimal          `json:"level"`
	Present           bool                     `json:"present"`
	PresenceChangedAt *time.Time               `json:"presence_changed_at"`
	ArchivedAt        *time.Time               `json:"archived_at"`
	PublicTokenHash   *string                  `json:"-"`
	PublicTokenEnc    *crypt.Encrypted[string] `json:"-"`
	PublicEnabledAt   *time.Time               `json:"-"`
	CreatedAt         time.Time                `json:"created_at"`
	UpdatedAt         time.Time                `json:"updated_at"`

	User        *User         `json:"user,omitzero" model:"belongs_to"`
	Appearances []MatchPlayer `json:"appearances,omitzero" model:"has_many"`
}

// NewPlayer constructs a Player with Present defaulting to true.
// Always use NewPlayer in handlers, seeders, and factories because Player.Present
// omits db:",default" (a zero-value Player{} writes present=false).
func NewPlayer(name string, jerseyNumber int, level numeric.Decimal) Player {
	return Player{
		Name:         name,
		JerseyNumber: jerseyNumber,
		Level:        level,
		Present:      true,
	}
}

func (p *Player) SetUserID(userID int64) {
	p.UserID = userID
}

func (Player) UpdatableColumns() []string {
	return []string{
		"name",
		"jersey_number",
		"photo_path",
		"level",
		"present",
		"presence_changed_at",
		"archived_at",
	}
}

func ActivePlayers(q *model.Builder[Player]) *model.Builder[Player] {
	return q.WhereNull("archived_at")
}

func ArchivedPlayers(q *model.Builder[Player]) *model.Builder[Player] {
	return q.WhereNotNull("archived_at")
}

func (p *Player) IsArchived() bool {
	return p != nil && p.ArchivedAt != nil
}

func (p *Player) PhotoURL(ctx context.Context) *string {
	if p == nil || p.PhotoPath == nil || *p.PhotoPath == "" {
		return nil
	}

	url, err := storage.Use("public").URL(ctx, *p.PhotoPath)
	if err != nil {
		return nil
	}

	return &url
}

type DrawPlayer struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	JerseyNumber int     `json:"jersey_number"`
	Level        float64 `json:"level"`
	PhotoURL     *string `json:"photo_url"`
	Present      bool    `json:"present"`
}

func (p *Player) ToDrawPlayer(ctx context.Context) DrawPlayer {
	return DrawPlayer{
		ID:           p.ID,
		Name:         p.Name,
		JerseyNumber: p.JerseyNumber,
		Level:        p.Level.Float64(),
		PhotoURL:     p.PhotoURL(ctx),
		Present:      p.Present,
	}
}
