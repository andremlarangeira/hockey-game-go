package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createChampionshipTeamsTable(ctx context.Context) error {
	return schema.Create(ctx, "championship_teams", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.ForeignID("championship_id").References("championships").CascadeOnDelete()
		table.String("name").Length(100)
		table.String("short_name").Length(24).Nullable()
		table.Char("primary_color").Length(7).Default("#2563eb")
		table.Char("secondary_color").Length(7).Default("#ffffff")
		table.String("logo_path").Length(255).Nullable()
		table.String("group_code").Length(8).Nullable()
		table.SmallInteger("group_draw_order").Unsigned().Nullable()
		table.SmallInteger("seed_pot").Unsigned().Nullable()
		table.Timestamps()

		table.Unique("championship_id", "name")
		table.Unique("championship_id", "group_code", "group_draw_order").Name("championship_teams_group_order_unique")
	})
}
