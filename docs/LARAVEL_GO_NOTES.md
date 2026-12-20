# Laravel Go — Notas do Projeto (Hockey Game)

## Comandos Úteis

> **Importante:** Sempre usar `~/.laravel/bin/laravel`. O binário `laravel` presente no `PATH` é o CLI do Lerd (PHP/Podman), não o CLI do Laravel for Go.

### Desenvolvimento local
```shell
# Subir servidor Go + Vite (via ~/.laravel/bin/laravel)
~/.laravel/bin/laravel dev

# Listar rotas registradas
~/.laravel/bin/laravel route:list

# Rodar migrations no banco SQLite de dev (storage/database.sqlite)
~/.laravel/bin/laravel migrate

# Testar migrations portáveis em SQLite temporário
DATABASE_URL=sqlite:/tmp/hockey-check.sqlite ~/.laravel/bin/laravel migrate:fresh --force

# Rodar binário compilado em porta específica (ex.: 18080)
go build -o /tmp/hockey-game-go .
SERVER_HOST=127.0.0.1 SERVER_PORT=18080 /tmp/hockey-game-go
```

### Verificação e Testes
```shell
# Go
gofmt -l .
go build ./...
go vet ./...
go test -race -count=1 ./...

# Frontend
npm install
npm run build
npm run types:check      # vue-tsc --noEmit
npm run check            # vp check

# Testes unitários JS (Node, sem servidor)
npm run test:audio
npm run test:clock
npm run test:draw-storage
npm run test:balanced-draw
npm run test:offline
npm run test:match-queue
npm run test:match-save
npm run test:public-refresh
npm run test:inertia-page
```

---

## Regras e Convenções do Projeto (Fase 1+)

1. **Tenancy obrigatório (`app/tenancy`):**
   - `go.laravel.com` **não** possui global scope em models.
   - **Regra dura:** nenhum código fora de `tenancy/`, `models/`, `database/` (e `*_test.go`) deve chamar diretamente `model.FromRoute`, `model.FromRouteBy`, `model.Query`, `model.Find`, `model.FindMany`, `model.Exists`, `model.Update`, `model.Delete`, `model.Destroy`, `model.Save`, `model.Upsert`, `model.Increment`, `model.Related` ou `db.Table`, `db.Raw`, `db.Exec`, `db.Rows`, `db.SelectInto`, `db.SelectOneInto`. Todo acesso de domínio por `user_id` deve usar `tenancy.Query`, `tenancy.QueryWithTrashed`, `tenancy.Find`, `tenancy.FindByID`, `tenancy.Create`, `tenancy.Update`, `tenancy.UpdateWhere`, `tenancy.UpdateCurrentUser`, `tenancy.CurrentUserFresh`, `tenancy.Delete`, `tenancy.SoftDelete` ou `tenancy.Restore` (ou `.Scope(tenancy.Owned[T](userID))`).
   - `tenancy.Query[T](ctx, build)` envolve o callback `build` em `WhereGroup(...)` antes de aplicar `.WhereEq("user_id", userID)` e (quando `T` implementa `tenancy.SoftDeletes`) `.WhereNull(col)` fora do grupo (`AND`), evitando vazamento cross-tenant ou de registros deletados via `Or*` (`OrWhereEq`, etc.). Quando `build` é `nil`, aplica apenas os filtros externos (com `user_id = 0` se não autenticado).
   - Rotas públicas e rotinas de manutenção não usam mais o marcador `// tenancy:public` (proibido pelo lint desde a Fase 7); toda leitura pública por token ou varredura administrativa passa por APIs tipadas em `app/tenancy/` (`ForEachTenant`, `ResolvePublicMatch`, `ResolvePublicPlayer`).
   - O teste AST `TestHandlersDoNotBypassTenancy` em `tests/feature/tenant_isolation_test.go` varre todo o repositório (exceto `tenancy/`, `models/`, `database/` e `*_test.go`) e falha automaticamente se algum arquivo violar esta regra (inclusive arquivos que importam apenas `go.laravel.com/db` sem `go.laravel.com/model`).

2. **Autenticação e Registro:**
   - `auth.Session[models.User]{}` + `auth.Validate` / `auth.Login` / `auth.Logout` / `auth.UpdatePassword`.
   - `hash.Check` valida `$2y$`, `$2a$` e `$2b$` (compatível com hashes PHP existentes).
   - Login usa throttle de 5 falhas/min por `email|ip` (`rate.Check` antes, `rate.Hit` apenas na falha, `rate.Clear` no sucesso), retornando `429` + header `Retry-After` + `errors.email` em pt-BR (`rules.TooManyLoginAttempts` com segundos interpolados) após 5 falhas — compatível com visitas `X-Inertia: true` (`useForm`) e JSON.
   - Política de senha centralizada em `rules.PasswordRules()` (usada em `handlers/registrations` e `handlers/security`): em `APP_ENV=production` exige mínimo de 12 caracteres, letras, maiúsculas/minúsculas, números e símbolos; fora de produção exige mínimo de 8 caracteres.
   - **LACUNA:** checagem `"uncompromised"` (Have I Been Pwned / equivalente do PHP) **NÃO** é feita — não há chamada externa nesta fase.
   - Registro (`/register`) fica atrás de `REGISTRATION_ENABLED` (`env.Bool`, default `false`). Quando desligado, `GET/POST /register` não são registrados (`404`) e `canRegister` compartilhado é `false`.
   - Sem rotas de forgot/reset de senha, sem mailer, sem fila, sem 2FA/passkeys.
   - **Script `dev` (`package.json`):** o processo `queue` (`dev:queue` / `queue:work`) foi removido de `"dev"` porque a Fase 1 usa `QUEUE_CONNECTION=sync` sem tabela `jobs` nem fila assíncrona (rodar `queue:work` fazia o worker consultar `jobs` no SQLite e poluir o log com `SQL logic error: no such table: jobs`).

3. **Validação pt-BR (`rules/`):**
   - Regras reutilizáveis com mensagens em pt-BR centralizadas em `rules/messages.go` (`.Message(...)` + `.Label(...)`).
   - `inertia.Middleware` mantém `AllErrors: false` (1ª mensagem por campo em `errors.field` e JSON `{message, errors}` em `422`), compatível com `useForm` do frontend.

4. **Shared Props, Cores do Time e `Error.vue`:**
   - `bootstrap.share` expõe `name`, `canRegister`, `auth.user` (`models.PresentUser` com `logo_url`, sem `password`/`remember_token`), `flash.success` (lido da sessão para manter compatibilidade com `AppLayout.vue`), `team` (`null` para guest) e `status`.
   - `support.ResolveTeamTheme` valida cores com `^#[0-9A-Fa-f]{6}$`, aplica `AdjustForLightText` (contraste WCAG >= 4.5 com `#ffffff`) e só converte para `template.CSS` após validação — evitando `ZgotmplZ` e injeção em `<style>` no `resources/views/app.html`.
   - `resources/js/pages/Error.vue` usa `AuthLayout` em `resources/js/app.ts` (não `AppLayout`, pois `AppLayout.vue` lê `team.primary_color` e quebraria para guests em `404`).

5. **Appearance (`appearance` cookie):**
   - `middleware.EncryptCookies{Except: []string{"appearance"}}` mantém o cookie legível por JS e pelo servidor.
   - `attachRootViewData` (registrado **depois** de `inertia.Middleware`) lê `appearance` (`light|dark|system`, default `system`) e passa via `inertia.ViewData` para `app.html` aplicar a classe `dark` no `<html>`.

---

## Regras e Convenções da Fase 2 (Schema, Models, Tenancy, Seeders)

1. **Migrations consolidadas e portáveis (SQLite e PostgreSQL):**
   - `database/migrations/` usa exclusivamente o schema builder (`go.laravel.com/schema`), sem SQL cru/dialeto, forward-only (sem `down` no `go.laravel.com v0.2.0`; reconstrução local via `migrate:fresh`, conforme `docs/migrations.md`).
   - 11 novas migrations além das 2 da Fase 1 (`users`/`sessions` e `cache`/`cache_locks`): `players`, `matches`, `goals`, `match_players`, `championships`, `championship_teams`, `championship_players`, `championship_games`, `championship_game_events`, `championship_audit_logs`, `player_relinks` (apenas schema de log de `OrphanStatsRelinker::ensureLogTable()`, sem lógica de backfill/relink que fica para a Fase 6).
   - Nenhuma tabela `jobs`, `job_batches`, `failed_jobs`, `passkeys`, `password_reset_tokens` ou colunas `two_factor_*`.
   - Todos os nomes de índices e constraints têm `<= 63` caracteres (limite de identificador do PostgreSQL).

2. **Links públicos (desvio intencional do PHP conforme §8):**
   - Em `players`, `matches` e `championships`, no lugar de `public_token` em claro do PHP, o schema usa `public_token_hash` (`char(64)` nullable `UNIQUE`), `public_token_enc` (`text` nullable, model `crypt.Encrypted[string]` cifrado com `APP_KEY`) e `public_enabled_at` (`timestamp` nullable). Todos com `json:"-"` nos structs e **fora** de `UpdatableColumns()` (atualizados apenas por caminho dedicado em fases futuras).

3. **Models, Enums, JSON tipado, Construtores e Scopes (`models/`):**
   - 12 models cobrindo `users`, as 10 tabelas de domínio e `player_relinks`: `User`, `Player`, `HockeyMatch` (`TableName() == "matches"`), `Goal`, `MatchPlayer`, `Championship`, `ChampionshipTeam`, `ChampionshipPlayer`, `ChampionshipGame`, `ChampionshipGameEvent`, `ChampionshipAuditLog`, `PlayerRelink`.
   - `db.JSON[T]` com structs tipados (`MatchSettings`, `MatchRoster`, `TimelineEvent`, `ChampionshipRules`, `ManualTieResolutions`, `AuditSnapshot`) compatíveis com os casts PHP (ex.: `sounds: []` / `manual_tie_resolutions: []` / `level` numérico ou string).
   - **Armadilha `db:",default"` em booleanos com default `true` e Construtores obrigatórios:** `model.Create` omite campos com `db:",default"` quando estão em zero value (`false`). Por isso `Player.Present` e `MatchPlayer.Present` **não** levam `db:",default"` (a coluna mantém `.Default(true)` no banco, mas um struct zero `Player{}` grava `present=false`). Sempre usar `models.NewPlayer(...)` e `models.NewMatchPlayer(...)` (já aplicados em factories e seeder, obrigatórios nos handlers futuros).
   - **Índice de `goals(match_id)`:** `create_goals_table` declara explicitamente `table.Index("match_id").Name("goals_match_id_index")` (portável em SQLite e PostgreSQL).
   - **Soft delete automático em `tenancy` (`championship_game_events`):** LACUNA confirmada na `v0.2.0` — `table.SoftDeletes()` cria apenas a coluna `deleted_at` e não há global scope nativo. Em `app/tenancy`, models que implementam `tenancy.SoftDeletes` (`ChampionshipGameEvent` -> `"deleted_at"`) recebem filtro automático `WhereNull(col)` no nível externo de `Query`, `Find`, `FindByID`, `Update` e `Delete`. `tenancy.Delete` executa `UPDATE deleted_at = date.Now(ctx)` (relógio do framework; linha já deletada retorna 0); `tenancy.SoftDelete` é alias explícito; `tenancy.QueryWithTrashed` inclui deletados apenas do tenant atual; `tenancy.Restore` zera `deleted_at` apenas do tenant atual e apenas se deletado. Hard delete de models `SoftDeletes` não é exposto por `tenancy`. O scope `ChampionshipGameEvent.WithoutDeleted` (e `models.WithoutDeletedEvents`) segue aplicado nas relações `Championship.Events` e `ChampionshipGame.Events` (`ChampionshipGame.AllEvents` mantém acesso sem filtro).

4. **`tenancy.Update`, `TenantRefs` e `ActorStamped` (`tenancy/tenancy.go`):**
   - `tenancy.Update[T Updatable]` exige `UpdatableColumns() []string` por model.
   - `user_id` nos `values` é descartado em silêncio; `id`, `created_at`, `updated_at`, `deleted_at` (em `SoftDeletes`), colunas de link público (`public_token_hash`/`public_token_enc`/`public_enabled_at`), `actor_user_id` e qualquer coluna fora da allowlist retornam `tenancy.ErrColumnNotAllowed`.
   - **FKs cross-tenant (`tenancy.TenantRefs`):** todo model tenant-owned com colunas `*_id` (exceto `user_id` e `ChampionshipAuditLog.actor_user_id`) implementa `TenantRefs() map[string]string` (`Goal`, `MatchPlayer`, `ChampionshipTeam`, `ChampionshipPlayer`, `ChampionshipGame`, `ChampionshipGameEvent`, `ChampionshipAuditLog`). Em `tenancy.Create` e `tenancy.Update`, cada coluna não-nula do mapa é validada dentro de `db.Transaction` contra a tabela alvo com `user_id = atual` (e `deleted_at IS NULL` quando a tabela alvo usa soft delete — **decisão:** referenciar registro soft-deleted retorna `tenancy.ErrCrossTenantReference` e nada é gravado).
   - **`ChampionshipAuditLog.ActorUserID` (`tenancy.ActorStamped`):** sempre forçado para o usuário autenticado em `tenancy.Create` (ignorando input forjado) e removido de `UpdatableColumns()` (audit logs são insert-only).
   - Todo novo model com `user_id` deve implementar `OwnedResource` + `Updatable` (+ `TenantRefs` quando possuir FKs), ganhar `TestTenantIsolation_<Model>` usando `runTenantIsolationSuite` e entrar em `tenantIsolationRegistry` (garantido pelo meta-teste `TestAllTenantOwnedTablesHaveIsolationTests` com `nonTenantTables` justificado e validação AST via `go/parser`, mais `TestAllTenantOwnedTablesHaveTenantRefs`).

5. **Seeder demo seguro (`database/seeders/demo.go`):**
   - Seeder `demo` (`WithoutEvents: true`), idempotente: bloqueado em `APP_ENV=production` com `ErrDemoSeederDisabledInProduction` salvo `DEMO_SEED_ALLOW=true`; usa `DEMO_SEED_PASSWORD` se definido ou gera senha aleatória via `crypto/rand` (nunca senha fixa); só imprime a senha gerada quando `APP_ENV=local` (silencioso em qualquer outro ambiente). Cria o time `Hockey da Vila` (`demo@naquadra.test`) e 12 jogadores via `models.NewPlayer` (10 presentes, 2 ausentes) sem rodar automaticamente em testes.

6. **Guard de banco de teste (`tests/tests.go`):**
   - `tests.DatabaseURL()` só aceita `DATABASE_URL` PostgreSQL apontando para `127.0.0.1`, `localhost` ou socket Unix (`?host=/...`); qualquer host remoto, `hostaddr` não-loopback ou URL inválida cai em `sqlite::memory:`.

6. **Verificação em PostgreSQL (Fase 2):**
   - Testado contra cluster PostgreSQL temporário descartável (`/tmp/hockey_go_pg`, porta `55432`, auth `trust`, removido após o teste): `migrate --force`, `migrate:status`, `migrate:fresh --force`, `db:seed demo --force` (2x idempotente) e `go test -race -count=1 ./...` (todos os pacotes verdes, incluindo `app/tests/feature`).
   - Ajuste descoberto pelo Postgres: `TestRootHTMLTeamColorsNeverEmitZgotmplZOrXSS` (Fase 1) inseria string > 7 chars em `users.primary_color`/`secondary_color` (`varchar(7)`), o que o SQLite aceitava mas o Postgres rejeitava (`SQLSTATE 22001`). Ajustado para payloads inválidos `<= 7` chars (`red;}` / `blue;}`).

---

## Armadilhas Descobertas e Lacunas das Docs (`go.laravel.com v0.4.0`)

1. **`laravel` no `PATH` é o Lerd:**
   - `which laravel` aponta para o Lerd. Usar sempre `~/.laravel/bin/laravel` para `new`, `dev`, `migrate`, `route:list`, etc.

2. **Versão oficial do framework (`go.laravel.com v0.4.0`):**
   - `routes/channels.go` usa assinatura tipada `func(_ *web.Request, _ *models.User) (bool, error)` e policies (`auth.Ability` / `auth.GuestAbility`) recebem `context.Context` como 1º parâmetro (`upgrade.md`).
   - `models.User` implementa `auth.Authenticatable` (`AuthIdentifier`, `AuthPassword`, `AuthRememberToken` com value receivers, exigido a partir da `v0.3.0`).
   - Métodos de fábrica/relacionamento movem o nome da relação para o último argumento (ex.: `.For(target, "user")` na `v0.4.0`).
   - NÃO configurar `m.Proxies` (`TRUSTED_PROXIES="*"` confia apenas no peer imediato; o Cloud já confia nos proxies da plataforma).

3. **Vite em `127.0.0.1` (evitar tela branca por `[::1]`):**
   - `server.host: '127.0.0.1'` e `server.hmr.host: '127.0.0.1'` em `vite.config.ts`.

4. **Drivers (`postgres` + `sqlite`), dev vs `:memory:` em testes:**
   - `Drivers: []db.Driver{postgres.Driver, sqlite.Driver}` em `bootstrap/app.go`.
   - `.env` / `.env.example` usam `DATABASE_URL=sqlite:storage/database.sqlite`, `SESSION_DRIVER=database`, `CACHE_STORE=database`, `QUEUE_CONNECTION=sync`, `REGISTRATION_ENABLED=false`.
   - `tests/tests.go` sobrescreve `DATABASE_URL: "sqlite::memory:"`, `SESSION_DRIVER: "memory"`, `CACHE_STORE: "memory"`, `REGISTRATION_ENABLED: "false"` e usa `laraveltest.RefreshDatabase`.

5. **Ordem de middleware para `inertia.ViewData` (LACUNA nas docs):**
   - `docs/inertia.md` exemplifica `inertia.ViewData(r, ...)` apenas dentro de handlers. Para preencher `ViewData` globalmente em middleware (como `appearance` e `--team-*`), o middleware precisa ser registrado **após** `inertia.Middleware` em `m.Web.Append(...)`; caso contrário `inertia.ViewData` dá panic por não encontrar o estado do Inertia no contexto.

6. **Assinatura de `rate.Hit` vs `rate.Check`/`rate.Attempt` (LACUNA nas docs):**
   - `rate.Check` e `rate.Attempt` retornam `(rate.Quota, error)`, enquanto `rate.Hit(ctx, key, limit)` retorna apenas `error` (`rate/rate.go`).

7. **CSRF + `webtest` + `403` (`X-CSRF-Error: token-mismatch`) em Inertia:**
   - `ValidateCSRFToken` libera requisições com `Sec-Fetch-Site: same-origin` sem token e valida `_token` / `X-CSRF-TOKEN` / `X-XSRF-TOKEN` nos demais casos (`middleware/csrf.go`), rejeitando falhas com `403 Forbidden`, `middleware.ErrCSRFTokenMismatch` e header `X-CSRF-Error: token-mismatch` (substituindo o antigo `419` desde a `v0.3.0`).
   - `webtest.New` envia `Sec-Fetch-Site: same-origin` por padrão; testes de rejeição CSRF precisam sobrescrever `WithHeader("Sec-Fetch-Site", "")` ou `"cross-site"`.
   - `Errors: web.Errors{Respond: finishError}` redireciona visitas `X-Inertia` com `errors.Is(err, middleware.ErrCSRFTokenMismatch)` usando `303 See Other` + flash `status` (`inertia.md#expired-pages`), sem capturar outros `403` de autorização.

8. **Sem i18n/locale nem global scope nas docs (`go.laravel.com v0.4.0`):**
   - Não há sistema de tradução global para mensagens de validação (`rules/messages.go` resolve manualmente) nem global scope em `model` (`app/tenancy` + AST test resolvem).
   - `2FA` e `passkeys` não existem nas docs da `v0.4.0` e não entram no port.

9. **Ajustes no frontend legado:**
   - `resources/js/layouts/auth/AuthSimpleLayout.vue` adaptado na Fase 0 (`href="/"` e `/logo.png`).
   - `resources/js/pages/Error.vue` adicionado na Fase 1 usando `AuthLayout` em `resources/js/app.ts`.
   - `tests/Unit/balancedDraw.test.mjs` (`npm run test:balanced-draw`) passa nos testes JS locais até executar `php tests/Unit/balancedDrawFixture.php` (pendente até a Fase 4); os outros 8 scripts `tests/Unit/*.mjs` passam 100% sem PHP/servidor.

---

## Regras e Convenções da Fase 3 (Time, Jogadores, Presença, Storage e Perfil do Jogador)

1. **Storage, `PUBLIC_DISK_ROOT` e Upload (`MEDIA_DISK`, `FILESYSTEM_DISK`, Cloud):**
   - Por padrão `services.MediaDiskName(ctx)` lê `MEDIA_DISK` (default `"public"` → `LocalDisk{Root: "storage/app/public", Mount: "/storage", Public: true}`).
   - `bootstrap/app.go` suporta `PUBLIC_DISK_ROOT` apenas fora de `APP_ENV=production` (para smoke tests/ambientes efêmeros). Quando `APP_ENV=production` e `PUBLIC_DISK_ROOT` está definido, `publicDiskRootGuard` **recusa o boot** com erro claro sem imprimir o valor configurado (**D6**).
   - Em Laravel Cloud com bucket público anexado, configure `MEDIA_DISK=<nome-do-bucket-publico>` (ou `FILESYSTEM_DISK` / `AWS_BUCKET` para S3 compatível); `models.User.LogoURL`, `models.Player.PhotoURL` e `models.ChampionshipTeam.LogoURL` resolvem URLs dinamicamente via `storage.Use(services.MediaDiskName(ctx)).URL(ctx, path)`.
   - Uploads usam `*web.Upload` validados com `rules.Image()`, `rules.Mimes("jpg", "jpeg", "png", "webp")` e `rules.FileMaxKB(4096)` (4 MB), gravados via `Store` em `jogadores/<user_id>` e `logos/<user_id>` com nome aleatório (nunca usando o filename do cliente). Ao trocar ou remover foto/logo, o arquivo antigo é apagado após persistir no banco.
   - **Limite de corpo nas 3 rotas de upload (D8):** `POST /jogadores`, `PUT|PATCH /jogadores/{player}` e `PATCH /time` definem `.Limits(web.Limits{Body: 6 << 20, Uploads: 6 << 20})` (6 MiB). Acima disso (tanto na validação do handler quanto em `Errors.Render`), o `413` do framework é convertido para erro de validação **422** em pt-BR no campo `photo` ou `logo` (`rules.FileTooLargeMessage`), evitando páginas `413` cruas e garantindo paridade com o PHP.

2. **`tenancy.Reader[T]`, `UpdateWhere` e `UpdateCurrentUser` (B2 & D2):**
   - **B2 (`Reader[T]` somente leitura):** `tenancy.Query` e `tenancy.QueryWithTrashed` retornam `*tenancy.Reader[T]` (sem expor `*model.Builder`, `*db.Query`, `Update`, `Delete`, `ForceDelete`, `Upsert`, `Increment`, `Decrement`, `Insert`, `Create`, `Where*`, `OrWhere*`, `Raw*`). Filtros adicionais entram apenas no callback `build` dentro de `WhereGroup`; métodos permitidos em `Reader` são apenas de leitura (`Select`, `OrderBy`, `OrderByDesc`, `Limit`, `Offset`, `With`, `WithCount`, `Get`, `First`, `Count`, `Exists`, `Paginate`). O lint AST `TestHandlersDoNotBypassTenancy` também proíbe chamadas de método `.Update`/`.Delete`/`.ForceDelete`/`.Upsert`/`.Increment`/`.Decrement`/`.Insert`/`.Create` em builders/readers fora de `tenancy/`, `models/`, `database/` e `*_test.go`.
   - `tenancy.UpdateWhere[T]` envolve a condição do caller em `WhereGroup` antes de aplicar `user_id`, soft delete, `UpdatableColumns()` e `TenantRefs` — usado na presença em massa (`POST /presenca`).
   - `tenancy.UpdateCurrentUser` aceita apenas `"name"`, `"email"`, `"primary_color"`, `"secondary_color"` e `"logo_path"` (`ErrColumnNotAllowed` no restante) e executa `model.Query[models.User]().WhereEq("id", user.ID).Update(ctx, safe)` diretamente no banco (**D2**). Os handlers `team.Edit`/`Update` usam `models.CurrentUser(r)` (fresco via sessão em produção); testes com `ActingAs` recarregam o `User` antes de reusá-lo entre requests.

3. **Jogadores, `present` obrigatório, Presença e Sync Transacional (D1 & D3):**
   - `PlayerInput.Present` é `bool` com `rules.Required()` (**D1**): requisições sem o campo `present` falham com `422` em pt-BR (alinhado ao `PlayerRequest` do PHP; a UI sempre envia `present`). Nos constructors/seeders/factories em Go, criação direta continua usando `models.NewPlayer(...)` (default `Present: true`).
   - `DELETE /jogadores/{player}` e `PATCH|POST /jogadores/{player}/arquivar` arquivam (`archived_at`, `present=false`, `presence_changed_at`), preservando o arquivo de foto no bucket; `PATCH|POST /jogadores/{player}/restaurar` limpa `archived_at`. Jogadores arquivados são ignorados por `presenca`, `presenca-all` e `presenca/sincronizar`.
   - Parâmetros de rota explícitos em português/domínio (`{player}` + `.Where("player", routing.Number)`), com `/jogadores/presenca/sincronizar` registrado antes de rotas parametrizadas.
   - **D3:** `POST /jogadores/presenca/sincronizar` executa todo o lote dentro de `db.Transaction` (atomicidade em falha parcial e menor número de fsyncs), aplicando LWW com `After` estrito em `presence_changed_at` e idempotência. Não existe tabela separada de histórico de presença na tela `/jogadores` no PHP (a aba de presença fica em `/estatisticas?aba=presenca` na Fase 6).

4. **`stats/Player` e `PlayerStatsCalculator` com SQL escopado (D7):**
   - `tenancy/player_stats.go` (`ReadPlayerCardAggregates`, `PaginatePlayerMatches`, `ReadPlayerTrendEntries`) executa contagens/somas agregadas em SQL por tenant e período, pagina as partidas em SQL (`LIMIT/OFFSET`, 12/página, buscando gols só dos IDs da página) e seleciona apenas colunas necessárias (`matches.id`, `finished_at`, `started_at`, `created_at`, scores, `roster`, sem `settings`/`timeline`), evitando carregar todo o histórico do tenant em memória.
   - `handlers/stats.ShowPlayer` lê `availableYears` via `tenancy.Query[models.HockeyMatch](r, nil).Select("finished_at", "started_at", "created_at")` e usa as funções puras de `support/playerstats.go` (`ParsePeriod`, `FormatPlayerCardStats`, `BuildPlayerTrendFromEntries`, `ExtractAvailableYears`) com `APP_DISPLAY_TIMEZONE` (`America/Sao_Paulo`, `time/tzdata` embutido).

5. **Demo Account apenas no `/login` em local (`handlers/sessions` & `.env.example`, D4 & D5):**
   - **D4:** `demoAccount` foi removido do `Share` global (`bootstrap/app.go`) e é enviado exclusivamente pelos handlers de `auth/Login` (`sessions.Create` e `tooManyLoginAttempts` 429), e **somente** quando `APP_ENV=local` (`password` incluída apenas se `DEMO_SEED_PASSWORD` estiver definido). Em `testing`/`production` e em rotas autenticadas (`/jogadores`, `/time`, etc.), `demoAccount` nunca é incluído.
   - **D5:** `.env.example` documenta `DEMO_SEED_PASSWORD=` (vazio) e `DEMO_SEED_ALLOW=false` com aviso explícito para uso apenas em dev local.
   - `tests/Browser/{smoke,offline,recursos}.mjs` leem `HOCKEY_DEMO_PASSWORD` (falhando com erro claro se ausente) e `HOCKEY_DEMO_EMAIL` (default `demo@naquadra.test`). Nenhuma senha fixa existe em `resources/` ou `public/build/`.

6. **Multipart sem `_method`, Lacunas e Desvios Deliberados (B1 & D9):**
   - **B1 (`PATCH` real com `forceFormData: true`):** Os formulários `resources/js/pages/players/Index.vue` e `resources/js/pages/settings/Team.vue` usam `form.patch(url, { forceFormData: true })` diretamente (sem `form.transform` nem `_method`). Motivo (`middleware/spoofing.go` da `v0.2.0`): `SpoofMethods` só espia os primeiros 64 KiB do body e interrompe a leitura no primeiro campo de arquivo — qualquer `_method` após arquivo retorna `405 Method Not Allowed` (preferiu-se `PATCH` real em vez de workaround de ordem; caso um cliente exija `POST`, usar `?_method=PATCH` na query string).
   - **LACUNA/Desvio — `rule.Image()` rejeita SVG:** Por segurança (prevenção de XSS), `go.laravel.com/validation/rule.Image` não aceita SVG; `settings/Team.vue` já restringia o `<input>` para PNG/JPEG/WEBP.
   - **Desvio deliberado (D9) — E-mail do time em lowercase:** `team.UpdateTeamInput` aplica `transform:"lowercase"` no campo `email` (o PHP preservava maiúsculas informadas pelo usuário), mantendo consistência com `Login` e `Register`.
   - **Paridade PHP `PlayerRequest` (`1..5` vs UI `0.5`):** O backend PHP (`app/Http/Requests/PlayerRequest.php`) valida `level` em `between:1,5` com `multiple_of:0.5` (apesar de `StarRating.vue` exibir botão `0.5`); o handler Go mantém a paridade 1:1 `1..5`.

---

## Regras e Convenções da Fase 4 (Sorteio Equilibrado)

1. **Pacote puro `app/draw` + `app/support/teamcolors`:**
   - `draw/` e `support/teamcolors/` não importam `go.laravel.com` nem `app/models` (verificado por AST em `TestDrawPackageHasNoLaravelImports`).
   - **D4 (`teamcolors` unificado):** A lógica pura de cores (`IsValidHex`, `NormalizeHex`, `DrawPalette`, `Contrast`, `ReadableText`, `AdjustForLightText`, defaults `#2563eb` / `#dc2626`) vive exclusivamente em `support/teamcolors/`. Os wrappers duplicados foram removidos de `support/teamcolors.go`, mantendo apenas `SafeCSSColor`, `ResolveTeamTheme`, `TeamTheme` e os defaults de coluna/visitante (`DefaultPrimary=#166534`, `DefaultSecondary=#f59e0b`, `DefaultPrimaryText`). Em `ResolveTeamTheme`, visitante usa `#166534`/`#f59e0b`, enquanto usuário autenticado normaliza contra `teamcolors.DefaultPrimary`/`DefaultSecondary` e aplica `teamcolors.AdjustForLightText` no primário (paridade 1:1 com `HandleInertiaRequests` do PHP).
   - **D6 (`cryptoRandomInt` sem panic):** `draw.Draw` recebe `rnd func(min, max int) int`; quando `nil`, `cryptoRandomInt` retorna `(int, error)` via `crypto/rand.Int` (sem viés de módulo e sem `panic`), propagando qualquer erro de leitura de entropia. Observação de performance medida na revisão: com ~1000 jogadores presentes, `POST /sorteio` leva ~0,26 s (240 tentativas em `crypto/rand`, sem teto igual ao PHP).
   - **D3 (`average` e arredondamento):** O Go usa `math.Round((total/float64(len(teamPlayers)))*100) / 100`. O PHP 8.5 arredonda pelo valor exato do double e pode divergir se a soma não for representável em binário (níveis fora do passo `0,5`, ex.: `12.459999999999999 / 4`). Como o domínio validado exige passo `0,5` (`rules.MultipleOf(0.5)`), houve 0 divergências em 2500 cenários diferenciais; se no futuro houver níveis legados fora do passo `0,5`, arredondar por representação decimal exata.
   - A ordenação dos participantes usa `slices.SortStableFunc` para preservar exatamente a ordem de empates do `arsort` (PHP 8+) e `Array.prototype.sort` (TypeScript), garantindo paridade exata nos **8 cenários** do golden (`tests/testdata/balanced_draw_golden.json`) e no `npm run test:balanced-draw` (sem PHP), com `240` tentativas pinadas por contagem de chamadas ao `rnd`.

2. **G1 — `tenancy.Filter[T]` somente-filtro e lint AST alargado:**
   - `tenancy.Builder[T]` foi removido (`tenancy/tenancy.go`). Os callbacks `build` de `tenancy.Query`, `tenancy.QueryWithTrashed` e `tenancy.UpdateWhere` (bem como `tenancy.Owned`) agora recebem exclusivamente `*tenancy.Filter[T]` — um wrapper somente de predicado (`Where*`, `OrWhere*`, `WhereIn`, `WhereNotIn`, `WhereNull`, `WhereNotNull`, `WhereBetween`, `WhereLike`, `WhereNotLike`, `WhereGroup`, `OrWhereGroup`), onde `WhereGroup`/`OrWhereGroup` aninhados também recebem `*tenancy.Filter[T]`.
   - `tenancy.Filter[T]` não expõe `Update`, `Delete`, `ForceDelete`, `Upsert*`, `Increment`, `Decrement`, `Insert*`, `Create`, `Raw*` nem retorna `*model.Builder`/`*db.Query` (verificado por reflexão em `TestTenancyFilterExposesNoWriteOrRawMethods`), tornando impossível por compilação mutar linhas sem escopo dentro do callback `build`.
   - Para evitar ciclo de importação (`tenancy` importa `models`), `ActivePlayers` e `ArchivedPlayers` foram movidos de `models/player.go` para `tenancy/tenancy.go` (`func(*tenancy.Filter[models.Player]) *tenancy.Filter[models.Player]`). Escopos de relação invocados pelo framework com `*model.Builder` (ex.: `ChampionshipGameEvent.WithoutDeleted`) permanecem em `models/`.
   - `TestHandlersDoNotBypassTenancy` agora verifica explicitamente a cobertura do walk sobre `handlers/`, `services/`, `jobs/`, `listeners/`, `commands/` e `bootstrap/` (excluindo `tenancy/`, `models/`, `database/` e `*_test.go`), além de testar fixtures sintéticos em todos esses diretórios.

3. **D5 & D7 — Hermeticidade dos testes e mensagens 400/422 em pt-BR:**
   - **D5 (`laraveltest.Env`):** `tests.New` (e os helpers de isolamento) definem por padrão `APP_NAME="Hockey Game"`, `PUBLIC_DISK_ROOT=""`, `DEMO_SEED_ALLOW=""` e `DEMO_SEED_PASSWORD=""`, e os testes de produção/seed/demo/registro explicitam essas chaves para rodar sem `.env` local e imunes a variáveis exportadas no shell.
   - **D7 (400 / 422 pt-BR):** Em `bootstrap/app.go` (`renderError`), requisições `ExpectsJSON()` com corpo JSON inválido (`400`, `"The request body is not valid JSON."` / `"The request body must be valid JSON."`) retornam `rules.InvalidJSONBodyMessage` em pt-BR, e `*web.InputError` (`422`) formata `message` em pt-BR com `(e mais 1 erro)` / `(e mais N erros)`. No frontend (`resources/js/lib/matchQueue.ts`), `extractHttpError` também traduz `"The request body is not valid JSON."` (e variantes) e sufixos `(and N more error(s))` para pt-BR, evitando vazamento de inglês caso alguma resposta venha do renderer padrão.

4. **`handlers/draw`, sessão e CSRF (`403`)/`429` no frontend:**
   - `GET /sorteio` (`draw.Index`) e `POST /sorteio` (`draw.Store`) leem apenas jogadores ativos (`archived_at IS NULL`) e `present = true` do tenant via `tenancy.Query`, ordenados por `name`.
   - `draw.Store` valida `mode` (`required`, `in:players,teams`) e `size` (`required`, `between:1,30`) com mensagens pt-BR (`rules.In`, `rules.BetweenInt`), devolve `422` em `errors.size` para `draw.InvalidArgumentError`, e grava `draw_mode`/`draw_size` na sessão apenas em caso de sucesso (`r.Session().Value[T]` / `r.Session().Put`).
   - No frontend (`resources/js/pages/draw/Index.vue`), o `fetch('/sorteio')` envia `credentials: 'same-origin'` e prioriza o cookie `XSRF-TOKEN` em `X-XSRF-TOKEN` (com fallback para `<meta name="csrf-token">` em `X-CSRF-TOKEN`), evitando token desatualizado na meta tag após navegação SPA de login. Respostas `403` de CSRF (identificadas por `X-CSRF-Error: token-mismatch` ou mensagem CSRF, distintas de `403` de autorização), `429`, `400` e `422` são mapeadas para mensagens pt-BR reutilizando `extractHttpError` e `isCsrfTokenMismatch` de `resources/js/lib/matchQueue.ts`.

---

## Regras e Convenções da Fase 5 (Partida Avulsa, Estatísticas e Residuais R1/R2)

1. **`client_uuid` único por tenant:**
   - A migration `database/migrations/2026_12_06_000001_scope_matches_client_uuid_unique_by_user.go` substitui `matches_client_uuid_unique` global por `matches_user_id_client_uuid_unique` em `(user_id, client_uuid)` usando `schema.Alter` portável em SQLite e PostgreSQL. Dois usuários distintos podem enviar o mesmo `client_uuid` e criam partidas independentes; `client_uuid = NULL` permanece permitido e nunca deduplica.
   - Em `handlers/matches/matches.go` (`Store`), o fluxo faz lookup inicial via `tenancy.Query`, abre `db.Transaction` criando `HockeyMatch`, `Goal`s e `MatchPlayer`s (`models.NewMatchPlayer`, `present = true`) atomically via `tenancy.Create` (com `TenantRefs`), e em caso de `db.FailureOf(txErr) == db.UniqueViolation` reconsulta **fora** da transação abortada (obrigatório no PostgreSQL) para retornar `200 OK` `{id, url, duplicate: true}` (JSON) ou `inertia.Location(url)`.
   - Seams de teste exportados: `matches.SetBeforeStoreTransactionHook` e `matches.SetAfterMatchCreateInTxHook` permitem testar deterministicamente a condição de corrida do `client_uuid` e o rollback atômico em falha parcial da transação.

2. **Novas primitivas em `tenancy/` e pacote puro `support/playernames`:**
   - `tenancy/tenancy.go`: adicionados `DeleteWhere[T]` (exclusão escopada por tenant via `*tenancy.Filter[T]`, respeitando `SoftDeletes`) para remoção transacional em `matches.Destroy`, e `HasForeignIDs[T]` (checa com `QueryWithTrashed` se há IDs pertencentes a outro tenant mesmo se arquivados/soft-deleted).
   - `tenancy/player_stats.go`: adicionados `CountGoalsByMatchID`, `ReadTeamRankingAggregates` (sem consultar `matches` quando `period=all`), `ReadTeamAttendanceAggregates` (com `parseDBTimestamp` compatível com `string` no SQLite e `time.Time` no PostgreSQL) e `ReadAvailableYearTimestamps`.
   - `support/playernames`: pacote Go puro (sem imports de `go.laravel.com`) portando `NormalizeName` (NFD + remoção de diacríticos + colapso de espaços + lowercase) e `UniquePlayerMap` (id quando nome único no elenco do usuário, ausente quando ambíguo) para religação automática em `matches.Store` e deduplicação de órfãos em `stats.Index`.
   - **LACUNA — ausência de `GroupByRaw` e perda de `WithCount` em `Reader.Select`:** `db.Query.GroupBy` envolve a expressão como identificador (`d.column(...)`) e não há `GroupByRaw` no `v0.2.0`; as consultas agregam pelas colunas brutas (`goals.scorer_name`, `goals.assist_name`, `match_players.player_name`) e normalizam/agrupam em memória via `playernames.NormalizeName`. Da mesma forma, `Reader.Select(...)` sobrescreve `WithCount`, resolvido em `matches.Index` via `tenancy.CountGoalsByMatchID`.

3. **Contrato HTTP, MIME `.wav`, Limites de Corpo/Campos e Omissões Deliberadas:**
   - **URL absoluta em `Store`:** `urls.Route(r, "matches.show", "match", id)` produz a URL absoluta usada tanto no JSON `{id, url}` (`matchQueue.ts`) quanto no `inertia.Location(url)` (`409` + `X-Inertia-Location` para requisições Inertia; `302` + `Location` para HTML).
   - **MIME `.wav`:** Em Linux, `/etc/mime.types` mapeia `.wav` como `audio/x-wav`; `bootstrap/app.go` (`init()`) chama `mime.AddExtensionType(".wav", "audio/wav")` para servir os 4 `.wav` de `public/sons/` com `Content-Type: audio/wav`.
   - **Limites em `POST /partidas` (`routes/web.go`):** `matchStoreLimits` configura `web.Limits{Body: 4 << 20, Fields: 22000}` e `StoreMatchInput.Timeline` limita `rules.MaxItems(2000)` (reduzido de 3000 na Fase 7 após a revisão da Fase 6 mostrar que eventos reais com `details` de 1 chave usam 7 campos/evento: `2000×7 + 500×11 + 1237 = 20737 < 22000`; acima de `MaxItems(2000)` → `422` pt-BR, acima de `Fields: 22000` → `413 Request Entity Too Large`).
   - **`web/bind.go` e `UnmarshalJSON`:** `r.Validate` usa decodificação própria por reflexão e ignora `json.Unmarshaler`; por isso `MatchSettingsInput.Sounds` é tipado como `any` e validado manualmente em `parseAndValidateSounds` para aceitar objeto `{start, end, rest_end}` ou slice vazio `[]` igual ao PHP.
   - **Desvios intencionais do PHP (documentados na Fase 6):**
     - `client_uuid` único **por usuário** `(user_id, client_uuid)` (no PHP é global).
     - Ordenação de `"missing"` (`/estatisticas?aba=presenca`) é **cronológica** (nunca jogou primeiro, depois mais antiga, desempate por nome lowercase / nome / `id`), corrigindo o bug do PHP que ordenava a string formatada `d/m/Y H:i` lexicograficamente.
     - `days_since` aplica clamp `>= 0` (evita valores negativos por diferença de relógio/fuso).
     - Parâmetro `?period` inválido (`?period=year` sem `year`, `?period=invalido`, etc.) retorna **422** em pt-BR (o PHP redireciona `302`).
     - `support/playernames.NormalizeName`: porta os mapeamentos latinos de `voku/portable-ascii` (incluindo turco `ı`/`İ`, holandês `Ĳ`/`ĳ`, `ß`/`ẞ`, `Æ`/`æ`, `Ø`/`ø`, `Œ`/`œ`, `Ł`/`ł`, `Đ`/`đ`, `Ð`/`ð`, `Þ`/`þ`, ligaduras e ordinais — 52/52 dos casos latinos batem 1:1 com `Str::ascii`) e **mantém** runas não-latinas sem mapeamento ASCII em minúsculas (cirílico, grego, árabe, CJK, emoji), evitando que nomes não-latinos colapsem para `""` (no PHP, `Str::ascii` translitera cirílico/grego/árabe e remove CJK/emoji).
     - Ordenação determinística e regra de exibição de órfãos: consultas e ordenações em `tenancy/player_stats.go`, `handlers/stats/{index,player}.go` e `handlers/matches/presenter.go` aplicam desempate determinístico em Go (`strings.ToLower` + `strings.Compare` + `id` / `jersey_number`) para neutralizar diferenças de collation (`SQLite BINARY` vs `PostgreSQL locale`) e `GROUP BY` sem ordem no PG; quando um jogador órfão aparece com múltiplas grafias que normalizam para a mesma chave (ex.: `"andré"`, `"André"`, `"ANDRÉ"`), o nome exibido no ranking é sempre a menor grafia lexicográfica trimmed.

4. **Residuais R1 e R2:**
   - **R1:** `draw/balanced_draw_golden_test.go` (`TestBalancedDrawConsumesExpectedRndCalls`) pina explicitamente o literal `240` (`drawAttempts != 240` + `wantCalls`), comprovado falhando quando alterado para `239` em cópia descartável.
   - **R2:** `database/seeders/demo.go` semeia todos os 16 jogadores do `DatabaseSeeder.php` (14 presentes + 2 ausentes nos índices 13 e 15), só imprime senha em `APP_ENV=local` quando ela é gerada aleatoriamente (nunca quando vem de `DEMO_SEED_PASSWORD`), `tests/Browser/chromePath.mjs` resolve `CHROME_PATH` com fallback local, `scripts/e2e.sh` + `npm run test:e2e:all` rodam `smoke.mjs` (5 bipes exatos de 880 Hz após saída de `contagem-gol`), `recursos.mjs` e `offline.mjs` com build real de produção, banco/diretórios efêmeros em `/tmp` e `timeout 240` por script (`docs/FASE5_TESTES.md`).

---

## Regras e Convenções da Fase 6 (Isolamento de Agregados, Relinker e Backfill Legado)

1. **Meta-teste AST de agregados/escritas em `tenancy/` (`tests/feature/tenancy_aggregates_isolation_test.go`):**
   - `TestAllTenancyAggregatesHaveCrossTenantTests` usa `go/parser` sobre `tenancy/*.go` (excluindo `*_test.go`) e exige que toda função exportada que não esteja na lista fechada `tenancyCorePrimitives` possua uma entrada em `tenancyAggregateIsolationRegistry` apontando para um teste `TestCrossTenantAggregate_*` sem `t.Skip` que invoque a função e valide isolamento entre dois tenants.
   - Todas as 7 funções de `tenancy/player_stats.go` (`ReadPlayerCardAggregates`, `PaginatePlayerMatches`, `ReadPlayerTrendEntries`, `CountGoalsByMatchID`, `ReadTeamRankingAggregates`, `ReadTeamAttendanceAggregates`, `ReadAvailableYearTimestamps`) e as 4 de `tenancy/maintenance.go` (`InsertPlayerRelinks`, `ReadPlayerRelinksForCurrentUser`, `DeletePlayerRelinksForCurrentUser`, `InsertMatchPlayersOrIgnore`) estão registradas e cobertas.
   - **Filtros redundantes pelo invariante I1 (`tenancy/player_stats.go`):** as 7 cláusulas `user_id` nos joins entre `matches` e `match_players`/`goals` (linhas ~80, 81, 128, 182, 183, 275, 276) são mantidas como defesa em profundidade contra dado legado sob o invariante `child.user_id = matches.user_id`; mutantes de linha única que removem apenas um lado do join são equivalentes com dados consistentes (enquanto a remoção em par é morta por `TestCrossTenantAggregate_PlayerStats`).

2. **Manutenção multi-tenant (`services/maintenance/` + `tenancy/maintenance.go`):**
   - `services/maintenance/orphan_relinker.go` (`RelinkOrphanPlayerStats`, `RollbackOrphanPlayerStatsRelink`, e `*ForCurrentUser`) e `services/maintenance/match_players_backfill.go` (`BackfillMatchPlayers`, `BackfillMatchPlayersForCurrentUser`) vivem em subpacote de `services/` (sujeito ao AST lint `TestHandlersDoNotBypassTenancy`) para evitar ciclo de importação `database/migrations -> services -> models -> services`.
   - Na Fase 6 a enumeração de IDs usava `model.Query[models.User]()` com `// tenancy:public`; na Fase 7 esse marcador foi **totalmente eliminado** do repositório e substituído por `tenancy.ForEachTenant`.
   - **Comandos explícitos e migrations `000002`/`000003` NO-OP (Fase 7):** As rotinas de manutenção agora são expostas como comandos CLI (`maintenance:backfill-match-players` e `maintenance:relink-orphans [--rollback]`) registrados em `commands/commands.go`. As migrations `2026_12_06_000002_backfill_match_players_from_matches_roster` e `2026_12_06_000003_relink_orphan_player_stats` permanecem registradas em `migrations.go` como NO-OP explícitos para preservar o histórico de ordem.

---

## Regras e Convenções da Fase 7 (Links Públicos, Manutenção e Endurecimentos)

1. **`tenancy.ForEachTenant` e proibição absoluta de marcador de escape público:**
   - `tenancy/maintenance.go` expõe `ForEachTenant(ctx, fn)` lendo apenas `users.id` via `db.Table("users").Select("id").OrderBy("id")` (para determinismo de log e erro) e passando `auth.WithUser(ctx, &models.User{ID: id})` para cada tenant (parando no 1º erro).
   - **Dois lints separados em `tests/feature/tenant_isolation_test.go`:**
     - `TestHandlersDoNotBypassTenancy` (AST): continua isentando `tenancy/`, `models/` e `database/` (onde o acesso cru é o objetivo).
     - `TestForbiddenTenancyMarkerAbsentRepoWide` (texto cru): varre **todo** `.go` do repositório, incluindo `*_test.go`, `tenancy/`, `models/`, `database/` e `tests/` (pulando apenas diretórios iniciados por `.`, `node_modules`, `vendor` e `storage`), falhando com `arquivo:linha` se encontrar o marcador proibido.

2. **Tokens públicos e resolvers tipados (`tenancy/public_links.go`):**
   - Tokens de 40 caracteres `[A-Za-z0-9]` gerados via `crypto/rand.Int` (sem viés de módulo).
   - **Helper único de escrita (`updatePublicLinkColumns[T]`):** recusa qualquer coluna fora de `{public_token_hash, public_token_enc, public_enabled_at}` (`ErrColumnNotAllowed`) e aplica sempre `WhereEq("id", id).WhereEq("user_id", currentUser)`; `Enable*`, `Regenerate*` e `Disable*` escrevem exclusivamente por ele. As colunas de link público seguem bloqueadas em `tenancy.Update` / `UpdatableColumns()`.
   - `Enable*` reutiliza o token existente **apenas** quando o link já está ativo (`public_enabled_at IS NOT NULL`); após `Disable*` (que zera as 3 colunas `public_token_hash`, `public_token_enc` e `public_enabled_at`) ou quando `public_enabled_at` está `NULL`, reativar gera obrigatoriamente um token novo (sem ressuscitar o link antigo). `Regenerate*` garante token novo diferente e invalida o anterior.
   - **Portão único SQL nos resolvers (`ResolvePublicMatch`, `ResolvePublicPlayer`):** validam tamanho (40) e charset `[A-Za-z0-9]` antes da consulta, resolvem pelo filtro SQL `public_token_hash = ? AND public_enabled_at IS NOT NULL` (sem `ConstantTimeCompare` pós-query nem recheck em Go), carregam o registro sob `auth.WithUser(ctx, &models.User{ID: row.UserID})` sem selecionar/decifrar `public_token_enc` (que serve apenas para exibição ao dono). Todas as 8 funções exportadas estão registradas em `tenancyAggregateIsolationRegistry`.

3. **Rotas, 404 uniforme, Rate Limit por IP e Open Graph sem imagem:**
   - Rotas autenticadas (`/partidas/{match}/link-publico{,/regenerar}` e `/jogadores/{player}/link-publico{,/regenerar}`) respondem JSON `{enabled, url}` para fetch (`Accept: application/json` sem `X-Inertia`) ou `web.Back().With("success", ...)` para browser/Inertia.
   - Rotas públicas (`GET /p/partidas/{token}` e `GET /p/jogadores/{token}`) validam formato dentro do resolver (não na regex da rota) para que todo token inválido, inexistente, desativado, revogado ou de outro recurso passe pelo throttle e retorne **404 uniforme** (`web.Abort(404)`).
   - **Throttle `120/min` por IP (GCRA):** `middleware.ThrottlePerMinute(120).WithBucket("public").WithKey("ip:" + r.IP())` compartilha o balde `public` entre todas as rotas públicas (`/p/partidas`, `/p/jogadores` e futuras imagens da Fase 8 e `/p/campeonatos` da Fase 11), aplicando o limite por IP mesmo se houver sessão autenticada. Por usar GCRA, o header é `Retry-After: 1` (diferente do PHP, até 60s), e cada slot do balde libera continuamente (~0,5s). Em deploy próprio fora da Laravel Cloud atrás de load balancer, é obrigatório configurar `Proxies` (senão todos os clientes caem no IP do LB) e usar cache store compartilhado entre instâncias.
   - Respostas públicas incluem `X-Robots-Tag: noindex, nofollow`, `Referrer-Policy: no-referrer` e metadados Open Graph / Twitter via `head.Merge` (`og:image` e `twitter:image` entregues na Fase 8 apontando para `/imagem.png` com base em `APP_URL`).
   - Payloads públicos omitem `match.id`, `public_link`, `user_id`, `email`, `photo_path`, `present`, `archived_at`, timestamps e tokens.
   - **Desvio — `onSuccess` em `resources/js/components/hockey/PlayerCardShareButton.vue` (commit `ccfcc69`):** `regeneratePublicLink` e `disablePublicLink` adicionam callback `onSuccess: (page) => ...` em `router.post`/`router.delete` para sincronizar `currentLink.value` diretamente a partir de `page.props.public_link` no Inertia v3 (evitando estado local `ref` defasado após o redirect/visita Inertia sem exigir reload completo).

4. **Comparadores de presença (`handlers/stats/index.go`):**
   - `compareAttendancePlayers` e `compareMissing` extraídos como funções nomeadas e cobertos por testes de unidade (`handlers/stats/index_test.go`) e de feature (`TestStatsAttendanceNeverPlayedCaseTieBreaker`), garantindo ordenação determinística (cronológica → `strings.ToLower` → byte → `id`) inclusive entre jogadores que nunca jogaram.

4. **Correções adicionais da revisão da Fase 6:**
   - `support/playernames.NormalizeName`: remove runas Unicode da categoria `Cf` e aplica `norm.NFC` em trechos não latinos, mantendo `52/52` de paridade latina com `Str::ascii`.
   - `resources/js/components/championships/TeamsAndRostersTab.vue`: removido `_method: 'patch'` e migrado para `form.patch(..., { forceFormData: true })` (`rg _method resources` vazio).

---

## Regras e Convenções da Fase 8 (Imagens OG / PNG de Compartilhamento)

1. **Pacote puro `app/shareimage`, layout livre das faixas e fontes TTF OFL:**
   - `shareimage/` é Go puro (sem imports de `go.laravel.com`, `app/models`, `app/tenancy`, `app/handlers` ou `app/services`, verificado por AST em `TestShareImagePackageHasNoLaravelImports`).
   - Fontes TTF estáticas embutidas via `//go:embed` (`shareimage/fonts/BarlowCondensed-Bold.ttf`, `PlusJakartaSans-Bold.ttf`, `PlusJakartaSans-SemiBold.ttf`) e textos das licenças `OFL-BarlowCondensed.txt` / `OFL-PlusJakartaSans.txt` também embutidos no binário via `//go:embed` e expostos por `shareimage.Licenses()`. `bootstrap/app.go` executa `shareimage.Warmup()` no boot (`shareImageWarmup`) para eliminar latência fria de parse no primeiro request.
   - Os `*opentype.Font` são parseados **uma única vez** (`sync.Once`); como `font.Face` de `opentype.NewFace` mantém estado mutável no rasterizador e não é seguro sob concorrência (`-race`), cada render adquire e devolve um `*faceSet` exclusivo via `sync.Pool` (e `*image.RGBA` via `rgbaPool`, com `png.Encoder{CompressionLevel: png.BestSpeed}`).
   - Dimensões fixas `1200×630`; entrada do usuário nunca controla tamanho, fonte, tamanho de fonte ou quantidade de elementos (artilheiros limitados a `3` via `matches.ExtractUniqueScorersFromGoals` diretamente sobre os gols sem montar `BuildPublicProps`, textos truncados em `52` runas + elipse via `fitText` com largura medida por `font.MeasureString`). Cores validadas estritamente com `^#[0-9A-Fa-f]{6}$` (`teamcolors.IsValidHex`), com fallback `#166534` / `#f59e0b`.
   - **Layout da partida na área livre (`[200, 1000]`):** faixas laterais ocupam `[0, 180)` e `[1020, 1200)`; rótulos `"HOCKEY GAME"`, `"ARTILHEIROS"` e `"Placar compartilhável"` começam em `x = 200`, nomes dos times centralizam em `x = 390` e `x = 810` com largura máxima `340 px`, e a linha de artilheiros usa largura máxima `780 px` (nenhum pixel de texto invade as faixas coloridas).

2. **Rotas `Bare` (`/imagem.png`), semáforo, ETag do DTO/304/LRU e `AppRouteURL` fail-closed:**
   - `GET|HEAD /p/partidas/{token}/imagem.png` (`public.matches.image`) e `GET|HEAD /p/jogadores/{token}/imagem.png` (`public.players.image`) são registradas em `laravel.Routes{Bare: routes.PublicImages}` (**sem sessão, sem CSRF e sem `Set-Cookie`**, evitando criação de linhas na tabela `sessions` por crawlers), compartilhando o middleware `throttlePublicByIP` (`120/min`, balde `"public"`).
   - Resolução via `tenancy.ResolvePublicMatch` / `tenancy.ResolvePublicPlayer` ocorre **sempre primeiro** (antes do ETag/cache) através do portão SQL único `public_token_hash = sha256(token) AND public_enabled_at IS NOT NULL`; falha de formato, inexistente, desativado, revogado (mesmo com `If-None-Match` válido) ou tipo trocado retorna `404` uniforme sem `Cache-Control: public` e sem `Set-Cookie`. O corpo do `404` nas rotas `Bare` não usa o renderer Inertia (é uniforme entre todos os tokens inválidos/revogados de imagem).
   - **ETag do DTO + 304 + LRU (`shareimage.Renderer`):** após o resolver, `MatchETag`/`PlayerETag` calcula um hash SHA-256 canônico (length-prefixed) de `LayoutVersion` + todos os campos do DTO **antes** de renderizar. Se `If-None-Match` bate (`support.IfNoneMatchMatches`), responde `304 Not Modified` sem renderizar e sem consumir slot do semáforo. Caso contrário, consulta cache LRU em memória (`~6 MiB` / `128` entradas); em miss, adquire semáforo com capacidade `max(2, runtime.GOMAXPROCS(0)/4)` e espera máxima de `250 ms` (`DefaultRenderWait`). Se saturado, retorna `503 Service Unavailable` com `Retry-After: 1` e `Cache-Control: no-store` (sem cache público).
   - `200 OK`: `Content-Type: image/png`, `Cache-Control: public, max-age=300, s-maxage=300`, `X-Content-Type-Options: nosniff`, `X-Robots-Tag: noindex, nofollow`, `Referrer-Policy: no-referrer`, `ETag: W/"<dto-hash>"` e `Content-Length` (corpo vazio em `HEAD`).
   - **`APP_URL` fail-closed:** `productionAppURLGuard` (`bootstrap/app.go`) exige no boot que `APP_URL` esteja definido e seja uma URL `http`/`https` válida com host não-loopback quando `APP_ENV=production` (falhando claramente no start), fechando inclusive `localhost.`, `sub.localhost.`, `[::ffff:127.0.0.1]` e formas abreviadas/não canônicas IPv4 (`127.1`, `127.0.1`, `0`, `2130706433`, `0x7f000001`, `0177.0.0.1`) via `parseLegacyIPv4`. `support.AppRouteURL` (usado em `publicmatches.Show` e `publicplayers.Show` para `og:url`, `og:image` e `twitter:image`) **nunca** cai em `r.Host` em nenhum dos dois ramos (quando `APP_URL` é vazio/inválido ou quando `urls.Route` não parseia), retornando erro (`500` logado sem vazar `Host`).
   - **`serverHead: true` e `title:` em `resources/js/app.ts`:** `serverHead: true` é obrigatório no `createInertiaApp` para manter as 13 metas `data-inertia` emitidas pelo servidor (`go.laravel.com/head`) no DOM após a hidratação do Vue (sem ele o `HeadManager` descartava as tags). O callback `title:` em `app.ts` evita duplicar o sufixo `- Hockey Game` quando o título da página já termina com `Hockey Game`, `- Hockey Game`, `— Hockey Game` ou `· Hockey Game`.
   - `tests/tests.go` fixa `"APP_URL": "http://example.com"` no ambiente hermético padrão dos testes.

3. **Desvios intencionais do PHP e Lacunas (`go.laravel.com v0.2.0`):**
   - **Desvio — Acentos preservados, emojis descartados e cirílico/CJK → `?` (vs `Str::ascii` do PHP GD):** como as fontes TTF estáticas cobrem os glifos latinos acentuados (pt-BR e Extended Latin), `shareimage.SanitizeText` preserva runas com glifo na fonte após composição NFC, remove controles/bidi (`Cc`/`Cf`), descarta emojis/pictográficos/variation selectors/ZWJ (em vez de virarem `???`), contabiliza todas as runas lidas (incluindo marcas combinantes ignoradas) em `maxScan`, e substitui apenas runas não-emoji sem glifo (como cirílico e CJK) por transliteração ASCII curta ou `?`.
   - **Desvio — Sem fallback `public/logo.png`:** no Go a renderização com `golang.org/x/image` é sempre embutida no binário; eventual falha interna de render retorna `500` logado sem vazar detalhes (sem servir `logo.png`).
   - **Desvio — Cabeçalhos extras e `ETag` do DTO:** além de `Content-Type`, `Cache-Control: public, max-age=300, s-maxage=300` e `X-Content-Type-Options: nosniff` do PHP, as imagens enviam `X-Robots-Tag: noindex, nofollow`, `Referrer-Policy: no-referrer`, `ETag` fraco por hash do DTO e `Content-Length`, com suporte a `304 Not Modified` e `503` + `Retry-After: 1` sob saturação.
   - **Desvio — Rotas de imagem em `Bare` (vs `web` no PHP):** no PHP as rotas de imagem herdavam o grupo `web` (`Set-Cookie` + sessão); no Go foram movidas para `Bare` para não emitir `Set-Cookie` junto com `Cache-Control: public` nem gravar linhas na tabela `sessions`.
   - **LACUNA — `urls.Route(r, ...)` e `head.Page.Root` usam `r.Host` em requests HTTP:** no `go.laravel.com v0.2.0`, `requestScope.URLs()` e `web.Kernel.request` constroem a base com `r.Host` da requisição recebida (não `config.App.URL`), abrindo espaço para host-header injection em tags OG se `Host` não for filtrado. Contornado via `support.AppRouteURL` fail-closed + `productionAppURLGuard`.
   - **LACUNA — ausência de construtor `web.Bytes(contentType, []byte)` no `v0.2.0`:** `go.laravel.com/web` expõe `web.Text`, `web.HTML`, `web.JSON`, `web.File`, `web.Stream`, mas não um helper para payload binário em memória; confirmado no código-fonte de `go.laravel.com/web` e contornado construindo `&web.Response{Status: http.StatusOK, Header: http.Header{}, Body: pngBytes}` via `support.PNGImageResponse` (com `HEAD` tratado automaticamente por `Response.write`).


---

## Regras e Convenções da Fase 9 (Motor Puro de Campeonato)

1. **Pacote puro `app/championships` (stdlib apenas):**
   - `championships/` (`enums.go`, `errors.go`, `types.go`, `rules.go`, `standings.go`, `bracket.go`, `group_draw.go`, `game.go`) importa exclusivamente pacotes da biblioteca padrão do Go (`bytes`, `cmp`, `crypto/rand`, `encoding/json`, `errors`, `fmt`, `io`, `math`, `math/big`, `slices`, `sort`, `strconv`, `strings`), verificado por AST e `go list -f '{{join .Imports "\n"}}' .` em `TestChampionshipsPackageOnlyImportsStdlib` (sem `go.laravel.com`, sem `app/models`, sem `golang.org/x/...`).
   - `models/championship_enums_parity_test.go` valida 1:1 todos os 8 enums (`IsValid()`, `Label()`, `GamePhase.IsKnockout()`) e a serialização JSON (chaves na mesma ordem de `toArray()` + defaults) entre `models` e `championships` sem alterar `models/` agora (os aliases ficam para a Fase 10).
   - Nenhuma iteração de mapa sem ordenação prévia (`slices.Sort`), mantendo semântica estável de ordenação do PHP 8 (`slices.SortStableFunc`, `ksort`, `krsort SORT_NUMERIC`, desempates explícitos).
   - `GroupDrawPlanner.RandomSeededDraw` usa `rnd func(min, max int) int` injetável na mesma sequência `for i = n-1; i > 0; i--` de `random_int(0, $i)` do PHP (`cryptoShuffle`), caindo em `crypto/rand.Int` sem `panic` quando `rnd == nil` e retornando `ErrRandomSource` em falha de leitura ou retorno fora de `[0, i]`.

2. **Desvios intencionais do PHP (endurecimentos do motor puro):**
   - **Limites explícitos e validação de entrada além do PHP:**
     - `MaxGroups = 8` (derivado de `UpdateChampionshipRulesRequest`: `between:1,8`), `MaxGroupLetters = 26` (alfabeto `A`–`Z` em `RandomSeededDraw` isolado), `MaxTeams = 64`, `MaxTeamsPerGroup = 16`, `MaxSlotKeyLen = 32` (derivado do schema `championship_games.slot_key string(32)`).
     - Tetos superiores em `Rules.Validate()` espelhando `UpdateChampionshipRulesRequest`: pontos (`points_win`, `points_draw`, `points_loss`, `points_overtime_win`, `points_overtime_loss`) em `0..10` (`MaxPointsPerResult`), `period_minutes` `1..120`, `periods_count` `1..6`, `overtime_minutes` `1..60`, `rest_seconds` `0..3600` e `countdown_seconds` `0..120`.
     - `Rules.ValidateScoring()` valida apenas os 5 campos de pontos em `0..10` e é chamada no início de `StandingsCalculator.Calculate` (evitando overflow silencioso de `int` como `MaxInt64-1`, sem rodar `Rules.Validate()` inteiro no `Calculate` para não quebrar cenários do golden com total de classificados fora de `2..16`).
     - IDs de equipe devem ser `> 0` e únicos (`validateTeamsUniquePositive`).
     - `group_code` exige formato `^[A-Z]$` (`IsValidGroupCode`) e `slot_key` não-vazio com `<= 32` caracteres (`IsValidSlotKey`).
     - `tie_break_order` exige lista não-vazia de critérios válidos sem repetição (`validateTieBreakOrder`).
     - `manual_resolutions`: `StandingsCalculator.Calculate` valida que todos os IDs informados são `> 0`, distintos dentro da lista e pertencem ao respectivo grupo (resolvendo antes de aplicar `refineByManualDraw`, mantendo ignoradas resoluções obsoletas com outro subconjunto de times do mesmo grupo, igual ao PHP). `ManualTieResolutions.UnmarshalJSON` aceita `[]`, `null` e os 4 formatos do PHP (`[id...]`, `[[id...]]`, `{"ordered_team_ids":[...]}`, `[{"ordered_team_ids":[...]}]`).
     - `Rules.Validate()` inclui as 6 checagens do `TournamentEngine::validateRules` na mesma ordem e com as mesmas mensagens pt-BR do PHP, seguidas de `KnockoutTieResolution.IsValid()`, `validateTieBreakOrder`, `RestSeconds >= 0 && CountdownSeconds >= 0`, os tetos superiores de tempos/períodos e `ValidateScoring()`.
   - **Identidade da classificação e guarda no mata-mata (`validateStandingsIdentity`, `assembleBracket`, `ValidateKnockoutSlots`):**
     - `BuildKnockoutSlots` e `ValidateBracketPreconditions` validam `validateStandingsIdentity` na entrada (`ErrInvalidInput`): `TeamID > 0` em todas as linhas (classificadas ou eliminadas), time único entre grupos e dentro do grupo, `Position >= 1` única no grupo e `StandingRow.GroupCode` / `GroupStandings.GroupCode` compatíveis com a chave do mapa.
     - `assembleBracket` executa `ValidateKnockoutSlots` ao final da geração da chave (também executado em `AdvanceKnockout` / `ResolveByes`, cobrindo a lacuna do banco em que `championship_games_unique_fixture` não impede duplicidade quando `group_code` ou IDs são `NULL`).
     - Retorna erro tipado específico: `ErrDuplicateSlotKey`, `ErrSelfPairing`, `ErrDuplicateKnockoutPairing` e `ErrTeamTwiceInRound`.
   - **Validação de `[]Game` (`ValidateGames`) e `IsChampionshipComplete` com erro:**
     - `ValidateGames(games)` (fase válida, status válido, IDs > 0 quando presentes, `home != away`, `slot_key` e `group_code` válidos) é chamada no início de toda função exportada que recebe `[]Game`: `StandingsCalculator.Calculate`, `ValidateBracketPreconditions`, `GroupDrawPlanner.PlanGroupDraw`, `IsChampionshipComplete`, `PlanReopenGame` e `BuildSummary`.
     - `IsChampionshipComplete(rules, games)` retorna `(bool, error)` em vez de pular fases inválidas em silêncio. `PodiumResolver.Resolve(allGames []Game) Podium` mantém a assinatura sem `error` por paridade com o PHP/golden (precedida por `ValidateGames` quando chamada via `BuildSummary`).
   - **Erros tipados (`*championships.Error`):**
     - `Error{Kind, Message}` com sentinelas `Err*` compatíveis com `errors.Is` e mensagens pt-BR idênticas às de `ChampionshipException` no PHP. Nenhuma função dispara `panic` para entradas inválidas (`nil`, índices, divisão por zero, `groupsCount <= 0`, `groupsCount > 26`, etc.).
   - **Coerções estritas em `RulesFromMap` e `Rules.UnmarshalJSON` (desvio de `(int)`/`(bool)` do PHP):**
     - Aceita `snake_case`, `camelCase` (`snake_case` prevalece) e o legado `group_tie_mode == "overtime_shootout"`.
     - **Bool estrito:** aceita apenas `bool`, `0`/`1` numérico e strings `"0"`/`"1"`; qualquer outra string (`"false"`, `"true"`, `"no"`, `"on"`, `"2"`, `""`) ou número diferente de `0`/`1` retorna `*Error{Kind: KindInvalidRules}` com o nome do campo.
     - **Inteiro sem fração:** aceita inteiros e strings inteiras (`"5"`), mas rejeita frações (`5.5`, `"5.5"`, `"5.0"`), strings não numéricas, `NaN`/`Inf` e arrays/objetos em campos escalares com `*Error{Kind: KindInvalidRules}` contendo o nome do campo.
   - **`GamePhase.IsKnockout()`:** retorna `true` apenas para `round_of_16`, `quarter_final`, `semi_final`, `third_place` e `final` (`false` para `group` e strings inválidas, enquanto no PHP o `enum` restringe valores válidos em tempo de construção).

3. **Lacunas / O que fica para a Fase 10 (camada de persistência e HTTP):**
   - Tudo que envolve DB, `db.Transaction` + `LockForUpdate`, `tenancy`, audit logs (`championship_audit_logs`), upload/remoção de escudos, FormRequests HTTP e páginas Vue (`championships/Index|Show|Summary`), bem como a consolidação dos enums/regras de `models/` como aliases para `championships` e o porte das partes persistentes de `TournamentEngineLifecycleTest`, `ChampionshipHttpTest` e `ChampionshipSchemaAndTenancyTest` (ver lista completa em `docs/FASE9_TESTES.md`).

---

## Regras e Convenções da Fase 10 — Rodada A (Persistência, Tenancy e Motor Transacional)

1. **Aliases `models` → `championships` e eliminação de duplicação:**
   - [`models/enums.go`](file:///home/andre/Documents/laravel/hockey-game-go/models/enums.go) passou a definir `ChampionshipStatus`, `GamePhase`, `GameStatus`, `GameEventType`, `PlayerPosition`, `TeamSide`, `KnockoutTieResolution`, `TieBreakCriterion`, todas as constantes e helpers `All*()` como *aliases* exatos dos tipos e constantes de [`championships/enums.go`](file:///home/andre/Documents/laravel/hockey-game-go/championships/enums.go).
   - [`models/json_types.go`](file:///home/andre/Documents/laravel/hockey-game-go/models/json_types.go) define `type ChampionshipRules = championships.Rules` e `type ManualTieResolutions = championships.ManualTieResolutions`, delegando `DefaultTieBreakOrder()` e `DefaultChampionshipRules()` ao motor puro e removendo o decodificador JSON duplicado. Em [`models/championship.go`](file:///home/andre/Documents/laravel/hockey-game-go/models/championship.go), `Rules` é `db.JSON[championships.Rules]` e `ManualTieResolutions` é `*db.JSON[championships.ManualTieResolutions]`. Com os aliases, `models/championship_enums_parity_test.go` tornou-se redundante e foi removido.

2. **Validação estrita na borda do banco (`championships.Parse*`):**
   - [`championships/enums.go`](file:///home/andre/Documents/laravel/hockey-game-go/championships/enums.go) expõe `ParseChampionshipStatus`, `ParseGamePhase`, `ParseGameStatus`, `ParseGameEventType`, `ParsePlayerPosition`, `ParseTeamSide`, `ParseKnockoutTieResolution` e `ParseTieBreakCriterion`, retornando `*championships.Error{Kind: KindInvalidEnum}` (`errors.Is(err, championships.ErrInvalidEnum)`).
   - Todos os conversores DB → domínio em [`services/championships/engine.go`](file:///home/andre/Documents/laravel/hockey-game-go/services/championships/engine.go) (`toDomainPlayer`, `toDomainGame`, `toDomainEvent`, etc.) e checagens de status de campeonato passam pelos parsers antes de invocar o motor puro, garantindo que nenhum valor desconhecido gravado diretamente no banco provoque panic ou estado inválido silencioso. Além disso, `Summary` em [`services/championships/stages.go`](file:///home/andre/Documents/laravel/hockey-game-go/services/championships/stages.go) carrega todos os eventos (sem filtrar `type = goal` na query) antes de chamar `toDomainEvents` e `domain.BuildSummary`, rejeitando também eventos não-gol com `type`/`side` corrompidos.

3. **`ChampionshipAuditLog` INSERT-ONLY e proteção no pacote `tenancy/`:**
   - [`models/championship_audit_log.go`](file:///home/andre/Documents/laravel/hockey-game-go/models/championship_audit_log.go) não expõe `UpdatableColumns()` e implementa `IsInsertOnly() bool { return true }`.
   - [`tenancy/tenancy.go`](file:///home/andre/Documents/laravel/hockey-game-go/tenancy/tenancy.go) introduz a interface `InsertOnly` e `ErrImmutableModel`, bloqueando `Update`, `UpdateWhere`, `Delete`, `SoftDelete` e `DeleteWhere` em tempo de execução com `ErrImmutableModel` (sem permitir `FORCE DELETE` nem edição silenciosa). Apenas `tenancy.Create` é aceito, forçando `user_id` e `actor_user_id` para o usuário autenticado.

4. **Transações, `LockForUpdate` em PostgreSQL vs SQLite (`_txlock=immediate`) e AST tenancy:**
   - Todas as 7 funções de lock com `LockForUpdate()` (`LockChampionship`, `LockChampionshipTeam`, `LockChampionshipTeams`, `LockChampionshipPlayer`, `LockChampionshipGame`, `LockChampionshipGames`, `LockChampionshipGameEventWithTrashed`) vivem em [`tenancy/championships.go`](file:///home/andre/Documents/laravel/hockey-game-go/tenancy/championships.go), aplicam explicitamente `user_id` do tenant autenticado (sem qualquer marcador proibido) e estão cobertas por SQL test em [`tenancy/championships_test.go`](file:///home/andre/Documents/laravel/hockey-game-go/tenancy/championships_test.go) e no registro cross-tenant [`TestCrossTenantAggregate_ChampionshipLocks`](file:///home/andre/Documents/laravel/hockey-game-go/tests/feature/tenancy_aggregates_isolation_test.go).
   - **Comportamento por driver (`go.laravel.com/db/sqlite`):** no PostgreSQL cada query emite `SELECT ... FOR UPDATE`; no SQLite `LockForUpdate()` é no-op na cláusula SQL porque o driver `db/sqlite` abre conexões com `_txlock=immediate` (`BEGIN IMMEDIATE`), `busy_timeout(5000)` e modo WAL em arquivos em disco — serializando transações de escrita no banco tanto em SQLite `:memory:` quanto em arquivo WAL em `t.TempDir()`.
   - Todas as mutações de [`services/championships/`](file:///home/andre/Documents/laravel/hockey-game-go/services/championships/engine.go) operam dentro de `db.Transaction` / `db.TransactionValue`, adquirem lock no campeonato (`LockChampionship`) antes das checagens e gravações, usam `tenancy.HasForeignIDs` antes de validar IDs externos (retornando `tenancy.ErrCrossTenantReference`) e gravam logs de auditoria com os mesmos `action` e snapshots do `TournamentEngine.php`.

5. **Escopo de `client_uuid` nos eventos e limites do repositório:**
   - **Unicidade de `client_uuid`:** a tabela `championship_game_events` mantém `unique(championship_game_id, client_uuid)` (paridade 1:1 com a migration PHP `2026_11_28_000002_add_client_uuid_to_championship_game_events_table`). Como todo `championship_game` pertence a um único `championship_id` e a um único `user_id`, a unicidade por jogo já isola naturalmente eventos entre campeonatos e entre tenants. Em `RecordGoal` e `RecordShootoutAttempt`, além do lookup inicial com `championship_id` e `championship_game_id` via `QueryWithTrashed`, em caso de corrida (`db.UniqueViolation`), a reconsulta ocorre **fora** da transação abortada (exigência do PostgreSQL).
   - **Limites operacionais na persistência ([`services/championships/engine.go`](file:///home/andre/Documents/laravel/hockey-game-go/services/championships/engine.go)):**
     - `MaxTeamsPerChampionship = 64` (alinhado ao limite do motor puro `championships.MaxTeams`, compatível com até 8 grupos de 8 equipes).
     - `MaxPlayersPerTeam = 40` (elenco máximo realista de hockey/inline, com margem acima de 2–3 linhas completas + reservas).
     - `MaxPlayersPerChampionship = 1000` (teto agregado por torneio para impedir crescimento ilimitado mesmo com 64 equipes).
     - `MaxEventsPerGame = 2000` e `MaxEventsPerChampionship = 20000` (calculados via `QueryWithTrashed` incluindo eventos soft-deleted, impedindo bypass via ciclos repetidos de inserir + remover e garantindo que `Summary`/`recomputeGameScores` permaneçam limitados em memória). Exceder qualquer teto retorna `*championships.Error{Kind: KindLimitExceeded}` em pt-BR sem gravar linha.

6. **Escopo reservado para a Fase 11 (fora da Fase 10):**
   - Página ao vivo `GET /campeonatos/{championship}/jogos/{game}` (`GameLive.vue`) e link público de campeonato (`link-publico*` e `/p/campeonatos*`; colunas `public_token_hash`, `public_token_enc` e `public_enabled_at` já constam no schema).

---

## Regras e Convenções da Fase 10 — Rodada B (Camada HTTP, Validação, Presenter e E2E)

1. **Handlers HTTP e escopo hierárquico no mesmo tenant:**
   - Os handlers vivem em [`handlers/championships/`](file:///home/andre/Documents/laravel/hockey-game-go/handlers/championships/championships.go) (CRUD/regras/resumo, requests, helpers e presenter), [`handlers/championshipteams/teams.go`](file:///home/andre/Documents/laravel/hockey-game-go/handlers/championshipteams/teams.go), [`handlers/championshipplayers/players.go`](file:///home/andre/Documents/laravel/hockey-game-go/handlers/championshipplayers/players.go), [`handlers/championshipstages/stages.go`](file:///home/andre/Documents/laravel/hockey-game-go/handlers/championshipstages/stages.go) e [`handlers/championshipgames/games.go`](file:///home/andre/Documents/laravel/hockey-game-go/handlers/championshipgames/games.go).
   - Os helpers [`FindChampionship`, `FindTeam`, `FindPlayer`, `FindGame` e `FindEventWithTrashed`](file:///home/andre/Documents/laravel/hockey-game-go/handlers/championships/helpers.go) filtram toda a cadeia hierárquica (`championship_id`, `championship_team_id`, `championship_game_id`) dentro do tenant autenticado **antes** de `r.Validate[...]` ou do serviço, convertendo `db.NotFoundError` e `tenancy.ErrCrossTenantReference` em `404` uniforme via `FailOrNotFound`. `FindEventWithTrashed` aceita tanto ID numérico quanto `client_uuid` (incluindo soft-deleted) para paridade com `resolveChildRouteBinding`.

2. **Validação estrita pt-BR, `PATCH` parcial e mapeamento de erros:**
   - [`rules/messages.go`](file:///home/andre/Documents/laravel/hockey-game-go/rules/messages.go) adiciona `StrictBoolean` (aceita apenas `bool`, `0`/`1`, `"0"`/`"1"`), `ValidRasterImage` (decodificação real via `image.DecodeConfig` para `jpeg`/`png`/`webp`, impedindo HTML/SVG com magic bytes `.png`), `Distinct`, `AfterOrEqual` e `DateTimeLike`.
   - `UpdateRulesRequest.MergeOnto` aplica apenas os campos enviados (`validation.Sometimes`) sobre as regras atuais; `championships.UpdateRules` chama `merged.Validate()` **antes** de delegar ao `Engine.UpdateRules` (garantindo erro de validação cross-field mesmo quando `status != draft`).
   - [`bootstrap/app.go`](file:///home/andre/Documents/laravel/hockey-game-go/bootstrap/app.go) mapeia exclusivamente `*championships.Error` para erro de validação no campo `"championship"` (`422` JSON ou `302` com flash de erros em sessão, sem interceptar erros genéricos) e traduz `413` (`uploadRouteLimits` de 6 MiB nas rotas de equipes/times) em erro pt-BR no campo `"logo"`.

3. **Contratos HTTP, JSON idempotente, aliases e Playwright:**
   - `RecordGoal`, `RecordShootout`, `RemoveEvent` e `Finish` respondem JSON (`201`/`200` com `duplicate`) quando `Accept: application/json` sem `X-Inertia`, e `web.Back()` com flash `success` para visitas Inertia/browser.
   - [`routes/web.go`](file:///home/andre/Documents/laravel/hockey-game-go/routes/web.go) registra as rotas canônicas e os aliases usados pelo frontend (`/times`, `/sorteio-grupos`, `/desempate-manual`, `/jogos/{game}`, `/shootout`), com `PATCH` multipart real sem `_method` em equipes.
   - [`tests/Browser/championships.mjs`](file:///home/andre/Documents/laravel/hockey-game-go/tests/Browser/championships.mjs) cobre o fluxo completo no navegador real e está integrado ao [`scripts/e2e.sh`](file:///home/andre/Documents/laravel/hockey-game-go/scripts/e2e.sh) (`5/5`).
   - Evidências completas, mapa de rotas, testes anti-mutante (`B01`–`B12`, `E01`–`E03`) e mapa PHP → Go em [`docs/FASE10_TESTES.md`](file:///home/andre/Documents/laravel/hockey-game-go/docs/FASE10_TESTES.md).

---

## Regras e Convenções da Fase 11 (Placar ao Vivo, Links Públicos e Imagens OG de Campeonato)

1. **Placar ao vivo (`championships/GameLive`):**
   - `GET /campeonatos/{championship}/jogos/{game}` (`championships.games.live`) em `handlers/championshipgames/games.go` (`ShowLive`) e `handlers/championships/presenter.go` (`LiveGameProps`), servindo todas as props esperadas por `resources/js/pages/championships/GameLive.vue` com escopo estrito por tenant e campeonato.
2. **Links públicos de campeonato e páginas públicas:**
   - `tenancy/public_links.go` estendido com `EnableChampionshipPublicLink`, `RegenerateChampionshipPublicLink`, `DisableChampionshipPublicLink`, `ResolvePublicChampionship` e `ResolvePublicChampionshipGame` (todas registradas em `tenancyAggregateIsolationRegistry`), mantendo token 40 chars `[A-Za-z0-9]` cifrado + hash SHA-256 e portão SQL único sem decifrar `public_token_enc` em requests públicos.
   - `services/championships/public_link.go` registra logs de auditoria (`public_link_enabled`, `public_link_regenerated`, `public_link_disabled`) dentro da transação com `LockChampionship` sem expor o token.
   - `handlers/championshippubliclinks/` e `handlers/publicchampionships/` entregam o ciclo de vida autenticado (Inertia + JSON), as telas públicas `/p/campeonatos/{token}` e `/p/campeonatos/{token}/jogos/{game}` (headers de privacidade, partial reload `only`, OG via `head.Merge` + `support.AppRouteURL` fail-closed, `throttlePublicByIP` 120/min) e as imagens OG no grupo `Bare` (`routes.PublicImages` sem sessão/CSRF/`Set-Cookie`) usando `shareimage.Renderer` (ETag/304, LRU, semáforo e `503` sob saturação).
3. **Ajustes da revisão da Fase 10:**
   - `docs/FASE10_TESTES.md` migrado para caminhos relativos (0 links absolutos).
   - `services/championships/stages.go` (`SummaryFromLoaded`, `SummaryFromModels`) elimina releituras duplicadas de campeonato/equipes/jogadores/jogos em `ShowProps`, `SummaryProps` e `publicchampionships`.
   - `rules.ValidRasterImage()` e `validateRasterLogo` aplicam teto de dimensões `4096×4096` pixels via `image.DecodeConfig`.
   - Evidências completas em `docs/FASE11_TESTES.md`.
