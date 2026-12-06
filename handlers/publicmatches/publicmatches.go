package publicmatches

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/head"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/handlers/matches"
	"app/services"
	"app/shareimage"
	"app/support"
	"app/tenancy"
)

// BuildImageData maps resolved public match data into the pure shareimage payload.
func BuildImageData(data tenancy.PublicMatchData, loc *time.Location) shareimage.MatchData {
	if loc == nil {
		loc = time.UTC
	}

	scorers := matches.ExtractUniqueScorersFromGoals(data.Match.Roster.V, data.Goals, shareimage.MaxMatchScorers)

	var dateLabel string
	if formatted := matches.FormatDisplayDateTime(data.Match.FinishedAt, loc); formatted != nil {
		dateLabel = *formatted
	} else if formatted := matches.FormatDisplayDateTime(data.Match.StartedAt, loc); formatted != nil {
		dateLabel = *formatted
	}

	return shareimage.MatchData{
		HomeName:  data.Match.Roster.V.Home.Name,
		HomeColor: data.Match.Roster.V.Home.Color,
		HomeScore: data.Match.HomeScore,
		AwayName:  data.Match.Roster.V.Away.Name,
		AwayColor: data.Match.Roster.V.Away.Color,
		AwayScore: data.Match.AwayScore,
		DateLabel: dateLabel,
		Scorers:   scorers,
	}
}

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

	publicURL, err := support.AppRouteURL(r, "public.matches.show", "token", token)
	if err != nil {
		return web.Fail(err)
	}
	imageURL, err := support.AppRouteURL(r, "public.matches.image", "token", token)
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
		if scorers := matches.ExtractUniqueScorers(goals, shareimage.MaxMatchScorers); len(scorers) > 0 {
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

	head.Merge(r, head.Head{
		Title:         title,
		TitleTemplate: "%s",
		Description:   description,
		Robots:        "noindex, nofollow",
		Type:          "website",
		TwitterCard:   "summary_large_image",
		Images: []head.Image{
			{URL: imageURL, Width: shareimage.Width, Height: shareimage.Height},
		},
		Meta: map[string]string{
			"og:url": publicURL,
		},
	})

	return inertia.Render("public/matches/Show", props).
		WithHeader("X-Robots-Tag", "noindex, nofollow").
		WithHeader("Referrer-Policy", "no-referrer")
}

func Image(r *web.Request) *web.Response {
	token := r.PathValue("token")
	data, err := tenancy.ResolvePublicMatch(r, token)
	if err != nil {
		if errors.Is(err, tenancy.ErrPublicLinkNotFound) {
			return web.Abort(http.StatusNotFound)
		}
		return web.Fail(err)
	}

	loc := support.LoadDisplayLocation(services.DisplayTimezoneName(r))
	imgData := BuildImageData(data, loc)
	etag := shareimage.MatchETag(imgData)
	if support.IfNoneMatchMatches(r.Header.Get("If-None-Match"), etag) {
		return support.NotModifiedImageResponse(etag)
	}

	pngBytes, _, err := services.ShareImageRenderer(r).RenderMatch(r, imgData)
	if err != nil {
		if errors.Is(err, shareimage.ErrRenderBusy) {
			return support.ImageServiceUnavailableResponse()
		}
		return web.Fail(err)
	}

	return support.PNGImageResponse(pngBytes, etag)
}
