package feature_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/numeric"

	"app/database/factories"
	"app/models"
	"app/services/maintenance"
	"app/support/playernames"
	"app/tenancy"
	"app/tests"
)

func TestOrphanStatsRelinkerRelinksDeletedAndRecreatedPlayerAcrossAllViews(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)

	oldAndre := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "André"
		p.JerseyNumber = 10
		p.Level = numeric.MustParse("4.5")
	})
	bia := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Bia"
		p.JerseyNumber = 11
		p.Level = numeric.MustParse("4.0")
	})
	caio := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Caio"
		p.JerseyNumber = 12
		p.Level = numeric.MustParse("3.5")
	})

	// 5 old matches where oldAndre played (4 goals and 3 assists total across accent/case variants).
	oldDates := [][2]string{
		{"2026-10-10T23:00:00Z", "2026-10-10T23:30:00Z"},
		{"2026-10-17T23:00:00Z", "2026-10-17T23:30:00Z"},
		{"2026-11-05T23:00:00Z", "2026-11-05T23:30:00Z"},
		{"2026-11-12T23:00:00Z", "2026-11-12T23:30:00Z"},
		{"2026-11-19T23:00:00Z", "2026-11-19T23:30:00Z"},
	}

	customPlayer := func(p models.Player, customName string) map[string]any {
		row := matchSnakePlayer(p)
		if customName != "" {
			row["name"] = customName
		}
		return row
	}

	for index, pair := range oldDates {
		startedAt, finishedAt := pair[0], pair[1]
		andreScored := index < 4
		andreAssisted := index < 3
		goals := make([]any, 0, 2)
		homeGoals := 0
		awayGoals := 0

		if andreScored {
			scorerName := "André"
			if index%2 == 1 {
				scorerName = "  ANDRE  "
			}
			goals = append(goals, map[string]any{
				"id":                fmt.Sprintf("old-g1-%d", index),
				"team":              "home",
				"scorer_id":         oldAndre.ID,
				"scorer_name":       scorerName,
				"assist_id":         bia.ID,
				"assist_name":       bia.Name,
				"period":            1,
				"elapsed_seconds":   45,
				"remaining_seconds": 555,
				"recorded_at":       startedAt,
			})
			homeGoals++
		}
		if andreAssisted {
			assistName := "André"
			if index == 1 {
				assistName = "andré"
			}
			goals = append(goals, map[string]any{
				"id":                fmt.Sprintf("old-g2-%d", index),
				"team":              "home",
				"scorer_id":         bia.ID,
				"scorer_name":       bia.Name,
				"assist_id":         oldAndre.ID,
				"assist_name":       assistName,
				"period":            2,
				"elapsed_seconds":   120,
				"remaining_seconds": 480,
				"recorded_at":       startedAt,
			})
			homeGoals++
		}
		if len(goals) == 0 {
			goals = append(goals, map[string]any{
				"id":                fmt.Sprintf("old-g3-%d", index),
				"team":              "away",
				"scorer_id":         caio.ID,
				"scorer_name":       caio.Name,
				"assist_id":         nil,
				"assist_name":       nil,
				"period":            1,
				"elapsed_seconds":   60,
				"remaining_seconds": 540,
				"recorded_at":       startedAt,
			})
			awayGoals++
		}

		andreRosterName := "André"
		if index == 2 {
			andreRosterName = "Andre"
		}

		client.ActingAs(&team).PostJSON("/partidas", map[string]any{
			"started_at":  startedAt,
			"finished_at": finishedAt,
			"home_score":  homeGoals,
			"away_score":  awayGoals,
			"settings": map[string]any{
				"minutes": 10, "periods": 2, "rest_seconds": 120, "countdown_seconds": 5,
			},
			"roster": map[string]any{
				"home": map[string]any{
					"name":    "Verdes",
					"color":   "#166534",
					"players": []any{customPlayer(oldAndre, andreRosterName), matchSnakePlayer(bia)},
				},
				"away": map[string]any{
					"name":    "Azuis",
					"color":   "#2563eb",
					"players": []any{matchSnakePlayer(caio)},
				},
			},
			"timeline": []any{
				map[string]any{"at": startedAt, "type": "start", "period": 1, "elapsed_seconds": 0},
				map[string]any{"at": finishedAt, "type": "finish", "period": 2, "elapsed_seconds": 600},
			},
			"goals": goals,
		}).AssertCreated()
	}

	// Simulate legacy data: delete match_players, physically delete oldAndre (triggering ON DELETE SET NULL on goals),
	// then run MatchPlayersBackfill to populate orphan match_players rows.
	if _, err := db.Table("match_players").Delete(client.Context()); err != nil {
		t.Fatalf("clear match_players: %v", err)
	}
	if err := model.Delete(client.Context(), &oldAndre); err != nil {
		t.Fatalf("physically delete oldAndre: %v", err)
	}

	orphanScorers, err := model.Query[models.Goal]().WhereEq("user_id", team.ID).WhereNull("scorer_id").Count(client.Context())
	if err != nil || orphanScorers != 4 {
		t.Fatalf("expected 4 orphan goal scorers, got %d (err=%v)", orphanScorers, err)
	}
	orphanAssists, err := model.Query[models.Goal]().WhereEq("user_id", team.ID).WhereNull("assist_id").WhereNotNull("assist_name").Count(client.Context())
	if err != nil || orphanAssists != 3 {
		t.Fatalf("expected 3 orphan goal assists, got %d (err=%v)", orphanAssists, err)
	}

	if _, err := maintenance.BackfillMatchPlayers(client.Context(), 100); err != nil {
		t.Fatalf("BackfillMatchPlayers: %v", err)
	}
	orphanMPs, err := model.Query[models.MatchPlayer]().WhereEq("user_id", team.ID).WhereNull("player_id").Count(client.Context())
	if err != nil || orphanMPs != 5 {
		t.Fatalf("expected 5 orphan match_players, got %d (err=%v)", orphanMPs, err)
	}

	// Recreate player with same normalized name and play 6th match (1 goal + 1 assist).
	newAndre := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "André"
		p.JerseyNumber = 10
		p.Level = numeric.MustParse("4.5")
	})
	if newAndre.ID == oldAndre.ID {
		t.Fatalf("expected new player ID different from %d", oldAndre.ID)
	}

	latestStart := "2026-11-26T00:00:00Z"
	latestFinish := "2026-11-26T00:21:00Z" // 25/11/2026 21:21 in America/Sao_Paulo
	client.ActingAs(&team).PostJSON("/partidas", map[string]any{
		"started_at":  latestStart,
		"finished_at": latestFinish,
		"home_score":  2,
		"away_score":  0,
		"settings": map[string]any{
			"minutes": 10, "periods": 2, "rest_seconds": 120, "countdown_seconds": 5,
		},
		"roster": map[string]any{
			"home": map[string]any{
				"name":    "Verdes",
				"color":   "#166534",
				"players": []any{matchSnakePlayer(newAndre), matchSnakePlayer(bia)},
			},
			"away": map[string]any{
				"name":    "Azuis",
				"color":   "#2563eb",
				"players": []any{matchSnakePlayer(caio)},
			},
		},
		"timeline": []any{
			map[string]any{"at": latestStart, "type": "start", "period": 1, "elapsed_seconds": 0},
			map[string]any{"at": latestFinish, "type": "finish", "period": 2, "elapsed_seconds": 600},
		},
		"goals": []any{
			map[string]any{
				"id": "new-g1", "team": "home",
				"scorer_id": newAndre.ID, "scorer_name": newAndre.Name,
				"assist_id": bia.ID, "assist_name": bia.Name,
				"period": 1, "elapsed_seconds": 30, "remaining_seconds": 570,
				"recorded_at": latestStart,
			},
			map[string]any{
				"id": "new-g2", "team": "home",
				"scorer_id": bia.ID, "scorer_name": bia.Name,
				"assist_id": newAndre.ID, "assist_name": newAndre.Name,
				"period": 2, "elapsed_seconds": 90, "remaining_seconds": 510,
				"recorded_at": latestStart,
			},
		},
	}).AssertCreated()

	// Before relink: only 6th match is linked to newAndre.
	client.ActingAs(&team).
		Get(fmt.Sprintf("/estatisticas/jogadores/%d", newAndre.ID)).
		AssertOK().
		AssertProp("player.games", 1).
		AssertProp("player.goals", 1).
		AssertProp("player.assists", 1).
		AssertProp("player.points", 2).
		AssertProp("player.points_per_game", 2.0).
		AssertProp("player.frequency", 16.7).
		AssertProp("player.last_match_at", "25/11/2026 21:21")

	relinked, err := maintenance.RelinkOrphanPlayerStats(client.Context(), 100)
	if err != nil {
		t.Fatalf("RelinkOrphanPlayerStats: %v", err)
	}
	if relinked != 12 {
		t.Fatalf("expected 12 relinked references (4 goals + 3 assists + 5 match_players), got %d", relinked)
	}

	// Player card, history, and trend now include all 6 matches, 5 goals, 4 assists (9 points).
	playerPage := client.ActingAs(&team).
		Get(fmt.Sprintf("/estatisticas/jogadores/%d", newAndre.ID)).
		AssertOK().
		AssertInertia("stats/Player").
		AssertProp("player.id", newAndre.ID).
		AssertProp("player.games", 6).
		AssertProp("player.goals", 5).
		AssertProp("player.assists", 4).
		AssertProp("player.points", 9).
		AssertProp("player.points_per_game", 1.5).
		AssertProp("player.frequency", 100.0).
		AssertProp("player.last_match_at", "25/11/2026 21:21")

	historyRows := playerPage.Prop[[]map[string]any]("matches.data")
	if len(historyRows) != 6 {
		t.Fatalf("expected 6 history rows, got %d", len(historyRows))
	}
	historyGoals, historyAssists := 0, 0
	for _, row := range historyRows {
		historyGoals += int(row["goals"].(float64))
		historyAssists += int(row["assists"].(float64))
	}
	if historyGoals != 5 || historyAssists != 4 {
		t.Fatalf("expected history totals goals=5 assists=4, got goals=%d assists=%d", historyGoals, historyAssists)
	}

	trendRows := playerPage.Prop[[]map[string]any]("trend")
	if len(trendRows) != 2 {
		t.Fatalf("expected 2 trend months, got %d", len(trendRows))
	}
	trendPoints := 0
	for _, pt := range trendRows {
		trendPoints += int(pt["points"].(float64))
	}
	if trendPoints != 9 {
		t.Fatalf("expected trend points sum=9, got %d", trendPoints)
	}

	// Ranking has only 1 row for André (no negative orphan row) matching player card.
	rankingPlayers := client.ActingAs(&team).Get("/estatisticas").AssertOK().Prop[[]map[string]any]("players")
	var andreRows []map[string]any
	for _, row := range rankingPlayers {
		if int64(row["id"].(float64)) < 0 {
			t.Fatalf("unexpected negative orphan row remaining in ranking: %v", row)
		}
		if playernames.NormalizeName(row["name"].(string)) == "andre" {
			andreRows = append(andreRows, row)
		}
	}
	if len(andreRows) != 1 {
		t.Fatalf("expected exactly 1 ranking row for André, got %d (%v)", len(andreRows), andreRows)
	}
	ar := andreRows[0]
	if int64(ar["id"].(float64)) != newAndre.ID ||
		int(ar["games"].(float64)) != 6 ||
		int(ar["goals"].(float64)) != 5 ||
		int(ar["assists"].(float64)) != 4 ||
		int(ar["points"].(float64)) != 9 {
		t.Fatalf("unexpected André ranking row: %v", ar)
	}

	// Attendance tab shows 6/6 (100%) and same last_match_at.
	attRes := client.ActingAs(&team).Get("/estatisticas?aba=presenca").AssertOK()
	if int(attRes.Prop[float64]("attendance.total_games")) != 6 {
		t.Fatalf("expected attendance.total_games=6, got %v", attRes.Prop[float64]("attendance.total_games"))
	}
	attByID := statsRankingByID(attRes.Prop[[]map[string]any]("attendance.players"))
	andreAtt := attByID[newAndre.ID]
	if andreAtt == nil ||
		int(andreAtt["games"].(float64)) != 6 ||
		int(andreAtt["total_games"].(float64)) != 6 ||
		andreAtt["percentage"].(float64) != 100.0 ||
		andreAtt["last_match_at"] != "25/11/2026 21:21" ||
		int(andreAtt["games_since"].(float64)) != 0 {
		t.Fatalf("unexpected André attendance row: %v", andreAtt)
	}
}

func TestOrphanStatsRelinkerSkipsAmbiguousRespectsUniqueIsolatesTenantsAndRollsBackOnlyRelinked(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	andre := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "  André  "
		p.JerseyNumber = 10
	})
	joao1 := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "João Pedro"
		p.JerseyNumber = 21
	})
	archivedAt := time.Now().UTC()
	_ = client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "JOAO   PEDRO"
		p.JerseyNumber = 22
		p.ArchivedAt = &archivedAt
		p.Present = false
	})
	archivedUnique := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Léo Arquivado"
		p.JerseyNumber = 33
		p.ArchivedAt = &archivedAt
		p.Present = false
	})

	otherTeam := client.Create(factories.User)
	_ = client.Create(factories.Player.For("user", otherTeam), func(p *models.Player) {
		p.Name = "André"
		p.JerseyNumber = 99
	})
	thirdTeam := client.Create(factories.User)
	thirdOther := client.Create(factories.Player.For("user", thirdTeam), func(p *models.Player) {
		p.Name = "Outro Nome"
		p.JerseyNumber = 55
	})

	match1Res := client.ActingAs(&team).PostJSON("/partidas", makeMatchPayload(t, client, team, andre, &joao1)).AssertCreated().JSON[struct {
		ID int64 `json:"id"`
	}]()
	match2Res := client.ActingAs(&team).PostJSON("/partidas", makeMatchPayload(t, client, team, andre, &joao1)).AssertCreated().JSON[struct {
		ID int64 `json:"id"`
	}]()

	ctx := client.Context()
	// In match1: create orphans for André (unique), Léo Arquivado (unique archived), and João Pedro (ambiguous).
	if _, err := db.Table("match_players").
		WhereEq("match_id", match1Res.ID).
		WhereEq("player_id", andre.ID).
		Update(ctx, db.Values{"player_id": nil, "player_name": "ANDRE"}); err != nil {
		t.Fatalf("orphan andre mp: %v", err)
	}
	orphanLeoMpID, err := db.Table("match_players").InsertGetID(ctx, db.Values{
		"match_id":    match1Res.ID,
		"user_id":     team.ID,
		"player_id":   nil,
		"player_name": "leo   arquivado",
		"team":        "away",
		"present":     true,
		"created_at":  time.Now().UTC(),
		"updated_at":  time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert orphanLeoMp: %v", err)
	}
	orphanJoaoMpID, err := db.Table("match_players").InsertGetID(ctx, db.Values{
		"match_id":    match1Res.ID,
		"user_id":     team.ID,
		"player_id":   nil,
		"player_name": "Joao Pedro",
		"team":        "away",
		"present":     true,
		"created_at":  time.Now().UTC(),
		"updated_at":  time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert orphanJoaoMp: %v", err)
	}

	// In match2, André ALREADY has a linked row; insert a duplicate orphan "André" that would collide on unique (match_id, player_id).
	collisionOrphanMpID, err := db.Table("match_players").InsertGetID(ctx, db.Values{
		"match_id":    match2Res.ID,
		"user_id":     team.ID,
		"player_id":   nil,
		"player_name": "André",
		"team":        "away",
		"present":     true,
		"created_at":  time.Now().UTC(),
		"updated_at":  time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert collisionOrphanMp: %v", err)
	}

	// Orphan goal by André assisted by Léo Arquivado in match1.
	orphanAndreGoalID, err := db.Table("goals").InsertGetID(ctx, db.Values{
		"user_id":           team.ID,
		"match_id":          match1Res.ID,
		"team":              "home",
		"scorer_id":         nil,
		"assist_id":         nil,
		"scorer_name":       "  andré ",
		"assist_name":       "LÉO ARQUIVADO",
		"period":            1,
		"elapsed_seconds":   50,
		"remaining_seconds": 550,
		"recorded_at":       time.Now().UTC(),
		"created_at":        time.Now().UTC(),
		"updated_at":        time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert orphanAndreGoal: %v", err)
	}

	// Orphan goal by ambiguous João Pedro.
	orphanJoaoGoalID, err := db.Table("goals").InsertGetID(ctx, db.Values{
		"user_id":           team.ID,
		"match_id":          match1Res.ID,
		"team":              "home",
		"scorer_id":         nil,
		"assist_id":         nil,
		"scorer_name":       "João Pedro",
		"assist_name":       "Joao Pedro",
		"period":            2,
		"elapsed_seconds":   100,
		"remaining_seconds": 500,
		"recorded_at":       time.Now().UTC(),
		"created_at":        time.Now().UTC(),
		"updated_at":        time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert orphanJoaoGoal: %v", err)
	}

	// Orphan goal "André" in thirdTeam (which has NO player named André) -> must NOT link to team or otherTeam.
	thirdMatchRes := client.ActingAs(&thirdTeam).PostJSON("/partidas", makeMatchPayload(t, client, thirdTeam, thirdOther, nil)).AssertCreated().JSON[struct {
		ID int64 `json:"id"`
	}]()
	thirdTeamOrphanGoalID, err := db.Table("goals").InsertGetID(ctx, db.Values{
		"user_id":           thirdTeam.ID,
		"match_id":          thirdMatchRes.ID,
		"team":              "home",
		"scorer_id":         nil,
		"assist_id":         nil,
		"scorer_name":       "André",
		"assist_name":       nil,
		"period":            1,
		"elapsed_seconds":   15,
		"remaining_seconds": 585,
		"recorded_at":       time.Now().UTC(),
		"created_at":        time.Now().UTC(),
		"updated_at":        time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert thirdTeamOrphanGoal: %v", err)
	}

	// Pre-linked goal in match2 must NOT be reverted by rollback.
	preLinkedGoal, err := model.Query[models.Goal]().WhereEq("match_id", match2Res.ID).WhereEq("scorer_id", andre.ID).First(ctx)
	if err != nil {
		t.Fatalf("load preLinkedGoal: %v", err)
	}

	// 1st run with chunkSize=1 -> relinks 4: match_players (André + Léo in match1) + goal (scorer André + assist Léo).
	firstRun, err := maintenance.RelinkOrphanPlayerStats(ctx, 1)
	if err != nil {
		t.Fatalf("1st RelinkOrphanPlayerStats: %v", err)
	}
	if firstRun != 4 {
		t.Fatalf("expected 4 relinks on 1st run, got %d", firstRun)
	}

	relinkedGoal, _ := model.Find[models.Goal](ctx, orphanAndreGoalID)
	if relinkedGoal.ScorerID == nil || *relinkedGoal.ScorerID != andre.ID ||
		relinkedGoal.AssistID == nil || *relinkedGoal.AssistID != archivedUnique.ID {
		t.Fatalf("unexpected relinkedGoal: %+v", relinkedGoal)
	}
	relinkedLeoMp, _ := model.Find[models.MatchPlayer](ctx, orphanLeoMpID)
	if relinkedLeoMp.PlayerID == nil || *relinkedLeoMp.PlayerID != archivedUnique.ID {
		t.Fatalf("expected orphanLeoMp relinked to %d, got %+v", archivedUnique.ID, relinkedLeoMp)
	}
	if exists, _ := model.Query[models.MatchPlayer]().WhereEq("match_id", match1Res.ID).WhereEq("player_id", andre.ID).Exists(ctx); !exists {
		t.Fatal("expected André match_player in match1 to be relinked")
	}

	// Ambiguous, collision, and foreign-tenant rows remain NULL.
	joaoGoal, _ := model.Find[models.Goal](ctx, orphanJoaoGoalID)
	if joaoGoal.ScorerID != nil || joaoGoal.AssistID != nil {
		t.Fatalf("ambiguous goal should remain NULL: %+v", joaoGoal)
	}
	joaoMp, _ := model.Find[models.MatchPlayer](ctx, orphanJoaoMpID)
	if joaoMp.PlayerID != nil {
		t.Fatalf("ambiguous match_player should remain NULL: %+v", joaoMp)
	}
	collisionMp, _ := model.Find[models.MatchPlayer](ctx, collisionOrphanMpID)
	if collisionMp.PlayerID != nil {
		t.Fatalf("collision match_player should remain NULL: %+v", collisionMp)
	}
	thirdGoal, _ := model.Find[models.Goal](ctx, thirdTeamOrphanGoalID)
	if thirdGoal.ScorerID != nil {
		t.Fatalf("thirdTeam goal should remain NULL: %+v", thirdGoal)
	}

	// 2nd run is completely idempotent.
	secondRun, err := maintenance.RelinkOrphanPlayerStats(ctx, 1)
	if err != nil {
		t.Fatalf("2nd RelinkOrphanPlayerStats: %v", err)
	}
	if secondRun != 0 {
		t.Fatalf("expected 0 relinks on 2nd run, got %d", secondRun)
	}
	client.AssertDatabaseCount("player_relinks", 4)

	// Rollback reverts ONLY the 4 relinked entries and clears player_relinks.
	reverted, err := maintenance.RollbackOrphanPlayerStatsRelink(ctx, 1)
	if err != nil {
		t.Fatalf("RollbackOrphanPlayerStatsRelink: %v", err)
	}
	if reverted != 4 {
		t.Fatalf("expected 4 reverted references, got %d", reverted)
	}
	client.AssertDatabaseCount("player_relinks", 0)

	revertedGoal, _ := model.Find[models.Goal](ctx, orphanAndreGoalID)
	if revertedGoal.ScorerID != nil || revertedGoal.AssistID != nil {
		t.Fatalf("expected orphanAndreGoal reverted to NULL, got %+v", revertedGoal)
	}
	revertedLeoMp, _ := model.Find[models.MatchPlayer](ctx, orphanLeoMpID)
	if revertedLeoMp.PlayerID != nil {
		t.Fatalf("expected orphanLeoMp reverted to NULL, got %+v", revertedLeoMp)
	}
	if exists, _ := model.Query[models.MatchPlayer]().WhereEq("match_id", match1Res.ID).WhereEq("player_id", andre.ID).Exists(ctx); exists {
		t.Fatal("expected André match_player in match1 to be reverted to NULL")
	}

	// Pre-linked goal and match_player in match2 stay intact!
	stillLinkedGoal, _ := model.Find[models.Goal](ctx, preLinkedGoal.ID)
	if stillLinkedGoal.ScorerID == nil || *stillLinkedGoal.ScorerID != andre.ID {
		t.Fatalf("preLinkedGoal was erroneously altered: %+v", stillLinkedGoal)
	}
	if exists, _ := model.Query[models.MatchPlayer]().WhereEq("match_id", match2Res.ID).WhereEq("player_id", andre.ID).Exists(ctx); !exists {
		t.Fatal("preLinked match_player in match2 was erroneously altered")
	}

	// Re-running relinker after rollback relinks the 4 references again.
	reRun, err := maintenance.RelinkOrphanPlayerStats(ctx, 1)
	if err != nil || reRun != 4 {
		t.Fatalf("expected re-run after rollback to relink 4, got %d (err=%v)", reRun, err)
	}
}

func TestMatchPlayersBackfillPopulatesLegacyMatchesAndIsIdempotent(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	active := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Ativo"
		p.JerseyNumber = 10
	})
	archivedAt := time.Now().UTC()
	archived := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Arquivado"
		p.JerseyNumber = 25
		p.ArchivedAt = &archivedAt
		p.Present = false
	})

	matchRes := client.ActingAs(&team).PostJSON("/partidas", makeMatchPayload(t, client, team, active, &archived)).AssertCreated().JSON[struct {
		ID int64 `json:"id"`
	}]()

	ctx := client.Context()
	// Simulate legacy match roster containing active, archived, removed (nonexistent ID), empty name, and present=false.
	presentFalse := false
	rawRoster := models.MatchRoster{
		Home: models.RosterTeam{
			Name:  "Verdes",
			Color: "#166534",
			Players: []models.RosterPlayer{
				{ID: active.ID, Name: "Ativo", JerseyNumber: active.JerseyNumber, Level: 3.0},
				{ID: archived.ID, Name: "Arquivado", JerseyNumber: archived.JerseyNumber, Level: 3.0},
			},
		},
		Away: models.RosterTeam{
			Name:  "Azuis",
			Color: "#2563eb",
			Players: []models.RosterPlayer{
				{ID: 777777, Name: "Ex-Jogador Removido", JerseyNumber: 99, Level: 3.5},
				{ID: 888888, Name: "   ", JerseyNumber: 88, Level: 3.0, Present: &presentFalse},
			},
		},
	}
	if _, err := db.Table("matches").WhereEq("id", matchRes.ID).Update(ctx, db.Values{
		"roster": db.NewJSON(rawRoster),
	}); err != nil {
		t.Fatalf("update legacy roster: %v", err)
	}
	if _, err := db.Table("match_players").WhereEq("match_id", matchRes.ID).Delete(ctx); err != nil {
		t.Fatalf("clear match_players: %v", err)
	}

	inserted1, err := maintenance.BackfillMatchPlayers(ctx, 1)
	if err != nil {
		t.Fatalf("1st BackfillMatchPlayers: %v", err)
	}
	if inserted1 != 4 {
		t.Fatalf("expected 4 backfilled rows, got %d", inserted1)
	}

	rows, err := model.Query[models.MatchPlayer]().WhereEq("match_id", matchRes.ID).OrderBy("id").Get(ctx)
	if err != nil || len(rows) != 4 {
		t.Fatalf("expected 4 match_players rows, got %d (err=%v)", len(rows), err)
	}

	var foundActive, foundArchived, foundRemoved, foundBlank bool
	for _, r := range rows {
		if r.UserID != team.ID {
			t.Fatalf("unexpected user_id %d (want %d)", r.UserID, team.ID)
		}
		switch {
		case r.PlayerID != nil && *r.PlayerID == active.ID:
			foundActive = true
			if r.PlayerName != "Ativo" || r.Team != "home" || !r.Present {
				t.Fatalf("unexpected active row: %+v", r)
			}
		case r.PlayerID != nil && *r.PlayerID == archived.ID:
			foundArchived = true
			if r.PlayerName != "Arquivado" || r.Team != "home" || !r.Present {
				t.Fatalf("unexpected archived row: %+v", r)
			}
		case r.PlayerID == nil && r.PlayerName == "Ex-Jogador Removido":
			foundRemoved = true
			if r.Team != "away" || !r.Present {
				t.Fatalf("unexpected removed row: %+v", r)
			}
		case r.PlayerID == nil && r.PlayerName == "Jogador removido":
			foundBlank = true
			if r.Team != "away" || r.Present {
				t.Fatalf("unexpected blank-name present=false row: %+v", r)
			}
		default:
			t.Fatalf("unexpected row: %+v", r)
		}
	}
	if !foundActive || !foundArchived || !foundRemoved || !foundBlank {
		t.Fatalf("missing expected backfilled rows: active=%v archived=%v removed=%v blank=%v",
			foundActive, foundArchived, foundRemoved, foundBlank)
	}

	// 2nd run must be completely idempotent (even for rows with player_id = NULL).
	inserted2, err := maintenance.BackfillMatchPlayers(ctx, 1)
	if err != nil {
		t.Fatalf("2nd BackfillMatchPlayers: %v", err)
	}
	if inserted2 != 0 {
		t.Fatalf("expected 0 rows inserted on 2nd run, got %d", inserted2)
	}
	if cnt, err := model.Query[models.MatchPlayer]().WhereEq("match_id", matchRes.ID).Count(ctx); err != nil || cnt != 4 {
		t.Fatalf("expected 4 rows after idempotent 2nd run, got %d (err=%v)", cnt, err)
	}
}

func TestCrossTenantAggregate_RelinkerAndBackfill(t *testing.T) {
	client := tests.New(t)
	teamA := client.Create(factories.User)
	teamB := client.Create(factories.User)
	ctxA := client.ActingAs(&teamA).Context()
	ctxB := client.ActingAs(&teamB).Context()

	pA := client.Create(factories.Player.For("user", teamA), func(p *models.Player) {
		p.Name = "Rafael"
		p.JerseyNumber = 10
	})
	pB := client.Create(factories.Player.For("user", teamB), func(p *models.Player) {
		p.Name = "Rafael"
		p.JerseyNumber = 10
	})

	matchA := client.Create(factories.HockeyMatch.For("user", teamA), func(m *models.HockeyMatch) {
		m.Roster = db.NewJSON(models.MatchRoster{
			Home: models.RosterTeam{Name: "A", Color: "#166534", Players: []models.RosterPlayer{{ID: pA.ID, Name: pA.Name, JerseyNumber: 10, Level: 3.0}}},
			Away: models.RosterTeam{Name: "B", Color: "#2563eb", Players: []models.RosterPlayer{{ID: 999001, Name: "Visitante A", JerseyNumber: 20, Level: 3.0}}},
		})
	})
	matchB := client.Create(factories.HockeyMatch.For("user", teamB), func(m *models.HockeyMatch) {
		m.Roster = db.NewJSON(models.MatchRoster{
			Home: models.RosterTeam{Name: "C", Color: "#166534", Players: []models.RosterPlayer{{ID: pB.ID, Name: pB.Name, JerseyNumber: 10, Level: 3.0}}},
			Away: models.RosterTeam{Name: "D", Color: "#2563eb", Players: []models.RosterPlayer{{ID: 999002, Name: "Visitante B", JerseyNumber: 20, Level: 3.0}}},
		})
	})

	goalA := client.Create(factories.Goal.For("hockey_match", matchA), func(g *models.Goal) {
		g.UserID = teamA.ID
		g.ScorerID = nil
		g.ScorerName = "  RAFAEL  "
	})
	goalB := client.Create(factories.Goal.For("hockey_match", matchB), func(g *models.Goal) {
		g.UserID = teamB.ID
		g.ScorerID = nil
		g.ScorerName = "  rafael "
	})

	// 1. BackfillMatchPlayersForCurrentUser(ctxA) only backfills teamA's match, leaving teamB untouched.
	insertedA, err := maintenance.BackfillMatchPlayersForCurrentUser(ctxA, 1)
	if err != nil || insertedA != 2 {
		t.Fatalf("BackfillMatchPlayersForCurrentUser(ctxA) = %d, err=%v, want 2", insertedA, err)
	}
	if cntB, err := model.Query[models.MatchPlayer]().WhereEq("user_id", teamB.ID).Count(client.Context()); err != nil || cntB != 0 {
		t.Fatalf("teamB match_players should still be 0, got %d (err=%v)", cntB, err)
	}

	// 2. RelinkOrphanPlayerStatsForCurrentUser(ctxA) relinks ONLY teamA, leaving teamB's goal orphan.
	relinkedA, err := maintenance.RelinkOrphanPlayerStatsForCurrentUser(ctxA, 1)
	if err != nil || relinkedA != 1 {
		t.Fatalf("RelinkOrphanPlayerStatsForCurrentUser(ctxA) = %d, err=%v, want 1", relinkedA, err)
	}
	reloadedGoalA, _ := model.Find[models.Goal](client.Context(), goalA.ID)
	reloadedGoalB, _ := model.Find[models.Goal](client.Context(), goalB.ID)
	if reloadedGoalA.ScorerID == nil || *reloadedGoalA.ScorerID != pA.ID {
		t.Fatalf("expected goalA relinked to %d, got %+v", pA.ID, reloadedGoalA)
	}
	if reloadedGoalB.ScorerID != nil {
		t.Fatalf("expected goalB to remain orphan, got %+v", reloadedGoalB)
	}

	// 3. Relink teamB too, then rollback ONLY teamA -> teamB's goal & player_relinks stay intact!
	if relinkedB, err := maintenance.RelinkOrphanPlayerStatsForCurrentUser(ctxB, 1); err != nil || relinkedB != 1 {
		t.Fatalf("RelinkOrphanPlayerStatsForCurrentUser(ctxB) = %d, err=%v, want 1", relinkedB, err)
	}
	logsA, err := tenancy.ReadPlayerRelinksForCurrentUser(ctxA, 0, 10)
	if err != nil || len(logsA) != 1 || logsA[0].RowID != goalA.ID {
		t.Fatalf("ReadPlayerRelinksForCurrentUser(ctxA) = %+v, err=%v", logsA, err)
	}
	logsB, err := tenancy.ReadPlayerRelinksForCurrentUser(ctxB, 0, 10)
	if err != nil || len(logsB) != 1 || logsB[0].RowID != goalB.ID {
		t.Fatalf("ReadPlayerRelinksForCurrentUser(ctxB) = %+v, err=%v", logsB, err)
	}

	// Cross-tenant DeletePlayerRelinksForCurrentUser(ctxA, [logsB.ID]) must delete 0 rows.
	if del, err := tenancy.DeletePlayerRelinksForCurrentUser(ctxA, []int64{logsB[0].ID}); err != nil || del != 0 {
		t.Fatalf("cross-tenant DeletePlayerRelinksForCurrentUser deleted %d (err=%v)", del, err)
	}

	if revertedA, err := maintenance.RollbackOrphanPlayerStatsRelinkForCurrentUser(ctxA, 1); err != nil || revertedA != 1 {
		t.Fatalf("RollbackOrphanPlayerStatsRelinkForCurrentUser(ctxA) = %d, err=%v, want 1", revertedA, err)
	}
	reloadedGoalA, _ = model.Find[models.Goal](client.Context(), goalA.ID)
	reloadedGoalB, _ = model.Find[models.Goal](client.Context(), goalB.ID)
	if reloadedGoalA.ScorerID != nil {
		t.Fatalf("expected goalA reverted to NULL, got %+v", reloadedGoalA)
	}
	if reloadedGoalB.ScorerID == nil || *reloadedGoalB.ScorerID != pB.ID {
		t.Fatalf("teamB goalB was reverted by teamA rollback: %+v", reloadedGoalB)
	}
	stillLogsB, _ := tenancy.ReadPlayerRelinksForCurrentUser(ctxB, 0, 10)
	if len(stillLogsB) != 1 {
		t.Fatalf("teamB player_relinks altered by teamA rollback: %+v", stillLogsB)
	}

	// 4. Direct tenancy/maintenance.go primitives reject cross-tenant references and unauthenticated calls.
	if _, err := tenancy.InsertPlayerRelinks(ctxA, []models.PlayerRelink{{
		TargetTable: "goals",
		RowID:       goalB.ID,
		ColumnName:  "scorer_id",
		PlayerID:    pA.ID,
	}}); !errors.Is(err, tenancy.ErrCrossTenantReference) {
		t.Fatalf("cross-tenant row InsertPlayerRelinks err=%v, want ErrCrossTenantReference", err)
	}
	if _, err := tenancy.InsertPlayerRelinks(ctxA, []models.PlayerRelink{{
		TargetTable: "goals",
		RowID:       goalA.ID,
		ColumnName:  "scorer_id",
		PlayerID:    pB.ID,
	}}); !errors.Is(err, tenancy.ErrCrossTenantReference) {
		t.Fatalf("cross-tenant player InsertPlayerRelinks err=%v, want ErrCrossTenantReference", err)
	}
	badMP := models.NewMatchPlayer(matchB.ID, pA.Name, "home")
	badMP.PlayerID = &pA.ID
	if _, err := tenancy.InsertMatchPlayersOrIgnore(ctxA, []models.MatchPlayer{badMP}); !errors.Is(err, tenancy.ErrCrossTenantReference) {
		t.Fatalf("cross-tenant match InsertMatchPlayersOrIgnore err=%v, want ErrCrossTenantReference", err)
	}

	guestCtx := client.Context()
	if _, err := tenancy.InsertPlayerRelinks(guestCtx, []models.PlayerRelink{{TargetTable: "goals", RowID: goalA.ID, ColumnName: "scorer_id", PlayerID: pA.ID}}); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest InsertPlayerRelinks err=%v", err)
	}
	if _, err := tenancy.ReadPlayerRelinksForCurrentUser(guestCtx, 0, 10); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest ReadPlayerRelinksForCurrentUser err=%v", err)
	}
	if _, err := tenancy.DeletePlayerRelinksForCurrentUser(guestCtx, []int64{1}); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest DeletePlayerRelinksForCurrentUser err=%v", err)
	}
	if _, err := tenancy.InsertMatchPlayersOrIgnore(guestCtx, []models.MatchPlayer{models.NewMatchPlayer(matchA.ID, pA.Name, "home")}); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("guest InsertMatchPlayersOrIgnore err=%v", err)
	}
}

func TestOrphanStatsRelinkerRollbackPreservesManualReassignment(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	ctx := client.ActingAs(&team).Context()

	playerA := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Jogador Alfa"
		p.JerseyNumber = 10
	})
	playerB := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Jogador Beta"
		p.JerseyNumber = 11
	})
	match := client.Create(factories.HockeyMatch.For("user", team))

	orphanGoal := client.Create(factories.Goal.For("hockey_match", match), func(g *models.Goal) {
		g.UserID = team.ID
		g.Team = string(models.TeamSideHome)
		g.ScorerID = nil
		g.ScorerName = "Jogador Alfa"
		g.AssistID = nil
		g.AssistName = new("JOGADOR ALFA")
	})
	orphanMP := client.Create(factories.MatchPlayer.For("hockey_match", match), func(mp *models.MatchPlayer) {
		mp.UserID = team.ID
		mp.PlayerID = nil
		mp.PlayerName = "jogador alfa"
		mp.Team = string(models.TeamSideHome)
		mp.Present = true
	})

	relinked, err := maintenance.RelinkOrphanPlayerStats(ctx, 1)
	if err != nil {
		t.Fatalf("RelinkOrphanPlayerStats: %v", err)
	}
	if relinked != 3 {
		t.Fatalf("relinked = %d, want 3", relinked)
	}
	relinkedGoal, err := tenancy.FindByID[models.Goal](ctx, orphanGoal.ID)
	if err != nil || relinkedGoal.ScorerID == nil || *relinkedGoal.ScorerID != playerA.ID || relinkedGoal.AssistID == nil || *relinkedGoal.AssistID != playerA.ID {
		t.Fatalf("expected goal relinked to playerA (%d), got %+v err=%v", playerA.ID, relinkedGoal, err)
	}
	relinkedMP, err := tenancy.FindByID[models.MatchPlayer](ctx, orphanMP.ID)
	if err != nil || relinkedMP.PlayerID == nil || *relinkedMP.PlayerID != playerA.ID {
		t.Fatalf("expected mp relinked to playerA (%d), got %+v err=%v", playerA.ID, relinkedMP, err)
	}

	// Manually reassign goals.scorer_id, goals.assist_id, and match_players.player_id to playerB.
	if _, err := tenancy.Update[models.Goal](ctx, orphanGoal.ID, db.Values{
		"scorer_id": playerB.ID,
		"assist_id": playerB.ID,
	}); err != nil {
		t.Fatalf("manual goal reassignment: %v", err)
	}
	if _, err := tenancy.Update[models.MatchPlayer](ctx, orphanMP.ID, db.Values{
		"player_id": playerB.ID,
	}); err != nil {
		t.Fatalf("manual match_player reassignment: %v", err)
	}

	reverted, err := maintenance.RollbackOrphanPlayerStatsRelink(ctx, 1)
	if err != nil {
		t.Fatalf("RollbackOrphanPlayerStatsRelink: %v", err)
	}
	if reverted != 0 {
		t.Fatalf("reverted = %d, want 0 when all relinked rows were manually reassigned", reverted)
	}

	reloadedGoal, err := tenancy.FindByID[models.Goal](ctx, orphanGoal.ID)
	if err != nil {
		t.Fatalf("reload goal: %v", err)
	}
	if reloadedGoal.ScorerID == nil || *reloadedGoal.ScorerID != playerB.ID {
		t.Fatalf("expected manual scorer_id=%d preserved after rollback, got %v", playerB.ID, reloadedGoal.ScorerID)
	}
	if reloadedGoal.AssistID == nil || *reloadedGoal.AssistID != playerB.ID {
		t.Fatalf("expected manual assist_id=%d preserved after rollback, got %v", playerB.ID, reloadedGoal.AssistID)
	}

	reloadedMP, err := tenancy.FindByID[models.MatchPlayer](ctx, orphanMP.ID)
	if err != nil {
		t.Fatalf("reload match_player: %v", err)
	}
	if reloadedMP.PlayerID == nil || *reloadedMP.PlayerID != playerB.ID {
		t.Fatalf("expected manual match_players.player_id=%d preserved after rollback, got %v", playerB.ID, reloadedMP.PlayerID)
	}

	logs, err := tenancy.ReadPlayerRelinksForCurrentUser(ctx, 0, 100)
	if err != nil {
		t.Fatalf("ReadPlayerRelinksForCurrentUser: %v", err)
	}
	if len(logs) != 0 {
		t.Fatalf("expected player_relinks logs removed after rollback, got %+v", logs)
	}
}

func TestOrphanStatsRelinkerNeverRelinksRemovedPlayerSentinel(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	ctx := client.ActingAs(&team).Context()

	// Even if a player is literally named "Jogador removido" (or variants in case/spacing),
	// UniquePlayerMap must omit it and orphan stats with that name must never relink.
	_ = client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Jogador removido"
		p.JerseyNumber = 99
	})
	match := client.Create(factories.HockeyMatch.For("user", team))

	goal := client.Create(factories.Goal.For("hockey_match", match), func(g *models.Goal) {
		g.UserID = team.ID
		g.Team = string(models.TeamSideHome)
		g.ScorerID = nil
		g.ScorerName = "  JOGADOR   REMOVIDO  "
		g.AssistID = nil
		g.AssistName = new("jogador removido")
	})
	mp := client.Create(factories.MatchPlayer.For("hockey_match", match), func(mp *models.MatchPlayer) {
		mp.UserID = team.ID
		mp.PlayerID = nil
		mp.PlayerName = "Jogador Removido"
		mp.Team = string(models.TeamSideHome)
		mp.Present = true
	})

	relinked, err := maintenance.RelinkOrphanPlayerStats(ctx, 1)
	if err != nil {
		t.Fatalf("RelinkOrphanPlayerStats: %v", err)
	}
	if relinked != 0 {
		t.Fatalf("expected 0 relinks for removed player sentinel, got %d", relinked)
	}

	reloadedGoal, err := tenancy.FindByID[models.Goal](ctx, goal.ID)
	if err != nil {
		t.Fatalf("reload goal: %v", err)
	}
	if reloadedGoal.ScorerID != nil || reloadedGoal.AssistID != nil {
		t.Fatalf("expected sentinel goal to remain unlinked, got scorer=%v assist=%v", reloadedGoal.ScorerID, reloadedGoal.AssistID)
	}
	reloadedMP, err := tenancy.FindByID[models.MatchPlayer](ctx, mp.ID)
	if err != nil {
		t.Fatalf("reload mp: %v", err)
	}
	if reloadedMP.PlayerID != nil {
		t.Fatalf("expected sentinel match_player to remain unlinked, got %v", *reloadedMP.PlayerID)
	}
	logs, err := tenancy.ReadPlayerRelinksForCurrentUser(ctx, 0, 100)
	if err != nil {
		t.Fatalf("ReadPlayerRelinksForCurrentUser: %v", err)
	}
	if len(logs) != 0 {
		t.Fatalf("expected 0 relink logs, got %+v", logs)
	}
}

func TestMaintenanceCommandsBackfillAndRelinkOrphans(t *testing.T) {
	client := tests.New(t)
	team := client.Create(factories.User)
	ctx := client.ActingAs(&team).Context()

	andre := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "André"
		p.JerseyNumber = 10
	})
	preLinked := client.Create(factories.Player.For("user", team), func(p *models.Player) {
		p.Name = "Fixo"
		p.JerseyNumber = 11
	})

	legacyRoster := models.MatchRoster{
		Home: models.RosterTeam{
			Name:  "Casa",
			Color: "#166534",
			Players: []models.RosterPlayer{
				{ID: andre.ID, Name: "ANDRE", JerseyNumber: 10, Level: 4.0},
				{ID: 888888, Name: "  andré  ", JerseyNumber: 90, Level: 3.0},
			},
		},
		Away: models.RosterTeam{
			Name:  "Fora",
			Color: "#2563eb",
			Players: []models.RosterPlayer{
				{ID: preLinked.ID, Name: "Fixo", JerseyNumber: 11, Level: 3.5},
			},
		},
	}

	legacyMatch := client.Create(factories.HockeyMatch.For("user", team), func(m *models.HockeyMatch) {
		m.Roster = db.JSON[models.MatchRoster]{V: legacyRoster}
		m.HomeScore = 2
		m.AwayScore = 0
	})
	// Force empty match_players to simulate legacy match before backfill; insert 1 pre-linked and 1 orphan goal.
	preLinkedGoal := client.Create(factories.Goal.For("hockey_match", legacyMatch), func(g *models.Goal) {
		g.UserID = team.ID
		g.Team = string(models.TeamSideAway)
		g.ScorerID = &preLinked.ID
		g.ScorerName = preLinked.Name
	})
	orphanGoal := client.Create(factories.Goal.For("hockey_match", legacyMatch), func(g *models.Goal) {
		g.UserID = team.ID
		g.Team = string(models.TeamSideHome)
		g.ScorerID = nil
		g.ScorerName = "  ANDRE  "
	})

	// 1) Backfill command populates match_players and is idempotent.
	client.Command("maintenance:backfill-match-players --chunk=1").
		AssertSuccessful().
		AssertErrorOutputContains("Backfill concluído: 3 registros")
	client.Command("maintenance:backfill-match-players --chunk=1").
		AssertSuccessful().
		AssertErrorOutputContains("Backfill concluído: 0 registros")

	mps, err := tenancy.Query[models.MatchPlayer](ctx, func(q *tenancy.Filter[models.MatchPlayer]) *tenancy.Filter[models.MatchPlayer] {
		return q.WhereEq("match_id", legacyMatch.ID)
	}).Get(ctx)
	if err != nil || len(mps) != 3 {
		t.Fatalf("expected 3 match_players after backfill, got %d err=%v", len(mps), err)
	}

	// 2) Relink command links orphan goal (and orphan match_player if match didn't already have andre) and is idempotent.
	client.Command("maintenance:relink-orphans --chunk=1").
		AssertSuccessful().
		AssertErrorOutputContains("Relink concluído: 1 vínculos")
	client.Command("maintenance:relink-orphans --chunk=1").
		AssertSuccessful().
		AssertErrorOutputContains("Relink concluído: 0 vínculos")

	reloadedOrphanGoal, err := tenancy.FindByID[models.Goal](ctx, orphanGoal.ID)
	if err != nil {
		t.Fatalf("reload orphan goal: %v", err)
	}
	if reloadedOrphanGoal.ScorerID == nil || *reloadedOrphanGoal.ScorerID != andre.ID {
		t.Fatalf("expected orphan goal relinked to %d, got %v", andre.ID, reloadedOrphanGoal.ScorerID)
	}

	// 3) Relink --rollback reverts ONLY what relinked, preserving preLinkedGoal.
	client.Command("maintenance:relink-orphans --rollback --chunk=1").
		AssertSuccessful().
		AssertErrorOutputContains("Rollback concluído: 1 vínculos")
	client.Command("maintenance:relink-orphans --rollback --chunk=1").
		AssertSuccessful().
		AssertErrorOutputContains("Rollback concluído: 0 vínculos")

	revertedGoal, err := tenancy.FindByID[models.Goal](ctx, orphanGoal.ID)
	if err != nil {
		t.Fatalf("reload reverted goal: %v", err)
	}
	if revertedGoal.ScorerID != nil {
		t.Fatalf("expected relinked orphan goal reverted to nil, got %v", *revertedGoal.ScorerID)
	}
	keptGoal, err := tenancy.FindByID[models.Goal](ctx, preLinkedGoal.ID)
	if err != nil {
		t.Fatalf("reload preLinkedGoal: %v", err)
	}
	if keptGoal.ScorerID == nil || *keptGoal.ScorerID != preLinked.ID {
		t.Fatalf("expected pre-linked goal preserved (%d), got %v", preLinked.ID, keptGoal.ScorerID)
	}
}
