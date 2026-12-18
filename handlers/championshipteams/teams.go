package championshipteams

import (
	"net/http"
	"strings"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/championships"
	"app/rules"
	championshipsvc "app/services/championships"
)

type StoreTeamRequest struct {
	Name           string      `json:"name"`
	ShortName      *string     `json:"short_name"`
	PrimaryColor   *string     `json:"primary_color"`
	SecondaryColor *string     `json:"secondary_color"`
	Logo           *web.Upload `json:"logo"`
	SeedPot        *int        `json:"seed_pot"`
}

func (f *StoreTeamRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rules.Required(), rules.Max(100)).Label("nome"),
		rule.Field(&f.ShortName, rules.Max(24)).Label("sigla"),
		rule.Field(&f.PrimaryColor, rules.HexColor()).Label("cor principal"),
		rule.Field(&f.SecondaryColor, rules.HexColor()).Label("cor secundária"),
		rule.Field(&f.Logo, rules.Image(), rules.Mimes("jpg", "jpeg", "png", "webp"), rules.FileMaxKB(4096), rules.ValidRasterImage()).
			Label("escudo"),
		rule.Field(&f.SeedPot, rules.BetweenInt(1, 16)).
			Label("pote de sorteio").
			Invalid("Informe um número inteiro válido para o pote de sorteio."),
	)
}

type UpdateTeamRequest struct {
	Name           validation.Sometimes[string]  `json:"name"`
	ShortName      validation.Sometimes[*string] `json:"short_name"`
	PrimaryColor   validation.Sometimes[string]  `json:"primary_color"`
	SecondaryColor validation.Sometimes[string]  `json:"secondary_color"`
	Logo           *web.Upload                   `json:"logo"`
	SeedPot        validation.Sometimes[*int]    `json:"seed_pot"`
	RemoveLogo     validation.Sometimes[any]     `json:"remove_logo"`
}

func (f *UpdateTeamRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rules.Required(), rules.Max(100)).Label("nome"),
		rule.Field(&f.ShortName, rules.Max(24)).Label("sigla"),
		rule.Field(&f.PrimaryColor, rules.Required(), rules.HexColor()).Label("cor principal"),
		rule.Field(&f.SecondaryColor, rules.Required(), rules.HexColor()).Label("cor secundária"),
		rule.Field(&f.Logo, rules.Image(), rules.Mimes("jpg", "jpeg", "png", "webp"), rules.FileMaxKB(4096), rules.ValidRasterImage()).
			Label("escudo"),
		rule.Field(&f.SeedPot, rules.BetweenInt(1, 16)).
			Label("pote de sorteio").
			Invalid("Informe um número inteiro válido para o pote de sorteio."),
		rule.Field(&f.RemoveLogo, rules.Required(), rules.StrictBoolean()).
			Label("remover escudo"),
	)
}

func Store(r *web.Request) *web.Response {
	champ, err := championships.FindChampionship(r)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	form, err := r.Validate[StoreTeamRequest]()
	if err != nil {
		if web.StatusOf(err) == http.StatusRequestEntityTooLarge {
			return web.Invalid("logo", rules.FileTooLargeMessage("escudo", 4))
		}
		return web.Fail(err)
	}

	logo, err := championships.ReadLogoUpload(form.Logo)
	if err != nil {
		return web.Fail(err)
	}

	primaryColor := "#2563eb"
	if form.PrimaryColor != nil && strings.TrimSpace(*form.PrimaryColor) != "" {
		primaryColor = strings.TrimSpace(*form.PrimaryColor)
	}
	secondaryColor := "#ffffff"
	if form.SecondaryColor != nil && strings.TrimSpace(*form.SecondaryColor) != "" {
		secondaryColor = strings.TrimSpace(*form.SecondaryColor)
	}

	if _, err := championshipsvc.New().EnrollTeam(r, champ.ID, championshipsvc.EnrollTeamInput{
		Name:           form.Name,
		ShortName:      form.ShortName,
		PrimaryColor:   primaryColor,
		SecondaryColor: secondaryColor,
		Logo:           logo,
		SeedPot:        form.SeedPot,
	}); err != nil {
		return championships.FailOrNotFound(err)
	}

	return web.Back().With("success", rules.ChampionshipTeamCreatedMessage)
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

	form, err := r.Validate[UpdateTeamRequest]()
	if err != nil {
		if web.StatusOf(err) == http.StatusRequestEntityTooLarge {
			return web.Invalid("logo", rules.FileTooLargeMessage("escudo", 4))
		}
		return web.Fail(err)
	}

	logo, err := championships.ReadLogoUpload(form.Logo)
	if err != nil {
		return web.Fail(err)
	}

	in := championshipsvc.UpdateTeamInput{
		Logo: logo,
	}
	if name, ok := form.Name.Get(); ok {
		in.Name = &name
	}
	if shortPtr, ok := form.ShortName.Get(); ok {
		if shortPtr == nil {
			empty := ""
			in.ShortName = &empty
		} else {
			in.ShortName = shortPtr
		}
	}
	if primary, ok := form.PrimaryColor.Get(); ok {
		in.PrimaryColor = &primary
	}
	if secondary, ok := form.SecondaryColor.Get(); ok {
		in.SecondaryColor = &secondary
	}
	if potPtr, ok := form.SeedPot.Get(); ok {
		if potPtr == nil {
			in.ClearSeedPot = true
		} else {
			in.SeedPot = potPtr
		}
	}
	if rawRemove, ok := form.RemoveLogo.Get(); ok {
		if remove, valid := rules.ParseStrictBool(rawRemove); valid {
			in.RemoveLogo = remove
		}
	}

	if _, err := championshipsvc.New().UpdateTeam(r, champ.ID, team.ID, in); err != nil {
		return championships.FailOrNotFound(err)
	}

	return web.Back().With("success", rules.ChampionshipTeamUpdatedMessage)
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

	if err := championshipsvc.New().RemoveTeam(r, champ.ID, team.ID); err != nil {
		return championships.FailOrNotFound(err)
	}

	return web.Back().With("success", rules.ChampionshipTeamDeletedMessage)
}
