# Fase 5 — Mapa de Testes, Concorrência e E2E (`Partidas`, `Estatísticas` e Residuais R1/R2)

## 1. Cobertura de Testes Portados (PHP `31ae9f0` → Go)

### `tests/Feature/MatchTest.php` → `tests/feature/matches_test.go` + `matches_concurrency_test.go`

| Teste PHP (`MatchTest.php`) | Teste Go equivalente | Observações / Cobertura |
|---|---|---|
| `salva placar, elenco, gols e tempos no time correto` | `TestMatchStoreSavesScoreRosterGoalsAndTimelineToTeam` | Valida `302` HTML, `matches`/`goals`, `matches/Show` e ausência de chaves privadas (`assertMatchPropsHaveNoPrivateData`). |
| `criação da partida registra os jogadores do elenco em match_players` | `TestMatchStoreCreatesMatchPlayersForWholeRosterWithPresentTrue` | Valida `player_id`, `user_id`, `team` e `present=true` via `models.NewMatchPlayer`. |
| `salva partida sem gol com assistência válida` | `TestMatchStoreSavesZeroGoalsMatch` | Partida sem gols grava `matches=1`, `goals=0`. |
| `rejeita placar inconsistente e assistência do próprio autor` | `TestMatchStoreRejectsInconsistentScoreSelfAssistAndValidationErrorsPtBR` | + validação aninhada pt-BR (`roster.home.players`, `roster.home.color`, `goals.0.scorer_id`, `home_score`, `400` JSON malformado). |
| `estatísticas contam gols e assistências` | `TestMatchStatsCountGoalsAndAssists` | Confere `/estatisticas` após `POST /partidas` com autor + assistência. |
| `oferece apito e buzzer grave como sons padrão da partida` | `TestMatchCreateDefaultSettingsSoundsWavContentTypeAndTeamColorsWithFallback` | Inclui `GET /sons/*.wav` (4 arquivos) com `Content-Type: audio/wav`. |
| `compartilha as cores de Meu time no cronômetro e usa azul e vermelho como fallback quando inválidas` | `TestMatchCreateDefaultSettingsSoundsWavContentTypeAndTeamColorsWithFallback` | Normalização com `teamcolors.AdjustForLightText` e fallback `#2563eb` / `#dc2626`. |
| `salva partida com tempo por período personalizado configurado no placar` | `TestMatchStoreSavesCustomPeriodMinutes` | `settings.minutes = 2`. |
| `aceita jogador renomeado no elenco salvo offline` | `TestMatchStoreAcceptsRenamedPlayerInOfflineRoster` | Elenco enviado offline mantém registro após rename do cadastro. |
| `não duplica uma partida reenviada com o mesmo uuid do cliente` | `TestMatchStoreDeduplicatesSameClientUUIDAcrossJSONInertiaAndHTML` | JSON (`201`→`200 duplicate:true`), Inertia (`409` + `X-Inertia-Location`), HTML (`302` + `Location`) e `client_uuid: null` sem deduplicar. |
| `a API JSON cria uma partida e reconhece o reenvio pelo uuid` | `TestMatchStoreDeduplicatesSameClientUUIDAcrossJSONInertiaAndHTML` | Estrutura `['id', 'url']` e ausência de `duplicate` no `201`. |
| `trata condição de corrida de client_uuid capturando UniqueConstraintViolationException` | `TestMatchStoreClientUUIDRaceConditionViaHook` + `TestMatchStoreConcurrentClientUUIDRace` | Seam determinístico (`matches.SetBeforeStoreTransactionHook`) + 16 goroutines concorrentes (`-race -count=20`). |
| `a API JSON informa erros de validação` | `TestMatchStoreRejectsInconsistentScoreSelfAssistAndValidationErrorsPtBR` | `422` JSON com mensagens pt-BR. |
| `dono exclui partida, gols e suas estatísticas` | `TestMatchDestroyDeletesMatchGoalsMatchPlayersAndUpdatesStatsAndProtectsCrossTenant` | Transação remove `goals`, `match_players` e `matches`; redirect `/partidas` com flash `"Partida excluída com sucesso."`; `/estatisticas` zera. |
| `não permite excluir partida de outra conta e visitante é redirecionado` | `TestMatchDestroyDeletesMatchGoalsMatchPlayersAndUpdatesStatsAndProtectsCrossTenant` | Outro tenant recebe `404` sem mutação; guest recebe `302 /login`. |
| `exibe a data da partida na listagem no fuso horário de exibição` | `TestMatchIndexFormatsDisplayTimezoneAndOrdersDesc` | UTC `2026-11-19T00:30:00Z` → `18/11/2026 21:30` e ordenação `finished_at desc, created_at desc`. |
| `calcula resumo de gols e assistências por jogador ordenado no detalhe da partida e trata casos-limite` | `TestMatchShowPlayerStatsOrderingEdgeCasesAndZeroGoals` | Empates (`Bravo > Alpha > Charlie`), `timeline.0.at` (`21:05:00`), `recorded_at` (`21:06`), autor removido (`"Jogador removido"`). |
| `partida sem gols retorna listas vazias no resumo de jogadores` | `TestMatchShowPlayerStatsOrderingEdgeCasesAndZeroGoals` | `goals=0`, `player_stats.home=[]`, `player_stats.away=[]`. |
| `aceita partida offline com jogador arquivado do próprio usuário mantendo vínculo e estatísticas` | `TestMatchStoreAcceptsOwnArchivedPlayerPreservingLinkAndStats` | Vínculo de `scorer_id`/`assist_id` arquivados mantido. |
| `aceita partida com id de jogador inexistente salvando nome do roster e ids nulos` | `TestMatchStoreAcceptsNonexistentPlayerIDWithNullIDAndRosterName` | `scorer_id=nil`/`assist_id=nil`, nomes vindos do `roster`. |
| `StoreMatchRequest religa automaticamente por nome único normalizado quando o id do roster foi excluído e recriado, mantendo null para nome ambíguo` | `TestMatchStoreRelinksByUniqueNormalizedNameAndLeavesAmbiguousNull` | `support/playernames` religa nome único e mantém `nil` para `"Pedro"` ambíguo. |
| `rejeita partida com id de jogador pertencente a outro usuário mesmo se arquivado` | `TestMatchStoreRejectsForeignPlayerIDActiveOrArchivedWith422Roster` | `422` no campo `roster` via `tenancy.HasForeignIDs`. |
| `exibe a tela autenticada de partidas pendentes` | `TestMatchPendingScreenRendersAuthenticated` | `GET /partidas/pendentes` (`matches.pending` antes de `{match}`) → `matches/Pending`. |
| *(Go extra — atomicidade TX)* | `TestMatchStoreTransactionAtomicityRollbackOnMidFailure` | Seam `matches.SetAfterMatchCreateInTxHook` injeta erro após insert da partida e prova rollback de `matches`, `goals` e `match_players`. |
| *(Go extra — payload realista)* | `TestMatchStoreLargeRealisticPayloadWithinBodyLimit` | 200 eventos de timeline + 30 gols = **23.065 bytes** (< 4 MiB, `Fields: 60000`), persiste os 30 gols. |

### Testes de `MatchTest.php` Pulados Explicitamente (Fase 7 — Fora do Escopo da Fase 5)

Os 4 testes de link público do `MatchTest.php` foram propositalmente postergados para a Fase 7 (`link-publico` e `/p/partidas/{token}`):
1. `dono ativa, reutiliza, regenera e desativa o link público da partida`
2. `convidado acessa a página pública da partida sem login com headers de privacidade e sem dados privados`
3. `página pública inclui Open Graph escapado e imagem PNG apenas para token ativo`
4. `rota pública retorna 404 para token inválido ou partida com link desativado e não permite mutações`

*(Mesmo critério aplica-se aos testes equivalentes de link público do cartão do jogador / OG em `StatsTest.php`, já previstos para as Fases 7/8.)*

### `tests/Feature/StatsTest.php` + `TenantIsolationTest.php`

| Origem PHP | Teste Go equivalente | Observações |
|---|---|---|
| `StatsTest`: `estatísticas somam gols e assistências e ordenam por pontos, gols, assistências e nome` | `TestStatsIndexSumsGoalsAssistsAndOrdersByPointsGoalsAssistsName` | |
| `StatsTest`: `desempata estatísticas com mesmos pontos por gols, assistências e nome em ordem alfabética` | `TestStatsIndexTiebreakersByGoalsAssistsAndAlphabeticalName` | |
| `StatsTest`: `caracterização: estatísticas agregam jogos, gols, assistências, pontos, jogadores arquivados, jogadores removidos e isolamento entre usuários` | `TestStatsIndexCharacterizationGamesGoalsAssistsArchivedRemovedBenchAndIsolation` | Inclui IDs negativos para órfãos/removidos. |
| `StatsTest`: `estatísticas agregam em SQL via goals e match_players sem carregar a tabela matches` | `TestStatsIndexAllPeriodAggregatesWithoutQueryingMatchesTable` | Verifica via `options.QueryListener` que `GET /estatisticas` (`period=all`) executa 0 queries com `FROM matches`. |
| `StatsTest`: `filtro mensal usa os limites UTC do fuso de exibição e a página do jogador respeita o período` | `TestStatsIndexMonthlyFilterRespectsDisplayTimezoneUTCBoundary` | Virada `02:59:59Z` vs `03:00:00Z` em `America/Sao_Paulo`. |
| `StatsTest`: `presença calcula frequência e sumidos a partir de match_players no período` | `TestStatsIndexAttendanceTabCalculatesFrequencyAndMissingPlayers` | `?aba=presenca`, exclui arquivados, confere `missing`. |
| `StatsTest`: `rejeita filtro de período inválido` / validação | `TestStatsIndexRejectsInvalidPeriodWith422` | *(Go extra — sem equivalente em `StatsTest.php`; PHP faz redirect 302 em período inválido)* |
| `support/playernames` unit tests | `support/playernames/playernames_test.go` | Normalização Unicode/NFD + acentos/espaços e unicidade/ambiguidade. |
| `TenantIsolationTest` (partidas & estatísticas) | `TestHttpTenantIsolationMatchesAndStats` + `TestTenantIsolation_{HockeyMatch,Goal,MatchPlayer}` + `TestTenancyDeleteWhereAndHasForeignIDs` | Inclui `client_uuid` duplicado entre tenants distintos criando duas partidas independentes. |

- **`MatchPlayersBackfill` não portado nesta fase (decisão documentada):** No PHP, `App\Support\MatchPlayersBackfill` é usado exclusivamente pela migration `2026_11_28_000004_backfill_match_players_from_matches_roster.php` e por testes legados; nenhuma rota ou serviço de runtime o invoca. Como a aplicação Go parte de esquema já com `match_players` populado em toda criação (`matches.Store`), não há dados legados de produção para migrar nesta fase.
- **`OrphanStatsRelinker` completo / migration de relink:** Permanece para a Fase 6; apenas as funções puras usadas em runtime por `Store` e `/estatisticas` (`NormalizeName`, `UniquePlayerMap`) foram extraídas para `app/support/playernames`.

---

## 2. Estratégia dos Testes de Concorrência (`client_uuid` por Tenant)

1. **`client_uuid` escopado por tenant:** A migration `2026_12_06_000001_scope_matches_client_uuid_unique_by_user.go` substituiu `matches_client_uuid_unique` global por `matches_user_id_client_uuid_unique` em `(user_id, client_uuid)`. O mesmo `client_uuid` enviado por dois usuários diferentes cria duas partidas independentes (`TestMatchStoreSameClientUUIDAcrossDifferentTenants`).
2. **Sem `RefreshDatabase` (`matches_concurrency_test.go`):** `laraveltest.RefreshDatabase` envolve o teste inteiro em uma única transação aberta, inviabilizando múltiplas transações concorrentes reais. Por isso, `newConcurrentTestClient` cria um app isolado sem `RefreshDatabase`:
   - **SQLite:** arquivo temporário dedicado em `t.TempDir()` (`WAL` + `_pragma=busy_timeout(5000)` + `_txlock=immediate` do driver `go.laravel.com/db/sqlite`) com `DB_MAX_CONNECTIONS=24`. Nota: o SQLite serializa escritas entre conexões (sem colisão física simultânea no `INSERT`), garantindo segurança sem `SQLITE_BUSY` nem toque ao `storage/database.sqlite` dev; a corrida física verdadeira de dois `INSERT`s simultâneos é exercitada no PostgreSQL e no teste determinístico por hook.
   - **PostgreSQL (`tests.DatabaseURL()`):** cria um banco temporário único (`hockey_race_<rand>`) com `DB_MAX_CONNECTIONS=24`, roda as migrations via `migrate --force` e executa `DROP DATABASE IF EXISTS ... WITH (FORCE)` no `t.Cleanup` (registrado antes de `laraveltest.New` para rodar após o fechamento do pool pela ordem LIFO).
3. **Barreira de largada (`N = 16`):** 16 goroutines autenticadas como o mesmo usuário disparam `POST /partidas` JSON simultaneamente com o mesmo `client_uuid`: exatamente **1** resposta `201 Created`, **15** respostas `200 OK` com `duplicate: true`, todas com exatamente o mesmo `id` e `url`, e `1` linha em `matches`, `1` em `goals`, `3` em `match_players`. Validado com `-race -count=20` em SQLite e PostgreSQL.

---

## 3. Guia E2E (`scripts/e2e.sh` e Playwright)

- **Execução:** `npm run test:e2e:all` (executa `bash scripts/e2e.sh`).
- **Configuração de browser:** `tests/Browser/chromePath.mjs` respeita `CHROME_PATH` e faz fallback para os binários locais (`/usr/bin/google-chrome-stable`, `/usr/bin/google-chrome`, `/usr/bin/chromium`, `/usr/bin/chromium-browser`, `/opt/google/chrome/chrome`).
- **Isolamento e segurança de timeout:** `scripts/e2e.sh` compila o binário Go em `/tmp/hockey-e2e.*`, gera `APP_KEY` e senha efêmera em tempo de execução (nunca usa senha fixa nem grava nada no workspace), faz seed `demo` em banco SQLite temporário copiado por script, sobe um servidor por script em porta livre e executa `smoke.mjs`, `recursos.mjs` e `offline.mjs` sob `timeout 240` por script (com limpeza garantida em `trap cleanup`).
- **Ajustes feitos nos specs Playwright (vs PHP `31ae9f0`, sem alterar a lógica de produção de `Create.vue`/`audioEngine.ts`/`draw/Index.vue`):**
  1. `smoke.mjs` e `recursos.mjs`: endpoint de sincronização atualizado para `POST /jogadores/presenca/sincronizar` (Fase 3) e uso de `resolveChromePath()` + `HOCKEY_DEMO_PASSWORD`.
  2. `smoke.mjs` (Web Audio): `audioEngine.ts` (desde o commit PHP `adb0343`) reproduz `.wav` via `AudioContext.decodeAudioData` + `createBufferSource().start()` quando há `AudioContext` ativo em vez de `new window.Audio()`. O `addInitScript` do `smoke.mjs` passou a instrumentar também `fetch('/sons/...')` + `decodeAudioData` + `createBufferSource().start()` mantendo `window.testBeeps` intacto; as esperas assíncronas de áudio (`waitForFunction`) passaram a aguardar a decodificação; o texto do botão durante a contagem pós-gol foi alinhado ao literal renderizado por `Create.vue:1352` (`"Pausar contagem"` em vez de `"Pausar"`); e a contagem de bipes do 2º gol mede o delta a partir de `beepsBeforeSecondGoal` (`>= 2 && <= 4`), evitando depender de 10 bipes acumulados após o `reload()` que suspende o `AudioContext`.
  3. `recursos.mjs` (drag-and-drop `/sorteio`): em `draw/Index.vue`, `data-player-id` fica no card externo e `.cursor-grab` no filho interno, e o viewport `390x844` posicionava o 1º card sob a barra inferior fixa sem scroll prévio; o teste agora lê `data-player-id` no card `[data-player-id]`, centraliza origem e destino (`scrollIntoView({ block: 'center' })`) e solta na extremidade inferior de `.min-h-20` dentro de `section[data-test="reservas"]`.
