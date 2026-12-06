package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createPlayersTable(ctx context.Context) error {
	return schema.Create(ctx, "players", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("name")
		table.SmallInteger("jersey_number").Unsigned()
		table.String("photo_path").Nullable()
		table.Decimal("level", 2, 1)
		table.Boolean("present").Default(true)
		table.Timestamp("presence_changed_at").Nullable()
		table.Timestamp("archived_at").Nullable()
		table.Char("public_token_hash").Length(64).Nullable().Unique()
		table.Text("public_token_enc").Nullable()
		table.Timestamp("public_enabled_at").Nullable()
		table.Timestamps()

		table.Unique("user_id", "jersey_number")
		table.Index("user_id", "present")
		table.Index("user_id", "archived_at")
	})
}
