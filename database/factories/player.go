package factories

import (
	"go.laravel.com/factory"
	"go.laravel.com/numeric"

	"app/models"
)

var Player = factory.New(func(fake *factory.Faker) models.Player {
	level := fake.Pick("1.0", "1.5", "2.0", "2.5", "3.0", "3.5", "4.0", "4.5", "5.0")

	player := models.NewPlayer(fake.Name(), fake.Unique().Number(1, 999), numeric.MustParse(level))
	return player
}).For(User, "user")

func ArchivedPlayer(fake *factory.Faker, player *models.Player) {
	player.ArchivedAt = new(fake.Now())
}

func AbsentPlayer(_ *factory.Faker, player *models.Player) {
	player.Present = false
}
