package players

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

// Index é um placeholder da Fase 3 para manter a navegação do layout autenticado
// funcionando na Fase 1. Será substituído pelo CRUD de elenco na Fase 3.
func Index(r *web.Request) *web.Response {
	return inertia.Render("players/Index", inertia.Props{
		"players":         []any{},
		"archivedPlayers": []any{},
		"presentCount":    0,
	})
}
