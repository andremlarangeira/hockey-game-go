package factories

import (
	"fmt"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/factory"

	"app/models"
)

var Championship = factory.New(func(fake *factory.Faker) models.Championship {
	startsOn := date.Date{Year: 2026, Month: 11, Day: 15}
	endsOn := date.Date{Year: 2026, Month: 11, Day: 22}
	venue := "Ginásio Municipal"
	emptyResolutions := db.NewJSON(models.ManualTieResolutions{})

	return models.Championship{
		Name:                 fmt.Sprintf("Copa %s %d de Hóquei", fake.City(), fake.Unique().Number(1, 99999)),
		City:                 fake.City(),
		Venue:                &venue,
		StartsOn:             &startsOn,
		EndsOn:               &endsOn,
		Status:               models.ChampionshipStatusDraft,
		Rules:                db.NewJSON(models.DefaultChampionshipRules()),
		ManualTieResolutions: &emptyResolutions,
	}
}).For(User, "user")
