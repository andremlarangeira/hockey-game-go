package commands

import (
	"context"
	"flag"
	"fmt"
	"strconv"
	"strings"

	"go.laravel.com/console"

	"app/database/phpmigration"
)

// MigrateFromPHP migrates a PostgreSQL database from PHP Laravel to Laravel for Go.
type MigrateFromPHP struct {
	dryRun bool
}

func (*MigrateFromPHP) Name() string {
	return "migrate:from-php"
}

func (*MigrateFromPHP) Description() string {
	return "Migra o banco PostgreSQL do schema PHP Laravel para o schema Laravel Go"
}

func (cmd *MigrateFromPHP) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.dryRun, "dry-run", false, "Inspeciona e exibe as alterações planejadas sem modificar o banco")
}

func (cmd *MigrateFromPHP) Run(ctx context.Context, c *console.Console) error {
	if cmd.dryRun {
		c.Info("Executando em modo --dry-run (nenhuma alteração será gravada no banco)...")
	} else {
		c.Info("Iniciando migração de banco PHP Laravel -> Laravel Go (transação PostgreSQL)...")
	}

	report, err := phpmigration.Run(ctx, phpmigration.Options{DryRun: cmd.dryRun})
	if err != nil {
		return err
	}

	renderPHPMigrationReport(c, report)

	if report.DryRun {
		if report.HasPendingChanges() {
			c.Info("Dry-run concluído: alterações pendentes identificadas acima. Nenhuma modificação foi aplicada.")
		} else {
			c.Success("Dry-run concluído: banco já está totalmente alinhado com o schema Go.")
		}
		return nil
	}

	if report.HasPendingChanges() {
		c.Success("Migração PHP -> Go concluída com sucesso.")
	} else {
		c.Success("Banco já estava alinhado com o schema Go (nenhuma alteração necessária).")
	}

	return nil
}

func renderPHPMigrationReport(c *console.Console, report phpmigration.Report) {
	c.Line("Registros preservados:")
	countRows := make([][]string, 0, len(report.PreservedCounts))
	for _, tc := range report.PreservedCounts {
		countRows = append(countRows, []string{tc.Table, strconv.FormatInt(tc.Count, 10)})
	}
	c.Table([]string{"Tabela", "Registros"}, countRows)

	c.NewLine()
	if report.DryRun {
		c.Line("Links públicos (planejado):")
	} else {
		c.Line("Links públicos (aplicado):")
	}
	linkRows := make([][]string, 0, len(report.PublicLinks))
	for _, pl := range report.PublicLinks {
		actions := describePublicLinkActions(pl, report.DryRun)
		linkRows = append(linkRows, []string{
			pl.Table,
			strconv.FormatInt(pl.TokensConverted, 10),
			actions,
		})
	}
	c.Table([]string{"Tabela", "Tokens", "Ações de schema"}, linkRows)

	c.NewLine()
	if report.DryRun {
		c.Line("Sessões e cache (planejado):")
	} else {
		c.Line("Sessões e cache (aplicado):")
	}
	runtimeRows := make([][]string, 0, len(report.RuntimeTables))
	for _, rt := range report.RuntimeTables {
		runtimeRows = append(runtimeRows, []string{
			rt.Table + "." + rt.Column,
			rt.PreviousType,
			describeRuntimeAction(rt, report.DryRun),
		})
	}
	c.Table([]string{"Coluna", "Tipo anterior", "Ação"}, runtimeRows)

	c.NewLine()
	if report.DryRun {
		c.Line("Ajustes de índices e constraints (planejado):")
	} else {
		c.Line("Ajustes de índices e constraints (aplicado):")
	}
	if len(report.SchemaAdjustments) == 0 {
		c.Line("  Nenhum ajuste pendente.")
	} else {
		adjRows := make([][]string, 0, len(report.SchemaAdjustments))
		for _, adj := range report.SchemaAdjustments {
			adjRows = append(adjRows, []string{adj.Table, adj.Action})
		}
		c.Table([]string{"Tabela", "Ajuste"}, adjRows)
	}

	c.NewLine()
	if len(report.MigrationsRegistered) == 0 {
		c.Linef("Migrations Go: todas as %d migrations já estão registradas.", report.TotalGoMigrations)
	} else if report.DryRun {
		c.Linef("Migrations Go: %d de %d seriam registradas no batch %d.", len(report.MigrationsRegistered), report.TotalGoMigrations, report.MigrationBatch)
	} else {
		c.Linef("Migrations Go: %d de %d registradas no batch %d.", len(report.MigrationsRegistered), report.TotalGoMigrations, report.MigrationBatch)
	}
}

func describePublicLinkActions(pl phpmigration.PublicLinkTableReport, dryRun bool) string {
	var parts []string
	if len(pl.ColumnsAdded) > 0 {
		verb := "adicionadas"
		if dryRun {
			verb = "adicionar"
		}
		parts = append(parts, fmt.Sprintf("%s colunas (%s)", verb, strings.Join(pl.ColumnsAdded, ", ")))
	}
	if pl.UniqueAdded {
		verb := "criada"
		if dryRun {
			verb = "criar"
		}
		parts = append(parts, fmt.Sprintf("%s unique %s_public_token_hash_unique", verb, pl.Table))
	}
	if pl.LegacyConstraintDropped {
		verb := "removida"
		if dryRun {
			verb = "remover"
		}
		parts = append(parts, fmt.Sprintf("%s constraint legada %s_public_token_unique", verb, pl.Table))
	}
	if pl.LegacyColumnDropped {
		verb := "removida"
		if dryRun {
			verb = "remover"
		}
		parts = append(parts, fmt.Sprintf("%s coluna legada public_token", verb))
	}
	if len(parts) == 0 {
		return "já alinhado"
	}
	return strings.Join(parts, "; ")
}

func describeRuntimeAction(rt phpmigration.RuntimeTableReport, dryRun bool) string {
	var parts []string
	switch {
	case rt.Created:
		if dryRun {
			parts = append(parts, "criar tabela no formato Go")
		} else {
			parts = append(parts, "tabela criada no formato Go")
		}
	case rt.ConvertedToTimestamp:
		if dryRun {
			parts = append(parts, fmt.Sprintf("limpar %d registro(s) legado(s) e converter para timestamp(6) NOT NULL", rt.LegacyRowsCleared))
		} else {
			parts = append(parts, fmt.Sprintf("%d registro(s) legado(s) limpo(s) e coluna convertida para timestamp(6) NOT NULL", rt.LegacyRowsCleared))
		}
	default:
		parts = append(parts, "já em timestamp (dados preservados)")
	}

	if len(rt.IndexesEnsured) > 0 {
		verb := "índices garantidos"
		if dryRun {
			verb = "criar índices"
		}
		parts = append(parts, fmt.Sprintf("%s (%s)", verb, strings.Join(rt.IndexesEnsured, ", ")))
	}
	return strings.Join(parts, "; ")
}
