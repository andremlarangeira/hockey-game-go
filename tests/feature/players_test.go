package feature_test

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/numeric"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/rules"
	"app/tenancy"
	"app/tests"
)

func minimalGIFBytes() []byte {
	return []byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\xff\xff\xff\x00\x00\x00!\xf9\x04\x01\x00\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;")
}

func oversizedPNGFile(field, name string) webtest.File {
	base := webtest.FakeImage(field, name, 10, 10)
	padding := make([]byte, (4097*1024)-len(base.Content))
	base.Content = append(base.Content, padding...)
	return base
}

func TestPlayerCreateEditAndValidateHalfStar(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	team := client.Create(factories.User)

	client.ActingAs(&team).
		From("/jogadores").
		Upload("/jogadores", url.Values{
			"name":          {"Camisa Dez"},
			"jersey_number": {"10"},
			"level":         {"4.5"},
			"present":       {"true"},
		}, webtest.FakeImage("photo", "../../evil-dez.png", 32, 32)).
		AssertRedirect("/jogadores")

	ctx := client.ActingAs(&team).Context()
	loaded, err := tenancy.Query[models.Player](ctx, nil).Get(ctx)
	if err != nil || len(loaded) != 1 {
		t.Fatalf("load created player: len=%d err=%v", len(loaded), err)
	}
	player := loaded[0]
	if player.Level.Float64() != 4.5 || player.PhotoPath == nil || *player.PhotoPath == "" {
		t.Fatalf("unexpected player after create: %+v", player)
	}
	if strings.Contains(*player.PhotoPath, "evil-dez") || strings.Contains(*player.PhotoPath, "..") {
		t.Fatalf("client filename leaked into stored photo_path: %q", *player.PhotoPath)
	}
	client.Disk("public").AssertExists(*player.PhotoPath)

	client.ActingAs(&team).
		From("/jogadores").
		Patch(fmt.Sprintf("/jogadores/%d", player.ID), url.Values{
			"name":          {"Camisa Onze"},
			"jersey_number": {"12"},
			"level":         {"3.5"},
			"present":       {"false"},
		}).
		AssertRedirect("/jogadores").
		AssertValid()

	updated, err := tenancy.FindByID[models.Player](ctx, player.ID)
	if err != nil {
		t.Fatalf("reload updated player: %v", err)
	}
	if updated.Name != "Camisa Onze" || updated.JerseyNumber != 12 || updated.Level.Float64() != 3.5 || updated.Present {
		t.Fatalf("unexpected updated player: %+v", updated)
	}

	// Duplicate jersey number and non-0.5 step level must fail with pt-BR messages.
	client.ActingAs(&team).
		From("/jogadores").
		Post("/jogadores", url.Values{
			"name":          {"Repetido"},
			"jersey_number": {"12"},
			"level":         {"4.1"},
			"present":       {"true"},
		}).
		AssertInvalid("jersey_number", "level").
		AssertInvalidMessage("jersey_number", rules.PlayerJerseyUniqueMessage).
		AssertInvalidMessage("level", "múltiplo")
}

func TestPlayerLevelBelowOneAndOutOfRangeFail(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)

	client.ActingAs(&team).
		PostJSON("/jogadores", map[string]any{
			"name":          "Nível Baixo",
			"jersey_number": 5,
			"level":         0.5,
			"present":       true,
		}).
		AssertUnprocessable().
		AssertInvalid("level").
		AssertInvalidMessage("level", "entre")

	client.ActingAs(&team).
		PostJSON("/jogadores", map[string]any{
			"name":          "Nível Alto",
			"jersey_number": 6,
			"level":         5.5,
			"present":       true,
		}).
		AssertUnprocessable().
		AssertInvalid("level")
}

func TestPlayerMissingPresentRejectedWith422OnStoreAndUpdate(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	existing := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Presente Intacto"
		p.JerseyNumber = 15
		p.Present = true
	})

	client.ActingAs(&team).
		PostJSON("/jogadores", map[string]any{
			"name":          "Sem Presença",
			"jersey_number": 88,
			"level":         3.0,
		}).
		AssertUnprocessable().
		AssertInvalid("present")

	client.ActingAs(&team).
		PatchJSON(fmt.Sprintf("/jogadores/%d", existing.ID), map[string]any{
			"name":          "Editado Sem Presença",
			"jersey_number": 15,
			"level":         3.0,
		}).
		AssertUnprocessable().
		AssertInvalid("present")

	ctx := client.ActingAs(&team).Context()
	players, err := tenancy.Query[models.Player](ctx, nil).Get(ctx)
	if err != nil || len(players) != 1 {
		t.Fatalf("expected only original player in DB, got len=%d err=%v", len(players), err)
	}
	if players[0].Name != "Presente Intacto" || !players[0].Present {
		t.Fatalf("existing player mutated after 422 update: %+v", players[0])
	}
}

func TestPlayerAddReplaceAndRemovePhoto(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	team := client.Create(factories.User)
	ctx := client.ActingAs(&team).Context()

	client.ActingAs(&team).
		From("/jogadores").
		Post("/jogadores", url.Values{
			"name":          {"Sem Foto"},
			"jersey_number": {"7"},
			"level":         {"3.5"},
			"present":       {"true"},
		}).
		AssertRedirect("/jogadores")

	players, _ := tenancy.Query[models.Player](ctx, nil).Get(ctx)
	player := players[0]
	if player.PhotoPath != nil {
		t.Fatalf("expected nil photo_path initially, got %v", *player.PhotoPath)
	}

	// Upload initial photo on update using multipart _method=patch before file.
	client.ActingAs(&team).
		From("/jogadores").
		Upload(fmt.Sprintf("/jogadores/%d", player.ID), url.Values{
			"_method":       {"patch"},
			"name":          {"Com Foto Agora"},
			"jersey_number": {"7"},
			"level":         {"3.5"},
			"present":       {"true"},
		}, webtest.FakeImage("photo", "sete.png", 32, 32)).
		AssertRedirect("/jogadores").
		AssertValid()

	p1, _ := tenancy.FindByID[models.Player](ctx, player.ID)
	if p1.PhotoPath == nil || *p1.PhotoPath == "" {
		t.Fatal("expected photo_path after upload")
	}
	firstPath := *p1.PhotoPath
	client.Disk("public").AssertExists(firstPath)

	// Replace photo deletes old file.
	client.ActingAs(&team).
		From("/jogadores").
		Upload(fmt.Sprintf("/jogadores/%d", player.ID), url.Values{
			"_method":       {"patch"},
			"name":          {"Com Foto Nova"},
			"jersey_number": {"7"},
			"level":         {"3.5"},
			"present":       {"true"},
		}, webtest.FakeImage("photo", "sete-nova.png", 40, 40)).
		AssertRedirect("/jogadores").
		AssertValid()

	p2, _ := tenancy.FindByID[models.Player](ctx, player.ID)
	if p2.PhotoPath == nil || *p2.PhotoPath == firstPath {
		t.Fatalf("expected new photo_path, got %v", p2.PhotoPath)
	}
	secondPath := *p2.PhotoPath
	client.Disk("public").AssertMissing(firstPath)
	client.Disk("public").AssertExists(secondPath)

	// Remove photo deletes file and sets photo_path to nil.
	client.ActingAs(&team).
		From("/jogadores").
		Patch(fmt.Sprintf("/jogadores/%d", player.ID), url.Values{
			"name":          {"Sem Foto De Novo"},
			"jersey_number": {"7"},
			"level":         {"3.5"},
			"present":       {"true"},
			"remove_photo":  {"true"},
		}).
		AssertRedirect("/jogadores").
		AssertValid()

	p3, _ := tenancy.FindByID[models.Player](ctx, player.ID)
	if p3.PhotoPath != nil {
		t.Fatalf("expected nil photo_path after remove_photo, got %v", *p3.PhotoPath)
	}
	client.Disk("public").AssertMissing(secondPath)
}

func TestPlayerArchiveWithoutPhotoSucceeds(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	team := client.Create(factories.User)
	ctx := client.ActingAs(&team).Context()

	client.ActingAs(&team).
		From("/jogadores").
		Post("/jogadores", url.Values{
			"name":          {"Para Remover"},
			"jersey_number": {"19"},
			"level":         {"3.0"},
			"present":       {"true"},
		}).
		AssertRedirect("/jogadores")

	players, _ := tenancy.Query[models.Player](ctx, nil).Get(ctx)
	player := players[0]

	client.ActingAs(&team).
		From("/jogadores").
		Delete(fmt.Sprintf("/jogadores/%d", player.ID)).
		AssertRedirect("/jogadores").
		AssertValid().
		AssertSessionHas("success", rules.PlayerArchivedMessage)

	reloaded, _ := tenancy.FindByID[models.Player](ctx, player.ID)
	if reloaded.ArchivedAt == nil || reloaded.Present {
		t.Fatalf("expected archived_at set and present=false, got %+v", reloaded)
	}
	active, _ := tenancy.Query[models.Player](ctx, tenancy.ActivePlayers).Get(ctx)
	if len(active) != 0 {
		t.Fatalf("expected 0 active players, got %d", len(active))
	}
}

func TestPlayerArchivePreservesPhotoAndAllowsRestore(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	team := client.Create(factories.User)
	ctx := client.ActingAs(&team).Context()

	client.ActingAs(&team).
		From("/jogadores").
		Upload("/jogadores", url.Values{
			"name":          {"Goleiro Histórico"},
			"jersey_number": {"1"},
			"level":         {"4.0"},
			"present":       {"true"},
		}, webtest.FakeImage("photo", "goleiro.png", 32, 32)).
		AssertRedirect("/jogadores")

	players, _ := tenancy.Query[models.Player](ctx, nil).Get(ctx)
	player := players[0]
	photoPath := *player.PhotoPath
	client.Disk("public").AssertExists(photoPath)

	client.ActingAs(&team).
		From("/jogadores").
		Delete(fmt.Sprintf("/jogadores/%d", player.ID)).
		AssertRedirect("/jogadores").
		AssertSessionHas("success", rules.PlayerArchivedMessage)

	archived, _ := tenancy.FindByID[models.Player](ctx, player.ID)
	if !archived.IsArchived() || archived.Present || archived.PhotoPath == nil || *archived.PhotoPath != photoPath {
		t.Fatalf("unexpected archived player: %+v", archived)
	}
	client.Disk("public").AssertExists(photoPath)

	client.ActingAs(&team).
		Get("/jogadores").
		AssertOK().
		AssertInertia("players/Index").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("players", 0).
				Count("archivedPlayers", 1).
				Equals("archivedPlayers.0.id", player.ID).
				Equals("presentCount", 0).
				Etc()
		})

	client.ActingAs(&team).
		From("/jogadores").
		Patch(fmt.Sprintf("/jogadores/%d/restaurar", player.ID), nil).
		AssertRedirect("/jogadores").
		AssertSessionHas("success", rules.PlayerRestoredMessage)

	restored, _ := tenancy.FindByID[models.Player](ctx, player.ID)
	if restored.IsArchived() {
		t.Fatal("expected player to be restored")
	}
	client.Disk("public").AssertExists(photoPath)

	client.ActingAs(&team).
		Get("/jogadores").
		AssertOK().
		AssertInertia("players/Index").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("players", 1).
				Equals("players.0.id", player.ID).
				Count("archivedPlayers", 0).
				Etc()
		})
}

func TestArchivedPlayerIsIgnoredByPresenceAndSync(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	active := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Ativo"
		p.JerseyNumber = 10
		p.Present = true
	})
	archived := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Veterano Arquivado"
		p.JerseyNumber = 99
		p.Present = true
	})

	client.ActingAs(&team).
		From("/jogadores").
		Patch(fmt.Sprintf("/jogadores/%d/arquivar", archived.ID), nil).
		AssertRedirect("/jogadores")

	ctx := client.ActingAs(&team).Context()
	reloadedArchived, _ := tenancy.FindByID[models.Player](ctx, archived.ID)
	if !reloadedArchived.IsArchived() || reloadedArchived.Present {
		t.Fatalf("expected archived player with present=false, got %+v", reloadedArchived)
	}

	client.ActingAs(&team).From("/jogadores").Post("/presenca", url.Values{"present": {"false"}}).AssertRedirect("/jogadores")
	client.ActingAs(&team).From("/jogadores").Post("/presenca", url.Values{"present": {"true"}}).AssertRedirect("/jogadores")
	client.ActingAs(&team).From("/jogadores").Patch(fmt.Sprintf("/jogadores/%d/presenca", archived.ID), url.Values{"present": {"true"}}).AssertRedirect("/jogadores")
	client.ActingAs(&team).
		PostJSON("/jogadores/presenca/sincronizar", map[string]any{
			"changes": []map[string]any{
				{
					"player_id":  archived.ID,
					"present":    true,
					"changed_at": client.Now().Add(time.Minute).UTC().Format(time.RFC3339),
				},
			},
		}).
		AssertOK().
		AssertExactJSON(map[string]any{
			"applied":   []any{},
			"processed": []any{},
		})

	reloadedActive, _ := tenancy.FindByID[models.Player](ctx, active.ID)
	reloadedArchived, _ = tenancy.FindByID[models.Player](ctx, archived.ID)
	if !reloadedActive.Present || reloadedArchived.Present {
		t.Fatalf("active=%v archived=%v, want active=true archived=false", reloadedActive.Present, reloadedArchived.Present)
	}
}

func TestPlayerMassAndIndividualPresenceOnlyAffectOwnTeam(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	player := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.JerseyNumber = 10
		p.Present = true
	})
	other := client.Create(factories.User)
	otherPlayer := client.Create(factories.Player.For(other, "user"), func(p *models.Player) {
		p.JerseyNumber = 10
		p.Present = true
	})

	client.ActingAs(&team).From("/jogadores").Post("/presenca", url.Values{"present": {"false"}}).AssertRedirect("/jogadores")

	ctxA := client.ActingAs(&team).Context()
	ctxB := client.ActingAs(&other).Context()
	mine, _ := tenancy.FindByID[models.Player](ctxA, player.ID)
	theirs, _ := tenancy.FindByID[models.Player](ctxB, otherPlayer.ID)
	if mine.Present || !theirs.Present {
		t.Fatalf("mine.Present=%v theirs.Present=%v, want false/true", mine.Present, theirs.Present)
	}

	client.ActingAs(&team).From("/jogadores").Patch(fmt.Sprintf("/jogadores/%d/presenca", player.ID), url.Values{"present": {"true"}}).AssertRedirect("/jogadores")
	mine, _ = tenancy.FindByID[models.Player](ctxA, player.ID)
	if !mine.Present {
		t.Fatal("expected individual presence patch to mark player present")
	}
}

func TestPlayerSyncPresenceLastWriteWinsAndIdempotent(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	other := client.Create(factories.User)
	now := client.Now().UTC()
	newer := now.Add(time.Minute)

	player := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.JerseyNumber = 10
		p.Present = true
		p.PresenceChangedAt = &newer
	})
	otherPlayer := client.Create(factories.Player.For(other, "user"), func(p *models.Player) {
		p.JerseyNumber = 10
		p.Present = true
	})

	// Older change for own player + change for other team's player.
	client.ActingAs(&team).
		PostJSON("/jogadores/presenca/sincronizar", map[string]any{
			"changes": []map[string]any{
				{"player_id": player.ID, "present": false, "changed_at": now.Add(-time.Minute).Format(time.RFC3339)},
				{"player_id": otherPlayer.ID, "present": false, "changed_at": now.Add(2 * time.Minute).Format(time.RFC3339)},
			},
		}).
		AssertOK().
		AssertExactJSON(map[string]any{
			"applied":   []any{},
			"processed": []any{player.ID},
		})

	ctxA := client.ActingAs(&team).Context()
	ctxB := client.ActingAs(&other).Context()
	mine, _ := tenancy.FindByID[models.Player](ctxA, player.ID)
	theirs, _ := tenancy.FindByID[models.Player](ctxB, otherPlayer.ID)
	if !mine.Present || !theirs.Present {
		t.Fatalf("expected neither player changed, got mine=%v theirs=%v", mine.Present, theirs.Present)
	}

	// Newer change applies; repeating same timestamp is idempotent (not re-applied).
	t2 := now.Add(2 * time.Minute).Format(time.RFC3339)
	client.ActingAs(&team).
		PostJSON("/jogadores/presenca/sincronizar", map[string]any{
			"changes": []map[string]any{
				{"player_id": player.ID, "present": false, "changed_at": t2},
			},
		}).
		AssertOK().
		AssertExactJSON(map[string]any{
			"applied":   []any{player.ID},
			"processed": []any{player.ID},
		})

	mine, _ = tenancy.FindByID[models.Player](ctxA, player.ID)
	if mine.Present {
		t.Fatal("expected player to be marked absent")
	}

	client.ActingAs(&team).
		PostJSON("/jogadores/presenca/sincronizar", map[string]any{
			"changes": []map[string]any{
				{"player_id": player.ID, "present": true, "changed_at": t2},
			},
		}).
		AssertOK().
		AssertExactJSON(map[string]any{
			"applied":   []any{},
			"processed": []any{player.ID},
		})

	// Out-of-order batch: newer arrives first, older arrives second -> newer wins!
	t4 := now.Add(4 * time.Minute).Format(time.RFC3339)
	t3 := now.Add(3 * time.Minute).Format(time.RFC3339)
	client.ActingAs(&team).
		PostJSON("/jogadores/presenca/sincronizar", map[string]any{
			"changes": []map[string]any{
				{"player_id": player.ID, "present": true, "changed_at": t4},
				{"player_id": player.ID, "present": false, "changed_at": t3},
			},
		}).
		AssertOK().
		AssertExactJSON(map[string]any{
			"applied":   []any{player.ID},
			"processed": []any{player.ID, player.ID},
		})

	mine, _ = tenancy.FindByID[models.Player](ctxA, player.ID)
	if !mine.Present {
		t.Fatal("expected newer timestamp (t4) to win over out-of-order older (t3)")
	}
}

func TestPlayerUploadsRejectInvalidTypesAndOversizedFiles(t *testing.T) {
	cases := []struct {
		name string
		file webtest.File
	}{
		{
			name: "disguised php script",
			file: webtest.File{Field: "photo", Name: "foto.php", Content: []byte("<?php echo 1; ?>")},
		},
		{
			name: "plain text disguised as png",
			file: webtest.File{Field: "photo", Name: "evil.png", Content: []byte("not really a png")},
		},
		{
			name: "gif rejected by mimes",
			file: webtest.File{Field: "photo", Name: "anim.gif", Content: minimalGIFBytes()},
		},
		{
			name: "oversized png over 4096 KB",
			file: oversizedPNGFile("photo", "huge.png"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := tests.New(t, laraveltest.FakeDisk("public"))
			team := client.Create(factories.User)

			client.ActingAs(&team).
				From("/jogadores").
				Upload("/jogadores", url.Values{
					"name":          {"Foto Inválida"},
					"jersey_number": {"3"},
					"level":         {"3"},
					"present":       {"true"},
				}, tc.file).
				AssertRedirectBackWithErrors("photo")
		})
	}
}

func TestPlayersIndexInertiaPropsContractMatchesFrontendTypes(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	team := client.Create(factories.User)

	photo := fmt.Sprintf("jogadores/%d/sample.png", team.ID)
	p1 := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "Bruno"
		p.JerseyNumber = 7
		p.Level = numeric.MustParse("4.5")
		p.Present = true
		p.PhotoPath = &photo
	})
	p2 := client.Create(factories.Player.For(team, "user"), func(p *models.Player) {
		p.Name = "André"
		p.JerseyNumber = 10
		p.Level = numeric.MustParse("3.0")
		p.Present = false
	})
	p3 := client.Create(factories.Player.For(team, "user").State(factories.ArchivedPlayer), func(p *models.Player) {
		p.Name = "Zeca Arquivado"
		p.JerseyNumber = 99
		p.Level = numeric.MustParse("2.5")
		p.Present = false
	})

	html := client.ActingAs(&team).Get("/jogadores").AssertOK().AssertInertia("players/Index")
	matches := inertiaDataPageRe.FindStringSubmatch(html.Body)
	if len(matches) != 2 {
		t.Fatal("missing Inertia data-page script")
	}
	var payload struct {
		Props struct {
			PresentCount    int              `json:"presentCount"`
			Players         []map[string]any `json:"players"`
			ArchivedPlayers []map[string]any `json:"archivedPlayers"`
		} `json:"props"`
	}
	if err := json.Unmarshal([]byte(matches[1]), &payload); err != nil {
		t.Fatalf("decode inertia payload: %v", err)
	}

	if payload.Props.PresentCount != 1 {
		t.Fatalf("presentCount=%d, want 1", payload.Props.PresentCount)
	}
	if len(payload.Props.Players) != 2 || len(payload.Props.ArchivedPlayers) != 1 {
		t.Fatalf("unexpected counts: active=%d archived=%d", len(payload.Props.Players), len(payload.Props.ArchivedPlayers))
	}
	// Ordered by name: André (#10) then Bruno (#7).
	if int64(payload.Props.Players[0]["id"].(float64)) != p2.ID || int64(payload.Props.Players[1]["id"].(float64)) != p1.ID {
		t.Fatalf("expected active players ordered by name (André, Bruno), got %+v", payload.Props.Players)
	}
	if int64(payload.Props.ArchivedPlayers[0]["id"].(float64)) != p3.ID {
		t.Fatalf("expected archived player %d, got %+v", p3.ID, payload.Props.ArchivedPlayers)
	}

	// Verify level is a JSON number (float64) and stats/photo_url are present, while public_token_* are hidden.
	bruno := payload.Props.Players[1]
	lvl, ok := bruno["level"].(float64)
	if !ok || lvl != 4.5 {
		t.Fatalf("expected bruno.level to be numeric 4.5, got %T (%v)", bruno["level"], bruno["level"])
	}
	if photoURL, _ := bruno["photo_url"].(string); !strings.Contains(photoURL, "/storage/"+photo) {
		t.Fatalf("unexpected bruno.photo_url: %v", bruno["photo_url"])
	}
	if stats, ok := bruno["stats"].(map[string]any); !ok || len(stats) != 3 {
		t.Fatalf("expected bruno.stats object with goals/assists/games, got %T (%v)", bruno["stats"], bruno["stats"])
	}
	for _, hidden := range []string{"public_token", "public_token_hash", "public_token_enc", "public_enabled_at"} {
		if _, exists := bruno[hidden]; exists {
			t.Fatalf("hidden column %q leaked in player JSON", hidden)
		}
	}
}
