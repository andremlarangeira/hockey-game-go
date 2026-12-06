package publicmatches

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"go.laravel.com/head"
	"go.laravel.com/inertia"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"app/handlers/matches"
	"app/services"
	"app/support"
	"app/tenancy"
)

func Show(r *web.Request) *web.Response {
	token := r.PathValue("token")
	data, err := tenancy.ResolvePublicMatch(r, token)
	if err != nil {
		if errors.Is(err, tenancy.ErrPublicLinkNotFound) {
			return web.Abort(http.StatusNotFound)
		}
		return web.Fail(err)
	}

	loc := support.LoadDisplayLocation(services.DisplayTimezoneName(r))
	props := matches.BuildPublicProps(data.Match, data.Goals, loc)

	publicURL, err := urls.Route(r, "public.matches.show", "token", token)
	if err != nil {
		return web.Fail(err)
	}

	dateStr := "Data não informada"
	if formatted := matches.FormatDisplayDateTime(data.Match.FinishedAt, loc); formatted != nil {
		dateStr = *formatted
	} else if formatted := matches.FormatDisplayDateTime(data.Match.StartedAt, loc); formatted != nil {
		dateStr = *formatted
	}

	description := "Partida em " + dateStr + "."
	if goals, ok := props["goals"].([]matches.ShowGoalView); ok {
		if scorers := matches.ExtractUniqueScorers(goals, 3); len(scorers) > 0 {
			description += " Gols: " + strings.Join(scorers, ", ") + "."
		}
	}

	title := fmt.Sprintf(
		"%s %d x %d %s",
		data.Match.Roster.V.Home.Name,
		data.Match.HomeScore,
		data.Match.AwayScore,
		data.Match.Roster.V.Away.Name,
	)

	// Imagens OG (/imagem.png, og:image e twitter:image) pertencem à Fase 8.
	head.Merge(r, head.Head{
		Title:         title,
		TitleTemplate: "%s",
		Description:   description,
		Robots:        "noindex, nofollow",
		Type:          "website",
		TwitterCard:   "summary_large_image",
		Meta: map[string]string{
			"og:url": publicURL,
		},
	})

	return inertia.Render("public/matches/Show", props).
		WithHeader("X-Robots-Tag", "noindex, nofollow").
		WithHeader("Referrer-Policy", "no-referrer")
}
