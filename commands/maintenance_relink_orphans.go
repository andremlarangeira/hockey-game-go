package commands

import (
	"context"
	"flag"

	"go.laravel.com/console"

	"app/services/maintenance"
)

// MaintenanceRelinkOrphans relinks orphan player stats by unique normalized name or reverts relinks with --rollback.
type MaintenanceRelinkOrphans struct {
	rollback bool
	chunk    int
}

func (*MaintenanceRelinkOrphans) Name() string {
	return "maintenance:relink-orphans"
}

func (*MaintenanceRelinkOrphans) Description() string {
	return "Religa estatísticas órfãs por nome único ou reverte com --rollback"
}

func (cmd *MaintenanceRelinkOrphans) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.rollback, "rollback", false, "Reverte apenas os vínculos registrados em player_relinks")
	flags.IntVar(&cmd.chunk, "chunk", 100, "Quantidade de registros por lote")
}

func (cmd *MaintenanceRelinkOrphans) Run(ctx context.Context, c *console.Console) error {
	if cmd.rollback {
		reverted, err := maintenance.RollbackOrphanPlayerStatsRelink(ctx, cmd.chunk)
		if err != nil {
			return err
		}
		c.Successf("Rollback concluído: %d vínculos revertidos.", reverted)
		return nil
	}

	relinked, err := maintenance.RelinkOrphanPlayerStats(ctx, cmd.chunk)
	if err != nil {
		return err
	}
	c.Successf("Relink concluído: %d vínculos aplicados.", relinked)
	return nil
}
