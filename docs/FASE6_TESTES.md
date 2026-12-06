# Fase 6 — Mapa de Testes, Relinker, Backfill Legado e Itens da Revisão da Fase 5

## 1. Cobertura de Testes Portados (PHP `31ae9f0` → Go)

### `tests/Feature/StatsTest.php` (restante da Fase 6) → `tests/feature/relinker_and_backfill_test.go` + `player_stats_test.go`

- **Escopo portado nesta fase:** 4/4 casos não-públicos restantes de `StatsTest.php` (`10/10` casos não-públicos de `StatsTest.php` cobertos no total entre as Fases 3, 5 e 6).

| Teste PHP (`StatsTest.php`) | Teste Go equivalente | Observações / Cobertura |
|---|---|---|
| `perfil do jogador é isolado por conta` | `TestPlayerStatsPageIsIsolatedByTenant` (`tests/feature/player_stats_test.go`, Fase 3) | Outro usuário recebe `404`; dono recebe `200`. |
| `backfill de match_players popula partidas legadas com jogador ativo, arquivado e removido e é idempotente ao rodar duas vezes` | `TestMatchPlayersBackfillPopulatesLegacyMatchesAndIsIdempotent` (`tests/feature/relinker_and_backfill_test.go`) | + teste de `present: false` e fallback `"Jogador removido"` para nome vazio; chunk `1`. |
| `relinker religa gols, assistências e participações órfãs de jogador excluído fisicamente e recriado com variação de acento e caixa, sincronizando cartão, histórico, evolução, ranking e presença` | `TestOrphanStatsRelinkerRelinksDeletedAndRecreatedPlayerAcrossAllViews` (`tests/feature/relinker_and_backfill_test.go`) | Verifica estado pré-relink (`1` jogo, `16,7%`), relink completo (`12` vínculos), `/estatisticas/jogadores/{id}`, `/estatisticas` e `/estatisticas?aba=presenca`. |
| `relinker não religa nomes ambíguos, respeita índice único em match_players, isola usuários diferentes, é idempotente e reverte no down apenas o que religou` | `TestOrphanStatsRelinkerSkipsAmbiguousRespectsUniqueIsolatesTenantsAndRollsBackOnlyRelinked` (`tests/feature/relinker_and_backfill_test.go`) | Exercita chunk `1`, nomes ambíguos (ativo + arquivado), jogador único arquivado, colisão de unique `(match_id, player_id)`, 3 tenants, idempotência, `RollbackOrphanPlayerStatsRelink` e re-execução. |

### Testes de `StatsTest.php` Pulados Explicitamente (Fases 7/8 — Fora do Escopo da Fase 6)

Os **5** testes de link público do cartão do jogador e imagens OG em `StatsTest.php` permanecem postergados para as Fases 7/8 (`public/players/Show` e `shareimage`):
1. `dono ativa, reutiliza, regenera e desativa o link público do cartão do jogador via redirect e via fetch JSON`
2. `isolamento do link público do jogador: visitante redireciona para login e outro usuário recebe 404`
3. `página pública do cartão do jogador renderiza componente certo, números corretos e payload sem dados privados`
4. `página pública do jogador inclui Open Graph escapado, imagem PNG 200 para ativo, 404 para desativado e funciona para arquivado com selo`
5. `migration de link público de jogadores é reversível e não destrutiva`

---

## 2. Testes Novos de Segurança, Paridade e Revisão da Fase 5

| Área | Teste Go | O que garante |
|---|---|---|
| Isolamento de agregados (`tenancy/player_stats.go`) | `TestCrossTenantAggregate_PlayerStats` (`tests/feature/tenancy_aggregates_isolation_test.go`) | Compara snapshot completo (7 funções exportadas + 7 rotas Inertia) do tenant A antes e depois de semear B com anos/meses distintos e órfãos colidentes; `CountGoalsByMatchID` com IDs de B retorna vazio; guest retorna `auth.ErrUnauthenticated`. |
| Isolamento de manutenção (`tenancy/maintenance.go` + `services/maintenance`) | `TestCrossTenantAggregate_RelinkerAndBackfill` (`tests/feature/relinker_and_backfill_test.go`) | Verifica que `BackfillMatchPlayersForCurrentUser`, `RelinkOrphanPlayerStatsForCurrentUser` e `RollbackOrphanPlayerStatsRelinkForCurrentUser` não afetam outro tenant, e que `InsertPlayerRelinks` / `ReadPlayerRelinksForCurrentUser` / `DeletePlayerRelinksForCurrentUser` / `InsertMatchPlayersOrIgnore` bloqueiam referências cross-tenant e guests. *(Nota da revisão da Fase 6: na Fase 6 o marcador `// tenancy:public` aceito pelo lint não era restrito a `services/maintenance`; na Fase 7 foi totalmente eliminado e substituído por `tenancy.ForEachTenant`.)* |
| Meta-teste AST de agregados | `TestAllTenancyAggregatesHaveCrossTenantTests` (`tests/feature/tenancy_aggregates_isolation_test.go`) | Usa `go/parser` sobre `tenancy/*.go` e falha se qualquer função exportada fora de `tenancyCorePrimitives` não tiver teste `TestCrossTenantAggregate_*` sem `t.Skip` chamando-a. |
| Limites de `POST /partidas` | `TestMatchStoreTimelineLimitAndFieldsLimit` (`tests/feature/matches_test.go`) | `2000` eventos na `timeline` com `details` (`1` chave, `7` campos/evento) + `500` gols + `2×100` jogadores (`20737 < 22000`) → `201`; `2001` eventos → `422` pt-BR (`MaxItems(2000)`); `3200` eventos com `details` (`> Fields: 22000`) → `413 Request Entity Too Large`. |
| Paridade `NormalizeName` (61 nomes) | `TestNormalizeNameParity61Names` (`support/playernames/playernames_test.go`) | `52/52` nomes latinos (pt/es/fr, turco `ı`/`İ`, alemão `ß`/`ẞ`, nórdicos, polonês, tcheco, croata, vietnamita, holandês `Ĳ`/`ĳ`, ligaduras, ordinais) idênticos ao `Str::ascii`; `9/9` não-latinos/emoji mantidos em minúsculas sem colapsar para `""`. |
| Seeder demo | `TestDemoSeederDoesNotPrintPasswordFromEnvInLocal` (`tests/feature/seeder_test.go`) | Em `APP_ENV=local` com `DEMO_SEED_PASSWORD` definido, nenhuma senha é impressa. |
| Ordenação determinística | `TestStatsAndMatchesDeterministicOrderingWithTies` (`tests/feature/stats_index_test.go`) | Empates em `/estatisticas`, `?aba=presenca` (`players` e `missing`), grafias múltiplas de órfãos (menor lexicográfica trimmed) e `/partidas` (empate por `id desc`) idênticos em SQLite e PostgreSQL. |
| E2E Bipes (`smoke.mjs`) | `tests/Browser/smoke.mjs` (`scripts/e2e.sh`) | Espera `[data-test="contagem-gol"]` sair do DOM e asserta `beepsDelta === 5` (880 Hz). |

---

## 3. Lacuna Documentada (`go.laravel.com v0.2.0` Migrations Forward-Only)

- As migrations `2026_12_06_000002_backfill_match_players_from_matches_roster` e `2026_12_06_000003_relink_orphan_player_stats` executam as rotinas de manutenção apenas no sentido progressivo (`Run`), pois `db.Migration` na `v0.2.0` é exclusivamente forward-only (não há `Down` nem comando `migrate:rollback` no CLI). Em banco novo, ambas são no-op. A reversão seletiva equivalente ao `down()` do PHP é mantida e testada em `maintenance.RollbackOrphanPlayerStatsRelink`.
