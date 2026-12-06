package services

import (
	"cmp"
	"context"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type DemoSeed struct {
	Allow    bool
	Password string
}

type Services struct {
	RegistrationEnabled bool
	MediaDisk           string
	DisplayTimezone     string
	DemoSeed            DemoSeed
}

func New(env *config.Env, app *laravel.App) Services {
	return Services{
		RegistrationEnabled: env.Bool("REGISTRATION_ENABLED", false),
		MediaDisk:           cmp.Or(strings.TrimSpace(env.String("MEDIA_DISK", "")), "public"),
		DisplayTimezone:     cmp.Or(strings.TrimSpace(env.String("APP_DISPLAY_TIMEZONE", "")), "America/Sao_Paulo"),
		DemoSeed: DemoSeed{
			Allow:    env.Bool("DEMO_SEED_ALLOW", false),
			Password: env.String("DEMO_SEED_PASSWORD", ""),
		},
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}

// MediaDiskName returns the configured media disk name or "public" as a safe fallback.
func MediaDiskName(ctx context.Context) string {
	if ctx == nil {
		return "public"
	}
	if svc := From(ctx); svc != nil && svc.MediaDisk != "" {
		return svc.MediaDisk
	}
	return "public"
}

// DisplayTimezoneName returns the configured display timezone or "America/Sao_Paulo".
func DisplayTimezoneName(ctx context.Context) string {
	if ctx == nil {
		return "America/Sao_Paulo"
	}
	if svc := From(ctx); svc != nil && svc.DisplayTimezone != "" {
		return svc.DisplayTimezone
	}
	return "America/Sao_Paulo"
}
