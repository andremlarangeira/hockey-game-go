package models

import (
	"context"
	"strconv"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/storage"

	"app/services"
)

type User struct {
	ID              int64      `json:"id"`
	Name            string     `json:"name"`
	Email           string     `json:"email"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	Password        string     `json:"-"`
	RememberToken   *string    `json:"-"`
	LogoPath        *string    `json:"logo_path"`
	PrimaryColor    string     `json:"primary_color" db:",default"`
	SecondaryColor  string     `json:"secondary_color" db:",default"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`

	Players       []Player       `json:"players,omitzero" model:"has_many"`
	Matches       []HockeyMatch  `json:"matches,omitzero" model:"has_many"`
	Championships []Championship `json:"championships,omitzero" model:"has_many"`
}

// UserView serializes User alongside computed public fields like logo_url.
type UserView struct {
	User
	LogoURL *string `json:"logo_url"`
}

// LogoURL returns the public URL for the user's logo if present.
func (u *User) LogoURL(ctx context.Context) *string {
	if u == nil || u.LogoPath == nil || *u.LogoPath == "" {
		return nil
	}

	url, err := storage.Use(services.MediaDiskName(ctx)).URL(ctx, *u.LogoPath)
	if err != nil {
		return nil
	}

	return &url
}

// PresentUser builds the Inertia/JSON presenter for an authenticated user.
func PresentUser(ctx context.Context, user *User) *UserView {
	if user == nil {
		return nil
	}

	return &UserView{
		User:    *user,
		LogoURL: user.LogoURL(ctx),
	}
}

func (u User) AuthIdentifier() string {
	return strconv.FormatInt(u.ID, 10)
}

func (u User) AuthPassword() string {
	return u.Password
}

func (u User) AuthRememberToken() string {
	if u.RememberToken == nil {
		return ""
	}

	return *u.RememberToken
}

func CurrentUser(ctx context.Context) *User {
	return auth.User[User](ctx)
}
