package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type DemoSeed struct {
	Allow    bool
	Password string
}

type Services struct {
	RegistrationEnabled bool
	DemoSeed            DemoSeed
}

func New(env *config.Env, app *laravel.App) Services {
	return Services{
		RegistrationEnabled: env.Bool("REGISTRATION_ENABLED", false),
		DemoSeed: DemoSeed{
			Allow:    env.Bool("DEMO_SEED_ALLOW", false),
			Password: env.String("DEMO_SEED_PASSWORD", ""),
		},
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
