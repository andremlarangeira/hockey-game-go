package support

import (
	"bytes"
	"html/template"
	"strings"
	"testing"

	"app/models"
)

func TestIsValidHexAndNormalizeHex(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		fallback string
		valid    bool
		want     string
	}{
		{name: "lowercase hex", input: "#166534", fallback: DefaultPrimary, valid: true, want: "#166534"},
		{name: "uppercase hex", input: "#AABBCC", fallback: DefaultPrimary, valid: true, want: "#AABBCC"},
		{name: "mixed case hex", input: "#aB12cD", fallback: DefaultSecondary, valid: true, want: "#aB12cD"},
		{name: "empty", input: "", fallback: DefaultPrimary, valid: false, want: DefaultPrimary},
		{name: "short hex", input: "#fff", fallback: DefaultPrimary, valid: false, want: DefaultPrimary},
		{name: "missing hash", input: "166534", fallback: DefaultSecondary, valid: false, want: DefaultSecondary},
		{name: "css injection", input: "red;}</style><script>alert(1)</script>", fallback: DefaultPrimary, valid: false, want: DefaultPrimary},
		{name: "hex with trailing semicolon", input: "#166534;", fallback: DefaultPrimary, valid: false, want: DefaultPrimary},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsValidHex(tc.input); got != tc.valid {
				t.Errorf("IsValidHex(%q) = %v, want %v", tc.input, got, tc.valid)
			}
			if got := NormalizeHex(tc.input, tc.fallback); got != tc.want {
				t.Errorf("NormalizeHex(%q, %q) = %q, want %q", tc.input, tc.fallback, got, tc.want)
			}
		})
	}
}

func TestAdjustForLightText(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "default dark green keeps value", input: "#166534", want: "#166534"},
		{name: "pure white darkens until readable", input: "#ffffff"},
		{name: "bright yellow darkens until readable", input: "#f59e0b"},
		{name: "invalid falls back to default primary", input: "not-a-color", want: DefaultPrimary},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := AdjustForLightText(tc.input)
			if !IsValidHex(got) {
				t.Fatalf("AdjustForLightText(%q) = %q, want valid hex", tc.input, got)
			}
			if tc.want != "" && got != tc.want {
				t.Errorf("AdjustForLightText(%q) = %q, want %q", tc.input, got, tc.want)
			}
			if contrast := Contrast(got, "#ffffff"); contrast < 4.5 {
				t.Errorf("Contrast(%q, #ffffff) = %.2f, want >= 4.5", got, contrast)
			}
		})
	}
}

func TestResolveTeamThemeAndTemplateCSSSafety(t *testing.T) {
	tmpl := template.Must(template.New("style").Parse(
		`<style>:root { --team-primary: {{.PrimaryCSS}}; --team-primary-text: {{.PrimaryTextCSS}}; --team-secondary: {{.SecondaryCSS}}; }</style>`,
	))

	tests := []struct {
		name          string
		user          *models.User
		wantPrimary   string
		wantSecondary string
	}{
		{
			name:          "guest uses defaults",
			user:          nil,
			wantPrimary:   DefaultPrimary,
			wantSecondary: DefaultSecondary,
		},
		{
			name: "valid user colors",
			user: &models.User{
				PrimaryColor:   "#1e3a8a",
				SecondaryColor: "#ef4444",
			},
			wantPrimary:   "#1e3a8a",
			wantSecondary: "#ef4444",
		},
		{
			name: "malicious user colors fall back safely",
			user: &models.User{
				PrimaryColor:   "red;}</style><script>alert(1)</script>",
				SecondaryColor: "expression(alert(1))",
			},
			wantPrimary:   DefaultPrimary,
			wantSecondary: DefaultSecondary,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			theme := ResolveTeamTheme(tc.user)
			if theme.Primary != tc.wantPrimary {
				t.Errorf("Primary = %q, want %q", theme.Primary, tc.wantPrimary)
			}
			if theme.Secondary != tc.wantSecondary {
				t.Errorf("Secondary = %q, want %q", theme.Secondary, tc.wantSecondary)
			}
			if theme.PrimaryText != DefaultPrimaryText {
				t.Errorf("PrimaryText = %q, want %q", theme.PrimaryText, DefaultPrimaryText)
			}

			var buf bytes.Buffer
			if err := tmpl.Execute(&buf, theme); err != nil {
				t.Fatalf("execute template: %v", err)
			}
			rendered := buf.String()
			if strings.Contains(rendered, "ZgotmplZ") {
				t.Fatalf("rendered style contains ZgotmplZ: %s", rendered)
			}
			if strings.Contains(rendered, "<script>") {
				t.Fatalf("rendered style contains unescaped script: %s", rendered)
			}
			if !strings.Contains(rendered, tc.wantPrimary) || !strings.Contains(rendered, tc.wantSecondary) {
				t.Fatalf("rendered style missing expected colors: %s", rendered)
			}
		})
	}
}
