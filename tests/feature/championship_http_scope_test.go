package feature_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"
	"uuid"

	domain "app/championships"
	"app/database/factories"
	"app/models"
	"app/tenancy"
	"app/tests"
)

// Anti-mutant B04: FindTeam deve filtrar championship_id antes da validação/serviço no mesmo tenant.
func TestChampionshipHttpSameTenantTeamScopeRejectsCrossChampionship(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	ctx := client.ActingAs(&user).Context()

	champA := httpMustStoreChampionship(t, client, &user, map[string]any{
		"name":                 "Copa Escopo A",
		"city":                 "São Paulo",
		"groups_count":         1,
		"qualifiers_per_group": 2,
	})
	champB := httpMustStoreChampionship(t, client, &user, map[string]any{
		"name":                 "Copa Escopo B",
		"city":                 "Campinas",
		"groups_count":         1,
		"qualifiers_per_group": 2,
	})

	httpMustEnrollTeam(t, client, &user, champA.ID, "Equipe A1", "EA1", nil, nil)
	httpMustEnrollTeam(t, client, &user, champA.ID, "Equipe A2", "EA2", nil, nil)
	teamB1 := httpMustEnrollTeam(t, client, &user, champB.ID, "Equipe B1", "EB1", nil, nil)
	httpMustEnrollTeam(t, client, &user, champB.ID, "Equipe B2", "EB2", nil, nil)

	crossTeamURL := fmt.Sprintf("/campeonatos/%d/equipes/%d", champA.ID, teamB1.ID)
	crossPlayersURL := fmt.Sprintf("/campeonatos/%d/equipes/%d/jogadores", champA.ID, teamB1.ID)
	refererA := fmt.Sprintf("/campeonatos/%d", champA.ID)

	// 1. PATCH válido e inválido usando teamID de B na rota de A -> 404 (antes de r.Validate).
	client.ActingAs(&user).
		From(refererA).
		PatchJSON(crossTeamURL, map[string]any{"name": "Alterado Via A"}).
		AssertNotFound()
	client.ActingAs(&user).
		From(refererA).
		PatchJSON(crossTeamURL, map[string]any{"name": "", "primary_color": "cor-invalida"}).
		AssertNotFound()
	client.ActingAs(&user).
		From(refererA).
		Patch(crossTeamURL, url.Values{"name": {""}, "primary_color": {"cor-invalida"}}).
		AssertNotFound()

	// 2. POST jogador com payload inválido usando teamID de B na rota de A -> 404 (antes de r.Validate).
	client.ActingAs(&user).
		From(refererA).
		PostJSON(crossPlayersURL, map[string]any{"name": "", "jersey_number": -1}).
		AssertNotFound()

	// 3. DELETE usando teamID de B na rota de A (com champA em draft) -> 404.
	client.ActingAs(&user).
		From(refererA).
		Delete(crossTeamURL).
		AssertNotFound()

	// 4. Sorteia champA (status != draft) mantendo champB em draft: DELETE deve continuar 404,
	//    não 422/302 de "Equipes não podem ser removidas após o sorteio dos grupos".
	client.ActingAs(&user).
		From(refererA).
		PostJSON(fmt.Sprintf("/campeonatos/%d/sorteio", champA.ID), map[string]any{}).
		AssertRedirect(refererA).
		AssertValid()

	client.ActingAs(&user).
		From(refererA).
		Delete(crossTeamURL).
		AssertNotFound()
	client.ActingAs(&user).
		DeleteJSON(crossTeamURL, map[string]any{}).
		AssertNotFound()

	// Confirma que a equipe de B permanece intacta no banco.
	reloadedB1, err := tenancy.FindByID[models.ChampionshipTeam](ctx, teamB1.ID)
	if err != nil {
		t.Fatalf("expected teamB1 to remain in DB: %v", err)
	}
	if reloadedB1.ChampionshipID != champB.ID || reloadedB1.Name != "Equipe B1" || reloadedB1.ShortName == nil || *reloadedB1.ShortName != "EB1" {
		t.Fatalf("teamB1 unexpectedly mutated: %+v", reloadedB1)
	}
}

// Anti-mutant B05: FindPlayer deve filtrar championship_team_id no mesmo campeonato e tenant.
func TestChampionshipHttpSameTenantPlayerScopeRejectsCrossTeam(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	ctx := client.ActingAs(&user).Context()

	champA := httpMustStoreChampionship(t, client, &user, map[string]any{
		"name":                 "Copa Escopo Jogador",
		"city":                 "Curitiba",
		"groups_count":         1,
		"qualifiers_per_group": 2,
	})

	teamA1 := httpMustEnrollTeam(t, client, &user, champA.ID, "Equipe A1", "EA1", nil, nil)
	teamA2 := httpMustEnrollTeam(t, client, &user, champA.ID, "Equipe A2", "EA2", nil, nil)

	httpMustAddPlayer(t, client, &user, champA.ID, teamA1.ID, "Atleta A1", 10, "forward")
	playerA2 := httpMustAddPlayer(t, client, &user, champA.ID, teamA2.ID, "Atleta A2", 22, "forward")

	crossPlayerURL := fmt.Sprintf("/campeonatos/%d/equipes/%d/jogadores/%d", champA.ID, teamA1.ID, playerA2.ID)
	referer := fmt.Sprintf("/campeonatos/%d", champA.ID)

	// PATCH válido e inválido usando jogador da equipe A2 na rota da equipe A1 -> 404 (nunca 422/302).
	client.ActingAs(&user).
		From(referer).
		PatchJSON(crossPlayerURL, map[string]any{"name": "Invadido", "jersey_number": 77}).
		AssertNotFound()
	client.ActingAs(&user).
		From(referer).
		Patch(crossPlayerURL, url.Values{"name": {"Invadido"}, "jersey_number": {"77"}}).
		AssertNotFound()
	client.ActingAs(&user).
		From(referer).
		PatchJSON(crossPlayerURL, map[string]any{"name": ""}).
		AssertNotFound()

	// DELETE usando jogador da equipe A2 na rota da equipe A1 -> 404 (nunca 422/302).
	client.ActingAs(&user).
		From(referer).
		Delete(crossPlayerURL).
		AssertNotFound()
	client.ActingAs(&user).
		DeleteJSON(crossPlayerURL, map[string]any{}).
		AssertNotFound()

	// Confirma jogador intacto no banco.
	reloaded, err := tenancy.FindByID[models.ChampionshipPlayer](ctx, playerA2.ID)
	if err != nil {
		t.Fatalf("expected playerA2 to remain in DB: %v", err)
	}
	if reloaded.ChampionshipTeamID != teamA2.ID || reloaded.Name != "Atleta A2" || reloaded.JerseyNumber != 22 {
		t.Fatalf("playerA2 unexpectedly mutated: %+v", reloaded)
	}
}

// Anti-mutant B06: FindGame deve filtrar championship_id antes da validação/serviço no mesmo tenant.
func TestChampionshipHttpSameTenantGameScopeRejectsCrossChampionship(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	ctx := client.ActingAs(&user).Context()

	champA := httpMustStoreChampionship(t, client, &user, map[string]any{
		"name":                 "Copa Jogos A",
		"city":                 "São Paulo",
		"groups_count":         1,
		"qualifiers_per_group": 2,
	})
	champB := httpMustStoreChampionship(t, client, &user, map[string]any{
		"name":                 "Copa Jogos B",
		"city":                 "Santos",
		"groups_count":         1,
		"qualifiers_per_group": 2,
	})

	for _, c := range []models.Championship{champA, champB} {
		t1 := httpMustEnrollTeam(t, client, &user, c.ID, fmt.Sprintf("Time 1 C%d", c.ID), "", nil, nil)
		t2 := httpMustEnrollTeam(t, client, &user, c.ID, fmt.Sprintf("Time 2 C%d", c.ID), "", nil, nil)
		httpMustAddPlayer(t, client, &user, c.ID, t1.ID, fmt.Sprintf("Atleta 1 C%d", c.ID), 10, "forward")
		httpMustAddPlayer(t, client, &user, c.ID, t2.ID, fmt.Sprintf("Atleta 2 C%d", c.ID), 11, "forward")
		ref := fmt.Sprintf("/campeonatos/%d", c.ID)
		client.ActingAs(&user).From(ref).PostJSON(fmt.Sprintf("/campeonatos/%d/sorteio", c.ID), map[string]any{}).AssertRedirect(ref)
	}

	gameB, err := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champB.ID)
	}).First(ctx)
	if err != nil {
		t.Fatalf("load gameB: %v", err)
	}
	homePlayerB, err := tenancy.Query[models.ChampionshipPlayer](ctx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
		return q.WhereEq("championship_team_id", *gameB.HomeTeamID)
	}).First(ctx)
	if err != nil {
		t.Fatalf("load homePlayerB: %v", err)
	}

	refererA := fmt.Sprintf("/campeonatos/%d", champA.ID)
	refererB := fmt.Sprintf("/campeonatos/%d", champB.ID)

	// 1. Jogo B ainda agendado: agendar e iniciar sob champA -> 404 (com payload válido e inválido).
	client.ActingAs(&user).From(refererA).
		PatchJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/agendamento", champA.ID, gameB.ID), map[string]any{
			"venue": "Ginásio Cruzado",
		}).AssertNotFound()
	client.ActingAs(&user).From(refererA).
		PatchJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/agendamento", champA.ID, gameB.ID), map[string]any{
			"scheduled_at": "data-invalida",
		}).AssertNotFound()

	client.ActingAs(&user).From(refererA).
		PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champA.ID, gameB.ID), map[string]any{}).
		AssertNotFound()
	client.ActingAs(&user).From(refererA).
		PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champA.ID, gameB.ID), map[string]any{
			"started_at": "data-invalida",
		}).AssertNotFound()

	reloadedB, _ := tenancy.FindByID[models.ChampionshipGame](ctx, gameB.ID)
	if reloadedB.Status != domain.GameStatusScheduled || reloadedB.Venue != nil {
		t.Fatalf("gameB unexpectedly mutated while scheduled: %+v", reloadedB)
	}

	// 2. Inicia jogo B legitimamente em champB: registrar gol e finalizar sob champA -> 404.
	client.ActingAs(&user).From(refererB).
		PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champB.ID, gameB.ID), map[string]any{}).
		AssertRedirect(refererB)

	client.ActingAs(&user).From(refererA).
		PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champA.ID, gameB.ID), map[string]any{
			"side":      "home",
			"scorer_id": homePlayerB.ID,
			"period":    1,
		}).AssertNotFound()
	client.ActingAs(&user).From(refererA).
		PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champA.ID, gameB.ID), map[string]any{
			"side": "invalido",
		}).AssertNotFound()

	client.ActingAs(&user).From(refererA).
		PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/finalizar", champA.ID, gameB.ID), map[string]any{}).
		AssertNotFound()
	client.ActingAs(&user).From(refererA).
		PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/finalizar", champA.ID, gameB.ID), map[string]any{
			"client_uuid": "nao-e-uuid",
		}).AssertNotFound()

	reloadedB, _ = tenancy.FindByID[models.ChampionshipGame](ctx, gameB.ID)
	if reloadedB.Status != domain.GameStatusLive || reloadedB.HomeRegularScore != 0 || reloadedB.AwayRegularScore != 0 {
		t.Fatalf("gameB unexpectedly mutated while live: %+v", reloadedB)
	}

	// 3. Finaliza jogo B legitimamente em champB: reabrir sob champA -> 404 (payload válido e inválido).
	client.ActingAs(&user).From(refererB).
		WithHeader("X-Inertia", "true").
		PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/finalizar", champB.ID, gameB.ID), map[string]any{}).
		AssertRedirect(refererB)

	client.ActingAs(&user).From(refererA).
		PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/reabrir", champA.ID, gameB.ID), map[string]any{
			"motivo": "Tentativa cruzada",
		}).AssertNotFound()
	client.ActingAs(&user).From(refererA).
		PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/reabrir", champA.ID, gameB.ID), map[string]any{}).
		AssertNotFound()

	reloadedB, _ = tenancy.FindByID[models.ChampionshipGame](ctx, gameB.ID)
	if reloadedB.Status != domain.GameStatusFinished {
		t.Fatalf("expected gameB to remain finished, got %s", reloadedB.Status)
	}
}

// Anti-mutant B07: FindEventWithTrashed deve filtrar championship_game_id (por ID numérico e client_uuid).
func TestChampionshipHttpSameTenantEventScopeRejectsCrossGame(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	ctx := client.ActingAs(&user).Context()

	champA := httpMustStoreChampionship(t, client, &user, map[string]any{
		"name":                 "Copa Escopo Evento",
		"city":                 "São Paulo",
		"groups_count":         1,
		"qualifiers_per_group": 2,
	})
	for _, name := range []string{"Alfa", "Beta", "Gama", "Delta"} {
		tm := httpMustEnrollTeam(t, client, &user, champA.ID, name, "", nil, nil)
		httpMustAddPlayer(t, client, &user, champA.ID, tm.ID, "Atleta "+name, 10, "forward")
	}

	referer := fmt.Sprintf("/campeonatos/%d", champA.ID)
	client.ActingAs(&user).From(referer).
		PostJSON(fmt.Sprintf("/campeonatos/%d/sorteio", champA.ID), map[string]any{}).
		AssertRedirect(referer)

	games, err := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champA.ID)
	}).OrderBy("id").Get(ctx)
	if err != nil || len(games) < 2 {
		t.Fatalf("expected at least 2 group games, got %d (err=%v)", len(games), err)
	}
	gameA1 := games[0]
	gameA2 := games[1]

	// Inicia ambos os jogos para que remoção de evento seja operação válida nos dois.
	client.ActingAs(&user).From(referer).
		PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champA.ID, gameA1.ID), map[string]any{}).
		AssertRedirect(referer)
	client.ActingAs(&user).From(referer).
		PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/iniciar", champA.ID, gameA2.ID), map[string]any{}).
		AssertRedirect(referer)

	homePlayerA2, err := tenancy.Query[models.ChampionshipPlayer](ctx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
		return q.WhereEq("championship_team_id", *gameA2.HomeTeamID)
	}).First(ctx)
	if err != nil {
		t.Fatalf("load homePlayerA2: %v", err)
	}

	eventUUID := uuid.New().String()
	goalRes := client.ActingAs(&user).PostJSON(fmt.Sprintf("/campeonatos/%d/jogos/%d/gols", champA.ID, gameA2.ID), map[string]any{
		"side":        "home",
		"scorer_id":   homePlayerA2.ID,
		"period":      1,
		"client_uuid": eventUUID,
	}).AssertCreated().JSON[struct {
		ID int64 `json:"id"`
	}]()

	// DELETE em gameA1 usando ID numérico e client_uuid do evento de gameA2 (payload válido e inválido) -> 404.
	byIDURL := fmt.Sprintf("/campeonatos/%d/jogos/%d/eventos/%d", champA.ID, gameA1.ID, goalRes.ID)
	byUUIDURL := fmt.Sprintf("/campeonatos/%d/jogos/%d/eventos/%s", champA.ID, gameA1.ID, eventUUID)

	client.ActingAs(&user).DeleteJSON(byIDURL, map[string]any{"motivo": "Cruzado por ID"}).AssertNotFound()
	client.ActingAs(&user).DeleteJSON(byIDURL, map[string]any{"client_uuid": "nao-e-uuid"}).AssertNotFound()
	client.ActingAs(&user).DeleteJSON(byUUIDURL, map[string]any{"motivo": "Cruzado por UUID"}).AssertNotFound()
	client.ActingAs(&user).DeleteJSON(byUUIDURL, map[string]any{"client_uuid": "nao-e-uuid"}).AssertNotFound()

	// Confirma que o evento de gameA2 não foi soft-deletado e o placar segue 1x0.
	reloadedEv, err := tenancy.QueryWithTrashed[models.ChampionshipGameEvent](ctx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("id", goalRes.ID)
	}).First(ctx)
	if err != nil {
		t.Fatalf("reload eventA2: %v", err)
	}
	if reloadedEv.IsDeleted() {
		t.Fatalf("expected eventA2 deleted_at == nil, got deleted")
	}

	reloadedGameA2, err := tenancy.FindByID[models.ChampionshipGame](ctx, gameA2.ID)
	if err != nil {
		t.Fatalf("reload gameA2: %v", err)
	}
	if reloadedGameA2.HomeRegularScore != 1 || reloadedGameA2.AwayRegularScore != 0 {
		t.Fatalf("expected gameA2 score 1-0 intact, got %d-%d", reloadedGameA2.HomeRegularScore, reloadedGameA2.AwayRegularScore)
	}
}

// Anti-mutant B02: PATCH multipart de equipe com SVG/não-imagem disfarçado de .png deve falhar em "logo" e preservar o escudo antigo.
func TestChampionshipHttpPatchTeamRejectsInvalidRasterLogo(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	user := client.Create(factories.User)
	ctx := client.ActingAs(&user).Context()

	champ := httpMustStoreChampionship(t, client, &user, map[string]any{
		"name": "Copa Patch Logo Inválido",
		"city": "Curitiba",
	})

	origPNG := webtest.FakeImage("logo", "original.png", 64, 64)
	team := httpMustEnrollTeam(t, client, &user, champ.ID, "Falcões HC", "FAL", nil, &origPNG)
	if team.LogoPath == nil || *team.LogoPath == "" {
		t.Fatalf("expected initial logo_path on enrolled team")
	}
	origLogoPath := *team.LogoPath
	client.Disk("public").AssertExists(origLogoPath)

	target := fmt.Sprintf("/campeonatos/%d/equipes/%d", champ.ID, team.ID)
	referer := fmt.Sprintf("/campeonatos/%d", champ.ID)

	pngHeader := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	cases := []struct {
		name     string
		filename string
		mimeType string
		content  []byte
	}{
		{
			name:     "svg_with_png_magic_and_extension",
			filename: "escudo.png",
			mimeType: "image/png",
			content:  append(append([]byte(nil), pngHeader...), []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)...),
		},
		{
			name:     "html_with_png_magic_and_extension",
			filename: "fake.png",
			mimeType: "image/png",
			content:  append(append([]byte(nil), pngHeader...), []byte(`<html><script>alert(1)</script></html>`)...),
		},
		{
			name:     "raw_svg_with_png_extension",
			filename: "vetor.png",
			mimeType: "image/png",
			content:  []byte(`<svg xmlns="http://www.w3.org/2000/svg"><rect width="10" height="10"/></svg>`),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ct, body := buildRawMultipart(t, []rawMultipartPart{
				{name: "name", value: "Falcões Alterado"},
				{name: "logo", filename: tc.filename, mimeType: tc.mimeType, content: tc.content},
			})

			// Browser PATCH multipart -> redirect back com erro no campo "logo".
			doRawMultipart(client, &user, http.MethodPatch, target, referer, ct, body).
				AssertRedirectBackWithErrors("logo")

			// JSON PATCH multipart -> 422 com erro no campo "logo".
			jsonReq := httptest.NewRequest(http.MethodPatch, target, bytes.NewReader(body))
			jsonReq.Header.Set("Content-Type", ct)
			jsonReq.Header.Set("Accept", "application/json")
			client.ActingAs(&user).Do(jsonReq).
				AssertUnprocessable().
				AssertInvalid("logo")
		})
	}

	reloaded, err := tenancy.FindByID[models.ChampionshipTeam](ctx, team.ID)
	if err != nil {
		t.Fatalf("reload team: %v", err)
	}
	if reloaded.Name != "Falcões HC" || reloaded.LogoPath == nil || *reloaded.LogoPath != origLogoPath {
		t.Fatalf("expected team and original logo_path %q intact, got %+v", origLogoPath, reloaded)
	}
	client.Disk("public").AssertExists(origLogoPath)
}

// Anti-mutant B08: UpdateRules no handler valida merged.Validate() antes da trava de status != draft do serviço.
func TestChampionshipHttpUpdateRulesRunsMergedValidateBeforeLockedCheck(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	ctx := client.ActingAs(&user).Context()

	const wantValidateMsg = "O total de equipes classificadas para o mata-mata deve estar entre 2 e 16."

	// 1. Campeonato já sorteado (status != draft): merged.Validate() dispara ANTES da trava do serviço.
	drawnChamp := httpMustStoreChampionship(t, client, &user, map[string]any{
		"name":                 "Copa Regras Pós-Sorteio",
		"city":                 "São Paulo",
		"groups_count":         2,
		"qualifiers_per_group": 2,
	})
	for i := 1; i <= 4; i++ {
		httpMustEnrollTeam(t, client, &user, drawnChamp.ID, fmt.Sprintf("Time %d", i), "", nil, nil)
	}
	drawnRef := fmt.Sprintf("/campeonatos/%d", drawnChamp.ID)
	client.ActingAs(&user).From(drawnRef).
		PostJSON(fmt.Sprintf("/campeonatos/%d/sorteio", drawnChamp.ID), map[string]any{}).
		AssertRedirect(drawnRef).
		AssertValid()

	drawnRulesURL := fmt.Sprintf("/campeonatos/%d/regras", drawnChamp.ID)

	// Browser form PATCH (302 com mensagem exata de merged.Validate(), não a de regras travadas).
	client.ActingAs(&user).
		From(drawnRef).
		Patch(drawnRulesURL, url.Values{
			"groups_count":         {"8"},
			"qualifiers_per_group": {"8"},
		}).
		AssertRedirectBackWithErrors("championship").
		AssertInvalidMessage("championship", wantValidateMsg)

	// JSON PATCH (422 com mensagem exata de merged.Validate()).
	client.ActingAs(&user).
		PatchJSON(drawnRulesURL, map[string]any{
			"groups_count":         8,
			"qualifiers_per_group": 8,
		}).
		AssertUnprocessable().
		AssertInvalid("championship").
		AssertInvalidMessage("championship", wantValidateMsg).
		AssertJSONPath("message", wantValidateMsg)

	reloadedDrawn, err := tenancy.FindByID[models.Championship](ctx, drawnChamp.ID)
	if err != nil {
		t.Fatalf("reload drawnChamp: %v", err)
	}
	if reloadedDrawn.Status == domain.ChampionshipStatusDraft ||
		reloadedDrawn.Rules.V.GroupsCount != 2 ||
		reloadedDrawn.Rules.V.QualifiersPerGroup != 2 {
		t.Fatalf("expected drawnChamp rules unchanged, got status=%s rules=%+v", reloadedDrawn.Status, reloadedDrawn.Rules.V)
	}

	// 2. Campeonato em draft: combinação inválida também rejeitada sem alterar o banco.
	draftChamp := httpMustStoreChampionship(t, client, &user, map[string]any{
		"name":                 "Copa Regras Draft",
		"city":                 "Campinas",
		"groups_count":         2,
		"qualifiers_per_group": 2,
	})
	draftRef := fmt.Sprintf("/campeonatos/%d", draftChamp.ID)
	draftRulesURL := fmt.Sprintf("/campeonatos/%d/regras", draftChamp.ID)

	client.ActingAs(&user).
		From(draftRef).
		Patch(draftRulesURL, url.Values{
			"groups_count":         {"8"},
			"qualifiers_per_group": {"8"},
		}).
		AssertRedirectBackWithErrors("championship").
		AssertInvalidMessage("championship", wantValidateMsg)

	reloadedDraft, err := tenancy.FindByID[models.Championship](ctx, draftChamp.ID)
	if err != nil {
		t.Fatalf("reload draftChamp: %v", err)
	}
	if reloadedDraft.Rules.V.GroupsCount != 2 || reloadedDraft.Rules.V.QualifiersPerGroup != 2 {
		t.Fatalf("expected draftChamp rules unchanged, got %+v", reloadedDraft.Rules.V)
	}
}

// Anti-mutant B09: ApplyTo deve aplicar points_win no PATCH de regras, persistindo no banco e refletindo nas props do Show.
func TestChampionshipHttpUpdateRulesPersistsPointsWinAndReflectsInShow(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	ctx := client.ActingAs(&user).Context()

	champ := httpMustStoreChampionship(t, client, &user, map[string]any{
		"name": "Copa Pontos Vitória",
		"city": "Belo Horizonte",
	})
	if champ.Rules.V.PointsWin != 3 {
		t.Fatalf("expected default points_win=3, got %d", champ.Rules.V.PointsWin)
	}

	referer := fmt.Sprintf("/campeonatos/%d", champ.ID)
	rulesURL := fmt.Sprintf("/campeonatos/%d/regras", champ.ID)

	// 1. Form PATCH alterando points_win para 5 -> 302, persistido no banco e refletido no Show.
	client.ActingAs(&user).
		From(referer).
		Patch(rulesURL, url.Values{"points_win": {"5"}}).
		AssertRedirect(referer).
		AssertValid()

	reloaded, err := tenancy.FindByID[models.Championship](ctx, champ.ID)
	if err != nil {
		t.Fatalf("reload championship: %v", err)
	}
	if reloaded.Rules.V.PointsWin != 5 {
		t.Fatalf("expected persisted points_win=5, got %d", reloaded.Rules.V.PointsWin)
	}
	if reloaded.Rules.V.PointsDraw != 1 || reloaded.Rules.V.GroupsCount != 2 {
		t.Fatalf("unexpected side effect on other rules: %+v", reloaded.Rules.V)
	}

	client.ActingAs(&user).
		Get(referer).
		AssertOK().
		AssertInertia("championships/Show").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Equals("championship.rules.points_win", 5)
		})

	// 2. Inertia PATCH JSON alterando points_win para 7 -> 302, persistido e refletido no Show.
	client.ActingAs(&user).
		From(referer).
		WithHeader("X-Inertia", "true").
		PatchJSON(rulesURL, map[string]any{"points_win": 7}).
		AssertRedirect(referer).
		AssertValid()

	reloaded, err = tenancy.FindByID[models.Championship](ctx, champ.ID)
	if err != nil {
		t.Fatalf("reload championship after second patch: %v", err)
	}
	if reloaded.Rules.V.PointsWin != 7 {
		t.Fatalf("expected persisted points_win=7, got %d", reloaded.Rules.V.PointsWin)
	}

	client.ActingAs(&user).
		Get(referer).
		AssertOK().
		AssertInertia("championships/Show").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Equals("championship.rules.points_win", 7)
		})
}
