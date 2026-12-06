package championships

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

func TestRulesValidationAndCoercion(t *testing.T) {
	t.Run("php_validate_rules_messages", func(t *testing.T) {
		cases := []struct {
			name    string
			mutate  func(*Rules)
			wantMsg string
		}{
			{"groups_0", func(r *Rules) { r.GroupsCount = 0 }, "O número de grupos deve estar entre 1 e 8."},
			{"groups_9", func(r *Rules) { r.GroupsCount = 9 }, "O número de grupos deve estar entre 1 e 8."},
			{"qualifiers_0", func(r *Rules) { r.QualifiersPerGroup = 0 }, "O número de classificados por grupo deve ser pelo menos 1."},
			{"qualifiers_17", func(r *Rules) { r.QualifiersPerGroup = 17 }, "O número de classificados por grupo deve ser pelo menos 1."},
			{"extra_neg", func(r *Rules) { r.ExtraBestQualifiers = -1 }, "O número de melhores classificados extras não pode ser negativo."},
			{"total_qual_1", func(r *Rules) { r.GroupsCount = 1; r.QualifiersPerGroup = 1 }, "O total de equipes classificadas para o mata-mata deve estar entre 2 e 16."},
			{"total_qual_17", func(r *Rules) { r.GroupsCount = 4; r.QualifiersPerGroup = 4; r.ExtraBestQualifiers = 1 }, "O total de equipes classificadas para o mata-mata deve estar entre 2 e 16."},
			{"assists_neg", func(r *Rules) { r.MaxAssistsPerGoal = -1 }, "O máximo de assistências por gol deve ser entre 0 e 2."},
			{"assists_3", func(r *Rules) { r.MaxAssistsPerGoal = 3 }, "O máximo de assistências por gol deve ser entre 0 e 2."},
			{"period_min_0", func(r *Rules) { r.PeriodMinutes = 0 }, "As configurações de tempo e períodos devem ser maiores que zero."},
			{"periods_count_0", func(r *Rules) { r.PeriodsCount = 0 }, "As configurações de tempo e períodos devem ser maiores que zero."},
			{"ot_min_0", func(r *Rules) { r.OvertimeMinutes = 0 }, "As configurações de tempo e períodos devem ser maiores que zero."},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				r := DefaultRules()
				tc.mutate(&r)
				err := r.Validate()
				if !errors.Is(err, ErrInvalidRules) || err.Error() != tc.wantMsg {
					t.Fatalf("got err=%v, want %q", err, tc.wantMsg)
				}
			})
		}
	})

	t.Run("rejects_non_numeric_and_non_boolean_coercions", func(t *testing.T) {
		badMaps := []map[string]any{
			{"groups_count": "abc"},
			{"groups_count": []int{1}},
			{"double_round_robin": "false-ish"},
			{"has_third_place_match": "nope"},
			{"tie_break_order": []string{"points", "points"}},
			{"tie_break_order": []string{"invalid_criterion"}},
			{"tie_break_order": "points"},
			{"knockout_tie_resolution": "sudden_death"},
		}
		for i, m := range badMaps {
			if _, err := RulesFromMap(m); !errors.Is(err, ErrInvalidRules) {
				t.Errorf("case %d (%v): expected ErrInvalidRules, got %v", i, m, err)
			}
		}

		var r Rules
		if err := json.Unmarshal([]byte(`"not-an-object"`), &r); !errors.Is(err, ErrInvalidRules) {
			t.Fatalf("expected ErrInvalidRules for string JSON, got %v", err)
		}
		if err := json.Unmarshal([]byte(`{"groups_count": "3", "double_round_robin": "1", "group_tie_mode": "overtime_shootout"}`), &r); err != nil {
			t.Fatalf("expected valid coercion, got %v", err)
		}
		if r.GroupsCount != 3 || !r.DoubleRoundRobin || !r.AllowGroupOvertimeOrShootout {
			t.Fatalf("unexpected coerced rules: %+v", r)
		}
	})
}

func TestComputeGameScoresAndDecideWinner(t *testing.T) {
	t.Run("ComputeGameScores_ignores_soft_deleted_and_counts_shootout_separately", func(t *testing.T) {
		events := []GameEvent{
			{Type: GameEventTypeGoal, Side: TeamSideHome},
			{Type: GameEventTypeGoal, Side: TeamSideAway},
			{Type: GameEventTypeGoal, Side: TeamSideAway, Deleted: true},
			{Type: GameEventTypePeriodMark, PeriodMarkType: "overtime_start"},
			{Type: GameEventTypeShootoutAttempt, Side: TeamSideHome, ShootoutScored: true},
			{Type: GameEventTypeShootoutAttempt, Side: TeamSideAway, ShootoutScored: false},
			{Type: GameEventTypeShootoutAttempt, Side: TeamSideAway, ShootoutScored: true, Deleted: true},
		}
		got := ComputeGameScores(events)
		if got.HomeRegularScore != 1 || got.AwayRegularScore != 1 ||
			got.HomeShootoutScore != 1 || got.AwayShootoutScore != 0 ||
			!got.WentToOvertime || !got.WentToShootout {
			t.Fatalf("unexpected score summary: %+v", got)
		}
	})

	t.Run("DecideWinner_errors_and_outcomes", func(t *testing.T) {
		rulesDrawAllowed := DefaultRules()
		rulesNoGroupDraw := DefaultRules()
		rulesNoGroupDraw.AllowGroupOvertimeOrShootout = true

		// Missing teams
		_, err := DecideWinner(Game{Phase: GamePhaseGroup}, rulesDrawAllowed)
		if !errors.Is(err, ErrGameFinish) || err.Error() != "A partida precisa ter as duas equipes definidas para ser encerrada." {
			t.Fatalf("missing teams err = %v", err)
		}

		// Group draw allowed -> nil winner/loser
		decDraw, err := DecideWinner(Game{
			Phase:            GamePhaseGroup,
			HomeTeamID:       int64Ptr(1),
			AwayTeamID:       int64Ptr(2),
			HomeRegularScore: 2,
			AwayRegularScore: 2,
		}, rulesDrawAllowed)
		if err != nil || decDraw.WinnerTeamID != nil || decDraw.LoserTeamID != nil {
			t.Fatalf("expected draw decision, got %+v err=%v", decDraw, err)
		}

		// Group tie when AllowGroupOvertimeOrShootout=true without shootout winner
		_, err = DecideWinner(Game{
			Phase:            GamePhaseGroup,
			HomeTeamID:       int64Ptr(1),
			AwayTeamID:       int64Ptr(2),
			HomeRegularScore: 2,
			AwayRegularScore: 2,
		}, rulesNoGroupDraw)
		if !errors.Is(err, ErrGameFinish) || err.Error() != "As regras deste campeonato não permitem empate na fase de grupos; defina o vencedor na prorrogação ou shootout." {
			t.Fatalf("group tie disallowed err = %v", err)
		}

		// Knockout tie without shootout winner
		_, err = DecideWinner(Game{
			Phase:            GamePhaseFinal,
			HomeTeamID:       int64Ptr(1),
			AwayTeamID:       int64Ptr(2),
			HomeRegularScore: 0,
			AwayRegularScore: 0,
		}, rulesDrawAllowed)
		if !errors.Is(err, ErrGameFinish) || err.Error() != "Jogos do mata-mata exigem um vencedor (no tempo normal, prorrogação ou disputa de shootout)." {
			t.Fatalf("knockout tie err = %v", err)
		}

		// Knockout decided on shootout
		decSO, err := DecideWinner(Game{
			Phase:             GamePhaseFinal,
			HomeTeamID:        int64Ptr(1),
			AwayTeamID:        int64Ptr(2),
			HomeRegularScore:  1,
			AwayRegularScore:  1,
			WentToShootout:    true,
			HomeShootoutScore: 1,
			AwayShootoutScore: 2,
		}, rulesDrawAllowed)
		if err != nil || *decSO.WinnerTeamID != 2 || *decSO.LoserTeamID != 1 {
			t.Fatalf("shootout decision = %+v err=%v", decSO, err)
		}
	})
}

// Ported from TournamentEngineLifecycleTest.php & ChampionshipHttpTest.php:
// - "avança vencedores e perdedores (3º lugar), resolve byes automaticamente e bloqueia reabertura de semifinal quando a final já iniciou"
// - "executa ciclo completo com desempate manual auditado, mata-mata, shootout separado de gols, reabertura com travas de fase e resumo com pódio"
// - "executa torneio determinístico completo de 8 equipes exclusivamente via HTTP com reabertura da final e atualização do pódio"
func TestLifecyclePureAdvanceReopenCompleteAndSummary(t *testing.T) {
	t.Run("six_qualifiers_byes_advance_reopen_locks_and_podium", func(t *testing.T) {
		rules := DefaultRules()
		rules.GroupsCount = 3
		rules.QualifiersPerGroup = 2
		rules.HasThirdPlaceMatch = true

		standings := map[string]GroupStandings{
			"A": {GroupCode: "A", AllGamesFinished: true, Rows: []StandingRow{
				makeTestStandingRow(1, 1, "A", 3, 1, 2, 2, 0, true),
				makeTestStandingRow(2, 2, "A", 0, 0, -2, 0, 2, true),
			}},
			"B": {GroupCode: "B", AllGamesFinished: true, Rows: []StandingRow{
				makeTestStandingRow(1, 3, "B", 3, 1, 2, 2, 0, true),
				makeTestStandingRow(2, 4, "B", 0, 0, -2, 0, 2, true),
			}},
			"C": {GroupCode: "C", AllGamesFinished: true, Rows: []StandingRow{
				makeTestStandingRow(1, 5, "C", 3, 1, 2, 2, 0, true),
				makeTestStandingRow(2, 6, "C", 0, 0, -2, 0, 2, true),
			}},
		}

		slots, err := BracketPlanner{}.BuildKnockoutSlots(rules, standings)
		if err != nil {
			t.Fatalf("BuildKnockoutSlots failed: %v", err)
		}
		slots, err = ResolveByes(slots)
		if err != nil {
			t.Fatalf("ResolveByes failed: %v", err)
		}

		slotMap := func(sl []KnockoutSlot) map[string]KnockoutSlot {
			m := make(map[string]KnockoutSlot, len(sl))
			for _, s := range sl {
				m[s.SlotKey] = s
			}
			return m
		}

		m := slotMap(slots)
		if *m["SF1"].HomeTeamID != 1 || *m["SF1"].AwayTeamID != 3 {
			t.Fatalf("SF1 after byes = %+v, want home=1 away=3", m["SF1"])
		}

		// Finish QF3 (5 beats 4) and QF4 (2 beats 6) -> populate SF2
		slots, err = AdvanceKnockout(slots, "QF3", 5, int64Ptr(4))
		if err != nil {
			t.Fatalf("Advance QF3 failed: %v", err)
		}
		slots, err = AdvanceKnockout(slots, "QF4", 2, int64Ptr(6))
		if err != nil {
			t.Fatalf("Advance QF4 failed: %v", err)
		}
		m = slotMap(slots)
		if *m["SF2"].HomeTeamID != 5 || *m["SF2"].AwayTeamID != 2 {
			t.Fatalf("SF2 = %+v, want home=5 away=2", m["SF2"])
		}

		// Finish SF1 (1 beats 3) and SF2 (5 beats 2) -> FINAL (1 vs 5) and 3RD (3 vs 2)
		slots, err = AdvanceKnockout(slots, "SF1", 1, int64Ptr(3))
		if err != nil {
			t.Fatalf("Advance SF1 failed: %v", err)
		}
		slots, err = AdvanceKnockout(slots, "SF2", 5, int64Ptr(2))
		if err != nil {
			t.Fatalf("Advance SF2 failed: %v", err)
		}
		m = slotMap(slots)
		if *m["FINAL"].HomeTeamID != 1 || *m["FINAL"].AwayTeamID != 5 {
			t.Fatalf("FINAL = %+v", m["FINAL"])
		}
		if *m["3RD"].HomeTeamID != 3 || *m["3RD"].AwayTeamID != 2 {
			t.Fatalf("3RD = %+v", m["3RD"])
		}

		// Convert slots into Games to test PlanReopenGame and IsChampionshipComplete
		toGames := func(sl []KnockoutSlot, statuses map[string]GameStatus, winners map[string]*int64) []Game {
			out := make([]Game, len(sl))
			for i, s := range sl {
				st := GameStatusScheduled
				if s.IsBye {
					st = GameStatusFinished
				}
				if override, ok := statuses[s.SlotKey]; ok {
					st = override
				}
				var w *int64
				if s.IsBye {
					w = s.HomeTeamID
				}
				if ww, ok := winners[s.SlotKey]; ok {
					w = ww
				}
				out[i] = Game{
					ID:           int64(i + 1),
					Phase:        s.Phase,
					RoundNumber:  s.RoundNumber,
					SlotKey:      s.SlotKey,
					HomeSource:   s.HomeSource,
					AwaySource:   s.AwaySource,
					HomeTeamID:   s.HomeTeamID,
					AwayTeamID:   s.AwayTeamID,
					Status:       st,
					IsBye:        s.IsBye,
					WinnerTeamID: w,
				}
			}
			return out
		}

		statuses := map[string]GameStatus{
			"QF3": GameStatusFinished, "QF4": GameStatusFinished,
			"SF1": GameStatusFinished, "SF2": GameStatusFinished,
		}
		winners := map[string]*int64{
			"QF3": int64Ptr(5), "QF4": int64Ptr(2),
			"SF1": int64Ptr(1), "SF2": int64Ptr(5),
		}
		games := toGames(slots, statuses, winners)

		// Reopen SF1 while FINAL and 3RD are scheduled -> clears home in FINAL and 3RD
		var sf1Game Game
		for _, g := range games {
			if g.SlotKey == "SF1" {
				sf1Game = g
			}
		}
		reopenPlan, err := PlanReopenGame(sf1Game, games, ReopenState{Status: ChampionshipStatusKnockoutStage, BracketGenerated: true}, "Revisão", false)
		if err != nil {
			t.Fatalf("PlanReopenGame SF1 failed: %v", err)
		}
		if len(reopenPlan.DependentClears) != 2 {
			t.Fatalf("DependentClears len = %d, want 2", len(reopenPlan.DependentClears))
		}

		// Start FINAL -> reopening SF1 is blocked
		statuses["FINAL"] = GameStatusLive
		gamesFinalLive := toGames(slots, statuses, winners)
		_, err = PlanReopenGame(sf1Game, gamesFinalLive, ReopenState{Status: ChampionshipStatusKnockoutStage, BracketGenerated: true}, "Bloqueado", false)
		if !errors.Is(err, ErrGameReopen) || err.Error() != "Não é possível reabrir esta partida pois a fase seguinte já foi iniciada." {
			t.Fatalf("reopen blocked err = %v", err)
		}

		// Finish FINAL (1 wins) while 3RD is still scheduled -> NOT complete yet!
		statuses["FINAL"] = GameStatusFinished
		winners["FINAL"] = int64Ptr(1)
		gamesOnlyFinalDone := toGames(slots, statuses, winners)
		complete, err := IsChampionshipComplete(rules, gamesOnlyFinalDone)
		if err != nil {
			t.Fatalf("IsChampionshipComplete failed: %v", err)
		}
		if complete {
			t.Fatal("championship should not be complete while 3RD is scheduled")
		}
		podiumPartial := PodiumResolver{}.Resolve(gamesOnlyFinalDone)
		if *podiumPartial.ChampionTeamID != 1 || *podiumPartial.RunnerUpTeamID != 5 || podiumPartial.ThirdPlaceTeamID != nil {
			t.Fatalf("partial podium = %+v", podiumPartial)
		}

		// Finish 3RD (2 wins) -> complete and full podium!
		statuses["3RD"] = GameStatusFinished
		winners["3RD"] = int64Ptr(2)
		gamesAllDone := toGames(slots, statuses, winners)
		completeAll, err := IsChampionshipComplete(rules, gamesAllDone)
		if err != nil {
			t.Fatalf("IsChampionshipComplete allDone failed: %v", err)
		}
		if !completeAll {
			t.Fatal("expected championship to be complete")
		}
		podiumFull := PodiumResolver{}.Resolve(gamesAllDone)
		if *podiumFull.ChampionTeamID != 1 || *podiumFull.RunnerUpTeamID != 5 || *podiumFull.ThirdPlaceTeamID != 2 {
			t.Fatalf("full podium = %+v", podiumFull)
		}

		// Reopening FINAL when completed transitions status back to knockout_stage
		var finalGame Game
		for _, g := range gamesAllDone {
			if g.SlotKey == "FINAL" {
				finalGame = g
			}
		}
		reopenFinalPlan, err := PlanReopenGame(finalGame, gamesAllDone, ReopenState{Status: ChampionshipStatusCompleted, BracketGenerated: true}, "Revisão da final", false)
		if err != nil {
			t.Fatalf("PlanReopenGame FINAL failed: %v", err)
		}
		if reopenFinalPlan.NewChampionshipStatus != ChampionshipStatusKnockoutStage || !reopenFinalPlan.ClearCompletedAt {
			t.Fatalf("reopenFinalPlan = %+v", reopenFinalPlan)
		}
	})

	t.Run("reopen_group_game_checks_and_BuildSummary_leaders", func(t *testing.T) {
		groupGame := Game{ID: 1, Phase: GamePhaseGroup, GroupCode: "A", SlotKey: "G-A-L1-1-2", HomeTeamID: int64Ptr(1), AwayTeamID: int64Ptr(2), Status: GameStatusFinished}
		koScheduled := Game{ID: 2, Phase: GamePhaseFinal, SlotKey: "FINAL", Status: GameStatusScheduled}
		koLive := Game{ID: 2, Phase: GamePhaseFinal, SlotKey: "FINAL", Status: GameStatusLive}
		byeGame := Game{ID: 3, Phase: GamePhaseQuarterFinal, SlotKey: "QF1", IsBye: true, Status: GameStatusFinished}

		if _, err := PlanReopenGame(byeGame, nil, ReopenState{}, "motivo", false); !errors.Is(err, ErrGameReopen) {
			t.Fatalf("expected bye reopen error, got %v", err)
		}
		if _, err := PlanReopenGame(groupGame, nil, ReopenState{}, "  ", false); !errors.Is(err, ErrGameReopen) {
			t.Fatalf("expected empty reason error, got %v", err)
		}
		if _, err := PlanReopenGame(koLive, nil, ReopenState{}, "motivo", false); !errors.Is(err, ErrGameReopen) {
			t.Fatalf("expected non-finished error, got %v", err)
		}
		if _, err := PlanReopenGame(groupGame, []Game{groupGame, koScheduled}, ReopenState{Status: ChampionshipStatusKnockoutStage, BracketGenerated: true}, "motivo", false); !errors.Is(err, ErrGameReopen) {
			t.Fatalf("expected resetBracket confirmation error, got %v", err)
		}
		planReset, err := PlanReopenGame(groupGame, []Game{groupGame, koScheduled}, ReopenState{Status: ChampionshipStatusKnockoutStage, BracketGenerated: true}, "motivo", true)
		if err != nil || !planReset.ShouldResetBracket || planReset.NewChampionshipStatus != ChampionshipStatusGroupStage {
			t.Fatalf("unexpected planReset: %+v err=%v", planReset, err)
		}
		if _, err := PlanReopenGame(groupGame, []Game{groupGame, koLive}, ReopenState{Status: ChampionshipStatusKnockoutStage, BracketGenerated: true}, "motivo", true); !errors.Is(err, ErrGameReopen) {
			t.Fatalf("expected knockout started error, got %v", err)
		}

		// ValidateAndMergeTieResolution
		teams := []Team{
			makeTestTeam(1, "T1", "A", 1),
			makeTestTeam(2, "T2", "A", 2),
			makeTestTeam(3, "T3", "A", 3),
			makeTestTeam(4, "T4", "A", 4),
		}
		merged, err := ValidateAndMergeTieResolution("A", []int64{2, 1}, "Sorteio 1", teams, nil)
		if err != nil {
			t.Fatalf("ValidateAndMergeTieResolution 1 failed: %v", err)
		}
		merged, err = ValidateAndMergeTieResolution("A", []int64{4, 3}, "Sorteio 2", teams, merged)
		if err != nil || len(merged["A"]) != 2 {
			t.Fatalf("ValidateAndMergeTieResolution 2 = %v err=%v", merged, err)
		}
		// Overlapping replaces previous bucket {2, 1}
		merged, err = ValidateAndMergeTieResolution("A", []int64{1, 2}, "Correção", teams, merged)
		if err != nil || len(merged["A"]) != 2 || !slices.Equal(merged["A"][1], []int64{1, 2}) {
			t.Fatalf("ValidateAndMergeTieResolution overlap = %v err=%v", merged, err)
		}

		// BuildSummary with scorers, 1st/2nd assists, and shootout excluded from goals
		rules := DefaultRules()
		rules.GroupsCount = 1
		rules.QualifiersPerGroup = 2
		players := []Player{
			{ID: 101, TeamID: 1, Name: "Bruno", JerseyNumber: 10},
			{ID: 102, TeamID: 1, Name: "Carlos", JerseyNumber: 11},
			{ID: 103, TeamID: 1, Name: "Daniel", JerseyNumber: 4},
			{ID: 201, TeamID: 2, Name: "André", JerseyNumber: 9},
		}
		games := []Game{
			{ID: 10, Phase: GamePhaseGroup, GroupCode: "A", SlotKey: "G-A-L1-1-2", HomeTeamID: int64Ptr(1), AwayTeamID: int64Ptr(2), Status: GameStatusFinished, HomeRegularScore: 2, AwayRegularScore: 1},
			{ID: 11, Phase: GamePhaseFinal, SlotKey: "FINAL", HomeTeamID: int64Ptr(1), AwayTeamID: int64Ptr(2), Status: GameStatusFinished, HomeRegularScore: 0, AwayRegularScore: 0, WentToShootout: true, HomeShootoutScore: 1, AwayShootoutScore: 0, WinnerTeamID: int64Ptr(1)},
		}
		events := []GameEvent{
			{GameID: 10, Type: GameEventTypeGoal, Side: TeamSideHome, PrimaryPlayerID: int64Ptr(101), FirstAssistPlayerID: int64Ptr(102), SecondAssistPlayerID: int64Ptr(103)},
			{GameID: 10, Type: GameEventTypeGoal, Side: TeamSideHome, PrimaryPlayerID: int64Ptr(101)},
			{GameID: 10, Type: GameEventTypeGoal, Side: TeamSideAway, PrimaryPlayerID: int64Ptr(201)},
			{GameID: 11, Type: GameEventTypeShootoutAttempt, Side: TeamSideHome, PrimaryPlayerID: int64Ptr(101), ShootoutScored: true},
		}
		summary, err := BuildSummary(rules, teams[:2], players, games, events, nil)
		if err != nil {
			t.Fatalf("BuildSummary failed: %v", err)
		}
		if summary.TotalGames != 2 || summary.FinishedGames != 2 || summary.TotalGoals != 3 {
			t.Fatalf("summary totals = %+v", summary)
		}
		if len(summary.TopScorers) != 2 || summary.TopScorers[0].PlayerID != 101 || summary.TopScorers[0].Goals != 2 {
			t.Fatalf("TopScorers = %+v", summary.TopScorers)
		}
		if len(summary.TopAssists) != 2 || summary.TopAssists[0].PlayerID != 102 || summary.TopAssists[1].PlayerID != 103 {
			t.Fatalf("TopAssists = %+v", summary.TopAssists)
		}
		if *summary.Podium.ChampionTeamID != 1 || *summary.Podium.RunnerUpTeamID != 2 {
			t.Fatalf("Podium = %+v", summary.Podium)
		}
	})
}
