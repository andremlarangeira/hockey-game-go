package factories

import (
	"go.laravel.com/factory"

	"app/models"
)

var PlayerRelink = factory.New(func(fake *factory.Faker) models.PlayerRelink {
	return models.PlayerRelink{
		TargetTable: "goals",
		RowID:       int64(fake.Unique().Number(1, 999999)),
		ColumnName:  "scorer_id",
		PlayerID:    int64(fake.Number(1, 1000)),
		CreatedAt:   new(fake.Now()),
	}
})
