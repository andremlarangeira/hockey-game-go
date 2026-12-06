package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/draw"
	"app/handlers/matches"
	"app/handlers/matchpubliclinks"
	"app/handlers/playerpubliclinks"
	"app/handlers/players"
	"app/handlers/publicmatches"
	"app/handlers/publicplayers"
	"app/handlers/registrations"
	"app/handlers/security"
	"app/handlers/sessions"
	"app/handlers/sessionstate"
	"app/handlers/stats"
	"app/handlers/team"
)

var uploadRouteLimits = web.Limits{
	Body:    6 << 20,
	Uploads: 6 << 20,
}

// Limites de POST /partidas:
//   - timeline: até 2000 eventos × 7 campos/evento (1 elem + at/type/period/elapsed_seconds/details + 1 chave em details) = 14000;
//   - goals: até 500 gols × 11 campos/gol (1 elem + 10 chaves) = 5500;
//   - roster: até 2 equipes × 100 jogadores × 6 campos (1 elem + 5 chaves) + 8 = 1208;
//   - settings + raiz ≈ 29 campos.
//
// Total no teto das regras com details (1 chave/evento): 14000 + 5500 + 1237 = 20737 < Fields (22000).
// Body mantido em 4 MiB para comportar photo_url até 2048 chars e details sem regressão.
// Acima de Limits.Fields o framework retorna 413.
var matchStoreLimits = web.Limits{
	Body:   4 << 20,
	Fields: 22000,
}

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

		route.Get("/jogadores", players.Index).Name("players.index")
		route.Post("/jogadores", players.Store).Limits(uploadRouteLimits).Name("players.store")
		route.Post("/jogadores/presenca/sincronizar", players.SyncPresence).Name("players.presence.sync")
		route.Match([]string{http.MethodPut, http.MethodPatch}, "/jogadores/{player}", players.Update).
			Where("player", routing.Number).Limits(uploadRouteLimits).Name("players.update")
		route.Delete("/jogadores/{player}", players.Destroy).
			Where("player", routing.Number).Name("players.destroy")
		route.Match([]string{http.MethodPatch, http.MethodPost}, "/jogadores/{player}/arquivar", players.Destroy).
			Where("player", routing.Number).Name("players.archive")
		route.Match([]string{http.MethodPatch, http.MethodPost}, "/jogadores/{player}/restaurar", players.Restore).
			Where("player", routing.Number).Name("players.restore")
		route.Patch("/jogadores/{player}/presenca", players.Presence).
			Where("player", routing.Number).Name("players.presence")
		route.Post("/presenca", players.PresenceAll).Name("players.presence-all")
		route.Post("/jogadores/{player}/link-publico", playerpubliclinks.Store).
			Where("player", routing.Number).Name("players.public-link.store")
		route.Post("/jogadores/{player}/link-publico/regenerar", playerpubliclinks.Regenerate).
			Where("player", routing.Number).Name("players.public-link.regenerate")
		route.Delete("/jogadores/{player}/link-publico", playerpubliclinks.Destroy).
			Where("player", routing.Number).Name("players.public-link.destroy")

		route.Get("/estatisticas", stats.Index).Name("stats.index")
		route.Get("/estatisticas/jogadores/{player}", stats.ShowPlayer).
			Where("player", routing.Number).Name("stats.players.show")

		route.Get("/partida", matches.Create).Name("matches.create")
		route.Get("/partidas", matches.Index).Name("matches.index")
		route.Get("/partidas/pendentes", matches.Pending).Name("matches.pending")
		route.Post("/partidas", matches.Store).Limits(matchStoreLimits).Name("matches.store")
		route.Get("/partidas/{match}", matches.Show).
			Where("match", routing.Number).Name("matches.show")
		route.Delete("/partidas/{match}", matches.Destroy).
			Where("match", routing.Number).Name("matches.destroy")
		route.Post("/partidas/{match}/link-publico", matchpubliclinks.Store).
			Where("match", routing.Number).Name("matches.public-link.store")
		route.Post("/partidas/{match}/link-publico/regenerar", matchpubliclinks.Regenerate).
			Where("match", routing.Number).Name("matches.public-link.regenerate")
		route.Delete("/partidas/{match}/link-publico", matchpubliclinks.Destroy).
			Where("match", routing.Number).Name("matches.public-link.destroy")

		route.Get("/time", team.Edit).Name("team.edit")
		route.Patch("/time", team.Update).Limits(uploadRouteLimits).Name("team.update")

		route.Get("/sessao/estado", sessionstate.Show).Name("session.state")
		route.Get("/sorteio", draw.Index).Name("draw.index")
		route.Post("/sorteio", draw.Store).Name("draw.store")

		route.Get("/settings", func(*web.Request) *web.Response {
			return web.RedirectRoute("team.edit")
		}).Name("settings.index")
		route.Get("/settings/profile", func(*web.Request) *web.Response {
			return web.RedirectRoute("team.edit")
		}).Name("profile.edit")
		route.Get("/settings/security", security.Edit).Name("security.edit")
		route.Put("/settings/password", security.Update).Name("user-password.update")
	})

	route.Middleware(web.MiddlewareFunc(throttlePublicByIP)).Group(func(route *routing.Router) {
		route.Get("/p/partidas/{token}", publicmatches.Show).Name("public.matches.show")
		route.Get("/p/jogadores/{token}", publicplayers.Show).Name("public.players.show")
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}

// PublicImages registers stateless image routes under Bare (no session, CSRF, or cookies)
// while sharing the "public" per-IP rate-limit bucket with the public HTML pages.
func PublicImages(route *routing.Router, _ *config.Config) {
	route.Middleware(web.MiddlewareFunc(throttlePublicByIP)).Group(func(route *routing.Router) {
		route.Get("/p/partidas/{token}/imagem.png", publicmatches.Image).Name("public.matches.image")
		route.Get("/p/jogadores/{token}/imagem.png", publicplayers.Image).Name("public.players.image")
	})
}

func throttlePublicByIP(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(120).
		WithBucket("public").
		WithKey("ip:"+r.IP()).
		Handle(r, next)
}
