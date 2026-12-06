package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createChampionshipsTable(ctx context.Context) error {
	return schema.Create(ctx, "championships", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("name").Length(120)
		table.String("city").Length(100)
		table.String("venue").Length(140).Nullable()
		table.Date("starts_on").Nullable()
		table.Date("ends_on").Nullable()
		table.String("status").Length(24).Default("draft")
		table.JSON("rules")
		table.JSON("manual_tie_resolutions").Nullable()
		table.Timestamp("drawn_at").Nullable()
		table.Timestamp("bracket_generated_at").Nullable()
		table.Timestamp("completed_at").Nullable()
		table.Char("public_token_hash").Length(64).Nullable().Unique()
		table.Text("public_token_enc").Nullable()
		table.Timestamp("public_enabled_at").Nullable()
		table.Timestamps()

		table.Index("user_id", "status")
	})
}
