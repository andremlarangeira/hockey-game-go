# Fase 1 — Mapa de Testes (PHP → Go)

Referência de especificação: `origin/main` (`31ae9f0`) em `/home/andre/Documents/laravel/hockey-times`.
Todos os testes Go rodam com `sqlite::memory:` via `laraveltest.RefreshDatabase` (`tests.New(t)`), sem tocar `storage/database.sqlite`.

## Testes PHP Portados

| Suite / Arquivo PHP | Caso PHP | Teste Go Equiv. (`arquivo :: função`) | Observações / Adaptações |
|---|---|---|---|
| `Auth/AuthenticationTest` | `test_login_screen_can_be_rendered` | `tests/feature/authentication_test.go :: TestLoginScreenCanBeRendered` | Verifica `auth/Login`, `canResetPassword: false`, `canRegister: false` |
| `Auth/AuthenticationTest` | `test_users_can_authenticate_using_the_login_screen` | `tests/feature/authentication_test.go :: TestUsersCanAuthenticateUsingTheLoginScreen` | Inclui normalização de e-mail para lowercase e acesso a `/dashboard` |
| `Auth/AuthenticationTest` | `test_login_with_remember_sets_remember_cookie_and_token` | `tests/feature/authentication_test.go :: TestLoginWithRememberSetsRememberCookieAndToken` | Verifica cookie `remember_web` e `remember_token` persistido |
| `Auth/AuthenticationTest` | `test_users_can_not_authenticate_with_invalid_password` | `tests/feature/authentication_test.go :: TestUsersCanNotAuthenticateWithInvalidPassword` | Erro em pt-BR no campo `email` + sessão continua guest |
| `Auth/AuthenticationTest` | `test_users_can_logout` | `tests/feature/authentication_test.go :: TestUsersCanLogout` | `POST /logout` redireciona para `/` e limpa sessão |
| `Auth/AuthenticationTest` | `test_users_are_rate_limited` | `tests/feature/authentication_test.go :: TestUsersAreRateLimitedAndClearedOnSuccess` | 5 falhas → 6ª responde `429` + `Retry-After`; login correto limpa contador (`rate.Clear`) |
| `Auth/RegistrationTest` | `test_registration_screen_can_be_rendered` | `tests/feature/registration_test.go :: TestRegistrationScreenCanBeRendered` | Com `REGISTRATION_ENABLED=true` |
| `Auth/RegistrationTest` | `test_new_users_can_register` | `tests/feature/registration_test.go :: TestNewUsersCanRegister` | Verifica lowercase, cores padrão `#166534`/`#f59e0b`, sessão autenticada e redirect `/dashboard` (+ `TestRegistrationValidationUsesPortugueseMessages`) |
| `Auth/RegistrationTest` | `test_login_screen_shares_can_register_true_when_enabled` | `tests/feature/registration_test.go :: TestLoginScreenSharesCanRegisterTrueWhenEnabled` | `canRegister: true`, `canResetPassword: false` (reset desativado) |
| `Auth/RegistrationTest` | `test_registration_defaults_by_environment_and_env_override` | `tests/feature/registration_test.go :: TestRegistrationDefaultsToDisabledAndRespectsEnvOverride` | Adaptado à decisão do Andre: default `false` em todos os ambientes; `REGISTRATION_ENABLED=true` habilita |
| `Auth/RegistrationTest` | `test_registration_routes_return_404_and_login_hides_register_link_when_disabled` | `tests/feature/registration_test.go :: TestRegistrationRoutesReturn404AndLoginHidesRegisterLinkWhenDisabled` | `GET/POST /register` → `404`; `/forgot-password` → `404`; login continua funcionando |
| `Settings/SecurityTest` | `test_security_page_is_displayed` | `tests/feature/security_test.go :: TestSecurityPageIsDisplayed` | `GET /settings/security` → `settings/Security` |
| `Settings/SecurityTest` | `test_password_can_be_updated` | `tests/feature/security_test.go :: TestPasswordCanBeUpdated` | `PUT /settings/password`, flash `success: "Senha atualizada."`, `hash.Check` |
| `Settings/SecurityTest` | `test_correct_password_must_be_provided_to_update_password` | `tests/feature/security_test.go :: TestCorrectPasswordMustBeProvidedToUpdatePassword` | Erro em pt-BR no campo `current_password` |
| `Settings/SecurityTest` | `test_guests_cannot_change_a_password` | `tests/feature/security_test.go :: TestGuestsCannotChangeAPassword` | Redirect `/login` (HTML) e `401` (JSON) |
| `Settings/AppearanceTest` | `renderiza a classe dark no html quando o cookie appearance é dark` | `tests/feature/appearance_test.go :: TestAppearanceDarkCookieRendersDarkClass` | Usa cookie `appearance` não criptografado (`SetCookie`) |
| `Settings/AppearanceTest` | `não renderiza a classe dark no html quando o cookie appearance é light` | `tests/feature/appearance_test.go :: TestAppearanceLightCookieDoesNotRenderDarkClass` | Usa cookie `appearance=light` |
| `Settings/AppearanceTest` | `sem cookie ou com valor inválido usa sistema...` | `tests/feature/appearance_test.go :: TestAppearanceMissingOrInvalidFallsBackToSystem` | `nil`, `"system"`, `"<script>alert(1)</script>"` |
| `Settings/AppearanceTest` | `o tema escuro vale também na tela de campeonatos e na de login` | `tests/feature/appearance_test.go :: TestAppearanceDarkAppliesToAuthenticatedAndLoginPages` | Usa `/jogadores` (rota autenticada disponível na Fase 1) e `/login` |
| `TenantIsolationTest` | Isolamento multi-tenant (princípio genérico) | `tests/feature/tenant_isolation_test.go :: TestTenantCannotListOrReadOtherTenantRecords`, `TestTenantCannotUpdateOrDeleteOtherTenantRecords`, `TestTenantCreateAndUpdateIgnoreUserIDFromInput`, `TestHandlersDoNotBypassTenancy` | Usa modelo/tabela `tenant_items` somente nos testes + lint AST garantindo que `handlers/` não chama `model.FromRoute` / `model.Query` direto |

## Testes Adicionais da Fase 1 (Go)

| Teste Go | Cobertura |
|---|---|
| `tests/feature/authentication_test.go :: TestPHPBcrypt2yHashCanAuthenticate` | Compatibilidade de login com fixture hardcoded `$2y$` gerada pelo PHP (`password`) |
| `tests/feature/authentication_test.go :: TestAuthenticatedUserIsRedirectedAwayFromLogin` | `auth.RedirectIfAuthenticated` envia usuário logado de `/login` para `/dashboard` |
| `tests/feature/authentication_test.go :: TestProtectedRoutesRedirectGuestsAndReturn401ForJSON` | Redirect `/login` em HTML vs `401` em JSON para rotas protegidas |
| `tests/feature/authentication_test.go :: TestSessionStateReturnsAuthenticatedPayloadAndCSRFToken` | `GET /sessao/estado` com `authenticated`, `account_id` e `csrf_token` |
| `tests/feature/security_test.go :: TestUpdatingPasswordLogsOutOtherSessions` | Troca de senha derruba sessões em outros navegadores (`NewBrowser`) |
| `tests/feature/csrf_test.go :: *` (5 testes) | `419` sem `Sec-Fetch-Site`/token, `419` cross-site, `X-CSRF-TOKEN` via meta tag, `Sec-Fetch-Site: same-origin`, e `303` + flash `status` em visita `X-Inertia` expirada |
| `tests/feature/shared_props_and_errors_test.go :: *` (3 testes) | Shared props (`auth.user`, `logo_url`, `team`, `flash`), CSS vars seguras no `app.html` (sem `ZgotmplZ` nem XSS), e `Error.vue` HTML/Inertia vs JSON `404` |
| `support/teamcolors_test.go :: *` (3 testes table-driven) | Validação hex, `AdjustForLightText` (contraste >= 4.5), `ResolveTeamTheme`, segurança `template.CSS` |
| `tests/feature/shell_test.go :: *` (5 testes) | `/up`, redirects de `/`, render HTML+JSON de `/login`, assets compilados em `/build/`, guarda de integridade de `storage/database.sqlite` |

## Testes PHP Pulados / Fora do Escopo da Fase 1

| Arquivo PHP | Motivo |
|---|---|
| `tests/Feature/Auth/PasswordResetTest.php` (5 casos) | **Fora por decisão do Andre**: sem rotas `/forgot-password` e `/reset-password`, sem mailer e sem fila |
| 2FA / Passkeys (colunas/rotas/páginas) | **Fora por decisão do Andre**: não portar 2FA nem passkeys |
| `tests/Feature/TenantIsolationTest.php` (cenários de `Player` e `HockeyMatch`) | **Fases 3 e 5**: modelos `players` e `matches` ainda não existem na Fase 1; o princípio foi portado de forma genérica via `app/tenancy` + tabela de teste `tenant_items` |
| `tests/Feature/Settings/AppearanceTest.php` rota `/time` e `/campeonatos` | **Fases 3 e 10**: substituídos pelas rotas autenticadas disponíveis na Fase 1 (`/settings/security` e `/jogadores`) |
