package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createChampionshipAuditLogsTable(ctx context.Context) error {
	return schema.Create(ctx, "championship_audit_logs", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.ForeignID("championship_id").References("championships").CascadeOnDelete()
		table.ForeignID("championship_game_id").Nullable().References("championship_games").NullOnDelete()
		table.ForeignID("actor_user_id").References("users").CascadeOnDelete()
		table.String("action").Length(48)
		table.String("reason").Length(500).Nullable()
		table.JSON("before_snapshot").Nullable()
		table.JSON("after_snapshot").Nullable()
		table.Timestamp("recorded_at")
		table.Timestamps()

		table.Index("championship_id", "recorded_at").Name("champ_audit_logs_champ_recorded_idx")
	})
}
