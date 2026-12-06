# Fase 2 — Mapa de Testes (Schema, Models, Isolamento, Seeder)

Referência de especificação: `origin/main` (`31ae9f0`) em `/home/andre/Documents/laravel/hockey-times`.
Por padrão, todos os testes rodam em `sqlite::memory:` via `laraveltest.RefreshDatabase` (`tests.New(t)`), sem tocar `storage/database.sqlite`. A suíte completa também foi validada contra um cluster PostgreSQL temporário descartável (`DATABASE_URL=postgres://...`), posteriormente encerrado e removido.

## Cobertura por Model e Tabela

| Model Go | Tabela | Teste de Isolamento (`tests/feature/model_tenant_isolation_test.go`) | Teste de Schema / Uniques / FKs (`tests/feature/schema_and_migrations_test.go`) | Origem PHP (`origin/main`) |
|---|---|---|---|---|
| `models.User` | `users` | N/A (tabela raiz de tenant; sem `user_id`) | `TestMigrationsCreateExpectedSchemaAndExcludeRemovedTables` (sem `two_factor_*`), `TestSchemaEnforcesForeignKeyCascadesAndSetNull` (cascade global) | `0001_01_01_000000_create_users_table`, `2026_11_05_231500_add_team_profile_to_users_table` |
| `models.Player` | `players` | `TestTenantIsolation_Player` | `TestMigrationsCreateExpectedSchemaAndExcludeRemovedTables`, `TestSchemaEnforcesDomainUniqueConstraints`, `TestSchemaEnforcesForeignKeyCascadesAndSetNull`, `TestEncryptedPublicTokenRoundTrip` | `create_players_table`, `add_offline_sync_columns`, `add_performance_indexes`, `add_archived_at_to_players_table`, `add_public_link_to_players_table` |
| `models.HockeyMatch` | `matches` | `TestTenantIsolation_HockeyMatch` | `TestMigrationsCreateExpectedSchemaAndExcludeRemovedTables`, `TestSchemaEnforcesDomainUniqueConstraints`, `TestSchemaEnforcesForeignKeyCascadesAndSetNull` | `create_matches_table`, `add_offline_sync_columns`, `add_performance_indexes`, `add_public_link_to_matches_table` |
| `models.Goal` | `goals` | `TestTenantIsolation_Goal` (+ `fk_cross_tenant` para `match_id`, `scorer_id`, `assist_id`) | `TestMigrationsCreateExpectedSchemaAndExcludeRemovedTables` (inclui `goals_match_id_index`), `TestSchemaEnforcesForeignKeyCascadesAndSetNull` | `create_goals_table` |
| `models.MatchPlayer` | `match_players` | `TestTenantIsolation_MatchPlayer` (+ `fk_cross_tenant` para `match_id`, `player_id`) | `TestMigrationsCreateExpectedSchemaAndExcludeRemovedTables`, `TestSchemaEnforcesDomainUniqueConstraints`, `TestSchemaEnforcesForeignKeyCascadesAndSetNull`, `TestPlayerZeroStructStoresPresentFalseWhileNewPlayerStoresTrue` | `create_match_players_table` |
| `models.Championship` | `championships` | `TestTenantIsolation_Championship` | `TestChampionshipSchemaIsolatesAllSixModelsByTenant`, `TestChampionshipRulesRoundTripPreservesAllFieldsAndEnums`, `TestSchemaEnforcesDomainUniqueConstraints`, `TestSchemaEnforcesForeignKeyCascadesAndSetNull` | `create_championships_table`, `add_public_link_to_championships_table`, `ChampionshipSchemaAndTenancyTest` |
| `models.ChampionshipTeam` | `championship_teams` | `TestTenantIsolation_ChampionshipTeam` (+ `fk_cross_tenant` para `championship_id`) | `TestChampionshipSchemaIsolatesAllSixModelsByTenant`, `TestChampionshipTeamNameUniquePerChampionship`, `TestChampionshipTeamGroupDrawOrderUniquePerGroup`, `TestSchemaEnforcesForeignKeyCascadesAndSetNull` | `create_championship_teams_table`, `ChampionshipSchemaAndTenancyTest` |
| `models.ChampionshipPlayer` | `championship_players` | `TestTenantIsolation_ChampionshipPlayer` (+ `fk_cross_tenant` para `championship_id`, `championship_team_id`) | `TestChampionshipSchemaIsolatesAllSixModelsByTenant`, `TestChampionshipPlayerJerseyNumberUniquePerTeam`, `TestSchemaEnforcesForeignKeyCascadesAndSetNull` | `create_championship_players_table`, `ChampionshipSchemaAndTenancyTest` |
| `models.ChampionshipGame` | `championship_games` | `TestTenantIsolation_ChampionshipGame` (+ `fk_cross_tenant` para `championship_id`, `home_team_id`, `away_team_id`, `winner_team_id`) | `TestChampionshipSchemaIsolatesAllSixModelsByTenant`, `TestChampionshipGameSlotKeyAndFixtureUniques`, `TestSchemaEnforcesForeignKeyCascadesAndSetNull` | `create_championship_games_table`, `ChampionshipSchemaAndTenancyTest` |
| `models.ChampionshipGameEvent` | `championship_game_events` | `TestTenantIsolation_ChampionshipGameEvent` (+ `soft_delete_isolation`, `fk_cross_tenant` 6 FKs) | `TestChampionshipSchemaIsolatesAllSixModelsByTenant`, `TestChampionshipGameEventsSoftDeletePreservesAuditHistory`, `TestSchemaEnforcesDomainUniqueConstraints`, `TestSchemaEnforcesForeignKeyCascadesAndSetNull` | `create_championship_game_events_table`, `add_client_uuid_to_championship_game_events_table`, `ChampionshipSchemaAndTenancyTest` |
| `models.ChampionshipAuditLog` | `championship_audit_logs` | `TestTenantIsolation_ChampionshipAuditLog` (+ `fk_cross_tenant`, `actor_user_id_forced_and_immutable`) | `TestChampionshipSchemaIsolatesAllSixModelsByTenant`, `TestSchemaEnforcesForeignKeyCascadesAndSetNull` | `create_championship_audit_logs_table`, `ChampionshipSchemaAndTenancyTest` |
| `models.PlayerRelink` | `player_relinks` | N/A (tabela de log sem `user_id`, listada em `nonTenantTables`) | `TestMigrationsCreateExpectedSchemaAndExcludeRemovedTables`, `TestSchemaEnforcesDomainUniqueConstraints` | `relink_orphan_player_stats` / `OrphanStatsRelinker::ensureLogTable()` |

Meta-testes de cobertura:
- `TestAllTenantOwnedTablesHaveIsolationTests` (`tests/feature/model_tenant_isolation_test.go`): exige que toda tabela sem `user_id` esteja em `nonTenantTables` com motivo explícito, valida via `go/parser` que cada `isolationTestRef` existe, chama `runTenantIsolationSuite` e não contém `t.Skip`/`t.SkipNow`/`t.Skipf`, e verifica `UpdatableColumns()` contra colunas protegidas (`id`, `created_at`, `user_id`, `updated_at`, `deleted_at`, `public_token_*`, `actor_user_id`).
- `TestAllTenantOwnedTablesHaveTenantRefs` (`tests/feature/model_tenant_isolation_test.go`): introspeciona colunas `*_id` e FKs reais no schema e exige entrada correspondente em `TenantRefs()` ou `tenantRefExceptions` justificado (`championship_audit_logs.actor_user_id`).

### Provas em cópia temporária (`/tmp`)
- **4(a) Tabela fantasma sem `user_id` (`ghost_logs`):** falhou com `table "ghost_logs" has no user_id column and is missing from nonTenantTables with a justification`.
- **4(b) `isolationTestRef` inexistente (`TestTenantIsolation_Inexistente`):** falhou com `isolationTestRef "TestTenantIsolation_Inexistente" does not exist in tests/feature/*_test.go`.
- **4(c) `t.Skip` em `TestTenantIsolation_Player`:** falhou com `isolation test "TestTenantIsolation_Player" must not call Skip`.
- **Mutação 1 (`applySoftDeleteScope` neutralizado):** `TestTenantIsolation_ChampionshipGameEvent/soft_delete_isolation` falhou retornando eventos deletados em `tenancy.Query`.
- **Mutação 2 (`verifyTenantRef` neutralizado):** `TestTenantIsolation_Goal/fk_cross_tenant` falhou aceitando FKs cross-tenant (`err=<nil>, want ErrCrossTenantReference`).

## Testes PHP Portados vs Pulados

### Portados (`ChampionshipSchemaAndTenancyTest` — 7/7)
| Caso PHP (`ChampionshipSchemaAndTenancyTest.php`) | Teste Go Equivalente (`tests/feature/schema_and_migrations_test.go`) |
|---|---|
| `isola todos os 6 modelos de campeonato por conta via BelongsToTeam` | `TestChampionshipSchemaIsolatesAllSixModelsByTenant` |
| `impede nomes de time duplicados no mesmo campeonato mas permite em campeonatos distintos` | `TestChampionshipTeamNameUniquePerChampionship` |
| `impede ordem de sorteio duplicada no mesmo grupo do campeonato` | `TestChampionshipTeamGroupDrawOrderUniquePerGroup` |
| `impede número de camisa duplicado no mesmo time inscrito mas permite em times diferentes e na pelada` | `TestChampionshipPlayerJerseyNumberUniquePerTeam` |
| `impede slot_key duplicado e confronto de grupo duplicado no mesmo campeonato` | `TestChampionshipGameSlotKeyAndFixtureUniques` |
| `faz round-trip completo do ChampionshipRulesCast preservando todos os campos e enums` | `TestChampionshipRulesRoundTripPreservesAllFieldsAndEnums` |
| `eventos de jogo usam soft delete mantendo histórico para auditoria` | `TestChampionshipGameEventsSoftDeletePreservesAuditHistory` |

### Testes Adicionais Go da Fase 2
| Arquivo :: Função | Cobertura |
|---|---|
| `models/models_test.go :: TestEnumsValidationAndLabels` | Validação `IsValid()`, `Label()` e `IsKnockout()` dos 8 enums |
| `models/models_test.go :: TestChampionshipRulesDefaultsAndJSONRoundTrip` | Defaults, `TotalQualifiers()`, normalização de JSON parcial/vazio e round-trip completo |
| `models/models_test.go :: TestMatchSettingsRosterAndSnapshotsJSON` | `MatchSettings` (inclui `sounds: []` legado), `MatchRoster` (`level` numérico ou string), `ManualTieResolutions` e `AuditSnapshot` |
| `models/models_test.go :: TestPublicTokenFieldsAreHiddenFromJSON` | Garante `json:"-"` em `public_token_hash`, `public_token_enc` e `public_enabled_at` |
| `tests/feature/tenant_isolation_test.go :: TestTenancyUpdateAllowlist` | Allowlist em `tenancy.Update`: coluna válida, descarte silencioso de `user_id`, rejeição de `id`/`created_at`/`updated_at`/desconhecida e defesa em profundidade |
| `tests/feature/tenant_isolation_test.go :: TestTenancyRejectsForeignKeyToSoftDeletedRecord` | Garante rejeição (`ErrCrossTenantReference`) ao referenciar evento soft-deleted em `Create` e `Update` |
| `tests/feature/model_tenant_isolation_test.go :: TestPublicLinkColumnsRejectedByTenancyUpdate` | Garante `ErrColumnNotAllowed` para `public_token_hash`, `public_token_enc` e `public_enabled_at` em `Player`, `HockeyMatch` e `Championship` |
| `tests/feature/seeder_test.go :: TestDemoSeederIsIdempotentAndDoesNotRunByDefault` | Seeder `demo`: não roda automaticamente em testes, cria time demo + 12 jogadores, idempotente em 2 execuções |
| `tests/feature/seeder_test.go :: TestDemoSeederBlockedInProductionWithoutAllowFlag` | Bloqueio em `APP_ENV=production` sem `DEMO_SEED_ALLOW=true` (zero registros criados) |
| `tests/feature/seeder_test.go :: TestDemoSeederAllowedInProductionWithFlagAndDoesNotPrintPassword` | Permite com `DEMO_SEED_ALLOW=true` em `production` e não imprime senha |
| `tests/feature/seeder_test.go :: TestDemoSeederRandomPasswordVariesAndPrintsOnlyInLocal` | Senha aleatória varia entre execuções (hashes distintos) e só é impressa em `APP_ENV=local` |
| `tests/feature/schema_and_migrations_test.go :: TestPlayerZeroStructStoresPresentFalseWhileNewPlayerStoresTrue` | Comprova `Player{}`/`MatchPlayer{}` zero gravando `present=false` vs `NewPlayer`/`NewMatchPlayer` gravando `present=true` |
| `tests/tests_test.go :: TestResolveDatabaseURL` | Guard de `tests.DatabaseURL()`: só aceita Postgres em `127.0.0.1`, `localhost` ou socket Unix; demais casos caem em `sqlite::memory:` |
| `tests/feature/schema_and_migrations_test.go :: TestMigrationsCreateExpectedSchemaAndExcludeRemovedTables` | Presença das 15 tabelas, ausência de `jobs`/`failed_jobs`/`job_batches`/`passkeys`/`password_reset_tokens`/`two_factor_*`/`public_token`, índices `<= 63` chars |
| `tests/feature/schema_and_migrations_test.go :: TestSchemaEnforcesDomainUniqueConstraints` | Uniques de `players`, `matches`, `match_players`, `championship_game_events`, `public_token_hash`, `player_relinks` |
| `tests/feature/schema_and_migrations_test.go :: TestSchemaEnforcesForeignKeyCascadesAndSetNull` | `CascadeOnDelete`, `NullOnDelete` e `ForeignKeyViolation` com FKs ativas |
| `tests/feature/schema_and_migrations_test.go :: TestEncryptedPublicTokenRoundTrip` | Cifragem/decifragem de `public_token_enc` via `crypt.Encrypted[string]` |

### Pulados nesta Fase (planejados para fases seguintes)
| Arquivo PHP | Motivo |
|---|---|
| `tests/Feature/TenantIsolationTest.php` (rotas `/jogadores`, `/partidas`) | Fases 3 e 5: Fase 2 não inclui handlers nem rotas de domínio; isolamento equivalente foi coberto por `TestTenantIsolation_Player` e `TestTenantIsolation_HockeyMatch` via `app/tenancy`. |
| Lógica de `MatchPlayersBackfill` e `OrphanStatsRelinker::run()` | Fases 5, 6 e 13: Fase 2 entrega apenas o schema final (`match_players` e `player_relinks`); o app Go não importa dados na migration. |
