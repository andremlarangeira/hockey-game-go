package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createPlayerRelinksTable(ctx context.Context) error {
	return schema.Create(ctx, "player_relinks", func(table *schema.Blueprint) {
		table.ID()
		table.String("table_name").Length(32)
		table.BigInteger("row_id").Unsigned()
		table.String("column_name").Length(32)
		table.BigInteger("player_id").Unsigned()
		table.Timestamp("created_at").Nullable()

		table.Unique("table_name", "row_id", "column_name").Name("player_relinks_target_unique")
		table.Index("player_id")
	})
}
