package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/championshipgames"
	"app/handlers/championshipplayers"
	"app/handlers/championshippubliclinks"
	"app/handlers/championships"
	"app/handlers/championshipstages"
	"app/handlers/championshipteams"
	"app/handlers/draw"
	"app/handlers/matches"
	"app/handlers/matchpubliclinks"
	"app/handlers/playerpubliclinks"
	"app/handlers/players"
	"app/handlers/publicchampionships"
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

		// Campeonatos (Fases 10 e 11 — CRUD, regras, equipes/logos, elenco, sorteio, desempate, mata-mata, placar ao vivo e link público).
		route.Get("/campeonatos", championships.Index).Name("championships.index")
		route.Post("/campeonatos", championships.Store).Name("championships.store")
		route.Get("/campeonatos/{championship}", championships.Show).
			Where("championship", routing.Number).Name("championships.show")
		route.Match([]string{http.MethodPut, http.MethodPatch}, "/campeonatos/{championship}", championships.Update).
			Where("championship", routing.Number).Name("championships.update")
		route.Match([]string{http.MethodPut, http.MethodPatch}, "/campeonatos/{championship}/regras", championships.UpdateRules).
			Where("championship", routing.Number).Name("championships.rules.update")
		route.Get("/campeonatos/{championship}/resumo", championships.Summary).
			Where("championship", routing.Number).Name("championships.summary")
		route.Post("/campeonatos/{championship}/link-publico", championshippubliclinks.Store).
			Where("championship", routing.Number).Name("championships.public-link.store")
		route.Post("/campeonatos/{championship}/link-publico/regenerar", championshippubliclinks.Regenerate).
			Where("championship", routing.Number).Name("championships.public-link.regenerate")
		route.Delete("/campeonatos/{championship}/link-publico", championshippubliclinks.Destroy).
			Where("championship", routing.Number).Name("championships.public-link.destroy")

		// Escudos de equipe aceitam até 4096 KB na validação; 6 MiB de Body/Uploads acomoda overhead multipart e campos,
		// e qualquer 413 acima disso é convertido em erro pt-BR no campo logo em bootstrap/app.go.
		route.Post("/campeonatos/{championship}/equipes", championshipteams.Store).
			Where("championship", routing.Number).Limits(uploadRouteLimits).Name("championships.teams.store")
		route.Match([]string{http.MethodPut, http.MethodPatch, http.MethodPost}, "/campeonatos/{championship}/equipes/{team}", championshipteams.Update).
			Where("championship", routing.Number).Where("team", routing.Number).Limits(uploadRouteLimits).Name("championships.teams.update")
		route.Delete("/campeonatos/{championship}/equipes/{team}", championshipteams.Destroy).
			Where("championship", routing.Number).Where("team", routing.Number).Name("championships.teams.destroy")

		route.Post("/campeonatos/{championship}/times", championshipteams.Store).
			Where("championship", routing.Number).Limits(uploadRouteLimits).Name("championships.times.store")
		route.Match([]string{http.MethodPut, http.MethodPatch, http.MethodPost}, "/campeonatos/{championship}/times/{team}", championshipteams.Update).
			Where("championship", routing.Number).Where("team", routing.Number).Limits(uploadRouteLimits).Name("championships.times.update")
		route.Delete("/campeonatos/{championship}/times/{team}", championshipteams.Destroy).
			Where("championship", routing.Number).Where("team", routing.Number).Name("championships.times.destroy")

		route.Post("/campeonatos/{championship}/equipes/{team}/jogadores", championshipplayers.Store).
			Where("championship", routing.Number).Where("team", routing.Number).Name("championships.players.store")
		route.Match([]string{http.MethodPut, http.MethodPatch}, "/campeonatos/{championship}/equipes/{team}/jogadores/{player}", championshipplayers.Update).
			Where("championship", routing.Number).Where("team", routing.Number).Where("player", routing.Number).Name("championships.players.update")
		route.Delete("/campeonatos/{championship}/equipes/{team}/jogadores/{player}", championshipplayers.Destroy).
			Where("championship", routing.Number).Where("team", routing.Number).Where("player", routing.Number).Name("championships.players.destroy")

		route.Post("/campeonatos/{championship}/times/{team}/jogadores", championshipplayers.Store).
			Where("championship", routing.Number).Where("team", routing.Number).Name("championships.times.players.store")
		route.Match([]string{http.MethodPut, http.MethodPatch}, "/campeonatos/{championship}/times/{team}/jogadores/{player}", championshipplayers.Update).
			Where("championship", routing.Number).Where("team", routing.Number).Where("player", routing.Number).Name("championships.times.players.update")
		route.Delete("/campeonatos/{championship}/times/{team}/jogadores/{player}", championshipplayers.Destroy).
			Where("championship", routing.Number).Where("team", routing.Number).Where("player", routing.Number).Name("championships.times.players.destroy")

		route.Post("/campeonatos/{championship}/sorteio", championshipstages.Draw).
			Where("championship", routing.Number).Name("championships.draw")
		route.Post("/campeonatos/{championship}/sorteio-grupos", championshipstages.Draw).
			Where("championship", routing.Number).Name("championships.groups.draw")
		route.Post("/campeonatos/{championship}/desempate", championshipstages.ResolveTie).
			Where("championship", routing.Number).Name("championships.resolve-tie")
		route.Post("/campeonatos/{championship}/desempate-manual", championshipstages.ResolveTie).
			Where("championship", routing.Number).Name("championships.groups.resolve-tie")
		route.Post("/campeonatos/{championship}/gerar-mata-mata", championshipstages.GenerateBracket).
			Where("championship", routing.Number).Name("championships.bracket.generate")

		route.Get("/campeonatos/{championship}/jogos/{game}", championshipgames.ShowLive).
			Where("championship", routing.Number).Where("game", routing.Number).Name("championships.games.live")
		route.Match([]string{http.MethodPut, http.MethodPatch}, "/campeonatos/{championship}/jogos/{game}/agendamento", championshipgames.Schedule).
			Where("championship", routing.Number).Where("game", routing.Number).Name("championships.games.schedule")
		route.Match([]string{http.MethodPut, http.MethodPatch}, "/campeonatos/{championship}/jogos/{game}", championshipgames.Schedule).
			Where("championship", routing.Number).Where("game", routing.Number).Name("championships.games.update")
		route.Post("/campeonatos/{championship}/jogos/{game}/iniciar", championshipgames.Start).
			Where("championship", routing.Number).Where("game", routing.Number).Name("championships.games.start")
		route.Post("/campeonatos/{championship}/jogos/{game}/gols", championshipgames.RecordGoal).
			Where("championship", routing.Number).Where("game", routing.Number).Name("championships.games.goals.store")
		route.Post("/campeonatos/{championship}/jogos/{game}/penaltis", championshipgames.RecordShootout).
			Where("championship", routing.Number).Where("game", routing.Number).Name("championships.games.shootouts.store")
		route.Post("/campeonatos/{championship}/jogos/{game}/shootout", championshipgames.RecordShootout).
			Where("championship", routing.Number).Where("game", routing.Number).Name("championships.games.shootout.store")
		// {event} aceita tanto ID numérico quanto client_uuid (paridade com resolveChildRouteBinding).
		route.Delete("/campeonatos/{championship}/jogos/{game}/eventos/{event}", championshipgames.RemoveEvent).
			Where("championship", routing.Number).Where("game", routing.Number).Name("championships.games.events.destroy")
		route.Post("/campeonatos/{championship}/jogos/{game}/finalizar", championshipgames.Finish).
			Where("championship", routing.Number).Where("game", routing.Number).Name("championships.games.finish")
		route.Post("/campeonatos/{championship}/jogos/{game}/reabrir", championshipgames.Reopen).
			Where("championship", routing.Number).Where("game", routing.Number).Name("championships.games.reopen")
	})

	route.Middleware(web.MiddlewareFunc(throttlePublicByIP)).Group(func(route *routing.Router) {
		route.Get("/p/partidas/{token}", publicmatches.Show).Name("public.matches.show")
		route.Get("/p/jogadores/{token}", publicplayers.Show).Name("public.players.show")
		route.Get("/p/campeonatos/{token}", publicchampionships.Show).Name("public.championships.show")
		route.Get("/p/campeonatos/{token}/jogos/{game}", publicchampionships.Game).Name("public.championships.games.show")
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
		route.Get("/p/campeonatos/{token}/imagem.png", publicchampionships.Image).Name("public.championships.image")
		route.Get("/p/campeonatos/{token}/jogos/{game}/imagem.png", publicchampionships.GameImage).Name("public.championships.games.image")
	})
}

func throttlePublicByIP(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(120).
		WithBucket("public").
		WithKey("ip:"+r.IP()).
		Handle(r, next)
}
