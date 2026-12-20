package factories

import (
	"go.laravel.com/factory"

	"app/models"
)

var ChampionshipPlayer = factory.New(func(fake *factory.Faker) models.ChampionshipPlayer {
	return models.ChampionshipPlayer{
		Name:         fake.Name(),
		JerseyNumber: fake.Unique().Number(1, 999),
		Position:     models.PlayerPositionUniversal,
		IsGoalkeeper: false,
	}
}).For(ChampionshipTeam, "team").AfterMaking(func(player *models.ChampionshipPlayer) {
	if player.Team != nil {
		if player.ChampionshipID == 0 {
			player.ChampionshipID = player.Team.ChampionshipID
		}
		if player.UserID == 0 {
			player.UserID = player.Team.UserID
		}
	}
})
