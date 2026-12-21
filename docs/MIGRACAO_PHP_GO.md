# Migração de Produção: PHP Laravel -> Laravel Go (PostgreSQL)

Este guia descreve o procedimento oficial para migrar o banco de dados PostgreSQL de produção do **Hockey Game (PHP Laravel)** para o **Hockey Game (Laravel for Go)** usando o comando `migrate:from-php`.

---

## O que o comando `migrate:from-php` faz

Em uma **única transação PostgreSQL** (tudo ou nada) e de forma **100% idempotente**:

1. **Links públicos (`matches`, `players`, `championships`):**
   - Adiciona `public_token_hash char(64)` e `public_token_enc text`.
   - Converte todos os `public_token` existentes (não nulos/não vazios) para hash SHA-256 + texto cifrado com `APP_KEY` (mesmo formato de `crypt.Encrypted[string]`).
   - Valida que nenhum token ativo ficou sem conversão antes de remover o esquema legado (se falhar, faz rollback completo).
   - Garante as constraints únicas `<tabela>_public_token_hash_unique` e remove `<tabela>_public_token_unique` + coluna legada `public_token`.
   - Em reexecuções posteriores, não re-cifra tokens já convertidos.
2. **Sessões e cache (`sessions`, `cache`, `cache_locks`):**
   - Quando as colunas ainda estão em formato inteiro (`sessions.last_activity`, `cache.expiration`, `cache_locks.expiration`), limpa os dados legados da tabela e converte o tipo para `timestamp(6) without time zone NOT NULL`, garantindo os índices esperados (`sessions_last_activity_index`, `sessions_user_id_index`, `cache_expiration_index`, `cache_locks_expiration_index`).
   - Quando já estão em `timestamp without time zone`, preserva todas as sessões e entradas de cache ativas.
3. **Índices e constraints:**
   - Remove a constraint/índice global `matches_client_uuid_unique` e garante `matches_user_id_client_uuid_unique` em `(user_id, client_uuid)`.
   - Garante o índice `goals_match_id_index` em `goals (match_id)`.
   - Alinha nomes divergentes de índices/constraints em `championship_audit_logs`, `championship_games`, `championship_players` e `player_relinks`.
4. **Alinhamento de `migrations`:**
   - Registra na tabela `migrations` todas as migrations oficiais do Go (`database/migrations.All`) que ainda não estiverem presentes, usando `COALESCE(MAX(batch), 0) + 1`.

> **Preservação por segurança:** tabelas extras do PHP (`jobs`, `job_batches`, `failed_jobs`, `passkeys`, `password_reset_tokens`) e colunas extras em `users` (`two_factor_secret`, `two_factor_recovery_codes`, `two_factor_confirmed_at`) **não são removidas nem alteradas** por este comando.

---

## Passo a passo da virada em produção

### 1. Janela de manutenção e backup prévio (obrigatório)

Antes de qualquer alteração no banco de produção:

1. Coloque a aplicação PHP em manutenção (ou pause o tráfego de escrita) para evitar gravações durante a conversão.
2. Gere um backup lógico completo em formato customizado (`pg_dump -Fc`) e confirme a integridade do arquivo:

```shell
export BACKUP_FILE="hockey_prod_pre_go_$(date -u +%Y%m%dT%H%M%SZ).dump"

pg_dump "$DATABASE_URL" \
  --format=custom \
  --no-owner \
  --no-privileges \
  --file="$BACKUP_FILE"

pg_restore --list "$BACKUP_FILE" | head -n 30
ls -lh "$BACKUP_FILE"
```

Guarde o arquivo de backup fora do servidor antes de prosseguir.

---

### 2. Configurar variáveis de ambiente do binário Go

Garanta que o ambiente onde o binário compilado (`./app`) vai rodar possui no mínimo:

```ini
APP_ENV=production
APP_URL=https://<seu-dominio-de-producao>
APP_KEY=base64:<chave-aes-256-gerada-com-key:generate>
DATABASE_URL=postgres://<usuario>:<senha>@<host>:<porta>/<banco>?sslmode=require
SESSION_DRIVER=database
CACHE_STORE=database
MEDIA_DISK=public
```

> **Atenção sobre `APP_KEY`:**
> - `APP_KEY` deve ser uma chave válida de 32 bytes (`base64:...`). Para gerar uma nova chave se ainda não houver uma definida para o ambiente Go, execute `./app key:generate --show` (ou mantenha a mesma chave AES-256 válida do ambiente se já estiver no formato `base64:...`).
> - Depois que `migrate:from-php` cifrar `public_token_enc` com essa chave, **não troque `APP_KEY` sem manter a chave anterior em `APP_PREVIOUS_KEYS`**.
> - O comando nunca imprime tokens públicos, ciphertexts, senhas ou `APP_KEY` na saída.

---

### 3. Executar simulação (`--dry-run`)

Inspecione o plano de migração sem gravar nada no banco:

```shell
./app migrate:from-php --dry-run
```

Confira na saída:
- Contagens de registros preservados (`users`, `players`, `matches`, `match_players`, `goals`, `championships`).
- Quantidade de tokens públicos detectados para conversão em `matches`, `players` e `championships`.
- Conversão planejada para `sessions.last_activity`, `cache.expiration` e `cache_locks.expiration`.
- Ajustes de índices/constraints planejados (`matches_client_uuid_unique` -> `matches_user_id_client_uuid_unique`, `goals_match_id_index` e renomeações de campeonatos/relinks).
- Quantidade de migrations Go que serão registradas no próximo batch.

---

### 4. Aplicar a migração

Com o `--dry-run` revisado, execute a migração real:

```shell
./app migrate:from-php
```

A execução roda inteira em uma única transação PostgreSQL. Em caso de qualquer erro (guardrail, chave inválida, violação ou falha na validação de tokens), o PostgreSQL faz rollback automático e o banco permanece intacto.

Opcionalmente, você pode confirmar a idempotência conferindo `--dry-run` novamente logo após:

```shell
./app migrate:from-php --dry-run
```

O resultado deve indicar que o banco já está totalmente alinhado com o schema Go.

---

### 5. Conferir `migrate:status` e testar `migrate` (no-op)

Verifique o status das migrations:

```shell
./app migrate:status
```

- Todas as migrations do Go devem constar como `ran` (**0 pendentes**).
- As migrations antigas do PHP continuarão listadas como `ran, not registered`, comportamento esperado para preservar o histórico da tabela `migrations`.

Em seguida, valide que o comando oficial de deploy `migrate --force` é no-op:

```shell
./app migrate --force
```

---

### 6. Subir a aplicação Go e executar o checklist de smoke test

Após direcionar o tráfego para o binário Go, valide os pontos abaixo:

- [ ] **Health check:** `GET /up` retorna HTTP `200`.
- [ ] **Login e sessão (`SESSION_DRIVER=database`):** autenticação com uma conta existente (hash bcrypt `$2y$` do PHP) funciona e mantém sessão autenticada ao navegar entre páginas (`/jogadores`, `/partidas`, `/estatisticas`, `/campeonatos`).
- [ ] **Cache (`CACHE_STORE=database`):** throttle de login/rotas públicas e operações de cache funcionam sem erros de tipo no PostgreSQL.
- [ ] **Dados de domínio preservados:** elencos, fotos/escudos, partidas gravadas, placares, gols, estatísticas e campeonatos exibem exatamente os mesmos números de antes da virada.
- [ ] **Links públicos existentes continuam válidos:**
  - [ ] Abrir uma URL já compartilhada de partida (`GET /p/partidas/<token>`) retorna HTTP `200` e `GET /p/partidas/<token>/imagem.png` gera PNG válido.
  - [ ] Abrir uma URL já compartilhada de jogador (`GET /p/jogadores/<token>`) retorna HTTP `200` e `GET /p/jogadores/<token>/imagem.png` gera PNG válido.
  - [ ] Abrir uma URL já compartilhada de campeonato (`GET /p/campeonatos/<token>`) retorna HTTP `200`.
  - [ ] Na tela autenticada do dono (partida, jogador ou campeonato com link ativo), o link exibido corresponde ao token original preservado (decifrado de `public_token_enc`).
- [ ] **Nova partida e `client_uuid`:** registrar uma nova partida (e reenviar em duplicidade) persiste corretamente e respeita a unicidade por `(user_id, client_uuid)`.
- [ ] **Preservação de estruturas extras do PHP:** confirmar que `jobs`, `job_batches`, `failed_jobs`, `passkeys`, `password_reset_tokens` e `users.two_factor_*` permanecem intactos caso precisem ser consultados ou limpos em uma etapa futura dedicada.

---

## Contingência / Rollback

- **Falha durante `migrate:from-php`:** a transação PostgreSQL é revertida automaticamente; basta corrigir a causa (ex.: `APP_KEY` ou conexão) e executar novamente.
- **Reversão pós-virada para o PHP:** caso seja necessário voltar ao app PHP após a virada, restaure o backup gerado no Passo 1 com `pg_restore --clean --if-exists --no-owner --no-privileges --dbname="$DATABASE_URL" "$BACKUP_FILE"`.
