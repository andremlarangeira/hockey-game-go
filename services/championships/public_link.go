package championships

import (
	"context"

	"go.laravel.com/db"

	"app/models"
	"app/tenancy"
)

// EnablePublicLink activates (or reuses) the championship's public link and records an audit log entry.
func (e *Engine) EnablePublicLink(ctx context.Context, championshipID int64) (string, error) {
	return db.TransactionValue(ctx, func(txCtx context.Context) (string, error) {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return "", err
		}

		token, err := tenancy.EnableChampionshipPublicLink(txCtx, locked.ID)
		if err != nil {
			return "", err
		}

		if err := writeAuditLog(
			txCtx,
			locked.ID,
			nil,
			"public_link_enabled",
			nil,
			nil,
			models.AuditSnapshot{"public_link_enabled": true},
			nowUTC(txCtx),
		); err != nil {
			return "", err
		}

		return token, nil
	})
}

// RegeneratePublicLink replaces the championship's public link token and records an audit log entry.
func (e *Engine) RegeneratePublicLink(ctx context.Context, championshipID int64) (string, error) {
	return db.TransactionValue(ctx, func(txCtx context.Context) (string, error) {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return "", err
		}

		token, err := tenancy.RegenerateChampionshipPublicLink(txCtx, locked.ID)
		if err != nil {
			return "", err
		}

		if err := writeAuditLog(
			txCtx,
			locked.ID,
			nil,
			"public_link_regenerated",
			nil,
			nil,
			models.AuditSnapshot{"public_link_enabled": true},
			nowUTC(txCtx),
		); err != nil {
			return "", err
		}

		return token, nil
	})
}

// DisablePublicLink revokes the championship's public link and records an audit log entry.
func (e *Engine) DisablePublicLink(ctx context.Context, championshipID int64) error {
	return db.Transaction(ctx, func(txCtx context.Context) error {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return err
		}

		if err := tenancy.DisableChampionshipPublicLink(txCtx, locked.ID); err != nil {
			return err
		}

		return writeAuditLog(
			txCtx,
			locked.ID,
			nil,
			"public_link_disabled",
			nil,
			nil,
			models.AuditSnapshot{"public_link_enabled": false},
			nowUTC(txCtx),
		)
	})
}
