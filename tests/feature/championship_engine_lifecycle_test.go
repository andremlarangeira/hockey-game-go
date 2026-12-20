package feature_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"uuid"

	domain "app/championships"
	"app/database/factories"
	"app/models"
	svc "app/services/championships"
	"app/tenancy"
	"app/tests"
)

func testPNGBytes() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.SetRGBA(0, 0, color.RGBA{R: 0x16, G: 0x65, B: 0x34, A: 0xff})
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func testWEBPBytes() []byte {
	// Minimal valid 1x1 lossless VP8L WEBP image.
	return []byte{
		'R', 'I', 'F', 'F', 0x1a, 0x00, 0x00, 0x00,
		'W', 'E', 'B', 'P',
		'V', 'P', '8', 'L', 0x0d, 0x00, 0x00, 0x00,
		0x2f, 0x00, 0x00, 0x00, 0x10, 0x07, 0x10, 0x11,
		0x11, 0x88, 0x88, 0xfe, 0x07, 0x00,
	}
}

func assertDomainErrorKind(t *testing.T, err error, sentinel error, contains string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error (%v / %q), got nil", sentinel, contains)
	}
	if sentinel != nil && !errors.Is(err, sentinel) {
		t.Fatalf("expected error matching %v, got %T (%v)", sentinel, err, err)
	}
	if contains != "" && !strings.Contains(err.Error(), contains) {
		t.Fatalf("expected error containing %q, got %q", contains, err.Error())
	}
}

func mustEnrollTeamWithRoster(t *testing.T, ctx context.Context, engine *svc.Engine, champID int64, name string, pot *int) (models.ChampionshipTeam, []models.ChampionshipPlayer) {
	t.Helper()
	team, err := engine.EnrollTeam(ctx, champID, svc.EnrollTeamInput{
		Name:    name,
		SeedPot: pot,
	})
	if err != nil {
		t.Fatalf("enroll team %q: %v", name, err)
	}

	p1, err := engine.AddPlayer(ctx, champID, team.ID, svc.AddPlayerInput{
		Name:         name + " Atacante 1",
		JerseyNumber: 9,
		Position:     domain.PlayerPositionForward,
	})
	if err != nil {
		t.Fatalf("add player 1 for %q: %v", name, err)
	}
	p2, err := engine.AddPlayer(ctx, champID, team.ID, svc.AddPlayerInput{
		Name:         name + " Atacante 2",
		JerseyNumber: 10,
		Position:     domain.PlayerPositionForward,
	})
	if err != nil {
		t.Fatalf("add player 2 for %q: %v", name, err)
	}
	p3, err := engine.AddPlayer(ctx, champID, team.ID, svc.AddPlayerInput{
		Name:         name + " Defensor",
		JerseyNumber: 4,
		Position:     domain.PlayerPositionDefender,
	})
	if err != nil {
		t.Fatalf("add player 3 for %q: %v", name, err)
	}
	gk, err := engine.AddPlayer(ctx, champID, team.ID, svc.AddPlayerInput{
		Name:         name + " Goleiro",
		JerseyNumber: 1,
		Position:     domain.PlayerPositionGoalkeeper,
		IsGoalkeeper: true,
	})
	if err != nil {
		t.Fatalf("add goalkeeper for %q: %v", name, err)
	}
	return team, []models.ChampionshipPlayer{p1, p2, p3, gk}
}

func playQuickChampionshipGame(
	t *testing.T,
	ctx context.Context,
	engine *svc.Engine,
	champID int64,
	game models.ChampionshipGame,
	homeGoals int,
	awayGoals int,
	rosters map[int64][]models.ChampionshipPlayer,
) models.ChampionshipGame {
	t.Helper()
	if game.HomeTeamID == nil || game.AwayTeamID == nil {
		t.Fatalf("game %s missing home/away team", game.SlotKey)
	}

	startedAt := time.Date(2026, 11, 20, 14, 0, 0, 0, time.UTC)
	if _, err := engine.StartGame(ctx, champID, game.ID, &startedAt); err != nil {
		t.Fatalf("start game %s: %v", game.SlotKey, err)
	}

	homePlayers := rosters[*game.HomeTeamID]
	awayPlayers := rosters[*game.AwayTeamID]

	for i := range homeGoals {
		if _, err := engine.RecordGoal(ctx, champID, game.ID, svc.GoalInput{
			Side:             domain.TeamSideHome,
			ScorerID:         homePlayers[0].ID,
			AssistIDs:        []int64{homePlayers[1].ID},
			Period:           1,
			ElapsedSeconds:   10 + i*20,
			RemainingSeconds: 590 - i*20,
		}); err != nil {
			t.Fatalf("record home goal in %s: %v", game.SlotKey, err)
		}
	}

	for i := range awayGoals {
		if _, err := engine.RecordGoal(ctx, champID, game.ID, svc.GoalInput{
			Side:             domain.TeamSideAway,
			ScorerID:         awayPlayers[0].ID,
			Period:           1,
			ElapsedSeconds:   15 + i*20,
			RemainingSeconds: 585 - i*20,
		}); err != nil {
			t.Fatalf("record away goal in %s: %v", game.SlotKey, err)
		}
	}

	finishedAt := time.Date(2026, 11, 20, 14, 30, 0, 0, time.UTC)
	finished, err := engine.FinishGame(ctx, champID, game.ID, &finishedAt)
	if err != nil {
		t.Fatalf("finish game %s: %v", game.SlotKey, err)
	}
	return finished
}

func championshipAuditActions(t *testing.T, ctx context.Context, champID int64) []string {
	t.Helper()
	logs, err := tenancy.Query[models.ChampionshipAuditLog](ctx, func(q *tenancy.Filter[models.ChampionshipAuditLog]) *tenancy.Filter[models.ChampionshipAuditLog] {
		return q.WhereEq("championship_id", champID)
	}).OrderBy("id").Get(ctx)
	if err != nil {
		t.Fatalf("load audit logs: %v", err)
	}
	actions := make([]string, len(logs))
	for i, l := range logs {
		actions[i] = l.Action
	}
	return actions
}

func championshipGameBySlotKey(t *testing.T, ctx context.Context, champID int64, slotKey string) models.ChampionshipGame {
	t.Helper()
	rows, err := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champID).WhereEq("slot_key", slotKey)
	}).Limit(1).Get(ctx)
	if err != nil {
		t.Fatalf("query slot %q: %v", slotKey, err)
	}
	if len(rows) == 0 {
		t.Fatalf("slot %q not found", slotKey)
	}
	return rows[0]
}

// Port of PHP TournamentEngineLifecycleTest:
// test('cria campeonato, atualiza detalhes e trava edição de regras após o sorteio dos grupos')
func TestChampionshipEngineCreateUpdateDetailsAndLockRulesAfterDraw(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	ctx := client.ActingAs(&owner).Context()
	engine := svc.New()

	startsOn := date.Of(time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC))
	endsOn := date.Of(time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC))
	venue := "Ginásio Central"

	champ, err := engine.CreateChampionship(ctx, svc.CreateChampionshipInput{
		Name:     "Copa Sul Brasileira",
		City:     "Curitiba",
		Venue:    &venue,
		StartsOn: &startsOn,
		EndsOn:   &endsOn,
	})
	if err != nil {
		t.Fatalf("create championship: %v", err)
	}

	if champ.Status != domain.ChampionshipStatusDraft {
		t.Fatalf("expected status draft, got %q", champ.Status)
	}
	if champ.Rules.V.GroupsCount != 2 || champ.Rules.V.QualifiersPerGroup != 2 || !champ.Rules.V.HasThirdPlaceMatch {
		t.Fatalf("unexpected default rules: %+v", champ.Rules.V)
	}

	newVenue := "Arena Maracanãzinho"
	updated, err := engine.UpdateDetails(ctx, champ.ID, svc.UpdateDetailsInput{
		Name:  "Copa Nacional",
		City:  "Rio de Janeiro",
		Venue: &newVenue,
	})
	if err != nil {
		t.Fatalf("update details: %v", err)
	}
	if updated.Name != "Copa Nacional" || updated.City != "Rio de Janeiro" || updated.Venue == nil || *updated.Venue != newVenue {
		t.Fatalf("unexpected updated details: %+v", updated)
	}

	customRules := domain.DefaultRules()
	customRules.GroupsCount = 1
	customRules.QualifiersPerGroup = 2
	customRules.HasThirdPlaceMatch = false
	customRules.PointsWin = 2

	updated, err = engine.UpdateRules(ctx, champ.ID, customRules)
	if err != nil {
		t.Fatalf("update rules before draw: %v", err)
	}
	if updated.Rules.V.GroupsCount != 1 || updated.Rules.V.PointsWin != 2 {
		t.Fatalf("expected updated rules, got %+v", updated.Rules.V)
	}

	for _, name := range []string{"Alpha", "Beta"} {
		if _, err := engine.EnrollTeam(ctx, champ.ID, svc.EnrollTeamInput{Name: name}); err != nil {
			t.Fatalf("enroll %s: %v", name, err)
		}
	}

	if _, err := engine.DrawGroups(ctx, champ.ID, svc.DrawGroupsInput{}); err != nil {
		t.Fatalf("draw groups: %v", err)
	}

	nextRules := domain.DefaultRules()
	nextRules.GroupsCount = 2
	_, err = engine.UpdateRules(ctx, champ.ID, nextRules)
	assertDomainErrorKind(t, err, domain.ErrDomainRule, "As regras do campeonato estão travadas e só podem ser editadas antes do sorteio dos grupos.")
}

// Port of PHP TournamentEngineLifecycleTest:
// test('gerencia inscrição, atualização e remoção de equipes com upload de escudo raster, exclusão do antigo e rejeição de SVG')
func TestChampionshipEngineTeamLogoLifecycleAndRemovalLock(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	owner := client.Create(factories.User)
	ctx := client.ActingAs(&owner).Context()
	engine := svc.New()

	champ, err := engine.CreateChampionship(ctx, svc.CreateChampionshipInput{
		Name: "Copa Escudos",
		City: "Porto Alegre",
	})
	if err != nil {
		t.Fatalf("create championship: %v", err)
	}

	teamA, err := engine.EnrollTeam(ctx, champ.ID, svc.EnrollTeamInput{
		Name:           "Galo Inline",
		PrimaryColor:   "#112233",
		SecondaryColor: "#fafafa",
		Logo: &svc.LogoUpload{
			Filename:    "galo.png",
			ContentType: "image/png",
			Data:        testPNGBytes(),
		},
	})
	if err != nil {
		t.Fatalf("enroll teamA with png: %v", err)
	}
	if teamA.LogoPath == nil || *teamA.LogoPath == "" {
		t.Fatalf("expected logo path to be set")
	}
	oldLogo := *teamA.LogoPath
	client.Disk("public").AssertExists(oldLogo)

	// Replacing raster logo deletes old file and stores new WEBP logo.
	updatedTeam, err := engine.UpdateTeam(ctx, champ.ID, teamA.ID, svc.UpdateTeamInput{
		Logo: &svc.LogoUpload{
			Filename:    "galo-novo.webp",
			ContentType: "image/webp",
			Data:        testWEBPBytes(),
		},
	})
	if err != nil {
		t.Fatalf("update team logo with webp: %v", err)
	}
	if updatedTeam.LogoPath == nil || *updatedTeam.LogoPath == "" || *updatedTeam.LogoPath == oldLogo {
		t.Fatalf("expected replaced logo path, got %v", updatedTeam.LogoPath)
	}
	currentLogo := *updatedTeam.LogoPath
	client.Disk("public").AssertMissing(oldLogo)
	client.Disk("public").AssertExists(currentLogo)

	// SVG uploads must be rejected cleanly without mutating team.
	_, err = engine.UpdateTeam(ctx, champ.ID, teamA.ID, svc.UpdateTeamInput{
		Logo: &svc.LogoUpload{
			Filename:    "evil.svg",
			ContentType: "image/svg+xml",
			Data:        []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`),
		},
	})
	assertDomainErrorKind(t, err, domain.ErrInvalidInput, "SVG")
	client.Disk("public").AssertExists(currentLogo)

	// Removable team in draft deletes team and cleans up its logo file.
	tempTeam, err := engine.EnrollTeam(ctx, champ.ID, svc.EnrollTeamInput{
		Name: "Temporário",
		Logo: &svc.LogoUpload{
			Filename:    "temp.png",
			ContentType: "image/png",
			Data:        testPNGBytes(),
		},
	})
	if err != nil {
		t.Fatalf("enroll tempTeam: %v", err)
	}
	tempLogo := *tempTeam.LogoPath
	client.Disk("public").AssertExists(tempLogo)

	if err := engine.RemoveTeam(ctx, champ.ID, tempTeam.ID); err != nil {
		t.Fatalf("remove tempTeam before draw: %v", err)
	}
	client.Disk("public").AssertMissing(tempLogo)

	// Enroll 3 more teams (total 4 for default 2x2 groups) and draw groups.
	for _, name := range []string{"Time 2", "Time 3", "Time 4"} {
		if _, err := engine.EnrollTeam(ctx, champ.ID, svc.EnrollTeamInput{Name: name}); err != nil {
			t.Fatalf("enroll %s: %v", name, err)
		}
	}
	if _, err := engine.DrawGroups(ctx, champ.ID, svc.DrawGroupsInput{}); err != nil {
		t.Fatalf("draw groups: %v", err)
	}

	err = engine.RemoveTeam(ctx, champ.ID, teamA.ID)
	assertDomainErrorKind(t, err, domain.ErrDomainRule, "Equipes não podem ser removidas após o sorteio dos grupos.")
	client.Disk("public").AssertExists(currentLogo)
}

// Port of PHP TournamentEngineLifecycleTest:
// test('gerencia elenco da equipe e bloqueia remoção de jogador com eventos ativos permitindo após soft delete')
func TestChampionshipEnginePlayerRosterAndActiveEventRemovalBlock(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	ctx := client.ActingAs(&owner).Context()
	engine := svc.New()

	rules := domain.DefaultRules()
	rules.GroupsCount = 1
	rules.QualifiersPerGroup = 2
	rules.AllowGroupOvertimeOrShootout = true

	champ, err := engine.CreateChampionship(ctx, svc.CreateChampionshipInput{
		Name:  "Copa Elenco",
		City:  "São Paulo",
		Rules: &rules,
	})
	if err != nil {
		t.Fatalf("create championship: %v", err)
	}

	team1, err := engine.EnrollTeam(ctx, champ.ID, svc.EnrollTeamInput{Name: "Lobos"})
	if err != nil {
		t.Fatalf("enroll team1: %v", err)
	}
	team2, err := engine.EnrollTeam(ctx, champ.ID, svc.EnrollTeamInput{Name: "Ursos"})
	if err != nil {
		t.Fatalf("enroll team2: %v", err)
	}

	scorer, err := engine.AddPlayer(ctx, champ.ID, team1.ID, svc.AddPlayerInput{
		Name:         "Gabriel Silva",
		JerseyNumber: 17,
		Position:     domain.PlayerPositionForward,
	})
	if err != nil {
		t.Fatalf("add scorer: %v", err)
	}

	updatedName := "Gabriel M. Silva"
	updatedPos := domain.PlayerPositionDefender
	scorer, err = engine.UpdatePlayer(ctx, champ.ID, team1.ID, scorer.ID, svc.UpdatePlayerInput{
		Name:     &updatedName,
		Position: &updatedPos,
	})
	if err != nil {
		t.Fatalf("update scorer: %v", err)
	}
	if scorer.Name != updatedName || scorer.Position != updatedPos {
		t.Fatalf("unexpected updated player: %+v", scorer)
	}

	if _, err := engine.AddPlayer(ctx, champ.ID, team2.ID, svc.AddPlayerInput{
		Name:         "Adversário 1",
		JerseyNumber: 9,
		Position:     domain.PlayerPositionForward,
	}); err != nil {
		t.Fatalf("add player team2: %v", err)
	}

	if _, err := engine.DrawGroups(ctx, champ.ID, svc.DrawGroupsInput{}); err != nil {
		t.Fatalf("draw groups: %v", err)
	}

	games, err := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID)
	}).Get(ctx)
	if err != nil || len(games) != 1 {
		t.Fatalf("expected 1 group game, got %d (err=%v)", len(games), err)
	}
	game := games[0]

	if _, err := engine.StartGame(ctx, champ.ID, game.ID, nil); err != nil {
		t.Fatalf("start game: %v", err)
	}

	goalSide := domain.TeamSideAway
	if game.HomeTeamID != nil && *game.HomeTeamID == team1.ID {
		goalSide = domain.TeamSideHome
	}

	ev, err := engine.RecordGoal(ctx, champ.ID, game.ID, svc.GoalInput{
		Side:             goalSide,
		ScorerID:         scorer.ID,
		Period:           1,
		ElapsedSeconds:   45,
		RemainingSeconds: 555,
	})
	if err != nil {
		t.Fatalf("record goal: %v", err)
	}

	// Player with active event cannot be removed.
	err = engine.RemovePlayer(ctx, champ.ID, team1.ID, scorer.ID)
	assertDomainErrorKind(t, err, domain.ErrDomainRule, "Não é possível remover um jogador")

	// Soft-deleting the event allows removing the player afterwards.
	reason := "Súmula corrigida"
	if err := engine.RemoveEvent(ctx, champ.ID, game.ID, ev.ID, &reason); err != nil {
		t.Fatalf("remove event: %v", err)
	}

	if err := engine.RemovePlayer(ctx, champ.ID, team1.ID, scorer.ID); err != nil {
		t.Fatalf("remove player after soft-deleted event: %v", err)
	}
}

// Port of PHP TournamentEngineLifecycleTest:
// test('sorteia grupos com potes, gera turno e returno sem duplicatas invertidas, mantém idempotência e bloqueia refazer após jogo iniciar')
func TestChampionshipEngineSeededDrawDoubleRoundRobinRedrawAndStartLock(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	ctx := client.ActingAs(&owner).Context()
	engine := svc.New().WithRandom(func(min, max int) int {
		return min
	})

	rules := domain.DefaultRules()
	rules.GroupsCount = 2
	rules.QualifiersPerGroup = 2
	rules.DoubleRoundRobin = true

	champ, err := engine.CreateChampionship(ctx, svc.CreateChampionshipInput{
		Name:  "Copa Potes & Returno",
		City:  "Curitiba",
		Rules: &rules,
	})
	if err != nil {
		t.Fatalf("create championship: %v", err)
	}

	pot1 := 1
	pot2 := 2
	t1, _ := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "Pot 1 A", &pot1)
	t2, _ := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "Pot 1 B", &pot1)
	_, _ = mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "Pot 2 C", &pot2)
	_, _ = mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "Pot 2 D", &pot2)

	champ, err = engine.DrawGroups(ctx, champ.ID, svc.DrawGroupsInput{})
	if err != nil {
		t.Fatalf("first drawGroups: %v", err)
	}
	if champ.Status != domain.ChampionshipStatusGroupStage {
		t.Fatalf("expected group_stage, got %q", champ.Status)
	}

	// Pot 1 teams must be separated into A and B.
	r1, err := tenancy.FindByID[models.ChampionshipTeam](ctx, t1.ID)
	if err != nil {
		t.Fatalf("reload t1: %v", err)
	}
	r2, err := tenancy.FindByID[models.ChampionshipTeam](ctx, t2.ID)
	if err != nil {
		t.Fatalf("reload t2: %v", err)
	}
	if r1.GroupCode == nil || r2.GroupCode == nil || *r1.GroupCode == *r2.GroupCode {
		t.Fatalf("expected pot 1 teams in separate groups, got %v and %v", r1.GroupCode, r2.GroupCode)
	}

	// 2 groups x 2 teams x 2 legs = 4 group games with canonical G-<group>-L<leg>-<min>-<max> slot keys.
	games1, err := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("phase", domain.GamePhaseGroup)
	}).OrderBy("id").Get(ctx)
	if err != nil || len(games1) != 4 {
		t.Fatalf("expected 4 double round-robin games, got %d (err=%v)", len(games1), err)
	}

	slotCounts := make(map[string]int, len(games1))
	for _, g := range games1 {
		slotCounts[g.SlotKey]++
		if !strings.HasPrefix(g.SlotKey, "G-") {
			t.Fatalf("expected G-* slot key, got %q", g.SlotKey)
		}
		if g.LegNumber < 1 || g.LegNumber > 2 {
			t.Fatalf("unexpected leg number %d", g.LegNumber)
		}
	}
	if len(slotCounts) != 4 {
		t.Fatalf("expected 4 unique slot keys, got %+v", slotCounts)
	}

	// Idempotent DrawGroups without redraw keeps exact same games and writes no duplicate audit log.
	if _, err := engine.DrawGroups(ctx, champ.ID, svc.DrawGroupsInput{}); err != nil {
		t.Fatalf("idempotent drawGroups: %v", err)
	}
	games2, _ := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID)
	}).OrderBy("id").Get(ctx)
	if len(games2) != 4 || games2[0].ID != games1[0].ID {
		t.Fatalf("expected idempotent drawGroups to keep exact same games")
	}

	// Redraw succeeds when no game has started and appends groups_redrawn audit.
	if _, err := engine.DrawGroups(ctx, champ.ID, svc.DrawGroupsInput{
		Redraw: true,
		Reason: "Refazer sorteio ao vivo",
	}); err != nil {
		t.Fatalf("redraw groups: %v", err)
	}
	actions := championshipAuditActions(t, ctx, champ.ID)
	if !slices.Equal(actions, []string{"groups_drawn", "groups_redrawn"}) {
		t.Fatalf("expected audit actions [groups_drawn groups_redrawn], got %v", actions)
	}

	// Starting one game locks redraw.
	gamesAfterRedraw, _ := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID)
	}).OrderBy("id").Get(ctx)
	if _, err := engine.StartGame(ctx, champ.ID, gamesAfterRedraw[0].ID, nil); err != nil {
		t.Fatalf("start game: %v", err)
	}

	_, err = engine.DrawGroups(ctx, champ.ID, svc.DrawGroupsInput{
		Redraw: true,
		Reason: "Tentativa tardia",
	})
	assertDomainErrorKind(t, err, domain.ErrGroupDraw, "início dos jogos")
}

// Port of PHP TournamentEngineLifecycleTest:
// test('agenda, inicia partida, valida regras de gols e assistências, recalcula placar e audita remoção de evento')
func TestChampionshipEngineScheduleStartGoalValidationAndAuditEventRemoval(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	ctx := client.ActingAs(&owner).Context()
	engine := svc.New()

	rules := domain.DefaultRules()
	rules.GroupsCount = 1
	rules.QualifiersPerGroup = 2
	rules.AllowGroupOvertimeOrShootout = true
	rules.MaxAssistsPerGoal = 2
	rules.AllowGroupOvertimeOrShootout = false

	champ, err := engine.CreateChampionship(ctx, svc.CreateChampionshipInput{
		Name:  "Copa Súmula",
		City:  "Campinas",
		Rules: &rules,
	})
	if err != nil {
		t.Fatalf("create championship: %v", err)
	}

	team1, roster1 := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "Patinadores", nil)
	_, roster2 := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "Relâmpagos", nil)

	if _, err := engine.DrawGroups(ctx, champ.ID, svc.DrawGroupsInput{}); err != nil {
		t.Fatalf("draw groups: %v", err)
	}

	games, _ := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID)
	}).Get(ctx)
	game := games[0]

	scheduledAt := time.Date(2026, 11, 18, 19, 30, 0, 0, time.UTC)
	newVenue := "Rink Oeste"
	game, err = engine.ScheduleGame(ctx, champ.ID, game.ID, svc.ScheduleGameInput{
		Venue:       &newVenue,
		ScheduledAt: &scheduledAt,
	})
	if err != nil {
		t.Fatalf("schedule game: %v", err)
	}
	if game.Venue == nil || *game.Venue != newVenue || game.ScheduledAt == nil {
		t.Fatalf("unexpected scheduled game: %+v", game)
	}

	homeSide := domain.TeamSideHome
	homeRoster := roster1
	if game.HomeTeamID != nil && *game.HomeTeamID != team1.ID {
		homeRoster = roster2
	}

	// Goal before starting game fails.
	_, err = engine.RecordGoal(ctx, champ.ID, game.ID, svc.GoalInput{
		Side:     homeSide,
		ScorerID: homeRoster[0].ID,
		Period:   1,
	})
	assertDomainErrorKind(t, err, domain.ErrDomainRule, "ao vivo")

	game, err = engine.StartGame(ctx, champ.ID, game.ID, nil)
	if err != nil {
		t.Fatalf("start game: %v", err)
	}
	if game.Status != domain.GameStatusLive || game.StartedAt == nil {
		t.Fatalf("expected live game with started_at, got %+v", game)
	}

	// Self-assist fails.
	_, err = engine.RecordGoal(ctx, champ.ID, game.ID, svc.GoalInput{
		Side:      homeSide,
		ScorerID:  homeRoster[0].ID,
		AssistIDs: []int64{homeRoster[0].ID},
		Period:    1,
	})
	assertDomainErrorKind(t, err, domain.ErrInvalidInput, "próprio gol")

	// Exceeding MaxAssistsPerGoal fails.
	_, err = engine.RecordGoal(ctx, champ.ID, game.ID, svc.GoalInput{
		Side:      homeSide,
		ScorerID:  homeRoster[0].ID,
		AssistIDs: []int64{homeRoster[1].ID, homeRoster[2].ID, homeRoster[3].ID},
		Period:    1,
	})
	assertDomainErrorKind(t, err, domain.ErrDomainRule, "no máximo 2 assistência")

	// Overtime goal disallowed in group stage when AllowGroupOvertimeOrShootout=false.
	_, err = engine.RecordGoal(ctx, champ.ID, game.ID, svc.GoalInput{
		Side:     homeSide,
		ScorerID: homeRoster[0].ID,
		Period:   4,
		Overtime: true,
	})
	assertDomainErrorKind(t, err, domain.ErrDomainRule, "prorrogação na fase de grupos")

	// Valid goal increments home score.
	ev, err := engine.RecordGoal(ctx, champ.ID, game.ID, svc.GoalInput{
		Side:             homeSide,
		ScorerID:         homeRoster[0].ID,
		AssistIDs:        []int64{homeRoster[1].ID},
		Period:           1,
		ElapsedSeconds:   120,
		RemainingSeconds: 480,
	})
	if err != nil {
		t.Fatalf("record valid goal: %v", err)
	}

	reloadedGame, err := tenancy.FindByID[models.ChampionshipGame](ctx, game.ID)
	if err != nil {
		t.Fatalf("reload game: %v", err)
	}
	if reloadedGame.HomeRegularScore != 1 || reloadedGame.AwayRegularScore != 0 {
		t.Fatalf("expected score 1-0, got %d-%d", reloadedGame.HomeRegularScore, reloadedGame.AwayRegularScore)
	}

	// Removing event soft-deletes it, decrements score back to 0-0, and writes event_removed audit log.
	reason := "Impedimento na origem"
	if err := engine.RemoveEvent(ctx, champ.ID, game.ID, ev.ID, &reason); err != nil {
		t.Fatalf("remove event: %v", err)
	}

	reloadedGame, _ = tenancy.FindByID[models.ChampionshipGame](ctx, game.ID)
	if reloadedGame.HomeRegularScore != 0 || reloadedGame.AwayRegularScore != 0 {
		t.Fatalf("expected score 0-0 after removal, got %d-%d", reloadedGame.HomeRegularScore, reloadedGame.AwayRegularScore)
	}

	activeEvents, _ := tenancy.Query[models.ChampionshipGameEvent](ctx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_game_id", game.ID)
	}).Count(ctx)
	if activeEvents != 0 {
		t.Fatalf("expected 0 active events, got %d", activeEvents)
	}
	trashedEvents, _ := tenancy.QueryWithTrashed[models.ChampionshipGameEvent](ctx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_game_id", game.ID)
	}).Count(ctx)
	if trashedEvents != 1 {
		t.Fatalf("expected 1 soft-deleted event preserved, got %d", trashedEvents)
	}

	actions := championshipAuditActions(t, ctx, champ.ID)
	if !slices.Contains(actions, "event_removed") {
		t.Fatalf("expected event_removed audit action, got %v", actions)
	}
}

// Port of PHP TournamentEngineLifecycleTest:
// test('executa ciclo completo com desempate manual auditado, mata-mata, shootout separado de gols, reabertura com travas de fase e resumo com pódio')
func TestChampionshipEngineFullCycleTiebreakBracketShootoutExclusionReopenAndPodium(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	ctx := client.ActingAs(&owner).Context()
	engine := svc.New()

	rules := domain.DefaultRules()
	rules.GroupsCount = 2
	rules.QualifiersPerGroup = 2
	rules.HasThirdPlaceMatch = true
	rules.AllowGroupOvertimeOrShootout = false
	rules.TieBreakOrder = []domain.TieBreakCriterion{domain.TieBreakPoints}

	champ, err := engine.CreateChampionship(ctx, svc.CreateChampionshipInput{
		Name:  "Copa Ciclo Completo",
		City:  "Curitiba",
		Rules: &rules,
	})
	if err != nil {
		t.Fatalf("create championship: %v", err)
	}

	a1, rA1 := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "A1", nil)
	a2, rA2 := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "A2", nil)
	b1, rB1 := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "B1", nil)
	b2, rB2 := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "B2", nil)

	rosters := map[int64][]models.ChampionshipPlayer{
		a1.ID: rA1,
		a2.ID: rA2,
		b1.ID: rB1,
		b2.ID: rB2,
	}

	if _, err := engine.DrawGroups(ctx, champ.ID, svc.DrawGroupsInput{
		ExplicitGroups: map[string][]int64{
			"A": {a1.ID, a2.ID},
			"B": {b1.ID, b2.ID},
		},
	}); err != nil {
		t.Fatalf("draw explicit groups: %v", err)
	}

	groupGames, err := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("phase", domain.GamePhaseGroup)
	}).OrderBy("slot_key").Get(ctx)
	if err != nil || len(groupGames) != 2 {
		t.Fatalf("expected 2 group games, got %d (err=%v)", len(groupGames), err)
	}

	// Both group games end 1-1 draw so manual tiebreak is required in groups A and B.
	for _, g := range groupGames {
		playQuickChampionshipGame(t, ctx, engine, champ.ID, g, 1, 1, rosters)
	}

	// Bracket blocked until ties resolved.
	_, err = engine.GenerateBracket(ctx, champ.ID)
	assertDomainErrorKind(t, err, domain.ErrBracket, "empate técnico pendente")

	if _, err := engine.ResolveTie(ctx, champ.ID, svc.ResolveTieInput{
		Group:          "A",
		OrderedTeamIDs: []int64{a2.ID, a1.ID},
		Reason:         "Sorteio técnico do grupo A",
	}); err != nil {
		t.Fatalf("resolve tie A: %v", err)
	}
	if _, err := engine.ResolveTie(ctx, champ.ID, svc.ResolveTieInput{
		Group:          "B",
		OrderedTeamIDs: []int64{b1.ID, b2.ID},
		Reason:         "Sorteio técnico do grupo B",
	}); err != nil {
		t.Fatalf("resolve tie B: %v", err)
	}

	// Reopen a group game without ResetBracket works before bracket exists; then finish again.
	reopenedGroup, err := engine.ReopenGame(ctx, champ.ID, groupGames[0].ID, svc.ReopenGameInput{
		Reason: "Correção antes da chave",
	})
	if err != nil {
		t.Fatalf("reopen group game before bracket: %v", err)
	}
	if reopenedGroup.Status != domain.GameStatusLive {
		t.Fatalf("expected live status after reopen, got %q", reopenedGroup.Status)
	}
	if _, err := engine.FinishGame(ctx, champ.ID, reopenedGroup.ID, nil); err != nil {
		t.Fatalf("refinish group game: %v", err)
	}

	champ, err = engine.GenerateBracket(ctx, champ.ID)
	if err != nil {
		t.Fatalf("generate bracket: %v", err)
	}
	if champ.Status != domain.ChampionshipStatusKnockoutStage {
		t.Fatalf("expected knockout_stage, got %q", champ.Status)
	}

	// Reopen group game fails without resetBracket=true once bracket is generated, and succeeds with resetBracket=true.
	_, err = engine.ReopenGame(ctx, champ.ID, groupGames[0].ID, svc.ReopenGameInput{
		Reason:       "Sem reset",
		ResetBracket: false,
	})
	assertDomainErrorKind(t, err, domain.ErrGameReopen, "reinício da chave")

	if _, err := engine.ReopenGame(ctx, champ.ID, groupGames[0].ID, svc.ReopenGameInput{
		Reason:       "Reset permitido",
		ResetBracket: true,
	}); err != nil {
		t.Fatalf("reopen group game with resetBracket=true: %v", err)
	}
	if _, err := engine.FinishGame(ctx, champ.ID, groupGames[0].ID, nil); err != nil {
		t.Fatalf("refinish group game after bracket reset: %v", err)
	}

	// Re-generate bracket and also confirm idempotent call keeps same slots.
	if _, err := engine.GenerateBracket(ctx, champ.ID); err != nil {
		t.Fatalf("regenerate bracket: %v", err)
	}
	sf1Before := championshipGameBySlotKey(t, ctx, champ.ID, "SF1")
	if _, err := engine.GenerateBracket(ctx, champ.ID); err != nil {
		t.Fatalf("idempotent generateBracket: %v", err)
	}
	sf1After := championshipGameBySlotKey(t, ctx, champ.ID, "SF1")
	if sf1Before.ID != sf1After.ID {
		t.Fatalf("expected idempotent generateBracket to reuse SF-1 id %d, got %d", sf1Before.ID, sf1After.ID)
	}

	// Resolve SF-1 via Shootout (regulation tie 1-1 -> shootout win by home).
	// Shootout attempts MUST NOT count in regular goals or top scorers!
	sf1 := sf1After
	if _, err := engine.StartGame(ctx, champ.ID, sf1.ID, nil); err != nil {
		t.Fatalf("start SF-1: %v", err)
	}
	sf1HomeID := *sf1.HomeTeamID
	sf1AwayID := *sf1.AwayTeamID
	// 1 regular goal each
	if _, err := engine.RecordGoal(ctx, champ.ID, sf1.ID, svc.GoalInput{
		Side: domain.TeamSideHome, ScorerID: rosters[sf1HomeID][0].ID, Period: 1,
	}); err != nil {
		t.Fatalf("sf1 home goal: %v", err)
	}
	if _, err := engine.RecordGoal(ctx, champ.ID, sf1.ID, svc.GoalInput{
		Side: domain.TeamSideAway, ScorerID: rosters[sf1AwayID][0].ID, Period: 1,
	}); err != nil {
		t.Fatalf("sf1 away goal: %v", err)
	}
	// Tied knockout game cannot finish without shootout winner.
	_, err = engine.FinishGame(ctx, champ.ID, sf1.ID, nil)
	assertDomainErrorKind(t, err, domain.ErrGameFinish, "exigem um vencedor")

	// Shootout: home scores with player[2], away misses with player[2].
	if _, err := engine.RecordShootoutAttempt(ctx, champ.ID, sf1.ID, svc.ShootoutAttemptInput{
		Side: domain.TeamSideHome, ShooterID: rosters[sf1HomeID][2].ID, Scored: true, Round: 1,
	}); err != nil {
		t.Fatalf("sf1 shootout home: %v", err)
	}
	if _, err := engine.RecordShootoutAttempt(ctx, champ.ID, sf1.ID, svc.ShootoutAttemptInput{
		Side: domain.TeamSideAway, ShooterID: rosters[sf1AwayID][2].ID, Scored: false, Round: 1,
	}); err != nil {
		t.Fatalf("sf1 shootout away: %v", err)
	}
	sf1Finished, err := engine.FinishGame(ctx, champ.ID, sf1.ID, nil)
	if err != nil {
		t.Fatalf("finish SF-1 after shootout: %v", err)
	}
	if !sf1Finished.WentToShootout || sf1Finished.HomeShootoutScore != 1 || sf1Finished.AwayShootoutScore != 0 {
		t.Fatalf("unexpected shootout result: %+v", sf1Finished)
	}

	// Reopening group game now is blocked because knockout already has recorded events.
	_, err = engine.ReopenGame(ctx, champ.ID, groupGames[0].ID, svc.ReopenGameInput{
		Reason:       "Tentar resetar com evento no mata-mata",
		ResetBracket: true,
	})
	assertDomainErrorKind(t, err, domain.ErrGameReopen, "mata-mata já foi iniciado")

	// Finish SF-2, 3RD, and FINAL.
	sf2 := championshipGameBySlotKey(t, ctx, champ.ID, "SF2")
	sf2Finished := playQuickChampionshipGame(t, ctx, engine, champ.ID, sf2, 2, 0, rosters)

	thirdGame := championshipGameBySlotKey(t, ctx, champ.ID, "3RD")
	thirdFinished := playQuickChampionshipGame(t, ctx, engine, champ.ID, thirdGame, 2, 1, rosters)

	finalGame := championshipGameBySlotKey(t, ctx, champ.ID, "FINAL")
	finalFinished := playQuickChampionshipGame(t, ctx, engine, champ.ID, finalGame, 3, 1, rosters)

	summary, err := engine.Summary(ctx, champ.ID)
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	if summary.Podium.ChampionTeamID == nil || *summary.Podium.ChampionTeamID != *finalFinished.WinnerTeamID {
		t.Fatalf("expected podium champion = %d, got %+v", *finalFinished.WinnerTeamID, summary.Podium.ChampionTeamID)
	}
	if summary.Podium.ThirdPlaceTeamID == nil || *summary.Podium.ThirdPlaceTeamID != *thirdFinished.WinnerTeamID {
		t.Fatalf("expected podium third = %d, got %+v", *thirdFinished.WinnerTeamID, summary.Podium.ThirdPlaceTeamID)
	}
	_ = sf2Finished

	// Shootout scorer (player[2]) must NOT appear in TopScorers because shootout attempts are excluded from goals.
	for _, ts := range summary.TopScorers {
		if ts.PlayerID == rosters[sf1HomeID][2].ID {
			t.Fatalf("shootout shooter %d leaked into TopScorers: %+v", ts.PlayerID, ts)
		}
	}

	actions := championshipAuditActions(t, ctx, champ.ID)
	for _, expected := range []string{"groups_drawn", "tie_break_resolved", "bracket_generated", "bracket_reset", "game_reopened", "game_finished"} {
		if !slices.Contains(actions, expected) {
			t.Fatalf("expected audit action %q in %v", expected, actions)
		}
	}
}

// Port of PHP TournamentEngineLifecycleTest:
// test('avança vencedores e perdedores (3º lugar), resolve byes automaticamente e bloqueia reabertura de semifinal quando a final já iniciou')
func TestChampionshipEngineByesDependentPropagationThirdPlaceAndFinalReopen(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	ctx := client.ActingAs(&owner).Context()
	engine := svc.New()

	rules := domain.DefaultRules()
	rules.GroupsCount = 2
	rules.QualifiersPerGroup = 3
	rules.HasThirdPlaceMatch = true
	rules.TieBreakOrder = []domain.TieBreakCriterion{domain.TieBreakPoints}

	champ, err := engine.CreateChampionship(ctx, svc.CreateChampionshipInput{
		Name:  "Copa 6 Classificados",
		City:  "Curitiba",
		Rules: &rules,
	})
	if err != nil {
		t.Fatalf("create championship: %v", err)
	}

	a1, rA1 := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "A1", nil)
	a2, rA2 := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "A2", nil)
	a3, rA3 := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "A3", nil)
	b1, rB1 := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "B1", nil)
	b2, rB2 := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "B2", nil)
	b3, rB3 := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "B3", nil)

	rosters := map[int64][]models.ChampionshipPlayer{
		a1.ID: rA1, a2.ID: rA2, a3.ID: rA3,
		b1.ID: rB1, b2.ID: rB2, b3.ID: rB3,
	}

	if _, err := engine.DrawGroups(ctx, champ.ID, svc.DrawGroupsInput{
		ExplicitGroups: map[string][]int64{
			"A": {a1.ID, a2.ID, a3.ID},
			"B": {b1.ID, b2.ID, b3.ID},
		},
	}); err != nil {
		t.Fatalf("draw groups: %v", err)
	}

	// Assign group games deterministic distinct scores so no tiebreak needed.
	groupGames, _ := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("phase", domain.GamePhaseGroup)
	}).OrderBy("slot_key").Get(ctx)
	rankOrder := map[int64]int{a1.ID: 1, b1.ID: 1, a2.ID: 2, b2.ID: 2, a3.ID: 3, b3.ID: 3}
	for _, g := range groupGames {
		hr := rankOrder[*g.HomeTeamID]
		ar := rankOrder[*g.AwayTeamID]
		if hr < ar {
			playQuickChampionshipGame(t, ctx, engine, champ.ID, g, 3, 1, rosters)
		} else {
			playQuickChampionshipGame(t, ctx, engine, champ.ID, g, 1, 3, rosters)
		}
	}

	if _, err := engine.GenerateBracket(ctx, champ.ID); err != nil {
		t.Fatalf("generate bracket 6 qualifiers: %v", err)
	}

	// QF1 and QF2 are BYEs; top seeds A1 and B1 automatically advance into SF1.
	qf1 := championshipGameBySlotKey(t, ctx, champ.ID, "QF1")
	qf2 := championshipGameBySlotKey(t, ctx, champ.ID, "QF2")
	if !qf1.IsBye || qf1.Status != domain.GameStatusFinished || !qf2.IsBye || qf2.Status != domain.GameStatusFinished {
		t.Fatalf("expected QF1 and QF2 finished BYEs, got qf1=%+v qf2=%+v", qf1, qf2)
	}

	// Play QF3 and QF4 -> advances into SF2.
	qf3 := championshipGameBySlotKey(t, ctx, champ.ID, "QF3")
	qf4 := championshipGameBySlotKey(t, ctx, champ.ID, "QF4")
	playQuickChampionshipGame(t, ctx, engine, champ.ID, qf3, 2, 0, rosters)
	playQuickChampionshipGame(t, ctx, engine, champ.ID, qf4, 2, 0, rosters)

	// Finish SF-1 and SF-2 -> populates FINAL and 3RD.
	sf1 := championshipGameBySlotKey(t, ctx, champ.ID, "SF1")
	sf2 := championshipGameBySlotKey(t, ctx, champ.ID, "SF2")
	sf1Finished := playQuickChampionshipGame(t, ctx, engine, champ.ID, sf1, 2, 0, rosters)
	sf2Finished := playQuickChampionshipGame(t, ctx, engine, champ.ID, sf2, 2, 1, rosters)

	finalSlot := championshipGameBySlotKey(t, ctx, champ.ID, "FINAL")
	thirdSlot := championshipGameBySlotKey(t, ctx, champ.ID, "3RD")
	if finalSlot.HomeTeamID == nil || *finalSlot.HomeTeamID != *sf1Finished.WinnerTeamID {
		t.Fatalf("expected FINAL home=%d, got %v", *sf1Finished.WinnerTeamID, finalSlot.HomeTeamID)
	}
	if thirdSlot.HomeTeamID == nil || thirdSlot.AwayTeamID == nil {
		t.Fatalf("expected 3RD home & away populated")
	}

	// Reopen SF-1 BEFORE FINAL/3RD start -> clears FINAL and 3RD participants.
	if _, err := engine.ReopenGame(ctx, champ.ID, sf1.ID, svc.ReopenGameInput{Reason: "Revisar semifinal"}); err != nil {
		t.Fatalf("reopen SF-1 before final started: %v", err)
	}
	finalCleared := championshipGameBySlotKey(t, ctx, champ.ID, "FINAL")
	thirdCleared := championshipGameBySlotKey(t, ctx, champ.ID, "3RD")
	if finalCleared.HomeTeamID != nil || thirdCleared.HomeTeamID != nil {
		t.Fatalf("expected SF-1 reopen to clear FINAL/3RD home slot, got final=%v third=%v", finalCleared.HomeTeamID, thirdCleared.HomeTeamID)
	}

	// Refinish SF-1 so FINAL and 3RD are populated again.
	if _, err := engine.FinishGame(ctx, champ.ID, sf1.ID, nil); err != nil {
		t.Fatalf("refinish SF-1: %v", err)
	}

	// Start FINAL -> reopening SF-1 must now fail.
	finalSlot = championshipGameBySlotKey(t, ctx, champ.ID, "FINAL")
	if _, err := engine.StartGame(ctx, champ.ID, finalSlot.ID, nil); err != nil {
		t.Fatalf("start FINAL: %v", err)
	}
	_, err = engine.ReopenGame(ctx, champ.ID, sf1.ID, svc.ReopenGameInput{Reason: "Tentar reabrir SF após FINAL"})
	assertDomainErrorKind(t, err, domain.ErrGameReopen, "fase seguinte já foi iniciada")

	// Finish FINAL before 3RD -> championship MUST still be knockout_stage!
	if _, err := engine.RecordGoal(ctx, champ.ID, finalSlot.ID, svc.GoalInput{
		Side: domain.TeamSideHome, ScorerID: rosters[*finalSlot.HomeTeamID][0].ID, Period: 1,
	}); err != nil {
		t.Fatalf("record goal in FINAL: %v", err)
	}
	if _, err := engine.FinishGame(ctx, champ.ID, finalSlot.ID, nil); err != nil {
		t.Fatalf("finish FINAL: %v", err)
	}
	champAfterFinal, _ := tenancy.FindByID[models.Championship](ctx, champ.ID)
	if champAfterFinal.Status != domain.ChampionshipStatusKnockoutStage {
		t.Fatalf("expected knockout_stage while 3RD pending, got %q", champAfterFinal.Status)
	}

	// Finish 3RD -> championship becomes completed.
	thirdSlot = championshipGameBySlotKey(t, ctx, champ.ID, "3RD")
	playQuickChampionshipGame(t, ctx, engine, champ.ID, thirdSlot, 1, 0, rosters)

	champCompleted, _ := tenancy.FindByID[models.Championship](ctx, champ.ID)
	if champCompleted.Status != domain.ChampionshipStatusCompleted || champCompleted.CompletedAt == nil {
		t.Fatalf("expected completed championship after FINAL+3RD finished, got %+v", champCompleted)
	}

	// Reopening FINAL reverts championship completed -> knockout_stage and clears podium winner,
	// then finishing with reversed winner updates the podium.
	reopenedFinal, err := engine.ReopenGame(ctx, champ.ID, finalSlot.ID, svc.ReopenGameInput{Reason: "Gol anulado na revisão"})
	if err != nil {
		t.Fatalf("reopen FINAL: %v", err)
	}
	champReopened, _ := tenancy.FindByID[models.Championship](ctx, champ.ID)
	if champReopened.Status != domain.ChampionshipStatusKnockoutStage || champReopened.CompletedAt != nil {
		t.Fatalf("expected knockout_stage and nil completed_at after FINAL reopen, got %+v", champReopened)
	}

	// Flip FINAL winner to away team (2 away goals vs existing 1 home goal).
	for range 2 {
		if _, err := engine.RecordGoal(ctx, champ.ID, reopenedFinal.ID, svc.GoalInput{
			Side: domain.TeamSideAway, ScorerID: rosters[*reopenedFinal.AwayTeamID][0].ID, Period: 2,
		}); err != nil {
			t.Fatalf("record away flip goal in FINAL: %v", err)
		}
	}
	finalFlipped, err := engine.FinishGame(ctx, champ.ID, reopenedFinal.ID, nil)
	if err != nil {
		t.Fatalf("finish reopened FINAL: %v", err)
	}
	if finalFlipped.WinnerTeamID == nil || *finalFlipped.WinnerTeamID != *reopenedFinal.AwayTeamID {
		t.Fatalf("expected away team %d to become winner, got %v", *reopenedFinal.AwayTeamID, finalFlipped.WinnerTeamID)
	}
	sumAfterFlip, err := engine.Summary(ctx, champ.ID)
	if err != nil {
		t.Fatalf("summary after flip: %v", err)
	}
	if sumAfterFlip.Podium.ChampionTeamID == nil || *sumAfterFlip.Podium.ChampionTeamID != *reopenedFinal.AwayTeamID {
		t.Fatalf("expected podium champion updated to %d, got %+v", *reopenedFinal.AwayTeamID, sumAfterFlip.Podium.ChampionTeamID)
	}
	_ = sf2Finished
}

// Port of PHP TournamentEngineLifecycleTest:
// test('mantém o fluxo de pelada e a rota /estatisticas totalmente isolados dos gols e jogos de campeonato')
func TestChampionshipDoesNotMixWithCasualMatchesOrStatistics(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	ctx := client.ActingAs(&owner).Context()
	engine := svc.New()

	casualScorer := client.Create(factories.Player.For(owner, "user"), func(p *models.Player) {
		p.Name = "Atleta Pelada"
		p.JerseyNumber = 11
	})

	payload := makeMatchPayload(t, client, owner, casualScorer, nil)
	client.ActingAs(&owner).PostJSON("/partidas", payload).AssertStatus(201)

	rules := domain.DefaultRules()
	rules.GroupsCount = 1
	rules.QualifiersPerGroup = 2
	rules.AllowGroupOvertimeOrShootout = true

	champ, err := engine.CreateChampionship(ctx, svc.CreateChampionshipInput{
		Name:  "Campeonato Isolado",
		City:  "Curitiba",
		Rules: &rules,
	})
	if err != nil {
		t.Fatalf("create championship: %v", err)
	}
	t1, r1 := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "Camp Time 1", nil)
	t2, r2 := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "Camp Time 2", nil)
	rosters := map[int64][]models.ChampionshipPlayer{t1.ID: r1, t2.ID: r2}

	if _, err := engine.DrawGroups(ctx, champ.ID, svc.DrawGroupsInput{}); err != nil {
		t.Fatalf("draw groups: %v", err)
	}
	games, _ := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID)
	}).Get(ctx)
	playQuickChampionshipGame(t, ctx, engine, champ.ID, games[0], 4, 2, rosters)

	// Casual match stats must still show only the 3 casual players and the 1 casual goal from makeMatchPayload.
	statsRes := client.ActingAs(&owner).Get("/estatisticas").
		AssertOK().
		AssertProp("players.0.name", "Atleta Pelada").
		AssertProp("players.0.goals", 1).
		AssertProp("players.0.games", 1).
		AssertProp("players.1.goals", 0).
		AssertProp("players.2.goals", 0)
	if strings.Contains(statsRes.Body, "Camp Time") {
		t.Fatalf("championship player leaked into /estatisticas body")
	}
}

// Complement to PHP ChampionshipSchemaAndTenancyTest: client_uuid idempotency and scoping across games/tenants.
func TestChampionshipEventClientUUIDScopeAndIdempotency(t *testing.T) {
	client := tests.New(t)
	ownerA := client.Create(factories.User)
	ownerB := client.Create(factories.User)
	ctxA := client.ActingAs(&ownerA).Context()
	ctxB := client.ActingAs(&ownerB).Context()
	engine := svc.New()

	rules := domain.DefaultRules()
	rules.GroupsCount = 1
	rules.QualifiersPerGroup = 2
	rules.AllowGroupOvertimeOrShootout = true

	setupTwoTeamChamp := func(ctx context.Context, name string) (models.Championship, []models.ChampionshipGame, map[int64][]models.ChampionshipPlayer) {
		champ, err := engine.CreateChampionship(ctx, svc.CreateChampionshipInput{
			Name:  name,
			City:  "Curitiba",
			Rules: &rules,
		})
		if err != nil {
			t.Fatalf("create championship %s: %v", name, err)
		}
		t1, r1 := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "Equipe 1", nil)
		t2, r2 := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "Equipe 2", nil)
		rosters := map[int64][]models.ChampionshipPlayer{t1.ID: r1, t2.ID: r2}
		if _, err := engine.DrawGroups(ctx, champ.ID, svc.DrawGroupsInput{}); err != nil {
			t.Fatalf("draw groups: %v", err)
		}
		games, _ := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
			return q.WhereEq("championship_id", champ.ID)
		}).Get(ctx)
		if _, err := engine.StartGame(ctx, champ.ID, games[0].ID, nil); err != nil {
			t.Fatalf("start game: %v", err)
		}
		return champ, games, rosters
	}

	champA1, gamesA1, rostersA1 := setupTwoTeamChamp(ctxA, "Camp A1")
	champA2, gamesA2, rostersA2 := setupTwoTeamChamp(ctxA, "Camp A2")
	champB, gamesB, rostersB := setupTwoTeamChamp(ctxB, "Camp B")

	sharedUUID := uuid.New().String()

	// Retry inside same game returns identical event and increments score only once.
	ev1, err := engine.RecordGoal(ctxA, champA1.ID, gamesA1[0].ID, svc.GoalInput{
		Side:       domain.TeamSideHome,
		ScorerID:   rostersA1[*gamesA1[0].HomeTeamID][0].ID,
		Period:     1,
		ClientUUID: &sharedUUID,
	})
	if err != nil {
		t.Fatalf("first record goal: %v", err)
	}
	ev2, err := engine.RecordGoal(ctxA, champA1.ID, gamesA1[0].ID, svc.GoalInput{
		Side:       domain.TeamSideHome,
		ScorerID:   rostersA1[*gamesA1[0].HomeTeamID][0].ID,
		Period:     1,
		ClientUUID: &sharedUUID,
	})
	if err != nil {
		t.Fatalf("idempotent retry goal: %v", err)
	}
	if ev1.ID != ev2.ID {
		t.Fatalf("expected idempotent retry to return ID %d, got %d", ev1.ID, ev2.ID)
	}

	// Same client_uuid in another game (same tenant or other tenant) is allowed independently.
	evOtherGame, err := engine.RecordGoal(ctxA, champA2.ID, gamesA2[0].ID, svc.GoalInput{
		Side:       domain.TeamSideHome,
		ScorerID:   rostersA2[*gamesA2[0].HomeTeamID][0].ID,
		Period:     1,
		ClientUUID: &sharedUUID,
	})
	if err != nil || evOtherGame.ID == ev1.ID {
		t.Fatalf("expected distinct event in second game, got id=%d err=%v", evOtherGame.ID, err)
	}

	evTenantB, err := engine.RecordGoal(ctxB, champB.ID, gamesB[0].ID, svc.GoalInput{
		Side:       domain.TeamSideHome,
		ScorerID:   rostersB[*gamesB[0].HomeTeamID][0].ID,
		Period:     1,
		ClientUUID: &sharedUUID,
	})
	if err != nil || evTenantB.ID == ev1.ID {
		t.Fatalf("expected distinct event in tenant B, got id=%d err=%v", evTenantB.ID, err)
	}

	// Same client_uuid in game A1 shootout is scoped per game -> note RecordShootoutAttempt only when tied!
	// Tie gamesB[0] at 1-1 then verify shootout client_uuid idempotency.
	if _, err := engine.RecordGoal(ctxB, champB.ID, gamesB[0].ID, svc.GoalInput{
		Side:     domain.TeamSideAway,
		ScorerID: rostersB[*gamesB[0].AwayTeamID][0].ID,
		Period:   1,
	}); err != nil {
		t.Fatalf("tie game B: %v", err)
	}
	shootUUID := uuid.New().String()
	so1, err := engine.RecordShootoutAttempt(ctxB, champB.ID, gamesB[0].ID, svc.ShootoutAttemptInput{
		Side:       domain.TeamSideHome,
		ShooterID:  rostersB[*gamesB[0].HomeTeamID][0].ID,
		Scored:     true,
		Round:      1,
		ClientUUID: &shootUUID,
	})
	if err != nil {
		t.Fatalf("shootout 1: %v", err)
	}
	so2, err := engine.RecordShootoutAttempt(ctxB, champB.ID, gamesB[0].ID, svc.ShootoutAttemptInput{
		Side:       domain.TeamSideHome,
		ShooterID:  rostersB[*gamesB[0].HomeTeamID][0].ID,
		Scored:     true,
		Round:      1,
		ClientUUID: &shootUUID,
	})
	if err != nil || so2.ID != so1.ID {
		t.Fatalf("expected idempotent shootout %d, got %d (err=%v)", so1.ID, so2.ID, err)
	}
}

func TestChampionshipRepositoryLimits(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	ctx := client.ActingAs(&owner).Context()
	engine := svc.New()
	now := time.Now().UTC()

	// 1) Team cap: 64 ok, 65 error.
	t.Run("teams_per_championship_64_max", func(t *testing.T) {
		champ, err := engine.CreateChampionship(ctx, svc.CreateChampionshipInput{
			Name: "Limite Times",
			City: "Curitiba",
		})
		if err != nil {
			t.Fatalf("create championship: %v", err)
		}
		rows := make([]db.Values, 0, svc.MaxTeamsPerChampionship-1)
		for i := 1; i < svc.MaxTeamsPerChampionship; i++ {
			rows = append(rows, db.Values{
				"user_id":         owner.ID,
				"championship_id": champ.ID,
				"name":            fmt.Sprintf("Equipe %02d", i),
				"primary_color":   "#2563eb",
				"secondary_color": "#ffffff",
				"created_at":      now,
				"updated_at":      now,
			})
		}
		for chunk := range slices.Chunk(rows, 50) {
			if err := db.Table("championship_teams").Insert(ctx, chunk...); err != nil {
				t.Fatalf("bulk insert teams: %v", err)
			}
		}

		// 64th succeeds.
		if _, err := engine.EnrollTeam(ctx, champ.ID, svc.EnrollTeamInput{Name: "Equipe 64"}); err != nil {
			t.Fatalf("expected 64th team to succeed, got %v", err)
		}
		// 65th fails cleanly.
		_, err = engine.EnrollTeam(ctx, champ.ID, svc.EnrollTeamInput{Name: "Equipe 65"})
		assertDomainErrorKind(t, err, domain.ErrLimitExceeded, "64 equipes")

		cnt, _ := tenancy.Query[models.ChampionshipTeam](ctx, func(q *tenancy.Filter[models.ChampionshipTeam]) *tenancy.Filter[models.ChampionshipTeam] {
			return q.WhereEq("championship_id", champ.ID)
		}).Count(ctx)
		if cnt != svc.MaxTeamsPerChampionship {
			t.Fatalf("expected exact %d teams, got %d", svc.MaxTeamsPerChampionship, cnt)
		}
	})

	// 2) Players per team cap: 40 ok, 41 error.
	t.Run("players_per_team_40_max", func(t *testing.T) {
		champ, err := engine.CreateChampionship(ctx, svc.CreateChampionshipInput{
			Name: "Limite Elenco Time",
			City: "Curitiba",
		})
		if err != nil {
			t.Fatalf("create championship: %v", err)
		}
		team, err := engine.EnrollTeam(ctx, champ.ID, svc.EnrollTeamInput{Name: "Time Cheio"})
		if err != nil {
			t.Fatalf("enroll team: %v", err)
		}
		rows := make([]db.Values, 0, svc.MaxPlayersPerTeam-1)
		for i := 1; i < svc.MaxPlayersPerTeam; i++ {
			rows = append(rows, db.Values{
				"user_id":              owner.ID,
				"championship_id":      champ.ID,
				"championship_team_id": team.ID,
				"name":                 fmt.Sprintf("Jogador %d", i),
				"jersey_number":        i,
				"position":             string(domain.PlayerPositionForward),
				"is_goalkeeper":        false,
				"created_at":           now,
				"updated_at":           now,
			})
		}
		if err := db.Table("championship_players").Insert(ctx, rows...); err != nil {
			t.Fatalf("bulk insert 39 players: %v", err)
		}

		if _, err := engine.AddPlayer(ctx, champ.ID, team.ID, svc.AddPlayerInput{
			Name:         "Jogador 40",
			JerseyNumber: 40,
			Position:     domain.PlayerPositionForward,
		}); err != nil {
			t.Fatalf("expected 40th player to succeed, got %v", err)
		}

		_, err = engine.AddPlayer(ctx, champ.ID, team.ID, svc.AddPlayerInput{
			Name:         "Jogador 41",
			JerseyNumber: 41,
			Position:     domain.PlayerPositionForward,
		})
		assertDomainErrorKind(t, err, domain.ErrLimitExceeded, "40 jogadores")

		cnt, _ := tenancy.Query[models.ChampionshipPlayer](ctx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
			return q.WhereEq("championship_team_id", team.ID)
		}).Count(ctx)
		if cnt != svc.MaxPlayersPerTeam {
			t.Fatalf("expected %d players, got %d", svc.MaxPlayersPerTeam, cnt)
		}
	})

	// 3) Players per championship cap: 1000 ok, 1001 error (25 teams x 40 players = 1000).
	t.Run("players_per_championship_1000_max", func(t *testing.T) {
		champ, err := engine.CreateChampionship(ctx, svc.CreateChampionshipInput{
			Name: "Limite Elenco Campeonato",
			City: "Curitiba",
		})
		if err != nil {
			t.Fatalf("create championship: %v", err)
		}
		teamIDs := make([]int64, 0, 26)
		for i := range 26 {
			team, err := engine.EnrollTeam(ctx, champ.ID, svc.EnrollTeamInput{Name: fmt.Sprintf("T-%02d", i)})
			if err != nil {
				t.Fatalf("enroll team %d: %v", i, err)
			}
			teamIDs = append(teamIDs, team.ID)
		}

		// Seed 999 players across teams 0..24 (40 on 0..23, 39 on team 24).
		rows := make([]db.Values, 0, svc.MaxPlayersPerChampionship-1)
		for idx := range 25 {
			limit := 40
			if idx == 24 {
				limit = 39
			}
			for j := 1; j <= limit; j++ {
				rows = append(rows, db.Values{
					"user_id":              owner.ID,
					"championship_id":      champ.ID,
					"championship_team_id": teamIDs[idx],
					"name":                 fmt.Sprintf("P %d-%d", idx, j),
					"jersey_number":        j,
					"position":             string(domain.PlayerPositionForward),
					"is_goalkeeper":        false,
					"created_at":           now,
					"updated_at":           now,
				})
			}
		}
		for chunk := range slices.Chunk(rows, 50) {
			if err := db.Table("championship_players").Insert(ctx, chunk...); err != nil {
				t.Fatalf("bulk insert 999 players: %v", err)
			}
		}

		// 1000th succeeds on team 24.
		if _, err := engine.AddPlayer(ctx, champ.ID, teamIDs[24], svc.AddPlayerInput{
			Name:         "Jogador 1000",
			JerseyNumber: 40,
			Position:     domain.PlayerPositionForward,
		}); err != nil {
			t.Fatalf("expected 1000th player to succeed, got %v", err)
		}

		// 1001st on fresh team 25 fails with championship cap error.
		_, err = engine.AddPlayer(ctx, champ.ID, teamIDs[25], svc.AddPlayerInput{
			Name:         "Jogador 1001",
			JerseyNumber: 1,
			Position:     domain.PlayerPositionForward,
		})
		assertDomainErrorKind(t, err, domain.ErrLimitExceeded, "1000 jogadores")

		cnt, _ := tenancy.Query[models.ChampionshipPlayer](ctx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
			return q.WhereEq("championship_id", champ.ID)
		}).Count(ctx)
		if cnt != svc.MaxPlayersPerChampionship {
			t.Fatalf("expected %d players in champ, got %d", svc.MaxPlayersPerChampionship, cnt)
		}
	})

	// 4) Events per game cap: 2000 ok, 2001 error (and idempotent retry at 2000 still succeeds!).
	t.Run("events_per_game_2000_max_and_idempotent_retry", func(t *testing.T) {
		rules := domain.DefaultRules()
		rules.GroupsCount = 1
		rules.QualifiersPerGroup = 2

		champ, err := engine.CreateChampionship(ctx, svc.CreateChampionshipInput{
			Name:  "Limite Eventos Jogo",
			City:  "Curitiba",
			Rules: &rules,
		})
		if err != nil {
			t.Fatalf("create championship: %v", err)
		}
		team1, roster1 := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "G1", nil)
		team2, roster2 := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "G2", nil)
		rosters := map[int64][]models.ChampionshipPlayer{team1.ID: roster1, team2.ID: roster2}

		if _, err := engine.DrawGroups(ctx, champ.ID, svc.DrawGroupsInput{}); err != nil {
			t.Fatalf("draw groups: %v", err)
		}
		games, _ := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
			return q.WhereEq("championship_id", champ.ID)
		}).Get(ctx)
		game := games[0]
		if _, err := engine.StartGame(ctx, champ.ID, game.ID, nil); err != nil {
			t.Fatalf("start game: %v", err)
		}

		homeRoster := rosters[*game.HomeTeamID]
		rows := make([]db.Values, 0, svc.MaxEventsPerGame-1)
		for i := 1; i < svc.MaxEventsPerGame; i++ {
			rows = append(rows, db.Values{
				"user_id":              owner.ID,
				"championship_id":      champ.ID,
				"championship_game_id": game.ID,
				"type":                 string(domain.GameEventTypeGoal),
				"side":                 string(domain.TeamSideHome),
				"team_id":              *game.HomeTeamID,
				"primary_player_id":    homeRoster[0].ID,
				"period":               1,
				"is_overtime":          false,
				"elapsed_seconds":      i % 600,
				"remaining_seconds":    600 - (i % 600),
				"recorded_at":          now,
				"created_at":           now,
				"updated_at":           now,
			})
		}
		for chunk := range slices.Chunk(rows, 50) {
			if err := db.Table("championship_game_events").Insert(ctx, chunk...); err != nil {
				t.Fatalf("bulk insert 1999 events: %v", err)
			}
		}

		event2000UUID := uuid.New().String()
		ev2000, err := engine.RecordGoal(ctx, champ.ID, game.ID, svc.GoalInput{
			Side:       domain.TeamSideHome,
			ScorerID:   homeRoster[0].ID,
			Period:     1,
			ClientUUID: &event2000UUID,
		})
		if err != nil {
			t.Fatalf("expected 2000th event to succeed, got %v", err)
		}

		// Idempotent retry at exact capacity returns the existing event instead of failing on limit!
		retry2000, err := engine.RecordGoal(ctx, champ.ID, game.ID, svc.GoalInput{
			Side:       domain.TeamSideHome,
			ScorerID:   homeRoster[0].ID,
			Period:     1,
			ClientUUID: &event2000UUID,
		})
		if err != nil || retry2000.ID != ev2000.ID {
			t.Fatalf("expected idempotent retry at 2000 to return %d, got %d (err=%v)", ev2000.ID, retry2000.ID, err)
		}

		// 2001st new event must fail.
		_, err = engine.RecordGoal(ctx, champ.ID, game.ID, svc.GoalInput{
			Side:     domain.TeamSideHome,
			ScorerID: homeRoster[0].ID,
			Period:   1,
		})
		assertDomainErrorKind(t, err, domain.ErrLimitExceeded, "2000 eventos")

		cnt, _ := tenancy.QueryWithTrashed[models.ChampionshipGameEvent](ctx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
			return q.WhereEq("championship_game_id", game.ID)
		}).Count(ctx)
		if cnt != svc.MaxEventsPerGame {
			t.Fatalf("expected %d events, got %d", svc.MaxEventsPerGame, cnt)
		}
	})

	// 5) Events per championship cap: 20000 ok, 20001 error (seed 19999 on 10 other games, 20000th + 20001st on 11th game).
	t.Run("events_per_championship_20000_max", func(t *testing.T) {
		rules := domain.DefaultRules()
		rules.GroupsCount = 1
		rules.QualifiersPerGroup = 2

		champ, err := engine.CreateChampionship(ctx, svc.CreateChampionshipInput{
			Name:  "Limite Eventos Campeonato",
			City:  "Curitiba",
			Rules: &rules,
		})
		if err != nil {
			t.Fatalf("create championship: %v", err)
		}

		// 6 teams in 1 group => 15 games.
		var liveTeamIDs []int64
		rosters := make(map[int64][]models.ChampionshipPlayer)
		for i := range 6 {
			tm, rs := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, fmt.Sprintf("E-%02d", i), nil)
			liveTeamIDs = append(liveTeamIDs, tm.ID)
			rosters[tm.ID] = rs
		}
		_ = liveTeamIDs

		if _, err := engine.DrawGroups(ctx, champ.ID, svc.DrawGroupsInput{}); err != nil {
			t.Fatalf("draw groups: %v", err)
		}
		games, _ := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
			return q.WhereEq("championship_id", champ.ID)
		}).OrderBy("id").Get(ctx)
		if len(games) < 11 {
			t.Fatalf("expected at least 11 games, got %d", len(games))
		}

		// Seed 2000 on games 0..8 (18000) and 1999 on game 9 (total 19999).
		rows := make([]db.Values, 0, svc.MaxEventsPerChampionship-1)
		for gi := range 10 {
			g := games[gi]
			scorerID := rosters[*g.HomeTeamID][0].ID
			limit := 2000
			if gi == 9 {
				limit = 1999
			}
			for j := range limit {
				rows = append(rows, db.Values{
					"user_id":              owner.ID,
					"championship_id":      champ.ID,
					"championship_game_id": g.ID,
					"type":                 string(domain.GameEventTypeGoal),
					"side":                 string(domain.TeamSideHome),
					"team_id":              *g.HomeTeamID,
					"primary_player_id":    scorerID,
					"period":               1,
					"is_overtime":          false,
					"elapsed_seconds":      j % 600,
					"remaining_seconds":    600 - (j % 600),
					"recorded_at":          now,
					"created_at":           now,
					"updated_at":           now,
				})
			}
		}
		for chunk := range slices.Chunk(rows, 50) {
			if err := db.Table("championship_game_events").Insert(ctx, chunk...); err != nil {
				t.Fatalf("bulk insert 19999 events: %v", err)
			}
		}

		targetGame := games[10]
		if _, err := engine.StartGame(ctx, champ.ID, targetGame.ID, nil); err != nil {
			t.Fatalf("start game 10: %v", err)
		}
		targetScorerID := rosters[*targetGame.HomeTeamID][0].ID

		// 20000th succeeds.
		if _, err := engine.RecordGoal(ctx, champ.ID, targetGame.ID, svc.GoalInput{
			Side:     domain.TeamSideHome,
			ScorerID: targetScorerID,
			Period:   1,
		}); err != nil {
			t.Fatalf("expected 20000th championship event to succeed, got %v", err)
		}

		// 20001st fails even though targetGame only has 1 event.
		_, err = engine.RecordGoal(ctx, champ.ID, targetGame.ID, svc.GoalInput{
			Side:     domain.TeamSideHome,
			ScorerID: targetScorerID,
			Period:   1,
		})
		assertDomainErrorKind(t, err, domain.ErrLimitExceeded, "20000 eventos")
	})
}

func TestChampionshipEngineRejectsCorruptDBEnums(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User)
	ctx := client.ActingAs(&owner).Context()
	engine := svc.New()

	setupBase := func(t *testing.T) (models.Championship, models.ChampionshipGame, models.ChampionshipPlayer, models.ChampionshipGameEvent) {
		t.Helper()
		rules := domain.DefaultRules()
		rules.GroupsCount = 1
		rules.QualifiersPerGroup = 2

		champ, err := engine.CreateChampionship(ctx, svc.CreateChampionshipInput{
			Name:  "Corrupt Check",
			City:  "Curitiba",
			Rules: &rules,
		})
		if err != nil {
			t.Fatalf("create champ: %v", err)
		}
		t1, r1 := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "C1", nil)
		t2, r2 := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, "C2", nil)
		rosters := map[int64][]models.ChampionshipPlayer{t1.ID: r1, t2.ID: r2}

		if _, err := engine.DrawGroups(ctx, champ.ID, svc.DrawGroupsInput{}); err != nil {
			t.Fatalf("draw groups: %v", err)
		}
		games, _ := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
			return q.WhereEq("championship_id", champ.ID)
		}).Get(ctx)
		game := games[0]
		if _, err := engine.StartGame(ctx, champ.ID, game.ID, nil); err != nil {
			t.Fatalf("start game: %v", err)
		}
		ev, err := engine.RecordGoal(ctx, champ.ID, game.ID, svc.GoalInput{
			Side:     domain.TeamSideHome,
			ScorerID: rosters[*game.HomeTeamID][0].ID,
			Period:   1,
		})
		if err != nil {
			t.Fatalf("record goal: %v", err)
		}
		return champ, game, rosters[*game.HomeTeamID][0], ev
	}

	t.Run("invalid_championship_status", func(t *testing.T) {
		champ, _, _, _ := setupBase(t)
		if _, err := db.Table("championships").WhereEq("id", champ.ID).Update(ctx, db.Values{"status": "corrupted_status"}); err != nil {
			t.Fatalf("corrupt championship status: %v", err)
		}
		_, err := engine.Summary(ctx, champ.ID)
		assertDomainErrorKind(t, err, domain.ErrInvalidEnum, "")
		_, err = engine.UpdateDetails(ctx, champ.ID, svc.UpdateDetailsInput{Name: "X", City: "Y"})
		assertDomainErrorKind(t, err, domain.ErrInvalidEnum, "")
	})

	t.Run("invalid_game_phase", func(t *testing.T) {
		champ, game, _, _ := setupBase(t)
		if _, err := db.Table("championship_games").WhereEq("id", game.ID).Update(ctx, db.Values{"phase": "mystery_phase"}); err != nil {
			t.Fatalf("corrupt game phase: %v", err)
		}
		_, err := engine.FinishGame(ctx, champ.ID, game.ID, nil)
		assertDomainErrorKind(t, err, domain.ErrInvalidEnum, "")
	})

	t.Run("invalid_game_status", func(t *testing.T) {
		champ, game, _, _ := setupBase(t)
		if _, err := db.Table("championship_games").WhereEq("id", game.ID).Update(ctx, db.Values{"status": "paused_weird"}); err != nil {
			t.Fatalf("corrupt game status: %v", err)
		}
		_, err := engine.FinishGame(ctx, champ.ID, game.ID, nil)
		assertDomainErrorKind(t, err, domain.ErrInvalidEnum, "")
	})

	t.Run("invalid_event_type", func(t *testing.T) {
		champ, game, scorer, ev := setupBase(t)
		if _, err := db.Table("championship_game_events").WhereEq("id", ev.ID).Update(ctx, db.Values{"type": "penalty_bogus"}); err != nil {
			t.Fatalf("corrupt event type: %v", err)
		}
		_, err := engine.RecordGoal(ctx, champ.ID, game.ID, svc.GoalInput{
			Side:     domain.TeamSideHome,
			ScorerID: scorer.ID,
			Period:   1,
		})
		assertDomainErrorKind(t, err, domain.ErrInvalidEnum, "")
		_, err = engine.Summary(ctx, champ.ID)
		assertDomainErrorKind(t, err, domain.ErrInvalidEnum, "")
	})

	t.Run("invalid_event_side", func(t *testing.T) {
		champ, game, _, ev := setupBase(t)
		if _, err := db.Table("championship_game_events").WhereEq("id", ev.ID).Update(ctx, db.Values{"side": "bogus"}); err != nil {
			t.Fatalf("corrupt event side: %v", err)
		}
		_, err := engine.FinishGame(ctx, champ.ID, game.ID, nil)
		assertDomainErrorKind(t, err, domain.ErrInvalidEnum, "")
	})

	t.Run("invalid_player_position", func(t *testing.T) {
		champ, _, player, _ := setupBase(t)
		if _, err := db.Table("championship_players").WhereEq("id", player.ID).Update(ctx, db.Values{"position": "winger_invalid"}); err != nil {
			t.Fatalf("corrupt player position: %v", err)
		}
		_, err := engine.Summary(ctx, champ.ID)
		assertDomainErrorKind(t, err, domain.ErrInvalidEnum, "")
	})
}

func TestChampionshipEngineCrossTenantIsolation(t *testing.T) {
	client := tests.New(t)
	tenantA := client.Create(factories.User)
	tenantB := client.Create(factories.User)
	ctxA := client.ActingAs(&tenantA).Context()
	ctxB := client.ActingAs(&tenantB).Context()
	engine := svc.New()

	rules := domain.DefaultRules()
	rules.GroupsCount = 1
	rules.QualifiersPerGroup = 2
	rules.AllowGroupOvertimeOrShootout = true

	// Create Tenant A championship (draft and group_stage).
	soRules := rules
	soRules.AllowGroupOvertimeOrShootout = true
	champA, err := engine.CreateChampionship(ctxA, svc.CreateChampionshipInput{
		Name:  "Campeonato A",
		City:  "Curitiba",
		Rules: &soRules,
	})
	if err != nil {
		t.Fatalf("create champA: %v", err)
	}
	teamA1, rosterA1 := mustEnrollTeamWithRoster(t, ctxA, engine, champA.ID, "Time A1", nil)
	teamA2, rosterA2 := mustEnrollTeamWithRoster(t, ctxA, engine, champA.ID, "Time A2", nil)
	rostersA := map[int64][]models.ChampionshipPlayer{teamA1.ID: rosterA1, teamA2.ID: rosterA2}
	if _, err := engine.DrawGroups(ctxA, champA.ID, svc.DrawGroupsInput{}); err != nil {
		t.Fatalf("draw A: %v", err)
	}
	gamesA, _ := tenancy.Query[models.ChampionshipGame](ctxA, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champA.ID)
	}).Get(ctxA)
	gameA := gamesA[0]
	if _, err := engine.StartGame(ctxA, champA.ID, gameA.ID, nil); err != nil {
		t.Fatalf("start game A: %v", err)
	}
	// Tie gameA 0-0 so shootout testing and resolution tests apply cleanly.

	// Create Tenant B championship with teams, players, live game, and event.
	champB, err := engine.CreateChampionship(ctxB, svc.CreateChampionshipInput{
		Name:  "Campeonato B",
		City:  "Porto Alegre",
		Rules: &soRules,
	})
	if err != nil {
		t.Fatalf("create champB: %v", err)
	}
	teamB1, rosterB1 := mustEnrollTeamWithRoster(t, ctxB, engine, champB.ID, "Time B1", nil)
	teamB2, rosterB2 := mustEnrollTeamWithRoster(t, ctxB, engine, champB.ID, "Time B2", nil)
	rostersB := map[int64][]models.ChampionshipPlayer{teamB1.ID: rosterB1, teamB2.ID: rosterB2}
	if _, err := engine.DrawGroups(ctxB, champB.ID, svc.DrawGroupsInput{}); err != nil {
		t.Fatalf("draw B: %v", err)
	}
	gamesB, _ := tenancy.Query[models.ChampionshipGame](ctxB, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champB.ID)
	}).Get(ctxB)
	gameB := gamesB[0]
	if _, err := engine.StartGame(ctxB, champB.ID, gameB.ID, nil); err != nil {
		t.Fatalf("start game B: %v", err)
	}
	evB, err := engine.RecordGoal(ctxB, champB.ID, gameB.ID, svc.GoalInput{
		Side:     domain.TeamSideHome,
		ScorerID: rostersB[*gameB.HomeTeamID][0].ID,
		Period:   1,
	})
	if err != nil {
		t.Fatalf("record goal B: %v", err)
	}

	assertDeniedOrNotFound := func(t *testing.T, label string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s: expected isolation error, got nil", label)
		}
		if !errors.Is(err, tenancy.ErrCrossTenantReference) && !db.IsNotFound(err) {
			t.Fatalf("%s: expected ErrCrossTenantReference or NotFound, got %T (%v)", label, err, err)
		}
	}

	// 1) Tenant A targeting Tenant B's championship/team/player/game/event directly.
	_, err = engine.UpdateDetails(ctxA, champB.ID, svc.UpdateDetailsInput{Name: "Hijack", City: "X"})
	assertDeniedOrNotFound(t, "UpdateDetails on champB", err)
	_, err = engine.UpdateRules(ctxA, champB.ID, domain.DefaultRules())
	assertDeniedOrNotFound(t, "UpdateRules on champB", err)
	_, err = engine.EnrollTeam(ctxA, champB.ID, svc.EnrollTeamInput{Name: "Intruder"})
	assertDeniedOrNotFound(t, "EnrollTeam on champB", err)
	_, err = engine.UpdateTeam(ctxA, champB.ID, teamB1.ID, svc.UpdateTeamInput{Name: ptrString("Hijacked Team")})
	assertDeniedOrNotFound(t, "UpdateTeam on champB", err)
	assertDeniedOrNotFound(t, "RemoveTeam on champB", engine.RemoveTeam(ctxA, champB.ID, teamB1.ID))
	_, err = engine.AddPlayer(ctxA, champB.ID, teamB1.ID, svc.AddPlayerInput{Name: "Intruder", JerseyNumber: 99, Position: domain.PlayerPositionForward})
	assertDeniedOrNotFound(t, "AddPlayer on champB/teamB1", err)
	_, err = engine.UpdatePlayer(ctxA, champB.ID, teamB1.ID, rosterB1[0].ID, svc.UpdatePlayerInput{Name: ptrString("Hijacked")})
	assertDeniedOrNotFound(t, "UpdatePlayer on champB", err)
	assertDeniedOrNotFound(t, "RemovePlayer on champB", engine.RemovePlayer(ctxA, champB.ID, teamB1.ID, rosterB1[0].ID))
	_, err = engine.DrawGroups(ctxA, champB.ID, svc.DrawGroupsInput{Redraw: true, Reason: "x"})
	assertDeniedOrNotFound(t, "DrawGroups on champB", err)
	_, err = engine.ResolveTie(ctxA, champB.ID, svc.ResolveTieInput{Group: "A", OrderedTeamIDs: []int64{teamB1.ID, teamB2.ID}, Reason: "x"})
	assertDeniedOrNotFound(t, "ResolveTie on champB", err)
	_, err = engine.GenerateBracket(ctxA, champB.ID)
	assertDeniedOrNotFound(t, "GenerateBracket on champB", err)
	_, _, err = engine.Standings(ctxA, champB.ID)
	assertDeniedOrNotFound(t, "Standings on champB", err)
	_, err = engine.Summary(ctxA, champB.ID)
	assertDeniedOrNotFound(t, "Summary on champB", err)
	_, err = engine.ScheduleGame(ctxA, champB.ID, gameB.ID, svc.ScheduleGameInput{Venue: ptrString("Hijacked")})
	assertDeniedOrNotFound(t, "ScheduleGame on champB", err)
	_, err = engine.StartGame(ctxA, champB.ID, gameB.ID, nil)
	assertDeniedOrNotFound(t, "StartGame on champB", err)
	_, err = engine.RecordGoal(ctxA, champB.ID, gameB.ID, svc.GoalInput{Side: domain.TeamSideHome, ScorerID: rosterB1[0].ID, Period: 1})
	assertDeniedOrNotFound(t, "RecordGoal on champB", err)
	assertDeniedOrNotFound(t, "RemoveEvent on champB", engine.RemoveEvent(ctxA, champB.ID, gameB.ID, evB.ID, ptrString("x")))
	_, err = engine.FinishGame(ctxA, champB.ID, gameB.ID, nil)
	assertDeniedOrNotFound(t, "FinishGame on champB", err)
	_, err = engine.ReopenGame(ctxA, champB.ID, gameB.ID, svc.ReopenGameInput{Reason: "x"})
	assertDeniedOrNotFound(t, "ReopenGame on champB", err)

	// 2) Tenant A injecting Tenant B team/player/game IDs into Tenant A's own championship.
	_, err = engine.AddPlayer(ctxA, champA.ID, teamB1.ID, svc.AddPlayerInput{Name: "Cross", JerseyNumber: 88, Position: domain.PlayerPositionForward})
	assertDeniedOrNotFound(t, "AddPlayer injecting teamB1 under champA", err)
	_, err = engine.ScheduleGame(ctxA, champA.ID, gameB.ID, svc.ScheduleGameInput{Venue: ptrString("Cross")})
	assertDeniedOrNotFound(t, "ScheduleGame injecting gameB under champA", err)
	_, err = engine.RecordGoal(ctxA, champA.ID, gameA.ID, svc.GoalInput{
		Side:     domain.TeamSideHome,
		ScorerID: rosterB1[0].ID,
		Period:   1,
	})
	if !errors.Is(err, tenancy.ErrCrossTenantReference) {
		t.Fatalf("expected ErrCrossTenantReference using scorerB in gameA, got %v", err)
	}
	_, err = engine.RecordGoal(ctxA, champA.ID, gameA.ID, svc.GoalInput{
		Side:      domain.TeamSideHome,
		ScorerID:  rostersA[*gameA.HomeTeamID][0].ID,
		AssistIDs: []int64{rosterB1[0].ID},
		Period:    1,
	})
	if !errors.Is(err, tenancy.ErrCrossTenantReference) {
		t.Fatalf("expected ErrCrossTenantReference using assistB in gameA, got %v", err)
	}

	// Shootout cross-tenant shooter check.
	_, err = engine.RecordShootoutAttempt(ctxA, champA.ID, gameA.ID, svc.ShootoutAttemptInput{
		Side:      domain.TeamSideHome,
		ShooterID: rosterB1[0].ID,
		Scored:    true,
		Round:     1,
	})
	if !errors.Is(err, tenancy.ErrCrossTenantReference) {
		t.Fatalf("expected ErrCrossTenantReference using shooterB in gameA shootout, got %v", err)
	}

	// ExplicitGroups & ResolveTie injecting Tenant B team ID.
	champADraft, err := engine.CreateChampionship(ctxA, svc.CreateChampionshipInput{
		Name:  "Campeonato A Draft",
		City:  "Curitiba",
		Rules: &rules,
	})
	if err != nil {
		t.Fatalf("create champADraft: %v", err)
	}
	teamAD1, _ := mustEnrollTeamWithRoster(t, ctxA, engine, champADraft.ID, "AD1", nil)
	_, err = engine.DrawGroups(ctxA, champADraft.ID, svc.DrawGroupsInput{
		ExplicitGroups: map[string][]int64{
			"A": {teamAD1.ID, teamB1.ID},
		},
	})
	if !errors.Is(err, tenancy.ErrCrossTenantReference) {
		t.Fatalf("expected ErrCrossTenantReference injecting teamB1 into DrawGroups ExplicitGroups, got %v", err)
	}

	if _, err := engine.RecordGoal(ctxA, champA.ID, gameA.ID, svc.GoalInput{
		Side:     domain.TeamSideHome,
		ScorerID: rostersA[*gameA.HomeTeamID][0].ID,
		Period:   1,
	}); err != nil {
		t.Fatalf("score gameA: %v", err)
	}
	if _, err := engine.FinishGame(ctxA, champA.ID, gameA.ID, nil); err != nil {
		t.Fatalf("finish gameA cleanly: %v", err)
	}
	_, err = engine.ResolveTie(ctxA, champA.ID, svc.ResolveTieInput{
		Group:          "A",
		OrderedTeamIDs: []int64{teamA1.ID, teamB1.ID},
		Reason:         "Injetar B",
	})
	if !errors.Is(err, tenancy.ErrCrossTenantReference) {
		t.Fatalf("expected ErrCrossTenantReference injecting teamB1 into ResolveTie, got %v", err)
	}
	_ = teamA2

	// Confirm Tenant B data remained completely intact.
	reloadedChampB, _ := tenancy.FindByID[models.Championship](ctxB, champB.ID)
	if reloadedChampB.Name != "Campeonato B" {
		t.Fatalf("tenant B championship mutated unexpectedly: %+v", reloadedChampB)
	}
	evCountB, _ := tenancy.Query[models.ChampionshipGameEvent](ctxB, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_id", champB.ID)
	}).Count(ctxB)
	if evCountB != 1 {
		t.Fatalf("expected tenant B to keep exactly 1 event, got %d", evCountB)
	}
	_ = strconv.Itoa
}

func ptrString(s string) *string {
	return &s
}
