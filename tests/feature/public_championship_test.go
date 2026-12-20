package feature_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	domain "app/championships"
	"app/database/factories"
	"app/handlers/publicchampionships"
	"app/models"
	"app/services"
	svc "app/services/championships"
	"app/shareimage"
	"app/support"
	"app/tenancy"
	"app/tests"
)

type inertiaJSONPayload struct {
	Component string         `json:"component"`
	Props     map[string]any `json:"props"`
	URL       string         `json:"url"`
	Version   string         `json:"version"`
}

func extractInertiaPayloadFromHTML(t *testing.T, html string) inertiaJSONPayload {
	t.Helper()
	const marker = `<script data-page="app" type="application/json">`
	start := strings.Index(html, marker)
	if start < 0 {
		t.Fatalf("missing inertia script marker in HTML")
	}
	rest := html[start+len(marker):]
	end := strings.Index(rest, `</script>`)
	if end < 0 {
		t.Fatalf("missing closing script tag in HTML")
	}
	var payload inertiaJSONPayload
	if err := json.Unmarshal([]byte(rest[:end]), &payload); err != nil {
		t.Fatalf("unmarshal inertia HTML payload: %v", err)
	}
	return payload
}

func createPublicChampionshipFixture(
	t *testing.T,
	client *laraveltest.Client,
	owner models.User,
) (models.Championship, models.ChampionshipGame, []models.ChampionshipPlayer) {
	t.Helper()
	ctx := client.ActingAs(&owner).Context()
	engine := svc.New()

	rules := domain.DefaultRules()
	rules.GroupsCount = 1
	rules.QualifiersPerGroup = 2

	champ, err := engine.CreateChampionship(ctx, svc.CreateChampionshipInput{
		Name:  "Copa Pública",
		City:  "São Paulo",
		Venue: new("Ginásio Central"),
		Rules: &rules,
	})
	if err != nil {
		t.Fatalf("CreateChampionship: %v", err)
	}

	teamNames := []string{"Tigres", "Lobos", "Falcões", "Ursos"}
	teamColors := []string{"#0f766e", "#1d4ed8", "#b91c1c", "#7c3aed"}
	for i, name := range teamNames {
		pot := 2
		if i < 2 {
			pot = 1
		}
		short := strings.ToUpper(string([]rune(name)[:3]))
		team, err := engine.EnrollTeam(ctx, champ.ID, svc.EnrollTeamInput{
			Name:           name,
			ShortName:      &short,
			PrimaryColor:   teamColors[i],
			SecondaryColor: "#ffffff",
			SeedPot:        &pot,
		})
		if err != nil {
			t.Fatalf("EnrollTeam %s: %v", name, err)
		}
		if _, err := engine.AddPlayer(ctx, champ.ID, team.ID, svc.AddPlayerInput{
			Name:         "Atacante " + name,
			JerseyNumber: 10,
			Position:     domain.PlayerPositionForward,
		}); err != nil {
			t.Fatalf("AddPlayer %s: %v", name, err)
		}
	}

	champ, err = engine.DrawGroups(ctx, champ.ID, svc.DrawGroupsInput{})
	if err != nil {
		t.Fatalf("DrawGroups: %v", err)
	}

	game, err := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID)
	}).OrderBy("id").First(ctx)
	if err != nil {
		t.Fatalf("find first game: %v", err)
	}

	homePlayer, err := tenancy.Query[models.ChampionshipPlayer](ctx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("championship_team_id", *game.HomeTeamID)
	}).OrderBy("id").First(ctx)
	if err != nil {
		t.Fatalf("find home player: %v", err)
	}
	awayPlayer, err := tenancy.Query[models.ChampionshipPlayer](ctx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("championship_team_id", *game.AwayTeamID)
	}).OrderBy("id").First(ctx)
	if err != nil {
		t.Fatalf("find away player: %v", err)
	}

	return champ, game, []models.ChampionshipPlayer{homePlayer, awayPlayer}
}

var forbiddenPublicChampionshipKeys = map[string]bool{
	"user_id":                true,
	"email":                  true,
	"client_uuid":            true,
	"manual_tie_resolutions": true,
	"audit":                  true,
	"audit_logs":             true,
	"audit_log":              true,
	"logo_path":              true,
	"rules":                  true,
	"public_token":           true,
	"public_token_hash":      true,
	"public_token_enc":       true,
	"public_enabled_at":      true,
}

func makeSolidPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	// Paletted 1-color PNG compresses to a few kilobytes even at 4097x1 or 1x4097.
	img := image.NewPaletted(image.Rect(0, 0, width, height), color.Palette{
		color.RGBA{R: 0x16, G: 0x65, B: 0x34, A: 0xff},
	})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode(%dx%d): %v", width, height, err)
	}
	return buf.Bytes()
}

func TestPublicChampionshipGuestViewPrivacyHeadersAndNoPrivateData(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_URL": "https://hockey.example.test",
	}))
	owner := client.Create(factories.User, func(u *models.User) {
		u.PrimaryColor = "#0f766e"
		u.SecondaryColor = "#eab308"
	})
	ownerCtx := client.ActingAs(&owner).Context()
	engine := svc.New()

	champ, game, players := createPublicChampionshipFixture(t, client, owner)
	token, err := engine.EnablePublicLink(ownerCtx, champ.ID)
	if err != nil {
		t.Fatalf("EnablePublicLink: %v", err)
	}

	if _, err := engine.StartGame(ownerCtx, champ.ID, game.ID, nil); err != nil {
		t.Fatalf("StartGame: %v", err)
	}
	goalUUID := "11111111-2222-4333-8444-555555555555"
	goalRes, err := engine.RecordGoalWithResult(ownerCtx, champ.ID, game.ID, svc.GoalInput{
		Side:           domain.TeamSideHome,
		ScorerID:       players[0].ID,
		Period:         1,
		ElapsedSeconds: 42,
		ClientUUID:     &goalUUID,
	})
	if err != nil {
		t.Fatalf("RecordGoal: %v", err)
	}

	// Guest views public championship overview with privacy headers, OG tags (host-injection safe), and clean props.
	wantShowURL := "https://hockey.example.test/p/campeonatos/" + token
	wantShowImg := wantShowURL + "/imagem.png"

	showRes := client.WithHeader("Host", "evil.attacker.test").
		WithHeader("X-Forwarded-Host", "evil.attacker.test").
		Get("/p/campeonatos/"+token).
		AssertOK().
		AssertHeader("X-Robots-Tag", "noindex, nofollow").
		AssertHeader("Referrer-Policy", "no-referrer").
		AssertMeta("og:url", wantShowURL).
		AssertMeta("og:image", wantShowImg).
		AssertMeta("twitter:image", wantShowImg).
		AssertMeta("twitter:card", "summary_large_image").
		AssertDontSeeHTML("evil.attacker.test").
		AssertDontSeeHTML(owner.Email).
		AssertInertia("public/championships/Show").
		AssertPropMissing("championship.id").
		AssertProp("team", nil).
		AssertProp("auth.user", nil)

	champProp := showRes.Prop[map[string]any]("championship")
	if champProp["status_label"] == "" {
		t.Fatalf("expected championship.status_label, got %+v", champProp)
	}
	teamsProp := showRes.Prop[[]any]("teams")
	if len(teamsProp) != 4 {
		t.Fatalf("teams len = %d, want 4", len(teamsProp))
	}
	gamesProp := showRes.Prop[[]any]("games")
	standingsProp := showRes.Prop[map[string]any]("standings")
	statsProp := showRes.Prop[map[string]any]("stats")

	assertPropsContainNoPrivateKeys(t, map[string]any{
		"championship": champProp,
		"teams":        teamsProp,
		"games":        gamesProp,
		"standings":    standingsProp,
		"stats":        statsProp,
	}, forbiddenPublicChampionshipKeys)

	// Standings and stats parity against engine.Summary.
	summary, err := engine.Summary(ownerCtx, champ.ID)
	if err != nil {
		t.Fatalf("engine.Summary: %v", err)
	}
	for code, group := range summary.StandingsByGroup {
		gMap := standingsProp[code].(map[string]any)
		rows := gMap["rows"].([]any)
		if len(rows) != len(group.Rows) {
			t.Fatalf("group %s rows len = %d, want %d", code, len(rows), len(group.Rows))
		}
		for i, wantRow := range group.Rows {
			gotRow := rows[i].(map[string]any)
			if int(gotRow["position"].(float64)) != wantRow.Position || int(gotRow["points"].(float64)) != wantRow.Points {
				t.Fatalf("group %s row %d mismatch: got=%+v want pos=%d pts=%d", code, i, gotRow, wantRow.Position, wantRow.Points)
			}
		}
	}
	if int(statsProp["total_games"].(float64)) != summary.TotalGames ||
		int(statsProp["finished_games"].(float64)) != summary.FinishedGames ||
		int(statsProp["total_goals"].(float64)) != summary.TotalGoals {
		t.Fatalf("stats mismatch: got=%+v want games=%d/%d goals=%d", statsProp, summary.FinishedGames, summary.TotalGames, summary.TotalGoals)
	}

	// Partial reload polling ("only") used by usePublicAutoRefresh on public/championships/Show.
	showPayload := extractInertiaPayloadFromHTML(t, showRes.Body)
	partialShow := client.WithHeader("X-Inertia", "true").
		WithHeader("X-Inertia-Version", showPayload.Version).
		WithHeader("X-Inertia-Partial-Component", "public/championships/Show").
		WithHeader("X-Inertia-Partial-Data", "championship,games,standings,stats").
		Get("/p/campeonatos/" + token).
		AssertOK().
		JSON[inertiaJSONPayload]()
	for _, wantKey := range []string{"championship", "games", "standings", "stats"} {
		if _, ok := partialShow.Props[wantKey]; !ok {
			t.Fatalf("partial reload missing key %q: %+v", wantKey, partialShow.Props)
		}
	}
	if _, leakedTeams := partialShow.Props["teams"]; leakedTeams {
		t.Fatalf("partial reload should not include unrequested 'teams' prop")
	}

	// Guest views public live game page.
	wantGameURL := fmt.Sprintf("https://hockey.example.test/p/campeonatos/%s/jogos/%d", token, game.ID)
	wantGameImg := wantGameURL + "/imagem.png"

	liveRes := client.WithHeader("Host", "evil.attacker.test").
		WithHeader("X-Forwarded-Host", "evil.attacker.test").
		Get(fmt.Sprintf("/p/campeonatos/%s/jogos/%d", token, game.ID)).
		AssertOK().
		AssertHeader("X-Robots-Tag", "noindex, nofollow").
		AssertHeader("Referrer-Policy", "no-referrer").
		AssertMeta("og:url", wantGameURL).
		AssertMeta("og:image", wantGameImg).
		AssertMeta("twitter:image", wantGameImg).
		AssertDontSeeHTML("evil.attacker.test").
		AssertDontSeeHTML(owner.Email).
		AssertInertia("public/championships/Game").
		AssertProp("game.home_regular_score", 1).
		AssertProp("events.0.id", int(goalRes.Event.ID)).
		AssertProp("events.0.primary_player_name", players[0].Name).
		AssertProp("poll_interval_ms", 5000)

	assertPropsContainNoPrivateKeys(t, map[string]any{
		"championship": liveRes.Prop[map[string]any]("championship"),
		"game":         liveRes.Prop[map[string]any]("game"),
		"events":       liveRes.Prop[[]any]("events"),
	}, forbiddenPublicChampionshipKeys)

	// Partial reload polling ("only") used by usePublicAutoRefresh on public/championships/Game.
	gamePayload := extractInertiaPayloadFromHTML(t, liveRes.Body)
	partialGame := client.WithHeader("X-Inertia", "true").
		WithHeader("X-Inertia-Version", gamePayload.Version).
		WithHeader("X-Inertia-Partial-Component", "public/championships/Game").
		WithHeader("X-Inertia-Partial-Data", "game,events").
		Get(fmt.Sprintf("/p/campeonatos/%s/jogos/%d", token, game.ID)).
		AssertOK().
		JSON[inertiaJSONPayload]()
	if _, ok := partialGame.Props["game"]; !ok {
		t.Fatal("partial game reload missing 'game'")
	}
	if _, ok := partialGame.Props["events"]; !ok {
		t.Fatal("partial game reload missing 'events'")
	}
	if _, leaked := partialGame.Props["championship"]; leaked {
		t.Fatal("partial game reload should omit unrequested 'championship'")
	}

	// After finishing game, poll_interval_ms becomes nil.
	if _, err := engine.FinishGame(ownerCtx, champ.ID, game.ID, nil); err != nil {
		t.Fatalf("FinishGame: %v", err)
	}
	client.Get(fmt.Sprintf("/p/campeonatos/%s/jogos/%d", token, game.ID)).
		AssertOK().
		AssertInertia("public/championships/Game").
		AssertProp("poll_interval_ms", nil)
}

func TestPublicChampionshipTokenResolutionIsolationAndLifecycle(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	otherOwner := client.Create(factories.User)
	ownerCtx := client.ActingAs(&owner).Context()
	otherCtx := client.ActingAs(&otherOwner).Context()
	engine := svc.New()

	champ, game, _ := createPublicChampionshipFixture(t, client, owner)
	otherChamp, otherGame, _ := createPublicChampionshipFixture(t, client, owner)
	foreignChamp, foreignGame, _ := createPublicChampionshipFixture(t, client, otherOwner)

	// Enable via JSON and verify Show page reflects public_link.
	enabledJSON := client.ActingAs(&owner).
		PostJSON(fmt.Sprintf("/campeonatos/%d/link-publico", champ.ID), nil).
		AssertOK().
		JSON[struct {
		Enabled bool   `json:"enabled"`
		URL     string `json:"url"`
	}]()
	if !enabledJSON.Enabled {
		t.Fatal("expected enabled=true")
	}
	token := extractPublicTokenFromURL(t, enabledJSON.URL, "/p/campeonatos/")

	// Owner's championships/Show page exposes enabled=true and matching URL.
	client.ActingAs(&owner).
		Get(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		AssertOK().
		AssertInertia("championships/Show").
		AssertProp("public_link.enabled", true).
		AssertProp("public_link.url", enabledJSON.URL)

	if _, err := engine.EnablePublicLink(ownerCtx, otherChamp.ID); err != nil {
		t.Fatalf("enable otherChamp: %v", err)
	}
	foreignToken, err := engine.EnablePublicLink(otherCtx, foreignChamp.ID)
	if err != nil {
		t.Fatalf("enable foreignChamp: %v", err)
	}

	// Uniform 404 for nonexistent/short/bad tokens, cross-championship game, cross-tenant game, non-numeric game.
	assertUniformPublicNotFound(t, client, "/p/campeonatos/", "", []string{
		"short",
		strings.Repeat("!", 40),
		strings.Repeat("a", 40),
	})
	client.Get(fmt.Sprintf("/p/campeonatos/%s/jogos/%d", token, otherGame.ID)).AssertNotFound()
	client.Get(fmt.Sprintf("/p/campeonatos/%s/jogos/%d", token, foreignGame.ID)).AssertNotFound()
	client.Get(fmt.Sprintf("/p/campeonatos/%s/jogos/abc", token)).AssertNotFound()
	client.Get("/p/campeonatos/" + foreignToken).AssertOK()

	// Cross-type token (player) returns 404 on championship public routes.
	player := client.Create(factories.Player.For(owner, "user"))
	playerTok, err := tenancy.EnablePlayerPublicLink(ownerCtx, player.ID)
	if err != nil {
		t.Fatalf("EnablePlayerPublicLink: %v", err)
	}
	client.Get("/p/campeonatos/" + playerTok).AssertNotFound()
	client.Get(fmt.Sprintf("/p/campeonatos/%s/jogos/%d", playerTok, game.ID)).AssertNotFound()

	// Disable via Inertia redirect -> public link stops resolving and Show shows enabled=false.
	client.ActingAs(&owner).
		From(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		Delete(fmt.Sprintf("/campeonatos/%d/link-publico", champ.ID)).
		AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID))

	client.Get("/p/campeonatos/" + token).AssertNotFound()
	client.Get(fmt.Sprintf("/p/campeonatos/%s/jogos/%d", token, game.ID)).AssertNotFound()

	client.ActingAs(&owner).
		Get(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		AssertOK().
		AssertInertia("championships/Show").
		AssertProp("public_link.enabled", false).
		AssertProp("public_link.url", nil)

	// Re-enabling after disable rotates to a fresh token (never resurrects old revoked token).
	reenabledJSON := client.ActingAs(&owner).
		PostJSON(fmt.Sprintf("/campeonatos/%d/link-publico", champ.ID), nil).
		AssertOK().
		JSON[struct {
		Enabled bool   `json:"enabled"`
		URL     string `json:"url"`
	}]()
	token2 := extractPublicTokenFromURL(t, reenabledJSON.URL, "/p/campeonatos/")
	if token2 == token {
		t.Fatal("expected fresh token on re-enable after disable")
	}
	client.Get("/p/campeonatos/" + token).AssertNotFound()
	client.Get("/p/campeonatos/" + token2).AssertOK()

	// Regenerate rotates token and invalidates previous token immediately.
	regenJSON := client.ActingAs(&owner).
		PostJSON(fmt.Sprintf("/campeonatos/%d/link-publico/regenerar", champ.ID), nil).
		AssertOK().
		JSON[struct {
		Enabled bool   `json:"enabled"`
		URL     string `json:"url"`
	}]()
	token3 := extractPublicTokenFromURL(t, regenJSON.URL, "/p/campeonatos/")
	if token3 == token2 {
		t.Fatal("expected regenerate to produce new token")
	}
	client.Get("/p/campeonatos/" + token2).AssertNotFound()
	client.Get("/p/campeonatos/" + token3).AssertOK()
}

func TestPublicChampionshipReadOnlyAuthAndAuditLogs(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	otherUser := client.Create(factories.User)
	ownerCtx := client.ActingAs(&owner).Context()

	champ, game, _ := createPublicChampionshipFixture(t, client, owner)

	// Guest cannot mutate public links -> redirect to login.
	client.Post(fmt.Sprintf("/campeonatos/%d/link-publico", champ.ID), nil).AssertRedirect("/login")
	client.Post(fmt.Sprintf("/campeonatos/%d/link-publico/regenerar", champ.ID), nil).AssertRedirect("/login")
	client.Delete(fmt.Sprintf("/campeonatos/%d/link-publico", champ.ID)).AssertRedirect("/login")

	// Other user gets 404 cross-tenant.
	client.ActingAs(&otherUser).Post(fmt.Sprintf("/campeonatos/%d/link-publico", champ.ID), nil).AssertNotFound()
	client.ActingAs(&otherUser).Post(fmt.Sprintf("/campeonatos/%d/link-publico/regenerar", champ.ID), nil).AssertNotFound()
	client.ActingAs(&otherUser).Delete(fmt.Sprintf("/campeonatos/%d/link-publico", champ.ID)).AssertNotFound()

	// Owner: store (idempotent x2) + regenerate + destroy -> >= 4 audit logs, never leaking plaintext token.
	firstRes := client.ActingAs(&owner).PostJSON(fmt.Sprintf("/campeonatos/%d/link-publico", champ.ID), nil).AssertOK().JSON[struct {
		URL string `json:"url"`
	}]()
	firstToken := extractPublicTokenFromURL(t, firstRes.URL, "/p/campeonatos/")

	// Public routes reject mutating HTTP methods (POST/DELETE -> 405).
	client.Post("/p/campeonatos/"+firstToken, nil).AssertStatus(http.StatusMethodNotAllowed)
	client.Delete("/p/campeonatos/" + firstToken).AssertStatus(http.StatusMethodNotAllowed)
	client.Post(fmt.Sprintf("/p/campeonatos/%s/jogos/%d", firstToken, game.ID), nil).AssertStatus(http.StatusMethodNotAllowed)
	client.Post("/p/campeonatos/"+firstToken+"/imagem.png", nil).AssertStatus(http.StatusMethodNotAllowed)
	client.Delete(fmt.Sprintf("/p/campeonatos/%s/jogos/%d/imagem.png", firstToken, game.ID)).AssertStatus(http.StatusMethodNotAllowed)

	secondRes := client.ActingAs(&owner).PostJSON(fmt.Sprintf("/campeonatos/%d/link-publico", champ.ID), nil).AssertOK().JSON[struct {
		URL string `json:"url"`
	}]()
	if secondRes.URL != firstRes.URL {
		t.Fatalf("second store rotated active token: %q != %q", secondRes.URL, firstRes.URL)
	}

	champPath := fmt.Sprintf("/campeonatos/%d", champ.ID)
	client.ActingAs(&owner).From(champPath).Post(fmt.Sprintf("/campeonatos/%d/link-publico/regenerar", champ.ID), nil).AssertRedirect(champPath)
	client.ActingAs(&owner).From(champPath).Delete(fmt.Sprintf("/campeonatos/%d/link-publico", champ.ID)).AssertRedirect(champPath)

	logs, err := tenancy.Query[models.ChampionshipAuditLog](ownerCtx, func(q *tenancy.Filter[models.ChampionshipAuditLog]) *tenancy.Filter[models.ChampionshipAuditLog] {
		return q.WhereEq("championship_id", champ.ID).WhereIn("action", []string{
			"public_link_enabled",
			"public_link_regenerated",
			"public_link_disabled",
		})
	}).OrderBy("id").Get(ownerCtx)
	if err != nil {
		t.Fatalf("query audit logs: %v", err)
	}
	if len(logs) < 4 {
		t.Fatalf("expected >= 4 public link audit logs, got %d", len(logs))
	}
	for _, l := range logs {
		if l.AfterSnapshot != nil {
			for k, v := range l.AfterSnapshot.V {
				if strings.Contains(k, "token") || strings.Contains(fmt.Sprint(v), firstToken) {
					t.Fatalf("audit log leaked token: %+v", l.AfterSnapshot.V)
				}
			}
		}
	}
}

func TestPublicChampionshipRateLimited120PerMinutePerIP(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	ownerCtx := client.ActingAs(&owner).Context()

	champ, game, _ := createPublicChampionshipFixture(t, client, owner)
	token, err := svc.New().EnablePublicLink(ownerCtx, champ.ID)
	if err != nil {
		t.Fatalf("EnablePublicLink: %v", err)
	}

	const ipA = "198.51.100.41"
	const ipB = "198.51.100.42"

	client.Freeze()
	for i := range 120 {
		res := client.WithIP(ipA).Get("/p/campeonatos/" + token)
		if res.Status != http.StatusOK {
			t.Fatalf("request %d returned %d, want 200", i+1, res.Status)
		}
	}

	// 121st request on page, game page, and Bare image routes from same IP must return 429.
	client.WithIP(ipA).Get("/p/campeonatos/" + token).AssertTooManyRequests()
	client.WithIP(ipA).Get(fmt.Sprintf("/p/campeonatos/%s/jogos/%d", token, game.ID)).AssertTooManyRequests()
	client.WithIP(ipA).Get("/p/campeonatos/" + token + "/imagem.png").AssertTooManyRequests()
	client.WithIP(ipA).Get(fmt.Sprintf("/p/campeonatos/%s/jogos/%d/imagem.png", token, game.ID)).AssertTooManyRequests()

	// Different IP continues to succeed.
	client.WithIP(ipB).Get("/p/campeonatos/" + token + "/imagem.png").AssertOK()
}

func TestPublicChampionshipShareImagesBareETag304LRURevocationAnd503(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"SESSION_DRIVER": "database",
	}))
	owner := client.Create(factories.User, func(u *models.User) {
		u.PrimaryColor = "#0f766e"
		u.SecondaryColor = "#eab308"
	})
	ownerCtx := client.ActingAs(&owner).Context()
	engine := svc.New()

	champ, game, players := createPublicChampionshipFixture(t, client, owner)
	token, err := engine.EnablePublicLink(ownerCtx, champ.ID)
	if err != nil {
		t.Fatalf("EnablePublicLink: %v", err)
	}
	if _, err := engine.StartGame(ownerCtx, champ.ID, game.ID, nil); err != nil {
		t.Fatalf("StartGame: %v", err)
	}
	if _, err := engine.RecordGoalWithResult(ownerCtx, champ.ID, game.ID, svc.GoalInput{
		Side:           domain.TeamSideHome,
		ScorerID:       players[0].ID,
		Period:         1,
		ElapsedSeconds: 60,
	}); err != nil {
		t.Fatalf("RecordGoal: %v", err)
	}

	champImgPath := "/p/campeonatos/" + token + "/imagem.png"
	gameImgPath := fmt.Sprintf("/p/campeonatos/%s/jogos/%d/imagem.png", token, game.ID)

	countSessions := func() int {
		t.Helper()
		n, err := db.Table("sessions").Count(client.Context())
		if err != nil {
			t.Fatalf("count sessions: %v", err)
		}
		return n
	}

	renderer := services.ShareImageRenderer(client.Context())
	sessionsBefore := countSessions()

	// 1. Verify championship image: 200 PNG, Bare (0 Set-Cookie, 0 new sessions), exact pixels, HEAD, ETag/304, LRU hit.
	rendersBefore := renderer.RenderCount()
	champRes := client.Get(champImgPath)
	assertPublicPNGImageResponse(t, champRes)
	if len(champRes.Header.Values("Set-Cookie")) != 0 {
		t.Fatalf("expected 0 Set-Cookie on Bare championship image, got %v", champRes.Header.Values("Set-Cookie"))
	}
	if renderer.RenderCount() != rendersBefore+1 {
		t.Fatalf("expected RenderCount +1 on miss, got %d vs %d", renderer.RenderCount(), rendersBefore+1)
	}

	resolvedChamp, err := tenancy.ResolvePublicChampionship(client.Context(), token)
	if err != nil {
		t.Fatalf("ResolvePublicChampionship: %v", err)
	}
	champDTO, err := publicchampionships.BuildImageData(client.Context(), resolvedChamp)
	if err != nil {
		t.Fatalf("BuildImageData: %v", err)
	}
	decodeAndAssertPixel(t, []byte(champRes.Body), 10, 300, shareimage.ParseHexColor(champDTO.PrimaryColor, shareimage.DefaultPrimaryHex), "champ left stripe")
	decodeAndAssertPixel(t, []byte(champRes.Body), 1190, 300, shareimage.ParseHexColor(champDTO.SecondaryColor, shareimage.DefaultSecondaryHex), "champ right stripe")
	decodeAndAssertPixel(t, []byte(champRes.Body), 210, 100, shareimage.ColorCardBg, "champ card bg")

	champETag := champRes.Header.Get("ETag")
	if champETag != shareimage.ChampionshipETag(champDTO) {
		t.Fatalf("champ ETag = %q, want %q", champETag, shareimage.ChampionshipETag(champDTO))
	}

	// Second GET hits LRU cache (no extra render).
	champRes2 := client.Get(champImgPath)
	assertPublicPNGImageResponse(t, champRes2)
	if renderer.RenderCount() != rendersBefore+1 {
		t.Fatalf("expected LRU hit on 2nd championship image GET, RenderCount=%d", renderer.RenderCount())
	}

	// HEAD returns empty body with matching Content-Length and ETag, 0 Set-Cookie.
	headChamp := client.Head(champImgPath).AssertOK()
	if headChamp.Body != "" || len(headChamp.Header.Values("Set-Cookie")) != 0 {
		t.Fatalf("unexpected HEAD championship image response: bodyLen=%d cookies=%v", len(headChamp.Body), headChamp.Header.Values("Set-Cookie"))
	}

	// If-None-Match -> 304 Not Modified without incrementing RenderCount and 0 Set-Cookie.
	res304 := client.WithHeader("If-None-Match", champETag).Get(champImgPath).AssertStatus(http.StatusNotModified)
	if res304.Body != "" || len(res304.Header.Values("Set-Cookie")) != 0 || renderer.RenderCount() != rendersBefore+1 {
		t.Fatalf("unexpected 304 championship response")
	}

	// 2. Verify championship game image: 200 PNG, Bare, exact team stripe pixels, ETag/304, LRU hit.
	rendersBeforeGame := renderer.RenderCount()
	gameRes := client.Get(gameImgPath)
	assertPublicPNGImageResponse(t, gameRes)
	if len(gameRes.Header.Values("Set-Cookie")) != 0 {
		t.Fatalf("expected 0 Set-Cookie on Bare game image, got %v", gameRes.Header.Values("Set-Cookie"))
	}
	if renderer.RenderCount() != rendersBeforeGame+1 {
		t.Fatalf("expected RenderCount +1 on game image miss, got %d", renderer.RenderCount())
	}

	resolvedGame, err := tenancy.ResolvePublicChampionshipGame(client.Context(), token, game.ID)
	if err != nil {
		t.Fatalf("ResolvePublicChampionshipGame: %v", err)
	}
	loc := support.LoadDisplayLocation("America/Sao_Paulo")
	gameDTO := publicchampionships.BuildGameImageData(resolvedGame, loc)
	if len(gameDTO.Scorers) != 1 || gameDTO.Scorers[0] != players[0].Name {
		t.Fatalf("BuildGameImageData scorers = %v, want [%s]", gameDTO.Scorers, players[0].Name)
	}
	decodeAndAssertPixel(t, []byte(gameRes.Body), 10, 300, shareimage.ParseHexColor(gameDTO.HomeColor, shareimage.DefaultPrimaryHex), "game home stripe")
	decodeAndAssertPixel(t, []byte(gameRes.Body), 1190, 300, shareimage.ParseHexColor(gameDTO.AwayColor, shareimage.DefaultSecondaryHex), "game away stripe")

	gameETag := gameRes.Header.Get("ETag")
	client.WithHeader("If-None-Match", gameETag).Get(gameImgPath).AssertStatus(http.StatusNotModified)
	if renderer.RenderCount() != rendersBeforeGame+1 {
		t.Fatalf("expected no re-render on game 304")
	}

	// Invalid/non-numeric/foreign game on image route returns 404 with 0 Set-Cookie and no public cache.
	for _, badPath := range []string{
		"/p/campeonatos/short/imagem.png",
		"/p/campeonatos/" + strings.Repeat("Z", 40) + "/imagem.png",
		fmt.Sprintf("/p/campeonatos/%s/jogos/999999/imagem.png", token),
		fmt.Sprintf("/p/campeonatos/%s/jogos/abc/imagem.png", token),
	} {
		r404 := client.Get(badPath).AssertNotFound()
		if len(r404.Header.Values("Set-Cookie")) != 0 {
			t.Fatalf("404 on %s emitted Set-Cookie: %v", badPath, r404.Header.Values("Set-Cookie"))
		}
		if strings.Contains(r404.Header.Get("Cache-Control"), "public") {
			t.Fatalf("404 on %s leaked public Cache-Control", badPath)
		}
	}

	// 3. Semaphore saturation -> 503 + Retry-After: 1 + no-store + 0 Set-Cookie, and recovery after release.
	// Use a fresh uncached DTO by recording a second goal so LRU does not short-circuit.
	if _, err := engine.RecordGoalWithResult(ownerCtx, champ.ID, game.ID, svc.GoalInput{
		Side:           domain.TeamSideAway,
		ScorerID:       players[1].ID,
		Period:         1,
		ElapsedSeconds: 90,
	}); err != nil {
		t.Fatalf("RecordGoal 2: %v", err)
	}

	slots := renderer.Concurrency()
	entered := make(chan struct{}, slots+2)
	release := make(chan struct{})
	renderer.SetBeforeRenderHook(func(context.Context) {
		entered <- struct{}{}
		<-release
	})

	var wg sync.WaitGroup
	for i := range slots {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, _, _ = renderer.RenderChampionship(context.Background(), shareimage.ChampionshipData{
				Name:       fmt.Sprintf("Blocker-%d", idx),
				TeamsCount: idx + 1,
			})
		}(i)
	}
	for range slots {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			close(release)
			t.Fatal("timed out filling renderer semaphore")
		}
	}

	res503 := client.Get(gameImgPath).AssertStatus(http.StatusServiceUnavailable)
	if res503.Header.Get("Retry-After") != "1" {
		t.Fatalf("503 Retry-After = %q, want 1", res503.Header.Get("Retry-After"))
	}
	if strings.Contains(res503.Header.Get("Cache-Control"), "public") {
		t.Fatalf("503 leaked public Cache-Control: %q", res503.Header.Get("Cache-Control"))
	}
	if len(res503.Header.Values("Set-Cookie")) != 0 {
		t.Fatalf("503 emitted Set-Cookie: %v", res503.Header.Values("Set-Cookie"))
	}

	renderer.SetBeforeRenderHook(nil)
	close(release)
	wg.Wait()

	// Recovers to 200 after semaphore clears.
	assertPublicPNGImageResponse(t, client.Get(gameImgPath))

	// Zero session rows created by all Bare image requests.
	if got := countSessions(); got != sessionsBefore {
		t.Fatalf("Bare championship image routes created %d session rows", got-sessionsBefore)
	}

	// 4. Revoking link immediately returns 404 even with previously valid If-None-Match!
	if err := engine.DisablePublicLink(ownerCtx, champ.ID); err != nil {
		t.Fatalf("DisablePublicLink: %v", err)
	}
	client.WithHeader("If-None-Match", champETag).Get(champImgPath).AssertNotFound()
	client.WithHeader("If-None-Match", gameETag).Get(gameImgPath).AssertNotFound()
}

func TestChampionshipLiveGamePageAndActions(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	intruder := client.Create(factories.User)
	ownerCtx := client.ActingAs(&owner).Context()

	champ, game, players := createPublicChampionshipFixture(t, client, owner)
	otherChamp, otherGame, _ := createPublicChampionshipFixture(t, client, owner)

	// Cross-tenant and same-tenant cross-championship access -> 404.
	client.ActingAs(&intruder).Get(fmt.Sprintf("/campeonatos/%d/jogos/%d", champ.ID, game.ID)).AssertNotFound()
	client.ActingAs(&owner).Get(fmt.Sprintf("/campeonatos/%d/jogos/%d", champ.ID, otherGame.ID)).AssertNotFound()
	client.ActingAs(&owner).Get(fmt.Sprintf("/campeonatos/%d/jogos/%d", otherChamp.ID, game.ID)).AssertNotFound()
	client.Get(fmt.Sprintf("/campeonatos/%d/jogos/%d", champ.ID, game.ID)).AssertRedirect("/login")

	// Owner views championships/GameLive and verifies all props expected by GameLive.vue.
	livePath := fmt.Sprintf("/campeonatos/%d/jogos/%d", champ.ID, game.ID)
	res := client.ActingAs(&owner).Get(livePath).
		AssertOK().
		AssertInertia("championships/GameLive").
		AssertProp("game.id", int(game.ID)).
		AssertProp("game.status", "scheduled").
		AssertProp("clock_settings.minutes", champ.Rules.V.PeriodMinutes).
		AssertProp("clock_settings.periods", champ.Rules.V.PeriodsCount).
		AssertProp("sounds.start.file", "/sons/apito-inicio.wav")

	rosters := res.Prop[map[string]any]("rosters")
	if len(rosters["home"].([]any)) != 1 || len(rosters["away"].([]any)) != 1 {
		t.Fatalf("expected 1 player per roster, got %+v", rosters)
	}

	// Start game, record goal with client_uuid twice (201 then 200 duplicate=true), verify on GameLive.
	client.ActingAs(&owner).From(livePath).
		Post(livePath+"/iniciar", nil).AssertRedirect(livePath)

	goalUUID := "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	goalPayload := map[string]any{
		"side":              "home",
		"scorer_id":         players[0].ID,
		"period":            1,
		"is_overtime":       false,
		"elapsed_seconds":   35,
		"remaining_seconds": 565,
		"client_uuid":       goalUUID,
	}
	firstGoal := client.ActingAs(&owner).PostJSON(livePath+"/gols", goalPayload).AssertCreated().JSON[struct {
		EventID          int64 `json:"event_id"`
		HomeRegularScore int   `json:"home_regular_score"`
		Duplicate        bool  `json:"duplicate"`
	}]()
	if firstGoal.Duplicate || firstGoal.HomeRegularScore != 1 {
		t.Fatalf("unexpected first goal response: %+v", firstGoal)
	}
	dupGoal := client.ActingAs(&owner).PostJSON(livePath+"/gols", goalPayload).AssertOK().JSON[struct {
		EventID          int64 `json:"event_id"`
		HomeRegularScore int   `json:"home_regular_score"`
		Duplicate        bool  `json:"duplicate"`
	}]()
	if !dupGoal.Duplicate || dupGoal.EventID != firstGoal.EventID || dupGoal.HomeRegularScore != 1 {
		t.Fatalf("unexpected duplicate goal response: %+v", dupGoal)
	}

	// Reload GameLive: sees status=live, score 1x0, 1 event with scorer name & event ID.
	liveAfterGoal := client.ActingAs(&owner).Get(livePath).
		AssertOK().
		AssertInertia("championships/GameLive").
		AssertProp("game.status", "live").
		AssertProp("game.home_regular_score", 1).
		AssertProp("events.0.id", int(firstGoal.EventID)).
		AssertProp("events.0.primary_player_name", players[0].Name)
	if len(liveAfterGoal.Prop[[]any]("events")) != 1 {
		t.Fatalf("expected 1 event on GameLive, got %d", len(liveAfterGoal.Prop[[]any]("events")))
	}

	// Remove event by client_uuid (idempotent).
	remove1 := client.ActingAs(&owner).DeleteJSON(livePath+"/eventos/"+goalUUID, map[string]any{
		"motivo": "Correção de súmula",
	}).AssertOK().JSON[struct {
		HomeRegularScore int  `json:"home_regular_score"`
		Duplicate        bool `json:"duplicate"`
	}]()
	if remove1.Duplicate || remove1.HomeRegularScore != 0 {
		t.Fatalf("unexpected first remove: %+v", remove1)
	}
	remove2 := client.ActingAs(&owner).DeleteJSON(livePath+"/eventos/"+goalUUID, map[string]any{
		"motivo": "Correção de súmula",
	}).AssertOK().JSON[struct {
		HomeRegularScore int  `json:"home_regular_score"`
		Duplicate        bool `json:"duplicate"`
	}]()
	if !remove2.Duplicate || remove2.HomeRegularScore != 0 {
		t.Fatalf("unexpected second remove: %+v", remove2)
	}

	// Re-record goal, finish (idempotent), reopen, and verify live status.
	client.ActingAs(&owner).PostJSON(livePath+"/gols", map[string]any{
		"side":      "home",
		"scorer_id": players[0].ID,
		"period":    1,
	}).AssertCreated()
	fin1 := client.ActingAs(&owner).PostJSON(livePath+"/finalizar", map[string]any{}).AssertOK().JSON[struct {
		Status    string `json:"status"`
		Duplicate bool   `json:"duplicate"`
	}]()
	if fin1.Status != "finished" || fin1.Duplicate {
		t.Fatalf("unexpected first finish: %+v", fin1)
	}
	fin2 := client.ActingAs(&owner).PostJSON(livePath+"/finalizar", map[string]any{}).AssertOK().JSON[struct {
		Status    string `json:"status"`
		Duplicate bool   `json:"duplicate"`
	}]()
	if fin2.Status != "finished" || !fin2.Duplicate {
		t.Fatalf("unexpected duplicate finish: %+v", fin2)
	}

	client.ActingAs(&owner).From(livePath).PostJSON(livePath+"/reabrir", map[string]any{
		"motivo": "Ajuste de cronômetro",
	}).AssertRedirect(livePath)

	reloadedGame, err := tenancy.FindByID[models.ChampionshipGame](ownerCtx, game.ID)
	if err != nil || reloadedGame.Status != domain.GameStatusLive {
		t.Fatalf("expected game live after reopen, got status=%q err=%v", reloadedGame.Status, err)
	}
}

func TestChampionshipTeamLogoRejectsDimensionsAbove4096(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)

	champ := httpMustStoreChampionship(t, client, &owner, map[string]any{
		"name": "Copa Dimensões",
		"city": "Curitiba",
	})
	team := httpMustEnrollTeam(t, client, &owner, champ.ID, "Escudo OK", "OK", nil, nil)

	tooWidePNG := makeSolidPNG(t, 4097, 1)
	tooTallPNG := makeSolidPNG(t, 1, 4097)
	boundaryOKPNG := makeSolidPNG(t, 4096, 1)

	storePath := fmt.Sprintf("/campeonatos/%d/equipes", champ.ID)
	updatePath := fmt.Sprintf("/campeonatos/%d/equipes/%d", champ.ID, team.ID)

	// POST /equipes rejects 4097x1 and 1x4097 with 422 on "logo".
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"too-wide.png", tooWidePNG},
		{"too-tall.png", tooTallPNG},
	} {
		ct, body := buildRawMultipart(t, []rawMultipartPart{
			{name: "name", value: "Time Gigante"},
			{name: "logo", filename: tc.name, mimeType: "image/png", content: tc.data},
		})
		req := httptest.NewRequest(http.MethodPost, storePath, bytes.NewReader(body))
		req.Header.Set("Content-Type", ct)
		req.Header.Set("Accept", "application/json")
		res := client.ActingAs(&owner).Do(req)
		res.AssertStatus(http.StatusUnprocessableEntity)
		parsed := res.JSON[struct {
			Errors map[string][]string `json:"errors"`
		}]()
		if len(parsed.Errors["logo"]) == 0 || !strings.Contains(parsed.Errors["logo"][0], "4096") {
			t.Fatalf("%s POST expected 4096 dimension error on logo, got %+v", tc.name, parsed.Errors)
		}
	}

	// PATCH /equipes/{team} rejects 4097x1 on "logo" without mutating team.
	patchCT, patchBodyBytes := buildRawMultipart(t, []rawMultipartPart{
		{name: "name", value: "Escudo OK"},
		{name: "logo", filename: "too-wide.png", mimeType: "image/png", content: tooWidePNG},
	})
	patchReq := httptest.NewRequest(http.MethodPatch, updatePath, bytes.NewReader(patchBodyBytes))
	patchReq.Header.Set("Content-Type", patchCT)
	patchReq.Header.Set("Accept", "application/json")
	patchRes := client.ActingAs(&owner).Do(patchReq)
	patchRes.AssertStatus(http.StatusUnprocessableEntity)
	patchBody := patchRes.JSON[struct {
		Errors map[string][]string `json:"errors"`
	}]()
	if len(patchBody.Errors["logo"]) == 0 || !strings.Contains(patchBody.Errors["logo"][0], "4096") {
		t.Fatalf("PATCH expected 4096 dimension error on logo, got %+v", patchBody.Errors)
	}

	// Exact boundary 4096x1 is accepted.
	okCT, okBody := buildRawMultipart(t, []rawMultipartPart{
		{name: "name", value: "Escudo Limite"},
		{name: "logo", filename: "ok-4096.png", mimeType: "image/png", content: boundaryOKPNG},
	})
	doRawMultipart(client, &owner, http.MethodPatch, updatePath, fmt.Sprintf("/campeonatos/%d", champ.ID), okCT, okBody).
		AssertRedirect(fmt.Sprintf("/campeonatos/%d", champ.ID)).
		AssertValid()
}
