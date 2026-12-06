# Plano de Migração — Hockey Game (Laravel PHP → Laravel Go)

Referência principal: `/home/andre/Documents/laravel/hockey-times-go-notes/arquitetura-go.md` (base `origin/main` `31ae9f0`).
Docs do framework (`go.laravel.com v0.2.0`): `~/go/pkg/mod/go.laravel.com@v0.2.0/docs` (especialmente `~/go/pkg/mod/go.laravel.com@v0.2.0/docs/upgrade.md`).

## Fases (§9 da arquitetura)

| Status | # | Fase | Escopo / Áreas | Gate Objetivo |
|---|---|---|---|---|
| [x] | 0 | Scaffold + Vue + SQLite + shell estático | `laravel new --go` (`v0.2.0`, drivers `postgres` + `sqlite`), swap React→Vue (`2a12cbe`), `vite.config.ts` IPv4, `app.html` (PWA/meta/CSRF/fontes self-host + `OFL.txt`), frontend + `public/*` de `origin/main`, remoção de Wayfinder, `docs/`, `.gitignore` | `npm run build` + `types:check` ok; `go build/vet/test -race` ok; `~/.laravel/bin/laravel route:list` ok; curl `/up`, `/` e `/login` 200 com `<div id="app"` + assets 200; 8/9 `test:*` Node passam (`test:balanced-draw` fica pendente até a Fase 4 — depende de `php tests/Unit/balancedDrawFixture.php`) |
| [x] | 1 | Auth + tenancy + layout compartilhado | Migration users/sessions (com `logo_path`, `primary_color`, `secondary_color`; sem `jobs`), `User` + `UserView`, login/logout/registro (`REGISTRATION_ENABLED`, default `false`)/troca de senha, `rate` 5/min, Share (`auth.user`, `team`, `flash`, `canRegister`, `name`), `/sessao/estado`, redirects `home`/`dashboard`, `Error.vue`, `support/teamcolors` (`template.CSS`), `tenancy`, cookie `appearance` sem criptografia, placeholder `GET /jogadores` (Fase 3). **Sem** forgot/reset, mailer, fila, 2FA ou passkeys | Portar `AuthenticationTest`, `RegistrationTest`, `SecurityTest`, `AppearanceTest`, `TenantIsolationTest` (genérico + lint AST); teste de hash `$2y$` do PHP; CSRF; curl login com cookie jar + CSRF + 429 após 5 falhas + `REGISTRATION_ENABLED` on/off (`docs/FASE1_TESTES.md`) |
| [x] | 2 | Schema completo | 11 novas migrations consolidadas/portáveis (10 domínio + `player_relinks`; `public_token_hash`/`public_token_enc`/`public_enabled_at`), 12 models (+enums, `db.JSON` tipado, `crypt.Encrypted`, scopes, `UpdatableColumns()`), `tenancy.Update` com allowlist por model, 12 factories, seeder `demo` idempotente | `~/.laravel/bin/laravel migrate:fresh` + `migrate:status` em SQLite temporário e Postgres temporário; `go test -race -count=1 ./...` verde em SQLite `:memory:` e Postgres (uniques/FKs/cascade, `ChampionshipSchemaAndTenancyTest` 7/7, `TestTenantIsolation_*` 10/10 + meta-teste); teste-guarda do SQLite real (`docs/FASE2_TESTES.md`) |
| [x] | 3 | Time + Jogadores | `settings/Team` (logo), `players/Index`: CRUD, foto (`*web.Upload`, `PATCH` real sem `_method`, limite 6 MiB → 422), nível, arquivar/restaurar, presença, `presenca-all`, sync LWW transacional (`/jogadores/presenca/sincronizar`), `stats/Player` (SQL aggregates/paginações em `tenancy/player_stats.go`), redirects `/settings*`, `demoAccount` só no `/login` em local, `tenancy.Reader[T]` somente leitura + AST lint estendido, `rules` pt-BR | `PlayerTest` (9/9) + `TeamLogoTest` (3/3) + `TenantIsolationTest` (`/jogadores` + HTTP cross-tenant) + `StatsTest` (`showPlayer`); `multipart_method_test.go`; `upload_limits_test.go`; `TestTenancyReaderExposesNoWriteOrFilterMethods` + prova B2; `TestPublicDiskRootRejectedInProductionWithoutLeakingValue`; `TestSyncPresenceRollsBackTransactionOnMidBatchFailure`; `rg hockey123 resources public/build` e `rg _method` vazios; `go test -race` em SQLite e Postgres (`docs/FASE3_TESTES.md`) |
| [x] | 4 | Sorteio equilibrado | `app/draw` + `app/support/teamcolors` em Go puro (RNG injetável, `cryptoRandomInt` sem panic), `handlers/draw`, `tenancy.Filter[T]` (G1, fechando brecha do callback `build` + lint AST alargado), `teamcolors` unificado (D4), testes herméticos via `laraveltest.Env` (D5), tradução 400/422 pt-BR (D7), `balancedDraw.test.mjs` lendo golden JSON 8/8 sem PHP | `BalancedDrawTest` (9/9), `DrawTest` (3/3), `TestBalancedDrawMatchesGoldenScenarios` (8/8), `TestBalancedDrawConsumesExpectedRndCalls`, `TestTenancyFilterExposesNoWriteOrRawMethods`, `TestHttpTenantIsolationDraw`, `test:balanced-draw` (Node 8/8 + `rnd` count sem PHP), `TestSuiteIsHermeticAgainstPollutedShellEnv`, smoke curl `/sorteio`, `go test -race` em SQLite e Postgres (`docs/FASE4_TESTES.md`) |
| [ ] | 5 | Partida avulsa (placar) | Validação `StoreMatch` (roster/settings/gols/timeline), `matches`+`goals`+`match_players`, `client_uuid` idempotente (JSON 201/200 e `inertia.Location`), `matches/Create` | Portar `MatchTest` (inclui `origin/main`); teste de corrida de `client_uuid`; curl POST `/partidas` duplicado |
| [ ] | 6 | Histórico + estatísticas | `matches/Index\|Show\|Pending`, destroy, `StatsController` (ranking por período e aba presença), `OrphanStatsRelinker` *(nota: `stats/Player` e `PlayerStatsCalculator` já entregues na Fase 3)* | Portar `StatsTest` (ranking/aba presença/`OrphanStatsRelinker`); agregações SQL no SQLite; curl `/estatisticas?periodo=` |
| [ ] | 7 | Links públicos (partida/jogador) | Tokens (§8), 3 controllers de link (store/regenerate/destroy), páginas `public/matches\|players/Show`, OG via `head`, throttle 120/min, headers de privacidade | Testes: token válido/inválido/revogado → 200/404; não vaza campos privados; 121ª requisição → 429; curl página + `X-Robots-Tag` |
| [ ] | 8 | Imagens OG/cartão | `app/shareimage`, `go get golang.org/x/image`, fontes embutidas, rotas `/imagem.png` | Teste: PNG 1200×630 decodifica, headers `Cache-Control`/`nosniff`, nomes unicode/longos, cores inválidas → fallback; curl `-o` + `file` PNG; sem panic |
| [ ] | 9 | Campeonato — motor puro | Pacote `app/championships` sem framework: enums, `Rules` (JSON, defaults), `StandingsCalculator`, `BracketPlanner`, `GroupDrawPlanner`, `PodiumResolver`, round-robin `slot_key` determinístico | Portar `StandingsCalculatorTest`, `BracketPlannerTest` + goldens; table-driven; `go test -race`; sem importação de `go.laravel.com` |
| [ ] | 10 | Campeonato — persistência + CRUD + UI de gestão | Engine com `db.Transaction` (+`LockForUpdate`), CRUD campeonato/regras/equipes/elenco (+logos), sorteio de grupos, desempate manual, gerar mata-mata, audit log; páginas `championships/Index\|Show\|Summary` + tabs; rotas canônicas + aliases do front | Portar `TournamentEngineLifecycleTest`, `ChampionshipHttpTest`, `ChampionshipSchemaAndTenancyTest`; teste de isolamento por recurso; curl fluxo criar→times→sortear |
| [ ] | 11 | Jogo ao vivo + campeonato público | `showLive`, start/gol/pênaltis/remove event/finish/reopen/schedule com `client_uuid`, `championships/GameLive`, `PublicChampionship*` (resolver, presenter, 2 páginas, polling `only`) | Portar `PublicChampionshipTest` + casos de idempotência/concorrência; curl JSON `gols` duplicado → 1 evento; curl `/p/campeonatos/{token}` |
| [ ] | 12 | PWA e paridade offline | Ajustar `sw.js` (`VERSION`, URLs), servir manifest/offline/ícones/sons com MIME types corretos, `Cache-Control`, `public/build` | Node: `test:offline`, `test:match-queue`, `test:public-refresh`, `test:inertia-page`; Playwright `tests/Browser/offline.mjs` e `smoke.mjs` contra o app Go; checklist instalável |
| [ ] | 13 | Paridade, importador e endurecimento | Diff de rotas (`route:list` Go vs rotas PHP usadas pelo front), checklist dos ~127 testes PHP; comando `import:php` (SQLite/dump PHP + fotos + backfill/relink); limites de corpo, headers de segurança, `APP_URL`; doc de deploy | Contagens importado == origem; todos os testes do Anexo C equivalentes verdes; `go test -race ./...`; `route:list` sem rotas extras |

---

## Notas Técnicas para Fases Futuras

- **Framework `go.laravel.com v0.2.0` (`~/go/pkg/mod/go.laravel.com@v0.2.0/docs` e `upgrade.md`):**
  - Policies (`auth.Ability` / `auth.GuestAbility`) recebem `context.Context` como 1º parâmetro.
  - Channels (`channel.Private` / `channel.Presence`) são tipados com o usuário autenticado (`*models.User`).
- **Proxies confiáveis:** NÃO configurar `m.Proxies` (Cloud já confia nos proxies; `TRUSTED_PROXIES="*"` no `v0.2.0` só confia no peer imediato).
- **D8 (`_method` pendente para Fase 7/10) e D9 (Playwright):**
  - **D8:** `resources/js/components/championships/TeamsAndRostersTab.vue:117` ainda envia `_method: 'patch'` com `forceFormData: true`; migrar para `form.patch(..., { forceFormData: true })` real com teste de multipart ao implementar a Fase 7/10.
  - **D9:** A suíte Playwright E2E (`tests/Browser/{smoke,offline,recursos}.mjs` com `HOCKEY_DEMO_PASSWORD`) segue pendente para a Fase 12 / máquina com browser.
- **D10 (`balancedDraw` resolvido na Fase 4):** a fixture `balancedDraw` passou a usar `tests/testdata/balanced_draw_golden.json` (8 cenários, sem `balancedDrawFixture.php` nem runtime PHP) em Go (`draw/balanced_draw_golden_test.go`) e Node (`tests/Unit/balancedDraw.test.mjs`).
- **Fase 8 — Imagens OG:** gerar imagens OG com fontes TTF/OTF das mesmas famílias (`Barlow Condensed` / `Plus Jakarta Sans`), pois `opentype` não lê `.woff2`.
- **`tenancy.Update`:** allowlist de colunas por model implementada na Fase 2 (`tenancy.Updatable` / `UpdatableColumns()` + `ErrColumnNotAllowed`, bloqueando sempre `id`/`created_at`/`updated_at`, colunas de soft delete, colunas de link público `public_token_hash`/`public_token_enc`/`public_enabled_at`, `actor_user_id` e descartando `user_id`). Links públicos serão alterados apenas por caminho dedicado nas Fases 7/11.
- **`tests.DatabaseURL()`:** só aceita Postgres em `127.0.0.1`, `localhost` ou socket Unix (`?host=/...`); qualquer outro host ou URL inválida cai em `sqlite::memory:`.
- **Audit logs (`championship_audit_logs`):** insert-only na prática — `actor_user_id` é sempre forçado ao usuário autenticado em `tenancy.Create` (`ActorStamped`) e excluído de `UpdatableColumns()`; handlers futuros não devem expor Delete nem Update de conteúdo via `tenancy`.
- **Validação em handlers das fases 3+:** validar formato/tamanho de cores (`^#[0-9A-Fa-f]{6}$`), nomes e `slot_key`.
- **Motor do campeonato (Fases 9–10):** deve proteger contra duplicidade de pares do mata-mata (a unique `championship_games_unique_fixture` não cobre `group_code`/team IDs `NULL`).
- **Construtores obrigatórios (Fases 3+):** usar `models.NewPlayer(...)` e `models.NewMatchPlayer(...)` em handlers, factories e seeders (`Present` omite `db:",default"`, então struct zero grava `present=false`).
- **Cloud/prod:** configurar `SESSION_SECURE_COOKIE=true`.
- **REQUISITO das fases 2+:** todo model real ganha o próprio teste de isolamento cross-tenant (read, list, update, delete, `user_id` do input ignorado); senão o Gopher rejeita o commit.
- **Fase do sorteio (concluída na Fase 4):** `data.message` de `419`/`429` em `draw/Index.vue` mapeado para pt-BR via `extractHttpError` (`resources/js/lib/matchQueue.ts`).

---

## Decisões Pendentes para Andre (§10 da arquitetura)

1. **Pasta/nome:** `hockey-game-go` ok? *(usado na Fase 0 conforme instrução).*
2. **Banco de produção:** SQLite (1 instância, baixo custo, backup do arquivo) **ou** Postgres/MySQL (Laravel Cloud, escala)? Onde estão os dados reais hoje e deseja **importar**?
3. **Reset de senha:** descartar ou manter com **Resend + worker de fila** (não há SMTP em `go.laravel.com` `v0.2.0`)? Registro continua via `REGISTRATION_ENABLED` (desligado em produção)?
4. **Links públicos:** token cifrado + hash (recomendado), somente hash (URL só aparece ao criar/regenerar), ou plaintext?
5. **Fontes das imagens OG (`shareimage`):** Go fonts embutidas (v1) ou baixar TTF Barlow Condensed / Plus Jakarta Sans (OFL)? Incluir foto de jogador nas imagens do servidor?
6. **Hospedagem:** VPS/container próprio (1 binário) ou Laravel Cloud?
7. **Fontes da UI:** manter self-host em `public/fonts` (já aplicado na Fase 0) ou voltar para CDN Bunny?
8. **Goldens de paridade (Fases 9–10):** gerar a partir do PHP em uma cópia temporária (`git archive origin/main` + `composer install`)?
9. **Playwright e2e:** manter `tests/Browser/*.mjs` como gate (requer browser no host)?
10. **Rotas/aliases:** portar apenas as rotas/aliases efetivamente usadas pelo frontend (`origin/main`) ou todas as 93 rotas do PHP?
11. **Mensagens de validação:** centralizar traduções pt-BR em pacote `rules/` (recomendado) — algum glossário específico a seguir?
