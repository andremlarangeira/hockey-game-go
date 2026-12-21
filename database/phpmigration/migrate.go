package phpmigration

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.laravel.com/crypt"
	"go.laravel.com/db"

	"app/database/migrations"
	"app/tenancy"
)

var (
	ErrUnsupportedDialect      = errors.New("phpmigration: unsupported database dialect")
	ErrInvalidAppKey           = errors.New("phpmigration: invalid or missing APP_KEY")
	ErrMissingBaseTables       = errors.New("phpmigration: required base tables are missing")
	ErrUnconvertedPublicTokens = errors.New("phpmigration: unconverted legacy public tokens remain")
)

var (
	requiredBaseTables = []string{
		"users",
		"players",
		"matches",
		"match_players",
		"goals",
		"championships",
		"migrations",
	}

	preservedCountTables = []string{
		"users",
		"players",
		"matches",
		"match_players",
		"goals",
		"championships",
	}

	publicLinkTables = []string{
		"matches",
		"players",
		"championships",
	}
)

type indexSpec struct {
	Name   string
	Column string
}

type runtimeTableSpec struct {
	Table   string
	Column  string
	Indexes []indexSpec
}

var runtimeTableSpecs = []runtimeTableSpec{
	{
		Table:  "sessions",
		Column: "last_activity",
		Indexes: []indexSpec{
			{Name: "sessions_last_activity_index", Column: "last_activity"},
			{Name: "sessions_user_id_index", Column: "user_id"},
		},
	},
	{
		Table:  "cache",
		Column: "expiration",
		Indexes: []indexSpec{
			{Name: "cache_expiration_index", Column: "expiration"},
		},
	},
	{
		Table:  "cache_locks",
		Column: "expiration",
		Indexes: []indexSpec{
			{Name: "cache_locks_expiration_index", Column: "expiration"},
		},
	},
}

type renameSpec struct {
	Table   string
	OldName string
	NewName string
}

var divergentRenameSpecs = []renameSpec{
	{
		Table:   "championship_audit_logs",
		OldName: "championship_audit_logs_championship_id_recorded_at_index",
		NewName: "champ_audit_logs_champ_recorded_idx",
	},
	{
		Table:   "championship_games",
		OldName: "championship_games_championship_id_group_code_status_index",
		NewName: "champ_games_champ_group_status_idx",
	},
	{
		Table:   "championship_games",
		OldName: "championship_games_championship_id_phase_status_index",
		NewName: "champ_games_champ_phase_status_idx",
	},
	{
		Table:   "championship_players",
		OldName: "championship_players_championship_id_championship_team_id_index",
		NewName: "champ_players_champ_team_idx",
	},
	{
		Table:   "championship_players",
		OldName: "championship_players_championship_team_id_jersey_number_unique",
		NewName: "champ_players_team_jersey_unique",
	},
	{
		Table:   "player_relinks",
		OldName: "player_relinks_table_name_row_id_column_name_unique",
		NewName: "player_relinks_target_unique",
	},
}

// Options controls how Run executes the PHP-to-Go migration.
type Options struct {
	DryRun bool
}

// TableCount holds the row count of a preserved domain table.
type TableCount struct {
	Table string
	Count int64
}

// PublicLinkTableReport summarizes public token conversion for one table.
type PublicLinkTableReport struct {
	Table                   string
	HasLegacyColumn         bool
	ColumnsAdded            []string
	TokensConverted         int64
	UniqueAdded             bool
	LegacyConstraintDropped bool
	LegacyColumnDropped     bool
}

// RuntimeTableReport summarizes sessions/cache/cache_locks alignment.
type RuntimeTableReport struct {
	Table                string
	Column               string
	PreviousType         string
	Created              bool
	ConvertedToTimestamp bool
	LegacyRowsCleared    int64
	IndexesEnsured       []string
}

// SchemaAdjustment describes one index or constraint change.
type SchemaAdjustment struct {
	Table  string
	Action string
}

// Report contains the safe, secret-free summary of a dry-run or applied migration.
type Report struct {
	DryRun               bool
	PreservedCounts      []TableCount
	PublicLinks          []PublicLinkTableReport
	RuntimeTables        []RuntimeTableReport
	SchemaAdjustments    []SchemaAdjustment
	MigrationsRegistered []string
	MigrationBatch       int
	TotalGoMigrations    int
}

// HasPendingChanges reports whether the migration detected any schema or metadata work.
func (r Report) HasPendingChanges() bool {
	for _, pl := range r.PublicLinks {
		if len(pl.ColumnsAdded) > 0 || pl.TokensConverted > 0 || pl.UniqueAdded || pl.LegacyConstraintDropped || pl.LegacyColumnDropped {
			return true
		}
	}
	for _, rt := range r.RuntimeTables {
		if rt.Created || rt.ConvertedToTimestamp || len(rt.IndexesEnsured) > 0 {
			return true
		}
	}
	return len(r.SchemaAdjustments) > 0 || len(r.MigrationsRegistered) > 0
}

// Run inspects (when opts.DryRun is true) or migrates a PostgreSQL database from
// the PHP Laravel schema to the Laravel for Go schema inside a single transaction.
func Run(ctx context.Context, opts Options) (Report, error) {
	if err := validateGuardrails(ctx); err != nil {
		return Report{}, err
	}

	if opts.DryRun {
		return inspect(ctx)
	}

	var report Report
	err := db.Transaction(ctx, func(txCtx context.Context) error {
		var txErr error
		report, txErr = execute(txCtx)
		return txErr
	})
	if err != nil {
		return Report{}, err
	}

	return report, nil
}

func validateGuardrails(ctx context.Context) error {
	dialect := db.From(ctx).Dialect()
	if dialect != db.Postgres {
		return fmt.Errorf("%w: migrate:from-php suporta apenas PostgreSQL (dialeto atual: %s)", ErrUnsupportedDialect, dialect)
	}

	if _, err := crypt.From(ctx); err != nil {
		return fmt.Errorf("%w: configure APP_KEY válido antes de migrar (%v)", ErrInvalidAppKey, err)
	}

	var missing []string
	for _, table := range requiredBaseTables {
		ok, err := tableExists(ctx, table)
		if err != nil {
			return fmt.Errorf("phpmigration: falha ao verificar tabela %s: %w", table, err)
		}
		if !ok {
			missing = append(missing, table)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: tabelas básicas ausentes no schema atual: %s", ErrMissingBaseTables, strings.Join(missing, ", "))
	}

	return nil
}

func inspect(ctx context.Context) (Report, error) {
	report := Report{
		DryRun:            true,
		TotalGoMigrations: len(migrations.All),
	}

	counts, err := readPreservedCounts(ctx)
	if err != nil {
		return Report{}, err
	}
	report.PreservedCounts = counts

	for _, table := range publicLinkTables {
		item, err := inspectPublicLinksTable(ctx, table)
		if err != nil {
			return Report{}, err
		}
		report.PublicLinks = append(report.PublicLinks, item)
	}

	for _, spec := range runtimeTableSpecs {
		item, err := inspectRuntimeTable(ctx, spec)
		if err != nil {
			return Report{}, err
		}
		report.RuntimeTables = append(report.RuntimeTables, item)
	}

	adjustments, err := inspectSchemaAdjustments(ctx)
	if err != nil {
		return Report{}, err
	}
	report.SchemaAdjustments = adjustments

	missingMigs, nextBatch, err := inspectPendingGoMigrations(ctx)
	if err != nil {
		return Report{}, err
	}
	report.MigrationsRegistered = missingMigs
	report.MigrationBatch = nextBatch

	return report, nil
}

func execute(txCtx context.Context) (Report, error) {
	if _, err := db.Exec(txCtx, "SET LOCAL lock_timeout = '10s'"); err != nil {
		return Report{}, fmt.Errorf("phpmigration: falha ao definir lock_timeout: %w", err)
	}

	report := Report{
		DryRun:            false,
		TotalGoMigrations: len(migrations.All),
	}

	for _, table := range publicLinkTables {
		item, err := migratePublicLinksTable(txCtx, table)
		if err != nil {
			return Report{}, err
		}
		report.PublicLinks = append(report.PublicLinks, item)
	}

	for _, spec := range runtimeTableSpecs {
		item, err := migrateRuntimeTable(txCtx, spec)
		if err != nil {
			return Report{}, err
		}
		report.RuntimeTables = append(report.RuntimeTables, item)
	}

	adjustments, err := applySchemaAdjustments(txCtx)
	if err != nil {
		return Report{}, err
	}
	report.SchemaAdjustments = adjustments

	registered, batch, err := alignMigrationsTable(txCtx)
	if err != nil {
		return Report{}, err
	}
	report.MigrationsRegistered = registered
	report.MigrationBatch = batch

	counts, err := readPreservedCounts(txCtx)
	if err != nil {
		return Report{}, err
	}
	report.PreservedCounts = counts

	return report, nil
}

func readPreservedCounts(ctx context.Context) ([]TableCount, error) {
	counts := make([]TableCount, 0, len(preservedCountTables))
	for _, table := range preservedCountTables {
		total, err := countRows(ctx, table)
		if err != nil {
			return nil, fmt.Errorf("phpmigration: falha ao contar registros em %s: %w", table, err)
		}
		counts = append(counts, TableCount{Table: table, Count: total})
	}
	return counts, nil
}

func inspectPublicLinksTable(ctx context.Context, table string) (PublicLinkTableReport, error) {
	uniqueHashName := table + "_public_token_hash_unique"
	oldUniqueName := table + "_public_token_unique"

	_, hasHash, err := columnInfo(ctx, table, "public_token_hash")
	if err != nil {
		return PublicLinkTableReport{}, err
	}
	_, hasEnc, err := columnInfo(ctx, table, "public_token_enc")
	if err != nil {
		return PublicLinkTableReport{}, err
	}
	_, hasLegacy, err := columnInfo(ctx, table, "public_token")
	if err != nil {
		return PublicLinkTableReport{}, err
	}

	item := PublicLinkTableReport{
		Table:           table,
		HasLegacyColumn: hasLegacy,
	}
	if !hasHash {
		item.ColumnsAdded = append(item.ColumnsAdded, "public_token_hash")
	}
	if !hasEnc {
		item.ColumnsAdded = append(item.ColumnsAdded, "public_token_enc")
	}

	if hasLegacy {
		var query string
		if hasHash && hasEnc {
			query = fmt.Sprintf(
				"SELECT COUNT(*) FROM %s WHERE public_token IS NOT NULL AND btrim(public_token) <> '' AND (public_token_hash IS NULL OR public_token_enc IS NULL)",
				table,
			)
		} else {
			query = fmt.Sprintf(
				"SELECT COUNT(*) FROM %s WHERE public_token IS NOT NULL AND btrim(public_token) <> ''",
				table,
			)
		}
		count, err := db.SelectOne[int64](ctx, query)
		if err != nil {
			return PublicLinkTableReport{}, fmt.Errorf("phpmigration: falha ao contar tokens legados em %s: %w", table, err)
		}
		item.TokensConverted = count
		item.LegacyColumnDropped = true
	}

	hasUniqueHash, err := constraintExists(ctx, table, uniqueHashName)
	if err != nil {
		return PublicLinkTableReport{}, err
	}
	if !hasUniqueHash {
		item.UniqueAdded = true
	}

	oldCon, err := constraintExists(ctx, table, oldUniqueName)
	if err != nil {
		return PublicLinkTableReport{}, err
	}
	oldIdx, err := indexExists(ctx, table, oldUniqueName)
	if err != nil {
		return PublicLinkTableReport{}, err
	}
	if oldCon || oldIdx {
		item.LegacyConstraintDropped = true
	}

	return item, nil
}

func migratePublicLinksTable(txCtx context.Context, table string) (PublicLinkTableReport, error) {
	uniqueHashName := table + "_public_token_hash_unique"
	oldUniqueName := table + "_public_token_unique"

	_, hasHash, err := columnInfo(txCtx, table, "public_token_hash")
	if err != nil {
		return PublicLinkTableReport{}, err
	}
	_, hasEnc, err := columnInfo(txCtx, table, "public_token_enc")
	if err != nil {
		return PublicLinkTableReport{}, err
	}
	_, hasLegacy, err := columnInfo(txCtx, table, "public_token")
	if err != nil {
		return PublicLinkTableReport{}, err
	}

	item := PublicLinkTableReport{
		Table:           table,
		HasLegacyColumn: hasLegacy,
	}
	if !hasHash {
		item.ColumnsAdded = append(item.ColumnsAdded, "public_token_hash")
	}
	if !hasEnc {
		item.ColumnsAdded = append(item.ColumnsAdded, "public_token_enc")
	}

	if _, err := db.Exec(txCtx, fmt.Sprintf(
		"ALTER TABLE %s ADD COLUMN IF NOT EXISTS public_token_hash char(64), ADD COLUMN IF NOT EXISTS public_token_enc text",
		table,
	)); err != nil {
		return PublicLinkTableReport{}, fmt.Errorf("phpmigration: falha ao adicionar colunas de link público em %s: %w", table, err)
	}

	if hasLegacy {
		type legacyTokenRow struct {
			ID              int64
			PublicToken     string
			PublicTokenHash *string
			PublicTokenEnc  *string
		}

		rows, err := db.Select[legacyTokenRow](txCtx, fmt.Sprintf(
			"SELECT id, public_token, public_token_hash, public_token_enc FROM %s WHERE public_token IS NOT NULL AND btrim(public_token) <> '' AND (public_token_hash IS NULL OR public_token_enc IS NULL) ORDER BY id",
			table,
		))
		if err != nil {
			return PublicLinkTableReport{}, fmt.Errorf("phpmigration: falha ao ler tokens legados de %s: %w", table, err)
		}

		for _, row := range rows {
			hashVal := ""
			if row.PublicTokenHash != nil && *row.PublicTokenHash != "" {
				hashVal = *row.PublicTokenHash
			} else {
				hashVal = tenancy.HashPublicToken(row.PublicToken)
			}

			encVal := ""
			if row.PublicTokenEnc != nil && *row.PublicTokenEnc != "" {
				encVal = *row.PublicTokenEnc
			} else {
				encVal, err = tenancy.EncryptPublicToken(txCtx, row.PublicToken)
				if err != nil {
					return PublicLinkTableReport{}, fmt.Errorf("phpmigration: falha ao cifrar token público em %s (id=%d): %w", table, row.ID, err)
				}
			}

			if _, err := db.Exec(
				txCtx,
				fmt.Sprintf("UPDATE %s SET public_token_hash = ?, public_token_enc = ? WHERE id = ?", table),
				hashVal,
				encVal,
				row.ID,
			); err != nil {
				return PublicLinkTableReport{}, fmt.Errorf("phpmigration: falha ao atualizar token público em %s (id=%d): %w", table, row.ID, err)
			}
			item.TokensConverted++
		}

		remaining, err := db.SelectOne[int64](txCtx, fmt.Sprintf(
			"SELECT COUNT(*) FROM %s WHERE public_token IS NOT NULL AND btrim(public_token) <> '' AND (public_token_hash IS NULL OR public_token_enc IS NULL)",
			table,
		))
		if err != nil {
			return PublicLinkTableReport{}, fmt.Errorf("phpmigration: falha ao validar conversão de tokens em %s: %w", table, err)
		}
		if remaining > 0 {
			return PublicLinkTableReport{}, fmt.Errorf("%w: tabela %s ainda possui %d linha(s) sem public_token_hash ou public_token_enc", ErrUnconvertedPublicTokens, table, remaining)
		}
	}

	hasUniqueHash, err := constraintExists(txCtx, table, uniqueHashName)
	if err != nil {
		return PublicLinkTableReport{}, err
	}
	if !hasUniqueHash {
		hasUniqueIdx, err := indexExists(txCtx, table, uniqueHashName)
		if err != nil {
			return PublicLinkTableReport{}, err
		}
		if hasUniqueIdx {
			if _, err := db.Exec(txCtx, fmt.Sprintf(
				"ALTER TABLE %s ADD CONSTRAINT %s UNIQUE USING INDEX %s",
				table, uniqueHashName, uniqueHashName,
			)); err != nil {
				return PublicLinkTableReport{}, fmt.Errorf("phpmigration: falha ao promover índice único %s em %s: %w", uniqueHashName, table, err)
			}
		} else {
			if _, err := db.Exec(txCtx, fmt.Sprintf(
				"ALTER TABLE %s ADD CONSTRAINT %s UNIQUE (public_token_hash)",
				table, uniqueHashName,
			)); err != nil {
				return PublicLinkTableReport{}, fmt.Errorf("phpmigration: falha ao criar constraint %s em %s: %w", uniqueHashName, table, err)
			}
		}
		item.UniqueAdded = true
	}

	oldCon, err := constraintExists(txCtx, table, oldUniqueName)
	if err != nil {
		return PublicLinkTableReport{}, err
	}
	oldIdx, err := indexExists(txCtx, table, oldUniqueName)
	if err != nil {
		return PublicLinkTableReport{}, err
	}
	if oldCon || oldIdx {
		if _, err := db.Exec(txCtx, fmt.Sprintf("ALTER TABLE %s DROP CONSTRAINT IF EXISTS %s", table, oldUniqueName)); err != nil {
			return PublicLinkTableReport{}, fmt.Errorf("phpmigration: falha ao remover constraint legada %s em %s: %w", oldUniqueName, table, err)
		}
		if _, err := db.Exec(txCtx, fmt.Sprintf("DROP INDEX IF EXISTS %s", oldUniqueName)); err != nil {
			return PublicLinkTableReport{}, fmt.Errorf("phpmigration: falha ao remover índice legado %s em %s: %w", oldUniqueName, table, err)
		}
		item.LegacyConstraintDropped = true
	}

	if hasLegacy {
		if _, err := db.Exec(txCtx, fmt.Sprintf("ALTER TABLE %s DROP COLUMN IF EXISTS public_token", table)); err != nil {
			return PublicLinkTableReport{}, fmt.Errorf("phpmigration: falha ao remover coluna legada public_token em %s: %w", table, err)
		}
		item.LegacyColumnDropped = true
	}

	return item, nil
}

func inspectRuntimeTable(ctx context.Context, spec runtimeTableSpec) (RuntimeTableReport, error) {
	item := RuntimeTableReport{
		Table:  spec.Table,
		Column: spec.Column,
	}

	exists, err := tableExists(ctx, spec.Table)
	if err != nil {
		return RuntimeTableReport{}, err
	}
	if !exists {
		item.PreviousType = "missing"
		item.Created = true
		for _, idx := range spec.Indexes {
			item.IndexesEnsured = append(item.IndexesEnsured, idx.Name)
		}
		return item, nil
	}

	meta, hasCol, err := columnInfo(ctx, spec.Table, spec.Column)
	if err != nil {
		return RuntimeTableReport{}, err
	}
	if !hasCol {
		return RuntimeTableReport{}, fmt.Errorf("phpmigration: coluna esperada %s.%s não encontrada", spec.Table, spec.Column)
	}
	item.PreviousType = meta.DataType

	switch {
	case isIntegerColumn(meta):
		item.ConvertedToTimestamp = true
		total, err := countRows(ctx, spec.Table)
		if err != nil {
			return RuntimeTableReport{}, fmt.Errorf("phpmigration: falha ao contar registros legados em %s: %w", spec.Table, err)
		}
		item.LegacyRowsCleared = total
	case isTimestampColumn(meta):
		// Already migrated to timestamp; preserve live sessions/cache.
	default:
		return RuntimeTableReport{}, fmt.Errorf("phpmigration: tipo inesperado em %s.%s (%s / %s)", spec.Table, spec.Column, meta.DataType, meta.UDTName)
	}

	for _, idx := range spec.Indexes {
		hasIdx, err := indexExists(ctx, spec.Table, idx.Name)
		if err != nil {
			return RuntimeTableReport{}, err
		}
		if !hasIdx {
			item.IndexesEnsured = append(item.IndexesEnsured, idx.Name)
		}
	}

	return item, nil
}

func migrateRuntimeTable(txCtx context.Context, spec runtimeTableSpec) (RuntimeTableReport, error) {
	item := RuntimeTableReport{
		Table:  spec.Table,
		Column: spec.Column,
	}

	exists, err := tableExists(txCtx, spec.Table)
	if err != nil {
		return RuntimeTableReport{}, err
	}
	if !exists {
		if err := createRuntimeTable(txCtx, spec.Table); err != nil {
			return RuntimeTableReport{}, err
		}
		item.PreviousType = "missing"
		item.Created = true
		for _, idx := range spec.Indexes {
			item.IndexesEnsured = append(item.IndexesEnsured, idx.Name)
		}
		return item, nil
	}

	meta, hasCol, err := columnInfo(txCtx, spec.Table, spec.Column)
	if err != nil {
		return RuntimeTableReport{}, err
	}
	if !hasCol {
		return RuntimeTableReport{}, fmt.Errorf("phpmigration: coluna esperada %s.%s não encontrada", spec.Table, spec.Column)
	}
	item.PreviousType = meta.DataType

	switch {
	case isIntegerColumn(meta):
		total, err := countRows(txCtx, spec.Table)
		if err != nil {
			return RuntimeTableReport{}, fmt.Errorf("phpmigration: falha ao contar registros legados em %s: %w", spec.Table, err)
		}
		if _, err := db.Exec(txCtx, fmt.Sprintf("TRUNCATE TABLE %s", spec.Table)); err != nil {
			return RuntimeTableReport{}, fmt.Errorf("phpmigration: falha ao limpar tabela legada %s: %w", spec.Table, err)
		}
		if _, err := db.Exec(txCtx, fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s DROP DEFAULT", spec.Table, spec.Column)); err != nil {
			return RuntimeTableReport{}, fmt.Errorf("phpmigration: falha ao remover default de %s.%s: %w", spec.Table, spec.Column, err)
		}
		if _, err := db.Exec(txCtx, fmt.Sprintf(
			"ALTER TABLE %s ALTER COLUMN %s TYPE timestamp(6) without time zone USING to_timestamp(0)::timestamp(6) without time zone",
			spec.Table, spec.Column,
		)); err != nil {
			return RuntimeTableReport{}, fmt.Errorf("phpmigration: falha ao converter %s.%s para timestamp(6): %w", spec.Table, spec.Column, err)
		}
		if _, err := db.Exec(txCtx, fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET NOT NULL", spec.Table, spec.Column)); err != nil {
			return RuntimeTableReport{}, fmt.Errorf("phpmigration: falha ao aplicar NOT NULL em %s.%s: %w", spec.Table, spec.Column, err)
		}
		item.ConvertedToTimestamp = true
		item.LegacyRowsCleared = total
	case isTimestampColumn(meta):
		if strings.EqualFold(meta.IsNullable, "YES") {
			if _, err := db.Exec(txCtx, fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET NOT NULL", spec.Table, spec.Column)); err != nil {
				return RuntimeTableReport{}, fmt.Errorf("phpmigration: falha ao aplicar NOT NULL em %s.%s: %w", spec.Table, spec.Column, err)
			}
		}
	default:
		return RuntimeTableReport{}, fmt.Errorf("phpmigration: tipo inesperado em %s.%s (%s / %s)", spec.Table, spec.Column, meta.DataType, meta.UDTName)
	}

	for _, idx := range spec.Indexes {
		hasIdx, err := indexExists(txCtx, spec.Table, idx.Name)
		if err != nil {
			return RuntimeTableReport{}, err
		}
		if !hasIdx {
			if _, err := db.Exec(txCtx, fmt.Sprintf(
				"CREATE INDEX IF NOT EXISTS %s ON %s (%s)",
				idx.Name, spec.Table, idx.Column,
			)); err != nil {
				return RuntimeTableReport{}, fmt.Errorf("phpmigration: falha ao criar índice %s em %s: %w", idx.Name, spec.Table, err)
			}
			item.IndexesEnsured = append(item.IndexesEnsured, idx.Name)
		}
	}

	return item, nil
}

func createRuntimeTable(txCtx context.Context, table string) error {
	var statements []string
	switch table {
	case "sessions":
		statements = []string{
			`CREATE TABLE IF NOT EXISTS sessions (
				id varchar(255) PRIMARY KEY,
				user_id bigint NULL,
				ip_address varchar(45) NULL,
				user_agent text NULL,
				payload text NOT NULL,
				last_activity timestamp(6) without time zone NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS sessions_user_id_index ON sessions (user_id)`,
			`CREATE INDEX IF NOT EXISTS sessions_last_activity_index ON sessions (last_activity)`,
		}
	case "cache":
		statements = []string{
			`CREATE TABLE IF NOT EXISTS cache (
				key varchar(255) PRIMARY KEY,
				value text NOT NULL,
				expiration timestamp(6) without time zone NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS cache_expiration_index ON cache (expiration)`,
		}
	case "cache_locks":
		statements = []string{
			`CREATE TABLE IF NOT EXISTS cache_locks (
				key varchar(255) PRIMARY KEY,
				owner varchar(255) NOT NULL,
				expiration timestamp(6) without time zone NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS cache_locks_expiration_index ON cache_locks (expiration)`,
		}
	default:
		return fmt.Errorf("phpmigration: tabela de runtime desconhecida %q", table)
	}

	for _, stmt := range statements {
		if _, err := db.Exec(txCtx, stmt); err != nil {
			return fmt.Errorf("phpmigration: falha ao criar tabela %s: %w", table, err)
		}
	}
	return nil
}

func inspectSchemaAdjustments(ctx context.Context) ([]SchemaAdjustment, error) {
	var adjustments []SchemaAdjustment

	oldMatchCon, err := constraintExists(ctx, "matches", "matches_client_uuid_unique")
	if err != nil {
		return nil, err
	}
	oldMatchIdx, err := indexExists(ctx, "matches", "matches_client_uuid_unique")
	if err != nil {
		return nil, err
	}
	if oldMatchCon || oldMatchIdx {
		adjustments = append(adjustments, SchemaAdjustment{
			Table:  "matches",
			Action: "remover constraint/índice global matches_client_uuid_unique",
		})
	}

	hasScopedMatchUnique, err := constraintExists(ctx, "matches", "matches_user_id_client_uuid_unique")
	if err != nil {
		return nil, err
	}
	if !hasScopedMatchUnique {
		adjustments = append(adjustments, SchemaAdjustment{
			Table:  "matches",
			Action: "criar unique constraint matches_user_id_client_uuid_unique (user_id, client_uuid)",
		})
	}

	hasGoalsIdx, err := indexExists(ctx, "goals", "goals_match_id_index")
	if err != nil {
		return nil, err
	}
	if !hasGoalsIdx {
		adjustments = append(adjustments, SchemaAdjustment{
			Table:  "goals",
			Action: "criar índice goals_match_id_index (match_id)",
		})
	}

	for _, spec := range divergentRenameSpecs {
		exists, err := tableExists(ctx, spec.Table)
		if err != nil {
			return nil, err
		}
		if !exists {
			continue
		}

		newCon, err := constraintExists(ctx, spec.Table, spec.NewName)
		if err != nil {
			return nil, err
		}
		newIdx, err := indexExists(ctx, spec.Table, spec.NewName)
		if err != nil {
			return nil, err
		}
		if newCon || newIdx {
			continue
		}

		oldCon, err := constraintExists(ctx, spec.Table, spec.OldName)
		if err != nil {
			return nil, err
		}
		if oldCon {
			adjustments = append(adjustments, SchemaAdjustment{
				Table:  spec.Table,
				Action: fmt.Sprintf("renomear constraint %s -> %s", spec.OldName, spec.NewName),
			})
			continue
		}

		oldIdx, err := indexExists(ctx, spec.Table, spec.OldName)
		if err != nil {
			return nil, err
		}
		if oldIdx {
			adjustments = append(adjustments, SchemaAdjustment{
				Table:  spec.Table,
				Action: fmt.Sprintf("renomear índice %s -> %s", spec.OldName, spec.NewName),
			})
		}
	}

	return adjustments, nil
}

func applySchemaAdjustments(txCtx context.Context) ([]SchemaAdjustment, error) {
	var adjustments []SchemaAdjustment

	oldMatchCon, err := constraintExists(txCtx, "matches", "matches_client_uuid_unique")
	if err != nil {
		return nil, err
	}
	oldMatchIdx, err := indexExists(txCtx, "matches", "matches_client_uuid_unique")
	if err != nil {
		return nil, err
	}
	if oldMatchCon || oldMatchIdx {
		if _, err := db.Exec(txCtx, "ALTER TABLE matches DROP CONSTRAINT IF EXISTS matches_client_uuid_unique"); err != nil {
			return nil, fmt.Errorf("phpmigration: falha ao remover constraint matches_client_uuid_unique: %w", err)
		}
		if _, err := db.Exec(txCtx, "DROP INDEX IF EXISTS matches_client_uuid_unique"); err != nil {
			return nil, fmt.Errorf("phpmigration: falha ao remover índice matches_client_uuid_unique: %w", err)
		}
		adjustments = append(adjustments, SchemaAdjustment{
			Table:  "matches",
			Action: "removida constraint/índice global matches_client_uuid_unique",
		})
	}

	hasScopedMatchUnique, err := constraintExists(txCtx, "matches", "matches_user_id_client_uuid_unique")
	if err != nil {
		return nil, err
	}
	if !hasScopedMatchUnique {
		hasScopedIdx, err := indexExists(txCtx, "matches", "matches_user_id_client_uuid_unique")
		if err != nil {
			return nil, err
		}
		if hasScopedIdx {
			if _, err := db.Exec(txCtx, "ALTER TABLE matches ADD CONSTRAINT matches_user_id_client_uuid_unique UNIQUE USING INDEX matches_user_id_client_uuid_unique"); err != nil {
				return nil, fmt.Errorf("phpmigration: falha ao promover índice matches_user_id_client_uuid_unique: %w", err)
			}
		} else {
			if _, err := db.Exec(txCtx, "ALTER TABLE matches ADD CONSTRAINT matches_user_id_client_uuid_unique UNIQUE (user_id, client_uuid)"); err != nil {
				return nil, fmt.Errorf("phpmigration: falha ao criar constraint matches_user_id_client_uuid_unique: %w", err)
			}
		}
		adjustments = append(adjustments, SchemaAdjustment{
			Table:  "matches",
			Action: "criada unique constraint matches_user_id_client_uuid_unique (user_id, client_uuid)",
		})
	}

	hasGoalsIdx, err := indexExists(txCtx, "goals", "goals_match_id_index")
	if err != nil {
		return nil, err
	}
	if !hasGoalsIdx {
		if _, err := db.Exec(txCtx, "CREATE INDEX IF NOT EXISTS goals_match_id_index ON goals (match_id)"); err != nil {
			return nil, fmt.Errorf("phpmigration: falha ao criar índice goals_match_id_index: %w", err)
		}
		adjustments = append(adjustments, SchemaAdjustment{
			Table:  "goals",
			Action: "criado índice goals_match_id_index (match_id)",
		})
	}

	for _, spec := range divergentRenameSpecs {
		exists, err := tableExists(txCtx, spec.Table)
		if err != nil {
			return nil, err
		}
		if !exists {
			continue
		}

		newCon, err := constraintExists(txCtx, spec.Table, spec.NewName)
		if err != nil {
			return nil, err
		}
		newIdx, err := indexExists(txCtx, spec.Table, spec.NewName)
		if err != nil {
			return nil, err
		}
		if newCon || newIdx {
			continue
		}

		oldCon, err := constraintExists(txCtx, spec.Table, spec.OldName)
		if err != nil {
			return nil, err
		}
		if oldCon {
			if _, err := db.Exec(txCtx, fmt.Sprintf(
				"ALTER TABLE %s RENAME CONSTRAINT %s TO %s",
				spec.Table, spec.OldName, spec.NewName,
			)); err != nil {
				return nil, fmt.Errorf("phpmigration: falha ao renomear constraint %s em %s: %w", spec.OldName, spec.Table, err)
			}
			adjustments = append(adjustments, SchemaAdjustment{
				Table:  spec.Table,
				Action: fmt.Sprintf("renomeada constraint %s -> %s", spec.OldName, spec.NewName),
			})
			continue
		}

		oldIdx, err := indexExists(txCtx, spec.Table, spec.OldName)
		if err != nil {
			return nil, err
		}
		if oldIdx {
			if _, err := db.Exec(txCtx, fmt.Sprintf(
				"ALTER INDEX %s RENAME TO %s",
				spec.OldName, spec.NewName,
			)); err != nil {
				return nil, fmt.Errorf("phpmigration: falha ao renomear índice %s em %s: %w", spec.OldName, spec.Table, err)
			}
			adjustments = append(adjustments, SchemaAdjustment{
				Table:  spec.Table,
				Action: fmt.Sprintf("renomeado índice %s -> %s", spec.OldName, spec.NewName),
			})
		}
	}

	return adjustments, nil
}

func inspectPendingGoMigrations(ctx context.Context) ([]string, int, error) {
	recorded, err := db.Select[string](ctx, "SELECT migration FROM migrations")
	if err != nil {
		return nil, 0, fmt.Errorf("phpmigration: falha ao ler tabela migrations: %w", err)
	}
	existing := make(map[string]bool, len(recorded))
	for _, name := range recorded {
		existing[name] = true
	}

	goNames := make([]string, len(migrations.All))
	for i, m := range migrations.All {
		goNames[i] = m.Name
	}
	slices.Sort(goNames)

	var missing []string
	for _, name := range goNames {
		if !existing[name] {
			missing = append(missing, name)
		}
	}
	if len(missing) == 0 {
		return nil, 0, nil
	}

	nextBatch, err := db.SelectOne[int](ctx, "SELECT COALESCE(MAX(batch), 0) + 1 FROM migrations")
	if err != nil {
		return nil, 0, fmt.Errorf("phpmigration: falha ao calcular próximo batch de migrations: %w", err)
	}

	return missing, nextBatch, nil
}

func alignMigrationsTable(txCtx context.Context) ([]string, int, error) {
	missing, nextBatch, err := inspectPendingGoMigrations(txCtx)
	if err != nil || len(missing) == 0 {
		return missing, nextBatch, err
	}

	for _, name := range missing {
		if _, err := db.Exec(txCtx, "INSERT INTO migrations (migration, batch) VALUES (?, ?)", name, nextBatch); err != nil {
			return nil, 0, fmt.Errorf("phpmigration: falha ao registrar migration %s: %w", name, err)
		}
	}

	return missing, nextBatch, nil
}

type columnMeta struct {
	DataType   string
	UDTName    string
	IsNullable string
}

func tableExists(ctx context.Context, table string) (bool, error) {
	return db.SelectOne[bool](
		ctx,
		"SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = ?)",
		table,
	)
}

func columnInfo(ctx context.Context, table, column string) (columnMeta, bool, error) {
	rows, err := db.Select[columnMeta](
		ctx,
		"SELECT data_type, udt_name, is_nullable FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?",
		table,
		column,
	)
	if err != nil {
		return columnMeta{}, false, fmt.Errorf("phpmigration: falha ao inspecionar coluna %s.%s: %w", table, column, err)
	}
	if len(rows) == 0 {
		return columnMeta{}, false, nil
	}
	return rows[0], true, nil
}

func constraintExists(ctx context.Context, table, name string) (bool, error) {
	return db.SelectOne[bool](
		ctx,
		`SELECT EXISTS (
			SELECT 1
			FROM pg_constraint con
			JOIN pg_class rel ON rel.oid = con.conrelid
			JOIN pg_namespace nsp ON nsp.oid = rel.relnamespace
			WHERE nsp.nspname = current_schema()
			  AND rel.relname = ?
			  AND con.conname = ?
		)`,
		table,
		name,
	)
}

func indexExists(ctx context.Context, table, name string) (bool, error) {
	return db.SelectOne[bool](
		ctx,
		`SELECT EXISTS (
			SELECT 1
			FROM pg_class idx
			JOIN pg_index ix ON ix.indexrelid = idx.oid
			JOIN pg_class rel ON rel.oid = ix.indrelid
			JOIN pg_namespace nsp ON nsp.oid = rel.relnamespace
			WHERE nsp.nspname = current_schema()
			  AND rel.relname = ?
			  AND idx.relname = ?
		)`,
		table,
		name,
	)
}

func countRows(ctx context.Context, table string) (int64, error) {
	return db.SelectOne[int64](ctx, fmt.Sprintf("SELECT COUNT(*) FROM %s", table))
}

func isIntegerColumn(meta columnMeta) bool {
	switch strings.ToLower(meta.UDTName) {
	case "int2", "int4", "int8":
		return true
	}
	switch strings.ToLower(meta.DataType) {
	case "smallint", "integer", "bigint":
		return true
	}
	return false
}

func isTimestampColumn(meta columnMeta) bool {
	switch strings.ToLower(meta.UDTName) {
	case "timestamp", "timestamptz":
		return true
	}
	switch strings.ToLower(meta.DataType) {
	case "timestamp without time zone", "timestamp with time zone":
		return true
	}
	return false
}
