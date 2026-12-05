package routes

import (
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/shell"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", shell.Home).Name("home")
	route.Get("/login", shell.Login).Name("login")

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
