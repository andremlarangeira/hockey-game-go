package models

type ChampionshipStatus string

const (
	ChampionshipStatusDraft         ChampionshipStatus = "draft"
	ChampionshipStatusGroupStage    ChampionshipStatus = "group_stage"
	ChampionshipStatusKnockoutStage ChampionshipStatus = "knockout_stage"
	ChampionshipStatusCompleted     ChampionshipStatus = "completed"
)

func (s ChampionshipStatus) IsValid() bool {
	switch s {
	case ChampionshipStatusDraft,
		ChampionshipStatusGroupStage,
		ChampionshipStatusKnockoutStage,
		ChampionshipStatusCompleted:
		return true
	}

	return false
}

func (s ChampionshipStatus) Label() string {
	switch s {
	case ChampionshipStatusDraft:
		return "Rascunho"
	case ChampionshipStatusGroupStage:
		return "Fase de grupos"
	case ChampionshipStatusKnockoutStage:
		return "Mata-mata"
	case ChampionshipStatusCompleted:
		return "Encerrado"
	}

	return string(s)
}

type GamePhase string

const (
	GamePhaseGroup        GamePhase = "group"
	GamePhaseRoundOf16    GamePhase = "round_of_16"
	GamePhaseQuarterFinal GamePhase = "quarter_final"
	GamePhaseSemiFinal    GamePhase = "semi_final"
	GamePhaseThirdPlace   GamePhase = "third_place"
	GamePhaseFinal        GamePhase = "final"
)

func (p GamePhase) IsValid() bool {
	switch p {
	case GamePhaseGroup,
		GamePhaseRoundOf16,
		GamePhaseQuarterFinal,
		GamePhaseSemiFinal,
		GamePhaseThirdPlace,
		GamePhaseFinal:
		return true
	}

	return false
}

func (p GamePhase) IsKnockout() bool {
	return p != GamePhaseGroup
}

func (p GamePhase) Label() string {
	switch p {
	case GamePhaseGroup:
		return "Fase de grupos"
	case GamePhaseRoundOf16:
		return "Oitavas de final"
	case GamePhaseQuarterFinal:
		return "Quartas de final"
	case GamePhaseSemiFinal:
		return "Semifinal"
	case GamePhaseThirdPlace:
		return "Disputa de 3º lugar"
	case GamePhaseFinal:
		return "Final"
	}

	return string(p)
}

type GameStatus string

const (
	GameStatusScheduled GameStatus = "scheduled"
	GameStatusLive      GameStatus = "live"
	GameStatusFinished  GameStatus = "finished"
)

func (s GameStatus) IsValid() bool {
	switch s {
	case GameStatusScheduled, GameStatusLive, GameStatusFinished:
		return true
	}

	return false
}

func (s GameStatus) Label() string {
	switch s {
	case GameStatusScheduled:
		return "Agendado"
	case GameStatusLive:
		return "Em andamento"
	case GameStatusFinished:
		return "Encerrado"
	}

	return string(s)
}

type GameEventType string

const (
	GameEventTypeGoal            GameEventType = "goal"
	GameEventTypeShootoutAttempt GameEventType = "shootout_attempt"
	GameEventTypePeriodMark      GameEventType = "period_mark"
)

func (t GameEventType) IsValid() bool {
	switch t {
	case GameEventTypeGoal, GameEventTypeShootoutAttempt, GameEventTypePeriodMark:
		return true
	}

	return false
}

type PlayerPosition string

const (
	PlayerPositionGoalkeeper PlayerPosition = "goalkeeper"
	PlayerPositionDefender   PlayerPosition = "defender"
	PlayerPositionForward    PlayerPosition = "forward"
	PlayerPositionUniversal  PlayerPosition = "universal"
)

func (p PlayerPosition) IsValid() bool {
	switch p {
	case PlayerPositionGoalkeeper,
		PlayerPositionDefender,
		PlayerPositionForward,
		PlayerPositionUniversal:
		return true
	}

	return false
}

func (p PlayerPosition) Label() string {
	switch p {
	case PlayerPositionGoalkeeper:
		return "Goleiro"
	case PlayerPositionDefender:
		return "Defensor"
	case PlayerPositionForward:
		return "Atacante"
	case PlayerPositionUniversal:
		return "Universal"
	}

	return string(p)
}

type TeamSide string

const (
	TeamSideHome TeamSide = "home"
	TeamSideAway TeamSide = "away"
)

func (s TeamSide) IsValid() bool {
	return s == TeamSideHome || s == TeamSideAway
}

type KnockoutTieResolution string

const (
	KnockoutTieResolutionOvertimeThenShootout KnockoutTieResolution = "overtime_then_shootout"
	KnockoutTieResolutionShootoutOnly         KnockoutTieResolution = "shootout_only"
)

func (r KnockoutTieResolution) IsValid() bool {
	return r == KnockoutTieResolutionOvertimeThenShootout || r == KnockoutTieResolutionShootoutOnly
}

func (r KnockoutTieResolution) Label() string {
	switch r {
	case KnockoutTieResolutionOvertimeThenShootout:
		return "Prorrogação seguida de pênaltis/shootout"
	case KnockoutTieResolutionShootoutOnly:
		return "Direto para pênaltis/shootout"
	}

	return string(r)
}

type TieBreakCriterion string

const (
	TieBreakPoints             TieBreakCriterion = "points"
	TieBreakHeadToHead         TieBreakCriterion = "head_to_head"
	TieBreakWins               TieBreakCriterion = "wins"
	TieBreakGoalDifference     TieBreakCriterion = "goal_difference"
	TieBreakGoalsFor           TieBreakCriterion = "goals_for"
	TieBreakFewestGoalsAgainst TieBreakCriterion = "fewest_goals_against"
	TieBreakManualDraw         TieBreakCriterion = "manual_draw"
)

func (c TieBreakCriterion) IsValid() bool {
	switch c {
	case TieBreakPoints,
		TieBreakHeadToHead,
		TieBreakWins,
		TieBreakGoalDifference,
		TieBreakGoalsFor,
		TieBreakFewestGoalsAgainst,
		TieBreakManualDraw:
		return true
	}

	return false
}

func (c TieBreakCriterion) Label() string {
	switch c {
	case TieBreakPoints:
		return "Pontos"
	case TieBreakHeadToHead:
		return "Confronto direto"
	case TieBreakWins:
		return "Vitórias"
	case TieBreakGoalDifference:
		return "Saldo de gols"
	case TieBreakGoalsFor:
		return "Gols pró"
	case TieBreakFewestGoalsAgainst:
		return "Menos gols contra"
	case TieBreakManualDraw:
		return "Sorteio manual"
	}

	return string(c)
}
