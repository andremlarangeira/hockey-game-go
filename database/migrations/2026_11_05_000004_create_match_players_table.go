package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createMatchPlayersTable(ctx context.Context) error {
	return schema.Create(ctx, "match_players", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("match_id").References("matches").CascadeOnDelete()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.ForeignID("player_id").Nullable().References("players").NullOnDelete()
		table.String("player_name")
		table.String("team").Length(16)
		table.Boolean("present").Default(true)
		table.Timestamps()

		table.Index("user_id", "player_id")
		table.Index("match_id")
		table.Unique("match_id", "player_id")
	})
}
