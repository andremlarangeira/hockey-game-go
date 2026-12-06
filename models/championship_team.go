package models

import (
	"context"
	"time"

	"go.laravel.com/storage"

	"app/services"
)

type ChampionshipTeam struct {
	ID             int64     `json:"id"`
	UserID         int64     `json:"user_id"`
	ChampionshipID int64     `json:"championship_id"`
	Name           string    `json:"name"`
	ShortName      *string   `json:"short_name"`
	PrimaryColor   string    `json:"primary_color" db:",default"`
	SecondaryColor string    `json:"secondary_color" db:",default"`
	LogoPath       *string   `json:"logo_path"`
	GroupCode      *string   `json:"group_code"`
	GroupDrawOrder *int      `json:"group_draw_order"`
	SeedPot        *int      `json:"seed_pot"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`

	User         *User                `json:"user,omitzero" model:"belongs_to"`
	Championship *Championship        `json:"championship,omitzero" model:"belongs_to"`
	Players      []ChampionshipPlayer `json:"players,omitzero" model:"has_many"`
}

func (t *ChampionshipTeam) SetUserID(userID int64) {
	t.UserID = userID
}

func (ChampionshipTeam) TenantRefs() map[string]string {
	return map[string]string{
		"championship_id": "championships",
	}
}

func (ChampionshipTeam) UpdatableColumns() []string {
	return []string{
		"championship_id",
		"name",
		"short_name",
		"primary_color",
		"secondary_color",
		"logo_path",
		"group_code",
		"group_draw_order",
		"seed_pot",
	}
}

func (t *ChampionshipTeam) LogoURL(ctx context.Context) *string {
	if t == nil || t.LogoPath == nil || *t.LogoPath == "" {
		return nil
	}

	url, err := storage.Use(services.MediaDiskName(ctx)).URL(ctx, *t.LogoPath)
	if err != nil {
		return nil
	}

	return &url
}
