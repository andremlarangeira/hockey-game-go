# Laravel Go — Notas do Projeto (Hockey Game)

## Comandos Úteis

> **Importante:** Sempre usar `~/.laravel/bin/laravel`. O binário `laravel` presente no `PATH` é o CLI do Lerd (PHP/Podman), não o CLI do Laravel for Go.

### Desenvolvimento local
```shell
# Subir servidor Go + queue worker + Vite (via ~/.laravel/bin/laravel)
~/.laravel/bin/laravel dev

# Listar rotas registradas
~/.laravel/bin/laravel route:list

# Rodar migrations no banco SQLite de dev (storage/database.sqlite)
~/.laravel/bin/laravel migrate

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

## Armadilhas Descobertas e Soluções

1. **`laravel` no `PATH` é o Lerd:**
   - `which laravel` aponta para o Lerd. Usar sempre `~/.laravel/bin/laravel` para `new`, `dev`, `migrate`, `route:list`, etc.

2. **Versão oficial do framework (`go.laravel.com v0.2.0`):**
   - O projeto utiliza `go.laravel.com v0.2.0` (latest, default do scaffold), com `routes/channels.go` usando assinatura tipada `func(_ *web.Request, _ *models.User) (bool, error)` (importando `app/models`) e policies (`auth.Ability` / `auth.GuestAbility`) recebendo `context.Context` como primeiro parâmetro.
   - Docs da versão instalada ficam em `~/go/pkg/mod/go.laravel.com@v0.2.0/docs` (ver especialmente `~/go/pkg/mod/go.laravel.com@v0.2.0/docs/upgrade.md`).

3. **Vite em `127.0.0.1` (evitar tela branca por `[::1]`):**
   - Com `server.host: 'localhost'`, o Vite pode escutar apenas em `[::1]:5173` enquanto o HTML referencia IPv4, deixando `<div id="app">` vazio.
   - Solução: configurar `server.host: '127.0.0.1'` e `server.hmr.host: '127.0.0.1'` em `vite.config.ts`.

4. **Drivers (`postgres` + `sqlite`), dev vs `:memory:` em testes:**
   - Os dois drivers (`go.laravel.com/db/postgres` e `go.laravel.com/db/sqlite`) estão registrados em `bootstrap/app.go` (`Drivers: []db.Driver{postgres.Driver, sqlite.Driver}`).
   - `.env` / `.env.example` usam `DATABASE_URL=sqlite:storage/database.sqlite` (ignorado em `.gitignore` via `/storage/*.sqlite*`) e `DB_STICKY=true` (padrão no `v0.2.0`).
   - Como `SESSION_DRIVER=database` e `CACHE_STORE=database`, `storage/database.sqlite` precisa estar migrado (`~/.laravel/bin/laravel migrate`) para o servidor local responder às rotas `web`.
   - `tests/tests.go` sobrescreve `DATABASE_URL: "sqlite::memory:"`, `QUEUE_CONNECTION: "sync"`, `SESSION_DRIVER: "memory"`, `CACHE_STORE: "memory"`, `INERTIA_SSR: "false"` e usa `laraveltest.RefreshDatabase`. Há um teste-guarda em `tests/feature/shell_test.go` garantindo que `storage/database.sqlite` não é modificado pelos testes.

5. **CSRF + Inertia v3 + SSR desligado:**
   - `INERTIA_SSR=false` (SSR não é usado).
   - `resources/views/app.html` inclui `<meta name="csrf-token" content="{{csrfToken}}">` para `fetch` (como o `offlineSync`) além do cookie `XSRF-TOKEN` lido pelo cliente Inertia e validação `Sec-Fetch-Site`.
   - `{{.Body}}` no `v0.2.0` renderiza `<script data-page="app" type="application/json">...</script><div id="app"></div>`, compatível com `resources/js/lib/inertiaPage.ts`.

6. **`html/template` dentro de `<style>` (`ZgotmplZ`):**
   - O Go `html/template` escapa strings interpoladas diretamente dentro de `<style>` como `ZgotmplZ`. Na Fase 0 as CSS vars (`--team-primary`, `--team-primary-text`, `--team-secondary`) são estáticas em `app.html`; nas Fases 1/3, passar valores tipados como `template.CSS` ou definir via `style` inline seguro/classes.

7. **Fontes self-hosted (sem Bunny CDN):**
   - `{{vite}}` no Laravel Go não injeta fontes do plugin Bunny. Os 6 arquivos `.woff2` (`Plus Jakarta Sans` 500–800 e `Barlow Condensed` 700–800) foram copiados para `public/fonts/` (licença SIL OFL e atribuição em `public/fonts/OFL.txt`) e declarados via `@font-face` com nomes estáveis em `/fonts/` em `resources/css/app.css`.
   - A UI usa `.woff2` self-hosted; a Fase 8 usa TTF/OTF porque `opentype` não lê `.woff2`.

8. **`ErrorPage` omitido na Fase 0:**
   - `origin/main` do app PHP não possui `resources/js/pages/Error.vue`. Por isso, `ErrorPage` foi omitido em `inertia.Middleware` na Fase 0 para que 404/500 usem o tratamento padrão sem falhar ao procurar um componente Vue inexistente.

9. **Ajustes no frontend legado na Fase 0:**
   - `resources/js/layouts/auth/AuthSimpleLayout.vue` importava `@/routes` (Wayfinder, removido) e `@/components/AppLogoIcon.vue` (inexistente em `origin/main`). O link foi trocado para `href="/"` e o ícone substituído por `<img src="/logo.png" ... />`.
   - `tests/Unit/balancedDraw.test.mjs` (`npm run test:balanced-draw`) passa nos testes JS locais até a linha 84, onde executa `php tests/Unit/balancedDrawFixture.php` (paridade PHP→TS prevista para a Fase 4). Os outros 8 scripts `tests/Unit/*.mjs` passam 100% sem PHP/servidor.
