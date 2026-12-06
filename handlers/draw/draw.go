package draw

import (
	"errors"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	balanceddraw "app/draw"
	"app/models"
	"app/rules"
	"app/tenancy"
)

type StoreInput struct {
	Mode string `json:"mode"`
	Size int    `json:"size"`
}

func (f *StoreInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Mode, rules.Required(), rules.In("players", "teams")).
			Label("modo").
			Invalid("O valor selecionado para modo é inválido."),
		rule.Field(&f.Size, rules.Required(), rules.BetweenInt(1, 30)).
			Label("tamanho").
			Invalid("Informe um número inteiro válido para o tamanho."),
	)
}

func Index(r *web.Request) *web.Response {
	rows, err := tenancy.Query[models.Player](r, func(q *tenancy.Builder[models.Player]) *tenancy.Builder[models.Player] {
		return models.ActivePlayers(q).WhereEq("present", true)
	}).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	players := make([]models.DrawPlayer, len(rows))
	for i := range rows {
		players[i] = rows[i].ToDrawPlayer(r)
	}

	mode := "players"
	if v, ok := r.Session().Value[string]("draw_mode"); ok && (v == "players" || v == "teams") {
		mode = v
	}

	size := 4
	if v, ok := r.Session().Value[int]("draw_size"); ok && v >= 1 && v <= 30 {
		size = v
	}

	var drawErr any
	if len(players) < 2 {
		drawErr = rules.DrawMinPlayersMessage
	}

	return inertia.Render("draw/Index", inertia.Props{
		"players": players,
		"mode":    mode,
		"size":    size,
		"error":   drawErr,
	})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreInput]()
	if err != nil {
		return web.Fail(err)
	}

	rows, err := tenancy.Query[models.Player](r, func(q *tenancy.Builder[models.Player]) *tenancy.Builder[models.Player] {
		return models.ActivePlayers(q).WhereEq("present", true)
	}).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	drawPlayers := make([]balanceddraw.Player, len(rows))
	for i := range rows {
		dp := rows[i].ToDrawPlayer(r)
		drawPlayers[i] = balanceddraw.Player{
			ID:           dp.ID,
			Name:         dp.Name,
			JerseyNumber: dp.JerseyNumber,
			Level:        dp.Level,
			PhotoURL:     dp.PhotoURL,
			Present:      dp.Present,
		}
	}

	user := models.CurrentUser(r)
	result, err := balanceddraw.Draw(drawPlayers, form.Mode, form.Size, nil, user.PrimaryColor, user.SecondaryColor)
	if err != nil {
		var invalidErr *balanceddraw.InvalidArgumentError
		if errors.As(err, &invalidErr) {
			return web.Invalid("size", invalidErr.Message)
		}
		return web.Fail(err)
	}

	r.Session().Put("draw_mode", form.Mode)
	r.Session().Put("draw_size", form.Size)

	return web.JSON(result)
}
