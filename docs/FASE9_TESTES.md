# Fase 9 — Evidências de Testes e Mapa PHP → Go

Pacote puro implementado: [`championships/`](file:///home/andre/Documents/laravel/hockey-game-go/championships/enums.go) (stdlib apenas, verificado por AST + `go list` em `TestChampionshipsPackageOnlyImportsStdlib`) e teste de paridade em [`models/championship_enums_parity_test.go`](file:///home/andre/Documents/laravel/hockey-game-go/models/championship_enums_parity_test.go).

---

## 1. Mapa de Testes Portados (PHP → Go)

### 1.1 Testes Unitários (`tests/Unit/Championships/`) — **10/10 portados**

| Arquivo PHP | Caso PHP | Teste Go equivalente |
|---|---|---|
| `StandingsCalculatorTest.php` | `calcula P J V E D GP GC SG apenas de jogos finalizados ignorando agendados e em andamento` | [`TestStandingsCalculatorPHPUnitCases/calcula_P_J_V_E_D_GP_GC_SG_apenas_de_jogos_finalizados`](file:///home/andre/Documents/laravel/hockey-game-go/championships/standings_test.go) |
| `StandingsCalculatorTest.php` | `respeita pontuação configurável com vitória e derrota na prorrogação ou shootout sem somar shootout em GP/GC` | [`TestStandingsCalculatorPHPUnitCases/respeita_pontuacao_configuravel_com_OT_ou_shootout`](file:///home/andre/Documents/laravel/hockey-game-go/championships/standings_test.go) |
| `StandingsCalculatorTest.php` | `desempata empate múltiplo via mini-tabela de confronto direto com reaplicação recursiva nos sub-baldes` | [`TestStandingsCalculatorPHPUnitCases/desempata_empate_multiplo_via_mini_tabela_confronto_direto_recursivo`](file:///home/andre/Documents/laravel/hockey-game-go/championships/standings_test.go) |
| `StandingsCalculatorTest.php` | `aplica critérios de desempate na ordem configurada (saldo, gols pró, vitórias, menos gols contra)` | [`TestStandingsCalculatorPHPUnitCases/aplica_criterios_de_desempate_na_ordem_configurada`](file:///home/andre/Documents/laravel/hockey-game-go/championships/standings_test.go) |
| `StandingsCalculatorTest.php` | `sinaliza empate não resolvido e só aplica sorteio manual quando exatamente os mesmos times seguem empatados` | [`TestStandingsCalculatorPHPUnitCases/sinaliza_empate_nao_resolvido_e_so_aplica_sorteio_manual_exato`](file:///home/andre/Documents/laravel/hockey-game-go/championships/standings_test.go) |
| `StandingsCalculatorTest.php` | `classifica os melhores terceiros colocados entre os grupos quando extraBestQualifiers > 0` | [`TestStandingsCalculatorPHPUnitCases/classifica_os_melhores_terceiros_colocados_extraBestQualifiers`](file:///home/andre/Documents/laravel/hockey-game-go/championships/standings_test.go) |
| `BracketPlannerTest.php` | `gera chave de 4 classificados com cruzamento 1A x 2B e 1B x 2A mais 3RD e FINAL` | [`TestBracketPlannerPHPUnitCases/gera_chave_4_classificados_cruzamento_1Ax2B_1Bx2A_3RD_FINAL`](file:///home/andre/Documents/laravel/hockey-game-go/championships/bracket_test.go) |
| `BracketPlannerTest.php` | `gera chave de 8 classificados (4 grupos x 2) com quartas, semifinais, 3º lugar e final` | [`TestBracketPlannerPHPUnitCases/gera_chave_8_classificados_4_grupos_x2`](file:///home/andre/Documents/laravel/hockey-game-go/championships/bracket_test.go) |
| `BracketPlannerTest.php` | `arredonda para próxima potência de 2 e atribui byes aos melhores seeds evitando confronto do mesmo grupo` | [`TestBracketPlannerPHPUnitCases/byes_para_melhores_seeds_evitando_confronto_mesmo_grupo`](file:///home/andre/Documents/laravel/hockey-game-go/championships/bracket_test.go) |
| `BracketPlannerTest.php` | `rejeita tamanhos inválidos de chave ou empates pendentes com DomainException em português` | [`TestBracketPlannerPHPUnitCases/rejeita_tamanhos_invalidos_e_empate_pendente_em_portugues`](file:///home/andre/Documents/laravel/hockey-game-go/championships/bracket_test.go) |

### 1.2 Trechos Puros de Feature (`TournamentEngineLifecycleTest.php` e `ChampionshipHttpTest.php`)

| Origem PHP | Comportamento puro portado | Teste Go |
|---|---|---|
| `TournamentEngineLifecycleTest` (teste 4) | Mínimo de equipes `max(groupsCount*2, totalQualifiers)`, separação por potes (`seed_pot`), `BuildRoundRobinFixtures` turno/returno com `slot_key` `G-<group>-L<leg>-<min>-<max>` e mando invertido, idempotência (`NoOp`), trava de `redraw` com motivo obrigatório e bloqueio após jogo iniciar | [`TestGroupDrawPlanner`](file:///home/andre/Documents/laravel/hockey-game-go/championships/group_draw_test.go) |
| `TournamentEngineLifecycleTest` (testes 5 e 6) | `ComputeGameScores` (ignorando soft-deleted, shootout separado), `DecideWinner` (grupo empate vs obrigatório + mata-mata), `ValidateAndMergeTieResolution` (disjunto e sobreposto), `PlanReopenGame` (grupo `resetBracket`, bloqueio pós-mata-mata), `BuildSummary` (artilheiros, 1ª/2ª assistências, líderes de pontos, exclusão de shootout) | [`TestComputeGameScoresAndDecideWinner`](file:///home/andre/Documents/laravel/hockey-game-go/championships/lifecycle_pure_test.go), [`TestLifecyclePureAdvanceReopenCompleteAndSummary`](file:///home/andre/Documents/laravel/hockey-game-go/championships/lifecycle_pure_test.go) |
| `TournamentEngineLifecycleTest` (teste 7) & `ChampionshipHttpTest` (teste 1) | Avanço de vencedores/perdedores (`winner:<slot>` / `loser:<slot>`), `ResolveByes`, trava de reabertura de semifinal após início da final, `IsChampionshipComplete` aguardando `3RD` quando habilitado, reabertura da `FINAL` revertendo status e atualizando pódio | [`TestLifecyclePureAdvanceReopenCompleteAndSummary/six_qualifiers_byes_advance_reopen_locks_and_podium`](file:///home/andre/Documents/laravel/hockey-game-go/championships/lifecycle_pure_test.go) |
| Regras de `TournamentEngine::validateRules` + `generateBracket` | Todas as 6 mensagens de `validateRules` + todas as pré-condições puras de `generateBracket` (`draft`, eventos/jogos iniciados, grupos vazios, grupo pendente, empate no tier extra) | [`TestRulesValidationAndCoercion`](file:///home/andre/Documents/laravel/hockey-game-go/championships/lifecycle_pure_test.go), [`TestValidateBracketPreconditions`](file:///home/andre/Documents/laravel/hockey-game-go/championships/bracket_test.go) |
| Guardas extras / Go | `ValidateKnockoutSlots` (`ErrDuplicateSlotKey`, `ErrSelfPairing`, `ErrDuplicateKnockoutPairing`, `ErrTeamTwiceInRound`), identidade da classificação (`validateStandingsIdentity` em `BuildKnockoutSlots` e `ValidateBracketPreconditions` + seam `assembleBracket`), tetos de regras + `ValidateScoring` contra overflow, bool/fração estritos em `RulesFromMap`/`UnmarshalJSON`, `ValidateGames` em todas as entradas `[]Game` (`IsChampionshipComplete` retornando `(bool, error)`), fronteiras `64/65`, `16/17`, `32/33`, `A–Z`, sorteio (`g06`, `g08`, `g10`, `g09b`), `shootout_start` sem tentativa, `AdvanceKnockout` `ErrSelfPairing` | [`TestKnockoutIntegrityGuards`](file:///home/andre/Documents/laravel/hockey-game-go/championships/bracket_test.go), [`TestBuildKnockoutSlotsRejectsInconsistentStandingsIdentity`](file:///home/andre/Documents/laravel/hockey-game-go/championships/bracket_identity_test.go), [`TestAssembleBracketRunsKnockoutGuard`](file:///home/andre/Documents/laravel/hockey-game-go/championships/bracket_identity_test.go), [`TestAdvanceKnockoutRejectsSameWinnerAndLoserWithErrSelfPairing`](file:///home/andre/Documents/laravel/hockey-game-go/championships/bracket_identity_test.go), [`TestRulesBoundsAndScoringValidation`](file:///home/andre/Documents/laravel/hockey-game-go/championships/rules_validation_test.go), [`TestRulesStrictBoolAndIntegerFractionRejection`](file:///home/andre/Documents/laravel/hockey-game-go/championships/rules_validation_test.go), [`TestValidateGamesAndAllEntryPointsRejectInvalidGames`](file:///home/andre/Documents/laravel/hockey-game-go/championships/rules_validation_test.go), [`TestBoundaryLimitsAndRemainingMutants`](file:///home/andre/Documents/laravel/hockey-game-go/championships/rules_validation_test.go), [`TestGroupDrawPlannerBoundaryMutants`](file:///home/andre/Documents/laravel/hockey-game-go/championships/group_draw_test.go), [`TestStandingsCriteriaAndInputValidation`](file:///home/andre/Documents/laravel/hockey-game-go/championships/standings_test.go) |
| Paridade `models` | Todos os 8 enums (`IsValid`, `Label`, `IsKnockout`) e `DefaultChampionshipRules` JSON/ordem de chaves | [`models/championship_enums_parity_test.go`](file:///home/andre/Documents/laravel/hockey-game-go/models/championship_enums_parity_test.go) |

---

## 2. Paridade Golden com PHP Real (`origin/main` `31ae9f0`)

Gerador: `/home/andre/Documents/laravel/hockey-times-go-notes/fase9-golden/generate.php` executado sobre cópia descartável (`/tmp/hg9-php`, removida após geração) com `App\Championships\random_int` interceptado via LCG semeado (`(state*73 + 19) % 1000003`).

| Conjunto | Cenários | Tamanho | Resultado no Go |
|---|---|---|---|
| Commitado (`tests/testdata/championships_golden.json`) | **332** (`standings`: 130, `bracket`: 60, `round_robin`: 30, `seeded_draw`: 30, `podium`: 20, `rules_parse`: 40, `errors`: 22) | `1790.72 KB` (~1,75 MiB ≤ 2 MB) | **332 / 332 (100%)** |
| Grande (`/tmp/hg9-golden-big.json`, via `CHAMPIONSHIP_GOLDEN_BIG`) | **5.400** (`standings`: 2.400, `bracket`: 1.000, `round_robin`: 600, `seeded_draw`: 600, `podium`: 400, `rules_parse`: 400) | `34.60 MB` | **5.400 / 5.400 (100%)** |

Cobertura do conjunto commitado:
- `standings`: 1–8 grupos, 2–10 times/grupo, placares 0–3 forçando empates múltiplos, jogos `scheduled`/`live` ignorados, OT/shootout com `allow_group_overtime_or_shootout` true/false, pontuações customizáveis, permutações de `tie_break_order`, `manual_resolutions` válidas/parciais/múltiplas/obsoletas, `extra_best_qualifiers`, turno simples e duplo.
- `bracket`: todos os totais de classificados `2..16`, com e sem `has_third_place_match`, cruzamentos canônicos, byes, troca anti-mesmo-grupo e melhores extras.
- `round_robin`: `2..12` equipes, turno simples e duplo, códigos de grupo variados e IDs não sequenciais.
- `seeded_draw`: `1..8` grupos, `2..32` equipes, potes variados, validando sequência exata e contagem exata de chamadas ao `rnd`.
- `podium`: combinações de `FINAL` e `3RD` em `scheduled`/`live`/`finished`, vencedor casa/fora, sem 3º lugar e sem jogos.
- `rules_parse`: `snake_case`, `camelCase`, legado `group_tie_mode`, casts válidos, defaults e ordem exata das 19 chaves JSON.
- `errors`: todas as mensagens de erro pt-BR do PHP em `validateRules`, `BracketPlanner::buildKnockoutSlots` e `GroupDrawPlanner::validateExplicitGroups`.

---

## 3. Testes de Propriedade e Fuzz (`championships/fuzz_test.go`)

Cada fuzzer rodou por `20s` localmente após as correções (`0` falhas e `0` panics):

| Fuzzer | Tempo | Execuções | Total corpus | Propriedades verificadas |
|---|---|---|---|---|
| `FuzzRoundRobin` | 20 s | `1.192.922` | 51 | `(n-1)*legs` jogos por time; sem par repetido por turno; máx. 1 jogo/rodada por time; `n-1` ou `n` rodadas por turno; `slot_key` únicos ≤ 32 chars; determinismo |
| `FuzzStandings` | 20 s | `795.612` | 198 | Posições `1..n` em cada grupo; `len(rows)` completo; grupos de empate com ≥ 2 times; sem panic; determinismo |
| `FuzzBracket` | 20 s | `1.188.113` | 60 | Todo classificado aparece exatamente 1× na 1ª fase; número de fases = `log2(bracketSize)` (+ `3RD`); `slot_key` únicos; `ValidateKnockoutSlots` válido; determinismo |
| `FuzzBracketDuplicateTeams` | 20 s | `1.588.587` | 13 | Time repetido entre grupos / no grupo, `Position` ≤ 0 ou repetida, `TeamID` ≤ 0 (inclusive eliminados) e `GroupCode` divergente → sempre `ErrInvalidInput` e `slots == nil`, sem panic |
| `FuzzRulesJSON` | 21 s | `1.231.208` | 507 | Nunca panic em JSON hostil; round-trip `UnmarshalJSON -> MarshalJSON` determinístico |
| `FuzzAdvance` | 20 s | `988.658` | 22 | Vencedor avança para `winner:<slot>` e perdedor para `loser:<slot>`; `ValidateKnockoutSlots` válido durante toda a chave; determinismo |

---

## 4. Desvios Documentados (Go vs PHP)

1. **Tetos estruturais do motor (`64` equipes, `16` por grupo, código `A–Z`, `slot_key ≤ 32`):** o PHP não impõe teto de equipes inscritas ou por grupo; o Go impõe `MaxTeams = 64`, `MaxTeamsPerGroup = 16`, `group_code` em `^[A-Z]$` e `MaxSlotKeyLen = 32` (derivado da coluna `slot_key varchar(32)`). Na Fase 13 (import), validar `max(count(*))` e `distinct group_code` no banco legado antes de importar.
2. **Tetos superiores das regras + `ValidateScoring` no `Calculate`:** `Rules.Validate()` espelha os tetos do `UpdateChampionshipRulesRequest` do PHP: pontos `0..10` (`MaxPointsPerResult`), `period_minutes` `1..120`, `periods_count` `1..6`, `overtime_minutes` `1..60`, `rest_seconds` `0..3600` e `countdown_seconds` `0..120`. `StandingsCalculator.Calculate` executa `Rules.ValidateScoring()` na entrada (impedindo overflow silencioso de `int`, ex.: `points_win = MaxInt64-1`), sem chamar `Rules.Validate()` inteiro porque cenários do golden calculam classificação com totais de classificados fora de `2..16`.
3. **Bool estrito em `RulesFromMap`/`UnmarshalJSON`:** `(bool)"false" === true` no PHP é armadilha. O Go aceita apenas `bool`, `0`/`1` numérico e `"0"`/`"1"` (como a regra `boolean` do Laravel); qualquer outra string (`"false"`, `"true"`, `"no"`, `"on"`, `"2"`, `""`) ou número diferente de `0`/`1` retorna `*Error{Kind: KindInvalidRules}` contendo o nome do campo. Eventual dado legado com string de bool fora de `"0"`/`"1"` deverá ser normalizado no importador da Fase 13.
4. **Rejeição de frações em campos inteiros:** strings inteiras como `"5"` continuam aceitas como no PHP, mas frações (`5.5`, `"5.5"`, `"5.0"`) retornam `*Error{Kind: KindInvalidRules}` com o nome do campo em vez de truncar silenciosamente `(int)5.5 === 5`.
5. **Validação de identidade da classificação na entrada (`validateStandingsIdentity`) + `assembleBracket`:** `BuildKnockoutSlots` e `ValidateBracketPreconditions` validam `TeamID > 0` em todas as linhas (classificadas ou não), unicidade de `TeamID` entre grupos e dentro do grupo, `Position >= 1` única no grupo e `StandingRow.GroupCode` / `GroupStandings.GroupCode` igual à chave do mapa (`ErrInvalidInput`). `assembleBracket` mantém `ValidateKnockoutSlots` como última linha de defesa na montagem da chave.
6. **`ValidateGames` e `IsChampionshipComplete` retornando `(bool, error)`:** `ValidateGames` (fase e status válidos, IDs positivos quando presentes, `home != away`, `slot_key` e `group_code` válidos) é chamada na entrada de `StandingsCalculator.Calculate`, `ValidateBracketPreconditions`, `GroupDrawPlanner.PlanGroupDraw`, `IsChampionshipComplete`, `PlanReopenGame` e `BuildSummary`. `IsChampionshipComplete` passou a retornar `(bool, error)` para não ignorar jogos com fase inválida em silêncio. `PodiumResolver.Resolve(allGames []Game) Podium` mantém a assinatura sem erro por paridade direta com o PHP e com o golden (sendo precedida por `ValidateGames` quando chamada via `BuildSummary`).

---

## 5. O que Fica para a Fase 10 (Persistência, Tenancy, HTTP e UI)

Todo código que depende de banco, `db.Transaction`, `LockForUpdate`, `tenancy`, audit log, storage ou HTTP permaneceu fora da Fase 9 e será entregue na Fase 10 (e Fase 11 para ao vivo/público):

1. **Engine persistente + `db.Transaction` / `LockForUpdate` (`TournamentEngine`):**
   - `createChampionship`, `updateDetails`, `updateRules` (incluindo trava pós-sorteio)
   - `enrollTeam`, `updateTeam`, `removeTeam` (escudos raster, exclusão do arquivo antigo, bloqueio de remoção após jogos/eventos)
   - `addPlayer`, `updatePlayer`, `removePlayer` (bloqueio de remoção com eventos ativos não soft-deleted)
   - `drawGroups` (persistência de `group_code`/`group_draw_order`, criação dos `ChampionshipGame`s, reset em `redraw`, `ChampionshipAuditLog` `groups_drawn`/`groups_redrawn`)
   - `resolveTie` (persistência de `manual_tie_resolutions` + `tie_break_resolved` audit log)
   - `generateBracket` (upsert por `slot_key`, remoção de slots obsoletos, byes automáticos, `bracket_generated` audit log)
   - `scheduleGame`, `startGame`, `recordGoal`, `recordShootoutAttempt`, `removeEvent` (soft delete), `finishGame`, `reopenGame` (idempotência por `client_uuid`, `ChampionshipAuditLog` `game_finished`/`game_reopened`/`bracket_reset`/`event_removed`)
   - `summary` e `standings` lendo do DB via `tenancy`
2. **Controllers, FormRequests, Presenters, Rotas e Vue:**
   - `ChampionshipController`, `ChampionshipTeamController`, `ChampionshipPlayerController`, `ChampionshipStageController`, `ChampionshipGameController`
   - Rotas canônicas + aliases usados pelo frontend (`equipes`, `desempate`, `penaltis`, etc.)
   - Páginas `championships/Index.vue`, `Show.vue`, `Summary.vue` (+ tabs)
   - Migração opcional dos tipos em `models/` para aliases/conversores sobre `championships`
3. **Testes PHP pendentes de port para Fase 10:**
   - `tests/Feature/Championships/ChampionshipSchemaAndTenancyTest.php` (parte engine/HTTP/isolamento além da parte schema já coberta na Fase 2)
   - `tests/Feature/Championships/TournamentEngineLifecycleTest.php` (casos persistentes: testes 1, 2, 3 e partes de DB/audit/upload dos testes 4–8)
   - `tests/Feature/Championships/ChampionshipHttpTest.php` (testes HTTP 1–9: fluxo completo via HTTP, rejeição SVG, isolamento cross-tenant 404, 422/redirect de `ChampionshipException`, idempotência/corrida de `client_uuid`)
   - (`PublicChampionshipTest.php` + `GameLive` + `/p/campeonatos/{token}` pertencem à Fase 11)
