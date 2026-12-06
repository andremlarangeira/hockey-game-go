package rules

import (
	"context"
	"errors"
	"os"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
)

// PasswordRules returns the centralized password complexity and max-byte rules
// for registration and password updates.
//
// In APP_ENV=production it enforces at least 12 characters with mixed case,
// letters, numbers, and symbols. Otherwise (local/testing) it requires at least
// 8 characters. External "uncompromised" (HIBP) checks are not performed.
func PasswordRules() []validation.Rule {
	return []validation.Rule{
		passwordPolicy{},
		PasswordMaxBytes(),
	}
}

type passwordPolicy struct{}

func (passwordPolicy) Validate(ctx context.Context, f validation.Field) error {
	policy := rule.Password.Min(8)
	if isProduction(ctx) {
		policy = rule.Password.Min(12).Letters().MixedCase().Numbers().Symbols()
	}

	err := policy.Validate(ctx, f)
	if err == nil {
		return nil
	}

	return translatePasswordError(err)
}

func isProduction(ctx context.Context) bool {
	if cfg := configFrom(ctx); cfg != nil {
		return cfg.App.Env == config.Production
	}

	return strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), string(config.Production))
}

func configFrom(ctx context.Context) (cfg *config.Config) {
	defer func() {
		if recover() != nil {
			cfg = nil
		}
	}()

	return config.From(ctx)
}

func translatePasswordError(err error) error {
	if multi, ok := err.(interface{ Unwrap() []error }); ok {
		errs := multi.Unwrap()
		translated := make([]error, 0, len(errs))
		for _, item := range errs {
			translated = append(translated, translatePasswordError(item))
		}
		return errors.Join(translated...)
	}

	var failure *validation.Failure
	if errors.As(err, &failure) {
		return translatePasswordFailure(failure)
	}

	return err
}

func translatePasswordFailure(f *validation.Failure) *validation.Failure {
	copyFailure := *f
	switch f.Rule {
	case "min.string":
		copyFailure.Message = "O campo :attribute deve ter pelo menos :min caracteres."
	case "max.string":
		copyFailure.Message = "O campo :attribute não pode ter mais de :max caracteres."
	case "password.letters":
		copyFailure.Message = "O campo :attribute deve conter pelo menos uma letra."
	case "password.mixed":
		copyFailure.Message = "O campo :attribute deve conter letras maiúsculas e minúsculas."
	case "password.numbers":
		copyFailure.Message = "O campo :attribute deve conter pelo menos um número."
	case "password.symbols":
		copyFailure.Message = "O campo :attribute deve conter pelo menos um símbolo."
	case "string":
		copyFailure.Message = "O campo :attribute deve ser um texto."
	}

	return &copyFailure
}
