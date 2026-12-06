package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createChampionshipGamesTable(ctx context.Context) error {
	return schema.Create(ctx, "championship_games", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.ForeignID("championship_id").References("championships").CascadeOnDelete()
		table.String("phase").Length(24)
		table.String("group_code").Length(8).Nullable()
		table.SmallInteger("round_number").Unsigned().Default(1)
		table.TinyInteger("leg_number").Unsigned().Default(1)
		table.String("slot_key").Length(32)
		table.SmallInteger("bracket_position").Unsigned().Nullable()
		table.String("home_source").Length(48)
		table.String("away_source").Length(48)
		table.ForeignID("home_team_id").Nullable().References("championship_teams").NullOnDelete()
		table.ForeignID("away_team_id").Nullable().References("championship_teams").NullOnDelete()
		table.String("venue").Length(140).Nullable()
		table.Timestamp("scheduled_at").Nullable()
		table.String("status").Length(24).Default("scheduled")
		table.Boolean("is_bye").Default(false)
		table.SmallInteger("home_regular_score").Unsigned().Default(0)
		table.SmallInteger("away_regular_score").Unsigned().Default(0)
		table.Boolean("went_to_overtime").Default(false)
		table.Boolean("went_to_shootout").Default(false)
		table.SmallInteger("home_shootout_score").Unsigned().Default(0)
		table.SmallInteger("away_shootout_score").Unsigned().Default(0)
		table.ForeignID("winner_team_id").Nullable().References("championship_teams").NullOnDelete()
		table.Timestamp("started_at").Nullable()
		table.Timestamp("finished_at").Nullable()
		table.Timestamps()

		table.Unique("championship_id", "slot_key")
		table.Unique("championship_id", "phase", "group_code", "leg_number", "home_team_id", "away_team_id").Name("championship_games_unique_fixture")
		table.Index("championship_id", "phase", "status").Name("champ_games_champ_phase_status_idx")
		table.Index("championship_id", "group_code", "status").Name("champ_games_champ_group_status_idx")
	})
}
