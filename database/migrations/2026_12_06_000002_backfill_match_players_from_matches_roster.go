package migrations

import (
	"context"

	"app/services/maintenance"
)

func backfillMatchPlayersFromMatchesRoster(ctx context.Context) error {
	_, err := maintenance.BackfillMatchPlayers(ctx, 100)
	return err
}
