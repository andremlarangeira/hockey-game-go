# Hockey Game (Laravel Go)

Aplicação web para gerenciamento de partidas, jogadores, sorteio de times, estatísticas e campeonatos de hóquei inline, reescrita em **Laravel Go** (`go.laravel.com v0.4.0`) com frontend em **Vue 3 + Inertia.js + TypeScript + Tailwind CSS v4**.

## Funcionalidades

- **Partidas em tempo real:** placar ao vivo, cronômetro, controle de gols e assistências, alertas sonoros e suporte offline com fila local de sincronização.
- **Jogadores e time:** cadastro de jogadores com fotos, configuração do perfil/escudo do time e histórico completo.
- **Sorteio balanceado:** montagem equilibrada de times para jogos amistosos.
- **Estatísticas:** ranking de artilheiros, assistências, aproveitamento e histórico por jogador.
- **Campeonatos:** gestão de fases de grupos, mata-mata, critérios de desempate e regras configuráveis.
- **Links públicos e Open Graph:** páginas públicas para partidas, jogadores e campeonatos, com geração automática de imagens PNG para compartilhamento.
- **Migração PHP → Go:** comando nativo `migrate:from-php` (transacional, idempotente e com `--dry-run`) para migrar bancos PostgreSQL vindos da versão em PHP Laravel.

## Stack

- **Backend:** Go `1.27`, Laravel Go (`go.laravel.com v0.4.0`), `pgx/v5`
- **Frontend:** Vue `3.5`, Inertia.js (`@inertiajs/vue3`), TypeScript, Tailwind CSS `v4`, Vite Plus
- **Banco de dados:** SQLite (desenvolvimento e testes) e PostgreSQL (produção)
- **Testes:** `go test -race`, testes unitários Node e testes E2E com Playwright

## Requisitos

- **Go** `1.27+`
- **Node.js** `22.18+` (ou `24.11+` / `26+`)
- **SQLite** (padrão local) ou **PostgreSQL** (produção e testes de migração)

## Rodando localmente

1. Clone o repositório e configure o ambiente:

```bash
git clone https://github.com/andremlarangeira/hockey-game-go.git
cd hockey-game-go
cp .env.example .env
```

2. Gere a chave da aplicação, instale as dependências e rode as migrations:

```bash
go run . key:generate
npm install
go run . migrate
```

3. Inicie o servidor Go (com hot reload via Air) e o Vite juntos:

```bash
npm run dev
```

A aplicação ficará disponível em `http://localhost:8000`.

## Variáveis de ambiente principais

Veja todas as opções em `.env.example`. Em produção, garanta especialmente:

- `APP_ENV=production` e `APP_DEBUG=false`
- `APP_KEY` — chave de criptografia da aplicação
- `APP_URL` — URL pública HTTPS da aplicação
- `APP_DISPLAY_TIMEZONE=America/Sao_Paulo`
- `DATABASE_URL` — string de conexão PostgreSQL (`postgres://...`)
- `SESSION_DRIVER=database` e `SESSION_SECURE_COOKIE=true`
- `CACHE_STORE=database`
- `MEDIA_DISK=public` (ou `s3` com as variáveis `AWS_*`)
- `REGISTRATION_ENABLED=false` (habilite apenas se quiser permitir novos cadastros)

## Build de produção

```bash
npm run build
go build -o app .
```

Para executar migrations no deploy:

```bash
./app migrate --force
```

## Testes e qualidade

### Backend (Go)

```bash
gofmt -l .
go vet ./...
go test -race -count=1 ./...
```

Para rodar a suíte Go contra PostgreSQL:

```bash
DATABASE_URL="postgres://usuario:senha@127.0.0.1:5432/hockey_test?sslmode=disable" \
  go test -race -count=1 ./...
```

### Frontend e E2E

```bash
npm run types:check
npm run check
npm run test:e2e:all
```

## Migração da versão PHP Laravel

O passo a passo completo — incluindo backup, pré-checagens SQL somente leitura, sincronização de mídia, execução em `--dry-run`, virada com `./app migrate:from-php` e smoke test — está documentado em [`docs/MIGRACAO_PHP_GO.md`](docs/MIGRACAO_PHP_GO.md).
