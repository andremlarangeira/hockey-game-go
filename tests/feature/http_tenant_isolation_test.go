package feature_test

import (
	"fmt"
	"net/url"
	"testing"
	"time"

	"go.laravel.com/numeric"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/tenancy"
	"app/tests"
)

func TestHttpTenantIsolationPlayersAndTeam(t *testing.T) {
	client := tests.New(t)
	teamA := client.Create(factories.User)
	teamB := client.Create(factories.User)

	playerA := client.Create(factories.Player.For("user", teamA), func(p *models.Player) {
		p.Name = "Jogador Um"
		p.JerseyNumber = 10
		p.Present = true
	})
	playerB := client.Create(factories.Player.For("user", teamB), func(p *models.Player) {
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
	forgedList, err := tenancy.Query[models.Player](ctxA, func(q *tenancy.Builder[models.Player]) *tenancy.Builder[models.Player] {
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
