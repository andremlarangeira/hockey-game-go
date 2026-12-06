package playerpubliclinks

import (
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"app/models"
	"app/rules"
	"app/tenancy"
)

func Store(r *web.Request) *web.Response {
	player, err := tenancy.Find[models.Player](r, "player")
	if err != nil {
		return web.Fail(err)
	}

	token, err := tenancy.EnablePlayerPublicLink(r, player.ID)
	if err != nil {
		return web.Fail(err)
	}

	if wantsJSONResponse(r) {
		publicURL, err := urls.Route(r, "public.players.show", "token", token)
		if err != nil {
			return web.Fail(err)
		}
		return web.JSON(map[string]any{
			"enabled": true,
			"url":     publicURL,
		})
	}

	return web.Back().With("success", rules.PublicLinkEnabledMessage)
}

func Regenerate(r *web.Request) *web.Response {
	player, err := tenancy.Find[models.Player](r, "player")
	if err != nil {
		return web.Fail(err)
	}

	token, err := tenancy.RegeneratePlayerPublicLink(r, player.ID)
	if err != nil {
		return web.Fail(err)
	}

	if wantsJSONResponse(r) {
		publicURL, err := urls.Route(r, "public.players.show", "token", token)
		if err != nil {
			return web.Fail(err)
		}
		return web.JSON(map[string]any{
			"enabled": true,
			"url":     publicURL,
		})
	}

	return web.Back().With("success", rules.PublicLinkRegeneratedMessage)
}

func Destroy(r *web.Request) *web.Response {
	player, err := tenancy.Find[models.Player](r, "player")
	if err != nil {
		return web.Fail(err)
	}

	if err := tenancy.DisablePlayerPublicLink(r, player.ID); err != nil {
		return web.Fail(err)
	}

	if wantsJSONResponse(r) {
		return web.JSON(map[string]any{
			"enabled": false,
			"url":     nil,
		})
	}

	return web.Back().With("success", rules.PublicLinkDisabledMessage)
}

func wantsJSONResponse(r *web.Request) bool {
	return r.Header.Get("X-Inertia") == "" && r.WantsJSON()
}
