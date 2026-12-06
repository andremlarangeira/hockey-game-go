package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type Services struct {
	RegistrationEnabled bool
}

func New(env *config.Env, app *laravel.App) Services {
	return Services{
		RegistrationEnabled: env.Bool("REGISTRATION_ENABLED", false),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
