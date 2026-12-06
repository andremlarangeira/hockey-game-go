# Fase 3 — Mapa de Testes (Time, Jogadores, Presença e Perfil do Jogador)

Referência de especificação: `origin/main` (`31ae9f0`) em `/home/andre/Documents/laravel/hockey-times`.
Todos os testes Go rodam com `sqlite::memory:` via `laraveltest.RefreshDatabase` (`tests.New(t)`) e disco temporário via `laraveltest.FakeDisk(...)` (sem tocar `storage/` do repositório), além de revalidação completa contra um cluster PostgreSQL descartável em `/tmp`.

## Testes PHP Portados (1:1)

### `PlayerTest.php` (9/9 casos)

| Caso PHP (`tests/Feature/PlayerTest.php`) | Teste Go Equivalente | Observações / Adaptações |
|---|---|---|
| `cadastra, edita e valida um jogador com meia estrela` | `tests/feature/players_test.go :: TestPlayerCreateEditAndValidateHalfStar` (+ `TestPlayerLevelBelowOneAndOutOfRangeFail`) | Nível decimal em passo `0,5` (`1..5`), upload multipart em `public`, camisa única por time em pt-BR, edição altera presença |
| `atualiza a foto de um jogador que ainda não tinha foto` | `tests/feature/players_test.go :: TestPlayerAddReplaceAndRemovePhoto` | Upload inicial sem foto prévia, troca apagando arquivo anterior e `remove_photo` apagando do disco |
| `remove um jogador que não possui foto sem erro` | `tests/feature/players_test.go :: TestPlayerArchiveWithoutPhotoSucceeds` | `DELETE /jogadores/{player}` arquiva (`archived_at` + `present=false`), sem exclusão física |
| `arquiva jogador preservando a foto no bucket e permite restaurar` | `tests/feature/players_test.go :: TestPlayerArchivePreservesPhotoAndAllowsRestore` | `DELETE /jogadores/{player}` preserva foto no disco; `PATCH /jogadores/{player}/restaurar` restaura e reflete em `/jogadores` |
| `jogador arquivado não aparece na lista de presença nem no sorteio` | `tests/feature/players_test.go :: TestArchivedPlayerIsIgnoredByPresenceAndSync` | Cobre `/jogadores/{player}/arquivar`, `/presenca`, `/jogadores/{player}/presenca` e `/jogadores/presenca/sincronizar` (parte de `/sorteio` fica para a Fase 4) |
| `estatísticas e histórico de partidas preservam gols, assistências e nome de jogador arquivado` | `tests/feature/player_stats_test.go :: TestPlayerStatsPreservesArchivedPlayerAndPaginatesMatches` | Verifica na página `/estatisticas/jogadores/{player}` (ranking `/estatisticas` e `/partidas/{match}` ficam para Fases 5–6) |
| `presença em massa e individual funcionam apenas no time conectado` | `tests/feature/players_test.go :: TestPlayerMassAndIndividualPresenceOnlyAffectOwnTeam` | `POST /presenca` e `PATCH /jogadores/{player}/presenca` isolados por tenant |
| `sincroniza presença por jogador usando a alteração mais recente e respeita a conta` | `tests/feature/players_test.go :: TestPlayerSyncPresenceLastWriteWinsAndIdempotent` | Last-write-wins (inclui lote fora de ordem), idempotência no mesmo timestamp e isolamento de outro tenant |
| `uploads rejeitam executáveis disfarçados e imagens grandes` | `tests/feature/players_test.go :: TestPlayerUploadsRejectInvalidTypesAndOversizedFiles` | Rejeita `.php`, texto disfarçado de `.png`, `.gif` fora da allowlist e arquivo `> 4096 KB`; garante que o nome do cliente não vai ao path (`../../evil-dez.png`) |

### `TeamLogoTest.php` (3/3 casos)

| Caso PHP (`tests/Feature/TeamLogoTest.php`) | Teste Go Equivalente | Observações / Adaptações |
|---|---|---|
| `faz upload do escudo do time quando o usuário ainda não possui logo` | `tests/feature/team_test.go :: TestTeamLogoUploadInitial` | Upload multipart (`_method=patch` antes do arquivo), verifica `logos/<id>/...` no disco `public` |
| `substitui o escudo do time e remove o arquivo anterior quando já existe logo` | `tests/feature/team_test.go :: TestTeamLogoReplaceDeletesPreviousFile` | Usa `tenancy.CurrentUserFresh` para ler o `logo_path` real antes de substituir e apagar o antigo |
| `armazena o escudo do time no disco configurado em filesystems.media_disk e não no public` | `tests/feature/team_test.go :: TestTeamLogoStoresOnConfiguredMediaDiskInsteadOfPublic` | Valida `MEDIA_DISK=s3` (`s3` recebe arquivo, `public` não recebe) e `team.logo_url` refletindo `/s3/...` |

### `TenantIsolationTest.php` (cenários da Fase 3) e `StatsTest.php` (`showPlayer` / `PlayerStatsCalculator`)

| Origem PHP | Teste Go Equivalente | Cobertura |
|---|---|---|
| `TenantIsolationTest :: cada conta só enxerga o próprio elenco` | `tests/feature/http_tenant_isolation_test.go :: TestHttpTenantIsolationPlayersAndTeam` | Listagem `/jogadores` restrita ao próprio tenant |
| `TenantIsolationTest :: presença, atualização, arquivamento e restauração não podem alterar outro time` | `tests/feature/http_tenant_isolation_test.go :: TestHttpTenantIsolationPlayersAndTeam` | `GET /estatisticas/jogadores/{player}`, `PUT/PATCH/DELETE /jogadores/{player}`, `PATCH/POST .../arquivar`, `PATCH/POST .../restaurar`, `PATCH .../presenca` → `404` cross-tenant + `user_id`/`id` forjados ignorados |
| `StatsTest :: filtro mensal usa os limites UTC do fuso de exibição e a página do jogador respeita o período` | `tests/feature/player_stats_test.go :: TestPlayerStatsPagePeriodFilteringPaginationAndPropsContract` (+ `support/playerstats_test.go :: TestParsePeriod`, `TestPlayerStatsCalculatorTimezoneBoundaryAndAggregations`) | Limites UTC de `America/Sao_Paulo`, `all`/`month`/`year`/`custom`, `trend`, `availableYears`, paginação (12/página com query string) |
| `StatsTest :: perfil do jogador é isolado por conta` | `tests/feature/player_stats_test.go :: TestPlayerStatsPageIsIsolatedByTenant` | Jogador de outro tenant retorna `404` |

### Testes Adicionais Go da Fase 3

| Arquivo :: Função | Cobertura |
|---|---|
| `tests/feature/players_test.go :: TestPlayerMissingPresentRejectedWith422OnStoreAndUpdate` | Alinhamento ao PHP (**D1**): `present` obrigatório (`422`) em `POST /jogadores` e `PATCH /jogadores/{player}`, sem criar/mutar registro (`models.NewPlayer` coberto por `TestPlayerZeroStructStoresPresentFalseWhileNewPlayerStoresTrue`) |
| `tests/feature/players_test.go :: TestPlayersIndexInertiaPropsContractMatchesFrontendTypes` | Contrato completo de props `players/Index` (`level` float64, `photo_url`, `stats`, ordenação por `name`, ocultação de `public_token_*`) |
| `tests/feature/multipart_method_test.go :: TestMultipartMethodRealPatchAfterFileAndQueryOverride` | **B1**: multipart manual provando (1) `PATCH` real sem `_method` com arquivo funciona, (2) `POST` com arquivo antes de `_method=PATCH` dá `405` sem mutar nada, (3) `POST ?_method=PATCH` funciona em jogador e time |
| `tests/feature/upload_limits_test.go :: TestUploadLimitsReturn422AndMutateNothing` | **D8**: limites por rota (`6 MiB`) + `FileMaxKB(4096)` em `POST /jogadores`, `PATCH /jogadores/{player}` e `PATCH /time` retornam `422` em pt-BR (JSON e formulário) sem gravar em banco/disco |
| `handlers/players/players_test.go :: TestSyncPresenceRollsBackTransactionOnMidBatchFailure` | **D3**: atomicidade transacional de `syncPresence` (`db.Transaction`) em falha no meio do lote |
| `tests/feature/player_stats_test.go :: TestPlayerStatsSQLAggregationPaginationAndCrossTenantCounts` | **D7**: agregações SQL (`ReadPlayerCardAggregates`), paginação SQL (`PaginatePlayerMatches`) e isolamento entre tenants e `present=false` |
| `tests/feature/team_test.go :: TestTeamRemoveLogoDeletesFileAndUpdatesShare` | `remove_logo` apaga arquivo do disco e atualiza imediatamente `team` + `auth.user` compartilhados |
| `tests/feature/team_test.go :: TestTeamValidationRejectsInvalidColorsDuplicateEmailAndBadLogos` | Validação de cores `^#[0-9A-Fa-f]{6}$`, e-mail único e rejeição de `.gif`, `.svg`, `.php` e `> 4 MB` |
| `tests/feature/team_test.go :: TestTeamRedirectsAndGuestProtection` | Proteção guest (`302 /login` HTML, `401` JSON), redirects `/settings` e `/settings/profile` → `/time`, e props `settings/Team` |
| `tests/feature/demo_account_prop_test.go :: TestDemoAccountPropVisibilityByEnvironment` | **D4**: `demoAccount` ausente em `testing`/`production` e ausente em páginas autenticadas (`/jogadores`, `/time`) mesmo em `local`; presente somente em `GET /login` quando `APP_ENV=local` |
| `tests/feature/boot_config_test.go :: TestPublicDiskRootRejectedInProductionWithoutLeakingValue` | **D6**: `PUBLIC_DISK_ROOT` em `APP_ENV=production` falha o boot sem vazar o caminho no erro; permitido em `local` |
| `tests/feature/tenant_isolation_test.go :: TestTenancyUpdateWhereAndUpdateCurrentUser` | Escopo `user_id` + `Or*` seguro em `UpdateWhere` e allowlist em `UpdateCurrentUser` (**D2**) |
| `tests/feature/tenant_isolation_test.go :: TestTenancyReaderExposesNoWriteOrFilterMethods` | **B2**: reflexão sobre `*tenancy.Reader[T]` garante ausência de `Update`/`Delete`/`Where*`/`OrWhere*`/`Raw*`/retornos `*model.Builder` ou `*db.Query` |
| `tests/feature/tenant_isolation_test.go :: TestHandlersDoNotBypassTenancy` | **B2**: lint AST estendido bloqueia chamadas diretas a `model.*`/`db.*` e métodos `.Update`/`.Delete`/`.ForceDelete`/`.Upsert`/`.Increment`/`.Decrement`/`.Insert`/`.Create` em builders/readers (mantendo `disk.Delete` liberado) |

## Testes / Recursos Pulados na Fase 3 (Fases Futuras)

| Item no PHP (`origin/main`) | Fase Destino | Motivo |
|---|---|---|
| Parte de `/sorteio` em `PlayerTest` (`jogador arquivado não aparece... no sorteio`) | Fase 4 | `DrawController` e `/sorteio` ainda não existem na Fase 3 |
| Partes de `/partidas/{match}` e `/estatisticas` em `PlayerTest` / `StatsTest` | Fases 5 e 6 | Partidas avulsas (`MatchController`) e ranking geral/aba presença (`StatsController@index`, `OrphanStatsRelinker`) pertencem às Fases 5–6 |
| Criação/revogação de link público em `stats/Player` (`public_link`) | Fase 7 | `PlayerStatsController` retorna `public_link: { enabled: false, url: null }` até a geração de tokens públicos na Fase 7 |
| Imagem OG/cartão PNG do jogador (`/p/jogadores/{token}/imagem.png`) | Fase 8 | Geração de imagens fica para o pacote `shareimage` na Fase 8 |
| Histórico separado de presença na página `/jogadores` | N/A | Conferido em `PlayerController.php` e `players/Index.vue`: o PHP guarda apenas `presence_changed_at` (sync LWW); histórico agregado fica na aba `presenca` de `/estatisticas` (Fase 6) |

## Cobertura de Rotas vs Inventário (`inventario.md`)

| Método(s) & URI | Nome | Handler Go (`handlers/`) | Coberto por Teste(s) |
|---|---|---|---|
| `GET /jogadores` | `players.index` | `players.Index` | `TestPlayersIndexInertiaPropsContractMatchesFrontendTypes`, `TestPlayerArchivePreservesPhotoAndAllowsRestore`, `TestHttpTenantIsolationPlayersAndTeam` |
| `POST /jogadores` | `players.store` | `players.Store` | `TestPlayerCreateEditAndValidateHalfStar`, `TestPlayerNewPlayerDefaultPresentTrueWhenOmitted`, `TestPlayerUploadsRejectInvalidTypesAndOversizedFiles`, `TestHttpTenantIsolationPlayersAndTeam` |
| `PUT \| PATCH /jogadores/{player}` | `players.update` | `players.Update` | `TestPlayerCreateEditAndValidateHalfStar`, `TestPlayerAddReplaceAndRemovePhoto`, `TestHttpTenantIsolationPlayersAndTeam` |
| `DELETE /jogadores/{player}` | `players.destroy` | `players.Destroy` | `TestPlayerArchiveWithoutPhotoSucceeds`, `TestPlayerArchivePreservesPhotoAndAllowsRestore`, `TestHttpTenantIsolationPlayersAndTeam` |
| `PATCH \| POST /jogadores/{player}/arquivar` | `players.archive` | `players.Destroy` | `TestArchivedPlayerIsIgnoredByPresenceAndSync`, `TestHttpTenantIsolationPlayersAndTeam` |
| `PATCH \| POST /jogadores/{player}/restaurar` | `players.restore` | `players.Restore` | `TestPlayerArchivePreservesPhotoAndAllowsRestore`, `TestHttpTenantIsolationPlayersAndTeam` |
| `PATCH /jogadores/{player}/presenca` | `players.presence` | `players.Presence` | `TestPlayerMassAndIndividualPresenceOnlyAffectOwnTeam`, `TestArchivedPlayerIsIgnoredByPresenceAndSync`, `TestHttpTenantIsolationPlayersAndTeam` |
| `POST /presenca` | `players.presence-all` | `players.PresenceAll` | `TestPlayerMassAndIndividualPresenceOnlyAffectOwnTeam`, `TestArchivedPlayerIsIgnoredByPresenceAndSync`, `TestHttpTenantIsolationPlayersAndTeam` |
| `POST /jogadores/presenca/sincronizar` | `players.presence.sync` | `players.SyncPresence` | `TestPlayerSyncPresenceLastWriteWinsAndIdempotent`, `TestArchivedPlayerIsIgnoredByPresenceAndSync`, `TestHttpTenantIsolationPlayersAndTeam` |
| `GET /estatisticas/jogadores/{player}` | `stats.players.show` | `stats.ShowPlayer` | `TestPlayerStatsPagePeriodFilteringPaginationAndPropsContract`, `TestPlayerStatsPreservesArchivedPlayerAndPaginatesMatches`, `TestPlayerStatsPageIsIsolatedByTenant` |
| `GET /time` | `team.edit` | `team.Edit` | `TestTeamRedirectsAndGuestProtection`, `TestTeamLogoStoresOnConfiguredMediaDiskInsteadOfPublic` |
| `PATCH /time` | `team.update` | `team.Update` | `TestTeamLogoUploadInitial`, `TestTeamLogoReplaceDeletesPreviousFile`, `TestTeamLogoStoresOnConfiguredMediaDiskInsteadOfPublic`, `TestTeamRemoveLogoDeletesFileAndUpdatesShare`, `TestTeamValidationRejectsInvalidColorsDuplicateEmailAndBadLogos`, `TestHttpTenantIsolationPlayersAndTeam` |
| `GET /settings` | `settings.index` | Redirect → `team.edit` | `TestTeamRedirectsAndGuestProtection` |
| `GET /settings/profile` | `profile.edit` | Redirect → `team.edit` | `TestTeamRedirectsAndGuestProtection` |
