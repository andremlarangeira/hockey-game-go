package feature_test

import (
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/numeric"
	"go.laravel.com/schema"

	"app/database/factories"
	"app/models"
	"app/tenancy"
	"app/tests"
)

func TestMigrationsCreateExpectedSchemaAndExcludeRemovedTables(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	expectedTables := []string{
		"users",
		"sessions",
		"cache",
		"cache_locks",
		"players",
		"matches",
		"goals",
		"match_players",
		"championships",
		"championship_teams",
		"championship_players",
		"championship_games",
		"championship_game_events",
		"championship_audit_logs",
		"player_relinks",
	}

	for _, tbl := range expectedTables {
		ok, err := schema.HasTable(ctx, tbl)
		if err != nil {
			t.Fatalf("HasTable(%s): %v", tbl, err)
		}
		if !ok {
			t.Fatalf("expected table %q to exist", tbl)
		}
	}

	removedTables := []string{
		"jobs",
		"job_batches",
		"failed_jobs",
		"passkeys",
		"password_reset_tokens",
	}
	for _, tbl := range removedTables {
		ok, err := schema.HasTable(ctx, tbl)
		if err != nil {
			t.Fatalf("HasTable(%s): %v", tbl, err)
		}
		if ok {
			t.Fatalf("removed infrastructure table %q must not exist", tbl)
		}
	}

	for _, col := range []string{"two_factor_secret", "two_factor_recovery_codes", "two_factor_confirmed_at"} {
		has, err := schema.HasColumn(ctx, "users", col)
		if err != nil {
			t.Fatalf("HasColumn(users, %s): %v", col, err)
		}
		if has {
			t.Fatalf("users must not have 2FA column %q", col)
		}
	}

	requiredColumns := map[string][]string{
		"users":                    {"id", "name", "email", "password", "remember_token", "logo_path", "primary_color", "secondary_color", "created_at", "updated_at"},
		"players":                  {"id", "user_id", "name", "jersey_number", "photo_path", "level", "present", "presence_changed_at", "archived_at", "public_token_hash", "public_token_enc", "public_enabled_at", "created_at", "updated_at"},
		"matches":                  {"id", "user_id", "client_uuid", "home_score", "away_score", "settings", "roster", "timeline", "started_at", "finished_at", "public_token_hash", "public_token_enc", "public_enabled_at", "created_at", "updated_at"},
		"goals":                    {"id", "user_id", "match_id", "team", "scorer_id", "assist_id", "scorer_name", "assist_name", "period", "elapsed_seconds", "remaining_seconds", "recorded_at", "created_at", "updated_at"},
		"match_players":            {"id", "match_id", "user_id", "player_id", "player_name", "team", "present", "created_at", "updated_at"},
		"championships":            {"id", "user_id", "name", "city", "venue", "starts_on", "ends_on", "status", "rules", "manual_tie_resolutions", "drawn_at", "bracket_generated_at", "completed_at", "public_token_hash", "public_token_enc", "public_enabled_at", "created_at", "updated_at"},
		"championship_teams":       {"id", "user_id", "championship_id", "name", "short_name", "primary_color", "secondary_color", "logo_path", "group_code", "group_draw_order", "seed_pot", "created_at", "updated_at"},
		"championship_players":     {"id", "user_id", "championship_id", "championship_team_id", "name", "jersey_number", "position", "is_goalkeeper", "created_at", "updated_at"},
		"championship_games":       {"id", "user_id", "championship_id", "phase", "group_code", "round_number", "leg_number", "slot_key", "bracket_position", "home_source", "away_source", "home_team_id", "away_team_id", "venue", "scheduled_at", "status", "is_bye", "home_regular_score", "away_regular_score", "went_to_overtime", "went_to_shootout", "home_shootout_score", "away_shootout_score", "winner_team_id", "started_at", "finished_at", "created_at", "updated_at"},
		"championship_game_events": {"id", "user_id", "championship_id", "championship_game_id", "client_uuid", "type", "side", "team_id", "primary_player_id", "first_assist_player_id", "second_assist_player_id", "period", "is_overtime", "elapsed_seconds", "remaining_seconds", "shootout_round", "shootout_scored", "period_mark_type", "recorded_at", "deleted_at", "created_at", "updated_at"},
		"championship_audit_logs":  {"id", "user_id", "championship_id", "championship_game_id", "actor_user_id", "action", "reason", "before_snapshot", "after_snapshot", "recorded_at", "created_at", "updated_at"},
		"player_relinks":           {"id", "table_name", "row_id", "column_name", "player_id", "created_at"},
	}

	for tbl, cols := range requiredColumns {
		ok, err := schema.HasColumns(ctx, tbl, cols...)
		if err != nil {
			t.Fatalf("HasColumns(%s): %v", tbl, err)
		}
		if !ok {
			t.Fatalf("table %s missing one or more expected columns: %v", tbl, cols)
		}
	}

	for _, tbl := range []string{"players", "matches", "championships"} {
		hasOld, err := schema.HasColumn(ctx, tbl, "public_token")
		if err != nil {
			t.Fatalf("HasColumn(%s, public_token): %v", tbl, err)
		}
		if hasOld {
			t.Fatalf("table %s must not have plaintext public_token column", tbl)
		}
	}

	// Ensure every index name stays within PostgreSQL's 63-byte identifier limit.
	for _, tbl := range expectedTables {
		indexes, err := schema.Indexes(ctx, tbl)
		if err != nil {
			t.Fatalf("Indexes(%s): %v", tbl, err)
		}
		for _, idx := range indexes {
			if len(idx.Name) > 63 {
				t.Fatalf("index %q on %s exceeds 63 chars (%d)", idx.Name, tbl, len(idx.Name))
			}
		}
	}

	hasGoalsMatchIdx, err := schema.HasIndex(ctx, "goals", "goals_match_id_index")
	if err != nil {
		t.Fatalf("HasIndex(goals, goals_match_id_index): %v", err)
	}
	if !hasGoalsMatchIdx {
		t.Fatal("expected goals table to have index goals_match_id_index")
	}
	hasGoalsMatchColIdx, err := schema.HasIndex(ctx, "goals", "match_id")
	if err != nil {
		t.Fatalf("HasIndex(goals, match_id): %v", err)
	}
	if !hasGoalsMatchColIdx {
		t.Fatal("expected goals table to have index on match_id")
	}
}

// Ported from PHP ChampionshipSchemaAndTenancyTest (case 1/7).
func TestChampionshipSchemaIsolatesAllSixModelsByTenant(t *testing.T) {
	client := tests.New(t)
	tenantA := client.Create(factories.User)
	tenantB := client.Create(factories.User)

	ctxA := client.ActingAs(&tenantA).Context()
	ctxB := client.ActingAs(&tenantB).Context()

	champA := models.Championship{
		Name:   "Copa Tenant A",
		City:   "São Paulo",
		Status: models.ChampionshipStatusDraft,
		Rules:  db.NewJSON(models.DefaultChampionshipRules()),
	}
	if err := tenancy.Create(ctxA, &champA); err != nil {
		t.Fatalf("create champA: %v", err)
	}

	teamA1 := models.ChampionshipTeam{ChampionshipID: champA.ID, Name: "Tigres"}
	teamA2 := models.ChampionshipTeam{ChampionshipID: champA.ID, Name: "Lobos"}
	if err := tenancy.Create(ctxA, &teamA1); err != nil {
		t.Fatalf("create teamA1: %v", err)
	}
	if err := tenancy.Create(ctxA, &teamA2); err != nil {
		t.Fatalf("create teamA2: %v", err)
	}

	playerA := models.ChampionshipPlayer{
		ChampionshipID:     champA.ID,
		ChampionshipTeamID: teamA1.ID,
		Name:               "Atleta A",
		JerseyNumber:       10,
	}
	if err := tenancy.Create(ctxA, &playerA); err != nil {
		t.Fatalf("create playerA: %v", err)
	}

	gameA := models.ChampionshipGame{
		ChampionshipID: champA.ID,
		Phase:          models.GamePhaseGroup,
		SlotKey:        "G-A-L1-1-2",
		HomeSource:     "team:1",
		AwaySource:     "team:2",
		HomeTeamID:     &teamA1.ID,
		AwayTeamID:     &teamA2.ID,
	}
	if err := tenancy.Create(ctxA, &gameA); err != nil {
		t.Fatalf("create gameA: %v", err)
	}

	sideHome := models.TeamSideHome
	period := 1
	eventA := models.ChampionshipGameEvent{
		ChampionshipID:     champA.ID,
		ChampionshipGameID: gameA.ID,
		Type:               models.GameEventTypeGoal,
		Side:               &sideHome,
		TeamID:             &teamA1.ID,
		PrimaryPlayerID:    &playerA.ID,
		Period:             &period,
		RecordedAt:         client.Now(),
	}
	if err := tenancy.Create(ctxA, &eventA); err != nil {
		t.Fatalf("create eventA: %v", err)
	}

	reason := "Sorteio inicial"
	auditA := models.ChampionshipAuditLog{
		ChampionshipID:     champA.ID,
		ChampionshipGameID: &gameA.ID,
		ActorUserID:        tenantA.ID,
		Action:             "groups_drawn",
		Reason:             &reason,
		RecordedAt:         client.Now(),
	}
	if err := tenancy.Create(ctxA, &auditA); err != nil {
		t.Fatalf("create auditA: %v", err)
	}

	if champA.UserID != tenantA.ID || teamA1.UserID != tenantA.ID || playerA.UserID != tenantA.ID ||
		gameA.UserID != tenantA.ID || eventA.UserID != tenantA.ID || auditA.UserID != tenantA.ID {
		t.Fatal("expected all 6 models to inherit tenant A user_id")
	}

	// Tenant B cannot see any of Tenant A's 6 championship models.
	assertCount := func(got int, err error, label string, want int) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s count: %v", label, err)
		}
		if got != want {
			t.Fatalf("%s count = %d, want %d", label, got, want)
		}
	}

	c, err := tenancy.Query[models.Championship](ctxB, nil).Count(ctxB)
	assertCount(c, err, "tenantB championships", 0)
	if _, err := tenancy.FindByID[models.Championship](ctxB, champA.ID); !db.IsNotFound(err) {
		t.Fatalf("expected not found for tenantB reading champA, got %v", err)
	}
	c, err = tenancy.Query[models.ChampionshipTeam](ctxB, nil).Count(ctxB)
	assertCount(c, err, "tenantB teams", 0)
	c, err = tenancy.Query[models.ChampionshipPlayer](ctxB, nil).Count(ctxB)
	assertCount(c, err, "tenantB players", 0)
	c, err = tenancy.Query[models.ChampionshipGame](ctxB, nil).Count(ctxB)
	assertCount(c, err, "tenantB games", 0)
	c, err = tenancy.Query[models.ChampionshipGameEvent](ctxB, nil).Count(ctxB)
	assertCount(c, err, "tenantB events", 0)
	c, err = tenancy.Query[models.ChampionshipAuditLog](ctxB, nil).Count(ctxB)
	assertCount(c, err, "tenantB audit_logs", 0)

	// Tenant A sees all records and relationships.
	c, err = tenancy.Query[models.Championship](ctxA, nil).Count(ctxA)
	assertCount(c, err, "tenantA championships", 1)
	c, err = model.Related[models.ChampionshipTeam](&champA, "teams").Count(ctxA)
	assertCount(c, err, "champA teams", 2)
	c, err = model.Related[models.ChampionshipPlayer](&champA, "players").Count(ctxA)
	assertCount(c, err, "champA players", 1)
	c, err = model.Related[models.ChampionshipGame](&champA, "games").Count(ctxA)
	assertCount(c, err, "champA games", 1)
	c, err = model.Related[models.ChampionshipGameEvent](&champA, "events").Count(ctxA)
	assertCount(c, err, "champA events", 1)
	c, err = model.Related[models.ChampionshipAuditLog](&champA, "audit_logs").Count(ctxA)
	assertCount(c, err, "champA audit_logs", 1)
}

// Ported from PHP ChampionshipSchemaAndTenancyTest (case 2/7).
func TestChampionshipTeamNameUniquePerChampionship(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	champ1 := client.Create(factories.Championship.For("user", user), func(c *models.Championship) { c.Name = "Copa Verão" })
	champ2 := client.Create(factories.Championship.For("user", user), func(c *models.Championship) { c.Name = "Copa Inverno" })

	client.Create(factories.ChampionshipTeam.For("championship", champ1), func(team *models.ChampionshipTeam) {
		team.UserID = user.ID
		team.Name = "Tigres do Sul"
	})
	client.Create(factories.ChampionshipTeam.For("championship", champ2), func(team *models.ChampionshipTeam) {
		team.UserID = user.ID
		team.Name = "Tigres do Sul"
	})

	dup := models.ChampionshipTeam{
		UserID:         user.ID,
		ChampionshipID: champ1.ID,
		Name:           "Tigres do Sul",
	}
	err := model.Create(client.Context(), &dup)
	if !db.IsUniqueViolation(err) {
		t.Fatalf("expected unique violation for duplicate team name in same championship, got %v", err)
	}
}

// Ported from PHP ChampionshipSchemaAndTenancyTest (case 3/7).
func TestChampionshipTeamGroupDrawOrderUniquePerGroup(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	champ := client.Create(factories.Championship.For("user", user))
	groupA := "A"
	order1 := 1

	client.Create(factories.ChampionshipTeam.For("championship", champ), func(team *models.ChampionshipTeam) {
		team.UserID = user.ID
		team.Name = "Time 1"
		team.GroupCode = &groupA
		team.GroupDrawOrder = &order1
	})

	dup := models.ChampionshipTeam{
		UserID:         user.ID,
		ChampionshipID: champ.ID,
		Name:           "Time 2",
		GroupCode:      &groupA,
		GroupDrawOrder: &order1,
	}
	err := model.Create(client.Context(), &dup)
	if !db.IsUniqueViolation(err) {
		t.Fatalf("expected unique violation for duplicate group_draw_order in same group, got %v", err)
	}
}

// Ported from PHP ChampionshipSchemaAndTenancyTest (case 4/7).
func TestChampionshipPlayerJerseyNumberUniquePerTeam(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	// Casual pickup player wearing #10 does not conflict with championship rosters.
	client.Create(factories.Player.For("user", user), func(p *models.Player) {
		p.Name = "Peladeiro Dez"
		p.JerseyNumber = 10
		p.Level = numeric.MustParse("4.0")
	})

	champ := client.Create(factories.Championship.For("user", user))
	tigres := client.Create(factories.ChampionshipTeam.For("championship", champ), func(team *models.ChampionshipTeam) {
		team.UserID = user.ID
		team.Name = "Tigres"
	})
	lobos := client.Create(factories.ChampionshipTeam.For("championship", champ), func(team *models.ChampionshipTeam) {
		team.UserID = user.ID
		team.Name = "Lobos"
	})

	client.Create(factories.ChampionshipPlayer.For("team", tigres), func(p *models.ChampionshipPlayer) {
		p.UserID = user.ID
		p.ChampionshipID = champ.ID
		p.Name = "Camisa 10 Tigres"
		p.JerseyNumber = 10
		p.Position = models.PlayerPositionForward
	})

	lobosTen := client.Create(factories.ChampionshipPlayer.For("team", lobos), func(p *models.ChampionshipPlayer) {
		p.UserID = user.ID
		p.ChampionshipID = champ.ID
		p.Name = "Camisa 10 Lobos"
		p.JerseyNumber = 10
		p.Position = models.PlayerPositionDefender
	})
	if lobosTen.JerseyNumber != 10 {
		t.Fatalf("expected jersey_number 10, got %d", lobosTen.JerseyNumber)
	}

	dup := models.ChampionshipPlayer{
		UserID:             user.ID,
		ChampionshipID:     champ.ID,
		ChampionshipTeamID: tigres.ID,
		Name:               "Outro 10 Tigres",
		JerseyNumber:       10,
	}
	err := model.Create(client.Context(), &dup)
	if !db.IsUniqueViolation(err) {
		t.Fatalf("expected unique violation for duplicate jersey_number on same team, got %v", err)
	}
}

// Ported from PHP ChampionshipSchemaAndTenancyTest (case 5/7).
func TestChampionshipGameSlotKeyAndFixtureUniques(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	champ1 := client.Create(factories.Championship.For("user", user))
	champ2 := client.Create(factories.Championship.For("user", user))
	t1 := client.Create(factories.ChampionshipTeam.For("championship", champ1), func(team *models.ChampionshipTeam) {
		team.UserID = user.ID
		team.Name = "Tigres"
	})
	t2 := client.Create(factories.ChampionshipTeam.For("championship", champ1), func(team *models.ChampionshipTeam) {
		team.UserID = user.ID
		team.Name = "Lobos"
	})

	groupA := "A"
	client.Create(factories.ChampionshipGame.For("championship", champ1), func(g *models.ChampionshipGame) {
		g.UserID = user.ID
		g.Phase = models.GamePhaseGroup
		g.GroupCode = &groupA
		g.LegNumber = 1
		g.SlotKey = "G-A-L1-1-2"
		g.HomeTeamID = &t1.ID
		g.AwayTeamID = &t2.ID
	})

	// Same slot_key in a different championship is allowed.
	client.Create(factories.ChampionshipGame.For("championship", champ2), func(g *models.ChampionshipGame) {
		g.UserID = user.ID
		g.Phase = models.GamePhaseSemiFinal
		g.GroupCode = nil
		g.SlotKey = "G-A-L1-1-2"
	})

	// Duplicate slot_key in same championship is rejected.
	dupSlot := models.ChampionshipGame{
		UserID:         user.ID,
		ChampionshipID: champ1.ID,
		Phase:          models.GamePhaseSemiFinal,
		SlotKey:        "G-A-L1-1-2",
		HomeSource:     "w1",
		AwaySource:     "w2",
	}
	if err := model.Create(client.Context(), &dupSlot); !db.IsUniqueViolation(err) {
		t.Fatalf("expected unique violation for duplicate slot_key, got %v", err)
	}

	// Duplicate group fixture in same championship is rejected even with a different slot_key.
	dupFixture := models.ChampionshipGame{
		UserID:         user.ID,
		ChampionshipID: champ1.ID,
		Phase:          models.GamePhaseGroup,
		GroupCode:      &groupA,
		LegNumber:      1,
		SlotKey:        "G-A-L1-ALT",
		HomeSource:     "team:1",
		AwaySource:     "team:2",
		HomeTeamID:     &t1.ID,
		AwayTeamID:     &t2.ID,
	}
	if err := model.Create(client.Context(), &dupFixture); !db.IsUniqueViolation(err) {
		t.Fatalf("expected unique violation for duplicate fixture, got %v", err)
	}
}

// Ported from PHP ChampionshipSchemaAndTenancyTest (case 6/7).
func TestChampionshipRulesRoundTripPreservesAllFieldsAndEnums(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	customRules := models.ChampionshipRules{
		GroupsCount:                  3,
		QualifiersPerGroup:           2,
		ExtraBestQualifiers:          2,
		DoubleRoundRobin:             true,
		PointsWin:                    3,
		PointsDraw:                   1,
		PointsLoss:                   0,
		AllowGroupOvertimeOrShootout: true,
		PointsOvertimeWin:            2,
		PointsOvertimeLoss:           1,
		TieBreakOrder: []models.TieBreakCriterion{
			models.TieBreakPoints,
			models.TieBreakWins,
			models.TieBreakHeadToHead,
			models.TieBreakGoalDifference,
			models.TieBreakGoalsFor,
			models.TieBreakFewestGoalsAgainst,
			models.TieBreakManualDraw,
		},
		PeriodMinutes:         15,
		PeriodsCount:          3,
		RestSeconds:           180,
		CountdownSeconds:      3,
		OvertimeMinutes:       5,
		KnockoutTieResolution: models.KnockoutTieResolutionShootoutOnly,
		HasThirdPlaceMatch:    false,
		MaxAssistsPerGoal:     1,
	}

	champ := client.Create(factories.Championship.For("user", user), func(c *models.Championship) {
		c.Status = models.ChampionshipStatusDraft
		c.Rules = db.NewJSON(customRules)
	})

	reloaded, err := model.Find[models.Championship](client.Context(), champ.ID)
	if err != nil {
		t.Fatalf("reload championship: %v", err)
	}

	if reloaded.Status != models.ChampionshipStatusDraft {
		t.Fatalf("status = %q, want draft", reloaded.Status)
	}
	if reloaded.Rules.V.TotalQualifiers() != 8 {
		t.Fatalf("TotalQualifiers() = %d, want 8", reloaded.Rules.V.TotalQualifiers())
	}
	if reloaded.Rules.V.KnockoutTieResolution != models.KnockoutTieResolutionShootoutOnly {
		t.Fatalf("KnockoutTieResolution = %q, want shootout_only", reloaded.Rules.V.KnockoutTieResolution)
	}
	if !slices.Equal(reloaded.Rules.V.TieBreakOrder, customRules.TieBreakOrder) {
		t.Fatalf("TieBreakOrder mismatch: got %v, want %v", reloaded.Rules.V.TieBreakOrder, customRules.TieBreakOrder)
	}
	if reloaded.Rules.V.HasThirdPlaceMatch || reloaded.Rules.V.PeriodMinutes != 15 || reloaded.Rules.V.MaxAssistsPerGoal != 1 {
		t.Fatalf("rules mismatch: %+v", reloaded.Rules.V)
	}
}

// Ported from PHP ChampionshipSchemaAndTenancyTest (case 7/7).
func TestChampionshipGameEventsSoftDeletePreservesAuditHistory(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	champ := client.Create(factories.Championship.For("user", user))
	game := client.Create(factories.ChampionshipGame.For("championship", champ), func(g *models.ChampionshipGame) {
		g.UserID = user.ID
		g.Status = models.GameStatusLive
	})

	ev := client.Create(factories.ChampionshipGameEvent.For("game", game), func(e *models.ChampionshipGameEvent) {
		e.UserID = user.ID
		e.ChampionshipID = champ.ID
	})

	deletedAt := client.Now()
	if err := model.Update(client.Context(), &ev, db.Values{"deleted_at": deletedAt}); err != nil {
		t.Fatalf("soft-delete event: %v", err)
	}

	activeCount, err := model.Related[models.ChampionshipGameEvent](&game, "events").Count(client.Context())
	if err != nil {
		t.Fatalf("count active events: %v", err)
	}
	if activeCount != 0 {
		t.Fatalf("expected 0 active events, got %d", activeCount)
	}

	scopeCount, err := model.Query[models.ChampionshipGameEvent]().
		WhereEq("championship_game_id", game.ID).
		Scope(models.WithoutDeletedEvents).
		Count(client.Context())
	if err != nil {
		t.Fatalf("count via WithoutDeletedEvents scope: %v", err)
	}
	if scopeCount != 0 {
		t.Fatalf("expected 0 events via WithoutDeletedEvents, got %d", scopeCount)
	}

	allEvents, err := model.Related[models.ChampionshipGameEvent](&game, "all_events").Get(client.Context())
	if err != nil {
		t.Fatalf("load all_events: %v", err)
	}
	if len(allEvents) != 1 || !allEvents[0].IsDeleted() || allEvents[0].DeletedAt == nil {
		t.Fatalf("expected 1 soft-deleted event in all_events, got %+v", allEvents)
	}
}

func TestSchemaEnforcesDomainUniqueConstraints(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	user1 := client.Create(factories.User)
	user2 := client.Create(factories.User)

	// players(user_id, jersey_number)
	p1 := client.Create(factories.Player.For("user", user1), func(p *models.Player) {
		p.JerseyNumber = 10
	})
	// Different user with same jersey is allowed.
	client.Create(factories.Player.For("user", user2), func(p *models.Player) {
		p.JerseyNumber = 10
	})
	dupPlayer := models.NewPlayer("Duplicado", 10, numeric.MustParse("3.0"))
	dupPlayer.UserID = user1.ID
	if err := model.Create(ctx, &dupPlayer); !db.IsUniqueViolation(err) {
		t.Fatalf("expected unique violation on players(user_id, jersey_number), got %v", err)
	}

	// matches(user_id, client_uuid): same client_uuid allowed across tenants, rejected within same tenant, multiple NULLs allowed.
	matchUUID := uuid.NewV7()
	m1 := client.Create(factories.HockeyMatch.For("user", user1), func(m *models.HockeyMatch) {
		m.ClientUUID = &matchUUID
	})
	otherTenantMatch := models.HockeyMatch{
		UserID:     user2.ID,
		ClientUUID: &matchUUID,
		Settings:   m1.Settings,
		Roster:     m1.Roster,
	}
	if err := model.Create(ctx, &otherTenantMatch); err != nil {
		t.Fatalf("expected same client_uuid on different tenant to succeed, got %v", err)
	}
	dupSameTenantMatch := models.HockeyMatch{
		UserID:     user1.ID,
		ClientUUID: &matchUUID,
		Settings:   m1.Settings,
		Roster:     m1.Roster,
	}
	if err := model.Create(ctx, &dupSameTenantMatch); !db.IsUniqueViolation(err) {
		t.Fatalf("expected unique violation on matches(user_id, client_uuid), got %v", err)
	}
	for i := range 2 {
		nilUUIDMatch := models.HockeyMatch{
			UserID:   user1.ID,
			Settings: m1.Settings,
			Roster:   m1.Roster,
		}
		if err := model.Create(ctx, &nilUUIDMatch); err != nil {
			t.Fatalf("expected nil client_uuid match #%d to succeed, got %v", i+1, err)
		}
	}

	// match_players(match_id, player_id)
	client.Create(factories.MatchPlayer.For("hockey_match", m1), func(mp *models.MatchPlayer) {
		mp.UserID = user1.ID
		mp.PlayerID = &p1.ID
	})
	dupMP := models.NewMatchPlayer(m1.ID, p1.Name, "home")
	dupMP.UserID = user1.ID
	dupMP.PlayerID = &p1.ID
	if err := model.Create(ctx, &dupMP); !db.IsUniqueViolation(err) {
		t.Fatalf("expected unique violation on match_players(match_id, player_id), got %v", err)
	}

	// championship_game_events(championship_game_id, client_uuid)
	champ := client.Create(factories.Championship.For("user", user1))
	game := client.Create(factories.ChampionshipGame.For("championship", champ), func(g *models.ChampionshipGame) {
		g.UserID = user1.ID
	})
	evUUID := uuid.NewV7()
	client.Create(factories.ChampionshipGameEvent.For("game", game), func(e *models.ChampionshipGameEvent) {
		e.UserID = user1.ID
		e.ChampionshipID = champ.ID
		e.ClientUUID = &evUUID
	})
	dupEv := models.ChampionshipGameEvent{
		UserID:             user1.ID,
		ChampionshipID:     champ.ID,
		ChampionshipGameID: game.ID,
		ClientUUID:         &evUUID,
		Type:               models.GameEventTypeGoal,
		RecordedAt:         client.Now(),
	}
	if err := model.Create(ctx, &dupEv); !db.IsUniqueViolation(err) {
		t.Fatalf("expected unique violation on championship_game_events(championship_game_id, client_uuid), got %v", err)
	}

	// public_token_hash unique on players, matches, championships (64 chars to match char(64) across Postgres & SQLite).
	playerHash := strings.Repeat("a", 64)
	if err := model.Update(ctx, &p1, db.Values{"public_token_hash": playerHash}); err != nil {
		t.Fatalf("set player public_token_hash: %v", err)
	}
	p2 := client.Create(factories.Player.For("user", user2))
	if err := model.Update(ctx, &p2, db.Values{"public_token_hash": playerHash}); !db.IsUniqueViolation(err) {
		t.Fatalf("expected unique violation on players.public_token_hash, got %v", err)
	}

	matchHash := strings.Repeat("b", 64)
	if err := model.Update(ctx, &m1, db.Values{"public_token_hash": matchHash}); err != nil {
		t.Fatalf("set match public_token_hash: %v", err)
	}
	m2 := client.Create(factories.HockeyMatch.For("user", user2))
	if err := model.Update(ctx, &m2, db.Values{"public_token_hash": matchHash}); !db.IsUniqueViolation(err) {
		t.Fatalf("expected unique violation on matches.public_token_hash, got %v", err)
	}

	champHash := strings.Repeat("c", 64)
	if err := model.Update(ctx, &champ, db.Values{"public_token_hash": champHash}); err != nil {
		t.Fatalf("set championship public_token_hash: %v", err)
	}
	champ2 := client.Create(factories.Championship.For("user", user2))
	if err := model.Update(ctx, &champ2, db.Values{"public_token_hash": champHash}); !db.IsUniqueViolation(err) {
		t.Fatalf("expected unique violation on championships.public_token_hash, got %v", err)
	}

	// player_relinks(table_name, row_id, column_name)
	client.Create(factories.PlayerRelink, func(r *models.PlayerRelink) {
		r.TargetTable = "goals"
		r.RowID = 42
		r.ColumnName = "scorer_id"
	})
	dupRelink := models.PlayerRelink{
		TargetTable: "goals",
		RowID:       42,
		ColumnName:  "scorer_id",
		PlayerID:    p1.ID,
	}
	if err := model.Create(ctx, &dupRelink); !db.IsUniqueViolation(err) {
		t.Fatalf("expected unique violation on player_relinks(table_name, row_id, column_name), got %v", err)
	}
}

func TestSchemaEnforcesForeignKeyCascadesAndSetNull(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	// 1. Invalid FK fails (verifies foreign_keys PRAGMA / constraints are active).
	invalidPlayer := models.NewPlayer("Órfão", 99, numeric.MustParse("3.0"))
	invalidPlayer.UserID = 999999
	if err := model.Create(ctx, &invalidPlayer); db.FailureOf(err) != db.ForeignKeyViolation {
		t.Fatalf("expected ForeignKeyViolation for invalid user_id, got %v (failure=%v)", err, db.FailureOf(err))
	}

	// 2. Player delete sets goals.scorer_id/assist_id and match_players.player_id to NULL without deleting rows.
	user := client.Create(factories.User)
	scorer := client.Create(factories.Player.For("user", user), func(p *models.Player) { p.JerseyNumber = 11 })
	assist := client.Create(factories.Player.For("user", user), func(p *models.Player) { p.JerseyNumber = 12 })
	match := client.Create(factories.HockeyMatch.For("user", user))
	goal := client.Create(factories.Goal.For("hockey_match", match), func(g *models.Goal) {
		g.UserID = user.ID
		g.ScorerID = &scorer.ID
		g.AssistID = &assist.ID
	})
	mp := client.Create(factories.MatchPlayer.For("hockey_match", match), func(m *models.MatchPlayer) {
		m.UserID = user.ID
		m.PlayerID = &scorer.ID
	})

	if err := model.Delete(ctx, &scorer); err != nil {
		t.Fatalf("delete scorer: %v", err)
	}
	if err := model.Delete(ctx, &assist); err != nil {
		t.Fatalf("delete assist: %v", err)
	}

	reloadedGoal, err := model.Find[models.Goal](ctx, goal.ID)
	if err != nil {
		t.Fatalf("goal should remain after player delete: %v", err)
	}
	if reloadedGoal.ScorerID != nil || reloadedGoal.AssistID != nil {
		t.Fatalf("expected goal scorer_id and assist_id to become NULL, got scorer=%v assist=%v", reloadedGoal.ScorerID, reloadedGoal.AssistID)
	}

	reloadedMP, err := model.Find[models.MatchPlayer](ctx, mp.ID)
	if err != nil {
		t.Fatalf("match_player should remain after player delete: %v", err)
	}
	if reloadedMP.PlayerID != nil {
		t.Fatalf("expected match_player.player_id to become NULL, got %v", reloadedMP.PlayerID)
	}

	// 3. Match delete cascades goals and match_players.
	if err := model.Delete(ctx, &match); err != nil {
		t.Fatalf("delete match: %v", err)
	}
	client.AssertModelMissing(&goal)
	client.AssertModelMissing(&mp)

	// 4. ChampionshipTeam / ChampionshipPlayer / ChampionshipGame nullOnDelete & cascade behavior.
	champ := client.Create(factories.Championship.For("user", user))
	homeTeam := client.Create(factories.ChampionshipTeam.For("championship", champ), func(team *models.ChampionshipTeam) { team.UserID = user.ID })
	awayTeam := client.Create(factories.ChampionshipTeam.For("championship", champ), func(team *models.ChampionshipTeam) { team.UserID = user.ID })
	cp1 := client.Create(factories.ChampionshipPlayer.For("team", homeTeam), func(p *models.ChampionshipPlayer) {
		p.UserID = user.ID
		p.ChampionshipID = champ.ID
	})
	cp2 := client.Create(factories.ChampionshipPlayer.For("team", awayTeam), func(p *models.ChampionshipPlayer) {
		p.UserID = user.ID
		p.ChampionshipID = champ.ID
	})
	cp3 := client.Create(factories.ChampionshipPlayer.For("team", awayTeam), func(p *models.ChampionshipPlayer) {
		p.UserID = user.ID
		p.ChampionshipID = champ.ID
	})

	game := client.Create(factories.ChampionshipGame.For("championship", champ), func(g *models.ChampionshipGame) {
		g.UserID = user.ID
		g.HomeTeamID = &homeTeam.ID
		g.AwayTeamID = &awayTeam.ID
		g.WinnerTeamID = &homeTeam.ID
	})
	ev := client.Create(factories.ChampionshipGameEvent.For("game", game), func(e *models.ChampionshipGameEvent) {
		e.UserID = user.ID
		e.ChampionshipID = champ.ID
		e.TeamID = &homeTeam.ID
		e.PrimaryPlayerID = &cp1.ID
		e.FirstAssistPlayerID = &cp2.ID
		e.SecondAssistPlayerID = &cp3.ID
	})
	audit := client.Create(factories.ChampionshipAuditLog.For("championship", champ), func(a *models.ChampionshipAuditLog) {
		a.UserID = user.ID
		a.ActorUserID = user.ID
		a.ChampionshipGameID = &game.ID
	})

	// Deleting away players sets assist IDs to NULL.
	if err := model.Delete(ctx, &cp2); err != nil {
		t.Fatalf("delete cp2: %v", err)
	}
	if err := model.Delete(ctx, &cp3); err != nil {
		t.Fatalf("delete cp3: %v", err)
	}
	reloadedEv, err := model.Find[models.ChampionshipGameEvent](ctx, ev.ID)
	if err != nil {
		t.Fatalf("reload event: %v", err)
	}
	if reloadedEv.FirstAssistPlayerID != nil || reloadedEv.SecondAssistPlayerID != nil {
		t.Fatalf("expected assist player IDs NULL, got %v / %v", reloadedEv.FirstAssistPlayerID, reloadedEv.SecondAssistPlayerID)
	}

	// Deleting homeTeam cascades cp1 and sets game team IDs + event team_id/primary_player_id to NULL.
	if err := model.Delete(ctx, &homeTeam); err != nil {
		t.Fatalf("delete homeTeam: %v", err)
	}
	client.AssertModelMissing(&cp1)
	reloadedGame, err := model.Find[models.ChampionshipGame](ctx, game.ID)
	if err != nil {
		t.Fatalf("reload game: %v", err)
	}
	if reloadedGame.HomeTeamID != nil || reloadedGame.WinnerTeamID != nil || reloadedGame.AwayTeamID == nil {
		t.Fatalf("unexpected game team IDs after homeTeam delete: %+v", reloadedGame)
	}
	reloadedEv, err = model.Find[models.ChampionshipGameEvent](ctx, ev.ID)
	if err != nil {
		t.Fatalf("reload event after homeTeam delete: %v", err)
	}
	if reloadedEv.TeamID != nil || reloadedEv.PrimaryPlayerID != nil {
		t.Fatalf("expected event team_id & primary_player_id NULL, got %v / %v", reloadedEv.TeamID, reloadedEv.PrimaryPlayerID)
	}

	// Deleting game cascades event and sets audit.championship_game_id to NULL.
	if err := model.Delete(ctx, &game); err != nil {
		t.Fatalf("delete game: %v", err)
	}
	client.AssertModelMissing(&ev)
	reloadedAudit, err := model.Find[models.ChampionshipAuditLog](ctx, audit.ID)
	if err != nil {
		t.Fatalf("audit log should remain after game delete: %v", err)
	}
	if reloadedAudit.ChampionshipGameID != nil {
		t.Fatalf("expected audit championship_game_id NULL, got %v", reloadedAudit.ChampionshipGameID)
	}

	// 5. Deleting User cascades all remaining domain tables for that user.
	userChamp := client.Create(factories.Championship.For("user", user))
	userTeam := client.Create(factories.ChampionshipTeam.For("championship", userChamp), func(team *models.ChampionshipTeam) { team.UserID = user.ID })
	userChampPlayer := client.Create(factories.ChampionshipPlayer.For("team", userTeam), func(p *models.ChampionshipPlayer) {
		p.UserID = user.ID
		p.ChampionshipID = userChamp.ID
	})
	userGame := client.Create(factories.ChampionshipGame.For("championship", userChamp), func(g *models.ChampionshipGame) {
		g.UserID = user.ID
	})
	userEvent := client.Create(factories.ChampionshipGameEvent.For("game", userGame), func(e *models.ChampionshipGameEvent) {
		e.UserID = user.ID
		e.ChampionshipID = userChamp.ID
	})
	userAudit := client.Create(factories.ChampionshipAuditLog.For("championship", userChamp), func(a *models.ChampionshipAuditLog) {
		a.UserID = user.ID
		a.ActorUserID = user.ID
		a.ChampionshipGameID = &userGame.ID
	})
	userPlayer := client.Create(factories.Player.For("user", user))
	userMatch := client.Create(factories.HockeyMatch.For("user", user))
	userGoal := client.Create(factories.Goal.For("hockey_match", userMatch), func(g *models.Goal) { g.UserID = user.ID })
	userMP := client.Create(factories.MatchPlayer.For("hockey_match", userMatch), func(m *models.MatchPlayer) {
		m.UserID = user.ID
		m.PlayerID = &userPlayer.ID
	})

	if err := model.Delete(ctx, &user); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	client.AssertModelMissing(&userPlayer)
	client.AssertModelMissing(&userMatch)
	client.AssertModelMissing(&userGoal)
	client.AssertModelMissing(&userMP)
	client.AssertModelMissing(&userChamp)
	client.AssertModelMissing(&userTeam)
	client.AssertModelMissing(&userChampPlayer)
	client.AssertModelMissing(&userGame)
	client.AssertModelMissing(&userEvent)
	client.AssertModelMissing(&userAudit)
	client.AssertModelMissing(&audit)
}

func TestEncryptedPublicTokenRoundTrip(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	user := client.Create(factories.User)
	tokenPlain := "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789abcd"
	tokenHash := strings.Repeat("f", 64)
	enc := crypt.NewEncrypted(tokenPlain)
	now := time.Now().UTC().Truncate(time.Second)

	player := client.Create(factories.Player.For("user", user), func(p *models.Player) {
		p.PublicTokenHash = &tokenHash
		p.PublicTokenEnc = &enc
		p.PublicEnabledAt = &now
	})

	rawCipher, err := db.Table("players").WhereEq("id", player.ID).Value[string](ctx, "public_token_enc")
	if err != nil {
		t.Fatalf("read raw encrypted token: %v", err)
	}
	if rawCipher == "" || rawCipher == tokenPlain {
		t.Fatalf("expected encrypted ciphertext in DB, got %q", rawCipher)
	}

	reloaded, err := model.Find[models.Player](ctx, player.ID)
	if err != nil {
		t.Fatalf("reload player: %v", err)
	}
	if reloaded.PublicTokenEnc == nil || reloaded.PublicTokenEnc.Value != tokenPlain {
		t.Fatalf("expected decrypted token %q, got %#v", tokenPlain, reloaded.PublicTokenEnc)
	}
	if reloaded.PublicTokenHash == nil || *reloaded.PublicTokenHash != tokenHash {
		t.Fatalf("expected hash %q, got %v", tokenHash, reloaded.PublicTokenHash)
	}
}

func TestPlayerZeroStructStoresPresentFalseWhileNewPlayerStoresTrue(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	ctx := client.ActingAs(&user).Context()

	// 1. Zero-value Player{} via tenancy.Create persists present=false (documented db:",default" behavior).
	zeroTenancy := models.Player{
		Name:         "Zero Tenancy",
		JerseyNumber: 91,
		Level:        numeric.MustParse("3.0"),
	}
	if err := tenancy.Create(ctx, &zeroTenancy); err != nil {
		t.Fatalf("tenancy.Create zero Player: %v", err)
	}
	reloadedZeroTenancy, err := tenancy.FindByID[models.Player](ctx, zeroTenancy.ID)
	if err != nil {
		t.Fatalf("reload zeroTenancy: %v", err)
	}
	if reloadedZeroTenancy.Present {
		t.Fatal("expected zero-value Player{} via tenancy.Create to persist present=false")
	}

	// 2. Zero-value Player{} via model.Create also persists present=false.
	zeroModel := models.Player{
		UserID:       user.ID,
		Name:         "Zero Model",
		JerseyNumber: 92,
		Level:        numeric.MustParse("3.0"),
	}
	if err := model.Create(ctx, &zeroModel); err != nil {
		t.Fatalf("model.Create zero Player: %v", err)
	}
	reloadedZeroModel, err := model.Find[models.Player](ctx, zeroModel.ID)
	if err != nil {
		t.Fatalf("reload zeroModel: %v", err)
	}
	if reloadedZeroModel.Present {
		t.Fatal("expected zero-value Player{} via model.Create to persist present=false")
	}

	// 3. models.NewPlayer sets Present=true and persists present=true.
	withCtor := models.NewPlayer("Com Construtor", 93, numeric.MustParse("4.0"))
	if !withCtor.Present {
		t.Fatal("expected models.NewPlayer to initialize Present=true")
	}
	if err := tenancy.Create(ctx, &withCtor); err != nil {
		t.Fatalf("tenancy.Create NewPlayer: %v", err)
	}
	reloadedCtor, err := tenancy.FindByID[models.Player](ctx, withCtor.ID)
	if err != nil {
		t.Fatalf("reload NewPlayer: %v", err)
	}
	if !reloadedCtor.Present {
		t.Fatal("expected models.NewPlayer to persist present=true")
	}

	// 4. MatchPlayer zero vs NewMatchPlayer follows the same contract.
	match := client.Create(factories.HockeyMatch.For("user", user))
	zeroMP := models.MatchPlayer{
		MatchID:    match.ID,
		PlayerName: "Zero Súmula",
		Team:       string(models.TeamSideHome),
	}
	if err := tenancy.Create(ctx, &zeroMP); err != nil {
		t.Fatalf("tenancy.Create zero MatchPlayer: %v", err)
	}
	reloadedZeroMP, err := tenancy.FindByID[models.MatchPlayer](ctx, zeroMP.ID)
	if err != nil {
		t.Fatalf("reload zeroMP: %v", err)
	}
	if reloadedZeroMP.Present {
		t.Fatal("expected zero-value MatchPlayer{} to persist present=false")
	}

	ctorMP := models.NewMatchPlayer(match.ID, "Com Construtor Súmula", string(models.TeamSideAway))
	if !ctorMP.Present {
		t.Fatal("expected models.NewMatchPlayer to initialize Present=true")
	}
	if err := tenancy.Create(ctx, &ctorMP); err != nil {
		t.Fatalf("tenancy.Create NewMatchPlayer: %v", err)
	}
	reloadedCtorMP, err := tenancy.FindByID[models.MatchPlayer](ctx, ctorMP.ID)
	if err != nil {
		t.Fatalf("reload ctorMP: %v", err)
	}
	if !reloadedCtorMP.Present {
		t.Fatal("expected models.NewMatchPlayer to persist present=true")
	}
}
