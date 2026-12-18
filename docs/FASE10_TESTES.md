# Fase 10 (Rodadas A e B) — Evidências de Testes e Mapa PHP → Go

- **Rodada A (persistência e motor transacional):** [`services/championships/`](file:///home/andre/Documents/laravel/hockey-game-go/services/championships/engine.go), [`tenancy/championships.go`](file:///home/andre/Documents/laravel/hockey-game-go/tenancy/championships.go), [`championships/enums.go`](file:///home/andre/Documents/laravel/hockey-game-go/championships/enums.go) (`Parse*`), [`models/`](file:///home/andre/Documents/laravel/hockey-game-go/models/championship.go) (aliases para `championships` + `ChampionshipAuditLog` insert-only) e [`tenancy/tenancy.go`](file:///home/andre/Documents/laravel/hockey-game-go/tenancy/tenancy.go) (`ErrImmutableModel` / `InsertOnly`).
- **Rodada B (camada HTTP, validação pt-BR, presenter, rotas e E2E):** [`handlers/championships/`](file:///home/andre/Documents/laravel/hockey-game-go/handlers/championships/championships.go), [`handlers/championshipteams/teams.go`](file:///home/andre/Documents/laravel/hockey-game-go/handlers/championshipteams/teams.go), [`handlers/championshipplayers/players.go`](file:///home/andre/Documents/laravel/hockey-game-go/handlers/championshipplayers/players.go), [`handlers/championshipstages/stages.go`](file:///home/andre/Documents/laravel/hockey-game-go/handlers/championshipstages/stages.go), [`handlers/championshipgames/games.go`](file:///home/andre/Documents/laravel/hockey-game-go/handlers/championshipgames/games.go), [`rules/messages.go`](file:///home/andre/Documents/laravel/hockey-game-go/rules/messages.go), [`bootstrap/app.go`](file:///home/andre/Documents/laravel/hockey-game-go/bootstrap/app.go), [`routes/web.go`](file:///home/andre/Documents/laravel/hockey-game-go/routes/web.go), auditoria de props Vue (`championships/Index|Show|Summary` e abas), suíte HTTP (`21/21` `TestChampionshipHttp*`) e Playwright ([`tests/Browser/championships.mjs`](file:///home/andre/Documents/laravel/hockey-game-go/tests/Browser/championships.mjs)).

> Escopo reservado para a **Fase 11**: `GET /campeonatos/{championship}/jogos/{game}` (`GameLive.vue`), rotas de `link-publico*` e páginas públicas `/p/campeonatos*`.

---

## 1. Mapa de Testes Portados (PHP → Go)

### 1.1 `tests/Feature/Championships/TournamentEngineLifecycleTest.php` — **8/8 portados**

| Caso PHP (`TournamentEngineLifecycleTest.php`) | Teste Go equivalente |
|---|---|
| `cria campeonato, atualiza detalhes e trava edição de regras após o sorteio dos grupos` | [`TestChampionshipEngineCreateUpdateDetailsAndLockRulesAfterDraw`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_engine_lifecycle_test.go) |
| `gerencia inscrição, atualização e remoção de equipes com upload de escudo raster, exclusão do antigo e rejeição de SVG` | [`TestChampionshipEngineTeamLogoLifecycleAndRemovalLock`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_engine_lifecycle_test.go) |
| `gerencia elenco da equipe e bloqueia remoção de jogador com eventos ativos permitindo após soft delete` | [`TestChampionshipEnginePlayerRosterAndActiveEventRemovalBlock`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_engine_lifecycle_test.go) |
| `sorteia grupos com potes, gera turno e returno sem duplicatas invertidas, mantém idempotência e bloqueia refazer após jogo iniciar` | [`TestChampionshipEngineSeededDrawDoubleRoundRobinRedrawAndStartLock`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_engine_lifecycle_test.go) |
| `agenda, inicia partida, valida regras de gols e assistências, recalcula placar e audita remoção de evento` | [`TestChampionshipEngineScheduleStartGoalValidationAndAuditEventRemoval`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_engine_lifecycle_test.go) |
| `executa ciclo completo com desempate manual auditado, mata-mata, shootout separado de gols, reabertura com travas de fase e resumo com pódio` | [`TestChampionshipEngineFullCycleTiebreakBracketShootoutExclusionReopenAndPodium`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_engine_lifecycle_test.go) |
| `avança vencedores e perdedores (3º lugar), resolve byes automaticamente e bloqueia reabertura de semifinal quando a final já iniciou` | [`TestChampionshipEngineByesDependentPropagationThirdPlaceAndFinalReopen`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_engine_lifecycle_test.go) |
| `mantém o fluxo de pelada e a rota /estatisticas totalmente isolados dos gols e jogos de campeonato` | [`TestChampionshipDoesNotMixWithCasualMatchesOrStatistics`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_engine_lifecycle_test.go) |

### 1.2 `tests/Feature/Championships/ChampionshipSchemaAndTenancyTest.php` — **7/7 + complementos `Engine` e HTTP**

- Todos os 7 testes de schema/constraints/round-trip/soft-delete em [`tests/feature/schema_and_migrations_test.go`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/schema_and_migrations_test.go) permanecem verdes.
- Complemento de idempotência/escopo `client_uuid` no motor (`RecordGoal` e `RecordShootoutAttempt` entre jogos e tenants): [`TestChampionshipEventClientUUIDScopeAndIdempotency`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_engine_lifecycle_test.go).
- Cobertura HTTP de tenancy, unicidade e aliases (`/times`, `/sorteio-grupos`, `/desempate-manual`, `/jogos/{game}`, `/shootout`): [`TestChampionshipHttpSchemaTenancyAndAliases`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_test.go#L1690).

### 1.3 `tests/Feature/Championships/ChampionshipHttpTest.php` — **9/9 portados + 12 testes de endurecimento/escopo (`21/21` `TestChampionshipHttp*`)**

| Caso PHP (`ChampionshipHttpTest.php`) / Cobertura Go | Teste Go equivalente |
|---|---|
| `executa torneio determinístico completo de 8 equipes exclusivamente via HTTP com reabertura da final e atualização do pódio` *(sem `GET /jogos/{game}`, reservado à Fase 11)* | [`TestChampionshipHttpFull8TeamTournamentWithFinalReopenAndPodium`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_test.go#L111) |
| `rejeita upload de escudo em formato SVG ou arquivo que não seja imagem raster` *(+ PDF, TXT, HTML disfarçado de PNG, `>4096 KB` e `>6 MiB` 413→422/302)* | [`TestChampionshipHttpRejectsSVGNonImageAndOversizedLogo`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_test.go#L631) |
| `isola rotas entre contas (404 cross-tenant) e valida hierarquia de parâmetros via scopeBindings` | [`TestChampionshipHttpCrossTenant404AndScopeBindingsHierarchy`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_test.go#L692) |
| `converte erros de domínio do TournamentEngine em redirecionamento com erros de validação (302) e nunca erro 500` | [`TestChampionshipHttpConvertsDomainErrorsTo302Never500`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_test.go#L771) |
| `mantém todas as rotas do fluxo casual de pelada funcionando normalmente` | [`TestChampionshipHttpKeepsCasualPickupRoutesIntact`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_test.go#L921) |
| `mapeia apenas ChampionshipException para erro de validação sem interceptar DomainException genérica` | [`TestChampionshipHttpMapsOnlyChampionshipErrorNotGenericError`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_test.go#L950) |
| `gol de campeonato é idempotente por client_uuid (mesmo uuid = 1 evento, uuids distintos = 2 eventos, null = múltiplos)` | [`TestChampionshipHttpGoalIdempotentByClientUUID`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_test.go#L1004) |
| `trata condição de corrida no client_uuid do gol capturando UniqueConstraintViolationException` | [`TestChampionshipHttpGoalClientUUIDRaceCondition`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_test.go#L1115) |
| `desfazer gol e finalizar jogo de campeonato duas vezes são idempotentes e não duplicam efeitos na chave ou pódio` | [`TestChampionshipHttpRemoveEventAndFinishIdempotent`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_test.go#L1203) |
| *(Go)* `PATCH` multipart real (sem `_method`): preservar, substituir (removendo o antigo do disco) e remover escudo (`remove_logo=1`) | [`TestChampionshipHttpMultipartPatchTeamLogoReplacePreserveAndRemove`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_test.go#L1335) |
| *(Go)* Endurecimento de validação de regras (`points_*` fora de `0..10`, `tie_break_order` vazio/duplicado/inválido, `StrictBoolean` rejeitando `"false"`/`"true"`/`"no"`, PATCH parcial preservando demais campos) | [`TestChampionshipHttpRulesValidationHardeningAndPartialPatch`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_test.go#L1410) |
| *(Go)* Varredura cross-tenant `404` em todas as 40 combinações método×rota (canônicas + aliases) sem mutação no tenant dono | [`TestChampionshipHttpEveryRouteIsolatedCrossTenant`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_test.go#L1483) |
| *(Go)* Fronteiras HTTP de limites (`40/41` jogadores por equipe e `2000/2001` eventos por partida + retry idempotente no teto) | [`TestChampionshipHttpLimitsPlayersAndEvents`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_test.go#L1593) |
| *(Go)* Tenancy na listagem + todos os aliases de rota (`/times`, `/sorteio-grupos`, `/desempate-manual`, `/jogos/{game}`, `/shootout`) | [`TestChampionshipHttpSchemaTenancyAndAliases`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_test.go#L1690) |
| *(Go — anti-mutante B04)* Escopo de equipe no mesmo tenant: `PATCH`/`DELETE` equipe e `POST` jogador com `teamID` de outro campeonato (payload válido/inválido e campeonato sorteado) → `404` | [`TestChampionshipHttpSameTenantTeamScopeRejectsCrossChampionship`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_scope_test.go#L23) |
| *(Go — anti-mutante B05)* Escopo de jogador no mesmo tenant/campeonato: `PATCH`/`DELETE /campeonatos/{A}/equipes/{teamA1}/jogadores/{playerA2}` → `404` e jogador intacto | [`TestChampionshipHttpSameTenantPlayerScopeRejectsCrossTeam`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_scope_test.go#L103) |
| *(Go — anti-mutante B06)* Escopo de jogo no mesmo tenant: `agendamento`/`iniciar`/`gols`/`finalizar`/`reabrir` de `champA` com `gameID` de `champB` (payload válido e inválido) → `404` e `gameB` intacto | [`TestChampionshipHttpSameTenantGameScopeRejectsCrossChampionship`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_scope_test.go#L158) |
| *(Go — anti-mutante B07)* Escopo de evento no mesmo tenant/campeonato: `DELETE` em `gameA1` com `id` e `client_uuid` de evento de `gameA2` (payload válido e inválido) → `404`, `deleted_at == nil` e placar intacto | [`TestChampionshipHttpSameTenantEventScopeRejectsCrossGame`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_scope_test.go#L274) |
| *(Go — anti-mutante B02)* `PATCH` multipart de equipe com SVG/HTML disfarçado com cabeçalho e extensão `.png` → erro em `"logo"` (`302` e `422`) e escudo antigo intacto no banco e no disco | [`TestChampionshipHttpPatchTeamRejectsInvalidRasterLogo`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_scope_test.go#L359) |
| *(Go — anti-mutante B08)* `PATCH /regras` com combinação cross-field inválida (`groups_count: 8, qualifiers_per_group: 8`) em campeonato já sorteado (`status != draft`) e em `draft` → mensagem exata de `merged.Validate()` (antes da trava do serviço) e regras inalteradas | [`TestChampionshipHttpUpdateRulesRunsMergedValidateBeforeLockedCheck`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_scope_test.go#L439) |
| *(Go — anti-mutante B09)* `PATCH /regras` alterando `points_win` (`3 → 5 → 7`) → `302`, persistido em `champ.Rules.V.PointsWin` e refletido em `championship.rules.points_win` no `Show` | [`TestChampionshipHttpUpdateRulesPersistsPointsWinAndReflectsInShow`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_scope_test.go#L524) |

---

## 2. Mapa das Rotas HTTP de Campeonatos (Fase 10)

Todas as rotas exigem sessão autenticada (`auth.Authenticate`) e retornam `404` uniforme em qualquer acesso cross-tenant ou violação de escopo hierárquico (`championship → team → player`, `championship → game → event`).

| Método | URL canônica (+ alias) | Handler | Resposta |
|---|---|---|---|
| `GET` | `/campeonatos` | `championships.Index` | `200` Inertia `championships/Index` (`championships`, `default_rules`) |
| `POST` | `/campeonatos` | `championships.Store` | `302` → `/campeonatos/{id}` + flash `success` |
| `GET` | `/campeonatos/{championship}` | `championships.Show` | `200` Inertia `championships/Show` (`championship`, `teams`, `standings`, `games`, `all_games`, `bracket`, `audit_logs`, `status_flags`, `summary`, `public_link`) |
| `PUT` / `PATCH` | `/campeonatos/{championship}` | `championships.Update` | `302` `web.Back()` + flash `success` |
| `PUT` / `PATCH` | `/campeonatos/{championship}/regras` | `championships.UpdateRules` | `302` `web.Back()` + flash `success` (`422` JSON / `302` erro em `championship` se `merged.Validate()` ou trava falhar) |
| `GET` | `/campeonatos/{championship}/resumo` | `championships.Summary` | `200` Inertia `championships/Summary` (`championship`, `summary`, `standings`, `bracket`, `results`, `audit_logs`) |
| `POST` | `/campeonatos/{championship}/equipes` *(alias `/times`)* | `championshipteams.Store` | `302` `web.Back()` + flash `success` (`uploadRouteLimits` 6 MiB; logo ≤ 4096 KB raster) |
| `PUT` / `PATCH` / `POST` | `/campeonatos/{championship}/equipes/{team}` *(alias `/times/{team}`)* | `championshipteams.Update` | `302` `web.Back()` + flash `success` (suporta `PATCH` multipart real sem `_method`) |
| `DELETE` | `/campeonatos/{championship}/equipes/{team}` *(alias `/times/{team}`)* | `championshipteams.Destroy` | `302` `web.Back()` + flash `success` |
| `POST` | `/campeonatos/{championship}/equipes/{team}/jogadores` *(alias `/times/{team}/jogadores`)* | `championshipplayers.Store` | `302` `web.Back()` + flash `success` |
| `PUT` / `PATCH` | `/campeonatos/{championship}/equipes/{team}/jogadores/{player}` *(alias `/times/{team}/jogadores/{player}`)* | `championshipplayers.Update` | `302` `web.Back()` + flash `success` |
| `DELETE` | `/campeonatos/{championship}/equipes/{team}/jogadores/{player}` *(alias `/times/{team}/jogadores/{player}`)* | `championshipplayers.Destroy` | `302` `web.Back()` + flash `success` |
| `POST` | `/campeonatos/{championship}/sorteio` *(alias `/sorteio-grupos`)* | `championshipstages.Draw` | `302` `web.Back()` + flash `success` |
| `POST` | `/campeonatos/{championship}/desempate` *(alias `/desempate-manual`)* | `championshipstages.ResolveTie` | `302` `web.Back()` + flash `success` |
| `POST` | `/campeonatos/{championship}/gerar-mata-mata` | `championshipstages.GenerateBracket` | `302` `web.Back()` + flash `success` |
| `PUT` / `PATCH` | `/campeonatos/{championship}/jogos/{game}/agendamento` *(alias `/jogos/{game}`)* | `championshipgames.Schedule` | `302` `web.Back()` + flash `success` |
| `POST` | `/campeonatos/{championship}/jogos/{game}/iniciar` | `championshipgames.Start` | `302` `web.Back()` + flash `success` |
| `POST` | `/campeonatos/{championship}/jogos/{game}/gols` | `championshipgames.RecordGoal` | JSON `201`/`200` (`duplicate`) quando `Accept: application/json` sem `X-Inertia`; senão `302` `web.Back()` |
| `POST` | `/campeonatos/{championship}/jogos/{game}/penaltis` *(alias `/shootout`)* | `championshipgames.RecordShootout` | JSON `201`/`200` (`duplicate`) ou `302` `web.Back()` |
| `DELETE` | `/campeonatos/{championship}/jogos/{game}/eventos/{event}` *(`{event}` = ID numérico ou `client_uuid`)* | `championshipgames.RemoveEvent` | JSON `200` (`duplicate`) ou `302` `web.Back()` |
| `POST` | `/campeonatos/{championship}/jogos/{game}/finalizar` | `championshipgames.Finish` | JSON `200` (`duplicate`, `status`, `winner_team_id`) ou `302` `web.Back()` |
| `POST` | `/campeonatos/{championship}/jogos/{game}/reabrir` | `championshipgames.Reopen` | `302` `web.Back()` + flash `success` |

---

## 3. AssertRedirect restaurados

Os mutadores do ciclo HTTP/Inertia abaixo voltaram de uma checagem genérica de
`302` para `AssertRedirect` com destino exato. Não há `AssertRedirectContains`
nessa suíte: as URLs não carregam query variável. O único destino que não é o
campeonato da rota é o segundo sorteio cross-scope: sem `Referer`, `web.Back()`
usa a última página da sessão (`champA`), e o teste fixa explicitamente esse
contrato.

| arquivo:linha | rota | `Location` exato |
|---|---|---|
| `tests/feature/championship_http_test.go:429` | `POST /campeonatos/{id}/jogos/{sf1}/iniciar` | `/campeonatos/{id}` |
| `tests/feature/championship_http_test.go:441,451` | `POST /campeonatos/{id}/jogos/{sf1}/gols` | `/campeonatos/{id}` |
| `tests/feature/championship_http_test.go:459` | `POST /campeonatos/{id}/jogos/{sf1}/penaltis` (cada tentativa) | `/campeonatos/{id}` |
| `tests/feature/championship_http_test.go:461` | `POST /campeonatos/{id}/jogos/{sf1}/finalizar` | `/campeonatos/{id}` |
| `tests/feature/championship_http_test.go:464` | `POST /campeonatos/{id}/jogos/{sf2}/iniciar` | `/campeonatos/{id}` |
| `tests/feature/championship_http_test.go:469,472` | `POST /campeonatos/{id}/jogos/{sf2}/gols` | `/campeonatos/{id}` |
| `tests/feature/championship_http_test.go:473` | `POST /campeonatos/{id}/jogos/{sf2}/finalizar` | `/campeonatos/{id}` |
| `tests/feature/championship_http_test.go:488` | `POST /campeonatos/{id}/jogos/{3rd}/iniciar` | `/campeonatos/{id}` |
| `tests/feature/championship_http_test.go:491` | `POST /campeonatos/{id}/jogos/{3rd}/gols` | `/campeonatos/{id}` |
| `tests/feature/championship_http_test.go:492` | `POST /campeonatos/{id}/jogos/{3rd}/finalizar` | `/campeonatos/{id}` |
| `tests/feature/championship_http_test.go:495` | `POST /campeonatos/{id}/jogos/{final}/iniciar` | `/campeonatos/{id}` |
| `tests/feature/championship_http_test.go:498,501` | `POST /campeonatos/{id}/jogos/{final}/gols` | `/campeonatos/{id}` |
| `tests/feature/championship_http_test.go:502` | `POST /campeonatos/{id}/jogos/{final}/finalizar` | `/campeonatos/{id}` |
| `tests/feature/championship_http_test.go:715` | `POST /campeonatos/{champA}/sorteio` | `/campeonatos/{champA}` |
| `tests/feature/championship_http_test.go:716` | `POST /campeonatos/{champB}/sorteio` sem `Referer` | `/campeonatos/{champA}` |

O helper de criação também fixa o recurso recém-criado em
`tests/feature/championship_http_test.go:44`: `POST /campeonatos` →
`/campeonatos/{novo-id}`. As demais ações HTTP na mesma suíte que já tinham
destino estável permanecem verificadas por `AssertRedirect` explícito.

---

## 4. Testes Exclusivos do Go (Endurecimento, Tenancy e Concorrência)

1. **Parsers de borda (`championships.Parse*`):**
   - [`championships/enums_test.go`](file:///home/andre/Documents/laravel/hockey-game-go/championships/enums_test.go) valida todos os 8 parsers e rejeição com `*Error{Kind: KindInvalidEnum}`.
   - [`TestChampionshipEngineRejectsCorruptDBEnums`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_engine_lifecycle_test.go) grava valores inválidos diretamente via `db.Table(...).Update(...)` nas 6 colunas de enum (`championships.status`, `championship_games.phase`, `championship_games.status`, `championship_game_events.type`, `championship_game_events.side`, `championship_players.position`) e confirma erro `ErrInvalidEnum` sem panic nem resultado parcial (compatível com PostgreSQL `varchar(8)` em `side` usando `"bogus"`).

2. **Limites do repositório ([`TestChampionshipRepositoryLimits`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_engine_lifecycle_test.go) e [`TestChampionshipHttpLimitsPlayersAndEvents`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_test.go#L1593)):**
   - 5 fronteiras testadas com valores exatos (`64/65` equipes por campeonato, `40/41` jogadores por equipe, `1000/1001` jogadores por campeonato, `2000/2001` eventos por partida incluindo retry idempotente por `client_uuid` no limite `2000`, e `20000/20001` eventos por campeonato) retornando `championships.ErrLimitExceeded` sem inserir linha extra.

3. **Isolamento multi-tenant, Insert-Only e AST Lint:**
   - [`tests/feature/model_tenant_isolation_test.go`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/model_tenant_isolation_test.go): suite completa de isolamento para os 6 modelos + suíte insert-only (`TestTenantIsolation_ChampionshipAuditLog/actor_user_id_forced_and_insert_only` e `immutable_delete`), além dos meta-testes `TestAllTenantOwnedTablesHaveIsolationTests` e `TestAllTenantOwnedTablesHaveTenantRefs`.
   - [`tenancy/championships_test.go`](file:///home/andre/Documents/laravel/hockey-game-go/tenancy/championships_test.go): `TestChampionshipLockQueriesEmitForUpdateAndUserScope` comprova `SELECT ... FOR UPDATE` e filtro `user_id` nos 7 locks usando SQL gerado para o driver PostgreSQL.
   - [`tests/feature/tenancy_aggregates_isolation_test.go`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/tenancy_aggregates_isolation_test.go): todas as 7 funções de lock registradas em `tenancyAggregateIsolationRegistry` (`TestCrossTenantAggregate_ChampionshipLocks` e `TestAllTenancyAggregatesHaveCrossTenantTests`).
   - [`TestChampionshipEngineCrossTenantIsolation`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_engine_lifecycle_test.go), [`TestChampionshipHttpEveryRouteIsolatedCrossTenant`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_test.go#L1483) e a suíte de escopo hierárquico no mesmo tenant ([`tests/feature/championship_http_scope_test.go`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_http_scope_test.go)).
   - `TestHandlersDoNotBypassTenancy` e `TestForbiddenTenancyMarkerAbsentRepoWide` cobrem `handlers/championship*`, `services/championships/` e todo o repositório sem qualquer marcador de bypass.

4. **Concorrência (`tests/feature/championship_concurrency_test.go`, 12 goroutines simultâneas em SQLite WAL / PG compatível):**
   - `TestChampionshipConcurrentRecordGoalSameClientUUID`: 12 goroutines → mesmo event ID, 1 linha no banco, placar `1-0`.
   - `TestChampionshipConcurrentRecordShootoutSameClientUUID`: 12 goroutines → mesmo event ID, 1 linha no banco, shootout `1-0`.
   - `TestChampionshipConcurrentDrawGroups`: 12 goroutines → 2 jogos `G-*` sem duplicatas, 1 auditoria `groups_drawn`.
   - `TestChampionshipConcurrentGenerateBracket`: 12 goroutines → 4 slots únicos (`SF1`, `SF2`, `3RD`, `FINAL`), sem duplicata nem violação de chave única.
   - `TestChampionshipConcurrentFinishGame`: 12 goroutines → exatamente 1 log `game_finished` para `SF1` e propagação correta em `FINAL` e `3RD`.

---

## 5. E2E Playwright (`tests/Browser/championships.mjs` + `scripts/e2e.sh`)

- [`tests/Browser/championships.mjs`](file:///home/andre/Documents/laravel/hockey-game-go/tests/Browser/championships.mjs) integrado à lista de scripts de [`scripts/e2e.sh`](file:///home/andre/Documents/laravel/hockey-game-go/scripts/e2e.sh#L107) (`smoke.mjs`, `recursos.mjs`, `offline.mjs`, `public.mjs`, `championships.mjs` — **5/5** verdes em execução headless contra o binário Go com build de produção).
- Fluxo exercitado no navegador real sem erros de console nem `pageerror`:
  1. Login via `/login` (`demo@naquadra.test`) e navegação para `/campeonatos`.
  2. Criação de campeonato (`Copa Playwright`) via modal Inertia + redirecionamento para `/campeonatos/{id}`.
  3. Inscrição de 4 equipes (`Lobos HC` com upload PNG real `jogador.png` exibido via `<img>`, `Tigres HC`, `Falcões HC`, `Ursos HC`) e 1 atleta por equipe.
  4. Edição de regras na aba `tab-regras` (`groups_count=1`, `points_win=4`, `points_draw=1`) via `PATCH /campeonatos/{id}/regras`.
  5. Sorteio de grupos na aba `tab-grupos` (`POST /campeonatos/{id}/sorteio`) gerando 6 jogos de turno único.
  6. Execução dos 6 jogos via `fetch` autenticado com `X-CSRF-TOKEN` real (`iniciar`, `gols`, `finalizar`), validação da tabela de classificação renderizada (`points_win=4` refletido exatamente em cada equipe).
  7. Geração da chave do mata-mata na aba `tab-mata-mata` (`POST /campeonatos/{id}/gerar-mata-mata`) e verificação de renderização (`Chaveamento do mata-mata` e botão `Atualizar chave do mata-mata`).

---

## 6. Mutações Verificadas — Rodada A e Rodada B/E

### 6.1 Rodada A (Persistência e Concorrência)

- 21/22 mutantes da Rodada A mortos na suíte SQLite + PostgreSQL (`A07` equivalente: `ChampionshipAuditLog` não implementa `UpdatableColumns()`, logo `tenancy.Update` falha em compilação).
- Exemplos verificados diretamente:
  - Remover `db.TransactionValue` em `Engine.FinishGame`: `TestChampionshipConcurrentFinishGame` falhou imediatamente (`expected exactly 1 game_finished audit log for SF-1, got 7`).
  - Remover `.LockForUpdate()` de `lockChampionshipQuery` em `tenancy/championships.go`: `TestChampionshipLockQueriesEmitForUpdateAndUserScope/LockChampionship` falhou imediatamente (`LockChampionship SQL missing FOR UPDATE`) e a concorrência no PostgreSQL também capturou a regressão.

### 6.2 Rodada B/E (`B01`–`B12`, `E01`–`E03`)

| ID | Alvo / Mutação | Teste(s) que matam o mutante |
|---|---|---|
| `B01` | `handlers/championshipteams/teams.go`: remover `rules.ValidRasterImage()` em `StoreTeamRequest.Rules()` | `TestChampionshipHttpRejectsSVGNonImageAndOversizedLogo` (morta na 1ª bateria) |
| `B02` | `handlers/championshipteams/teams.go`: remover `rules.ValidRasterImage()` em `UpdateTeamRequest.Rules()` | `TestChampionshipHttpPatchTeamRejectsInvalidRasterLogo` *(novo — Rodada B final)* |
| `B03` | `handlers/championshipteams/teams.go`: elevar limite de logo para `40960` KB | `TestChampionshipHttpRejectsSVGNonImageAndOversizedLogo` (morta na 1ª bateria) |
| `B04` | `handlers/championships/helpers.go` `FindTeam`: remover `.WhereEq("championship_id", championshipID)` | `TestChampionshipHttpSameTenantTeamScopeRejectsCrossChampionship` *(novo — Rodada B final)* |
| `B05` | `handlers/championships/helpers.go` `FindPlayer`: remover `.WhereEq("championship_team_id", teamID)` | `TestChampionshipHttpSameTenantPlayerScopeRejectsCrossTeam` *(novo — Rodada B final)* |
| `B06` | `handlers/championships/helpers.go` `FindGame`: remover `.WhereEq("championship_id", championshipID)` | `TestChampionshipHttpSameTenantGameScopeRejectsCrossChampionship` *(novo — Rodada B final)* |
| `B07` | `handlers/championships/helpers.go` `FindEventWithTrashed`: remover `.WhereEq("championship_game_id", gameID)` | `TestChampionshipHttpSameTenantEventScopeRejectsCrossGame` *(novo — Rodada B final)* |
| `B08` | `handlers/championships/championships.go` `UpdateRules`: remover `if err := merged.Validate(); err != nil { return web.Fail(err) }` | `TestChampionshipHttpUpdateRulesRunsMergedValidateBeforeLockedCheck` *(novo — Rodada B final)* |
| `B09` | `handlers/championships/requests.go` `ApplyTo`: transformar `out.PointsWin = v` em `_ = v` | `TestChampionshipHttpUpdateRulesPersistsPointsWinAndReflectsInShow` *(novo — Rodada B final)* |
| `B10` | `bootstrap/app.go`: não mapear `*championships.Error` para `422`/`302` | `TestChampionshipHttpConvertsDomainErrorsTo302Never500` (morta na 1ª bateria) |
| `B11` | `services/championships/management.go`: manter logo antigo no disco ao substituir | `TestChampionshipEngineTeamLogoLifecycleAndRemovalLock` (morta na 1ª bateria) |
| `B12` | `rules/messages.go`: `StrictBoolean` aceitando string `"false"`/`"true"` | `TestChampionshipHttpRulesValidationHardeningAndPartialPatch` (morta na 1ª bateria) |
| `E01` | `handlers/championships/requests.go`: ignorar `points_win` no E2E | `tests/Browser/championships.mjs` (morta na 1ª bateria — pontos renderizados na classificação) |
| `E02` | `handlers/championships/helpers.go`: descartar upload de escudo no E2E | `tests/Browser/championships.mjs` (morta na 1ª bateria — `o PNG do escudo deve ser exibido`) |
| `E03` | `handlers/championshipstages/stages.go`: tornar geração de chave no-op no E2E | `tests/Browser/championships.mjs` (morta na 1ª bateria — `a chave do mata-mata deve ser gerada`) |

---

## 7. Golden de Ciclo de Vida End-to-End (PHP `origin/main` `31ae9f0` → Go)

Gerador: `/home/andre/Documents/laravel/hockey-times-go-notes/fase10-golden/generate.php` executado via `podman exec -i lerd-php85-fpm` (SQLite `:memory:` isolado, cópia temporária `/tmp/hg10-php` removida após geração) com `App\Championships\random_int` determinístico via LCG (`(state*73 + 19) % 1000003`), comparado passo a passo em [`tests/feature/championship_lifecycle_golden_test.go`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/championship_lifecycle_golden_test.go).

| Conjunto | Cenários | Tamanho | Resultado no Go |
|---|---|---|---|
| Commitado ([`tests/testdata/championship_lifecycle_golden.json`](file:///home/andre/Documents/laravel/hockey-game-go/tests/testdata/championship_lifecycle_golden.json)) | **30** (2–8 grupos + 1 grupo, `3RD` on/off, turnês simples/duplos, classificações extras, byes, shootouts/empates, desempate manual, re-sorteio, idempotência `client_uuid`, remoção soft-delete de evento, reaberturas com/sem reset e pós-conclusão da `FINAL`, e erros em pt-BR) | `1.000 KB` (`1.023.890 bytes ≤ 1 MB`) | **30 / 30 (100%, 0 divergências)** (`-race`) |
| Grande (`/tmp/hg10-lifecycle-big.json`, via `CHAMPIONSHIP_LIFECYCLE_BIG`) | **320** (varredura paramétrica 1–8 grupos, 4–16 equipes, OT/shootout, reaberturas, desempates) | `10 MB` | **320 / 320 (100%, 0 divergências)** |
| Goldens anteriores preservados | Fase 4 (`balanced_draw_golden.json`, 8 cenários) + Fase 9 (`championships_golden.json`, 332 cenários) | Existentes | **100% verdes** em `go test -race -count=1 ./...` |
