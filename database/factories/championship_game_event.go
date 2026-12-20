package factories

import (
	"go.laravel.com/factory"

	"app/models"
)

var ChampionshipGameEvent = factory.New(func(fake *factory.Faker) models.ChampionshipGameEvent {
	side := models.TeamSideHome
	period := 1

	return models.ChampionshipGameEvent{
		Type:             models.GameEventTypeGoal,
		Side:             &side,
		Period:           &period,
		ElapsedSeconds:   90,
		RemainingSeconds: 510,
		RecordedAt:       fake.Now(),
	}
}).For(ChampionshipGame, "game").AfterMaking(func(ev *models.ChampionshipGameEvent) {
	if ev.Game != nil {
		if ev.ChampionshipID == 0 {
			ev.ChampionshipID = ev.Game.ChampionshipID
		}
		if ev.UserID == 0 {
			ev.UserID = ev.Game.UserID
		}
	}
})
