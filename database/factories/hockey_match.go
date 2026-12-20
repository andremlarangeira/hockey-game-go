package factories

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/factory"

	"app/models"
)

var HockeyMatch = factory.New(func(fake *factory.Faker) models.HockeyMatch {
	now := fake.Now()

	return models.HockeyMatch{
		HomeScore: 2,
		AwayScore: 1,
		Settings:  db.NewJSON(models.DefaultMatchSettings()),
		Roster: db.NewJSON(models.MatchRoster{
			Home: models.RosterTeam{
				Name:    "Time Casa",
				Color:   "#166534",
				Players: []models.RosterPlayer{},
			},
			Away: models.RosterTeam{
				Name:    "Time Visitante",
				Color:   "#2563eb",
				Players: []models.RosterPlayer{},
			},
		}),
		StartedAt:  new(now.Add(-30 * time.Minute)),
		FinishedAt: new(now),
	}
}).For(User, "user")
