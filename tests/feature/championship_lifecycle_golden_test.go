package feature_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.laravel.com/db"

	domain "app/championships"
	"app/database/factories"
	"app/models"
	svc "app/services/championships"
	"app/tenancy"
	"app/tests"
)

type lifecycleGoldenFile struct {
	Meta struct {
		Source        string `json:"source"`
		ScenarioCount int    `json:"scenario_count"`
	} `json:"meta"`
	Scenarios []lifecycleGoldenScenario `json:"scenarios"`
}

type lifecycleGoldenScenario struct {
	Name             string                  `json:"name"`
	Seed             int                     `json:"seed"`
	ChampionshipName string                  `json:"championship_name"`
	City             string                  `json:"city"`
	Venue            *string                 `json:"venue"`
	Rules            domain.Rules            `json:"rules"`
	Teams            []lifecycleGoldenTeam   `json:"teams"`
	Players          []lifecycleGoldenPlayer `json:"players"`
	Steps            []lifecycleGoldenStep   `json:"steps"`
}

type lifecycleGoldenTeam struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	SeedPot *int   `json:"seed_pot"`
}

type lifecycleGoldenPlayer struct {
	Key          string                `json:"key"`
	Team         string                `json:"team"`
	Name         string                `json:"name"`
	JerseyNumber int                   `json:"jersey_number"`
	Position     domain.PlayerPosition `json:"position"`
	IsGoalkeeper bool                  `json:"is_goalkeeper"`
}

type goldenParamsMap map[string]any

func (m *goldenParamsMap) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "[]" || trimmed == "null" {
		*m = goldenParamsMap{}
		return nil
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*m = goldenParamsMap(raw)
	return nil
}

type lifecycleGoldenStep struct {
	Op           string                `json:"op"`
	Params       goldenParamsMap       `json:"params"`
	ExpectError  bool                  `json:"expect_error"`
	ErrorMessage string                `json:"error_message"`
	Snapshot     *lifecycleGoldenSnap  `json:"snapshot"`
	GameScore    *lifecycleGoldenScore `json:"game_score"`
}

type goldenStandingsMap map[string]lifecycleGoldenGroupStand

func (m *goldenStandingsMap) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "[]" || trimmed == "null" {
		*m = goldenStandingsMap{}
		return nil
	}
	var raw map[string]lifecycleGoldenGroupStand
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*m = goldenStandingsMap(raw)
	return nil
}

type lifecycleGoldenSnap struct {
	Status         string                `json:"status"`
	StandingsOrder []string              `json:"standings_order"`
	Games          []lifecycleGoldenGame `json:"games"`
	Standings      goldenStandingsMap    `json:"standings"`
	Podium         lifecycleGoldenPodium `json:"podium"`
	TopScorers     []string              `json:"top_scorers"`
	Audits         []string              `json:"audits"`
}

type lifecycleGoldenGame struct {
	Slot   string  `json:"slot"`
	Phase  string  `json:"phase"`
	Group  *string `json:"group"`
	Status string  `json:"status"`
	IsBye  bool    `json:"is_bye"`
	Home   *string `json:"home"`
	Away   *string `json:"away"`
	HR     int     `json:"hr"`
	AR     int     `json:"ar"`
	OT     bool    `json:"ot"`
	SO     bool    `json:"so"`
	HS     int     `json:"hs"`
	AS     int     `json:"as"`
	Winner *string `json:"winner"`
}

type lifecycleGoldenGroupStand struct {
	Done bool                   `json:"done"`
	Rows []lifecycleGoldenStRow `json:"rows"`
}

type lifecycleGoldenStRow struct {
	T   string `json:"t"`
	Pos int    `json:"pos"`
	Pts int    `json:"pts"`
	P   int    `json:"p"`
	W   int    `json:"w"`
	D   int    `json:"d"`
	L   int    `json:"l"`
	GF  int    `json:"gf"`
	GA  int    `json:"ga"`
	GD  int    `json:"gd"`
	Q   bool   `json:"q"`
}

type lifecycleGoldenPodium struct {
	Champion   *string `json:"champion"`
	RunnerUp   *string `json:"runner_up"`
	ThirdPlace *string `json:"third_place"`
}

type lifecycleGoldenScore struct {
	Slot string `json:"slot"`
	HR   int    `json:"hr"`
	AR   int    `json:"ar"`
	OT   bool   `json:"ot"`
	SO   bool   `json:"so"`
	HS   int    `json:"hs"`
	AS   int    `json:"as"`
}

func newGoldenLCG(seed int) func(min, max int) int {
	state := seed % 1000003
	if state <= 0 {
		state = 1
	}
	return func(min, max int) int {
		if min >= max {
			return min
		}
		state = (state*73 + 19) % 1000003
		return min + (state % (max - min + 1))
	}
}

var groupSlotRegex = regexp.MustCompile(`^G-([A-Z]+)-L(\d+)-(\d+)-(\d+)$`)

// strnatcmpOrder compares ASCII tokens containing integer runs the same way PHP strnatcmp does.
func strnatcmpCompare(a, b string) int {
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		da := a[ia] >= '0' && a[ia] <= '9'
		db := b[ib] >= '0' && b[ib] <= '9'
		if da && db {
			ja := ia
			for ja < len(a) && a[ja] >= '0' && a[ja] <= '9' {
				ja++
			}
			jb := ib
			for jb < len(b) && b[jb] >= '0' && b[jb] <= '9' {
				jb++
			}
			na, _ := strconv.Atoi(a[ia:ja])
			nb, _ := strconv.Atoi(b[ib:jb])
			if na != nb {
				if na < nb {
					return -1
				}
				return 1
			}
			ia, ib = ja, jb
			continue
		}
		if a[ia] != b[ib] {
			if a[ia] < b[ib] {
				return -1
			}
			return 1
		}
		ia++
		ib++
	}
	switch {
	case ia == len(a) && ib == len(b):
		return 0
	case ia == len(a):
		return -1
	default:
		return 1
	}
}

func normalizeGoldenSlotKey(slotKey string, teamKeyByID map[int64]string) string {
	m := groupSlotRegex.FindStringSubmatch(slotKey)
	if len(m) != 5 {
		return slotKey
	}
	id1, _ := strconv.ParseInt(m[3], 10, 64)
	id2, _ := strconv.ParseInt(m[4], 10, 64)
	k1 := teamKeyByID[id1]
	if k1 == "" {
		k1 = "T" + m[3]
	}
	k2 := teamKeyByID[id2]
	if k2 == "" {
		k2 = "T" + m[4]
	}
	pair := []string{k1, k2}
	if strnatcmpCompare(pair[0], pair[1]) > 0 {
		pair[0], pair[1] = pair[1], pair[0]
	}
	return "G-" + m[1] + "-L" + m[2] + "-" + pair[0] + "-" + pair[1]
}

func cleanChampionshipTablesForGolden(t *testing.T, ctx context.Context) {
	t.Helper()
	for _, tbl := range []string{
		"championship_audit_logs",
		"championship_game_events",
		"championship_games",
		"championship_players",
		"championship_teams",
		"championships",
	} {
		if _, err := db.Table(tbl).Delete(ctx); err != nil {
			t.Fatalf("clean table %s: %v", tbl, err)
		}
	}
}

func findGoldenGame(t *testing.T, ctx context.Context, champID int64, normSlot string, teamKeyByID map[int64]string) models.ChampionshipGame {
	t.Helper()
	games, err := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champID)
	}).Get(ctx)
	if err != nil {
		t.Fatalf("query games: %v", err)
	}
	for _, g := range games {
		if normalizeGoldenSlotKey(g.SlotKey, teamKeyByID) == normSlot {
			return g
		}
	}
	t.Fatalf("game with normalized slot %q not found", normSlot)
	return models.ChampionshipGame{}
}

func buildGoGoldenSnapshot(
	t *testing.T,
	ctx context.Context,
	engine *svc.Engine,
	champID int64,
	teamKeyByID map[int64]string,
	playerKeyByID map[int64]string,
) lifecycleGoldenSnap {
	t.Helper()
	champ, err := tenancy.FindByID[models.Championship](ctx, champID)
	if err != nil {
		t.Fatalf("reload champ: %v", err)
	}
	summary, err := engine.Summary(ctx, champID)
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	games, err := tenancy.Query[models.ChampionshipGame](ctx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champID)
	}).Get(ctx)
	if err != nil {
		t.Fatalf("query games: %v", err)
	}
	audits, err := tenancy.Query[models.ChampionshipAuditLog](ctx, func(q *tenancy.Filter[models.ChampionshipAuditLog]) *tenancy.Filter[models.ChampionshipAuditLog] {
		return q.WhereEq("championship_id", champID)
	}).OrderBy("id").Get(ctx)
	if err != nil {
		t.Fatalf("query audits: %v", err)
	}

	optTeam := func(id *int64) *string {
		if id == nil {
			return nil
		}
		k := teamKeyByID[*id]
		return &k
	}

	gameRows := make([]lifecycleGoldenGame, 0, len(games))
	for _, g := range games {
		gameRows = append(gameRows, lifecycleGoldenGame{
			Slot:   normalizeGoldenSlotKey(g.SlotKey, teamKeyByID),
			Phase:  string(g.Phase),
			Group:  g.GroupCode,
			Status: string(g.Status),
			IsBye:  g.IsBye,
			Home:   optTeam(g.HomeTeamID),
			Away:   optTeam(g.AwayTeamID),
			HR:     g.HomeRegularScore,
			AR:     g.AwayRegularScore,
			OT:     g.WentToOvertime,
			SO:     g.WentToShootout,
			HS:     g.HomeShootoutScore,
			AS:     g.AwayShootoutScore,
			Winner: optTeam(g.WinnerTeamID),
		})
	}
	slices.SortFunc(gameRows, func(a, b lifecycleGoldenGame) int {
		return strnatcmpCompare(a.Slot, b.Slot)
	})

	standings := make(goldenStandingsMap, len(summary.StandingsByGroup))
	for gCode, gs := range summary.StandingsByGroup {
		rows := make([]lifecycleGoldenStRow, 0, len(gs.Rows))
		for _, r := range gs.Rows {
			rows = append(rows, lifecycleGoldenStRow{
				T:   teamKeyByID[r.TeamID],
				Pos: r.Position,
				Pts: r.Points,
				P:   r.Played,
				W:   r.Wins,
				D:   r.Draws,
				L:   r.Losses,
				GF:  r.GoalsFor,
				GA:  r.GoalsAgainst,
				GD:  r.GoalDifference,
				Q:   r.Qualifies,
			})
		}
		standings[gCode] = lifecycleGoldenGroupStand{
			Done: gs.AllGamesFinished,
			Rows: rows,
		}
	}

	topScorers := make([]string, 0, len(summary.TopScorers))
	for _, ts := range summary.TopScorers {
		topScorers = append(topScorers, playerKeyByID[ts.PlayerID]+":"+strconv.Itoa(ts.Goals)+":"+strconv.Itoa(ts.Assists)+":"+strconv.Itoa(ts.Points))
	}

	auditActions := make([]string, len(audits))
	for i, a := range audits {
		auditActions[i] = a.Action
	}

	order := summary.StandingsOrder
	if order == nil {
		order = []string{}
	}

	return lifecycleGoldenSnap{
		Status:         string(champ.Status),
		StandingsOrder: order,
		Games:          gameRows,
		Standings:      standings,
		Podium: lifecycleGoldenPodium{
			Champion:   optTeam(summary.Podium.ChampionTeamID),
			RunnerUp:   optTeam(summary.Podium.RunnerUpTeamID),
			ThirdPlace: optTeam(summary.Podium.ThirdPlaceTeamID),
		},
		TopScorers: topScorers,
		Audits:     auditActions,
	}
}

func runChampionshipLifecycleGoldenFile(t *testing.T, path string, minScenarios int) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s: %v", path, err)
	}
	var golden lifecycleGoldenFile
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatalf("unmarshal golden %s: %v", path, err)
	}
	if len(golden.Scenarios) < minScenarios {
		t.Fatalf("expected >= %d scenarios in %s, got %d", minScenarios, path, len(golden.Scenarios))
	}

	client := tests.New(t)
	owner := client.Create(factories.User)
	ctx := client.ActingAs(&owner).Context()

	for _, sc := range golden.Scenarios {
		cleanChampionshipTablesForGolden(t, ctx)

		engine := svc.New().WithRandom(newGoldenLCG(sc.Seed))
		rulesCopy := sc.Rules
		champ, err := engine.CreateChampionship(ctx, svc.CreateChampionshipInput{
			Name:  sc.ChampionshipName,
			City:  sc.City,
			Venue: sc.Venue,
			Rules: &rulesCopy,
		})
		if err != nil {
			t.Fatalf("[%s] create championship: %v", sc.Name, err)
		}

		teamIDByKey := make(map[string]int64, len(sc.Teams))
		teamKeyByID := make(map[int64]string, len(sc.Teams))
		for _, tm := range sc.Teams {
			created, err := engine.EnrollTeam(ctx, champ.ID, svc.EnrollTeamInput{
				Name:    tm.Name,
				SeedPot: tm.SeedPot,
			})
			if err != nil {
				t.Fatalf("[%s] enroll %s: %v", sc.Name, tm.Key, err)
			}
			teamIDByKey[tm.Key] = created.ID
			teamKeyByID[created.ID] = tm.Key
		}

		playerIDByKey := make(map[string]int64, len(sc.Players))
		playerKeyByID := make(map[int64]string, len(sc.Players))
		for _, pl := range sc.Players {
			created, err := engine.AddPlayer(ctx, champ.ID, teamIDByKey[pl.Team], svc.AddPlayerInput{
				Name:         pl.Name,
				JerseyNumber: pl.JerseyNumber,
				Position:     pl.Position,
				IsGoalkeeper: pl.IsGoalkeeper,
			})
			if err != nil {
				t.Fatalf("[%s] add player %s: %v", sc.Name, pl.Key, err)
			}
			playerIDByKey[pl.Key] = created.ID
			playerKeyByID[created.ID] = pl.Key
		}

		eventIDByKey := make(map[string]int64)

		for stepIdx, st := range sc.Steps {
			var stepErr error
			switch st.Op {
			case "remove_team":
				tk, _ := st.Params["team"].(string)
				stepErr = engine.RemoveTeam(ctx, champ.ID, teamIDByKey[tk])
				if stepErr == nil {
					delete(teamKeyByID, teamIDByKey[tk])
					delete(teamIDByKey, tk)
				}

			case "update_rules":
				rawRules, _ := json.Marshal(st.Params["rules"])
				var nextRules domain.Rules
				if err := json.Unmarshal(rawRules, &nextRules); err != nil {
					t.Fatalf("[%s] step %d unmarshal rules: %v", sc.Name, stepIdx, err)
				}
				_, stepErr = engine.UpdateRules(ctx, champ.ID, nextRules)

			case "draw_groups":
				redraw, _ := st.Params["redraw"].(bool)
				reason, _ := st.Params["reason"].(string)
				var explicitGroups map[string][]int64
				if rawExp, ok := st.Params["explicit_groups"].(map[string]any); ok && rawExp != nil {
					explicitGroups = make(map[string][]int64, len(rawExp))
					for gCode, listAny := range rawExp {
						arr, _ := listAny.([]any)
						ids := make([]int64, 0, len(arr))
						for _, item := range arr {
							ids = append(ids, teamIDByKey[item.(string)])
						}
						explicitGroups[gCode] = ids
					}
				}
				_, stepErr = engine.DrawGroups(ctx, champ.ID, svc.DrawGroupsInput{
					Redraw:         redraw,
					Reason:         reason,
					ExplicitGroups: explicitGroups,
				})

			case "start_game":
				slot, _ := st.Params["slot"].(string)
				g := findGoldenGame(t, ctx, champ.ID, slot, teamKeyByID)
				_, stepErr = engine.StartGame(ctx, champ.ID, g.ID, nil)

			case "record_goal":
				slot, _ := st.Params["slot"].(string)
				side, _ := st.Params["side"].(string)
				scorerKey, _ := st.Params["scorer"].(string)
				period := int(st.Params["period"].(float64))
				overtime, _ := st.Params["overtime"].(bool)
				var assists []int64
				if rawAssists, ok := st.Params["assists"].([]any); ok {
					for _, a := range rawAssists {
						assists = append(assists, playerIDByKey[a.(string)])
					}
				}
				var clientUUID *string
				if rawU, ok := st.Params["client_uuid"].(string); ok && rawU != "" {
					clientUUID = &rawU
				}
				g := findGoldenGame(t, ctx, champ.ID, slot, teamKeyByID)
				ev, err := engine.RecordGoal(ctx, champ.ID, g.ID, svc.GoalInput{
					Side:             domain.TeamSide(side),
					ScorerID:         playerIDByKey[scorerKey],
					AssistIDs:        assists,
					Period:           period,
					Overtime:         overtime,
					ElapsedSeconds:   30,
					RemainingSeconds: 570,
					ClientUUID:       clientUUID,
				})
				stepErr = err
				if stepErr == nil {
					if ek, ok := st.Params["event_key"].(string); ok && ek != "" {
						eventIDByKey[ek] = ev.ID
					}
				}

			case "record_shootout":
				slot, _ := st.Params["slot"].(string)
				side, _ := st.Params["side"].(string)
				shooterKey, _ := st.Params["shooter"].(string)
				scored, _ := st.Params["scored"].(bool)
				round := int(st.Params["round"].(float64))
				var clientUUID *string
				if rawU, ok := st.Params["client_uuid"].(string); ok && rawU != "" {
					clientUUID = &rawU
				}
				g := findGoldenGame(t, ctx, champ.ID, slot, teamKeyByID)
				ev, err := engine.RecordShootoutAttempt(ctx, champ.ID, g.ID, svc.ShootoutAttemptInput{
					Side:       domain.TeamSide(side),
					ShooterID:  playerIDByKey[shooterKey],
					Scored:     scored,
					Round:      round,
					ClientUUID: clientUUID,
				})
				stepErr = err
				if stepErr == nil {
					if ek, ok := st.Params["event_key"].(string); ok && ek != "" {
						eventIDByKey[ek] = ev.ID
					}
				}

			case "remove_event":
				slot, _ := st.Params["slot"].(string)
				ek, _ := st.Params["event_key"].(string)
				var reason *string
				if rawR, ok := st.Params["reason"].(string); ok {
					reason = &rawR
				}
				g := findGoldenGame(t, ctx, champ.ID, slot, teamKeyByID)
				stepErr = engine.RemoveEvent(ctx, champ.ID, g.ID, eventIDByKey[ek], reason)

			case "finish_game":
				slot, _ := st.Params["slot"].(string)
				g := findGoldenGame(t, ctx, champ.ID, slot, teamKeyByID)
				_, stepErr = engine.FinishGame(ctx, champ.ID, g.ID, nil)

			case "reopen_game":
				slot, _ := st.Params["slot"].(string)
				reason, _ := st.Params["reason"].(string)
				resetBracket, _ := st.Params["reset_bracket"].(bool)
				g := findGoldenGame(t, ctx, champ.ID, slot, teamKeyByID)
				_, stepErr = engine.ReopenGame(ctx, champ.ID, g.ID, svc.ReopenGameInput{
					Reason:       reason,
					ResetBracket: resetBracket,
				})

			case "resolve_tie":
				gCode, _ := st.Params["group"].(string)
				reason, _ := st.Params["reason"].(string)
				rawOrder, _ := st.Params["ordered_teams"].([]any)
				orderedIDs := make([]int64, 0, len(rawOrder))
				for _, item := range rawOrder {
					orderedIDs = append(orderedIDs, teamIDByKey[item.(string)])
				}
				_, stepErr = engine.ResolveTie(ctx, champ.ID, svc.ResolveTieInput{
					Group:          gCode,
					OrderedTeamIDs: orderedIDs,
					Reason:         reason,
				})

			case "generate_bracket":
				_, stepErr = engine.GenerateBracket(ctx, champ.ID)

			default:
				t.Fatalf("[%s] step %d unknown op %q", sc.Name, stepIdx, st.Op)
			}

			if st.ExpectError {
				if stepErr == nil {
					t.Fatalf("[%s] step %d (%s) expected error %q, got nil", sc.Name, stepIdx, st.Op, st.ErrorMessage)
				}
				if stepErr.Error() != st.ErrorMessage {
					t.Fatalf("[%s] step %d (%s) error mismatch:\n  got:  %q\n  want: %q", sc.Name, stepIdx, st.Op, stepErr.Error(), st.ErrorMessage)
				}
			} else if stepErr != nil {
				t.Fatalf("[%s] step %d (%s) unexpected error: %v", sc.Name, stepIdx, st.Op, stepErr)
			}

			if st.Snapshot != nil {
				gotSnap := buildGoGoldenSnapshot(t, ctx, engine, champ.ID, teamKeyByID, playerKeyByID)
				wantSnap := *st.Snapshot
				if len(wantSnap.TopScorers) == 0 && len(gotSnap.TopScorers) == 0 {
					wantSnap.TopScorers = gotSnap.TopScorers
				}
				if len(wantSnap.Audits) == 0 && len(gotSnap.Audits) == 0 {
					wantSnap.Audits = gotSnap.Audits
				}
				if !reflect.DeepEqual(gotSnap, wantSnap) {
					gotJSON, _ := json.MarshalIndent(gotSnap, "", "  ")
					wantJSON, _ := json.MarshalIndent(wantSnap, "", "  ")
					t.Fatalf("[%s] step %d (%s) snapshot mismatch:\nGOT:\n%s\nWANT:\n%s",
						sc.Name, stepIdx, st.Op, string(gotJSON), string(wantJSON))
				}
			} else if st.GameScore != nil {
				g := findGoldenGame(t, ctx, champ.ID, st.GameScore.Slot, teamKeyByID)
				gotScore := lifecycleGoldenScore{
					Slot: st.GameScore.Slot,
					HR:   g.HomeRegularScore,
					AR:   g.AwayRegularScore,
					OT:   g.WentToOvertime,
					SO:   g.WentToShootout,
					HS:   g.HomeShootoutScore,
					AS:   g.AwayShootoutScore,
				}
				if gotScore != *st.GameScore {
					t.Fatalf("[%s] step %d (%s) score mismatch: got %+v, want %+v",
						sc.Name, stepIdx, st.Op, gotScore, *st.GameScore)
				}
			}
		}
	}
}

func TestChampionshipLifecycleGolden(t *testing.T) {
	path := filepath.Join("..", "testdata", "championship_lifecycle_golden.json")
	runChampionshipLifecycleGoldenFile(t, path, 30)
}

func TestChampionshipLifecycleGoldenBig(t *testing.T) {
	path := strings.TrimSpace(os.Getenv("CHAMPIONSHIP_LIFECYCLE_BIG"))
	if path == "" {
		t.Skip("CHAMPIONSHIP_LIFECYCLE_BIG não definido")
	}
	runChampionshipLifecycleGoldenFile(t, path, 300)
}
