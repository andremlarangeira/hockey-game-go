package support

import (
	"html/template"

	"app/models"
	"app/support/teamcolors"
)

const (
	DefaultPrimary     = "#166534"
	DefaultPrimaryText = "#ffffff"
	DefaultSecondary   = "#f59e0b"
)

// TeamTheme holds validated team colors for both JSON props and safe CSS template injection.
type TeamTheme struct {
	Primary        string
	PrimaryText    string
	Secondary      string
	PrimaryCSS     template.CSS
	PrimaryTextCSS template.CSS
	SecondaryCSS   template.CSS
}

// SafeCSSColor validates color with ^#[0-9A-Fa-f]{6}$ before converting to template.CSS.
func SafeCSSColor(color, fallback string) template.CSS {
	safeFallback := DefaultPrimary
	if teamcolors.IsValidHex(fallback) {
		safeFallback = fallback
	}
	return template.CSS(teamcolors.NormalizeHex(color, safeFallback))
}

// ResolveTeamTheme computes normalized colors and safe template.CSS vars for the current user or guest.
// Guests use the column defaults (#166534 / #f59e0b), while authenticated users follow PHP's
// HandleInertiaRequests parity: normalize against teamcolors.DefaultPrimary (#2563eb) and
// teamcolors.DefaultSecondary (#dc2626), adjusting primary for white text contrast.
func ResolveTeamTheme(user *models.User) TeamTheme {
	primary := DefaultPrimary
	secondary := DefaultSecondary
	if user != nil {
		primary = teamcolors.AdjustForLightText(teamcolors.NormalizeHex(user.PrimaryColor, teamcolors.DefaultPrimary))
		secondary = teamcolors.NormalizeHex(user.SecondaryColor, teamcolors.DefaultSecondary)
	}
	primaryText := DefaultPrimaryText

	return TeamTheme{
		Primary:        primary,
		PrimaryText:    primaryText,
		Secondary:      secondary,
		PrimaryCSS:     SafeCSSColor(primary, DefaultPrimary),
		PrimaryTextCSS: SafeCSSColor(primaryText, DefaultPrimaryText),
		SecondaryCSS:   SafeCSSColor(secondary, DefaultSecondary),
	}
}
