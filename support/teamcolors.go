package support

import (
	"fmt"
	"html/template"
	"math"
	"regexp"
	"strconv"

	"app/models"
)

const (
	DefaultPrimary     = "#166534"
	DefaultPrimaryText = "#ffffff"
	DefaultSecondary   = "#f59e0b"

	DrawDefaultPrimary   = "#2563eb"
	DrawDefaultSecondary = "#dc2626"
)

var hexColorRe = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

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
	return hexColorRe.MatchString(color)
}

// NormalizeHex returns color when it is a valid #RRGGBB hex string, otherwise fallback.
func NormalizeHex(color, fallback string) string {
	if IsValidHex(color) {
		return color
	}
	return fallback
}

// SafeCSSColor validates color with ^#[0-9A-Fa-f]{6}$ before converting to template.CSS.
func SafeCSSColor(color, fallback string) template.CSS {
	safeFallback := DefaultPrimary
	if IsValidHex(fallback) {
		safeFallback = fallback
	}
	return template.CSS(NormalizeHex(color, safeFallback))
}

func parseRGB(hex string) (float64, float64, float64) {
	valid := NormalizeHex(hex, DefaultPrimary)
	r, _ := strconv.ParseInt(valid[1:3], 16, 64)
	g, _ := strconv.ParseInt(valid[3:5], 16, 64)
	b, _ := strconv.ParseInt(valid[5:7], 16, 64)
	return float64(r) / 255.0, float64(g) / 255.0, float64(b) / 255.0
}

func channelLuminance(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func relativeLuminance(hex string) float64 {
	r, g, b := parseRGB(hex)
	return 0.2126*channelLuminance(r) + 0.7152*channelLuminance(g) + 0.0722*channelLuminance(b)
}

// Contrast calculates the WCAG contrast ratio between two #RRGGBB colors.
func Contrast(a, b string) float64 {
	la := relativeLuminance(a)
	lb := relativeLuminance(b)
	light := max(la, lb)
	dark := min(la, lb)
	return (light + 0.05) / (dark + 0.05)
}

// ReadableText returns #ffffff or #0f172a depending on WCAG contrast against background.
func ReadableText(background string) string {
	valid := NormalizeHex(background, DefaultPrimary)
	if Contrast(valid, "#ffffff") >= 4.5 {
		return "#ffffff"
	}
	return "#0f172a"
}

// AdjustForLightText darkens background iteratively until contrast against white text reaches 4.5.
func AdjustForLightText(background string) string {
	candidate := NormalizeHex(background, DefaultPrimary)
	for i := 0; i < 20 && Contrast(candidate, "#ffffff") < 4.5; i++ {
		r, g, b := parseRGB(candidate)
		candidate = fmt.Sprintf("#%02x%02x%02x",
			int(math.Round(r*0.84*255)),
			int(math.Round(g*0.84*255)),
			int(math.Round(b*0.84*255)),
		)
	}
	if Contrast(candidate, "#ffffff") >= 4.5 {
		return candidate
	}
	return "#0f172a"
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
