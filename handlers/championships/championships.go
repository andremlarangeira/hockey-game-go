package championships

import (
	"go.laravel.com/inertia"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	champdomain "app/championships"
	"app/models"
	"app/rules"
	championshipsvc "app/services/championships"
	"app/tenancy"
)

func Index(r *web.Request) *web.Response {
	champs, err := tenancy.Query[models.Championship](r, nil).OrderByDesc("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	teamCounts := make(map[int64]int, len(champs))
	gameCounts := make(map[int64]int, len(champs))
	if len(champs) > 0 {
		ids := make([]int64, len(champs))
		for i, c := range champs {
			ids[i] = c.ID
		}

		teamRows, err := tenancy.Query[models.ChampionshipTeam](r, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
			return q.WhereIn("championship_id", ids)
		}).Select("id", "championship_id").Get(r)
		if err != nil {
			return web.Fail(err)
		}
		for _, t := range teamRows {
			teamCounts[t.ChampionshipID]++
		}

		gameRows, err := tenancy.Query[models.ChampionshipGame](r, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
			return q.WhereIn("championship_id", ids)
		}).Select("id", "championship_id").Get(r)
		if err != nil {
			return web.Fail(err)
		}
		for _, g := range gameRows {
			gameCounts[g.ChampionshipID]++
		}
	}

	items := make([]map[string]any, len(champs))
	for i, c := range champs {
		item := FormatChampionship(c)
		item["teams_count"] = teamCounts[c.ID]
		item["games_count"] = gameCounts[c.ID]
		items[i] = item
	}

	return inertia.Render("championships/Index", inertia.Props{
		"championships": items,
		"default_rules": champdomain.DefaultRules(),
	})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreChampionshipRequest]()
	if err != nil {
		return web.Fail(err)
	}

	parsedRules := form.ChampionshipRules()
	if err := parsedRules.Validate(); err != nil {
		return web.Fail(err)
	}

	created, err := championshipsvc.New().CreateChampionship(r, championshipsvc.CreateChampionshipInput{
		Name:     form.Name,
		City:     form.City,
		Venue:    form.Venue,
		StartsOn: form.StartsOn,
		EndsOn:   form.EndsOn,
		Rules:    &parsedRules,
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("championships.show", "championship", created.ID).
		With("success", rules.ChampionshipCreatedMessage)
}

func Show(r *web.Request) *web.Response {
	champ, err := FindChampionship(r)
	if err != nil {
		return FailOrNotFound(err)
	}

	publicLink := map[string]any{
		"enabled": false,
		"url":     nil,
	}
	if champ.PublicEnabledAt != nil && champ.PublicTokenEnc != nil && champ.PublicTokenEnc.Value != "" {
		publicURL, err := urls.Route(r, "public.championships.show", "token", champ.PublicTokenEnc.Value)
		if err != nil {
			return web.Fail(err)
		}
		publicLink = map[string]any{
			"enabled": true,
			"url":     publicURL,
		}
	}

	props, err := ShowProps(r, championshipsvc.New(), champ, publicLink)
	if err != nil {
		return FailOrNotFound(err)
	}

	return inertia.Render("championships/Show", props)
}

func Update(r *web.Request) *web.Response {
	champ, err := FindChampionship(r)
	if err != nil {
		return FailOrNotFound(err)
	}

	form, err := r.Validate[UpdateDetailsRequest]()
	if err != nil {
		return web.Fail(err)
	}

	if _, err := championshipsvc.New().UpdateDetails(r, champ.ID, championshipsvc.UpdateDetailsInput{
		Name:     form.Name,
		City:     form.City,
		Venue:    form.Venue,
		StartsOn: form.StartsOn,
		EndsOn:   form.EndsOn,
	}); err != nil {
		return FailOrNotFound(err)
	}

	return web.Back().With("success", rules.ChampionshipUpdatedMessage)
}

func UpdateRules(r *web.Request) *web.Response {
	champ, err := FindChampionship(r)
	if err != nil {
		return FailOrNotFound(err)
	}

	form, err := r.Validate[UpdateRulesRequest]()
	if err != nil {
		return web.Fail(err)
	}

	merged := form.MergeOnto(champ.Rules.V)
	if err := merged.Validate(); err != nil {
		return web.Fail(err)
	}

	if _, err := championshipsvc.New().UpdateRules(r, champ.ID, merged); err != nil {
		return FailOrNotFound(err)
	}

	return web.Back().With("success", rules.ChampionshipRulesUpdatedMessage)
}

func Summary(r *web.Request) *web.Response {
	champ, err := FindChampionship(r)
	if err != nil {
		return FailOrNotFound(err)
	}

	props, err := SummaryProps(r, championshipsvc.New(), champ)
	if err != nil {
		return FailOrNotFound(err)
	}

	return inertia.Render("championships/Summary", props)
}
