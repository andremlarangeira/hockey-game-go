package feature_test

import (
	"fmt"
	"net/url"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/numeric"
	"go.laravel.com/webtest"
	"uuid"

	"app/database/factories"
	"app/models"
	"app/tenancy"
	"app/tests"
)

func TestHttpTenantIsolationPlayersAndTeam(t *testing.T) {
	client := tests.New(t)
	teamA := client.Create(factories.User)
	teamB := client.Create(factories.User)

	playerA := client.Create(factories.Player.For(teamA, "user"), func(p *models.Player) {
		p.Name = "Jogador Um"
		p.JerseyNumber = 10
		p.Present = true
	})
	playerB := client.Create(factories.Player.For(teamB, "user"), func(p *models.Player) {
		p.Name = "Não posso ver"
		p.JerseyNumber = 20
		p.Present = true
	})

	// 1. Listagem /jogadores só mostra o próprio elenco.
	client.ActingAs(&teamA).
		Get("/jogadores").
		AssertOK().
		AssertInertia("players/Index").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("players", 1).
				Equals("players.0.id", playerA.ID).
				Equals("players.0.name", "Jogador Um").
				Etc()
		})

	// 2. Rotas com {player} de outro tenant retornam 404 e não mutam o registro.
	client.ActingAs(&teamA).Get(fmt.Sprintf("/estatisticas/jogadores/%d", playerB.ID)).AssertNotFound()
	client.ActingAs(&teamA).Patch(fmt.Sprintf("/jogadores/%d/presenca", playerB.ID), url.Values{"present": {"false"}}).AssertNotFound()
	client.ActingAs(&teamA).Patch(fmt.Sprintf("/jogadores/%d", playerB.ID), url.Values{
		"name":          {"Invasão"},
		"jersey_number": {"20"},
		"level":         {"3"},
		"present":       {"true"},
	}).AssertNotFound()
	client.ActingAs(&teamA).Put(fmt.Sprintf("/jogadores/%d", playerB.ID), url.Values{
		"name":          {"Invasão PUT"},
		"jersey_number": {"20"},
		"level":         {"3"},
		"present":       {"true"},
	}).AssertNotFound()
	client.ActingAs(&teamA).Delete(fmt.Sprintf("/jogadores/%d", playerB.ID)).AssertNotFound()
	client.ActingAs(&teamA).Patch(fmt.Sprintf("/jogadores/%d/arquivar", playerB.ID), nil).AssertNotFound()
	client.ActingAs(&teamA).Post(fmt.Sprintf("/jogadores/%d/arquivar", playerB.ID), nil).AssertNotFound()
	client.ActingAs(&teamA).Patch(fmt.Sprintf("/jogadores/%d/restaurar", playerB.ID), nil).AssertNotFound()
	client.ActingAs(&teamA).Post(fmt.Sprintf("/jogadores/%d/restaurar", playerB.ID), nil).AssertNotFound()

	ctxB := client.ActingAs(&teamB).Context()
	stillB, err := tenancy.FindByID[models.Player](ctxB, playerB.ID)
	if err != nil {
		t.Fatalf("reload playerB: %v", err)
	}
	if stillB.Name != "Não posso ver" || !stillB.Present || stillB.IsArchived() {
		t.Fatalf("cross-tenant HTTP requests mutated playerB: %+v", stillB)
	}

	// 3. user_id e id forjados no corpo de POST/PATCH são ignorados.
	client.ActingAs(&teamA).
		From("/jogadores").
		PostJSON("/jogadores", map[string]any{
			"id":            99999,
			"user_id":       teamB.ID,
			"name":          "Forjado HTTP",
			"jersey_number": 77,
			"level":         3.5,
			"present":       true,
		}).
		AssertRedirect("/jogadores")

	ctxA := client.ActingAs(&teamA).Context()
	forgedList, err := tenancy.Query[models.Player](ctxA, func(q *tenancy.Filter[models.Player]) *tenancy.Filter[models.Player] {
		return q.WhereEq("jersey_number", 77)
	}).Get(ctxA)
	if err != nil || len(forgedList) != 1 {
		t.Fatalf("expected forged player under teamA, got len=%d err=%v", len(forgedList), err)
	}
	forged := forgedList[0]
	if forged.ID == 99999 || forged.UserID != teamA.ID {
		t.Fatalf("forged ID/UserID respected: id=%d user_id=%d", forged.ID, forged.UserID)
	}

	// PATCH com user_id/id forjados mantém propriedade de teamA.
	client.ActingAs(&teamA).
		From("/jogadores").
		PatchJSON(fmt.Sprintf("/jogadores/%d", forged.ID), map[string]any{
			"id":            playerB.ID,
			"user_id":       teamB.ID,
			"name":          "Editado HTTP",
			"jersey_number": 78,
			"level":         numeric.MustParse("4.0"),
			"present":       true,
		}).
		AssertRedirect("/jogadores")

	reloadedForged, _ := tenancy.FindByID[models.Player](ctxA, forged.ID)
	if reloadedForged.UserID != teamA.ID || reloadedForged.Name != "Editado HTTP" {
		t.Fatalf("update leaked or failed: %+v", reloadedForged)
	}
	stillB, _ = tenancy.FindByID[models.Player](ctxB, playerB.ID)
	if stillB.Name != "Não posso ver" {
		t.Fatalf("playerB mutated by PATCH with forged id: %+v", stillB)
	}

	// 4. POST /presenca e POST /jogadores/presenca/sincronizar não alteram outro tenant.
	client.ActingAs(&teamA).From("/jogadores").Post("/presenca", url.Values{"present": {"false"}}).AssertRedirect("/jogadores")
	client.ActingAs(&teamA).
		PostJSON("/jogadores/presenca/sincronizar", map[string]any{
			"changes": []map[string]any{
				{
					"player_id":  playerB.ID,
					"present":    false,
					"changed_at": client.Now().Add(time.Hour).UTC().Format(time.RFC3339),
				},
			},
		}).
		AssertOK().
		AssertExactJSON(map[string]any{
			"applied":   []any{},
			"processed": []any{},
		})

	stillB, _ = tenancy.FindByID[models.Player](ctxB, playerB.ID)
	if !stillB.Present {
		t.Fatal("playerB presence changed by teamA batch/sync")
	}

	// 5. PATCH /time altera apenas o usuário autenticado.
	origBName := teamB.Name
	client.ActingAs(&teamA).
		From("/time").
		Patch("/time", url.Values{
			"id":              {fmt.Sprint(teamB.ID)},
			"name":            {"Novo Nome A"},
			"email":           {teamA.Email},
			"primary_color":   {"#1d4ed8"},
			"secondary_color": {"#f59e0b"},
		}).
		AssertRedirect("/time")

	clientB := client.NewBrowser()
	clientB.ActingAs(&teamB).
		Get("/time").
		AssertOK().
		AssertProp("team.id", teamB.ID).
		AssertProp("team.name", origBName)
}

func TestHttpTenantIsolationMatchesAndStats(t *testing.T) {
	client := tests.New(t)
	teamA := client.Create(factories.User)
	teamB := client.Create(factories.User)

	scorerA := client.Create(factories.Player.For(teamA, "user"), func(p *models.Player) {
		p.Name = "Atleta Alfa"
		p.JerseyNumber = 10
	})
	scorerB := client.Create(factories.Player.For(teamB, "user"), func(p *models.Player) {
		p.Name = "Atleta Beta"
		p.JerseyNumber = 20
	})

	// Shared client_uuid across two distinct tenants creates two independent matches.
	sharedUUID := uuid.New().String()
	payloadA := makeMatchPayload(t, client, teamA, scorerA, nil)
	payloadA["client_uuid"] = sharedUUID
	payloadA["id"] = 999991
	payloadA["user_id"] = teamB.ID
	resA := client.ActingAs(&teamA).PostJSON("/partidas", payloadA).AssertCreated().JSON[struct {
		ID int64 `json:"id"`
	}]()
	if resA.ID == 999991 {
		t.Fatalf("forged match id accepted: %d", resA.ID)
	}

	payloadB := makeMatchPayload(t, client, teamB, scorerB, nil)
	payloadB["client_uuid"] = sharedUUID
	payloadB["id"] = 999992
	payloadB["user_id"] = teamA.ID
	browserB := client.NewBrowser()
	resB := browserB.ActingAs(&teamB).PostJSON("/partidas", payloadB).AssertCreated().JSON[struct {
		ID int64 `json:"id"`
	}]()
	if resB.ID == resA.ID || resB.ID == 999992 {
		t.Fatalf("expected distinct server-generated IDs for teamB=%d teamA=%d", resB.ID, resA.ID)
	}

	// Cross-tenant GET/DELETE return 404 without mutating match, goals, or match_players.
	client.ActingAs(&teamA).Get(fmt.Sprintf("/partidas/%d", resB.ID)).AssertNotFound()
	client.ActingAs(&teamA).Delete(fmt.Sprintf("/partidas/%d", resB.ID)).AssertNotFound()
	browserB.ActingAs(&teamB).Get(fmt.Sprintf("/partidas/%d", resA.ID)).AssertNotFound()
	browserB.ActingAs(&teamB).Delete(fmt.Sprintf("/partidas/%d", resA.ID)).AssertNotFound()

	ctxB := browserB.ActingAs(&teamB).Context()
	if mB, err := tenancy.FindByID[models.HockeyMatch](ctxB, resB.ID); err != nil || mB.UserID != teamB.ID {
		t.Fatalf("matchB missing or wrong owner after foreign DELETE: mB=%+v err=%v", mB, err)
	}
	if cnt, err := tenancy.Query[models.Goal](ctxB, func(q *tenancy.Filter[models.Goal]) *tenancy.Filter[models.Goal] {
		return q.WhereEq("match_id", resB.ID)
	}).Count(ctxB); err != nil || cnt != 1 {
		t.Fatalf("goalsB altered by foreign DELETE: cnt=%d err=%v", cnt, err)
	}
	if cnt, err := tenancy.Query[models.MatchPlayer](ctxB, func(q *tenancy.Filter[models.MatchPlayer]) *tenancy.Filter[models.MatchPlayer] {
		return q.WhereEq("match_id", resB.ID)
	}).Count(ctxB); err != nil || cnt != 3 {
		t.Fatalf("match_playersB altered by foreign DELETE: cnt=%d err=%v", cnt, err)
	}

	// /partidas lists only own matches.
	client.ActingAs(&teamA).
		Get("/partidas").
		AssertOK().
		AssertInertia("matches/Index").
		AssertProp("matches.0.id", resA.ID).
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("matches", 1).Etc()
		})
	browserB.ActingAs(&teamB).
		Get("/partidas").
		AssertOK().
		AssertInertia("matches/Index").
		AssertProp("matches.0.id", resB.ID).
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("matches", 1).Etc()
		})

	// Foreign active and archived player IDs in roster/goals are rejected with 422 roster.
	foreignPayload := makeMatchPayload(t, client, teamA, scorerA, nil)
	foreignPayload["roster"].(map[string]any)["away"].(map[string]any)["players"].([]any)[0].(map[string]any)["id"] = scorerB.ID
	client.ActingAs(&teamA).
		PostJSON("/partidas", foreignPayload).
		AssertUnprocessable().
		AssertInvalid("roster")

	if _, err := tenancy.Update[models.Player](ctxB, scorerB.ID, db.Values{
		"archived_at": time.Now().UTC(),
		"present":     false,
	}); err != nil {
		t.Fatalf("archive scorerB: %v", err)
	}
	client.ActingAs(&teamA).
		PostJSON("/partidas", foreignPayload).
		AssertUnprocessable().
		AssertInvalid("roster")

	// /estatisticas (ranking and ?aba=presenca) strictly isolate per tenant.
	statsA := client.ActingAs(&teamA).Get("/estatisticas").AssertOK().Prop[[]map[string]any]("players")
	for _, row := range statsA {
		if row["name"] == "Atleta Beta" {
			t.Fatalf("teamA ranking leaked teamB player: %v", row)
		}
	}
	statsB := browserB.ActingAs(&teamB).Get("/estatisticas").AssertOK().Prop[[]map[string]any]("players")
	for _, row := range statsB {
		if row["name"] == "Atleta Alfa" {
			t.Fatalf("teamB ranking leaked teamA player: %v", row)
		}
	}
	attB := browserB.ActingAs(&teamB).Get("/estatisticas?aba=presenca").AssertOK().Prop[[]map[string]any]("attendance.players")
	for _, row := range attB {
		if row["name"] == "Atleta Alfa" {
			t.Fatalf("teamB attendance leaked teamA player: %v", row)
		}
	}
}
