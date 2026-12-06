# Fase 7 — Mapa de Testes, Links Públicos e Itens da Revisão da Fase 6

## 1. Cobertura de Testes Portados (PHP `31ae9f0` → Go)

### `tests/Feature/MatchTest.php` (casos públicos) → `tests/feature/public_links_test.go`

- **Escopo portado nesta fase:** **4/4** casos públicos de `MatchTest.php` (`26/26` casos totais de `MatchTest.php` cobertos entre as Fases 5, 6 e 7, restando apenas as asserções de imagem PNG `/imagem.png` para a Fase 8).

| Teste PHP (`MatchTest.php`) | Teste Go equivalente | Observações / Cobertura |
|---|---|---|
| `dono ativa, reutiliza, regenera e desativa o link público da partida` | `TestMatchPublicLinkLifecycleRedirectAndJSON` | Cobre redirect (`web.Back`) e JSON fetch (`enabled`/`url`), reuso do mesmo token, invalidação do anterior ao regenerar e 404 após desativação. |
| `convidado acessa a página pública da partida sem login com headers de privacidade e sem dados privados` | `TestPublicMatchPageGuestAccessPrivacyHeadersAndNoPrivateData` | Cobre acesso guest, `X-Robots-Tag: noindex, nofollow`, `Referrer-Policy: no-referrer`, timezone `America/Sao_Paulo`, ausência de `match.id`, `public_link` e chaves privadas, além de isolamento cross-tenant com outro usuário tendo jogador homônimo. |
| `página pública inclui Open Graph escapado e imagem PNG apenas para token ativo` | `TestPublicMatchPageOpenGraphEscapedAndRobotsMeta` | Cobre `og:title`, `og:description`, `og:url`, `twitter:card`, `robots`, escape HTML contra XSS e ausência de `email` do dono. **Parte PNG (`/p/partidas/{token}/imagem.png`, `og:image`, `twitter:image`) concluída na Fase 8 (`docs/FASE8_TESTES.md`).** |
| `rota pública retorna 404 para token inválido ou partida com link desativado e não permite mutações` | `TestPublicMatchRouteIsolationUniform404AndReadOnlyMethods` | Cobre 404 uniforme (curto, caracteres inválidos, inexistente, desativado com hash SHA-256 real e `public_enabled_at = NULL`, revogado e token de jogador), `405` em `POST`/`DELETE`, redirect `/login` para guest e `404` para outro usuário nas rotas de gestão. |

### `tests/Feature/StatsTest.php` (casos públicos) → `tests/feature/public_links_test.go`

- **Escopo portado nesta fase:** **4/5** casos públicos de `StatsTest.php` (`14/15` casos totais de `StatsTest.php` cobertos entre as Fases 3, 5, 6 e 7).

| Teste PHP (`StatsTest.php`) | Teste Go equivalente | Observações / Cobertura |
|---|---|---|
| `dono ativa, reutiliza, regenera e desativa o link público do cartão do jogador via redirect e via fetch JSON` | `TestPlayerPublicLinkLifecycleRedirectAndJSON` | Cobre ativação via JSON, prop `public_link` em `/estatisticas/jogadores/{player}`, reuso via redirect, regeneração e desativação. |
| `isolamento do link público do jogador: visitante redireciona para login e outro usuário recebe 404` | `TestPlayerPublicLinkIsolationAndUniform404` | Cobre 404 uniforme (curto, inválido, inexistente, revogado, token de partida), `405` em mutações públicas, redirect `/login` para guest e `404` para outro usuário. |
| `página pública do cartão do jogador renderiza componente certo, números corretos e payload sem dados privados` | `TestPublicPlayerCardRendersStatsAndNoPrivateData` | Cobre `public/players/Show`, agregados corretos, `team_colors`, `period_label: "Tudo"`, ausência de chaves privadas e isolamento contra outro tenant com jogador de mesmo nome/camisa e gols próprios. |
| `página pública do jogador inclui Open Graph escapado, imagem PNG 200 para ativo, 404 para desativado e funciona para arquivado com selo` | `TestPublicPlayerPageOpenGraphEscapedAndArchivedBadge` | Cobre `player.archived: true`, tags Open Graph escapadas, `robots` e 404 após revogação. **Parte PNG (`/p/jogadores/{token}/imagem.png`, `og:image`, `twitter:image`) concluída na Fase 8 (`docs/FASE8_TESTES.md`).** |
| `migration de link público de jogadores é reversível e não destrutiva` | *Pulado (documentado)* | **Lacuna `go.laravel.com v0.2.0`:** migrations são exclusivamente forward-only (sem `Down` nem `migrate:rollback`), e as colunas `public_token_hash`, `public_token_enc` e `public_enabled_at` já nascem na migration consolidada `2026_11_05_000001_create_players_table`. |

---

## 2. Testes Novos da Fase 7 e Itens da Revisão da Fase 6

| Área | Teste Go | O que garante |
|---|---|---|
| `tenancy.ForEachTenant` & lint repo-wide de marcador proibido | `TestCrossTenantAggregate_ForEachTenant` (`tenancy_aggregates_isolation_test.go`), `TestHandlersDoNotBypassTenancy` & `TestForbiddenTenancyMarkerAbsentRepoWide` (`tenant_isolation_test.go`) | Lê apenas `users.id`, passa apenas `User{ID}` no contexto, isola dados por tenant e para no 1º erro; lint AST isenta `tenancy/`/`models/`/`database/`, e o lint de marcador varre texto cru de todo `.go` do repo (inclusive `*_test.go`, `tenancy/`, `models/`, `database/`, `tests/`). |
| Agregados por `playerID` estrangeiro | `TestCrossTenantAggregate_PlayerStats` (`tenancy_aggregates_isolation_test.go`) | `ReadPlayerCardAggregates`, `PaginatePlayerMatches` e `ReadPlayerTrendEntries` com `ctxA` e `b1.ID` (em `all` e `2026`) retornam vazio/zeros — mata a remoção em par dos filtros `user_id` nas 4 queries de `tenancy/player_stats.go`. |
| Limites de `POST /partidas` | `TestMatchStoreTimelineLimitAndFieldsLimit` (`matches_test.go`) | `2000` eventos com `details` (`1` chave, `7` campos/evento) + `500` gols + `2×100` jogadores (`20737 < 22000`) → `201`; `2001` eventos → `422` pt-BR (`MaxItems(2000)`); `3200` eventos com `details` (`> Fields: 22000`) → `413`. |
| Rollback manual & `"Jogador removido"` | `TestOrphanStatsRelinkerRollbackPreservesManualReassignment` & `TestOrphanStatsRelinkerNeverRelinksRemovedPlayerSentinel` (`relinker_and_backfill_test.go`) | Rollback preserva reatribuição manual em `goals`/`match_players` e apaga o log (mata R1/R1b); jogador chamado `"Jogador removido"` nunca é religado (mata R5). |
| Desempates determinísticos | `TestStatsAndMatchesDeterministicOrderingWithTies` (`stats_index_test.go`) | Semeadura na ordem inversa (`ana` antes de `Ana`, `"Zeca"` antes de `"andré"`, `"Carlos"` cadastrado vs órfão) executada em SQLite e Postgres — mata O1, O3 e O4. |
| Comandos explícitos de manutenção | `TestMaintenanceCommandsBackfillAndRelinkOrphans` (`relinker_and_backfill_test.go`) | Testa `maintenance:backfill-match-players` e `maintenance:relink-orphans [--rollback]` (idempotência e reversão seletiva) via `client.Command`. |
| `NormalizeName` (`Cf` + `norm.NFC`) | `TestNormalizeNameStripsFormatCharsAndNormalizesNonLatinNFC` (`support/playernames/playernames_test.go`) | Descarta `unicode.Cf` (U+200B/200C/200D, U+00AD, U+FEFF, bidi) e normaliza trechos não latinos (`й`, `한`, `ガ`) com `norm.NFC`, mantendo `52/52` latinos idênticos ao `Str::ascii`. |
| Isolamento de links públicos em `tenancy` | `TestCrossTenantAggregate_PublicLinks` (`tenancy_aggregates_isolation_test.go`) | Cobre todas as 8 funções de `tenancy/public_links.go`, hash SHA-256 + ciphertext no DB, troca de tokens entre recursos e tentativas cross-tenant. |
| Rate limit público 120/min por IP | `TestPublicLinksRateLimited120PerMinutePerIP` (`public_links_test.go`) | `120` requisições → `200`; `121ª` → `429` + `Retry-After` + `X-RateLimit-Remaining: 0` (mesmo se autenticado no mesmo IP); outro IP segue `200`; `client.Travel(2*time.Minute)` restaura acesso. |
| Resolvers públicos & rotação de token | `TestPublicMatchResolverMultipleActiveTokensAcrossTenants`, `TestPublicPlayerResolverMultipleActiveTokensWithMisalignedIDs`, `TestPublicLinksRevokedWithRealHashReturnUniform404InHTMLAndJSON`, `TestPublicLinkDisableClearsAllColumnsAndReenableRotatesToken` (`public_links_test.go`) & `TestUpdatePublicLinkColumnsRejectsUnauthenticatedAndDisallowedKeys` (`tenancy/public_links_test.go`) | 3 partidas ativas em 2 tenants resolvidas do fim ao início; 2 jogadores ativos com `player.ID != user.ID`; revogado com hash SHA-256 real → 404 uniforme HTML/JSON; `DELETE` limpa as 3 colunas e reativar gera token novo (sem ressuscitar link desativado); helper `updatePublicLinkColumns` rejeita unauthenticated e colunas fora da allowlist. |
| Desempate de caixa e ID em presença | `TestStatsAttendanceNeverPlayedCaseTieBreaker` (`stats_index_test.go`) & `TestCompareAttendancePlayers`, `TestCompareMissing` (`handlers/stats/index_test.go`) | Jogadores `ana`, `Bento`, `Ana` sem partidas → `Ana, ana, Bento` em `attendance.players` e `attendance.missing`; testes de unidade cobrem todos os degraus de `compareAttendancePlayers` e `compareMissing` (inclusive desempate final por `id`). |
| E2E público em Playwright | `tests/Browser/public.mjs` (`scripts/e2e.sh` 4/4) | Dono faz login, cria partida via `POST /partidas`, ativa links públicos da partida e do cartão do jogador; contexto anônimo abre ambas URLs (200, sem erros de console/`pageerror`); dono desativa e ambas URLs passam a retornar página 404 no contexto anônimo. |

## 3. Provas de mutação após as correções da revisão (06/12/2026, orquestrador)

Cada mutação foi aplicada no checkout com cópia de backup, o teste-alvo foi rodado (`go test -p 1 -count=1`) e o arquivo foi restaurado com md5 conferido. Rodou em SQLite (`sqlite::memory:`) e em Postgres descartável em `/tmp`, que foi removido no fim.

| Código | Mutação | SQLite | PG | Morto por |
|---|---|---|---|---|
| f1a | resolver sem o filtro `public_token_hash = ?` | morto | morto | `TestCrossTenantAggregate_PublicLinks`, `TestPublicMatchResolverMultipleActiveTokensAcrossTenants` e outros |
| f2c | resolver sem `public_enabled_at IS NOT NULL` (único portão) | morto | morto | `TestPublicLinksRevokedWithRealHashReturnUniform404InHTMLAndJSON`, `TestPublicMatchRouteIsolationUniform404AndReadOnlyMethods` |
| f3a | disable limpa só `public_enabled_at` | morto | morto | `TestPublicLinkDisableClearsAllColumnsAndReenableRotatesToken` |
| f3c | disable limpa só `public_token_enc` | morto | morto | `TestPublicLinkDisableClearsAllColumnsAndReenableRotatesToken` e outros |
| f5a | `ResolvePublicMatch` com `WithUser{ID: row.ID}` | morto | morto | `TestPublicMatchResolverMultipleActiveTokensAcrossTenants` |
| f5b | `ResolvePublicPlayer` com `WithUser{ID: row.ID}` | morto | morto | `TestPublicPlayerResolverMultipleActiveTokensWithMisalignedIDs` |
| 296 | `compareMissing` sem o desempate por lower | morto | morto | `TestStatsAttendanceNeverPlayedCaseTieBreaker`, `TestCompareMissing` |
| 299 | `compareMissing` sem o desempate por byte, ou trocado para case-insensitive | morto | morto | `TestStatsAttendanceNeverPlayedCaseTieBreaker` |
| 302 | `compareMissing` sem o desempate final por id | morto | morto | `TestCompareMissing` |
| 272/275 | `compareAttendancePlayers` sem lower ou sem byte | morto | morto | `TestStatsAttendanceNeverPlayedCaseTieBreaker`, `TestStatsAndMatchesDeterministicOrderingWithTies` |
| 278 | `compareAttendancePlayers` sem o desempate final por id | morto | morto | `TestCompareAttendancePlayers` |
| marcador | `// tenancy:public` em tenancy/, models/, database/, tests/ ou handlers/ | morto | n/a | `TestForbiddenTenancyMarkerAbsentRepoWide` |
