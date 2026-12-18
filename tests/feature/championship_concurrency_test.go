package feature_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"uuid"

	domain "app/championships"
	"app/database/factories"
	"app/models"
	svc "app/services/championships"
	"app/tenancy"
)

func setupConcurrentChampionship(t *testing.T, ctx context.Context, engine *svc.Engine, groupsCount int, includeThird bool) (models.Championship, []models.ChampionshipTeam, map[int64][]models.ChampionshipPlayer) {
	t.Helper()
	rules := domain.DefaultRules()
	rules.GroupsCount = groupsCount
	rules.QualifiersPerGroup = 2
	rules.HasThirdPlaceMatch = includeThird
	rules.TieBreakOrder = []domain.TieBreakCriterion{domain.TieBreakPoints}

	champ, err := engine.CreateChampionship(ctx, svc.CreateChampionshipInput{
		Name:  "Campeonato Concorrente",
		City:  "Curitiba",
		Rules: &rules,
	})
	if err != nil {
		t.Fatalf("create champ: %v", err)
	}

	teamCount := groupsCount * 2
	teams := make([]models.ChampionshipTeam, 0, teamCount)
	rosters := make(map[int64][]models.ChampionshipPlayer, teamCount)
	for i := range teamCount {
		tm, rs := mustEnrollTeamWithRoster(t, ctx, engine, champ.ID, fmt.Sprintf("Conc %02d", i+1), nil)
		teams = append(teams, tm)
		rosters[tm.ID] = rs
	}
	return champ, teams, rosters
}

func TestChampionshipConcurrentRecordGoalSameClientUUID(t *testing.T) {
	client := newConcurrentTestClient(t)
	owner := client.Create(factories.User)
	baseCtx := client.ActingAs(&owner).Context()
	engine := svc.New()

	champ, _, rosters := setupConcurrentChampionship(t, baseCtx, engine, 1, false)
	if _, err := engine.DrawGroups(baseCtx, champ.ID, svc.DrawGroupsInput{}); err != nil {
		t.Fatalf("draw groups: %v", err)
	}
	games, _ := tenancy.Query[models.ChampionshipGame](baseCtx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID)
	}).Get(baseCtx)
	game := games[0]
	if _, err := engine.StartGame(baseCtx, champ.ID, game.ID, nil); err != nil {
		t.Fatalf("start game: %v", err)
	}

	const workers = 12
	sharedUUID := uuid.New().String()
	start := make(chan struct{})
	var wg sync.WaitGroup
	ids := make([]int64, workers)
	errs := make([]error, workers)

	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ctx := client.ActingAs(&owner).Context()
			<-start
			ev, err := engine.RecordGoal(ctx, champ.ID, game.ID, svc.GoalInput{
				Side:       domain.TeamSideHome,
				ScorerID:   rosters[*game.HomeTeamID][0].ID,
				Period:     1,
				ClientUUID: &sharedUUID,
			})
			if err != nil {
				errs[idx] = err
				return
			}
			ids[idx] = ev.ID
		}(i)
	}

	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d unexpected error: %v", i, err)
		}
		if ids[i] == 0 || ids[i] != ids[0] {
			t.Fatalf("worker %d returned event ID %d, want identical %d", i, ids[i], ids[0])
		}
	}

	evCount, err := tenancy.QueryWithTrashed[models.ChampionshipGameEvent](baseCtx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_game_id", game.ID)
	}).Count(baseCtx)
	if err != nil || evCount != 1 {
		t.Fatalf("expected exactly 1 event row, got %d (err=%v)", evCount, err)
	}

	reloaded, err := tenancy.FindByID[models.ChampionshipGame](baseCtx, game.ID)
	if err != nil {
		t.Fatalf("reload game: %v", err)
	}
	if reloaded.HomeRegularScore != 1 || reloaded.AwayRegularScore != 0 {
		t.Fatalf("expected score 1-0, got %d-%d", reloaded.HomeRegularScore, reloaded.AwayRegularScore)
	}
}

func TestChampionshipConcurrentRecordShootoutSameClientUUID(t *testing.T) {
	client := newConcurrentTestClient(t)
	owner := client.Create(factories.User)
	baseCtx := client.ActingAs(&owner).Context()
	engine := svc.New()

	champ, _, rosters := setupConcurrentChampionship(t, baseCtx, engine, 2, false)
	if _, err := engine.DrawGroups(baseCtx, champ.ID, svc.DrawGroupsInput{}); err != nil {
		t.Fatalf("draw groups: %v", err)
	}
	groupGames, _ := tenancy.Query[models.ChampionshipGame](baseCtx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("phase", domain.GamePhaseGroup)
	}).OrderBy("slot_key").Get(baseCtx)
	for _, g := range groupGames {
		playQuickChampionshipGame(t, baseCtx, engine, champ.ID, g, 2, 0, rosters)
	}
	if _, err := engine.GenerateBracket(baseCtx, champ.ID); err != nil {
		t.Fatalf("generate bracket: %v", err)
	}

	sf1 := championshipGameBySlotKey(t, baseCtx, champ.ID, "SF1")
	if _, err := engine.StartGame(baseCtx, champ.ID, sf1.ID, nil); err != nil {
		t.Fatalf("start SF-1: %v", err)
	}

	const workers = 12
	sharedUUID := uuid.New().String()
	start := make(chan struct{})
	var wg sync.WaitGroup
	ids := make([]int64, workers)
	errs := make([]error, workers)

	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ctx := client.ActingAs(&owner).Context()
			<-start
			ev, err := engine.RecordShootoutAttempt(ctx, champ.ID, sf1.ID, svc.ShootoutAttemptInput{
				Side:       domain.TeamSideHome,
				ShooterID:  rosters[*sf1.HomeTeamID][0].ID,
				Scored:     true,
				Round:      1,
				ClientUUID: &sharedUUID,
			})
			if err != nil {
				errs[idx] = err
				return
			}
			ids[idx] = ev.ID
		}(i)
	}

	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d unexpected error: %v", i, err)
		}
		if ids[i] == 0 || ids[i] != ids[0] {
			t.Fatalf("worker %d returned shootout ID %d, want %d", i, ids[i], ids[0])
		}
	}

	evCount, err := tenancy.QueryWithTrashed[models.ChampionshipGameEvent](baseCtx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_game_id", sf1.ID)
	}).Count(baseCtx)
	if err != nil || evCount != 1 {
		t.Fatalf("expected 1 shootout event row, got %d (err=%v)", evCount, err)
	}

	reloaded, _ := tenancy.FindByID[models.ChampionshipGame](baseCtx, sf1.ID)
	if !reloaded.WentToShootout || reloaded.HomeShootoutScore != 1 || reloaded.AwayShootoutScore != 0 {
		t.Fatalf("expected shootout 1-0, got %+v", reloaded)
	}
}

func TestChampionshipConcurrentDrawGroups(t *testing.T) {
	client := newConcurrentTestClient(t)
	owner := client.Create(factories.User)
	baseCtx := client.ActingAs(&owner).Context()
	engine := svc.New().WithRandom(func(min, max int) int {
		return min
	})

	champ, _, _ := setupConcurrentChampionship(t, baseCtx, engine, 2, true)

	const workers = 12
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, workers)

	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ctx := client.ActingAs(&owner).Context()
			<-start
			_, errs[idx] = engine.DrawGroups(ctx, champ.ID, svc.DrawGroupsInput{})
		}(i)
	}

	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d drawGroups error: %v", i, err)
		}
	}

	gameCount, err := tenancy.Query[models.ChampionshipGame](baseCtx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("phase", domain.GamePhaseGroup)
	}).Count(baseCtx)
	if err != nil || gameCount != 2 {
		t.Fatalf("expected exact 2 group games without duplicates, got %d (err=%v)", gameCount, err)
	}

	auditCount, err := tenancy.Query[models.ChampionshipAuditLog](baseCtx, func(q *tenancy.Filter[models.ChampionshipAuditLog]) *tenancy.Filter[models.ChampionshipAuditLog] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("action", "groups_drawn")
	}).Count(baseCtx)
	if err != nil || auditCount != 1 {
		t.Fatalf("expected exact 1 groups_drawn audit log, got %d (err=%v)", auditCount, err)
	}
}

func TestChampionshipConcurrentGenerateBracket(t *testing.T) {
	client := newConcurrentTestClient(t)
	owner := client.Create(factories.User)
	baseCtx := client.ActingAs(&owner).Context()
	engine := svc.New()

	champ, _, rosters := setupConcurrentChampionship(t, baseCtx, engine, 2, true)
	if _, err := engine.DrawGroups(baseCtx, champ.ID, svc.DrawGroupsInput{}); err != nil {
		t.Fatalf("draw groups: %v", err)
	}
	groupGames, _ := tenancy.Query[models.ChampionshipGame](baseCtx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("phase", domain.GamePhaseGroup)
	}).OrderBy("slot_key").Get(baseCtx)
	for _, g := range groupGames {
		playQuickChampionshipGame(t, baseCtx, engine, champ.ID, g, 2, 1, rosters)
	}

	const workers = 12
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, workers)

	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ctx := client.ActingAs(&owner).Context()
			<-start
			_, errs[idx] = engine.GenerateBracket(ctx, champ.ID)
		}(i)
	}

	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d generateBracket error: %v", i, err)
		}
	}

	koCount, err := tenancy.Query[models.ChampionshipGame](baseCtx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID).WhereNe("phase", domain.GamePhaseGroup)
	}).Count(baseCtx)
	if err != nil || koCount != 4 {
		t.Fatalf("expected exact 4 knockout slots (SF1, SF2, 3RD, FINAL), got %d (err=%v)", koCount, err)
	}
}

func TestChampionshipConcurrentFinishGame(t *testing.T) {
	client := newConcurrentTestClient(t)
	owner := client.Create(factories.User)
	baseCtx := client.ActingAs(&owner).Context()
	engine := svc.New()

	champ, _, rosters := setupConcurrentChampionship(t, baseCtx, engine, 2, true)
	if _, err := engine.DrawGroups(baseCtx, champ.ID, svc.DrawGroupsInput{}); err != nil {
		t.Fatalf("draw groups: %v", err)
	}
	groupGames, _ := tenancy.Query[models.ChampionshipGame](baseCtx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("phase", domain.GamePhaseGroup)
	}).OrderBy("slot_key").Get(baseCtx)
	for _, g := range groupGames {
		playQuickChampionshipGame(t, baseCtx, engine, champ.ID, g, 2, 0, rosters)
	}
	if _, err := engine.GenerateBracket(baseCtx, champ.ID); err != nil {
		t.Fatalf("generate bracket: %v", err)
	}

	sf1 := championshipGameBySlotKey(t, baseCtx, champ.ID, "SF1")
	if _, err := engine.StartGame(baseCtx, champ.ID, sf1.ID, nil); err != nil {
		t.Fatalf("start SF-1: %v", err)
	}
	if _, err := engine.RecordGoal(baseCtx, champ.ID, sf1.ID, svc.GoalInput{
		Side: domain.TeamSideHome, ScorerID: rosters[*sf1.HomeTeamID][0].ID, Period: 1,
	}); err != nil {
		t.Fatalf("goal SF-1: %v", err)
	}

	const workers = 12
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, workers)
	finished := make([]models.ChampionshipGame, workers)

	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ctx := client.ActingAs(&owner).Context()
			<-start
			finished[idx], errs[idx] = engine.FinishGame(ctx, champ.ID, sf1.ID, nil)
		}(i)
	}

	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d unexpected FinishGame error: %v", i, err)
		}
		if finished[i].WinnerTeamID == nil || *finished[i].WinnerTeamID != *sf1.HomeTeamID {
			t.Fatalf("unexpected winner in worker %d: %+v", i, finished[i].WinnerTeamID)
		}
	}

	auditCount, err := tenancy.Query[models.ChampionshipAuditLog](baseCtx, func(q *tenancy.Filter[models.ChampionshipAuditLog]) *tenancy.Filter[models.ChampionshipAuditLog] {
		return q.WhereEq("championship_id", champ.ID).
			WhereEq("championship_game_id", sf1.ID).
			WhereEq("action", "game_finished")
	}).Count(baseCtx)
	if err != nil || auditCount != 1 {
		t.Fatalf("expected exactly 1 game_finished audit log for SF-1, got %d (err=%v)", auditCount, err)
	}

	finalSlot := championshipGameBySlotKey(t, baseCtx, champ.ID, "FINAL")
	thirdSlot := championshipGameBySlotKey(t, baseCtx, champ.ID, "3RD")
	if finalSlot.HomeTeamID == nil || *finalSlot.HomeTeamID != *sf1.HomeTeamID {
		t.Fatalf("expected FINAL home team propagated %d, got %v", *sf1.HomeTeamID, finalSlot.HomeTeamID)
	}
	if thirdSlot.HomeTeamID == nil || *thirdSlot.HomeTeamID != *sf1.AwayTeamID {
		t.Fatalf("expected 3RD home team propagated %d, got %v", *sf1.AwayTeamID, thirdSlot.HomeTeamID)
	}
}
