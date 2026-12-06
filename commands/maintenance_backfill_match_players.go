package commands

import (
	"context"
	"flag"

	"go.laravel.com/console"

	"app/services/maintenance"
)

// MaintenanceBackfillMatchPlayers populates missing match_players rows from matches.roster.
type MaintenanceBackfillMatchPlayers struct {
	chunk int
}

func (*MaintenanceBackfillMatchPlayers) Name() string {
	return "maintenance:backfill-match-players"
}

func (*MaintenanceBackfillMatchPlayers) Description() string {
	return "Popula match_players a partir do roster das partidas legadas"
}

func (cmd *MaintenanceBackfillMatchPlayers) Flags(flags *flag.FlagSet) {
	flags.IntVar(&cmd.chunk, "chunk", 100, "Quantidade de partidas por lote")
}

func (cmd *MaintenanceBackfillMatchPlayers) Run(ctx context.Context, c *console.Console) error {
	inserted, err := maintenance.BackfillMatchPlayers(ctx, cmd.chunk)
	if err != nil {
		return err
	}
	c.Successf("Backfill concluído: %d registros inseridos em match_players.", inserted)
	return nil
}
