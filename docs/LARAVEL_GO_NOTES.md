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
   - **Regra dura:** nenhum código fora de `tenancy/`, `models/`, `database/` (e `*_test.go`) deve chamar diretamente `model.FromRoute`, `model.FromRouteBy`, `model.Query`, `model.Find`, `model.FindMany`, `model.Exists`, `model.Update`, `model.Delete`, `model.Destroy`, `model.Save`, `model.Upsert`, `model.Increment`, `model.Related` ou `db.Table`, `db.Raw`, `db.Exec`, `db.Rows`, `db.SelectInto`, `db.SelectOneInto`. Todo acesso de domínio por `user_id` deve usar `tenancy.Query`, `tenancy.Find`, `tenancy.FindByID`, `tenancy.Create`, `tenancy.Update` ou `tenancy.Delete` (ou `.Scope(tenancy.Owned[T](userID))`).
   - `tenancy.Query[T](ctx, build)` envolve o callback `build` em `WhereGroup(...)` antes de aplicar `.WhereEq("user_id", userID)` fora do grupo (`AND`), evitando vazamento cross-tenant via `Or*` (`OrWhereEq`, etc.). Quando `build` é `nil`, aplica apenas o filtro `user_id` (ou `user_id = 0` se não autenticado).
   - Rotas intencionalmente públicas (lookup por token na Fase 7+) devem anotar explicitamente a chamada na mesma linha com `// tenancy:public`.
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

## Armadilhas Descobertas e Lacunas das Docs (`go.laravel.com v0.2.0`)

1. **`laravel` no `PATH` é o Lerd:**
   - `which laravel` aponta para o Lerd. Usar sempre `~/.laravel/bin/laravel` para `new`, `dev`, `migrate`, `route:list`, etc.

2. **Versão oficial do framework (`go.laravel.com v0.2.0`):**
   - `routes/channels.go` usa assinatura tipada `func(_ *web.Request, _ *models.User) (bool, error)` e policies (`auth.Ability` / `auth.GuestAbility`) recebem `context.Context` como 1º parâmetro (`upgrade.md`).
   - NÃO configurar `m.Proxies` (`TRUSTED_PROXIES="*"` na `v0.2.0` confia apenas no peer imediato; o Cloud já confia nos proxies da plataforma).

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

7. **CSRF + `webtest` + `419` em Inertia:**
   - `ValidateCSRFToken` libera requisições com `Sec-Fetch-Site: same-origin` sem token e valida `_token` / `X-CSRF-TOKEN` / `X-XSRF-TOKEN` nos demais casos (`middleware/csrf.go`).
   - `webtest.New` envia `Sec-Fetch-Site: same-origin` por padrão; testes de rejeição CSRF precisam sobrescrever `WithHeader("Sec-Fetch-Site", "")` ou `"cross-site"`.
   - `Errors: web.Errors{Respond: finishError}` redireciona visitas `X-Inertia` que receberiam `419` com `303 See Other` + flash `status` (`inertia.md#expired-pages`).

8. **Sem i18n/locale nem global scope nas docs (`go.laravel.com v0.2.0`):**
   - Não há sistema de tradução global para mensagens de validação (`rules/messages.go` resolve manualmente) nem global scope em `model` (`app/tenancy` + AST test resolvem).
   - `2FA` e `passkeys` não existem nas docs da `v0.2.0` e não entram no port.

9. **Ajustes no frontend legado:**
   - `resources/js/layouts/auth/AuthSimpleLayout.vue` adaptado na Fase 0 (`href="/"` e `/logo.png`).
   - `resources/js/pages/Error.vue` adicionado na Fase 1 usando `AuthLayout` em `resources/js/app.ts`.
   - `tests/Unit/balancedDraw.test.mjs` (`npm run test:balanced-draw`) passa nos testes JS locais até executar `php tests/Unit/balancedDrawFixture.php` (pendente até a Fase 4); os outros 8 scripts `tests/Unit/*.mjs` passam 100% sem PHP/servidor.
