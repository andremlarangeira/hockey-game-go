# Fase 4 — Mapa de Testes (Sorteio Equilibrado)

Referência de especificação: `origin/main` (`31ae9f0`) em `/home/andre/Documents/laravel/hockey-times`.
Todos os testes Go rodam em pacote puro (`app/draw`, `app/support/teamcolors`) e com `sqlite::memory:` via `laraveltest.RefreshDatabase` (`tests.New(t)`), além de revalidação completa contra um cluster PostgreSQL descartável em `/tmp`.

## Geração do Golden (`tests/testdata/balanced_draw_golden.json`)

- O arquivo `tests/testdata/balanced_draw_golden.json` contém **8 cenários** gerados a partir do **script PHP original** (`tests/Unit/balancedDrawFixture.php` em `31ae9f0`), rodado **uma única vez** numa cópia `git archive 31ae9f0` em `/tmp` com o `php` local e `vendor` copiado do checkout, sem rede e sem banco de dados:
  - Cenários #0–#4: os 5 cenários originais da Fase 4 (`n=14/15/11/16/20`).
  - Cenários #5–#7 (D2, reforço pós-revisão para matar sort instável e fixar 240 tentativas):
    - `#5`: `n=24`, todos os níveis `3.0`, `mode="players"`, `size=4`, `seed=4242`
    - `#6`: `n=24`, dois níveis (ids 1–12 → `2.0`, 13–24 → `4.0`), `mode="players"`, `size=4`, `seed=777`
    - `#7`: `n=25`, dois níveis (par `2.0`, ímpar `5.0`), `mode="teams"`, `size=4`, `seed=2026`
- A cópia temporária foi apagada após a geração; o golden foi mantido no repositório para validação cruzada entre Go (`draw/balanced_draw_golden_test.go`) e TypeScript (`tests/Unit/balancedDraw.test.mjs`).
- **PHP não é usado** em runtime, em testes unitários, em testes de feature ou em CI. `tests/Unit/balancedDrawFixture.php` não existe neste repositório.

## Testes PHP Portados (1:1)

### `tests/Unit/BalancedDrawTest.php` (9/9 casos)

| Caso PHP (`tests/Unit/BalancedDrawTest.php`) | Teste Go Equivalente | Observações / Adaptações |
|---|---|---|
| `o modo padrão respeita o tamanho e envia a sobra para reservas` | `draw/balanced_draw_test.go :: TestDefaultPlayersModeRespectsSizeAndSendsRemainderToReserves` | 18 jogadores, `mode="players"`, `size=4` → 4 equipes × 4, 2 reservas, 16 únicos, `max-min <= 3` |
| `o número de equipes é respeitado com diferença de no máximo um jogador` | `draw/balanced_draw_test.go :: TestTeamsModeRespectsTeamCountWithAtMostOnePlayerDifference` | 11 jogadores, `mode="teams"`, `size=3` → 3 equipes, 0 reservas, diferença de tamanho `<= 1`, 11 únicos |
| `rejeita uma equipe incompleta no modo por quantidade` | `draw/balanced_draw_test.go :: TestRejectsIncompleteTeamInTeamsMode` | 5 jogadores, `mode="teams"`, `size=4` → `draw.ErrInvalidArgument` |
| `cada presente aparece uma única vez entre equipes e reservas` | `draw/balanced_draw_test.go :: TestEveryPresentPlayerAppearsOnceAcrossTeamsAndReserves` | Table-driven: `[14,"players",4]`, `[18,"players",4]`, `[15,"teams",3]` |
| `sorteios repetidos têm grupos diferentes` | `draw/balanced_draw_test.go :: TestRepeatedDrawsProduceDifferentGroups` | Usa RNG padrão `crypto/rand` (`rnd=nil`) e verifica variação entre execuções |
| `apenas presentes participam e grupos inválidos são rejeitados` | `draw/balanced_draw_test.go :: TestOnlyPresentPlayersParticipateAndInvalidGroupsRejected` | Exclui `present=false` e valida todas as mensagens pt-BR de `InvalidArgumentError` (`<2` presentes, `mode` inválido, `size < 1`, `<2` equipes completas, `<2` ou `>8` ou `> len/2` equipes) |
| `usa as cores de Meu time nas duas primeiras equipes e mantém o restante da paleta sem duplicar` | `draw/balanced_draw_test.go :: TestUsesTeamColorsForFirstTwoTeamsWithoutDuplicatingPalette` | `#166534`/`#f59e0b` e deduplicação `#eab308`/`#16a34a` (`support/teamcolors/teamcolors_test.go :: TestDrawPalette` também testa case-insensitivity) |
| `usa azul e vermelho como fallback quando as cores não são informadas ou são inválidas` | `draw/balanced_draw_test.go :: TestFallsBackToBlueAndRedWhenColorsMissingOrInvalid` | Fallback `#2563eb` / `#dc2626` quando vazio ou inválido |
| `calcula texto legível por contraste e protege utilitários contra hex inválido` | `draw/balanced_draw_test.go :: TestTeamColorsReadableTextAndInvalidHexGuard` (+ `support/teamcolors/teamcolors_test.go :: TestReadableTextAndAdjustForLightText`) | Todos os 7 casos de `ReadableText` + `AdjustForLightText("invalida") == "#2563eb"` |

### `tests/Feature/DrawTest.php` (3/3 casos) + `PlayerTest` / `TenantIsolationTest`

| Caso PHP (`tests/Feature/DrawTest.php` / outros) | Teste Go Equivalente | Cobertura |
|---|---|---|
| `abrir o sorteio não cria equipes e retorna apenas jogadores presentes` | `tests/feature/draw_test.go :: TestDrawIndexReturnsOnlyPresentActivePlayersAndPropsContract` | Apenas ativos presentes ordenados por `name`, `level` float64, `photo_url`, `mode="players"`, `size=4`, `error` quando `<2` presentes, ausência de `result` |
| `sorteio por post retorna equipes e visitante é redirecionado` | `tests/feature/draw_test.go :: TestDrawStoreReturnsTeamsAndProtectsGuestRoutes` | Guest → `302 /login` (HTML) e `401` (JSON); `POST /sorteio` autenticado retorna 2 times com cores do usuário |
| `sorteio usa as cores customizadas de Meu time e cai para azul e vermelho quando inválidas` | `tests/feature/draw_test.go :: TestDrawStoreUsesCustomTeamColorsAndFallsBackWhenInvalid` | Cores customizadas `#0f766e`/`#eab308` e fallback `#2563eb`/`#dc2626` para inválidas |
| `PlayerTest :: jogador arquivado não aparece na lista de presença nem no sorteio` | `tests/feature/draw_test.go :: TestDrawExcludesArchivedAndAbsentPlayers` | Completa o item pendente da Fase 3 provando exclusão de arquivados e ausentes no `POST /sorteio` |
| `TenantIsolationTest` (sorteio) | `tests/feature/draw_test.go :: TestHttpTenantIsolationDraw` | Isolamento cross-tenant em `GET /sorteio` e `POST /sorteio` para A e B, ignorando `user_id`/`players`/`player_ids` forjados |

### Testes Adicionais Go e JS da Fase 4

| Arquivo :: Função | Cobertura |
|---|---|
| `draw/balanced_draw_golden_test.go :: TestBalancedDrawMatchesGoldenScenarios` | Valida os **8 cenários** do `tests/testdata/balanced_draw_golden.json` com LCG semeado (`state=(state*73+19)%1000003`): IDs, ordem, reservas, nomes, cores, `total`/`average` (`1e-9`) e serialização JSON (`"reserves":[]`) |
| `draw/balanced_draw_golden_test.go :: TestBalancedDrawGoldenIsSeedSensitive` | Prova que o teste do golden é discriminante alterando a semente (`seed+1`) |
| `draw/balanced_draw_golden_test.go :: TestBalancedDrawConsumesExpectedRndCalls` | Pina exatamente `drawAttempts=240` no cenário #5 (`n=24`, todos `3.0`, `mode="players"`, `size=4`, `seed=4242`): `240*((n-1)+participantCount)+(teamCount-1) = 11285` chamadas ao `rnd` |
| `draw/balanced_draw_test.go :: TestSeededDrawIsDeterministic` | Mesma semente produz saída idêntica |
| `draw/balanced_draw_test.go :: TestDrawDoesNotMutateInputPlayersSlice` | Garante imutabilidade do slice de entrada |
| `draw/balanced_draw_test.go :: TestCryptoRandomIntRespectsBounds` | Valida `crypto/rand` uniforme sem viés dentro de `[min, max]` e caso `min == max` |
| `draw/balanced_draw_test.go :: TestDrawPropagatesCryptoRandErrorWithoutPanic` | Garante retorno de `error` (sem `panic`) quando `crypto/rand` falha (D6) |
| `draw/balanced_draw_test.go :: TestDrawPackageHasNoLaravelImports` | AST check garantindo que `draw/` e `support/teamcolors/` não importam `go.laravel.com` |
| `support/teamcolors/teamcolors_test.go` + `support/teamcolors_test.go` | Cobertura unificada de `IsValidHex`, `NormalizeHex`, `AdjustForLightText` (`#2563eb`/`#dc2626` para usuário autenticado) e `ResolveTeamTheme` (visitante `#166534`/`#f59e0b`, D4) |
| `tests/feature/tenant_isolation_test.go :: TestTenancyFilterExposesNoWriteOrRawMethods` + `TestHandlersDoNotBypassTenancy` | G1: reflexão proibindo mutação/raw/`*model.Builder` em `tenancy.Filter[T]`, `WhereGroup` aninhado seguro e lint AST varrendo também `services/`, `jobs/`, `listeners/`, `commands/` e `bootstrap/` (com fixtures sintéticos) |
| `tests/feature/boot_config_test.go :: TestSuiteIsHermeticAgainstPollutedShellEnv` | D5: garante que `PUBLIC_DISK_ROOT`, `APP_NAME` e `DEMO_SEED_*` poluídos no shell são isolados via `laraveltest.Env` |
| `tests/feature/draw_test.go :: TestDrawStorePersistsSessionOnlyOnSuccess` | Sessão `draw_mode`/`draw_size` persiste após `200` e permanece inalterada em `422` |
| `tests/feature/draw_test.go :: TestDrawStoreValidationErrorsInPortuguese` | Erros `422` em pt-BR para `mode`/`size` inválidos, ausentes, não numéricos e limites de domínio (`errors.size`) |
| `tests/feature/draw_test.go :: TestDrawStoreMalformedJSONAndMultiFieldErrorsInPortuguese` | D7: `400` de JSON malformado e `422` multi-campo `(e mais 1 erro)` traduzidos para pt-BR no servidor |
| `tests/feature/draw_test.go :: TestDrawStoreCSRFProtection` | `419` sem token/origin ou `cross-site`, e `200` com `X-CSRF-TOKEN` |
| `tests/Unit/balancedDraw.test.mjs` | Valida `balancedDraw.ts` contra os **8 cenários** do `tests/testdata/balanced_draw_golden.json` e pina `240` tentativas (`11285` chamadas ao `rnd` no cenário #5), sem executar `php` |
| `tests/Unit/matchQueue.test.mjs` | Valida `extractHttpError` com respostas `419`, `429`, `401`, `422`, `400` JSON inválido e sufixos `(and N more error(s))` usadas por `draw/Index.vue` (D7) |

## Cobertura de Rotas

| Método & URI | Nome | Handler Go | Coberto por Teste(s) |
|---|---|---|---|
| `GET /sorteio` | `draw.index` | `handlers/draw.Index` | `TestDrawIndexReturnsOnlyPresentActivePlayersAndPropsContract`, `TestDrawStoreReturnsTeamsAndProtectsGuestRoutes`, `TestDrawStorePersistsSessionOnlyOnSuccess`, `TestHttpTenantIsolationDraw` |
| `POST /sorteio` | `draw.store` | `handlers/draw.Store` | `TestDrawStoreReturnsTeamsAndProtectsGuestRoutes`, `TestDrawStoreUsesCustomTeamColorsAndFallsBackWhenInvalid`, `TestDrawStorePersistsSessionOnlyOnSuccess`, `TestDrawStoreValidationErrorsInPortuguese`, `TestDrawStoreCSRFProtection`, `TestDrawExcludesArchivedAndAbsentPlayers`, `TestHttpTenantIsolationDraw` |
