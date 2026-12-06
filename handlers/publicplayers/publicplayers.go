package publicplayers

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"go.laravel.com/head"
	"go.laravel.com/inertia"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/support"
	"app/tenancy"
)

// PublicPlayerView exposes only public-safe player card fields (omitting id, user_id,
// photo_path, timestamps, presence flags, and tokens).
type PublicPlayerView struct {
	Name          string   `json:"name"`
	JerseyNumber  int      `json:"jersey_number"`
	Level         float64  `json:"level"`
	PhotoURL      *string  `json:"photo_url"`
	Archived      bool     `json:"archived"`
	Games         int      `json:"games"`
	Goals         int      `json:"goals"`
	Assists       int      `json:"assists"`
	Points        int      `json:"points"`
	PointsPerGame *float64 `json:"points_per_game"`
	Frequency     float64  `json:"frequency"`
	LastMatchAt   *string  `json:"last_match_at"`
}

func Show(r *web.Request) *web.Response {
	token := r.PathValue("token")
	data, err := tenancy.ResolvePublicPlayer(r, token)
	if err != nil {
		if errors.Is(err, tenancy.ErrPublicLinkNotFound) {
			return web.Abort(http.StatusNotFound)
		}
		return web.Fail(err)
	}

	loc := support.LoadDisplayLocation(services.DisplayTimezoneName(r))
	cardStats := support.FormatPlayerCardStats(
		data.Aggregates.TotalMatches,
		data.Aggregates.Games,
		data.Aggregates.Goals,
		data.Aggregates.Assists,
		data.Aggregates.LastPlayedAt,
		loc,
	)

	var ownerForTheme *models.User
	if data.OwnerExists {
		ownerForTheme = &models.User{
			PrimaryColor:   data.PrimaryColor,
			SecondaryColor: data.SecondaryColor,
		}
	}
	theme := support.ResolveTeamTheme(ownerForTheme)

	publicURL, err := urls.Route(r, "public.players.show", "token", token)
	if err != nil {
		return web.Fail(err)
	}

	ptsPerGame := "—"
	if cardStats.PointsPerGame != nil {
		ptsPerGame = strings.ReplaceAll(fmt.Sprintf("%.2f", *cardStats.PointsPerGame), ".", ",")
	}
	description := fmt.Sprintf(
		"%d jogos · %d gols · %d assistências · %d pontos · Pts/J %s.",
		cardStats.Games,
		cardStats.Goals,
		cardStats.Assists,
		cardStats.Points,
		ptsPerGame,
	)
	title := fmt.Sprintf("%s #%d — Hockey Game", data.Player.Name, data.Player.JerseyNumber)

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

	view := PublicPlayerView{
		Name:          data.Player.Name,
		JerseyNumber:  data.Player.JerseyNumber,
		Level:         data.Player.Level.Float64(),
		PhotoURL:      data.Player.PhotoURL(r),
		Archived:      data.Player.IsArchived(),
		Games:         cardStats.Games,
		Goals:         cardStats.Goals,
		Assists:       cardStats.Assists,
		Points:        cardStats.Points,
		PointsPerGame: cardStats.PointsPerGame,
		Frequency:     cardStats.Frequency,
		LastMatchAt:   cardStats.LastMatchAt,
	}

	return inertia.Render("public/players/Show", inertia.Props{
		"player": view,
		"team_colors": map[string]string{
			"primary_color":   theme.Primary,
			"secondary_color": theme.Secondary,
		},
		"period_label": "Tudo",
	}).
		WithHeader("X-Robots-Tag", "noindex, nofollow").
		WithHeader("Referrer-Policy", "no-referrer")
}
