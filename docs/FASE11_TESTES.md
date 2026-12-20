# Fase 11 — Placar ao Vivo de Campeonato, Links Públicos e Imagens OG

## 1. Escopo Entregue

- **Placar ao vivo (`championships/GameLive`):**
  - `GET /campeonatos/{championship}/jogos/{game}` (`championships.games.live`) em `handlers/championshipgames/games.go` (`ShowLive`) e `handlers/championships/presenter.go` (`LiveGameProps`), entregando todas as props esperadas por `resources/js/pages/championships/GameLive.vue` (`championship`, `game` com `home_team`/`away_team`/`events`/`clock_settings`/`overtime_minutes`/`max_assists`/`max_assists_per_goal`, `teams`, `rosters`, `events`, `clock_settings`, `overtime_minutes`, `max_assists`, `sounds`).
  - Ações ao vivo preservadas e verificadas: iniciar, registrar gol (idempotente por `client_uuid`), registrar shootout/pênaltis (idempotente por `client_uuid`), remover evento por ID numérico ou `client_uuid` (idempotente), finalizar (idempotente), reabrir e agendar.
- **Links públicos de campeonato + Telas públicas (`public/championships/Show` e `public/championships/Game`):**
  - Tenancy em `tenancy/public_links.go`: `EnableChampionshipPublicLink`, `RegenerateChampionshipPublicLink`, `DisableChampionshipPublicLink`, `ResolvePublicChampionship`, `ResolvePublicChampionshipGame` — token aleatório de 40 caracteres `[A-Za-z0-9]` via `crypto/rand`, hash SHA-256 para lookup em portão SQL único (`public_token_hash = ? AND public_enabled_at IS NOT NULL`), ciphertext `crypt.Encrypted` apenas para exibição ao dono, bloqueio cross-tenant e `404` uniforme (`ErrPublicLinkNotFound`).
  - Serviço transacional auditado em `services/championships/public_link.go`: `EnablePublicLink`, `RegeneratePublicLink`, `DisablePublicLink` com `LockChampionship` e logs `public_link_enabled`, `public_link_regenerated`, `public_link_disabled` (sem jamais gravar o token em snapshots).
  - Handlers autenticados em `handlers/championshippubliclinks/championshippubliclinks.go`: `POST /campeonatos/{championship}/link-publico`, `POST /campeonatos/{championship}/link-publico/regenerar`, `DELETE /campeonatos/{championship}/link-publico` (suportando Inertia redirect + flash e fetch JSON `{enabled, url}`).
  - `handlers/championships/championships.go` + `presenter.go`: `championships/Show` expõe `public_link` (`enabled` + `url`) real a partir de `PublicEnabledAt`/`PublicTokenEnc`.
  - Handlers públicos em `handlers/publicchampionships/publicchampionships.go`: `GET /p/campeonatos/{token}` (`public.championships.show` → `public/championships/Show`) e `GET /p/campeonatos/{token}/jogos/{game}` (`public.championships.games.show` → `public/championships/Game`), sob `throttlePublicByIP` (`120/min`, balde `public`), headers `X-Robots-Tag: noindex, nofollow` e `Referrer-Policy: no-referrer`, suporte completo a partial reload `only` do Inertia (`championship,games,standings,stats` e `game,events`), e meta tags OG/Twitter via `head.Merge` + `support.AppRouteURL` (fail-closed, sem host-header injection).
- **Imagens OG de campeonato (`shareimage` + grupo `Bare`):**
  - `shareimage/shareimage.go` e `shareimage/renderer.go`: `ChampionshipData`, `ChampionshipGameData`, `RenderChampionship`, `RenderChampionshipGame`, `ChampionshipHash`/`ChampionshipETag`, `ChampionshipGameHash`/`ChampionshipGameETag`, `Renderer.RenderChampionship` e `Renderer.RenderChampionshipGame` (semáforo compartilhado, cache LRU `6 MiB`/`128` entradas, fontes TTF OFL embutidas).
  - `routes/web.go` (`routes.PublicImages` no grupo `Bare`, sem sessão, sem CSRF e sem `Set-Cookie`, sob `throttlePublicByIP`):
    - `GET /p/campeonatos/{token}/imagem.png` (`public.championships.image`)
    - `GET /p/campeonatos/{token}/jogos/{game}/imagem.png` (`public.championships.games.image`)
  - Resolução SQL antes do `ETag`/`304 Not Modified`, `404` uniforme para token inválido/revogado/jogo fora do campeonato, `503` + `Retry-After: 1` + `Cache-Control: no-store` quando o semáforo está saturado.
- **Ajustes recomendados da revisão da Fase 10:**
  1. `docs/FASE10_TESTES.md`: todos os 44 links absolutos de sistema de arquivos substituídos por caminhos relativos ao repositório (`0` links absolutos restantes).
  2. `services/championships/stages.go` (`SummaryFromLoaded`, `SummaryFromModels`) + `handlers/championships/presenter.go` (`ShowProps`, `SummaryProps`): eliminada a releitura duplicada de campeonato/equipes/jogadores/jogos ao calcular o resumo.
  3. `rules/messages.go` (`MaxRasterImageDimension = 4096`) e `services/championships/engine.go` (`MaxLogoDimension = 4096`): limite máximo de `4096×4096` pixels no `DecodeConfig` do upload de escudo de equipe.

---

## 2. Mapa de Testes Portados (PHP → Go) e Cobertura Nova

### 2.1 `tests/Feature/Championships/PublicChampionshipTest.php` → `tests/feature/public_championship_test.go`

| Caso PHP (`PublicChampionshipTest.php`) | Teste Go equivalente | Cobertura |
|---|---|---|
| `convidado vê o campeonato e a partida pública com cabeçalhos de privacidade e somente dados permitidos` | `TestPublicChampionshipGuestViewPrivacyHeadersAndNoPrivateData` | `200`, `X-Robots-Tag`, `Referrer-Policy`, ausência de chaves privadas (`user_id`, `email`, `client_uuid`, `manual_tie_resolutions`, `audit*`, `logo_path`, `rules`, `public_token*`, `championship.id`), paridade de `standings`/`stats` com `engine.Summary`, `poll_interval_ms` (`5000` ao vivo → `nil` encerrado), partial reload `only` do Inertia e meta tags OG/Twitter blindadas contra `Host`/`X-Forwarded-Host`. |
| `link público só resolve links ativos e nunca atravessa campeonatos ou contas` | `TestPublicChampionshipTokenResolutionIsolationAndLifecycle` | Ativação, exibição em `championships/Show`, 404 uniforme para token curto/inválido/inexistente/revogado/de outro recurso (jogador) e jogo de outro campeonato/outro tenant/não numérico, rotação na reativação pós-desativação e na regeneração. |
| `somente GET é público, as mutações exigem autenticação e o proprietário audita o ciclo do link` | `TestPublicChampionshipReadOnlyAuthAndAuditLogs` | Guest redireciona `/login`, outro tenant recebe `404`, `POST`/`DELETE` em `/p/campeonatos*` retornam `405`, idempotência no `store`, e `>= 4` entradas em `championship_audit_logs` (`public_link_enabled`, `public_link_regenerated`, `public_link_disabled`) sem vazar token no snapshot. |

### 2.2 Cobertura Adicional da Fase 11

| Área | Teste | Arquivo |
|---|---|---|
| Rate limit compartilhado (`public`, `120/min`/IP) | `TestPublicChampionshipRateLimited120PerMinutePerIP` | `tests/feature/public_championship_test.go` |
| Imagens OG `Bare`, sem `Set-Cookie`/sessão, pixels, `HEAD`, `ETag`/`304`, LRU, revogação e saturação `503` | `TestPublicChampionshipShareImagesBareETag304LRURevocationAnd503` | `tests/feature/public_championship_test.go` |
| Placar ao vivo (`championships/GameLive`), props, escopo e idempotência (`client_uuid`) | `TestChampionshipLiveGamePageAndActions` | `tests/feature/public_championship_test.go` |
| Limite de dimensões `4096×4096` no escudo de equipe | `TestChampionshipTeamLogoRejectsDimensionsAbove4096` | `tests/feature/public_championship_test.go` |
| Isolamento cross-tenant em todas as rotas de campeonato (incluindo `GameLive` e `link-publico*`) | `TestChampionshipHttpEveryRouteIsolatedCrossTenant` | `tests/feature/championship_http_test.go` |
| Isolamento cross-tenant e AST de funções `tenancy/public_links.go` | `TestCrossTenantAggregate_PublicLinks`, `TestAllTenancyAggregatesHaveCrossTenantTests`, `TestUpdatePublicLinkColumnsCrossTenantBlocked` | `tests/feature/tenancy_aggregates_isolation_test.go`, `tenancy/public_links_test.go` |
| Renderização pura, faixas limpas, fallback e ETag/LRU de campeonato | `TestRenderChampionshipAndGameLayoutPixelsStripesAndFallback`, `TestChampionshipETagChangesForEveryFieldAndRendererCache` | `shareimage/shareimage_test.go`, `shareimage/renderer_test.go` |
| Concorrência em `client_uuid` de gol/shootout e finalização | `TestChampionshipConcurrentRecordGoalSameClientUUID`, `TestChampionshipConcurrentRecordShootoutSameClientUUID`, `TestChampionshipConcurrentFinishGame` | `tests/feature/championship_concurrency_test.go` |

---

## 3. E2E Playwright (`tests/Browser/championships.mjs` + `scripts/e2e.sh`)

- `tests/Browser/championships.mjs` atualizado para exercitar no navegador real (além da gestão completa de campeonato da Fase 10):
  1. Navegação pela UI até `GET /campeonatos/{id}/jogos/{game}` (`championships/GameLive`), início da partida via modal, registro de gol pelo modal (autor → sem assistência), validação do placar `1`, finalização via modal e retorno ao campeonato.
  2. Ativação do link público na UI de `championships/Show` (`Ativar link público`).
  3. Acesso em contexto anônimo (`guestContext`) a `/p/campeonatos/{token}` e `/p/campeonatos/{token}/jogos/{game}`, validando conteúdo, ausência de controles de gestão, tags `og:image`/`twitter:image` e `GET` anônimo de ambas as imagens PNG (`200`, `image/png`, `nosniff`, `max-age=300`, sem `Set-Cookie`, assinatura PNG válida).
  4. Regeneração do link público (antigo → `404`, novo → `200`) e desativação (páginas e imagens → `404`), com `0` `console.error` e `0` `pageerror`.
