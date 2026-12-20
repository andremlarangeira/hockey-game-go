package feature_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/numeric"
	"go.laravel.com/webtest"

	"app/database/factories"
	balanceddraw "app/draw"
	"app/models"
	"app/rules"
	"app/tenancy"
	"app/tests"
)

func createDrawPlayers(client *laraveltest.Client, team models.User, count int) []models.Player {
	players := make([]models.Player, count)
	for i := range count {
		idx := i + 1
		players[i] = client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
			p.Name = fmt.Sprintf("Atleta %02d", idx)
			p.JerseyNumber = idx
			p.Level = numeric.MustParse(fmt.Sprintf("%.1f", float64(idx%5+1)))
			p.Present = true
		})
	}
	return players
}

func collectDrawnPlayerIDs(res balanceddraw.Result) map[int64]bool {
	ids := make(map[int64]bool)
	for _, team := range res.Teams {
		for _, p := range team.Players {
			ids[p.ID] = true
		}
	}
	for _, p := range res.Reserves {
		ids[p.ID] = true
	}
	return ids
}

// 1. DrawTest: abrir o sorteio não cria equipes e retorna apenas jogadores presentes ativos ordenados por nome
func TestDrawIndexReturnsOnlyPresentActivePlayersAndPropsContract(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	teamA := client.Create(factories.User)
	teamB := client.Create(factories.User)

	photo := "jogadores/1/bruno.png"
	bruno := client.Create(factories.Player.For(teamA, "user"), func(p *models.Player) {
		p.Name = "Bruno"
		p.JerseyNumber = 10
		p.Level = numeric.MustParse("3.5")
		p.PhotoPath = &photo
		p.Present = true
	})
	_ = client.Create(factories.Player.For(teamA, "user"), func(p *models.Player) {
		p.Name = "Ausente"
		p.JerseyNumber = 11
		p.Present = false
	})
	now := client.Now()
	_ = client.Create(factories.Player.For(teamA, "user"), func(p *models.Player) {
		p.Name = "Arquivado"
		p.JerseyNumber = 12
		p.Present = true
		p.ArchivedAt = &now
	})
	_ = client.Create(factories.Player.For(teamB, "user"), func(p *models.Player) {
		p.Name = "Outro Time"
		p.JerseyNumber = 10
		p.Present = true
	})

	wantPhotoURL := "http://example.com/storage/" + photo

	// Com menos de 2 presentes, devolve error pt-BR e sem result.
	client.ActingAs(&teamA).
		Get("/sorteio").
		AssertOK().
		AssertInertia("draw/Index").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("players", 1).
				Equals("players.0.id", bruno.ID).
				Equals("players.0.name", "Bruno").
				Equals("players.0.jersey_number", 10).
				Equals("players.0.level", 3.5).
				Equals("players.0.photo_url", wantPhotoURL).
				Equals("players.0.present", true).
				Equals("mode", "players").
				Equals("size", 4).
				Equals("error", rules.DrawMinPlayersMessage).
				Missing("result").
				Etc()
		})

	// Segundo presente em ordem alfabética anterior garante ordenação por nome.
	ana := client.Create(factories.Player.For(teamA, "user"), func(p *models.Player) {
		p.Name = "Ana"
		p.JerseyNumber = 7
		p.Level = numeric.MustParse("4.0")
		p.Present = true
	})

	client.ActingAs(&teamA).
		Get("/sorteio").
		AssertOK().
		AssertInertia("draw/Index").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("players", 2).
				Equals("players.0.id", ana.ID).
				Equals("players.0.name", "Ana").
				Equals("players.0.photo_url", nil).
				Equals("players.1.id", bruno.ID).
				Equals("players.1.name", "Bruno").
				Equals("error", nil).
				Missing("result").
				Etc()
		})
}

// 2. DrawTest: sorteio por post retorna equipes e visitante é redirecionado
func TestDrawStoreReturnsTeamsAndProtectsGuestRoutes(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	createDrawPlayers(client, team, 4)

	client.WithoutRedirects().Get("/sorteio").AssertRedirect("/login")
	client.WithoutRedirects().Post("/sorteio", nil).AssertRedirect("/login")
	client.GetJSON("/sorteio").AssertUnauthorized()
	client.PostJSON("/sorteio", map[string]any{"mode": "players", "size": 2}).AssertUnauthorized()

	res := client.ActingAs(&team).
		PostJSON("/sorteio", map[string]any{"mode": "players", "size": 2}).
		AssertOK().
		AssertJSONCount("teams", 2).
		AssertJSONCount("reserves", 0).
		AssertJSONPath("teams.0.id", "equipe-1").
		AssertJSONPath("teams.0.color", "#166534").
		AssertJSONPath("teams.1.id", "equipe-2").
		AssertJSONPath("teams.1.color", "#f59e0b").
		JSON[balanceddraw.Result]()

	if len(res.Teams[0].Players) != 2 || len(res.Teams[1].Players) != 2 {
		t.Fatalf("unexpected team player counts: %+v", res.Teams)
	}
}

// 3. DrawTest: sorteio usa as cores customizadas de Meu time e cai para azul e vermelho quando inválidas
func TestDrawStoreUsesCustomTeamColorsAndFallsBackWhenInvalid(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User, func(u *models.User) {
		u.PrimaryColor = "#0f766e"
		u.SecondaryColor = "#eab308"
	})
	createDrawPlayers(client, team, 6)

	client.ActingAs(&team).
		PostJSON("/sorteio", map[string]any{"mode": "teams", "size": 3}).
		AssertOK().
		AssertJSONPath("teams.0.id", "equipe-1").
		AssertJSONPath("teams.0.color", "#0f766e").
		AssertJSONPath("teams.1.id", "equipe-2").
		AssertJSONPath("teams.1.color", "#eab308").
		AssertJSONPath("teams.2.id", "equipe-3").
		AssertJSONPath("teams.2.color", "#16a34a")

	// Usar valores <= 7 caracteres para respeitar varchar(7) no Postgres.
	ctx := client.ActingAs(&team).Context()
	if err := tenancy.UpdateCurrentUser(ctx, db.Values{
		"primary_color":   "",
		"secondary_color": "bad-hex",
	}); err != nil {
		t.Fatalf("update invalid user colors: %v", err)
	}
	reloaded, err := model.Find[models.User](ctx, team.ID)
	if err != nil {
		t.Fatalf("reload user: %v", err)
	}

	client.ActingAs(&reloaded).
		PostJSON("/sorteio", map[string]any{"mode": "players", "size": 2}).
		AssertOK().
		AssertJSONPath("teams.0.color", "#2563eb").
		AssertJSONPath("teams.1.color", "#dc2626")
}

func TestDrawStorePersistsSessionOnlyOnSuccess(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	createDrawPlayers(client, team, 6)

	client.ActingAs(&team).
		PostJSON("/sorteio", map[string]any{"mode": "teams", "size": 3}).
		AssertOK()

	client.ActingAs(&team).
		Get("/sorteio").
		AssertOK().
		AssertInertia("draw/Index").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Equals("mode", "teams").
				Equals("size", 3).
				Etc()
		})

	// Falha de domínio (size grande demais) -> 422 errors.size e sessão não alterada.
	client.ActingAs(&team).
		PostJSON("/sorteio", map[string]any{"mode": "players", "size": 6}).
		AssertUnprocessable().
		AssertInvalid("size").
		AssertInvalidMessage("size", "pelo menos 2 equipes completas")

	// Falha de validação (mode inválido) -> 422 errors.mode e sessão não alterada.
	client.ActingAs(&team).
		PostJSON("/sorteio", map[string]any{"mode": "invalid", "size": 2}).
		AssertUnprocessable().
		AssertInvalid("mode")

	client.ActingAs(&team).
		Get("/sorteio").
		AssertOK().
		AssertInertia("draw/Index").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Equals("mode", "teams").
				Equals("size", 3).
				Etc()
		})
}

func TestDrawStoreValidationErrorsInPortuguese(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	createDrawPlayers(client, team, 4)

	cases := []struct {
		name      string
		payload   map[string]any
		wantField string
		wantSub   string
	}{
		{
			name:      "missing mode",
			payload:   map[string]any{"size": 2},
			wantField: "mode",
			wantSub:   "obrigatório",
		},
		{
			name:      "invalid mode",
			payload:   map[string]any{"mode": "grupos", "size": 2},
			wantField: "mode",
			wantSub:   "inválido",
		},
		{
			name:      "missing size",
			payload:   map[string]any{"mode": "players"},
			wantField: "size",
			wantSub:   "obrigatório",
		},
		{
			name:      "size zero",
			payload:   map[string]any{"mode": "players", "size": 0},
			wantField: "size",
			wantSub:   "entre",
		},
		{
			name:      "size above 30",
			payload:   map[string]any{"mode": "players", "size": 31},
			wantField: "size",
			wantSub:   "entre",
		},
		{
			name:      "non numeric size",
			payload:   map[string]any{"mode": "players", "size": "abc"},
			wantField: "size",
			wantSub:   "inteiro",
		},
		{
			name:      "players size too large for 4 present",
			payload:   map[string]any{"mode": "players", "size": 4},
			wantField: "size",
			wantSub:   "São necessários jogadores para pelo menos 2 equipes completas.",
		},
		{
			name:      "teams count too large for 4 present",
			payload:   map[string]any{"mode": "teams", "size": 3},
			wantField: "size",
			wantSub:   "Escolha de 2 a 8 equipes, com pelo menos 2 jogadores em cada.",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := client.ActingAs(&team).
				PostJSON("/sorteio", tc.payload).
				AssertUnprocessable().
				AssertInvalid(tc.wantField).
				AssertInvalidMessage(tc.wantField, tc.wantSub)

			lower := strings.ToLower(res.Body)
			if strings.Contains(lower, "must be") || strings.Contains(lower, "is required") {
				t.Fatalf("unexpected raw English validation message in %s", res.Body)
			}
		})
	}
}

func TestDrawStoreMalformedJSONAndMultiFieldErrorsInPortuguese(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	createDrawPlayers(client, team, 4)

	badJSON := client.ActingAs(&team).
		WithHeader("Accept", "application/json").
		PostBody("/sorteio", "application/json", []byte(`{invalid`)).
		AssertStatus(http.StatusBadRequest).
		AssertJSONPath("message", rules.InvalidJSONBodyMessage)
	if strings.Contains(badJSON.Body, "not valid JSON") {
		t.Fatalf("expected pt-BR 400 message, got %s", badJSON.Body)
	}

	multi422 := client.ActingAs(&team).
		PostJSON("/sorteio", map[string]any{}).
		AssertUnprocessable().
		AssertInvalid("mode", "size")
	if !strings.Contains(multi422.Body, "(e mais 1 erro)") {
		t.Fatalf("expected pt-BR multi-error summary in %s", multi422.Body)
	}
	if strings.Contains(multi422.Body, "more error") {
		t.Fatalf("unexpected English multi-error suffix in %s", multi422.Body)
	}
}

func TestDrawStoreCSRFProtection(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	createDrawPlayers(client, team, 4)

	client.ActingAs(&team).
		WithHeader("Sec-Fetch-Site", "").
		PostJSON("/sorteio", map[string]any{"mode": "players", "size": 2}).
		AssertStatus(http.StatusForbidden).
		AssertHeader("X-CSRF-Error", "token-mismatch")

	client.ActingAs(&team).
		WithHeader("Sec-Fetch-Site", "cross-site").
		PostJSON("/sorteio", map[string]any{"mode": "players", "size": 2}).
		AssertStatus(http.StatusForbidden).
		AssertHeader("X-CSRF-Error", "token-mismatch")

	html := client.ActingAs(&team).Get("/sorteio").AssertOK().Body
	matches := csrfMetaRe.FindStringSubmatch(html)
	if len(matches) != 2 || matches[1] == "" {
		t.Fatal("expected <meta name=\"csrf-token\"> in /sorteio HTML")
	}

	client.ActingAs(&team).
		WithHeader("Sec-Fetch-Site", "").
		WithHeader("X-CSRF-TOKEN", matches[1]).
		PostJSON("/sorteio", map[string]any{"mode": "players", "size": 2}).
		AssertStatus(http.StatusOK).
		AssertJSONCount("teams", 2)
}

func TestDrawExcludesArchivedAndAbsentPlayers(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	active := createDrawPlayers(client, team, 4)

	absent := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Ausente"
		p.JerseyNumber = 90
		p.Present = false
	})
	archivedAt := time.Now().UTC()
	archived := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Arquivado"
		p.JerseyNumber = 91
		p.Present = true
		p.ArchivedAt = &archivedAt
	})

	res := client.ActingAs(&team).
		PostJSON("/sorteio", map[string]any{"mode": "players", "size": 2}).
		AssertOK().
		JSON[balanceddraw.Result]()

	ids := collectDrawnPlayerIDs(res)
	if len(ids) != len(active) {
		t.Fatalf("drawn player count = %d, want %d", len(ids), len(active))
	}
	for _, p := range active {
		if !ids[p.ID] {
			t.Errorf("expected active present player %d in draw result", p.ID)
		}
	}
	if ids[absent.ID] {
		t.Errorf("absent player %d appeared in draw result", absent.ID)
	}
	if ids[archived.ID] {
		t.Errorf("archived player %d appeared in draw result", archived.ID)
	}
}

func TestHttpTenantIsolationDraw(t *testing.T) {
	client := tests.New(t)
	teamA := client.Create(factories.User)
	teamB := client.Create(factories.User)

	playersA := createDrawPlayers(client, teamA, 6)
	playersB := createDrawPlayers(client, teamB, 6)

	archivedAt := time.Now().UTC()
	archivedA := client.Create(factories.Player.For(teamA, "user"), func(p *models.Player) {
		p.Name = "Arquivado A"
		p.JerseyNumber = 98
		p.Present = true
		p.ArchivedAt = &archivedAt
	})
	absentA := client.Create(factories.Player.For(teamA, "user"), func(p *models.Player) {
		p.Name = "Ausente A"
		p.JerseyNumber = 99
		p.Present = false
	})

	allowedA := make(map[int64]bool, len(playersA))
	for _, p := range playersA {
		allowedA[p.ID] = true
	}
	allowedB := make(map[int64]bool, len(playersB))
	for _, p := range playersB {
		allowedB[p.ID] = true
	}

	// GET /sorteio como A vê apenas os 6 presentes ativos de A.
	client.ActingAs(&teamA).
		Get("/sorteio").
		AssertOK().
		AssertInertia("draw/Index").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("players", len(playersA)).
				Equals("players.0.id", playersA[0].ID).
				Equals("players.5.id", playersA[5].ID).
				Etc()
		})

	// POST /sorteio como A com user_id e players de B forjados sorteia somente os de A.
	forgedPlayersB := make([]map[string]any, len(playersB))
	forgedIDsB := make([]int64, len(playersB))
	for i, p := range playersB {
		forgedIDsB[i] = p.ID
		forgedPlayersB[i] = map[string]any{
			"id":            p.ID,
			"name":          p.Name,
			"jersey_number": p.JerseyNumber,
			"level":         p.Level.Float64(),
			"present":       true,
		}
	}

	resA := client.ActingAs(&teamA).
		PostJSON("/sorteio", map[string]any{
			"mode":       "players",
			"size":       3,
			"user_id":    teamB.ID,
			"players":    forgedPlayersB,
			"player_ids": forgedIDsB,
		}).
		AssertOK().
		AssertJSONCount("teams", 2).
		JSON[balanceddraw.Result]()

	idsA := collectDrawnPlayerIDs(resA)
	if len(idsA) != len(playersA) {
		t.Fatalf("teamA draw count = %d, want %d", len(idsA), len(playersA))
	}
	for id := range idsA {
		if !allowedA[id] || allowedB[id] || id == archivedA.ID || id == absentA.ID {
			t.Fatalf("teamA draw leaked unexpected player ID %d", id)
		}
	}

	// Browser separado como B vê e sorteia apenas os jogadores de B.
	browserB := client.NewBrowser()
	browserB.ActingAs(&teamB).
		Get("/sorteio").
		AssertOK().
		AssertInertia("draw/Index").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("players", len(playersB)).
				Equals("players.0.id", playersB[0].ID).
				Equals("players.5.id", playersB[5].ID).
				Etc()
		})

	forgedPlayersA := make([]map[string]any, len(playersA))
	for i, p := range playersA {
		forgedPlayersA[i] = map[string]any{
			"id":            p.ID,
			"name":          p.Name,
			"jersey_number": p.JerseyNumber,
			"level":         p.Level.Float64(),
			"present":       true,
		}
	}

	resB := browserB.ActingAs(&teamB).
		PostJSON("/sorteio", map[string]any{
			"mode":    "teams",
			"size":    2,
			"user_id": teamA.ID,
			"players": forgedPlayersA,
		}).
		AssertOK().
		AssertJSONCount("teams", 2).
		JSON[balanceddraw.Result]()

	idsB := collectDrawnPlayerIDs(resB)
	if len(idsB) != len(playersB) {
		t.Fatalf("teamB draw count = %d, want %d", len(idsB), len(playersB))
	}
	for id := range idsB {
		if !allowedB[id] || allowedA[id] {
			t.Fatalf("teamB draw leaked unexpected player ID %d", id)
		}
	}
}
