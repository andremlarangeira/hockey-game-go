package support

import (
	"bytes"
	"html/template"
	"strings"
	"testing"

	"app/models"
	"app/support/teamcolors"
)

func TestSafeCSSColor(t *testing.T) {
	if got := SafeCSSColor("#1e3a8a", DefaultPrimary); got != template.CSS("#1e3a8a") {
		t.Fatalf("SafeCSSColor valid = %q, want #1e3a8a", got)
	}
	if got := SafeCSSColor("red;}", DefaultSecondary); got != template.CSS(DefaultSecondary) {
		t.Fatalf("SafeCSSColor invalid = %q, want %q", got, DefaultSecondary)
	}
	if got := SafeCSSColor("red;}", "bad-fallback"); got != template.CSS(DefaultPrimary) {
		t.Fatalf("SafeCSSColor invalid fallback = %q, want %q", got, DefaultPrimary)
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
			name: "light user primary matches pure package adjust",
			user: &models.User{
				PrimaryColor:   "#fef08a",
				SecondaryColor: "#0ea5e9",
			},
			wantPrimary:   teamcolors.AdjustForLightText("#fef08a"),
			wantSecondary: "#0ea5e9",
		},
		{
			name: "malicious user colors fall back to teamcolors defaults",
			user: &models.User{
				PrimaryColor:   "red;}</style><script>alert(1)</script>",
				SecondaryColor: "expression(alert(1))",
			},
			wantPrimary:   teamcolors.AdjustForLightText(teamcolors.DefaultPrimary),
			wantSecondary: teamcolors.DefaultSecondary,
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
