package sessionstate

import (
	"go.laravel.com/web"

	"app/models"
)

func Show(r *web.Request) *web.Response {
	return web.JSON(map[string]any{
		"authenticated": true,
		"account_id":    models.CurrentUser(r).ID,
		"csrf_token":    r.Session().Token(),
	})
}
