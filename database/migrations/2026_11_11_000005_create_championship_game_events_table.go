package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createChampionshipGameEventsTable(ctx context.Context) error {
	return schema.Create(ctx, "championship_game_events", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.ForeignID("championship_id").References("championships").CascadeOnDelete()
		table.ForeignID("championship_game_id").References("championship_games").CascadeOnDelete()
		table.UUID("client_uuid").Nullable()
		table.String("type").Length(24)
		table.String("side").Length(8).Nullable()
		table.ForeignID("team_id").Nullable().References("championship_teams").NullOnDelete()
		table.ForeignID("primary_player_id").Nullable().References("championship_players").NullOnDelete()
		table.ForeignID("first_assist_player_id").Nullable().References("championship_players").NullOnDelete()
		table.ForeignID("second_assist_player_id").Nullable().References("championship_players").NullOnDelete()
		table.TinyInteger("period").Unsigned().Nullable()
		table.Boolean("is_overtime").Default(false)
		table.Integer("elapsed_seconds").Unsigned().Default(0)
		table.Integer("remaining_seconds").Unsigned().Default(0)
		table.TinyInteger("shootout_round").Unsigned().Nullable()
		table.Boolean("shootout_scored").Nullable()
		table.String("period_mark_type").Length(24).Nullable()
		table.Timestamp("recorded_at")
		table.SoftDeletes()
		table.Timestamps()

		table.Unique("championship_game_id", "client_uuid").Name("champ_events_game_client_uuid_unique")
		table.Index("championship_game_id", "type", "deleted_at").Name("champ_events_game_type_idx")
		table.Index("championship_id", "type", "deleted_at", "primary_player_id").Name("champ_events_scorer_idx")
		table.Index("championship_id", "type", "deleted_at", "first_assist_player_id").Name("champ_events_assist1_idx")
		table.Index("championship_id", "type", "deleted_at", "second_assist_player_id").Name("champ_events_assist2_idx")
	})
}
