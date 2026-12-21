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

### 2. Pré-checagens SQL em produção (somente leitura)

Antes de iniciar a migração (pode ser executado inclusive antes da janela de manutenção, pois todas as queries são **somente leitura**), rode as três checagens abaixo no PostgreSQL de produção. **Todas devem retornar 0 linhas.**

#### 2.1 Duplicidades em `(user_id, client_uuid)` em `matches`

```sql
SELECT user_id, client_uuid, COUNT(*) AS total
FROM matches
WHERE client_uuid IS NOT NULL
GROUP BY user_id, client_uuid
HAVING COUNT(*) > 1;
```

#### 2.2 Duplicidades de `public_token` em `matches`, `players` e `championships`

```sql
SELECT 'matches' AS tabela, public_token, COUNT(*) AS total
FROM matches
WHERE public_token IS NOT NULL AND btrim(public_token) <> ''
GROUP BY public_token
HAVING COUNT(*) > 1
UNION ALL
SELECT 'players' AS tabela, public_token, COUNT(*) AS total
FROM players
WHERE public_token IS NOT NULL AND btrim(public_token) <> ''
GROUP BY public_token
HAVING COUNT(*) > 1
UNION ALL
SELECT 'championships' AS tabela, public_token, COUNT(*) AS total
FROM championships
WHERE public_token IS NOT NULL AND btrim(public_token) <> ''
GROUP BY public_token
HAVING COUNT(*) > 1;
```

#### 2.3 Aderência de `championships.rules` aos limites e enums aceitos pelo Go

O domínio Go (`championships.Rules`) aceita chaves em `snake_case` ou `camelCase` (aplicando defaults para chaves ausentes) e valida:
- Estrutura JSON do tipo objeto (ou `[]` legado, tratado como defaults).
- `knockout_tie_resolution` em `('overtime_then_shootout', 'shootout_only')`.
- `tie_break_order` como lista sem repetições de critérios em `('points', 'head_to_head', 'wins', 'goal_difference', 'goals_for', 'fewest_goals_against', 'manual_draw')`.
- Limites numéricos inteiros: `groups_count` (`1..8`), `qualifiers_per_group` (`1..16`), `extra_best_qualifiers` (`>= 0`), total de classificados `(groups_count * qualifiers_per_group) + extra_best_qualifiers` (`2..16`), `max_assists_per_goal` (`0..2`), `period_minutes` (`1..120`), `periods_count` (`1..6`), `overtime_minutes` (`1..60`), `rest_seconds` (`0..3600`), `countdown_seconds` (`0..120`) e pontuações `points_win`, `points_draw`, `points_loss`, `points_overtime_win`, `points_overtime_loss` (`0..10`).

```sql
WITH normalized AS (
  SELECT
    id,
    name,
    rules,
    rules::jsonb AS rules_jsonb
  FROM championships
),
parsed AS (
  SELECT
    id,
    name,
    rules,
    rules_jsonb,
    jsonb_typeof(rules_jsonb) AS rules_type,
    COALESCE(rules_jsonb->>'groups_count', rules_jsonb->>'groupsCount', '2') AS groups_count,
    COALESCE(rules_jsonb->>'qualifiers_per_group', rules_jsonb->>'qualifiersPerGroup', '2') AS qualifiers_per_group,
    COALESCE(rules_jsonb->>'extra_best_qualifiers', rules_jsonb->>'extraBestQualifiers', '0') AS extra_best_qualifiers,
    COALESCE(rules_jsonb->>'max_assists_per_goal', rules_jsonb->>'maxAssistsPerGoal', '2') AS max_assists_per_goal,
    COALESCE(rules_jsonb->>'period_minutes', rules_jsonb->>'periodMinutes', '10') AS period_minutes,
    COALESCE(rules_jsonb->>'periods_count', rules_jsonb->>'periodsCount', '2') AS periods_count,
    COALESCE(rules_jsonb->>'overtime_minutes', rules_jsonb->>'overtimeMinutes', '5') AS overtime_minutes,
    COALESCE(rules_jsonb->>'rest_seconds', rules_jsonb->>'restSeconds', '120') AS rest_seconds,
    COALESCE(rules_jsonb->>'countdown_seconds', rules_jsonb->>'countdownSeconds', '5') AS countdown_seconds,
    COALESCE(rules_jsonb->>'points_win', rules_jsonb->>'pointsWin', '3') AS points_win,
    COALESCE(rules_jsonb->>'points_draw', rules_jsonb->>'pointsDraw', '1') AS points_draw,
    COALESCE(rules_jsonb->>'points_loss', rules_jsonb->>'pointsLoss', '0') AS points_loss,
    COALESCE(rules_jsonb->>'points_overtime_win', rules_jsonb->>'pointsOvertimeWin', '2') AS points_overtime_win,
    COALESCE(rules_jsonb->>'points_overtime_loss', rules_jsonb->>'pointsOvertimeLoss', '1') AS points_overtime_loss,
    COALESCE(rules_jsonb->>'knockout_tie_resolution', rules_jsonb->>'knockoutTieResolution', 'overtime_then_shootout') AS knockout_tie_resolution,
    COALESCE(
      NULLIF(rules_jsonb->'tie_break_order', 'null'::jsonb),
      NULLIF(rules_jsonb->'tieBreakOrder', 'null'::jsonb)
    ) AS tie_break_order
  FROM normalized
)
SELECT id, name, rules
FROM parsed
WHERE
  (rules_type IS DISTINCT FROM 'object' AND rules_jsonb IS DISTINCT FROM '[]'::jsonb)
  OR knockout_tie_resolution NOT IN ('overtime_then_shootout', 'shootout_only')
  OR CASE
       WHEN tie_break_order IS NULL THEN false
       WHEN jsonb_typeof(tie_break_order) <> 'array' THEN true
       ELSE EXISTS (
         SELECT 1
         FROM jsonb_array_elements(tie_break_order) elem
         WHERE jsonb_typeof(elem) <> 'string'
            OR (elem #>> '{}') NOT IN (
              'points', 'head_to_head', 'wins', 'goal_difference',
              'goals_for', 'fewest_goals_against', 'manual_draw'
            )
       ) OR (
         SELECT COUNT(*) <> COUNT(DISTINCT elem #>> '{}')
         FROM jsonb_array_elements(tie_break_order) elem
       )
     END
  OR CASE WHEN groups_count ~ '^-?[0-9]{1,9}$' THEN groups_count::int NOT BETWEEN 1 AND 8 ELSE true END
  OR CASE WHEN qualifiers_per_group ~ '^-?[0-9]{1,9}$' THEN qualifiers_per_group::int NOT BETWEEN 1 AND 16 ELSE true END
  OR CASE WHEN extra_best_qualifiers ~ '^-?[0-9]{1,9}$' THEN extra_best_qualifiers::int < 0 ELSE true END
  OR CASE
       WHEN groups_count ~ '^-?[0-9]{1,9}$'
        AND qualifiers_per_group ~ '^-?[0-9]{1,9}$'
        AND extra_best_qualifiers ~ '^-?[0-9]{1,9}$'
       THEN ((groups_count::bigint * qualifiers_per_group::bigint) + extra_best_qualifiers::bigint) NOT BETWEEN 2 AND 16
       ELSE true
     END
  OR CASE WHEN max_assists_per_goal ~ '^-?[0-9]{1,9}$' THEN max_assists_per_goal::int NOT BETWEEN 0 AND 2 ELSE true END
  OR CASE WHEN period_minutes ~ '^-?[0-9]{1,9}$' THEN period_minutes::int NOT BETWEEN 1 AND 120 ELSE true END
  OR CASE WHEN periods_count ~ '^-?[0-9]{1,9}$' THEN periods_count::int NOT BETWEEN 1 AND 6 ELSE true END
  OR CASE WHEN overtime_minutes ~ '^-?[0-9]{1,9}$' THEN overtime_minutes::int NOT BETWEEN 1 AND 60 ELSE true END
  OR CASE WHEN rest_seconds ~ '^-?[0-9]{1,9}$' THEN rest_seconds::int NOT BETWEEN 0 AND 3600 ELSE true END
  OR CASE WHEN countdown_seconds ~ '^-?[0-9]{1,9}$' THEN countdown_seconds::int NOT BETWEEN 0 AND 120 ELSE true END
  OR CASE WHEN points_win ~ '^-?[0-9]{1,9}$' THEN points_win::int NOT BETWEEN 0 AND 10 ELSE true END
  OR CASE WHEN points_draw ~ '^-?[0-9]{1,9}$' THEN points_draw::int NOT BETWEEN 0 AND 10 ELSE true END
  OR CASE WHEN points_loss ~ '^-?[0-9]{1,9}$' THEN points_loss::int NOT BETWEEN 0 AND 10 ELSE true END
  OR CASE WHEN points_overtime_win ~ '^-?[0-9]{1,9}$' THEN points_overtime_win::int NOT BETWEEN 0 AND 10 ELSE true END
  OR CASE WHEN points_overtime_loss ~ '^-?[0-9]{1,9}$' THEN points_overtime_loss::int NOT BETWEEN 0 AND 10 ELSE true END;
```

> **Se qualquer pré-checagem retornar linhas:** **não execute `migrate:from-php` ainda.** Resolva os registros inconsistentes antes da virada (deduplicando ou corrigindo `client_uuid`/`public_token` repetidos e ajustando `championships.rules` para valores válidos), gere um novo backup e rode novamente as pré-checagens até que todas retornem 0 linhas.

---

### 3. Configurar variáveis de ambiente do binário Go

Garanta que o ambiente onde o binário compilado (`./app`) vai rodar possui no mínimo:

```ini
APP_ENV=production
APP_URL=https://<seu-dominio-de-producao>
APP_KEY=base64:<chave-aes-256-gerada-com-key:generate>
DATABASE_URL=postgres://<usuario>:<senha>@<host>:<porta>/<banco>?sslmode=require
SESSION_DRIVER=database
SESSION_SECURE_COOKIE=true
CACHE_STORE=database
MEDIA_DISK=public
```

> **Atenção sobre `APP_KEY`:**
> - `APP_KEY` deve ser uma chave válida de 32 bytes (`base64:...`). Para gerar uma nova chave se ainda não houver uma definida para o ambiente Go, execute `./app key:generate --show` (ou mantenha a mesma chave AES-256 válida do ambiente se já estiver no formato `base64:...`).
> - Depois que `migrate:from-php` cifrar `public_token_enc` com essa chave, **não troque `APP_KEY` sem manter a chave anterior em `APP_PREVIOUS_KEYS`**.
> - O comando nunca imprime tokens públicos, ciphertexts, senhas ou `APP_KEY` na saída.

---

### 4. Migrar ou sincronizar mídia (fotos de jogadores, logo do time e escudos)

A aplicação Go usa o disco indicado por `MEDIA_DISK` (padrão `public`) para armazenar e servir `jogadores/<user_id>/...` (`players.photo_path`), `logos/<user_id>/...` (`users.logo_path`) e `championships/<user_id>/logos/...` (`championship_teams.logo_path`).

- **Disco local (`MEDIA_DISK=public`):** no Go, o disco `public` aponta para `storage/app/public/` (servido em `/storage`; note que `PUBLIC_DISK_ROOT` é bloqueado quando `APP_ENV=production`). Copie/sincronize o conteúdo de `storage/app/public/` da instalação PHP para o diretório `storage/app/public/` do ambiente Go preservando permissões e estrutura de subpastas:

  ```shell
  rsync -avh --progress <dir-php>/storage/app/public/ <dir-go>/storage/app/public/
  ```

- **Bucket S3 / Cloudflare R2 (`MEDIA_DISK=s3`):** aponte o ambiente Go para o **mesmo bucket** usado pelo PHP configurando as variáveis lidas pelo disco `s3` do framework:

  ```ini
  MEDIA_DISK=s3
  AWS_ACCESS_KEY_ID=<chave-de-acesso>
  AWS_SECRET_ACCESS_KEY=<segredo>
  AWS_DEFAULT_REGION=<regiao-ou-auto>
  AWS_BUCKET=<nome-do-bucket>
  # Para Cloudflare R2, MinIO ou outro provedor S3-compatível:
  AWS_ENDPOINT=https://<endpoint-s3-compativel>
  AWS_USE_PATH_STYLE_ENDPOINT=false
  # Opcional, caso use domínio público/CDN para montar URLs:
  AWS_URL=https://<url-publica-do-bucket>
  ```

  *(No Laravel Cloud com bucket público anexado como `"public"`, o framework registra o disco automaticamente via `LARAVEL_CLOUD_DISK_CONFIG`, mantendo `MEDIA_DISK=public`.)*

---

### 5. Executar simulação (`--dry-run`)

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

### 6. Aplicar a migração

Com o `--dry-run` revisado, execute a migração real:

```shell
./app migrate:from-php
```

A execução roda inteira em uma única transação PostgreSQL (com `SET LOCAL lock_timeout = '10s'` para falhar rápido caso algum processo legado segure lock durante a janela de manutenção). Em caso de qualquer erro (guardrail, chave inválida, timeout de lock, violação de unicidade ou falha na validação de tokens), o PostgreSQL faz rollback automático e o banco permanece intacto.

Opcionalmente, você pode confirmar a idempotência conferindo `--dry-run` novamente logo após:

```shell
./app migrate:from-php --dry-run
```

O resultado deve indicar que o banco já está totalmente alinhado com o schema Go.

---

### 7. Conferir `migrate:status` e testar `migrate` (no-op)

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

### 8. Subir a aplicação Go e executar o checklist de smoke test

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
