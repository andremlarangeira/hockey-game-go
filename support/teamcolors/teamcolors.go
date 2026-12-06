package teamcolors

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

const (
	DefaultPrimary   = "#2563eb"
	DefaultSecondary = "#dc2626"
)

var DefaultDrawPalette = [8]string{
	DefaultPrimary,
	DefaultSecondary,
	"#eab308",
	"#16a34a",
	"#9333ea",
	"#ea580c",
	"#0891b2",
	"#db2777",
}

var hexColorRe = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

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

// DrawPalette builds the ordered 8-color palette for drawn teams, starting with
// primaryColor and secondaryColor (with defaults on invalid/empty values) and
// deduplicating against DefaultDrawPalette case-insensitively.
func DrawPalette(primaryColor, secondaryColor string) []string {
	first := NormalizeHex(primaryColor, DefaultPrimary)
	second := NormalizeHex(secondaryColor, DefaultSecondary)

	used := map[string]struct{}{
		strings.ToLower(first):  {},
		strings.ToLower(second): {},
	}

	candidates := [8]string{
		DefaultDrawPalette[2],
		DefaultDrawPalette[3],
		DefaultDrawPalette[4],
		DefaultDrawPalette[5],
		DefaultDrawPalette[6],
		DefaultDrawPalette[7],
		DefaultDrawPalette[0],
		DefaultDrawPalette[1],
	}

	palette := make([]string, 0, len(DefaultDrawPalette))
	palette = append(palette, first, second)
	for _, c := range candidates {
		if len(palette) == len(DefaultDrawPalette) {
			break
		}
		lower := strings.ToLower(c)
		if _, exists := used[lower]; exists {
			continue
		}
		palette = append(palette, c)
	}

	return palette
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

// AdjustForLightText darkens background iteratively until contrast against white text reaches 4.5,
// falling back to DefaultPrimary (#2563eb) for invalid hex inputs.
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
