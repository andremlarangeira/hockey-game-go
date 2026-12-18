package championships

import "fmt"

// ChampionshipStatus represents the lifecycle state of a championship.
type ChampionshipStatus string

const (
	ChampionshipStatusDraft         ChampionshipStatus = "draft"
	ChampionshipStatusGroupStage    ChampionshipStatus = "group_stage"
	ChampionshipStatusKnockoutStage ChampionshipStatus = "knockout_stage"
	ChampionshipStatusCompleted     ChampionshipStatus = "completed"
)

func AllChampionshipStatuses() []ChampionshipStatus {
	return []ChampionshipStatus{
		ChampionshipStatusDraft,
		ChampionshipStatusGroupStage,
		ChampionshipStatusKnockoutStage,
		ChampionshipStatusCompleted,
	}
}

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

// GamePhase identifies the tournament phase of a championship game.
type GamePhase string

const (
	GamePhaseGroup        GamePhase = "group"
	GamePhaseRoundOf16    GamePhase = "round_of_16"
	GamePhaseQuarterFinal GamePhase = "quarter_final"
	GamePhaseSemiFinal    GamePhase = "semi_final"
	GamePhaseThirdPlace   GamePhase = "third_place"
	GamePhaseFinal        GamePhase = "final"
)

func AllGamePhases() []GamePhase {
	return []GamePhase{
		GamePhaseGroup,
		GamePhaseRoundOf16,
		GamePhaseQuarterFinal,
		GamePhaseSemiFinal,
		GamePhaseThirdPlace,
		GamePhaseFinal,
	}
}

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

// IsKnockout returns true only for valid knockout phases (false for group or invalid values).
func (p GamePhase) IsKnockout() bool {
	switch p {
	case GamePhaseRoundOf16,
		GamePhaseQuarterFinal,
		GamePhaseSemiFinal,
		GamePhaseThirdPlace,
		GamePhaseFinal:
		return true
	}
	return false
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

// GameStatus represents the execution state of a championship game.
type GameStatus string

const (
	GameStatusScheduled GameStatus = "scheduled"
	GameStatusLive      GameStatus = "live"
	GameStatusFinished  GameStatus = "finished"
)

func AllGameStatuses() []GameStatus {
	return []GameStatus{
		GameStatusScheduled,
		GameStatusLive,
		GameStatusFinished,
	}
}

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

// GameEventType identifies the kind of event recorded in a championship game.
type GameEventType string

const (
	GameEventTypeGoal            GameEventType = "goal"
	GameEventTypeShootoutAttempt GameEventType = "shootout_attempt"
	GameEventTypePeriodMark      GameEventType = "period_mark"
)

func AllGameEventTypes() []GameEventType {
	return []GameEventType{
		GameEventTypeGoal,
		GameEventTypeShootoutAttempt,
		GameEventTypePeriodMark,
	}
}

func (t GameEventType) IsValid() bool {
	switch t {
	case GameEventTypeGoal, GameEventTypeShootoutAttempt, GameEventTypePeriodMark:
		return true
	}
	return false
}

// PlayerPosition represents the tactical role of a championship player.
type PlayerPosition string

const (
	PlayerPositionGoalkeeper PlayerPosition = "goalkeeper"
	PlayerPositionDefender   PlayerPosition = "defender"
	PlayerPositionForward    PlayerPosition = "forward"
	PlayerPositionUniversal  PlayerPosition = "universal"
)

func AllPlayerPositions() []PlayerPosition {
	return []PlayerPosition{
		PlayerPositionGoalkeeper,
		PlayerPositionDefender,
		PlayerPositionForward,
		PlayerPositionUniversal,
	}
}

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

// TeamSide represents home or away side in a game.
type TeamSide string

const (
	TeamSideHome TeamSide = "home"
	TeamSideAway TeamSide = "away"
)

func AllTeamSides() []TeamSide {
	return []TeamSide{TeamSideHome, TeamSideAway}
}

func (s TeamSide) IsValid() bool {
	return s == TeamSideHome || s == TeamSideAway
}

// KnockoutTieResolution defines how tied knockout games are decided.
type KnockoutTieResolution string

const (
	KnockoutTieResolutionOvertimeThenShootout KnockoutTieResolution = "overtime_then_shootout"
	KnockoutTieResolutionShootoutOnly         KnockoutTieResolution = "shootout_only"
)

func AllKnockoutTieResolutions() []KnockoutTieResolution {
	return []KnockoutTieResolution{
		KnockoutTieResolutionOvertimeThenShootout,
		KnockoutTieResolutionShootoutOnly,
	}
}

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

// TieBreakCriterion defines a group-stage tie-breaking criterion.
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

func AllTieBreakCriteria() []TieBreakCriterion {
	return []TieBreakCriterion{
		TieBreakPoints,
		TieBreakHeadToHead,
		TieBreakWins,
		TieBreakGoalDifference,
		TieBreakGoalsFor,
		TieBreakFewestGoalsAgainst,
		TieBreakManualDraw,
	}
}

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

// ParseChampionshipStatus parses a database or input string into ChampionshipStatus.
func ParseChampionshipStatus(raw string) (ChampionshipStatus, error) {
	v := ChampionshipStatus(raw)
	if !v.IsValid() {
		return "", newError(KindInvalidEnum, fmt.Sprintf("Status de campeonato inválido: %q.", raw))
	}
	return v, nil
}

// ParseGamePhase parses a database or input string into GamePhase.
func ParseGamePhase(raw string) (GamePhase, error) {
	v := GamePhase(raw)
	if !v.IsValid() {
		return "", newError(KindInvalidEnum, fmt.Sprintf("Fase de jogo inválida: %q.", raw))
	}
	return v, nil
}

// ParseGameStatus parses a database or input string into GameStatus.
func ParseGameStatus(raw string) (GameStatus, error) {
	v := GameStatus(raw)
	if !v.IsValid() {
		return "", newError(KindInvalidEnum, fmt.Sprintf("Status de jogo inválido: %q.", raw))
	}
	return v, nil
}

// ParseGameEventType parses a database or input string into GameEventType.
func ParseGameEventType(raw string) (GameEventType, error) {
	v := GameEventType(raw)
	if !v.IsValid() {
		return "", newError(KindInvalidEnum, fmt.Sprintf("Tipo de evento inválido: %q.", raw))
	}
	return v, nil
}

// ParsePlayerPosition parses a database or input string into PlayerPosition.
func ParsePlayerPosition(raw string) (PlayerPosition, error) {
	v := PlayerPosition(raw)
	if !v.IsValid() {
		return "", newError(KindInvalidEnum, fmt.Sprintf("Posição de jogador inválida: %q.", raw))
	}
	return v, nil
}

// ParseTeamSide parses a database or input string into TeamSide.
func ParseTeamSide(raw string) (TeamSide, error) {
	v := TeamSide(raw)
	if !v.IsValid() {
		return "", newError(KindInvalidEnum, fmt.Sprintf("Lado da equipe inválido: %q.", raw))
	}
	return v, nil
}

// ParseKnockoutTieResolution parses a database or input string into KnockoutTieResolution.
func ParseKnockoutTieResolution(raw string) (KnockoutTieResolution, error) {
	v := KnockoutTieResolution(raw)
	if !v.IsValid() {
		return "", newError(KindInvalidEnum, fmt.Sprintf("Resolução de empate no mata-mata inválida: %q.", raw))
	}
	return v, nil
}

// ParseTieBreakCriterion parses a database or input string into TieBreakCriterion.
func ParseTieBreakCriterion(raw string) (TieBreakCriterion, error) {
	v := TieBreakCriterion(raw)
	if !v.IsValid() {
		return "", newError(KindInvalidEnum, fmt.Sprintf("Critério de desempate inválido: %q.", raw))
	}
	return v, nil
}
