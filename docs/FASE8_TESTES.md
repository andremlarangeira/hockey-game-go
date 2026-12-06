# Fase 8 — Mapa de Testes, Imagens OG e Fontes Embutidas

## 1. Cobertura de Testes Portados (PHP `31ae9f0` → Go)

### `tests/Feature/MatchTest.php` (parte OG/PNG) → `tests/feature/public_links_test.go`

| Teste PHP (`MatchTest.php`) | Teste Go equivalente | Observações / Cobertura |
|---|---|---|
| `página pública inclui Open Graph escapado e imagem PNG apenas para token ativo` | `TestPublicMatchPageOpenGraphEscapedAndRobotsMeta` | Cobre `og:image` e `twitter:image` absolutos ancorados em `APP_URL` (e escapados no HTML), `GET /p/partidas/{token}/imagem.png` retornando `200 image/png` `1200×630` com `Cache-Control: public, max-age=300, s-maxage=300`, `X-Content-Type-Options: nosniff`, `X-Robots-Tag: noindex, nofollow`, `Referrer-Policy: no-referrer`, `ETag` fraco, `HEAD` 200 sem corpo, e `404` sem `Cache-Control: public` após `public_enabled_at = NULL`. |
| `rota pública retorna 404 para token inválido ou partida com link desativado e não permite mutações` | `TestPublicMatchRouteIsolationUniform404AndReadOnlyMethods` | Estendido para `/p/partidas/{token}/imagem.png`: 404 uniforme (curto, caracteres inválidos, inexistente, desativado com hash real e `public_enabled_at = NULL`, revogado e token de jogador) sem `Cache-Control: public`, e `405` em `POST`/`DELETE`. |

### `tests/Feature/StatsTest.php` (parte OG/PNG) → `tests/feature/public_links_test.go`

| Teste PHP (`StatsTest.php`) | Teste Go equivalente | Observações / Cobertura |
|---|---|---|
| `página pública do jogador inclui Open Graph escapado, imagem PNG 200 para ativo, 404 para desativado e funciona para arquivado com selo` | `TestPublicPlayerPageOpenGraphEscapedAndArchivedBadge` | Cobre `og:image` e `twitter:image` absolutos e escapados, `GET /p/jogadores/{token}/imagem.png` `200 image/png` `1200×630` para jogador arquivado, `HEAD` 200 sem corpo, `404` sem `Cache-Control: public` após `public_enabled_at = NULL`, novo token na reativação (token antigo continua `404` na imagem) e `404` após `DELETE`. |
| `dono ativa, reutiliza, regenera e desativa o link público do cartão do jogador via redirect e via fetch JSON` | `TestPlayerPublicLinkLifecycleRedirectAndJSON` | Estendido para validar `/p/jogadores/{token}/imagem.png`: token antigo `404` após regeneração, token novo `200 image/png`, e `404` após desativação. |
| `isolamento do link público do jogador: visitante redireciona para login e outro usuário recebe 404` | `TestPlayerPublicLinkIsolationAndUniform404` | Estendido para `/p/jogadores/{token}/imagem.png`: 404 uniforme (curto, inválido, inexistente, revogado e token de partida) e `405` em `POST`/`DELETE`. |
| `dono ativa, reutiliza, regenera e desativa o link público da partida` | `TestMatchPublicLinkLifecycleRedirectAndJSON` | Estendido para validar `/p/partidas/{token}/imagem.png` em regeneração e desativação (tanto fluxo redirect quanto JSON). |

---

## 2. Testes Novos da Fase 8

| Área | Teste Go / E2E | O que garante |
|---|---|---|
| Pacote puro `shareimage` — cores e sanitização | `TestParseHexColor`, `TestSanitizeTextAndAdversarialInputsNoPanic` (`shareimage/shareimage_test.go`) | Table-driven: cores hex válidas/inválidas/injeção CSS → fallback `#166534` / `#f59e0b`; strings vazias, espaços, acentos pt-BR (NFC/NFD), bidi RTL `\u202e`, zero-width, spam de 500 combinantes, 10k chars, emoji, CJK, cirílico, ligaduras sem glifo e controle `\x00\n\t` sem panic, `<= 52` runas e tempo de render limitado. |
| Pacote puro `shareimage` — pixels/layout, concorrência e AST | `TestRenderMatchPNGLayoutPixelsAndFallback`, `TestRenderPlayerPNGLayoutPixelsArchivedAndFallback`, `TestRenderConcurrentRaceFree`, `TestShareImagePackageHasNoLaravelImports` (`shareimage/shareimage_test.go`) | Decodifica PNG `1200×630`; valida pixels de faixas `(10,300)`/`(1190,300)`, fundo navy `(600,10)`, card `(210,100)`, barras `(600,55)`/`(600,575)`, texto central desenhado, diferença de bytes para `Archived: true`, fallback de cores inválidas, execução concorrente sob `-race` e ausência de imports do framework/app. |
| Anti host-header injection em OG | `TestPublicShareImagesHostHeaderInjectionIgnored` (`tests/feature/public_share_images_test.go`) | `Host: evil.attacker.test` + `X-Forwarded-Host: evil.attacker.test` são ignorados; `og:url`, `og:image` e `twitter:image` usam estritamente `APP_URL`. |
| Isolamento multi-tenant + paridade de dados/pixels (partidas) | `TestPublicMatchImagesMultiTenantIsolationAndDataParity` (`tests/feature/public_share_images_test.go`) | 3 partidas com cores distintas em 2 tenants; valida `publicmatches.BuildImageData`, pixels `(10,300)`/`(1190,300)`/`(600,10)` de cada PNG retornado por HTTP e `404` para token de jogador. |
| Isolamento multi-tenant com `player.ID != user.ID` (jogadores) | `TestPublicPlayerImagesMultiTenantIsolationMisalignedIDs` (`tests/feature/public_share_images_test.go`) | 2 tenants com `player.ID != user.ID` e cores distintas; valida `publicplayers.BuildImageData`, pixels das faixas/barras/card no PNG HTTP e `404` para token de partida. |
| `HEAD` e `ETag` nas imagens | `TestPublicShareImagesHeadReturnsEmptyBodyAndContentLength` (`tests/feature/public_share_images_test.go`) | `HEAD` retorna `200` sem corpo, `Content-Length` igual ao `GET`, `ETag` fraco idêntico e headers completos. |
| Rate limit compartilhado (`public`) | `TestPublicLinksRateLimited120PerMinutePerIP` (`tests/feature/public_links_test.go`) | Após 120 hits de página no mesmo IP, `GET /p/jogadores/{token}/imagem.png` e `GET /p/partidas/{token}/imagem.png` retornam `429` (`X-RateLimit-Remaining: 0`, `Retry-After`), outro IP continua `200 image/png` e após `Travel(2m)` recupera. |
| Rotação de token nas imagens | `TestPublicLinkDisableClearsAllColumnsAndReenableRotatesToken` (`tests/feature/public_links_test.go`) | Confirma `/imagem.png` `200` ativo, `404` desativado e rotação para token novo após reativar (também quando apenas `public_enabled_at` foi limpo). |
| E2E Playwright anônimo | `tests/Browser/public.mjs` | Verifica títulos exatos (`Jogadores e presença - Hockey Game`, `Verdes × Azuis - Hockey Game`, `<nome> #<num> — Hockey Game` sem sufixo duplicado), `og:image`/`twitter:image` apontando para `/imagem.png`, `GET` anônimo `200 image/png` com assinatura PNG e cache/`nosniff`, e `404` após desativar. |
| Rotas `Bare` sem cookies/sessão | `TestPublicShareImagesBareNoCookiesAndNoSessionRows` (`tests/feature/public_share_images_test.go`) | Confirma `0` `Set-Cookie` em `200`, `HEAD`, `304` e `404` das imagens e contagem constante em `sessions` com `SESSION_DRIVER=database` (mata mutante `Bare removido`). |
| Semáforo de render e `503` | `TestPublicShareImagesSemaphoreReturns503WhenSaturatedAndRecovers`, `TestRendererSemaphoreLimitsConcurrencyAndHandlesCancel` (`tests/feature/public_share_images_test.go`, `shareimage/renderer_test.go`) | Segura todos os slots do semáforo, comprova `503` + `Retry-After: 1` (sem `Cache-Control: public` nem `Set-Cookie`), cancelamento sem deadlock e retorno `200` após liberar (mata mutante `semáforo desligado`). |
| `APP_URL` fail-closed + guard de produção | `TestProductionAppURLGuardRejectsMissingInvalidOrLoopbackAndAllowsLocal`, `TestAnchorRouteURLFailClosedNeverFallsBackToRequestHost`, `TestAppRouteURLFailClosedHTTPNoEvilHostLeak`, `TestValidateAppURL` (`tests/feature/boot_config_test.go`, `support/appurl_test.go`, `tests/feature/public_share_images_test.go`) | Guard rejeita `APP_URL` vazio/inválido/loopback (inclusive `localhost.`, `sub.localhost.`, `127.1`, `127.0.1`, `0`, `2130706433`, `0x7f000001`, `0177.0.0.1`, `[::ffff:127.0.0.1]`) em produção e aceita em `local`; `AppRouteURL` nunca cai em `r.Host` nos dois ramos de falha (`APP_URL` vazio e URL não parseável), retornando `500` sem vazar `evil.example` (mata mutante `fallback r.Host`). |
| ETag do DTO + `304` + LRU + revogação | `TestPublicShareImagesETag304RevocationAndLRUHit`, `TestRendererETagCanonicalAndChangesWithData`, `TestETagChangesForEveryFieldAndLayoutVersion`, `TestRendererLRUCacheHitAndBudget`, `TestPNGLRUEnforces128EntryLimit` (`tests/feature/public_share_images_test.go`, `shareimage/renderer_test.go`) | Valida `304` sem re-render com `If-None-Match`, hit do LRU sem incrementar `RenderCount`, orçamento de bytes e teto de `128` entradas do LRU (`a08`), reflexão provando que todos os campos de `MatchData`/`PlayerData` e `LayoutVersion` alteram `ETag`/hash (`a10`, `a12`, `a14–a17`, `a19–a25`), e `404` imediato (não `304`) após revogar mesmo com `If-None-Match` válido (mata mutante `ETag antes do resolver`). |
| Layout em área livre e os 5 mutantes | `TestFitTextTruncatesWithEllipsisAndRespectsWidth`, `TestDrawCenteredTextClampsMinXAndMaxX`, `TestRenderMatchDrawsAtMostThreeScorers`, `TestRenderMatchEmptyDateDrawsFallbackLabel`, `TestSanitizeTextEnforcesNumericLimit52`, `TestRenderStripesHaveZeroTextPixels` (`shareimage/shareimage_test.go`) | Matam respectivamente: `fitText` sem elipse, sem clamp `x < 20`, `MaxMatchScorers` 3 → 4, sem fallback `"Partida salva"`, `MaxTextRunes` 52 → 1000 (fixado em `52`) e invasão de texto nas faixas coloridas. |
| Saneamento de emojis e 1M combinantes | `TestSanitizeTextAndAdversarialInputsNoPanic`, `TestSanitizeTextOneMillionCombiningMarksFast` (`shareimage/shareimage_test.go`) | Emojis/VS/ZWJ descartados (em vez de `?`), cirílico/CJK viram `?`, e `1.000.000` de marcas combinantes completam em `< 100 ms` com `maxScan` contabilizando cada runa lida. |
| Licenças OFL embutidas e extração direta de gols | `TestEmbeddedFontLicensesPresent`, `TestExtractUniqueScorersFromGoalsParityAndOrder` (`shareimage/shareimage_test.go`, `handlers/matches/presenter_test.go`) | Confirma textos `SIL Open Font License` via `shareimage.Licenses()` e paridade/ordem de `ExtractUniqueScorersFromGoals` sem montar `BuildPublicProps`. |
| Isolamento cross-tenant de `updatePublicLinkColumns` | `TestUpdatePublicLinkColumnsCrossTenantBlocked` (`tenancy/public_links_test.go`) | No contexto do tenant A com ID de `Player`/`HockeyMatch` do tenant B, `updatePublicLinkColumns` afeta `0` linhas e não altera hash/ciphertext/timestamp de B. |

---

## 3. Tabela de Mutantes Críticos da Revisão e Quem os Mata

| Mutante | Teste(s) que matam | Arquivo |
|---|---|---|
| Rotas de imagem de volta em `Web` (`Bare` removido) | `TestPublicShareImagesBareNoCookiesAndNoSessionRows`, `assertPublicPNGImageResponse`, `TestPublicShareImagesHeadReturnsEmptyBodyAndContentLength` | `tests/feature/public_share_images_test.go`, `tests/feature/public_links_test.go` |
| Semáforo desligado / capacidade ignorada | `TestPublicShareImagesSemaphoreReturns503WhenSaturatedAndRecovers`, `TestRendererSemaphoreLimitsConcurrencyAndHandlesCancel` | `tests/feature/public_share_images_test.go`, `shareimage/renderer_test.go` |
| `AppRouteURL` caindo em `r.Host` (qualquer um dos 2 ramos) | `TestAnchorRouteURLFailClosedNeverFallsBackToRequestHost`, `TestAppRouteURLFailClosedHTTPNoEvilHostLeak` | `support/appurl_test.go`, `tests/feature/public_share_images_test.go` |
| `If-None-Match` / `304` avaliado antes do resolver SQL | `TestPublicShareImagesETag304RevocationAndLRUHit` | `tests/feature/public_share_images_test.go` |
| `fitText` sem elipse | `TestFitTextTruncatesWithEllipsisAndRespectsWidth` | `shareimage/shareimage_test.go` |
| `drawCenteredText` sem clamp `x < 20` | `TestDrawCenteredTextClampsMinXAndMaxX` (inclusive texto excedendo `Width-40`) | `shareimage/shareimage_test.go` |
| Hash/ETag sem algum campo de `MatchData`/`PlayerData` ou `LayoutVersion` (`a10`, `a12`, `a14–a17`, `a19–a25`) | `TestETagChangesForEveryFieldAndLayoutVersion` | `shareimage/renderer_test.go` |
| LRU ignorando limite de `128` entradas (`a08`) | `TestPNGLRUEnforces128EntryLimit` | `shareimage/renderer_test.go` |
| `MaxMatchScorers` 3 → 4 | `TestRenderMatchDrawsAtMostThreeScorers` | `shareimage/shareimage_test.go` |
| Sem fallback `"Partida salva"` para data vazia | `TestRenderMatchEmptyDateDrawsFallbackLabel` | `shareimage/shareimage_test.go` |
| `MaxTextRunes` 52 → 1000 | `TestSanitizeTextEnforcesNumericLimit52` | `shareimage/shareimage_test.go` |

---

## 4. Fontes Embutidas (`shareimage/fonts/`)

| Família | Arquivo | Licença | Origem | SHA-256 |
|---|---|---|---|---|
| Barlow Condensed (Bold) | `BarlowCondensed-Bold.ttf` | SIL OFL 1.1 (`OFL-BarlowCondensed.txt`) | `https://github.com/google/fonts/raw/main/ofl/barlowcondensed/BarlowCondensed-Bold.ttf` | `e476562ec9c1e16cf16475895b511f08c804f438cc9a9f80a44ea50a0eeb5b65` |
| Plus Jakarta Sans (Bold) | `PlusJakartaSans-Bold.ttf` | SIL OFL 1.1 (`OFL-PlusJakartaSans.txt`) | `https://github.com/tokotype/PlusJakartaSans/raw/master/fonts/ttf/PlusJakartaSans-Bold.ttf` | `5f5342ef76862b5b5365d1dff1a667629dfa484e388dd602552f647219c3870f` |
| Plus Jakarta Sans (SemiBold) | `PlusJakartaSans-SemiBold.ttf` | SIL OFL 1.1 (`OFL-PlusJakartaSans.txt`) | `https://github.com/tokotype/PlusJakartaSans/raw/master/fonts/ttf/PlusJakartaSans-SemiBold.ttf` | `65dbcedb6596a41c30869729eb31cb57d1f5edfe365684314bba8a1994eaa4cb` |
| Barlow Condensed (OFL) | `OFL-BarlowCondensed.txt` | SIL OFL 1.1 | `https://github.com/google/fonts/raw/main/ofl/barlowcondensed/OFL.txt` | `186d750eb496a4c17a76385f82be6aea2ac1cf2de074a811d63786cf374ea73f` |
| Plus Jakarta Sans (OFL) | `OFL-PlusJakartaSans.txt` | SIL OFL 1.1 | `https://github.com/tokotype/PlusJakartaSans/raw/master/OFL.txt` | `995c7199cab65954f545996326755daee7b63cc6b42b06c13da1f9502ab08a99` |
