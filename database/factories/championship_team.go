package factories

import (
	"strings"

	"go.laravel.com/factory"

	"app/models"
)

var ChampionshipTeam = factory.New(func(fake *factory.Faker) models.ChampionshipTeam {
	shortName := strings.ToUpper(fake.Alphanumeric(3))

	return models.ChampionshipTeam{
		Name:           fake.Unique().Company() + " HC",
		ShortName:      &shortName,
		PrimaryColor:   "#2563eb",
		SecondaryColor: "#ffffff",
	}
}).For("championship", Championship).AfterMaking(func(team *models.ChampionshipTeam) {
	if team.UserID == 0 && team.Championship != nil {
		team.UserID = team.Championship.UserID
	}
})
