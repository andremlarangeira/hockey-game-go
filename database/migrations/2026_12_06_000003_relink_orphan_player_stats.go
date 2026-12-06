package migrations

import (
	"context"

	"app/services/maintenance"
)

func relinkOrphanPlayerStats(ctx context.Context) error {
	_, err := maintenance.RelinkOrphanPlayerStats(ctx, 100)
	return err
}
