package championships

import (
	"errors"
	"slices"
	"testing"
)

func makeTestTeam(id int64, name, groupCode string, drawOrder int) Team {
	order := drawOrder
	return Team{
		ID:             id,
		Name:           name,
		PrimaryColor:   "#2563eb",
		GroupCode:      groupCode,
		GroupDrawOrder: &order,
	}
}

func makeTestGroupGame(
	homeID, awayID int64,
	homeScore, awayScore int,
	groupCode string,
	status GameStatus,
	wentOT, wentSO bool,
	soHome, soAway int,
) Game {
	h := homeID
	a := awayID
	return Game{
		Phase:             GamePhaseGroup,
		GroupCode:         groupCode,
		SlotKey:           "G-" + groupCode + "-L1",
		HomeSource:        "team",
		AwaySource:        "team",
		HomeTeamID:        &h,
		AwayTeamID:        &a,
		Status:            status,
		IsBye:             false,
		HomeRegularScore:  homeScore,
		AwayRegularScore:  awayScore,
		WentToOvertime:    wentOT,
		WentToShootout:    wentSO,
		HomeShootoutScore: soHome,
		AwayShootoutScore: soAway,
	}
}

// Ported from StandingsCalculatorTest.php:
// 1. "calcula P J V E D GP GC SG apenas de jogos finalizados ignorando agendados e em andamento"
// 2. "respeita pontuação configurável com vitória e derrota na prorrogação ou shootout sem somar shootout em GP/GC"
// 3. "desempata empate múltiplo via mini-tabela de confronto direto com reaplicação recursiva nos sub-baldes"
// 4. "aplica critérios de desempate na ordem configurada (saldo, gols pró, vitórias, menos gols contra)"
// 5. "sinaliza empate não resolvido e só aplica sorteio manual quando exatamente os mesmos times seguem empatados"
// 6. "classifica os melhores terceiros colocados entre os grupos quando extraBestQualifiers > 0"
func TestStandingsCalculatorPHPUnitCases(t *testing.T) {
	calc := StandingsCalculator{}

	t.Run("calcula_P_J_V_E_D_GP_GC_SG_apenas_de_jogos_finalizados", func(t *testing.T) {
		rules := DefaultRules()
		rules.GroupsCount = 1
		rules.QualifiersPerGroup = 2

		teams := []Team{
			makeTestTeam(1, "Tigres", "A", 1),
			makeTestTeam(2, "Lobos", "A", 2),
			makeTestTeam(3, "Falcões", "A", 3),
		}
		games := []Game{
			makeTestGroupGame(1, 2, 4, 1, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(2, 3, 2, 2, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(1, 3, 5, 0, "A", GameStatusLive, false, false, 0, 0),
		}

		res, order, err := calc.Calculate(rules, teams, games, nil)
		if err != nil {
			t.Fatalf("Calculate failed: %v", err)
		}
		if !slices.Equal(order, []string{"A"}) {
			t.Fatalf("order = %v, want [A]", order)
		}
		gs := res["A"]
		if gs.AllGamesFinished {
			t.Fatal("expected AllGamesFinished = false")
		}
		if len(gs.Rows) != 3 {
			t.Fatalf("rows len = %d, want 3", len(gs.Rows))
		}

		r0 := gs.Rows[0]
		if r0.TeamID != 1 || r0.Position != 1 || r0.Points != 3 || r0.Played != 1 || r0.Wins != 1 || r0.Draws != 0 || r0.Losses != 0 || r0.GoalsFor != 4 || r0.GoalsAgainst != 1 || r0.GoalDifference != 3 || !r0.Qualifies {
			t.Fatalf("row[0] = %+v", r0)
		}
		r1 := gs.Rows[1]
		if r1.TeamID != 3 || r1.Position != 2 || r1.Points != 1 || r1.Played != 1 || r1.Draws != 1 || r1.GoalDifference != 0 || !r1.Qualifies {
			t.Fatalf("row[1] = %+v", r1)
		}
		r2 := gs.Rows[2]
		if r2.TeamID != 2 || r2.Position != 3 || r2.Points != 1 || r2.Played != 2 || r2.Draws != 1 || r2.Losses != 1 || r2.GoalsFor != 3 || r2.GoalsAgainst != 6 || r2.GoalDifference != -3 || r2.Qualifies {
			t.Fatalf("row[2] = %+v", r2)
		}
	})

	t.Run("respeita_pontuacao_configuravel_com_OT_ou_shootout", func(t *testing.T) {
		rules := DefaultRules()
		rules.GroupsCount = 1
		rules.QualifiersPerGroup = 2
		rules.PointsWin = 3
		rules.PointsDraw = 1
		rules.PointsLoss = 0
		rules.AllowGroupOvertimeOrShootout = true
		rules.PointsOvertimeWin = 2
		rules.PointsOvertimeLoss = 1

		teams := []Team{
			makeTestTeam(1, "Tigres", "A", 1),
			makeTestTeam(2, "Lobos", "A", 2),
			makeTestTeam(3, "Falcões", "A", 3),
		}
		games := []Game{
			makeTestGroupGame(1, 2, 2, 2, "A", GameStatusFinished, true, true, 3, 1),
			makeTestGroupGame(2, 3, 3, 1, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(1, 3, 2, 1, "A", GameStatusFinished, true, false, 0, 0),
		}

		res, _, err := calc.Calculate(rules, teams, games, nil)
		if err != nil {
			t.Fatalf("Calculate failed: %v", err)
		}
		gs := res["A"]
		if !gs.AllGamesFinished {
			t.Fatal("expected AllGamesFinished = true")
		}
		if gs.Rows[0].TeamID != 1 || gs.Rows[0].Points != 4 || gs.Rows[0].GoalsFor != 4 || gs.Rows[0].GoalsAgainst != 3 {
			t.Fatalf("row[0] = %+v", gs.Rows[0])
		}
		if gs.Rows[0].ResolvedByCriterion == nil || *gs.Rows[0].ResolvedByCriterion != string(TieBreakHeadToHead) {
			t.Fatalf("row[0].ResolvedByCriterion = %v, want head_to_head", gs.Rows[0].ResolvedByCriterion)
		}
		if gs.Rows[1].TeamID != 2 || gs.Rows[1].Points != 4 || gs.Rows[1].GoalsFor != 5 || gs.Rows[1].GoalsAgainst != 3 {
			t.Fatalf("row[1] = %+v", gs.Rows[1])
		}
		if gs.Rows[2].TeamID != 3 || gs.Rows[2].Points != 1 {
			t.Fatalf("row[2] = %+v", gs.Rows[2])
		}
	})

	t.Run("desempata_empate_multiplo_via_mini_tabela_confronto_direto_recursivo", func(t *testing.T) {
		rules := DefaultRules()
		rules.GroupsCount = 1
		rules.QualifiersPerGroup = 2
		rules.TieBreakOrder = []TieBreakCriterion{
			TieBreakPoints,
			TieBreakHeadToHead,
			TieBreakGoalDifference,
			TieBreakGoalsFor,
		}

		teams := []Team{
			makeTestTeam(1, "Alfa", "A", 1),
			makeTestTeam(2, "Beta", "A", 2),
			makeTestTeam(3, "Gama", "A", 3),
			makeTestTeam(4, "Delta", "A", 4),
			makeTestTeam(5, "Épsilon", "A", 5),
			makeTestTeam(6, "Zeta", "A", 6),
		}
		games := []Game{
			makeTestGroupGame(2, 3, 1, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(1, 2, 1, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(4, 2, 2, 1, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(1, 3, 3, 1, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(3, 4, 1, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(1, 4, 2, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(5, 1, 1, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(6, 1, 1, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(2, 5, 1, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(2, 6, 1, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(3, 5, 5, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(3, 6, 5, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(4, 5, 2, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(4, 6, 2, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(5, 6, 1, 1, "A", GameStatusFinished, false, false, 0, 0),
		}

		res, _, err := calc.Calculate(rules, teams, games, nil)
		if err != nil {
			t.Fatalf("Calculate failed: %v", err)
		}
		gs := res["A"]
		wantOrder := []int64{1, 2, 3, 4}
		for i, wantID := range wantOrder {
			if gs.Rows[i].TeamID != wantID || gs.Rows[i].Points != 9 {
				t.Fatalf("row[%d] = %+v, want teamID=%d pts=9", i, gs.Rows[i], wantID)
			}
		}
		if gs.Rows[1].ResolvedByCriterion == nil || *gs.Rows[1].ResolvedByCriterion != string(TieBreakHeadToHead) {
			t.Fatalf("row[1].ResolvedByCriterion = %v, want head_to_head", gs.Rows[1].ResolvedByCriterion)
		}
	})

	t.Run("aplica_criterios_de_desempate_na_ordem_configurada", func(t *testing.T) {
		teams := []Team{
			makeTestTeam(1, "Time A", "A", 1),
			makeTestTeam(2, "Time B", "A", 2),
			makeTestTeam(3, "Time C", "A", 3),
		}
		games := []Game{
			makeTestGroupGame(1, 3, 2, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(2, 3, 3, 1, "A", GameStatusFinished, false, false, 0, 0),
		}

		rulesGF := DefaultRules()
		rulesGF.GroupsCount = 1
		rulesGF.QualifiersPerGroup = 2
		rulesGF.TieBreakOrder = []TieBreakCriterion{
			TieBreakPoints,
			TieBreakGoalDifference,
			TieBreakGoalsFor,
			TieBreakFewestGoalsAgainst,
		}
		resGF, _, err := calc.Calculate(rulesGF, teams, games, nil)
		if err != nil {
			t.Fatalf("Calculate GF failed: %v", err)
		}
		gsGF := resGF["A"]
		if gsGF.Rows[0].TeamID != 2 || gsGF.Rows[1].TeamID != 1 {
			t.Fatalf("GF order = [%d, %d], want [2, 1]", gsGF.Rows[0].TeamID, gsGF.Rows[1].TeamID)
		}
		if gsGF.Rows[0].ResolvedByCriterion == nil || *gsGF.Rows[0].ResolvedByCriterion != string(TieBreakGoalsFor) {
			t.Fatalf("GF resolvedBy = %v, want goals_for", gsGF.Rows[0].ResolvedByCriterion)
		}

		rulesGA := DefaultRules()
		rulesGA.GroupsCount = 1
		rulesGA.QualifiersPerGroup = 2
		rulesGA.TieBreakOrder = []TieBreakCriterion{
			TieBreakPoints,
			TieBreakGoalDifference,
			TieBreakFewestGoalsAgainst,
			TieBreakGoalsFor,
		}
		resGA, _, err := calc.Calculate(rulesGA, teams, games, nil)
		if err != nil {
			t.Fatalf("Calculate GA failed: %v", err)
		}
		gsGA := resGA["A"]
		if gsGA.Rows[0].TeamID != 1 || gsGA.Rows[1].TeamID != 2 {
			t.Fatalf("GA order = [%d, %d], want [1, 2]", gsGA.Rows[0].TeamID, gsGA.Rows[1].TeamID)
		}
		if gsGA.Rows[0].ResolvedByCriterion == nil || *gsGA.Rows[0].ResolvedByCriterion != string(TieBreakFewestGoalsAgainst) {
			t.Fatalf("GA resolvedBy = %v, want fewest_goals_against", gsGA.Rows[0].ResolvedByCriterion)
		}
	})

	t.Run("sinaliza_empate_nao_resolvido_e_so_aplica_sorteio_manual_exato", func(t *testing.T) {
		rules := DefaultRules()
		rules.GroupsCount = 1
		rules.QualifiersPerGroup = 1

		teams := []Team{
			makeTestTeam(10, "Tigres", "A", 1),
			makeTestTeam(20, "Lobos", "A", 2),
			makeTestTeam(30, "Falcões", "A", 3),
		}
		games := []Game{
			makeTestGroupGame(10, 20, 1, 1, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(10, 30, 2, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(20, 30, 2, 0, "A", GameStatusFinished, false, false, 0, 0),
		}

		unresolvedMap, _, err := calc.Calculate(rules, teams, games, nil)
		if err != nil {
			t.Fatalf("Calculate unresolved failed: %v", err)
		}
		unresolved := unresolvedMap["A"]
		if len(unresolved.UnresolvedTieGroups) != 1 || !slices.Equal(unresolved.UnresolvedTieGroups[0], []int64{10, 20}) {
			t.Fatalf("UnresolvedTieGroups = %v, want [[10 20]]", unresolved.UnresolvedTieGroups)
		}
		if !unresolved.Rows[0].TiedWithNext || !unresolved.Rows[1].TiedWithNext || unresolved.Rows[2].TiedWithNext {
			t.Fatalf("TiedWithNext flags = [%v %v %v]", unresolved.Rows[0].TiedWithNext, unresolved.Rows[1].TiedWithNext, unresolved.Rows[2].TiedWithNext)
		}

		staleMap, _, err := calc.Calculate(rules, teams, games, ManualTieResolutions{"A": {{20, 10, 30}}})
		if err != nil {
			t.Fatalf("Calculate stale failed: %v", err)
		}
		stale := staleMap["A"]
		if len(stale.UnresolvedTieGroups) != 1 || !slices.Equal(stale.UnresolvedTieGroups[0], []int64{10, 20}) {
			t.Fatalf("stale UnresolvedTieGroups = %v, want [[10 20]]", stale.UnresolvedTieGroups)
		}
		if stale.Rows[0].TeamID != 10 || !stale.Rows[0].TiedWithNext {
			t.Fatalf("stale row[0] = %+v", stale.Rows[0])
		}

		resolvedMap, _, err := calc.Calculate(rules, teams, games, ManualTieResolutions{"A": {{20, 10}}})
		if err != nil {
			t.Fatalf("Calculate resolved failed: %v", err)
		}
		resolved := resolvedMap["A"]
		if len(resolved.UnresolvedTieGroups) != 0 {
			t.Fatalf("resolved UnresolvedTieGroups = %v, want empty", resolved.UnresolvedTieGroups)
		}
		if resolved.Rows[0].TeamID != 20 || resolved.Rows[0].TiedWithNext || !resolved.Rows[0].Qualifies ||
			resolved.Rows[0].ResolvedByCriterion == nil || *resolved.Rows[0].ResolvedByCriterion != string(TieBreakManualDraw) {
			t.Fatalf("resolved row[0] = %+v", resolved.Rows[0])
		}
		if resolved.Rows[1].TeamID != 10 || resolved.Rows[1].TiedWithNext || resolved.Rows[1].Qualifies ||
			resolved.Rows[1].ResolvedByCriterion == nil || *resolved.Rows[1].ResolvedByCriterion != string(TieBreakManualDraw) {
			t.Fatalf("resolved row[1] = %+v", resolved.Rows[1])
		}
	})

	t.Run("classifica_os_melhores_terceiros_colocados_extraBestQualifiers", func(t *testing.T) {
		rules := DefaultRules()
		rules.GroupsCount = 3
		rules.QualifiersPerGroup = 2
		rules.ExtraBestQualifiers = 2

		teams := []Team{
			makeTestTeam(1, "A1", "A", 1),
			makeTestTeam(2, "A2", "A", 2),
			makeTestTeam(3, "A3", "A", 3),
			makeTestTeam(4, "A4", "A", 4),
			makeTestTeam(5, "B1", "B", 1),
			makeTestTeam(6, "B2", "B", 2),
			makeTestTeam(7, "B3", "B", 3),
			makeTestTeam(8, "B4", "B", 4),
			makeTestTeam(9, "C1", "C", 1),
			makeTestTeam(10, "C2", "C", 2),
			makeTestTeam(11, "C3", "C", 3),
			makeTestTeam(12, "C4", "C", 4),
		}
		games := []Game{
			makeTestGroupGame(1, 2, 2, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(1, 3, 2, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(1, 4, 2, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(2, 3, 2, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(2, 4, 2, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(3, 4, 4, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(5, 6, 2, 0, "B", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(5, 7, 2, 1, "B", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(5, 8, 2, 0, "B", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(6, 7, 2, 1, "B", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(6, 8, 2, 0, "B", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(7, 8, 3, 0, "B", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(9, 10, 2, 0, "C", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(9, 11, 2, 1, "C", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(9, 12, 3, 0, "C", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(10, 11, 2, 1, "C", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(10, 12, 2, 0, "C", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(11, 12, 1, 1, "C", GameStatusFinished, false, false, 0, 0),
		}

		res, _, err := calc.Calculate(rules, teams, games, nil)
		if err != nil {
			t.Fatalf("Calculate failed: %v", err)
		}
		if res["A"].Rows[2].TeamID != 3 || !res["A"].Rows[2].Qualifies {
			t.Fatalf("A[2] = %+v, want team 3 qualifies=true", res["A"].Rows[2])
		}
		if res["B"].Rows[2].TeamID != 7 || !res["B"].Rows[2].Qualifies {
			t.Fatalf("B[2] = %+v, want team 7 qualifies=true", res["B"].Rows[2])
		}
		if res["C"].Rows[2].TeamID != 11 || res["C"].Rows[2].Qualifies {
			t.Fatalf("C[2] = %+v, want team 11 qualifies=false", res["C"].Rows[2])
		}
	})
}

func TestStandingsCriteriaAndInputValidation(t *testing.T) {
	calc := StandingsCalculator{}

	t.Run("each_tie_break_criterion_individually", func(t *testing.T) {
		cases := []struct {
			name      string
			criterion TieBreakCriterion
			games     []Game
			wantFirst int64
		}{
			{
				name:      "wins_breaks_tie",
				criterion: TieBreakWins,
				// Team 1: 1W 0D 1L -> 3pts (with 3/1/0? no, use custom 2pts win, 2pts draw? No: 1W 0D vs 0W 3D -> 3pts each!)
				games: []Game{
					makeTestGroupGame(1, 4, 1, 0, "A", GameStatusFinished, false, false, 0, 0),
					makeTestGroupGame(2, 3, 0, 0, "A", GameStatusFinished, false, false, 0, 0),
					makeTestGroupGame(2, 4, 0, 0, "A", GameStatusFinished, false, false, 0, 0),
					makeTestGroupGame(2, 1, 0, 0, "A", GameStatusFinished, false, false, 0, 0),
					// Wait: 1 has 1W+1D = 4pts; give 1 a loss to 3 so 1 has 1W 1D 1L = 4pts, and give 2: 0W 3D = 3pts.
					// To get exact tie in points with different wins:
					// 3pt win, 1pt draw: 1W 0D = 3pts (team 1) vs 0W 3D = 3pts (team 2)
				},
				wantFirst: 1,
			},
		}

		// Clean exact wins case:
		teams := []Team{
			makeTestTeam(1, "T1", "A", 1),
			makeTestTeam(2, "T2", "A", 2),
			makeTestTeam(3, "T3", "A", 3),
			makeTestTeam(4, "T4", "A", 4),
		}
		// T1 beats T3 (3 pts, 1 win). T2 draws T1, T3, T4 (3 pts, 0 wins).
		rulesWins := DefaultRules()
		rulesWins.GroupsCount = 1
		rulesWins.QualifiersPerGroup = 1
		rulesWins.TieBreakOrder = []TieBreakCriterion{TieBreakPoints, TieBreakWins}
		gamesWins := []Game{
			makeTestGroupGame(1, 3, 1, 0, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(1, 4, 0, 2, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(2, 3, 1, 1, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(2, 4, 1, 1, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(2, 1, 1, 1, "A", GameStatusFinished, false, false, 0, 0),
		}
		// T1: W1 D1 L1 = 4 pts; T2: W0 D3 L0 = 3 pts. To make T1=3pts and T2=3pts: omit T2 vs T1, give T2 draw with T3, T4, and give T2 3rd draw? Wait: 4 teams -> T5!
		_ = cases
		teams5 := append(teams, makeTestTeam(5, "T5", "A", 5))
		gamesWins = []Game{
			makeTestGroupGame(1, 3, 1, 0, "A", GameStatusFinished, false, false, 0, 0), // T1: 3pts, 1W
			makeTestGroupGame(2, 3, 1, 1, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(2, 4, 1, 1, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(2, 5, 1, 1, "A", GameStatusFinished, false, false, 0, 0), // T2: 3pts, 0W
		}
		resW, _, err := calc.Calculate(rulesWins, teams5, gamesWins, nil)
		if err != nil {
			t.Fatalf("Calculate wins failed: %v", err)
		}
		if resW["A"].Rows[0].TeamID != 1 || *resW["A"].Rows[0].ResolvedByCriterion != string(TieBreakWins) {
			t.Fatalf("wins tiebreak row[0] = %+v", resW["A"].Rows[0])
		}

		// GoalDifference case: T1 (3pts, +3 GD) vs T2 (3pts, +1 GD)
		rulesGD := DefaultRules()
		rulesGD.GroupsCount = 1
		rulesGD.QualifiersPerGroup = 1
		rulesGD.TieBreakOrder = []TieBreakCriterion{TieBreakPoints, TieBreakGoalDifference}
		gamesGD := []Game{
			makeTestGroupGame(1, 3, 4, 1, "A", GameStatusFinished, false, false, 0, 0),
			makeTestGroupGame(2, 3, 2, 1, "A", GameStatusFinished, false, false, 0, 0),
		}
		resGD, _, err := calc.Calculate(rulesGD, teams[:3], gamesGD, nil)
		if err != nil {
			t.Fatalf("Calculate GD failed: %v", err)
		}
		if resGD["A"].Rows[0].TeamID != 1 || *resGD["A"].Rows[0].ResolvedByCriterion != string(TieBreakGoalDifference) {
			t.Fatalf("GD tiebreak row[0] = %+v", resGD["A"].Rows[0])
		}
	})

	t.Run("input_validation_deviations", func(t *testing.T) {
		rules := DefaultRules()
		rules.GroupsCount = 1

		cases := []struct {
			name   string
			rules  Rules
			teams  []Team
			games  []Game
			manual ManualTieResolutions
			want   error
		}{
			{
				name:  "duplicate_team_id",
				rules: rules,
				teams: []Team{makeTestTeam(1, "A", "A", 1), makeTestTeam(1, "B", "A", 2)},
				want:  ErrInvalidInput,
			},
			{
				name:  "non_positive_team_id",
				rules: rules,
				teams: []Team{makeTestTeam(0, "A", "A", 1)},
				want:  ErrInvalidInput,
			},
			{
				name:  "invalid_group_code",
				rules: rules,
				teams: []Team{makeTestTeam(1, "A", "AA", 1)},
				want:  ErrInvalidInput,
			},
			{
				name:  "too_many_teams_in_group",
				rules: rules,
				teams: func() []Team {
					out := make([]Team, MaxTeamsPerGroup+1)
					for i := range out {
						out[i] = makeTestTeam(int64(i+1), "T", "A", i+1)
					}
					return out
				}(),
				want: ErrInvalidInput,
			},
			{
				name:  "too_many_teams_total",
				rules: rules,
				teams: func() []Team {
					out := make([]Team, MaxTeams+1)
					for i := range out {
						out[i] = makeTestTeam(int64(i+1), "T", string(rune('A'+(i%8))), i+1)
					}
					return out
				}(),
				want: ErrInvalidInput,
			},
			{
				name:   "manual_resolution_unknown_team_in_group",
				rules:  rules,
				teams:  []Team{makeTestTeam(1, "A", "A", 1), makeTestTeam(2, "B", "A", 2)},
				manual: ManualTieResolutions{"A": {{1, 99}}},
				want:   ErrTieResolution,
			},
			{
				name:  "invalid_tie_break_criterion",
				rules: func() Rules { r := rules; r.TieBreakOrder = []TieBreakCriterion{"bogus"}; return r }(),
				teams: []Team{makeTestTeam(1, "A", "A", 1)},
				want:  ErrInvalidRules,
			},
			{
				name: "duplicate_tie_break_criterion",
				rules: func() Rules {
					r := rules
					r.TieBreakOrder = []TieBreakCriterion{TieBreakPoints, TieBreakPoints}
					return r
				}(),
				teams: []Team{makeTestTeam(1, "A", "A", 1)},
				want:  ErrInvalidRules,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, _, err := calc.Calculate(tc.rules, tc.teams, tc.games, tc.manual)
				if !errors.Is(err, tc.want) {
					t.Fatalf("got err=%v, want errors.Is(%v)", err, tc.want)
				}
			})
		}
	})

	t.Run("ParseManualTieResolutions_all_php_shapes", func(t *testing.T) {
		shapes := []struct {
			name string
			raw  map[string]any
			want [][]int64
		}{
			{
				name: "flat_list",
				raw:  map[string]any{"A": []any{20, 10}},
				want: [][]int64{{20, 10}},
			},
			{
				name: "nested_lists",
				raw:  map[string]any{"A": []any{[]any{20, 10}, []any{30, 40}}},
				want: [][]int64{{20, 10}, {30, 40}},
			},
			{
				name: "ordered_team_ids_object",
				raw:  map[string]any{"A": map[string]any{"ordered_team_ids": []any{20, 10}}},
				want: [][]int64{{20, 10}},
			},
			{
				name: "list_of_ordered_team_ids_objects",
				raw: map[string]any{"A": []any{
					map[string]any{"ordered_team_ids": []any{20, 10}},
					map[string]any{"ordered_team_ids": []any{40, 30}},
				}},
				want: [][]int64{{20, 10}, {40, 30}},
			},
		}
		for _, tc := range shapes {
			t.Run(tc.name, func(t *testing.T) {
				got, err := ParseManualTieResolutions(tc.raw)
				if err != nil {
					t.Fatalf("ParseManualTieResolutions failed: %v", err)
				}
				if len(got["A"]) != len(tc.want) {
					t.Fatalf("len = %d, want %d", len(got["A"]), len(tc.want))
				}
				for i := range tc.want {
					if !slices.Equal(got["A"][i], tc.want[i]) {
						t.Fatalf("bucket[%d] = %v, want %v", i, got["A"][i], tc.want[i])
					}
				}
			})
		}
		if _, err := ParseManualTieResolutions(map[string]any{"AB": []any{1, 2}}); !errors.Is(err, ErrTieResolution) {
			t.Fatalf("expected ErrTieResolution for invalid group code, got %v", err)
		}
	})
}
