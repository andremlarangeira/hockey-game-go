package factories

import (
	"go.laravel.com/factory"

	"app/models"
)

var MatchPlayer = factory.New(func(fake *factory.Faker) models.MatchPlayer {
	return models.NewMatchPlayer(0, fake.Name(), string(models.TeamSideHome))
}).For("hockey_match", HockeyMatch).AfterMaking(func(mp *models.MatchPlayer) {
	if mp.UserID == 0 && mp.HockeyMatch != nil {
		mp.UserID = mp.HockeyMatch.UserID
	}
})
