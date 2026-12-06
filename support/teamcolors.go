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

	DrawDefaultPrimary   = teamcolors.DefaultPrimary
	DrawDefaultSecondary = teamcolors.DefaultSecondary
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

// IsValidHex reports whether color is an exact 6-digit hex color (#RRGGBB).
func IsValidHex(color string) bool {
	return teamcolors.IsValidHex(color)
}

// NormalizeHex returns color when it is a valid #RRGGBB hex string, otherwise fallback.
func NormalizeHex(color, fallback string) string {
	return teamcolors.NormalizeHex(color, fallback)
}

// DrawPalette delegates to the pure teamcolors package.
func DrawPalette(primaryColor, secondaryColor string) []string {
	return teamcolors.DrawPalette(primaryColor, secondaryColor)
}

// SafeCSSColor validates color with ^#[0-9A-Fa-f]{6}$ before converting to template.CSS.
func SafeCSSColor(color, fallback string) template.CSS {
	safeFallback := DefaultPrimary
	if IsValidHex(fallback) {
		safeFallback = fallback
	}
	return template.CSS(NormalizeHex(color, safeFallback))
}

// Contrast calculates the WCAG contrast ratio between two #RRGGBB colors.
func Contrast(a, b string) float64 {
	return teamcolors.Contrast(a, b)
}

// ReadableText returns #ffffff or #0f172a depending on WCAG contrast against background.
func ReadableText(background string) string {
	return teamcolors.ReadableText(background)
}

// AdjustForLightText darkens background iteratively until contrast against white text reaches 4.5.
func AdjustForLightText(background string) string {
	return teamcolors.AdjustForLightText(NormalizeHex(background, DefaultPrimary))
}

// ResolveTeamTheme computes normalized colors and safe template.CSS vars for the current user or guest.
func ResolveTeamTheme(user *models.User) TeamTheme {
	primary := DefaultPrimary
	secondary := DefaultSecondary
	if user != nil {
		primary = AdjustForLightText(NormalizeHex(user.PrimaryColor, DefaultPrimary))
		secondary = NormalizeHex(user.SecondaryColor, DefaultSecondary)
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
