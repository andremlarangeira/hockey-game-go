package rules_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"

	"app/rules"
)

type passwordForm struct {
	Password             string `json:"password"`
	PasswordConfirmation string `json:"password_confirmation"`
}

func (f *passwordForm) Rules() validation.Rules {
	all := slices.Concat(
		[]validation.Rule{rules.Required()},
		rules.PasswordRules(),
		[]validation.Rule{rules.Confirmed()},
	)

	return validation.For(f,
		rule.Field(&f.Password, all...).Label("senha"),
	)
}

func validatePassword(t *testing.T, password string) (validation.Errors, error) {
	t.Helper()

	return validation.Validate(context.Background(), &passwordForm{
		Password:             password,
		PasswordConfirmation: password,
	})
}

func fieldMessages(errs validation.Errors, field string) string {
	for _, fe := range errs {
		if fe.Field == field {
			return strings.Join(fe.Messages, " | ")
		}
	}
	return ""
}

func TestPasswordRulesInProduction(t *testing.T) {
	t.Setenv("APP_ENV", "production")

	for _, tc := range []struct {
		name         string
		password     string
		wantOK       bool
		wantContains string
	}{
		{
			name:         "rejects short numeric password",
			password:     "12345678",
			wantOK:       false,
			wantContains: "pelo menos 12 caracteres",
		},
		{
			name:         "rejects 12-char alphanumeric without symbols",
			password:     "Abcdefgh1234",
			wantOK:       false,
			wantContains: "símbolo",
		},
		{
			name:     "accepts strong 12-char password with mixed case, letters, numbers, and symbols",
			password: "Abcdefgh12!@",
			wantOK:   true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			errs, err := validatePassword(t, tc.password)
			if err != nil {
				t.Fatalf("unexpected validation execution error: %v", err)
			}
			if tc.wantOK {
				if len(errs) > 0 {
					t.Fatalf("expected password %q to pass in production, got %+v", tc.password, errs)
				}
				return
			}

			msg := fieldMessages(errs, "password")
			if msg == "" {
				t.Fatalf("expected password %q to fail in production, got no field errors", tc.password)
			}
			if !strings.Contains(msg, tc.wantContains) {
				t.Fatalf("expected error containing %q, got %q", tc.wantContains, msg)
			}
		})
	}
}

func TestPasswordRulesOutsideProduction(t *testing.T) {
	for _, env := range []string{"testing", "local"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv("APP_ENV", env)

			errs, err := validatePassword(t, "12345678")
			if err != nil {
				t.Fatalf("unexpected validation execution error: %v", err)
			}
			if len(errs) > 0 {
				t.Fatalf("expected 8-char password to pass in %s, got %+v", env, errs)
			}

			errs, err = validatePassword(t, "1234567")
			if err != nil {
				t.Fatalf("unexpected validation execution error: %v", err)
			}
			msg := fieldMessages(errs, "password")
			if !strings.Contains(msg, "pelo menos 8 caracteres") {
				t.Fatalf("expected min 8 message in %s, got %q", env, msg)
			}
		})
	}
}
