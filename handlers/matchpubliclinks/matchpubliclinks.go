package matchpubliclinks

import (
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"app/models"
	"app/rules"
	"app/tenancy"
)

func Store(r *web.Request) *web.Response {
	match, err := tenancy.Find[models.HockeyMatch](r, "match")
	if err != nil {
		return web.Fail(err)
	}

	token, err := tenancy.EnableMatchPublicLink(r, match.ID)
	if err != nil {
		return web.Fail(err)
	}

	if wantsJSONResponse(r) {
		publicURL, err := urls.Route(r, "public.matches.show", "token", token)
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
	match, err := tenancy.Find[models.HockeyMatch](r, "match")
	if err != nil {
		return web.Fail(err)
	}

	token, err := tenancy.RegenerateMatchPublicLink(r, match.ID)
	if err != nil {
		return web.Fail(err)
	}

	if wantsJSONResponse(r) {
		publicURL, err := urls.Route(r, "public.matches.show", "token", token)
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
	match, err := tenancy.Find[models.HockeyMatch](r, "match")
	if err != nil {
		return web.Fail(err)
	}

	if err := tenancy.DisableMatchPublicLink(r, match.ID); err != nil {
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
