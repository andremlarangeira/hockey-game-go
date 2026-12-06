package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/players"
	"app/handlers/registrations"
	"app/handlers/security"
	"app/handlers/sessions"
	"app/handlers/sessionstate"
)

func Web(route *routing.Router, cfg *config.Config, registrationEnabled bool) {
	route.Get("/", func(r *web.Request) *web.Response {
		if auth.Check(r) {
			return web.RedirectRoute("players.index")
		}

		return web.RedirectRoute("login")
	}).Name("home")

	route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
		route.Get("/login", sessions.Create).Name("login")
		route.Post("/login", sessions.Store).Name("login.store")

		if registrationEnabled {
			route.Get("/register", registrations.Create).Name("register")
			route.Post("/register", registrations.Store).Name("register.store")
		}
	})

	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Post("/logout", sessions.Destroy).Name("logout")
		route.Get("/dashboard", func(*web.Request) *web.Response {
			return web.RedirectRoute("players.index")
		}).Name("dashboard")

		// Placeholder da Fase 3 (ver handlers/players).
		route.Get("/jogadores", players.Index).Name("players.index")
		route.Get("/sessao/estado", sessionstate.Show).Name("session.state")

		route.Get("/settings/security", security.Edit).Name("security.edit")
		route.Put("/settings/password", security.Update).Name("user-password.update")
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
