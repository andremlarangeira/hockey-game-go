package championshippubliclinks

import (
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"app/handlers/championships"
	"app/rules"
	championshipsvc "app/services/championships"
)

func Store(r *web.Request) *web.Response {
	champ, err := championships.FindChampionship(r)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	token, err := championshipsvc.New().EnablePublicLink(r, champ.ID)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	if championships.WantsJSON(r) {
		publicURL, err := urls.Route(r, "public.championships.show", "token", token)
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
	champ, err := championships.FindChampionship(r)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	token, err := championshipsvc.New().RegeneratePublicLink(r, champ.ID)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	if championships.WantsJSON(r) {
		publicURL, err := urls.Route(r, "public.championships.show", "token", token)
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
	champ, err := championships.FindChampionship(r)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	if err := championshipsvc.New().DisablePublicLink(r, champ.ID); err != nil {
		return championships.FailOrNotFound(err)
	}

	if championships.WantsJSON(r) {
		return web.JSON(map[string]any{
			"enabled": false,
			"url":     nil,
		})
	}

	return web.Back().With("success", rules.PublicLinkDisabledMessage)
}
