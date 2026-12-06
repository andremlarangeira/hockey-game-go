package feature_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image/png"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/numeric"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/shareimage"
	"app/tenancy"
	"app/tests"
)

func itoa64(v int64) string {
	return strconv.FormatInt(v, 10)
}

func assertPropsContainNoPrivateKeys(t *testing.T, value any, forbidden map[string]bool) {
	t.Helper()
	switch v := value.(type) {
	case map[string]any:
		for k, child := range v {
			if forbidden[k] {
				t.Fatalf("public payload leaked private key %q", k)
			}
			assertPropsContainNoPrivateKeys(t, child, forbidden)
		}
	case []any:
		for _, item := range v {
			assertPropsContainNoPrivateKeys(t, item, forbidden)
		}
	}
}

func extractPublicTokenFromURL(t *testing.T, rawURL, prefix string) string {
	t.Helper()
	idx := strings.LastIndex(rawURL, prefix)
	if idx == -1 {
		t.Fatalf("expected URL to contain %q", prefix)
	}
	token := rawURL[idx+len(prefix):]
	if len(token) != tenancy.PublicTokenLength {
		t.Fatalf("extracted token length = %d, want %d", len(token), tenancy.PublicTokenLength)
	}
	return token
}

func assertPublicPNGImageResponse(t *testing.T, res *webtest.Response) {
	t.Helper()
	res.AssertOK().
		AssertHeader("Content-Type", "image/png").
		AssertHeader("Cache-Control", "public, max-age=300, s-maxage=300").
		AssertHeader("X-Content-Type-Options", "nosniff").
		AssertHeader("X-Robots-Tag", "noindex, nofollow").
		AssertHeader("Referrer-Policy", "no-referrer")
	if res.Header.Get("ETag") == "" {
		t.Fatal("expected ETag header on PNG share image response")
	}
	if cookies := res.Header.Values("Set-Cookie"); len(cookies) > 0 {
		t.Fatalf("expected no Set-Cookie on PNG share image response, got %d", len(cookies))
	}

	img, err := png.Decode(bytes.NewReader([]byte(res.Body)))
	if err != nil {
		t.Fatalf("expected valid PNG body, got decode error: %v", err)
	}
	if b := img.Bounds(); b.Dx() != shareimage.Width || b.Dy() != shareimage.Height {
		t.Fatalf("PNG bounds = %dx%d, want %dx%d", b.Dx(), b.Dy(), shareimage.Width, shareimage.Height)
	}
}

func assertUniformPublicNotFound(t *testing.T, client *laraveltest.Client, basePath string, suffix string, tokens []string) {
	t.Helper()
	var expectedJSONBody string
	var expectedHTMLBody string
	var expectedHTMLStatus int
	isBareImage := suffix == "/imagem.png"

	for i, tok := range tokens {
		target := basePath + tok + suffix
		jsonRes := client.GetJSON(target).AssertNotFound()
		if strings.Contains(strings.ToLower(jsonRes.Header.Get("Cache-Control")), "public") {
			t.Fatalf("404 JSON response for %s must not carry public Cache-Control, got %q", target, jsonRes.Header.Get("Cache-Control"))
		}
		if isBareImage && len(jsonRes.Header.Values("Set-Cookie")) > 0 {
			t.Fatalf("404 JSON response for Bare route %s must not set cookies", target)
		}
		if i == 0 {
			expectedJSONBody = jsonRes.Body
		} else if jsonRes.Body != expectedJSONBody {
			t.Fatalf("non-uniform JSON 404 body for %s<token[%d]>%s: got %q, want %q", basePath, i, suffix, jsonRes.Body, expectedJSONBody)
		}

		htmlRes := client.Get(target).AssertNotFound()
		if isBareImage {
			if len(htmlRes.Header.Values("Set-Cookie")) > 0 {
				t.Fatalf("404 response for Bare route %s must not set cookies", target)
			}
			if i == 0 {
				expectedHTMLBody = htmlRes.Body
			} else if htmlRes.Body != expectedHTMLBody {
				t.Fatalf("non-uniform Bare 404 body for %s<token[%d]>%s", basePath, i, suffix)
			}
		} else {
			htmlRes.AssertInertia("Error")
		}
		if strings.Contains(strings.ToLower(htmlRes.Header.Get("Cache-Control")), "public") {
			t.Fatalf("404 HTML response for %s must not carry public Cache-Control, got %q", target, htmlRes.Header.Get("Cache-Control"))
		}
		if i == 0 {
			expectedHTMLStatus = htmlRes.Status
		} else if htmlRes.Status != expectedHTMLStatus {
			t.Fatalf("non-uniform HTML 404 status for %s<token[%d]>%s", basePath, i, suffix)
		}
	}
}

// Ported from MatchTest.php: "dono ativa, reutiliza, regenera e desativa o link público da partida"
// (+ JSON fetch path).
func TestMatchPublicLinkLifecycleRedirectAndJSON(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	scorer := client.Create(factories.Player.For("user", owner))

	created := client.ActingAs(&owner).
		PostJSON("/partidas", makeMatchPayload(t, client, owner, scorer, nil)).
		AssertCreated().
		JSON[struct {
		ID int64 `json:"id"`
	}]()

	matchShowPath := "/partidas/" + itoa64(created.ID)

	// Enable via redirect (default browser/Inertia path).
	client.ActingAs(&owner).
		WithoutRedirects().
		WithHeader("Referer", matchShowPath).
		Post(matchShowPath+"/link-publico", nil).
		AssertRedirect(matchShowPath)

	showRes := client.ActingAs(&owner).
		Get(matchShowPath).
		AssertOK().
		AssertProp("public_link.enabled", true)

	firstURL := showRes.Prop[string]("public_link.url")
	firstToken := extractPublicTokenFromURL(t, firstURL, "/p/partidas/")

	// Re-enabling via POST and fetch JSON reuses the exact same token.
	client.ActingAs(&owner).
		WithoutRedirects().
		WithHeader("Referer", matchShowPath).
		Post(matchShowPath+"/link-publico", nil).
		AssertRedirect(matchShowPath)

	reuseJSON := client.ActingAs(&owner).
		PostJSON(matchShowPath+"/link-publico", nil).
		AssertOK().
		AssertJSONPath("enabled", true).
		JSON[struct {
		Enabled bool   `json:"enabled"`
		URL     string `json:"url"`
	}]()
	if reuseJSON.URL != firstURL {
		t.Fatalf("expected Store to reuse existing match public link URL")
	}

	// Regenerating via redirect swaps token and invalidates the previous one.
	client.ActingAs(&owner).
		WithoutRedirects().
		WithHeader("Referer", matchShowPath).
		Post(matchShowPath+"/link-publico/regenerar", nil).
		AssertRedirect(matchShowPath)

	secondURL := client.ActingAs(&owner).
		Get(matchShowPath).
		AssertOK().
		AssertProp("public_link.enabled", true).
		Prop[string]("public_link.url")
	secondToken := extractPublicTokenFromURL(t, secondURL, "/p/partidas/")
	if secondToken == firstToken {
		t.Fatal("expected regenerated match token to differ from first token")
	}

	// Guest cannot open old token (404), can open new token (200) on both page and PNG image.
	client.Get("/p/partidas/" + firstToken).AssertNotFound()
	client.Get("/p/partidas/" + firstToken + "/imagem.png").AssertNotFound()
	client.Get("/p/partidas/" + secondToken).AssertOK()
	assertPublicPNGImageResponse(t, client.Get("/p/partidas/"+secondToken+"/imagem.png"))

	// Disable clears public link and returns 404 for guest.
	client.ActingAs(&owner).
		WithoutRedirects().
		WithHeader("Referer", matchShowPath).
		Delete(matchShowPath + "/link-publico").
		AssertRedirect(matchShowPath)

	client.ActingAs(&owner).
		Get("/partidas/"+itoa64(created.ID)).
		AssertOK().
		AssertProp("public_link.enabled", false).
		AssertProp("public_link.url", nil)

	client.Get("/p/partidas/" + secondToken).AssertNotFound()
	client.Get("/p/partidas/" + secondToken + "/imagem.png").AssertNotFound()

	// Also verify JSON regenerate and JSON destroy responses.
	regenJSON := client.ActingAs(&owner).
		PostJSON("/partidas/"+itoa64(created.ID)+"/link-publico/regenerar", nil).
		AssertOK().
		AssertJSONPath("enabled", true).
		JSON[struct {
		URL string `json:"url"`
	}]()
	thirdToken := extractPublicTokenFromURL(t, regenJSON.URL, "/p/partidas/")
	client.Get("/p/partidas/" + thirdToken).AssertOK()
	assertPublicPNGImageResponse(t, client.Get("/p/partidas/"+thirdToken+"/imagem.png"))

	client.ActingAs(&owner).
		DeleteJSON("/partidas/"+itoa64(created.ID)+"/link-publico").
		AssertOK().
		AssertJSONPath("enabled", false).
		AssertJSONPath("url", nil)

	client.Get("/p/partidas/" + thirdToken).AssertNotFound()
	client.Get("/p/partidas/" + thirdToken + "/imagem.png").AssertNotFound()
}

// Ported from MatchTest.php: "convidado acessa a página pública da partida sem login com headers de privacidade e sem dados privados"
func TestPublicMatchPageGuestAccessPrivacyHeadersAndNoPrivateData(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	scorer := client.Create(factories.Player.For("user", owner), func(p *models.Player) {
		p.Name = "Artilheiro A"
		p.JerseyNumber = 9
		p.Level = numeric.MustParse("4.5")
	})
	assist := client.Create(factories.Player.For("user", owner), func(p *models.Player) {
		p.Name = "Passador"
		p.JerseyNumber = 18
		p.Level = numeric.MustParse("3.0")
	})

	// Foreign tenant with a same-named player and match to verify no cross-tenant bleed.
	foreignOwner := client.Create(factories.User)
	foreignPlayer := client.Create(factories.Player.For("user", foreignOwner), func(p *models.Player) {
		p.Name = "Artilheiro A"
		p.JerseyNumber = 99
	})
	client.ActingAs(&foreignOwner).
		PostJSON("/partidas", makeMatchPayload(t, client, foreignOwner, foreignPlayer, nil)).
		AssertCreated()

	payload := makeMatchPayload(t, client, owner, scorer, &assist)
	payload["started_at"] = "2026-11-19T00:05:00Z"
	payload["finished_at"] = "2026-11-19T00:30:00Z"
	g0 := payload["goals"].([]any)[0].(map[string]any)
	g0["assist_id"] = assist.ID
	g0["assist_name"] = assist.Name

	created := client.ActingAs(&owner).
		PostJSON("/partidas", payload).
		AssertCreated().
		JSON[struct {
		ID int64 `json:"id"`
	}]()

	enabled := client.ActingAs(&owner).
		PostJSON("/partidas/"+itoa64(created.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	token := extractPublicTokenFromURL(t, enabled.URL, "/p/partidas/")

	res := client.Get("/p/partidas/"+token).
		AssertOK().
		AssertHeader("X-Robots-Tag", "noindex, nofollow").
		AssertHeader("Referrer-Policy", "no-referrer").
		AssertInertia("public/matches/Show").
		AssertProp("match.home_score", 1).
		AssertProp("match.away_score", 0).
		AssertProp("match.finished_at", "18/11/2026 21:30").
		AssertProp("match.roster.home.name", "Verdes").
		AssertProp("match.roster.away.name", "Azuis").
		AssertProp("goals.0.scorer_name", scorer.Name).
		AssertProp("goals.0.assist_name", assist.Name).
		AssertPropMissing("public_link").
		AssertPropMissing("match.id").
		AssertProp("team", nil).
		AssertProp("auth.user", nil)

	if got := len(res.Prop[[]any]("match.timeline")); got != 2 {
		t.Fatalf("match.timeline len = %d, want 2", got)
	}
	if got := len(res.Prop[[]any]("goals")); got != 1 {
		t.Fatalf("goals len = %d, want 1", got)
	}
	if got := len(res.Prop[[]any]("player_stats.home")); got != 2 {
		t.Fatalf("player_stats.home len = %d, want 2", got)
	}
	if got := len(res.Prop[[]any]("player_stats.away")); got != 0 {
		t.Fatalf("player_stats.away len = %d, want 0", got)
	}

	forbidden := map[string]bool{
		"user_id":           true,
		"email":             true,
		"password":          true,
		"client_uuid":       true,
		"public_token":      true,
		"public_token_hash": true,
		"public_token_enc":  true,
		"public_enabled_at": true,
		"settings":          true,
		"photo_url":         true,
		"level":             true,
	}
	assertPropsContainNoPrivateKeys(t, map[string]any{
		"match":        res.Prop[map[string]any]("match"),
		"goals":        res.Prop[[]any]("goals"),
		"player_stats": res.Prop[map[string]any]("player_stats"),
	}, forbidden)
}

// Ported from MatchTest.php: "página pública inclui Open Graph escapado e imagem PNG apenas para token ativo"
func TestPublicMatchPageOpenGraphEscapedAndRobotsMeta(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	scorer := client.Create(factories.Player.For("user", owner))

	payload := makeMatchPayload(t, client, owner, scorer, nil)
	payload["roster"].(map[string]any)["home"].(map[string]any)["name"] = "Verdes <script>alert(1)</script>"

	created := client.ActingAs(&owner).
		PostJSON("/partidas", payload).
		AssertCreated().
		JSON[struct {
		ID int64 `json:"id"`
	}]()

	enabled := client.ActingAs(&owner).
		PostJSON("/partidas/"+itoa64(created.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	token := extractPublicTokenFromURL(t, enabled.URL, "/p/partidas/")
	wantImgURL := "http://example.com/p/partidas/" + token + "/imagem.png"

	client.Get("/p/partidas/"+token).
		AssertOK().
		AssertMeta("robots", "noindex, nofollow").
		AssertMeta("twitter:card", "summary_large_image").
		AssertMeta("og:type", "website").
		AssertMeta("og:title", "Verdes <script>alert(1)</script> 1 x 0 Azuis").
		AssertMeta("og:image", wantImgURL).
		AssertMeta("twitter:image", wantImgURL).
		AssertSeeHTML(`property="og:title"`).
		AssertSeeHTML(`property="og:description"`).
		AssertSeeHTML(`property="og:image" content="` + wantImgURL + `"`).
		AssertSeeHTML(`name="twitter:card" content="summary_large_image"`).
		AssertSeeHTML(`name="twitter:image" content="` + wantImgURL + `"`).
		AssertSeeHTML(`Verdes &lt;script&gt;alert(1)&lt;/script&gt; 1 x 0 Azuis`).
		AssertDontSeeHTML(`<script>alert(1)</script>`).
		AssertDontSeeHTML(owner.Email)

	assertPublicPNGImageResponse(t, client.Get("/p/partidas/"+token+"/imagem.png"))

	headRes := client.Head("/p/partidas/"+token+"/imagem.png").
		AssertOK().
		AssertHeader("Content-Type", "image/png").
		AssertHeader("Cache-Control", "public, max-age=300, s-maxage=300").
		AssertHeader("X-Content-Type-Options", "nosniff")
	if headRes.Body != "" {
		t.Fatalf("expected empty body on HEAD image request, got %d bytes", len(headRes.Body))
	}
	if headRes.Header.Get("Content-Length") == "" {
		t.Fatal("expected Content-Length header on HEAD image request")
	}

	if _, err := db.Table("matches").WhereEq("id", created.ID).Update(client.Context(), db.Values{
		"public_enabled_at": nil,
	}); err != nil {
		t.Fatalf("revoke match public_enabled_at: %v", err)
	}

	revokedImg := client.Get("/p/partidas/" + token + "/imagem.png").AssertNotFound()
	if strings.Contains(strings.ToLower(revokedImg.Header.Get("Cache-Control")), "public") {
		t.Fatalf("revoked match image 404 must not send public Cache-Control, got %q", revokedImg.Header.Get("Cache-Control"))
	}
}

// Ported from MatchTest.php: "rota pública retorna 404 para token inválido ou partida com link desativado e não permite mutações"
func TestPublicMatchRouteIsolationUniform404AndReadOnlyMethods(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	scorer := client.Create(factories.Player.For("user", owner))
	foreign := client.Create(factories.User)

	created := client.ActingAs(&owner).
		PostJSON("/partidas", makeMatchPayload(t, client, owner, scorer, nil)).
		AssertCreated().
		JSON[struct {
		ID int64 `json:"id"`
	}]()

	// Cross-type token (valid active player token) must also 404 identically on match route.
	playerEnabled := client.ActingAs(&owner).
		PostJSON("/jogadores/"+itoa64(scorer.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	playerToken := extractPublicTokenFromURL(t, playerEnabled.URL, "/p/jogadores/")

	// Enable, capture token, then revoke to test revoked token 404 uniformity.
	matchEnabled := client.ActingAs(&owner).
		PostJSON("/partidas/"+itoa64(created.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	revokedToken := extractPublicTokenFromURL(t, matchEnabled.URL, "/p/partidas/")
	client.ActingAs(&owner).
		DeleteJSON("/partidas/" + itoa64(created.ID) + "/link-publico").
		AssertOK()

	// Token saved with its real SHA-256 hash and public_enabled_at = NULL -> 404.
	disabledToken := strings.Repeat("d", 40)
	disabledSum := sha256.Sum256([]byte(disabledToken))
	disabledHash := hex.EncodeToString(disabledSum[:])
	if err := tenancy.DisableMatchPublicLink(client.ActingAs(&owner).Context(), created.ID); err != nil {
		t.Fatalf("disable match link: %v", err)
	}
	if _, err := db.Table("matches").WhereEq("id", created.ID).Update(client.Context(), db.Values{
		"public_token_hash": disabledHash,
		"public_enabled_at": nil,
	}); err != nil {
		t.Fatalf("seed disabled hash: %v", err)
	}

	badMatchTokens := []string{
		"curto",
		strings.Repeat("!", 40),
		strings.Repeat("z", 40),
		disabledToken,
		revokedToken,
		playerToken,
	}
	assertUniformPublicNotFound(t, client, "/p/partidas/", "", badMatchTokens)
	assertUniformPublicNotFound(t, client, "/p/partidas/", "/imagem.png", badMatchTokens)

	// Public routes (page and image) must reject mutations (POST/PUT/PATCH/DELETE).
	client.Post("/p/partidas/"+strings.Repeat("z", 40), nil).AssertStatus(http.StatusMethodNotAllowed)
	client.Delete("/p/partidas/" + strings.Repeat("z", 40)).AssertStatus(http.StatusMethodNotAllowed)
	client.Post("/p/partidas/"+strings.Repeat("z", 40)+"/imagem.png", nil).AssertStatus(http.StatusMethodNotAllowed)
	client.Delete("/p/partidas/" + strings.Repeat("z", 40) + "/imagem.png").AssertStatus(http.StatusMethodNotAllowed)

	// Guest is redirected to /login on management routes.
	client.WithoutRedirects().Post("/partidas/"+itoa64(created.ID)+"/link-publico", nil).AssertRedirect("/login")
	client.WithoutRedirects().Post("/partidas/"+itoa64(created.ID)+"/link-publico/regenerar", nil).AssertRedirect("/login")
	client.WithoutRedirects().Delete("/partidas/" + itoa64(created.ID) + "/link-publico").AssertRedirect("/login")

	// Foreign authenticated user receives 404 on management routes.
	client.ActingAs(&foreign).PostJSON("/partidas/"+itoa64(created.ID)+"/link-publico", nil).AssertNotFound()
	client.ActingAs(&foreign).PostJSON("/partidas/"+itoa64(created.ID)+"/link-publico/regenerar", nil).AssertNotFound()
	client.ActingAs(&foreign).DeleteJSON("/partidas/" + itoa64(created.ID) + "/link-publico").AssertNotFound()
}

// Ported from StatsTest.php: "dono ativa, reutiliza, regenera e desativa o link público do cartão do jogador via redirect e via fetch JSON"
func TestPlayerPublicLinkLifecycleRedirectAndJSON(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	player := client.Create(factories.Player.For("user", owner))

	enableJSON := client.ActingAs(&owner).
		PostJSON("/jogadores/"+itoa64(player.ID)+"/link-publico", nil).
		AssertOK().
		AssertJSONPath("enabled", true).
		JSON[struct {
		Enabled bool   `json:"enabled"`
		URL     string `json:"url"`
	}]()
	firstToken := extractPublicTokenFromURL(t, enableJSON.URL, "/p/jogadores/")

	playerShowPath := "/estatisticas/jogadores/" + itoa64(player.ID)

	// URL present in authenticated player stats page props.
	client.ActingAs(&owner).
		Get(playerShowPath).
		AssertOK().
		AssertInertia("stats/Player").
		AssertProp("public_link.enabled", true).
		AssertProp("public_link.url", enableJSON.URL)

	// Re-activating via redirect reuses the exact same token.
	client.ActingAs(&owner).
		WithoutRedirects().
		WithHeader("Referer", playerShowPath).
		Post("/jogadores/"+itoa64(player.ID)+"/link-publico", nil).
		AssertRedirect(playerShowPath)
	client.ActingAs(&owner).
		Get(playerShowPath).
		AssertOK().
		AssertProp("public_link.url", enableJSON.URL)

	// Regenerating via redirect swaps token and invalidates the old one.
	client.ActingAs(&owner).
		WithoutRedirects().
		WithHeader("Referer", playerShowPath).
		Post("/jogadores/"+itoa64(player.ID)+"/link-publico/regenerar", nil).
		AssertRedirect(playerShowPath)

	secondURL := client.ActingAs(&owner).
		Get(playerShowPath).
		AssertOK().
		Prop[string]("public_link.url")
	secondToken := extractPublicTokenFromURL(t, secondURL, "/p/jogadores/")
	if secondToken == firstToken {
		t.Fatal("expected regenerated player token to differ from first token")
	}

	client.Get("/p/jogadores/" + firstToken).AssertNotFound()
	client.Get("/p/jogadores/" + firstToken + "/imagem.png").AssertNotFound()
	client.Get("/p/jogadores/" + secondToken).AssertOK()
	assertPublicPNGImageResponse(t, client.Get("/p/jogadores/"+secondToken+"/imagem.png"))

	// Disable via redirect clears token and returns 404.
	client.ActingAs(&owner).
		WithoutRedirects().
		WithHeader("Referer", playerShowPath).
		Delete("/jogadores/" + itoa64(player.ID) + "/link-publico").
		AssertRedirect(playerShowPath)

	client.ActingAs(&owner).
		Get("/estatisticas/jogadores/"+itoa64(player.ID)).
		AssertOK().
		AssertProp("public_link.enabled", false).
		AssertProp("public_link.url", nil)

	client.Get("/p/jogadores/" + secondToken).AssertNotFound()
	client.Get("/p/jogadores/" + secondToken + "/imagem.png").AssertNotFound()
}

// Ported from StatsTest.php: "isolamento do link público do jogador: visitante redireciona para login e outro usuário recebe 404"
func TestPlayerPublicLinkIsolationAndUniform404(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	player := client.Create(factories.Player.For("user", owner))
	foreign := client.Create(factories.User)

	// Active match token must 404 identically on player public route.
	match := client.Create(factories.HockeyMatch.For("user", owner))
	matchEnabled := client.ActingAs(&owner).
		PostJSON("/partidas/"+itoa64(match.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	matchToken := extractPublicTokenFromURL(t, matchEnabled.URL, "/p/partidas/")

	// Enable then disable player token to obtain a revoked token.
	playerEnabled := client.ActingAs(&owner).
		PostJSON("/jogadores/"+itoa64(player.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	revokedToken := extractPublicTokenFromURL(t, playerEnabled.URL, "/p/jogadores/")
	client.ActingAs(&owner).
		DeleteJSON("/jogadores/" + itoa64(player.ID) + "/link-publico").
		AssertOK()

	badPlayerTokens := []string{
		"curto",
		strings.Repeat("!", 40),
		strings.Repeat("z", 40),
		revokedToken,
		matchToken,
	}
	assertUniformPublicNotFound(t, client, "/p/jogadores/", "", badPlayerTokens)
	assertUniformPublicNotFound(t, client, "/p/jogadores/", "/imagem.png", badPlayerTokens)

	// Public routes (page and image) reject non-GET/HEAD.
	client.Post("/p/jogadores/"+strings.Repeat("z", 40), nil).AssertStatus(http.StatusMethodNotAllowed)
	client.Delete("/p/jogadores/" + strings.Repeat("z", 40)).AssertStatus(http.StatusMethodNotAllowed)
	client.Post("/p/jogadores/"+strings.Repeat("z", 40)+"/imagem.png", nil).AssertStatus(http.StatusMethodNotAllowed)
	client.Delete("/p/jogadores/" + strings.Repeat("z", 40) + "/imagem.png").AssertStatus(http.StatusMethodNotAllowed)

	// Guest redirected to login on management routes.
	client.WithoutRedirects().Post("/jogadores/"+itoa64(player.ID)+"/link-publico", nil).AssertRedirect("/login")
	client.WithoutRedirects().Post("/jogadores/"+itoa64(player.ID)+"/link-publico/regenerar", nil).AssertRedirect("/login")
	client.WithoutRedirects().Delete("/jogadores/" + itoa64(player.ID) + "/link-publico").AssertRedirect("/login")

	// Foreign authenticated user gets 404 on management routes.
	client.ActingAs(&foreign).PostJSON("/jogadores/"+itoa64(player.ID)+"/link-publico", nil).AssertNotFound()
	client.ActingAs(&foreign).PostJSON("/jogadores/"+itoa64(player.ID)+"/link-publico/regenerar", nil).AssertNotFound()
	client.ActingAs(&foreign).DeleteJSON("/jogadores/" + itoa64(player.ID) + "/link-publico").AssertNotFound()
}

// Ported from StatsTest.php: "página pública do cartão do jogador renderiza componente certo, números corretos e payload sem dados privados"
func TestPublicPlayerCardRendersStatsAndNoPrivateData(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User, func(u *models.User) {
		u.PrimaryColor = "#0f766e"
		u.SecondaryColor = "#eab308"
	})
	scorer := client.Create(factories.Player.For("user", owner), func(p *models.Player) {
		p.Name = "Craque da Quadra"
		p.JerseyNumber = 10
		p.Level = numeric.MustParse("4.5")
	})
	assist := client.Create(factories.Player.For("user", owner), func(p *models.Player) {
		p.Name = "Garçom"
		p.JerseyNumber = 8
		p.Level = numeric.MustParse("4.0")
	})

	// Foreign tenant with a player of the same name/jersey and 3 goals to verify strict isolation.
	foreignOwner := client.Create(factories.User)
	foreignPlayer := client.Create(factories.Player.For("user", foreignOwner), func(p *models.Player) {
		p.Name = "Craque da Quadra"
		p.JerseyNumber = 10
	})
	foreignPayload := makeMatchPayload(t, client, foreignOwner, foreignPlayer, nil)
	foreignPayload["home_score"] = 2
	foreignPayload["goals"] = []any{
		foreignPayload["goals"].([]any)[0],
		map[string]any{
			"id": "g-foreign-2", "team": "home",
			"scorer_id": foreignPlayer.ID, "scorer_name": foreignPlayer.Name,
			"assist_id": nil, "assist_name": nil,
			"period": 1, "elapsed_seconds": 60, "remaining_seconds": 540,
			"recorded_at": "2026-11-19T00:10:00Z",
		},
	}
	client.ActingAs(&foreignOwner).PostJSON("/partidas", foreignPayload).AssertCreated()

	payload := makeMatchPayload(t, client, owner, scorer, &assist)
	payload["started_at"] = "2026-11-19T00:05:00Z"
	payload["finished_at"] = "2026-11-19T00:30:00Z"
	g0 := payload["goals"].([]any)[0].(map[string]any)
	g0["assist_id"] = assist.ID
	g0["assist_name"] = assist.Name
	payload["home_score"] = 2
	payload["goals"] = append(payload["goals"].([]any), map[string]any{
		"id":                "goal-2",
		"team":              "home",
		"scorer_id":         assist.ID,
		"scorer_name":       assist.Name,
		"assist_id":         scorer.ID,
		"assist_name":       scorer.Name,
		"period":            2,
		"elapsed_seconds":   120,
		"remaining_seconds": 480,
		"recorded_at":       "2026-11-19T00:20:00Z",
	})

	client.ActingAs(&owner).PostJSON("/partidas", payload).AssertCreated()
	enabled := client.ActingAs(&owner).
		PostJSON("/jogadores/"+itoa64(scorer.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	token := extractPublicTokenFromURL(t, enabled.URL, "/p/jogadores/")

	res := client.Get("/p/jogadores/"+token).
		AssertOK().
		AssertHeader("X-Robots-Tag", "noindex, nofollow").
		AssertHeader("Referrer-Policy", "no-referrer").
		AssertInertia("public/players/Show").
		AssertProp("player.name", "Craque da Quadra").
		AssertProp("player.jersey_number", 10).
		AssertProp("player.games", 1).
		AssertProp("player.goals", 1).
		AssertProp("player.assists", 1).
		AssertProp("player.points", 2).
		AssertProp("player.points_per_game", 2.0).
		AssertProp("player.frequency", 100.0).
		AssertProp("player.last_match_at", "18/11/2026 21:30").
		AssertProp("period_label", "Tudo").
		AssertProp("team_colors.secondary_color", "#eab308").
		AssertPropMissing("public_link").
		AssertProp("team", nil).
		AssertProp("auth.user", nil)

	forbidden := map[string]bool{
		"id":                  true,
		"user_id":             true,
		"email":               true,
		"password":            true,
		"client_uuid":         true,
		"public_token":        true,
		"public_token_hash":   true,
		"public_token_enc":    true,
		"public_enabled_at":   true,
		"settings":            true,
		"photo_path":          true,
		"logo_path":           true,
		"present":             true,
		"presence_changed_at": true,
		"archived_at":         true,
		"created_at":          true,
		"updated_at":          true,
	}
	assertPropsContainNoPrivateKeys(t, map[string]any{
		"player":       res.Prop[map[string]any]("player"),
		"team_colors":  res.Prop[map[string]any]("team_colors"),
		"period_label": res.Prop[string]("period_label"),
	}, forbidden)
}

// Ported from StatsTest.php: "página pública do jogador inclui Open Graph escapado, imagem PNG 200 para ativo, 404 para desativado e funciona para arquivado com selo"
func TestPublicPlayerPageOpenGraphEscapedAndArchivedBadge(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	archivedAt := time.Now().UTC()
	player := client.Create(factories.Player.For("user", owner), func(p *models.Player) {
		p.Name = "Goleador <script>alert(1)</script>"
		p.JerseyNumber = 10
		p.Level = numeric.MustParse("5.0")
		p.ArchivedAt = &archivedAt
		p.Present = false
	})

	enabled := client.ActingAs(&owner).
		PostJSON("/jogadores/"+itoa64(player.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	token := extractPublicTokenFromURL(t, enabled.URL, "/p/jogadores/")
	wantImgURL := "http://example.com/p/jogadores/" + token + "/imagem.png"

	client.Get("/p/jogadores/"+token).
		AssertOK().
		AssertInertia("public/players/Show").
		AssertProp("player.archived", true).
		AssertMeta("robots", "noindex, nofollow").
		AssertMeta("twitter:card", "summary_large_image").
		AssertMeta("og:type", "website").
		AssertMeta("og:title", "Goleador <script>alert(1)</script> #10 — Hockey Game").
		AssertMeta("og:image", wantImgURL).
		AssertMeta("twitter:image", wantImgURL).
		AssertSeeHTML(`property="og:title"`).
		AssertSeeHTML(`property="og:description"`).
		AssertSeeHTML(`property="og:image" content="` + wantImgURL + `"`).
		AssertSeeHTML(`name="twitter:card" content="summary_large_image"`).
		AssertSeeHTML(`name="twitter:image" content="` + wantImgURL + `"`).
		AssertSeeHTML(`Goleador &lt;script&gt;alert(1)&lt;/script&gt; #10 — Hockey Game`).
		AssertDontSeeHTML(`<script>alert(1)</script>`).
		AssertDontSeeHTML(owner.Email)

	assertPublicPNGImageResponse(t, client.Get("/p/jogadores/"+token+"/imagem.png"))

	headRes := client.Head("/p/jogadores/"+token+"/imagem.png").
		AssertOK().
		AssertHeader("Content-Type", "image/png").
		AssertHeader("Cache-Control", "public, max-age=300, s-maxage=300").
		AssertHeader("X-Content-Type-Options", "nosniff")
	if headRes.Body != "" {
		t.Fatalf("expected empty body on HEAD player image, got %d bytes", len(headRes.Body))
	}
	if headRes.Header.Get("Content-Length") == "" {
		t.Fatal("expected Content-Length header on HEAD player image")
	}

	// Revoking public_enabled_at immediately makes both page and image return 404 without public cache.
	if _, err := db.Table("players").WhereEq("id", player.ID).Update(client.Context(), db.Values{
		"public_enabled_at": nil,
	}); err != nil {
		t.Fatalf("revoke player public_enabled_at: %v", err)
	}
	revokedImg := client.Get("/p/jogadores/" + token + "/imagem.png").AssertNotFound()
	if strings.Contains(strings.ToLower(revokedImg.Header.Get("Cache-Control")), "public") {
		t.Fatalf("revoked player image 404 must not send public Cache-Control, got %q", revokedImg.Header.Get("Cache-Control"))
	}
	client.Get("/p/jogadores/" + token).AssertNotFound()

	// Re-enable generates a fresh token; disabling via DELETE returns 404 for both page and image.
	reEnabled := client.ActingAs(&owner).
		PostJSON("/jogadores/"+itoa64(player.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	newToken := extractPublicTokenFromURL(t, reEnabled.URL, "/p/jogadores/")
	if newToken == token {
		t.Fatal("expected re-enabled player token to differ from revoked token")
	}
	client.Get("/p/jogadores/" + token + "/imagem.png").AssertNotFound()
	assertPublicPNGImageResponse(t, client.Get("/p/jogadores/"+newToken+"/imagem.png"))

	client.ActingAs(&owner).
		DeleteJSON("/jogadores/" + itoa64(player.ID) + "/link-publico").
		AssertOK()
	client.Get("/p/jogadores/" + newToken).AssertNotFound()
	client.Get("/p/jogadores/" + newToken + "/imagem.png").AssertNotFound()
}

func TestPublicLinksRateLimited120PerMinutePerIP(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	player := client.Create(factories.Player.For("user", owner))

	created := client.ActingAs(&owner).
		PostJSON("/partidas", makeMatchPayload(t, client, owner, player, nil)).
		AssertCreated().
		JSON[struct {
		ID int64 `json:"id"`
	}]()
	matchEnabled := client.ActingAs(&owner).
		PostJSON("/partidas/"+itoa64(created.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	matchToken := extractPublicTokenFromURL(t, matchEnabled.URL, "/p/partidas/")

	enabled := client.ActingAs(&owner).
		PostJSON("/jogadores/"+itoa64(player.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	token := extractPublicTokenFromURL(t, enabled.URL, "/p/jogadores/")

	ip1 := "198.51.100.10"
	ip2 := "198.51.100.20"

	client.Freeze()
	for i := range 120 {
		res := client.WithIP(ip1).Get("/p/jogadores/" + token).AssertOK()
		if i == 0 {
			res.AssertHeader("X-RateLimit-Limit", "120")
		}
	}

	// 121st request from ip1 returns 429 with Retry-After and X-RateLimit-Remaining: 0.
	blocked := client.WithIP(ip1).
		Get("/p/jogadores/"+token).
		AssertTooManyRequests().
		AssertHeader("X-RateLimit-Remaining", "0")
	if blocked.Header.Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on 429 response")
	}

	// Public PNG image routes share the exact same "public" per-IP bucket -> 429 immediately.
	blockedPlayerImg := client.WithIP(ip1).
		Get("/p/jogadores/"+token+"/imagem.png").
		AssertTooManyRequests().
		AssertHeader("X-RateLimit-Remaining", "0")
	if blockedPlayerImg.Header.Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on 429 player image response")
	}
	blockedMatchImg := client.WithIP(ip1).
		Get("/p/partidas/"+matchToken+"/imagem.png").
		AssertTooManyRequests().
		AssertHeader("X-RateLimit-Remaining", "0")
	if blockedMatchImg.Header.Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on 429 match image response")
	}

	// Authenticated request from the same IP still shares the per-IP public bucket -> 429.
	client.ActingAs(&owner).
		WithIP(ip1).
		Get("/p/jogadores/" + token).
		AssertTooManyRequests()

	// Another IP is unaffected and still gets 200 OK for both page and PNG images.
	client.WithIP(ip2).
		Get("/p/jogadores/" + token).
		AssertOK()
	client.WithIP(ip2).
		Get("/p/jogadores/"+token+"/imagem.png").
		AssertOK().
		AssertHeader("Content-Type", "image/png")
	client.WithIP(ip2).
		Get("/p/partidas/"+matchToken+"/imagem.png").
		AssertOK().
		AssertHeader("Content-Type", "image/png")

	// After 2 minutes, ip1 recovers and receives 200 OK again for page and PNG images.
	client.Travel(2 * time.Minute)
	client.WithIP(ip1).
		Get("/p/jogadores/" + token).
		AssertOK()
	client.WithIP(ip1).
		Get("/p/jogadores/"+token+"/imagem.png").
		AssertOK().
		AssertHeader("Content-Type", "image/png")
	client.WithIP(ip1).
		Get("/p/partidas/"+matchToken+"/imagem.png").
		AssertOK().
		AssertHeader("Content-Type", "image/png")
}

func TestPublicMatchResolverMultipleActiveTokensAcrossTenants(t *testing.T) {
	client := tests.New(t)
	tenantA := client.Create(factories.User)
	tenantB := client.Create(factories.User)

	scorerA1 := client.Create(factories.Player.For("user", tenantA), func(p *models.Player) {
		p.Name = "Artilheiro Falcões"
		p.JerseyNumber = 11
	})
	scorerA2 := client.Create(factories.Player.For("user", tenantA), func(p *models.Player) {
		p.Name = "Artilheiro Lobos"
		p.JerseyNumber = 22
	})
	scorerB := client.Create(factories.Player.For("user", tenantB), func(p *models.Player) {
		p.Name = "Artilheiro Águias"
		p.JerseyNumber = 33
	})

	createMatch := func(owner models.User, scorer models.Player, homeName string, homeScore, awayScore int) int64 {
		payload := makeMatchPayload(t, client, owner, scorer, nil)
		payload["home_score"] = homeScore
		payload["away_score"] = awayScore
		payload["roster"].(map[string]any)["home"].(map[string]any)["name"] = homeName
		goals := payload["goals"].([]any)
		for len(goals) < homeScore {
			goals = append(goals, map[string]any{
				"id":                "gol-extra-" + strconv.Itoa(len(goals)+1),
				"team":              "home",
				"scorer_id":         scorer.ID,
				"scorer_name":       scorer.Name,
				"assist_id":         nil,
				"assist_name":       nil,
				"period":            1,
				"elapsed_seconds":   40 + len(goals)*10,
				"remaining_seconds": 560 - len(goals)*10,
				"recorded_at":       time.Now().UTC().Format(time.RFC3339),
			})
		}
		awayPlayers := payload["roster"].(map[string]any)["away"].(map[string]any)["players"].([]any)
		awayPlayer := awayPlayers[0].(map[string]any)
		for awayCount := 0; awayCount < awayScore; awayCount++ {
			goals = append(goals, map[string]any{
				"id":                "gol-away-" + strconv.Itoa(awayCount+1),
				"team":              "away",
				"scorer_id":         awayPlayer["id"],
				"scorer_name":       awayPlayer["name"],
				"assist_id":         nil,
				"assist_name":       nil,
				"period":            2,
				"elapsed_seconds":   100 + awayCount*10,
				"remaining_seconds": 500 - awayCount*10,
				"recorded_at":       time.Now().UTC().Format(time.RFC3339),
			})
		}
		payload["goals"] = goals

		created := client.ActingAs(&owner).
			PostJSON("/partidas", payload).
			AssertCreated().
			JSON[struct {
			ID int64 `json:"id"`
		}]()
		return created.ID
	}

	m1ID := createMatch(tenantA, scorerA1, "Falcões", 3, 1)
	m2ID := createMatch(tenantA, scorerA2, "Lobos", 2, 0)
	m3ID := createMatch(tenantB, scorerB, "Águias", 4, 2)

	enableMatch := func(owner models.User, matchID int64) string {
		res := client.ActingAs(&owner).
			PostJSON("/partidas/"+itoa64(matchID)+"/link-publico", nil).
			AssertOK().
			JSON[struct {
			URL string `json:"url"`
		}]()
		return extractPublicTokenFromURL(t, res.URL, "/p/partidas/")
	}

	tok1 := enableMatch(tenantA, m1ID)
	tok2 := enableMatch(tenantA, m2ID)
	tok3 := enableMatch(tenantB, m3ID)

	// Resolve starting from the last created match back to the first.
	checks := []struct {
		token     string
		homeName  string
		homeScore int
		awayScore int
		scorer    string
	}{
		{token: tok3, homeName: "Águias", homeScore: 4, awayScore: 2, scorer: scorerB.Name},
		{token: tok2, homeName: "Lobos", homeScore: 2, awayScore: 0, scorer: scorerA2.Name},
		{token: tok1, homeName: "Falcões", homeScore: 3, awayScore: 1, scorer: scorerA1.Name},
	}

	for i, tc := range checks {
		client.Get("/p/partidas/"+tc.token).
			AssertOK().
			AssertInertia("public/matches/Show").
			AssertProp("match.roster.home.name", tc.homeName).
			AssertProp("match.home_score", tc.homeScore).
			AssertProp("match.away_score", tc.awayScore).
			AssertProp("goals.0.scorer_name", tc.scorer)
		_ = i
	}
}

func TestPublicPlayerResolverMultipleActiveTokensWithMisalignedIDs(t *testing.T) {
	client := tests.New(t)
	tenantA := client.Create(factories.User, func(u *models.User) {
		u.PrimaryColor = "#0f766e"
		u.SecondaryColor = "#eab308"
	})
	tenantB := client.Create(factories.User, func(u *models.User) {
		u.PrimaryColor = "#dc2626"
		u.SecondaryColor = "#2563eb"
	})

	// Create extra players first so player.ID != user.ID for both tenants.
	for i := range 3 {
		client.Create(factories.Player.For("user", tenantA), func(p *models.Player) {
			p.Name = "Extra " + strconv.Itoa(i+1)
			p.JerseyNumber = 50 + i
		})
	}

	playerA := client.Create(factories.Player.For("user", tenantA), func(p *models.Player) {
		p.Name = "Jogador Alfa"
		p.JerseyNumber = 14
	})
	playerB := client.Create(factories.Player.For("user", tenantB), func(p *models.Player) {
		p.Name = "Jogador Beta"
		p.JerseyNumber = 27
	})

	if playerA.ID == tenantA.ID || playerB.ID == tenantB.ID {
		t.Fatalf("expected misaligned player/user IDs, got playerA=%d userA=%d playerB=%d userB=%d",
			playerA.ID, tenantA.ID, playerB.ID, tenantB.ID)
	}

	// Tenant A: 1 goal for playerA.
	client.ActingAs(&tenantA).
		PostJSON("/partidas", makeMatchPayload(t, client, tenantA, playerA, nil)).
		AssertCreated()

	// Tenant B: 2 goals for playerB.
	payloadB := makeMatchPayload(t, client, tenantB, playerB, nil)
	payloadB["home_score"] = 2
	payloadB["goals"] = append(payloadB["goals"].([]any), map[string]any{
		"id":                "gol-b-2",
		"team":              "home",
		"scorer_id":         playerB.ID,
		"scorer_name":       playerB.Name,
		"assist_id":         nil,
		"assist_name":       nil,
		"period":            2,
		"elapsed_seconds":   120,
		"remaining_seconds": 480,
		"recorded_at":       time.Now().UTC().Format(time.RFC3339),
	})
	client.ActingAs(&tenantB).PostJSON("/partidas", payloadB).AssertCreated()

	enablePlayer := func(owner models.User, playerID int64) string {
		res := client.ActingAs(&owner).
			PostJSON("/jogadores/"+itoa64(playerID)+"/link-publico", nil).
			AssertOK().
			JSON[struct {
			URL string `json:"url"`
		}]()
		return extractPublicTokenFromURL(t, res.URL, "/p/jogadores/")
	}

	tokA := enablePlayer(tenantA, playerA.ID)
	tokB := enablePlayer(tenantB, playerB.ID)

	// Resolve starting from last created player back to first.
	client.Get("/p/jogadores/"+tokB).
		AssertOK().
		AssertInertia("public/players/Show").
		AssertProp("player.name", "Jogador Beta").
		AssertProp("player.jersey_number", 27).
		AssertProp("player.goals", 2).
		AssertProp("team_colors.secondary_color", "#2563eb")

	client.Get("/p/jogadores/"+tokA).
		AssertOK().
		AssertInertia("public/players/Show").
		AssertProp("player.name", "Jogador Alfa").
		AssertProp("player.jersey_number", 14).
		AssertProp("player.goals", 1).
		AssertProp("team_colors.secondary_color", "#eab308")
}

func TestPublicLinksRevokedWithRealHashReturnUniform404InHTMLAndJSON(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	player := client.Create(factories.Player.For("user", owner))

	created := client.ActingAs(&owner).
		PostJSON("/partidas", makeMatchPayload(t, client, owner, player, nil)).
		AssertCreated().
		JSON[struct {
		ID int64 `json:"id"`
	}]()

	matchEnabled := client.ActingAs(&owner).
		PostJSON("/partidas/"+itoa64(created.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	matchToken := extractPublicTokenFromURL(t, matchEnabled.URL, "/p/partidas/")
	client.Get("/p/partidas/" + matchToken).AssertOK()

	playerEnabled := client.ActingAs(&owner).
		PostJSON("/jogadores/"+itoa64(player.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	playerToken := extractPublicTokenFromURL(t, playerEnabled.URL, "/p/jogadores/")
	client.Get("/p/jogadores/" + playerToken).AssertOK()

	// Clear ONLY public_enabled_at while keeping real public_token_hash and public_token_enc intact.
	if _, err := db.Table("matches").WhereEq("id", created.ID).Update(client.Context(), db.Values{
		"public_enabled_at": nil,
	}); err != nil {
		t.Fatalf("revoke match public_enabled_at: %v", err)
	}
	if _, err := db.Table("players").WhereEq("id", player.ID).Update(client.Context(), db.Values{
		"public_enabled_at": nil,
	}); err != nil {
		t.Fatalf("revoke player public_enabled_at: %v", err)
	}

	missingToken := strings.Repeat("x", 40)

	wantMatchJSON := client.GetJSON("/p/partidas/" + missingToken).AssertNotFound().Body
	gotMatchJSON := client.GetJSON("/p/partidas/" + matchToken).AssertNotFound().Body
	if gotMatchJSON != wantMatchJSON {
		t.Fatalf("revoked match JSON 404 body = %q, want %q", gotMatchJSON, wantMatchJSON)
	}
	client.Get("/p/partidas/" + matchToken).AssertNotFound().AssertInertia("Error")

	wantPlayerJSON := client.GetJSON("/p/jogadores/" + missingToken).AssertNotFound().Body
	gotPlayerJSON := client.GetJSON("/p/jogadores/" + playerToken).AssertNotFound().Body
	if gotPlayerJSON != wantPlayerJSON {
		t.Fatalf("revoked player JSON 404 body = %q, want %q", gotPlayerJSON, wantPlayerJSON)
	}
	client.Get("/p/jogadores/" + playerToken).AssertNotFound().AssertInertia("Error")
}

func TestPublicLinkDisableClearsAllColumnsAndReenableRotatesToken(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	player := client.Create(factories.Player.For("user", owner))

	created := client.ActingAs(&owner).
		PostJSON("/partidas", makeMatchPayload(t, client, owner, player, nil)).
		AssertCreated().
		JSON[struct {
		ID int64 `json:"id"`
	}]()

	type rawTokenRow struct {
		PublicTokenHash *string
		PublicTokenEnc  *string
		PublicEnabledAt *time.Time
	}

	verifyLifecycle := func(table string, resourceID int64, managePath, publicPrefix string) {
		t.Helper()

		enable := func() string {
			res := client.ActingAs(&owner).
				PostJSON(managePath, nil).
				AssertOK().
				AssertJSONPath("enabled", true).
				JSON[struct {
				URL string `json:"url"`
			}]()
			return extractPublicTokenFromURL(t, res.URL, publicPrefix)
		}

		// 1. Enable -> 200; idempotent re-enable while active -> same token.
		tok1 := enable()
		client.Get(publicPrefix + tok1).AssertOK()
		assertPublicPNGImageResponse(t, client.Get(publicPrefix+tok1+"/imagem.png"))
		tok1Reuse := enable()
		if tok1Reuse != tok1 {
			t.Fatalf("%s: expected idempotent enable while active to reuse token", table)
		}

		// 2. Disable -> all 3 columns must be NULL; old token -> 404.
		client.ActingAs(&owner).
			DeleteJSON(managePath).
			AssertOK().
			AssertJSONPath("enabled", false).
			AssertJSONPath("url", nil)

		clearedRow, err := db.Table(table).
			Select("public_token_hash", "public_token_enc", "public_enabled_at").
			WhereEq("id", resourceID).
			First[rawTokenRow](client.Context())
		if err != nil {
			t.Fatalf("%s: read cleared columns: %v", table, err)
		}
		if clearedRow.PublicTokenHash != nil || clearedRow.PublicTokenEnc != nil || clearedRow.PublicEnabledAt != nil {
			t.Fatalf("%s: expected all 3 public link columns NULL after DELETE, got hashSet=%v encSet=%v enabledSet=%v",
				table, clearedRow.PublicTokenHash != nil, clearedRow.PublicTokenEnc != nil, clearedRow.PublicEnabledAt != nil)
		}
		client.Get(publicPrefix + tok1).AssertNotFound()
		client.Get(publicPrefix + tok1 + "/imagem.png").AssertNotFound()

		// 3. Re-enable after disable -> MUST generate a brand new token; old -> 404, new -> 200.
		tok2 := enable()
		if tok2 == tok1 {
			t.Fatalf("%s: expected re-enable after disable to rotate to a new token", table)
		}
		client.Get(publicPrefix + tok1).AssertNotFound()
		client.Get(publicPrefix + tok1 + "/imagem.png").AssertNotFound()
		client.Get(publicPrefix + tok2).AssertOK()
		assertPublicPNGImageResponse(t, client.Get(publicPrefix+tok2+"/imagem.png"))

		// 4. Bug f3a guard: even if public_enabled_at is cleared with hash+enc still present,
		// re-enabling must rotate to a new token rather than resurrecting the disabled token.
		if _, err := db.Table(table).WhereEq("id", resourceID).Update(client.Context(), db.Values{
			"public_enabled_at": nil,
		}); err != nil {
			t.Fatalf("%s: clear public_enabled_at: %v", table, err)
		}
		tok3 := enable()
		if tok3 == tok2 {
			t.Fatalf("%s: expected enable on inactive row with lingering hash/enc to rotate token", table)
		}
		client.Get(publicPrefix + tok2).AssertNotFound()
		client.Get(publicPrefix + tok2 + "/imagem.png").AssertNotFound()
		client.Get(publicPrefix + tok3).AssertOK()
		assertPublicPNGImageResponse(t, client.Get(publicPrefix+tok3+"/imagem.png"))
	}

	verifyLifecycle("matches", created.ID, "/partidas/"+itoa64(created.ID)+"/link-publico", "/p/partidas/")
	verifyLifecycle("players", player.ID, "/jogadores/"+itoa64(player.ID)+"/link-publico", "/p/jogadores/")
}
