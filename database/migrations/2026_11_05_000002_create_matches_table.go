package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createMatchesTable(ctx context.Context) error {
	return schema.Create(ctx, "matches", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.UUID("client_uuid").Nullable().Unique()
		table.TinyInteger("home_score").Unsigned().Default(0)
		table.TinyInteger("away_score").Unsigned().Default(0)
		table.JSON("settings")
		table.JSON("roster")
		table.JSON("timeline").Nullable()
		table.Timestamp("started_at").Nullable()
		table.Timestamp("finished_at").Nullable()
		table.Char("public_token_hash").Length(64).Nullable().Unique()
		table.Text("public_token_enc").Nullable()
		table.Timestamp("public_enabled_at").Nullable()
		table.Timestamps()

		table.Index("user_id", "finished_at")
	})
}
