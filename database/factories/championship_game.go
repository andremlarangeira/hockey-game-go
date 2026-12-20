package factories

import (
	"fmt"

	"go.laravel.com/factory"

	"app/models"
)

var ChampionshipGame = factory.New(func(fake *factory.Faker) models.ChampionshipGame {
	groupCode := "A"
	venue := "Ginásio Municipal"

	return models.ChampionshipGame{
		Phase:       models.GamePhaseGroup,
		GroupCode:   &groupCode,
		RoundNumber: 1,
		LegNumber:   1,
		SlotKey:     fmt.Sprintf("G-A-L1-%d", fake.Unique().Number(1, 99999)),
		HomeSource:  "team:1",
		AwaySource:  "team:2",
		Venue:       &venue,
		Status:      models.GameStatusScheduled,
	}
}).For(Championship, "championship").AfterMaking(func(game *models.ChampionshipGame) {
	if game.UserID == 0 && game.Championship != nil {
		game.UserID = game.Championship.UserID
	}
})
