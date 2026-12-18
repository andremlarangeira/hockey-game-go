package championshipplayers

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	champdomain "app/championships"
	"app/handlers/championships"
	"app/rules"
	championshipsvc "app/services/championships"
)

type StorePlayerRequest struct {
	Name         string                    `json:"name"`
	JerseyNumber int                       `json:"jersey_number"`
	Position     *string                   `json:"position"`
	IsGoalkeeper validation.Sometimes[any] `json:"is_goalkeeper"`
}

func (f *StorePlayerRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rules.Required(), rules.Max(100)).Label("nome"),
		rule.Field(&f.JerseyNumber, rules.Required(), rules.BetweenInt(0, 999)).
			Label("número da camisa").
			Invalid("Informe um número inteiro válido para a camisa."),
		rule.Field(&f.Position, rules.In(
			string(champdomain.PlayerPositionGoalkeeper),
			string(champdomain.PlayerPositionDefender),
			string(champdomain.PlayerPositionForward),
			string(champdomain.PlayerPositionUniversal),
		)).Label("posição"),
		rule.Field(&f.IsGoalkeeper, rules.Required(), rules.StrictBoolean()).
			Label("goleiro"),
	)
}

type UpdatePlayerRequest struct {
	Name         validation.Sometimes[string]  `json:"name"`
	JerseyNumber validation.Sometimes[int]     `json:"jersey_number"`
	Position     validation.Sometimes[*string] `json:"position"`
	IsGoalkeeper validation.Sometimes[any]     `json:"is_goalkeeper"`
}

func (f *UpdatePlayerRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rules.Required(), rules.Max(100)).Label("nome"),
		rule.Field(&f.JerseyNumber, rules.Required(), rules.BetweenInt(0, 999)).
			Label("número da camisa").
			Invalid("Informe um número inteiro válido para a camisa."),
		rule.Field(&f.Position, rules.In(
			string(champdomain.PlayerPositionGoalkeeper),
			string(champdomain.PlayerPositionDefender),
			string(champdomain.PlayerPositionForward),
			string(champdomain.PlayerPositionUniversal),
		)).Label("posição"),
		rule.Field(&f.IsGoalkeeper, rules.Required(), rules.StrictBoolean()).
			Label("goleiro"),
	)
}

func Store(r *web.Request) *web.Response {
	champ, err := championships.FindChampionship(r)
	if err != nil {
		return championships.FailOrNotFound(err)
	}
	team, err := championships.FindTeam(r, champ.ID)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	form, err := r.Validate[StorePlayerRequest]()
	if err != nil {
		return web.Fail(err)
	}

	pos := champdomain.PlayerPositionUniversal
	if form.Position != nil && *form.Position != "" {
		pos = champdomain.PlayerPosition(*form.Position)
	}

	isGoalkeeper := false
	if raw, ok := form.IsGoalkeeper.Get(); ok {
		if b, valid := rules.ParseStrictBool(raw); valid {
			isGoalkeeper = b
		}
	}

	if _, err := championshipsvc.New().AddPlayer(r, champ.ID, team.ID, championshipsvc.AddPlayerInput{
		Name:         form.Name,
		JerseyNumber: form.JerseyNumber,
		Position:     pos,
		IsGoalkeeper: isGoalkeeper,
	}); err != nil {
		return championships.FailOrNotFound(err)
	}

	return web.Back().With("success", rules.ChampionshipPlayerCreatedMessage)
}

func Update(r *web.Request) *web.Response {
	champ, err := championships.FindChampionship(r)
	if err != nil {
		return championships.FailOrNotFound(err)
	}
	team, err := championships.FindTeam(r, champ.ID)
	if err != nil {
		return championships.FailOrNotFound(err)
	}
	player, err := championships.FindPlayer(r, champ.ID, team.ID)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	form, err := r.Validate[UpdatePlayerRequest]()
	if err != nil {
		return web.Fail(err)
	}

	var in championshipsvc.UpdatePlayerInput
	if name, ok := form.Name.Get(); ok {
		in.Name = &name
	}
	if jersey, ok := form.JerseyNumber.Get(); ok {
		in.JerseyNumber = &jersey
	}
	if posPtr, ok := form.Position.Get(); ok && posPtr != nil && *posPtr != "" {
		p := champdomain.PlayerPosition(*posPtr)
		in.Position = &p
	}
	if rawGK, ok := form.IsGoalkeeper.Get(); ok {
		if b, valid := rules.ParseStrictBool(rawGK); valid {
			in.IsGoalkeeper = &b
		}
	}

	if _, err := championshipsvc.New().UpdatePlayer(r, champ.ID, team.ID, player.ID, in); err != nil {
		return championships.FailOrNotFound(err)
	}

	return web.Back().With("success", rules.ChampionshipPlayerUpdatedMessage)
}

func Destroy(r *web.Request) *web.Response {
	champ, err := championships.FindChampionship(r)
	if err != nil {
		return championships.FailOrNotFound(err)
	}
	team, err := championships.FindTeam(r, champ.ID)
	if err != nil {
		return championships.FailOrNotFound(err)
	}
	player, err := championships.FindPlayer(r, champ.ID, team.ID)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	if err := championshipsvc.New().RemovePlayer(r, champ.ID, team.ID, player.ID); err != nil {
		return championships.FailOrNotFound(err)
	}

	return web.Back().With("success", rules.ChampionshipPlayerDeletedMessage)
}
