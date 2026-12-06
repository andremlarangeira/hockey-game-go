package teamcolors

import (
	"slices"
	"testing"
)

func TestDrawPalette(t *testing.T) {
	tests := []struct {
		name      string
		primary   string
		secondary string
		want      []string
	}{
		{
			name:      "team defaults",
			primary:   "#166534",
			secondary: "#f59e0b",
			want:      []string{"#166534", "#f59e0b", "#eab308", "#16a34a", "#9333ea", "#ea580c", "#0891b2", "#db2777"},
		},
		{
			name:      "deduplicates from rest of palette",
			primary:   "#eab308",
			secondary: "#16a34a",
			want:      []string{"#eab308", "#16a34a", "#9333ea", "#ea580c", "#0891b2", "#db2777", "#2563eb", "#dc2626"},
		},
		{
			name:      "deduplicates case insensitively",
			primary:   "#EAB308",
			secondary: "#16A34A",
			want:      []string{"#EAB308", "#16A34A", "#9333ea", "#ea580c", "#0891b2", "#db2777", "#2563eb", "#dc2626"},
		},
		{
			name:      "empty and invalid fall back to blue and red",
			primary:   "",
			secondary: "nao-hex",
			want:      []string{"#2563eb", "#dc2626", "#eab308", "#16a34a", "#9333ea", "#ea580c", "#0891b2", "#db2777"},
		},
		{
			name:      "partial valid primary with invalid secondary",
			primary:   "#0f766e",
			secondary: "#123",
			want:      []string{"#0f766e", "#dc2626", "#eab308", "#16a34a", "#9333ea", "#ea580c", "#0891b2", "#db2777"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := DrawPalette(tc.primary, tc.secondary)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("DrawPalette(%q, %q) = %v, want %v", tc.primary, tc.secondary, got, tc.want)
			}
		})
	}
}

func TestReadableTextAndAdjustForLightText(t *testing.T) {
	readableCases := []struct {
		bg   string
		want string
	}{
		{"#166534", "#ffffff"},
		{"#2563eb", "#ffffff"},
		{"#dc2626", "#ffffff"},
		{"#f59e0b", "#0f172a"},
		{"#eab308", "#0f172a"},
		{"#ffffff", "#0f172a"},
		{"invalida", "#ffffff"},
	}

	for _, tc := range readableCases {
		if got := ReadableText(tc.bg); got != tc.want {
			t.Errorf("ReadableText(%q) = %q, want %q", tc.bg, got, tc.want)
		}
	}

	if got := AdjustForLightText("invalida"); got != "#2563eb" {
		t.Errorf("AdjustForLightText(\"invalida\") = %q, want \"#2563eb\"", got)
	}
}
