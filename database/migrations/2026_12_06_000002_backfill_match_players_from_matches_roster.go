package migrations

import "context"

// No-op explícito: os dados legados devem ser populados sob demanda via comando
// `maintenance:backfill-match-players` (mantida registrada em migrations.go para preservar a ordem).
func backfillMatchPlayersFromMatchesRoster(_ context.Context) error {
	return nil
}
