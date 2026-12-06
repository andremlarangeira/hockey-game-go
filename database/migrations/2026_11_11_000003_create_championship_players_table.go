package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createChampionshipPlayersTable(ctx context.Context) error {
	return schema.Create(ctx, "championship_players", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.ForeignID("championship_id").References("championships").CascadeOnDelete()
		table.ForeignID("championship_team_id").References("championship_teams").CascadeOnDelete()
		table.String("name").Length(100)
		table.SmallInteger("jersey_number").Unsigned()
		table.String("position").Length(24).Default("universal")
		table.Boolean("is_goalkeeper").Default(false)
		table.Timestamps()

		table.Unique("championship_team_id", "jersey_number").Name("champ_players_team_jersey_unique")
		table.Index("championship_id", "championship_team_id").Name("champ_players_champ_team_idx")
	})
}
