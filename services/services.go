package services

import (
	"cmp"
	"context"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/shareimage"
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
	ShareImage          *shareimage.Renderer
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
		ShareImage: shareimage.NewRenderer(shareimage.RendererConfig{}),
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

var fallbackShareImageRenderer = shareimage.NewRenderer(shareimage.RendererConfig{})

// ShareImageRenderer returns the application's bounded-concurrency PNG renderer.
func ShareImageRenderer(ctx context.Context) *shareimage.Renderer {
	if ctx != nil {
		if svc := From(ctx); svc != nil && svc.ShareImage != nil {
			return svc.ShareImage
		}
	}
	return fallbackShareImageRenderer
}
