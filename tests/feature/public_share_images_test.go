package feature_test

import (
	"bytes"
	"context"
	"image/color"
	"image/png"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/numeric"

	"app/database/factories"
	"app/handlers/publicmatches"
	"app/handlers/publicplayers"
	"app/models"
	"app/services"
	"app/shareimage"
	"app/support"
	"app/tenancy"
	"app/tests"
)

func decodeAndAssertPixel(t *testing.T, raw []byte, x, y int, want color.RGBA, label string) {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("png.Decode (%s): %v", label, err)
	}
	if b := img.Bounds(); b.Dx() != shareimage.Width || b.Dy() != shareimage.Height {
		t.Fatalf("PNG bounds (%s) = %dx%d, want %dx%d", label, b.Dx(), b.Dy(), shareimage.Width, shareimage.Height)
	}
	got := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
	if got != want {
		t.Fatalf("%s pixel (%d,%d) = %v, want %v", label, x, y, got, want)
	}
}

func TestPublicShareImagesHostHeaderInjectionIgnored(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_URL": "https://hockey.example.test",
	}))
	owner := client.Create(factories.User)
	player := client.Create(factories.Player.For(owner, "user"))

	created := client.ActingAs(&owner).
		PostJSON("/partidas", makeMatchPayload(t, client, owner, player, nil)).
		AssertCreated().
		JSON[struct {
		ID int64 `json:"id"`
	}]()

	mEnabled := client.ActingAs(&owner).
		PostJSON("/partidas/"+itoa64(created.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	matchToken := extractPublicTokenFromURL(t, mEnabled.URL, "/p/partidas/")

	pEnabled := client.ActingAs(&owner).
		PostJSON("/jogadores/"+itoa64(player.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	playerToken := extractPublicTokenFromURL(t, pEnabled.URL, "/p/jogadores/")

	wantMatchPage := "https://hockey.example.test/p/partidas/" + matchToken
	wantMatchImg := wantMatchPage + "/imagem.png"
	client.WithHeader("Host", "evil.attacker.test").
		WithHeader("X-Forwarded-Host", "evil.attacker.test").
		Get("/p/partidas/"+matchToken).
		AssertOK().
		AssertMeta("og:url", wantMatchPage).
		AssertMeta("og:image", wantMatchImg).
		AssertMeta("twitter:image", wantMatchImg).
		AssertDontSeeHTML("evil.attacker.test")

	wantPlayerPage := "https://hockey.example.test/p/jogadores/" + playerToken
	wantPlayerImg := wantPlayerPage + "/imagem.png"
	client.WithHeader("Host", "evil.attacker.test").
		WithHeader("X-Forwarded-Host", "evil.attacker.test").
		Get("/p/jogadores/"+playerToken).
		AssertOK().
		AssertMeta("og:url", wantPlayerPage).
		AssertMeta("og:image", wantPlayerImg).
		AssertMeta("twitter:image", wantPlayerImg).
		AssertDontSeeHTML("evil.attacker.test")
}

func TestPublicMatchImagesMultiTenantIsolationAndDataParity(t *testing.T) {
	client := tests.New(t)
	tenantA := client.Create(factories.User)
	tenantB := client.Create(factories.User)

	scorerA1 := client.Create(factories.Player.For(tenantA, "user"), func(p *models.Player) {
		p.Name = "Falcão A1"
		p.JerseyNumber = 11
	})
	scorerA2 := client.Create(factories.Player.For(tenantA, "user"), func(p *models.Player) {
		p.Name = "Lobo A2"
		p.JerseyNumber = 22
	})
	scorerB := client.Create(factories.Player.For(tenantB, "user"), func(p *models.Player) {
		p.Name = "Águia B1"
		p.JerseyNumber = 33
	})

	createColoredMatch := func(owner models.User, scorer models.Player, homeName, homeColor, awayName, awayColor string, homeScore, awayScore int) int64 {
		payload := makeMatchPayload(t, client, owner, scorer, nil)
		payload["home_score"] = homeScore
		payload["away_score"] = awayScore
		roster := payload["roster"].(map[string]any)
		roster["home"].(map[string]any)["name"] = homeName
		roster["home"].(map[string]any)["color"] = homeColor
		roster["away"].(map[string]any)["name"] = awayName
		roster["away"].(map[string]any)["color"] = awayColor

		goals := payload["goals"].([]any)
		for len(goals) < homeScore {
			goals = append(goals, map[string]any{
				"id":                "gol-h-" + strconv.Itoa(len(goals)+1),
				"team":              "home",
				"scorer_id":         scorer.ID,
				"scorer_name":       scorer.Name,
				"assist_id":         nil,
				"assist_name":       nil,
				"period":            1,
				"elapsed_seconds":   45 + len(goals)*10,
				"remaining_seconds": 555 - len(goals)*10,
				"recorded_at":       time.Now().UTC().Format(time.RFC3339),
			})
		}
		awayPlayer := roster["away"].(map[string]any)["players"].([]any)[0].(map[string]any)
		for i := 0; i < awayScore; i++ {
			goals = append(goals, map[string]any{
				"id":                "gol-a-" + strconv.Itoa(i+1),
				"team":              "away",
				"scorer_id":         awayPlayer["id"],
				"scorer_name":       awayPlayer["name"],
				"assist_id":         nil,
				"assist_name":       nil,
				"period":            2,
				"elapsed_seconds":   100 + i*10,
				"remaining_seconds": 500 - i*10,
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

	m1 := createColoredMatch(tenantA, scorerA1, "Falcões", "#112233", "Corvos", "#445566", 3, 1)
	m2 := createColoredMatch(tenantA, scorerA2, "Lobos", "#223344", "Tigres", "#556677", 2, 0)
	m3 := createColoredMatch(tenantB, scorerB, "Águias", "#771122", "Panteras", "#882233", 4, 2)

	enableMatch := func(owner models.User, matchID int64) string {
		res := client.ActingAs(&owner).
			PostJSON("/partidas/"+itoa64(matchID)+"/link-publico", nil).
			AssertOK().
			JSON[struct {
			URL string `json:"url"`
		}]()
		return extractPublicTokenFromURL(t, res.URL, "/p/partidas/")
	}
	tok1 := enableMatch(tenantA, m1)
	tok2 := enableMatch(tenantA, m2)
	tok3 := enableMatch(tenantB, m3)

	// Also ensure a player token returns 404 on the match image route.
	pEnabled := client.ActingAs(&tenantA).
		PostJSON("/jogadores/"+itoa64(scorerA1.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	playerTok := extractPublicTokenFromURL(t, pEnabled.URL, "/p/jogadores/")
	client.Get("/p/partidas/" + playerTok + "/imagem.png").AssertNotFound()

	loc := support.LoadDisplayLocation("America/Sao_Paulo")
	cases := []struct {
		token     string
		homeName  string
		homeColor string
		awayColor string
		homeScore int
		awayScore int
		scorer    string
	}{
		{token: tok3, homeName: "Águias", homeColor: "#771122", awayColor: "#882233", homeScore: 4, awayScore: 2, scorer: scorerB.Name},
		{token: tok2, homeName: "Lobos", homeColor: "#223344", awayColor: "#556677", homeScore: 2, awayScore: 0, scorer: scorerA2.Name},
		{token: tok1, homeName: "Falcões", homeColor: "#112233", awayColor: "#445566", homeScore: 3, awayScore: 1, scorer: scorerA1.Name},
	}

	for _, tc := range cases {
		resolved, err := tenancy.ResolvePublicMatch(client.Context(), tc.token)
		if err != nil {
			t.Fatalf("ResolvePublicMatch(%s): %v", tc.homeName, err)
		}
		imgData := publicmatches.BuildImageData(resolved, loc)
		if imgData.HomeName != tc.homeName ||
			imgData.HomeScore != tc.homeScore ||
			imgData.AwayScore != tc.awayScore ||
			imgData.HomeColor != tc.homeColor ||
			imgData.AwayColor != tc.awayColor ||
			len(imgData.Scorers) == 0 || imgData.Scorers[0] != tc.scorer {
			t.Fatalf("BuildImageData(%s) mismatch: %+v", tc.homeName, imgData)
		}

		res := client.Get("/p/partidas/" + tc.token + "/imagem.png")
		assertPublicPNGImageResponse(t, res)

		raw := []byte(res.Body)
		decodeAndAssertPixel(t, raw, 10, 300, shareimage.ParseHexColor(tc.homeColor, shareimage.DefaultPrimaryHex), tc.homeName+" home stripe")
		decodeAndAssertPixel(t, raw, 1190, 300, shareimage.ParseHexColor(tc.awayColor, shareimage.DefaultPrimaryHex), tc.homeName+" away stripe")
		decodeAndAssertPixel(t, raw, 600, 10, shareimage.ColorNavy, tc.homeName+" navy bg")
	}
}

func TestPublicPlayerImagesMultiTenantIsolationMisalignedIDs(t *testing.T) {
	client := tests.New(t)
	tenantA := client.Create(factories.User, func(u *models.User) {
		u.PrimaryColor = "#0f766e"
		u.SecondaryColor = "#eab308"
	})
	tenantB := client.Create(factories.User, func(u *models.User) {
		u.PrimaryColor = "#7f1d1d"
		u.SecondaryColor = "#38bdf8"
	})

	// Extra players so player.ID != user.ID in both tenants.
	for i := range 3 {
		client.Create(factories.Player.For(tenantA, "user"), func(p *models.Player) {
			p.Name = "Extra " + strconv.Itoa(i+1)
			p.JerseyNumber = 60 + i
		})
	}

	playerA := client.Create(factories.Player.For(tenantA, "user"), func(p *models.Player) {
		p.Name = "Atleta Alfa"
		p.JerseyNumber = 14
		p.Level = numeric.MustParse("4.5")
	})
	playerB := client.Create(factories.Player.For(tenantB, "user"), func(p *models.Player) {
		p.Name = "Atleta Beta"
		p.JerseyNumber = 27
		p.Level = numeric.MustParse("3.5")
	})
	if playerA.ID == tenantA.ID || playerB.ID == tenantB.ID {
		t.Fatalf("expected misaligned IDs, got playerA=%d userA=%d playerB=%d userB=%d",
			playerA.ID, tenantA.ID, playerB.ID, tenantB.ID)
	}

	matchResA := client.ActingAs(&tenantA).
		PostJSON("/partidas", makeMatchPayload(t, client, tenantA, playerA, nil)).
		AssertCreated().
		JSON[struct {
		ID int64 `json:"id"`
	}]()
	mEnabled := client.ActingAs(&tenantA).
		PostJSON("/partidas/"+itoa64(matchResA.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	matchTok := extractPublicTokenFromURL(t, mEnabled.URL, "/p/partidas/")

	payloadB := makeMatchPayload(t, client, tenantB, playerB, nil)
	payloadB["home_score"] = 2
	payloadB["goals"] = append(payloadB["goals"].([]any), map[string]any{
		"id":                "gol-beta-2",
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

	// Match token on player image route returns 404.
	client.Get("/p/jogadores/" + matchTok + "/imagem.png").AssertNotFound()

	loc := support.LoadDisplayLocation("America/Sao_Paulo")
	themeA := support.ResolveTeamTheme(&tenantA)
	themeB := support.ResolveTeamTheme(&tenantB)

	cases := []struct {
		token         string
		wantName      string
		wantJersey    int
		wantGoals     int
		wantPrimary   string
		wantSecondary string
	}{
		{token: tokB, wantName: "Atleta Beta", wantJersey: 27, wantGoals: 2, wantPrimary: themeB.Primary, wantSecondary: themeB.Secondary},
		{token: tokA, wantName: "Atleta Alfa", wantJersey: 14, wantGoals: 1, wantPrimary: themeA.Primary, wantSecondary: themeA.Secondary},
	}

	for _, tc := range cases {
		resolved, err := tenancy.ResolvePublicPlayer(client.Context(), tc.token)
		if err != nil {
			t.Fatalf("ResolvePublicPlayer(%s): %v", tc.wantName, err)
		}
		imgData := publicplayers.BuildImageData(resolved, loc)
		if imgData.Name != tc.wantName ||
			imgData.JerseyNumber != tc.wantJersey ||
			imgData.Goals != tc.wantGoals ||
			imgData.Games != 1 ||
			imgData.PrimaryColor != tc.wantPrimary ||
			imgData.SecondaryColor != tc.wantSecondary {
			t.Fatalf("BuildImageData(%s) mismatch: %+v", tc.wantName, imgData)
		}

		res := client.Get("/p/jogadores/" + tc.token + "/imagem.png")
		assertPublicPNGImageResponse(t, res)

		raw := []byte(res.Body)
		primaryRGBA := shareimage.ParseHexColor(tc.wantPrimary, shareimage.DefaultPrimaryHex)
		secondaryRGBA := shareimage.ParseHexColor(tc.wantSecondary, shareimage.DefaultSecondaryHex)
		decodeAndAssertPixel(t, raw, 10, 300, primaryRGBA, tc.wantName+" left stripe")
		decodeAndAssertPixel(t, raw, 1190, 300, secondaryRGBA, tc.wantName+" right stripe")
		decodeAndAssertPixel(t, raw, 600, 10, shareimage.ColorNavy, tc.wantName+" navy bg")
		decodeAndAssertPixel(t, raw, 600, 55, primaryRGBA, tc.wantName+" top bar")
		decodeAndAssertPixel(t, raw, 600, 575, secondaryRGBA, tc.wantName+" bottom bar")
		decodeAndAssertPixel(t, raw, 210, 100, shareimage.ColorCardBg, tc.wantName+" card bg")
	}
}

func TestPublicShareImagesHeadReturnsEmptyBodyAndContentLength(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	player := client.Create(factories.Player.For(owner, "user"))

	created := client.ActingAs(&owner).
		PostJSON("/partidas", makeMatchPayload(t, client, owner, player, nil)).
		AssertCreated().
		JSON[struct {
		ID int64 `json:"id"`
	}]()

	mEnabled := client.ActingAs(&owner).
		PostJSON("/partidas/"+itoa64(created.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	matchToken := extractPublicTokenFromURL(t, mEnabled.URL, "/p/partidas/")

	pEnabled := client.ActingAs(&owner).
		PostJSON("/jogadores/"+itoa64(player.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	playerToken := extractPublicTokenFromURL(t, pEnabled.URL, "/p/jogadores/")

	for _, path := range []string{
		"/p/partidas/" + matchToken + "/imagem.png",
		"/p/jogadores/" + playerToken + "/imagem.png",
	} {
		getRes := client.Get(path)
		assertPublicPNGImageResponse(t, getRes)
		wantLen := strconv.Itoa(len(getRes.Body))
		wantETag := getRes.Header.Get("ETag")
		if !strings.HasPrefix(wantETag, `W/"`) {
			t.Fatalf("expected weak ETag W/\"...\" for %s, got %q", path, wantETag)
		}

		headRes := client.Head(path).
			AssertOK().
			AssertHeader("Content-Type", "image/png").
			AssertHeader("Cache-Control", "public, max-age=300, s-maxage=300").
			AssertHeader("X-Content-Type-Options", "nosniff").
			AssertHeader("X-Robots-Tag", "noindex, nofollow").
			AssertHeader("Referrer-Policy", "no-referrer").
			AssertHeader("Content-Length", wantLen).
			AssertHeader("ETag", wantETag)
		if headRes.Body != "" {
			t.Fatalf("HEAD %s returned non-empty body (%d bytes)", path, len(headRes.Body))
		}
		if len(headRes.Header.Values("Set-Cookie")) > 0 {
			t.Fatalf("HEAD %s must not emit Set-Cookie", path)
		}
	}
}

func TestPublicShareImagesBareNoCookiesAndNoSessionRows(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"SESSION_DRIVER": "database",
	}))
	owner := client.Create(factories.User)
	player := client.Create(factories.Player.For(owner, "user"))

	created := client.ActingAs(&owner).
		PostJSON("/partidas", makeMatchPayload(t, client, owner, player, nil)).
		AssertCreated().
		JSON[struct {
		ID int64 `json:"id"`
	}]()

	mEnabled := client.ActingAs(&owner).
		PostJSON("/partidas/"+itoa64(created.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	matchToken := extractPublicTokenFromURL(t, mEnabled.URL, "/p/partidas/")

	pEnabled := client.ActingAs(&owner).
		PostJSON("/jogadores/"+itoa64(player.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	playerToken := extractPublicTokenFromURL(t, pEnabled.URL, "/p/jogadores/")

	countSessions := func() int {
		n, err := db.Table("sessions").Count(client.Context())
		if err != nil {
			t.Fatalf("count sessions: %v", err)
		}
		return n
	}
	sessionsBefore := countSessions()

	matchImgPath := "/p/partidas/" + matchToken + "/imagem.png"
	playerImgPath := "/p/jogadores/" + playerToken + "/imagem.png"

	var matchETag, playerETag string
	for i := range 5 {
		mRes := client.Get(matchImgPath)
		assertPublicPNGImageResponse(t, mRes)
		if i == 0 {
			matchETag = mRes.Header.Get("ETag")
		}

		pRes := client.Get(playerImgPath)
		assertPublicPNGImageResponse(t, pRes)
		if i == 0 {
			playerETag = pRes.Header.Get("ETag")
		}
	}

	for _, path := range []string{matchImgPath, playerImgPath} {
		hRes := client.Head(path).AssertOK()
		if len(hRes.Header.Values("Set-Cookie")) > 0 {
			t.Fatalf("HEAD %s emitted Set-Cookie", path)
		}
	}

	// 304 conditional requests and 404 responses on Bare routes also emit zero cookies.
	nmMatch := client.WithHeader("If-None-Match", matchETag).Get(matchImgPath).AssertStatus(http.StatusNotModified)
	if len(nmMatch.Header.Values("Set-Cookie")) > 0 {
		t.Fatal("304 match image emitted Set-Cookie")
	}
	nmPlayer := client.WithHeader("If-None-Match", playerETag).Get(playerImgPath).AssertStatus(http.StatusNotModified)
	if len(nmPlayer.Header.Values("Set-Cookie")) > 0 {
		t.Fatal("304 player image emitted Set-Cookie")
	}
	notFoundImg := client.Get("/p/partidas/" + strings.Repeat("z", 40) + "/imagem.png").AssertNotFound()
	if len(notFoundImg.Header.Values("Set-Cookie")) > 0 {
		t.Fatal("404 match image emitted Set-Cookie")
	}

	sessionsAfter := countSessions()
	if sessionsAfter != sessionsBefore {
		t.Fatalf("Bare image requests created session rows: before=%d after=%d", sessionsBefore, sessionsAfter)
	}
}

func TestPublicShareImagesETag304RevocationAndLRUHit(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	player := client.Create(factories.Player.For(owner, "user"), func(p *models.Player) {
		p.Name = "Atleta Cache"
		p.JerseyNumber = 12
	})

	created := client.ActingAs(&owner).
		PostJSON("/partidas", makeMatchPayload(t, client, owner, player, nil)).
		AssertCreated().
		JSON[struct {
		ID int64 `json:"id"`
	}]()

	mEnabled := client.ActingAs(&owner).
		PostJSON("/partidas/"+itoa64(created.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	matchToken := extractPublicTokenFromURL(t, mEnabled.URL, "/p/partidas/")

	pEnabled := client.ActingAs(&owner).
		PostJSON("/jogadores/"+itoa64(player.ID)+"/link-publico", nil).
		AssertOK().
		JSON[struct {
		URL string `json:"url"`
	}]()
	playerToken := extractPublicTokenFromURL(t, pEnabled.URL, "/p/jogadores/")

	renderer := services.ShareImageRenderer(client.Context())
	matchImgPath := "/p/partidas/" + matchToken + "/imagem.png"
	playerImgPath := "/p/jogadores/" + playerToken + "/imagem.png"

	// 1. First GET renders once and sets DTO ETag.
	startRenders := renderer.RenderCount()
	m1 := client.Get(matchImgPath)
	assertPublicPNGImageResponse(t, m1)
	if renderer.RenderCount() != startRenders+1 {
		t.Fatalf("expected 1 match render, got delta %d", renderer.RenderCount()-startRenders)
	}
	matchETag := m1.Header.Get("ETag")

	// 2. Second GET hits LRU cache without rendering again.
	m2 := client.Get(matchImgPath)
	assertPublicPNGImageResponse(t, m2)
	if m2.Body != m1.Body || m2.Header.Get("ETag") != matchETag {
		t.Fatal("LRU hit returned mismatched body or ETag")
	}
	if renderer.RenderCount() != startRenders+1 {
		t.Fatalf("LRU cache hit unexpectedly triggered render: delta=%d", renderer.RenderCount()-startRenders)
	}

	// 3. Conditional GET with matching If-None-Match returns 304 without body or render.
	m304 := client.WithHeader("If-None-Match", matchETag).
		Get(matchImgPath).
		AssertStatus(http.StatusNotModified).
		AssertHeader("ETag", matchETag).
		AssertHeader("Cache-Control", "public, max-age=300, s-maxage=300").
		AssertHeader("X-Content-Type-Options", "nosniff").
		AssertHeader("X-Robots-Tag", "noindex, nofollow").
		AssertHeader("Referrer-Policy", "no-referrer")
	if m304.Body != "" {
		t.Fatalf("304 match image must return empty body, got %d bytes", len(m304.Body))
	}
	if renderer.RenderCount() != startRenders+1 {
		t.Fatalf("304 unexpectedly triggered render: delta=%d", renderer.RenderCount()-startRenders)
	}

	// Player image: 1st GET renders, 2nd hits LRU, 3rd returns 304 without render.
	p1 := client.Get(playerImgPath)
	assertPublicPNGImageResponse(t, p1)
	playerETag := p1.Header.Get("ETag")
	if renderer.RenderCount() != startRenders+2 {
		t.Fatalf("expected 1 player render, got total delta %d", renderer.RenderCount()-startRenders)
	}
	p2 := client.Get(playerImgPath)
	assertPublicPNGImageResponse(t, p2)
	if p2.Body != p1.Body || renderer.RenderCount() != startRenders+2 {
		t.Fatal("player LRU cache hit failed or re-rendered")
	}
	p304 := client.WithHeader("If-None-Match", playerETag).
		Get(playerImgPath).
		AssertStatus(http.StatusNotModified).
		AssertHeader("ETag", playerETag)
	if p304.Body != "" || renderer.RenderCount() != startRenders+2 {
		t.Fatal("player 304 returned body or rendered")
	}

	// 4. Data mutation produces a new ETag so old If-None-Match receives 200 with updated PNG.
	if _, err := db.Table("matches").WhereEq("id", created.ID).Update(client.Context(), db.Values{
		"home_score": 7,
	}); err != nil {
		t.Fatalf("update match home_score: %v", err)
	}
	mUpdated := client.WithHeader("If-None-Match", matchETag).Get(matchImgPath)
	assertPublicPNGImageResponse(t, mUpdated)
	newMatchETag := mUpdated.Header.Get("ETag")
	if newMatchETag == matchETag {
		t.Fatal("expected match score change to yield a new ETag")
	}

	if _, err := db.Table("players").WhereEq("id", player.ID).Update(client.Context(), db.Values{
		"name": "Atleta Atualizado",
	}); err != nil {
		t.Fatalf("update player name: %v", err)
	}
	pUpdated := client.WithHeader("If-None-Match", playerETag).Get(playerImgPath)
	assertPublicPNGImageResponse(t, pUpdated)
	newPlayerETag := pUpdated.Header.Get("ETag")
	if newPlayerETag == playerETag {
		t.Fatal("expected player name change to yield a new ETag")
	}

	// 5. Revoking links MUST immediately return 404 even when sending the latest valid If-None-Match.
	client.ActingAs(&owner).DeleteJSON("/partidas/" + itoa64(created.ID) + "/link-publico").AssertOK()
	client.ActingAs(&owner).DeleteJSON("/jogadores/" + itoa64(player.ID) + "/link-publico").AssertOK()

	revokedMatch := client.WithHeader("If-None-Match", newMatchETag).Get(matchImgPath).AssertNotFound()
	if strings.Contains(strings.ToLower(revokedMatch.Header.Get("Cache-Control")), "public") {
		t.Fatalf("revoked match 404 leaked public Cache-Control: %q", revokedMatch.Header.Get("Cache-Control"))
	}
	revokedPlayer := client.WithHeader("If-None-Match", newPlayerETag).Get(playerImgPath).AssertNotFound()
	if strings.Contains(strings.ToLower(revokedPlayer.Header.Get("Cache-Control")), "public") {
		t.Fatalf("revoked player 404 leaked public Cache-Control: %q", revokedPlayer.Header.Get("Cache-Control"))
	}
}

func TestPublicShareImagesSemaphoreReturns503WhenSaturatedAndRecovers(t *testing.T) {
	client := newConcurrentTestClient(t)
	owner := client.Create(factories.User)
	renderer := services.ShareImageRenderer(client.Context())
	capacity := renderer.Concurrency()

	tokens := make([]string, capacity+1)
	for i := range capacity + 1 {
		player := client.Create(factories.Player.For(owner, "user"), func(p *models.Player) {
			p.Name = "Atleta Semáforo " + strconv.Itoa(i+1)
			p.JerseyNumber = 10 + i
		})
		res := client.ActingAs(&owner).
			PostJSON("/jogadores/"+itoa64(player.ID)+"/link-publico", nil).
			AssertOK().
			JSON[struct {
			URL string `json:"url"`
		}]()
		tokens[i] = extractPublicTokenFromURL(t, res.URL, "/p/jogadores/")
	}

	entered := make(chan struct{}, capacity+2)
	release := make(chan struct{})
	released := false
	releaseOnce := func() {
		if !released {
			released = true
			close(release)
		}
	}
	defer releaseOnce()
	defer renderer.SetBeforeRenderHook(nil)

	renderer.SetBeforeRenderHook(func(context.Context) {
		entered <- struct{}{}
		<-release
	})

	var wg sync.WaitGroup
	results := make([]int, capacity)
	for i := range capacity {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			res := client.NewBrowser().Get("/p/jogadores/" + tokens[idx] + "/imagem.png")
			results[idx] = res.Status
		}(i)
	}

	for i := range capacity {
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for render slot %d/%d", i+1, capacity)
		}
	}

	// Overflow request while all slots are held must get 503 with Retry-After: 1 and no public cache.
	busyRes := client.NewBrowser().
		Get("/p/jogadores/"+tokens[capacity]+"/imagem.png").
		AssertStatus(http.StatusServiceUnavailable).
		AssertHeader("Retry-After", "1")
	if strings.Contains(strings.ToLower(busyRes.Header.Get("Cache-Control")), "public") {
		t.Fatalf("503 response must not send public Cache-Control, got %q", busyRes.Header.Get("Cache-Control"))
	}
	if len(busyRes.Header.Values("Set-Cookie")) > 0 {
		t.Fatal("503 image response must not emit Set-Cookie")
	}

	releaseOnce()
	wg.Wait()
	renderer.SetBeforeRenderHook(nil)

	for i, status := range results {
		if status != http.StatusOK {
			t.Fatalf("in-flight request[%d] status = %d, want 200", i, status)
		}
	}

	// After releasing the semaphore, the previously rejected request renders 200 PNG cleanly.
	assertPublicPNGImageResponse(t, client.Get("/p/jogadores/"+tokens[capacity]+"/imagem.png"))
}

func TestAppRouteURLFailClosedHTTPNoEvilHostLeak(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts []laraveltest.Option
	}{
		{
			name: "invalid_app_url",
			opts: []laraveltest.Option{
				laraveltest.Env(map[string]string{
					"APP_URL":   "://bad",
					"APP_DEBUG": "false",
				}),
			},
		},
		{
			name: "empty_app_url",
			opts: []laraveltest.Option{
				laraveltest.Env(map[string]string{
					"APP_DEBUG": "false",
				}),
				laraveltest.OptionFunc(func(_ testing.TB, opts *laravel.Options) {
					opts.Config.App.URL = ""
				}),
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := tests.New(t, tc.opts...)
			owner := client.Create(factories.User)
			player := client.Create(factories.Player.For(owner, "user"))

			created := client.ActingAs(&owner).
				PostJSON("/partidas", makeMatchPayload(t, client, owner, player, nil)).
				AssertCreated().
				JSON[struct {
				ID int64 `json:"id"`
			}]()

			mEnabled := client.ActingAs(&owner).
				PostJSON("/partidas/"+itoa64(created.ID)+"/link-publico", nil).
				AssertOK().
				JSON[struct {
				URL string `json:"url"`
			}]()
			matchToken := extractPublicTokenFromURL(t, mEnabled.URL, "/p/partidas/")

			pEnabled := client.ActingAs(&owner).
				PostJSON("/jogadores/"+itoa64(player.ID)+"/link-publico", nil).
				AssertOK().
				JSON[struct {
				URL string `json:"url"`
			}]()
			playerToken := extractPublicTokenFromURL(t, pEnabled.URL, "/p/jogadores/")

			for _, path := range []string{
				"/p/partidas/" + matchToken,
				"/p/jogadores/" + playerToken,
			} {
				res := client.WithHeader("Host", "evil.example").
					WithHeader("X-Forwarded-Host", "evil.example").
					Get(path).
					AssertStatus(http.StatusInternalServerError)
				if strings.Contains(strings.ToLower(res.Body), "evil.example") {
					t.Fatalf("500 error body on %s leaked evil.example", path)
				}
			}
		})
	}
}
