package factories

import (
	"go.laravel.com/factory"

	"app/models"
)

var Goal = factory.New(func(fake *factory.Faker) models.Goal {
	return models.Goal{
		Team:             string(models.TeamSideHome),
		ScorerName:       fake.Name(),
		Period:           1,
		ElapsedSeconds:   120,
		RemainingSeconds: 480,
		RecordedAt:       fake.Now(),
	}
}).For(HockeyMatch, "hockey_match").AfterMaking(func(goal *models.Goal) {
	if goal.UserID == 0 && goal.HockeyMatch != nil {
		goal.UserID = goal.HockeyMatch.UserID
	}
})
