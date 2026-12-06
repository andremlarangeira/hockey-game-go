package migrations

import "context"

// No-op explícito: a religação de estatísticas órfãs (e reversão com --rollback) deve ser executada
// sob demanda via comando `maintenance:relink-orphans` (mantida em migrations.go para preservar a ordem).
func relinkOrphanPlayerStats(_ context.Context) error {
	return nil
}
