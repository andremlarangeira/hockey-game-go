package models

import "app/championships"

type ChampionshipStatus = championships.ChampionshipStatus

const (
	ChampionshipStatusDraft         = championships.ChampionshipStatusDraft
	ChampionshipStatusGroupStage    = championships.ChampionshipStatusGroupStage
	ChampionshipStatusKnockoutStage = championships.ChampionshipStatusKnockoutStage
	ChampionshipStatusCompleted     = championships.ChampionshipStatusCompleted
)

type GamePhase = championships.GamePhase

const (
	GamePhaseGroup        = championships.GamePhaseGroup
	GamePhaseRoundOf16    = championships.GamePhaseRoundOf16
	GamePhaseQuarterFinal = championships.GamePhaseQuarterFinal
	GamePhaseSemiFinal    = championships.GamePhaseSemiFinal
	GamePhaseThirdPlace   = championships.GamePhaseThirdPlace
	GamePhaseFinal        = championships.GamePhaseFinal
)

type GameStatus = championships.GameStatus

const (
	GameStatusScheduled = championships.GameStatusScheduled
	GameStatusLive      = championships.GameStatusLive
	GameStatusFinished  = championships.GameStatusFinished
)

type GameEventType = championships.GameEventType

const (
	GameEventTypeGoal            = championships.GameEventTypeGoal
	GameEventTypeShootoutAttempt = championships.GameEventTypeShootoutAttempt
	GameEventTypePeriodMark      = championships.GameEventTypePeriodMark
)

type PlayerPosition = championships.PlayerPosition

const (
	PlayerPositionGoalkeeper = championships.PlayerPositionGoalkeeper
	PlayerPositionDefender   = championships.PlayerPositionDefender
	PlayerPositionForward    = championships.PlayerPositionForward
	PlayerPositionUniversal  = championships.PlayerPositionUniversal
)

type TeamSide = championships.TeamSide

const (
	TeamSideHome = championships.TeamSideHome
	TeamSideAway = championships.TeamSideAway
)

type KnockoutTieResolution = championships.KnockoutTieResolution

const (
	KnockoutTieResolutionOvertimeThenShootout = championships.KnockoutTieResolutionOvertimeThenShootout
	KnockoutTieResolutionShootoutOnly         = championships.KnockoutTieResolutionShootoutOnly
)

type TieBreakCriterion = championships.TieBreakCriterion

const (
	TieBreakPoints             = championships.TieBreakPoints
	TieBreakHeadToHead         = championships.TieBreakHeadToHead
	TieBreakWins               = championships.TieBreakWins
	TieBreakGoalDifference     = championships.TieBreakGoalDifference
	TieBreakGoalsFor           = championships.TieBreakGoalsFor
	TieBreakFewestGoalsAgainst = championships.TieBreakFewestGoalsAgainst
	TieBreakManualDraw         = championships.TieBreakManualDraw
)
