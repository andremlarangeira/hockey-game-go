package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createGoalsTable(ctx context.Context) error {
	return schema.Create(ctx, "goals", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.ForeignID("match_id").References("matches").CascadeOnDelete()
		table.String("team")
		table.ForeignID("scorer_id").Nullable().References("players").NullOnDelete()
		table.ForeignID("assist_id").Nullable().References("players").NullOnDelete()
		table.String("scorer_name")
		table.String("assist_name").Nullable()
		table.TinyInteger("period").Unsigned()
		table.Integer("elapsed_seconds").Unsigned()
		table.Integer("remaining_seconds").Unsigned()
		table.Timestamp("recorded_at")
		table.Timestamps()

		table.Index("match_id").Name("goals_match_id_index")
		table.Index("user_id", "scorer_id")
		table.Index("user_id", "assist_id")
	})
}
