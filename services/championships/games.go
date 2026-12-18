package championships

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"go.laravel.com/db"
	"uuid"

	domain "app/championships"
	"app/models"
	"app/tenancy"
)

var (
	gameHookMu             sync.RWMutex
	beforeRecordGoalTxHook func(ctx context.Context) error
)

// SetBeforeRecordGoalTransactionHook installs a test-only callback executed between the
// initial client_uuid lookup and the write transaction in RecordGoalWithResult.
// Passing nil clears it.
func SetBeforeRecordGoalTransactionHook(fn func(ctx context.Context) error) {
	gameHookMu.Lock()
	defer gameHookMu.Unlock()
	beforeRecordGoalTxHook = fn
}

// RecordEventResult reports the event, updated game, and whether the call was an idempotent duplicate.
type RecordEventResult struct {
	Event     models.ChampionshipGameEvent
	Game      models.ChampionshipGame
	Duplicate bool
}

// FinishGameResult reports the finished game and whether it was already finished.
type FinishGameResult struct {
	Game      models.ChampionshipGame
	Duplicate bool
}

// ScheduleGame sets venue and scheduled_at on a non-bye, non-finished game.
func (e *Engine) ScheduleGame(ctx context.Context, championshipID, gameID int64, in ScheduleGameInput) (models.ChampionshipGame, error) {
	return db.TransactionValue(ctx, func(txCtx context.Context) (models.ChampionshipGame, error) {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return models.ChampionshipGame{}, err
		}
		lockedGame, err := tenancy.LockChampionshipGame(txCtx, locked.ID, gameID)
		if err != nil {
			return models.ChampionshipGame{}, err
		}

		if _, err := domain.ParseGamePhase(string(lockedGame.Phase)); err != nil {
			return models.ChampionshipGame{}, err
		}
		gameStatus, err := domain.ParseGameStatus(string(lockedGame.Status))
		if err != nil {
			return models.ChampionshipGame{}, err
		}

		if lockedGame.IsBye {
			return models.ChampionshipGame{}, domain.NewError(domain.KindDomainRule, "Não é possível agendar um slot de avanço automático (bye).")
		}
		if gameStatus == domain.GameStatusFinished {
			return models.ChampionshipGame{}, domain.NewError(domain.KindDomainRule, "Não é possível alterar o agendamento de uma partida já encerrada.")
		}

		if _, err := tenancy.Update[models.ChampionshipGame](txCtx, lockedGame.ID, db.Values{
			"venue":        trimOptionalString(in.Venue),
			"scheduled_at": in.ScheduledAt,
		}); err != nil {
			return models.ChampionshipGame{}, err
		}

		return tenancy.FindByID[models.ChampionshipGame](txCtx, lockedGame.ID)
	})
}

// StartGame transitions a scheduled game with both teams assigned into live status.
func (e *Engine) StartGame(ctx context.Context, championshipID, gameID int64, startedAt *time.Time) (models.ChampionshipGame, error) {
	return db.TransactionValue(ctx, func(txCtx context.Context) (models.ChampionshipGame, error) {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return models.ChampionshipGame{}, err
		}
		lockedGame, err := tenancy.LockChampionshipGame(txCtx, locked.ID, gameID)
		if err != nil {
			return models.ChampionshipGame{}, err
		}

		if _, err := domain.ParseGamePhase(string(lockedGame.Phase)); err != nil {
			return models.ChampionshipGame{}, err
		}
		gameStatus, err := domain.ParseGameStatus(string(lockedGame.Status))
		if err != nil {
			return models.ChampionshipGame{}, err
		}

		if lockedGame.IsBye {
			return models.ChampionshipGame{}, domain.NewError(domain.KindDomainRule, "Slots de avanço automático (bye) não podem ser iniciados.")
		}
		if lockedGame.HomeTeamID == nil || lockedGame.AwayTeamID == nil {
			return models.ChampionshipGame{}, domain.NewError(domain.KindDomainRule, "A partida precisa ter as duas equipes definidas antes de ser iniciada.")
		}
		if gameStatus == domain.GameStatusFinished {
			return models.ChampionshipGame{}, domain.NewError(domain.KindDomainRule, "Esta partida já foi encerrada. Reabra a partida caso precise retificar a súmula.")
		}

		if gameStatus == domain.GameStatusScheduled {
			resolvedStart := lockedGame.StartedAt
			if resolvedStart == nil {
				if startedAt != nil {
					t := *startedAt
					resolvedStart = &t
				} else {
					t := nowUTC(txCtx)
					resolvedStart = &t
				}
			}
			if _, err := tenancy.Update[models.ChampionshipGame](txCtx, lockedGame.ID, db.Values{
				"status":     domain.GameStatusLive,
				"started_at": resolvedStart,
			}); err != nil {
				return models.ChampionshipGame{}, err
			}
		}

		return tenancy.FindByID[models.ChampionshipGame](txCtx, lockedGame.ID)
	})
}

// RecordGoal records a goal event (idempotently by client_uuid) and recomputes game scores.
func (e *Engine) RecordGoal(ctx context.Context, championshipID, gameID int64, in GoalInput) (models.ChampionshipGameEvent, error) {
	res, err := e.RecordGoalWithResult(ctx, championshipID, gameID, in)
	if err != nil {
		return models.ChampionshipGameEvent{}, err
	}
	return res.Event, nil
}

// RecordGoalWithResult records a goal event (idempotently by client_uuid), recomputes game scores,
// and reports the updated game alongside whether the event already existed.
func (e *Engine) RecordGoalWithResult(ctx context.Context, championshipID, gameID int64, in GoalInput) (RecordEventResult, error) {
	parsedUUID, err := parseOptionalUUID(in.ClientUUID)
	if err != nil {
		return RecordEventResult{}, err
	}

	if parsedUUID != nil {
		existing, found, err := findExistingEvent(ctx, championshipID, gameID, *parsedUUID)
		if err != nil {
			return RecordEventResult{}, err
		}
		if found {
			game, err := tenancy.FindByID[models.ChampionshipGame](ctx, gameID)
			if err != nil {
				return RecordEventResult{}, err
			}
			return RecordEventResult{Event: existing, Game: game, Duplicate: true}, nil
		}
	}

	gameHookMu.RLock()
	beforeHook := beforeRecordGoalTxHook
	gameHookMu.RUnlock()

	if beforeHook != nil {
		if err := beforeHook(ctx); err != nil {
			return RecordEventResult{}, err
		}
	}

	res, txErr := db.TransactionValue(ctx, func(txCtx context.Context) (RecordEventResult, error) {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return RecordEventResult{}, err
		}
		lockedGame, err := tenancy.LockChampionshipGame(txCtx, locked.ID, gameID)
		if err != nil {
			return RecordEventResult{}, err
		}

		if parsedUUID != nil && beforeHook == nil {
			existing, found, err := findExistingEventInLockedGame(txCtx, locked.ID, lockedGame.ID, *parsedUUID)
			if err != nil {
				return RecordEventResult{}, err
			}
			if found {
				return RecordEventResult{Event: existing, Game: lockedGame, Duplicate: true}, nil
			}
		}

		if _, err := domain.ParseChampionshipStatus(string(locked.Status)); err != nil {
			return RecordEventResult{}, err
		}
		gamePhase, err := domain.ParseGamePhase(string(lockedGame.Phase))
		if err != nil {
			return RecordEventResult{}, err
		}
		gameStatus, err := domain.ParseGameStatus(string(lockedGame.Status))
		if err != nil {
			return RecordEventResult{}, err
		}

		if lockedGame.IsBye {
			return RecordEventResult{}, domain.NewError(domain.KindDomainRule, "Não é possível registrar gols em um slot de bye.")
		}
		if gameStatus != domain.GameStatusLive {
			return RecordEventResult{}, domain.NewError(domain.KindDomainRule, "A partida precisa estar em andamento (ao vivo) para registrar gols.")
		}
		if lockedGame.HomeTeamID == nil || lockedGame.AwayTeamID == nil {
			return RecordEventResult{}, domain.NewError(domain.KindDomainRule, "A partida não possui as duas equipes definidas.")
		}

		side, err := domain.ParseTeamSide(string(in.Side))
		if err != nil {
			return RecordEventResult{}, err
		}

		rules := locked.Rules.V
		if in.Overtime {
			if gamePhase == domain.GamePhaseGroup && !rules.AllowGroupOvertimeOrShootout {
				return RecordEventResult{}, domain.NewError(domain.KindDomainRule, "As regras deste campeonato não permitem prorrogação na fase de grupos.")
			}
			if gamePhase.IsKnockout() && rules.KnockoutTieResolution == domain.KnockoutTieResolutionShootoutOnly {
				return RecordEventResult{}, domain.NewError(domain.KindDomainRule, "As regras deste campeonato definem desempate direto nos pênaltis/shootout, sem prorrogação.")
			}
		}

		period := in.Period
		if period < 1 {
			return RecordEventResult{}, domain.NewError(domain.KindInvalidInput, "O período do gol deve ser maior ou igual a 1.")
		}

		var teamID int64
		if side == domain.TeamSideHome {
			teamID = *lockedGame.HomeTeamID
		} else {
			teamID = *lockedGame.AwayTeamID
		}

		maxAssists := rules.MaxAssistsPerGoal
		if len(in.AssistIDs) > maxAssists {
			if maxAssists == 0 {
				return RecordEventResult{}, domain.NewError(domain.KindDomainRule, "As regras deste campeonato não permitem assistências.")
			}
			return RecordEventResult{}, domain.NewError(domain.KindDomainRule, fmt.Sprintf("As regras deste campeonato permitem no máximo %d assistência(s) por gol.", maxAssists))
		}

		if slices.Contains(in.AssistIDs, in.ScorerID) {
			return RecordEventResult{}, domain.NewError(domain.KindInvalidInput, "O autor do gol não pode dar assistência para o próprio gol.")
		}

		seenPlayers := make(map[int64]struct{}, 1+len(in.AssistIDs))
		playerIDs := make([]int64, 0, 1+len(in.AssistIDs))
		playerIDs = append(playerIDs, in.ScorerID)
		seenPlayers[in.ScorerID] = struct{}{}
		for _, aid := range in.AssistIDs {
			if _, dup := seenPlayers[aid]; dup {
				return RecordEventResult{}, domain.NewError(domain.KindInvalidInput, "As assistências de um gol devem ser de jogadores distintos.")
			}
			seenPlayers[aid] = struct{}{}
			playerIDs = append(playerIDs, aid)
		}

		hasForeignPlayer, err := tenancy.HasForeignIDs[models.ChampionshipPlayer](txCtx, playerIDs)
		if err != nil {
			return RecordEventResult{}, err
		}
		if hasForeignPlayer {
			return RecordEventResult{}, tenancy.ErrCrossTenantReference
		}

		validCount, err := tenancy.Query[models.ChampionshipPlayer](txCtx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
			return q.WhereEq("championship_id", locked.ID).
				WhereEq("championship_team_id", teamID).
				WhereIn("id", playerIDs)
		}).Count(txCtx)
		if err != nil {
			return RecordEventResult{}, err
		}
		if validCount != len(playerIDs) {
			return RecordEventResult{}, domain.NewError(domain.KindDomainRule, "O autor do gol e os assistentes devem pertencer ao elenco da equipe na partida.")
		}

		if err := ensureEventLimits(txCtx, locked.ID, lockedGame.ID); err != nil {
			return RecordEventResult{}, err
		}

		var firstAssistID, secondAssistID *int64
		if len(in.AssistIDs) > 0 {
			a1 := in.AssistIDs[0]
			firstAssistID = &a1
		}
		if len(in.AssistIDs) > 1 {
			a2 := in.AssistIDs[1]
			secondAssistID = &a2
		}

		scorerID := in.ScorerID
		sideCopy := side
		event := models.ChampionshipGameEvent{
			ChampionshipID:       locked.ID,
			ChampionshipGameID:   lockedGame.ID,
			ClientUUID:           parsedUUID,
			Type:                 domain.GameEventTypeGoal,
			Side:                 &sideCopy,
			TeamID:               &teamID,
			PrimaryPlayerID:      &scorerID,
			FirstAssistPlayerID:  firstAssistID,
			SecondAssistPlayerID: secondAssistID,
			Period:               &period,
			IsOvertime:           in.Overtime,
			ElapsedSeconds:       max(0, in.ElapsedSeconds),
			RemainingSeconds:     max(0, in.RemainingSeconds),
			RecordedAt:           nowUTC(txCtx),
		}
		if err := tenancy.Create(txCtx, &event); err != nil {
			return RecordEventResult{}, err
		}

		if _, err := recomputeGameScores(txCtx, lockedGame.ID); err != nil {
			return RecordEventResult{}, err
		}
		updatedGame, err := tenancy.FindByID[models.ChampionshipGame](txCtx, lockedGame.ID)
		if err != nil {
			return RecordEventResult{}, err
		}

		return RecordEventResult{Event: event, Game: updatedGame, Duplicate: false}, nil
	})
	if txErr != nil {
		if db.FailureOf(txErr) == db.UniqueViolation && parsedUUID != nil {
			existing, found, err := findExistingEvent(ctx, championshipID, gameID, *parsedUUID)
			if err == nil && found {
				_ = db.Transaction(ctx, func(txCtx context.Context) error {
					_, recErr := recomputeGameScores(txCtx, gameID)
					return recErr
				})
				updatedGame, gameErr := tenancy.FindByID[models.ChampionshipGame](ctx, gameID)
				if gameErr != nil {
					return RecordEventResult{}, gameErr
				}
				return RecordEventResult{Event: existing, Game: updatedGame, Duplicate: true}, nil
			}
		}
		return RecordEventResult{}, txErr
	}

	return res, nil
}

// RecordShootoutAttempt records a shootout attempt (idempotently by client_uuid) and recomputes scores.
func (e *Engine) RecordShootoutAttempt(ctx context.Context, championshipID, gameID int64, in ShootoutAttemptInput) (models.ChampionshipGameEvent, error) {
	res, err := e.RecordShootoutAttemptWithResult(ctx, championshipID, gameID, in)
	if err != nil {
		return models.ChampionshipGameEvent{}, err
	}
	return res.Event, nil
}

// RecordShootoutAttemptWithResult records a shootout attempt (idempotently by client_uuid),
// recomputes scores, and reports the updated game alongside duplicate status.
func (e *Engine) RecordShootoutAttemptWithResult(ctx context.Context, championshipID, gameID int64, in ShootoutAttemptInput) (RecordEventResult, error) {
	parsedUUID, err := parseOptionalUUID(in.ClientUUID)
	if err != nil {
		return RecordEventResult{}, err
	}

	if parsedUUID != nil {
		existing, found, err := findExistingEvent(ctx, championshipID, gameID, *parsedUUID)
		if err != nil {
			return RecordEventResult{}, err
		}
		if found {
			game, err := tenancy.FindByID[models.ChampionshipGame](ctx, gameID)
			if err != nil {
				return RecordEventResult{}, err
			}
			return RecordEventResult{Event: existing, Game: game, Duplicate: true}, nil
		}
	}

	res, txErr := db.TransactionValue(ctx, func(txCtx context.Context) (RecordEventResult, error) {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return RecordEventResult{}, err
		}
		lockedGame, err := tenancy.LockChampionshipGame(txCtx, locked.ID, gameID)
		if err != nil {
			return RecordEventResult{}, err
		}

		if parsedUUID != nil {
			existing, found, err := findExistingEventInLockedGame(txCtx, locked.ID, lockedGame.ID, *parsedUUID)
			if err != nil {
				return RecordEventResult{}, err
			}
			if found {
				return RecordEventResult{Event: existing, Game: lockedGame, Duplicate: true}, nil
			}
		}

		if _, err := domain.ParseChampionshipStatus(string(locked.Status)); err != nil {
			return RecordEventResult{}, err
		}
		gamePhase, err := domain.ParseGamePhase(string(lockedGame.Phase))
		if err != nil {
			return RecordEventResult{}, err
		}
		gameStatus, err := domain.ParseGameStatus(string(lockedGame.Status))
		if err != nil {
			return RecordEventResult{}, err
		}

		if lockedGame.IsBye {
			return RecordEventResult{}, domain.NewError(domain.KindDomainRule, "Não é possível registrar cobranças em um slot de bye.")
		}
		if gameStatus != domain.GameStatusLive {
			return RecordEventResult{}, domain.NewError(domain.KindDomainRule, "A partida precisa estar em andamento (ao vivo) para registrar cobranças de shootout.")
		}
		if lockedGame.HomeTeamID == nil || lockedGame.AwayTeamID == nil {
			return RecordEventResult{}, domain.NewError(domain.KindDomainRule, "A partida não possui as duas equipes definidas.")
		}
		if gamePhase == domain.GamePhaseGroup && !locked.Rules.V.AllowGroupOvertimeOrShootout {
			return RecordEventResult{}, domain.NewError(domain.KindDomainRule, "As regras deste campeonato permitem empate na fase de grupos e não utilizam disputa de shootout.")
		}
		if lockedGame.HomeRegularScore != lockedGame.AwayRegularScore {
			return RecordEventResult{}, domain.NewError(domain.KindDomainRule, "A disputa de shootout só é permitida quando o placar regulamentar/prorrogação está empatado.")
		}
		if in.Round < 1 {
			return RecordEventResult{}, domain.NewError(domain.KindInvalidInput, "A rodada do shootout deve ser maior ou igual a 1.")
		}

		side, err := domain.ParseTeamSide(string(in.Side))
		if err != nil {
			return RecordEventResult{}, err
		}

		var teamID int64
		if side == domain.TeamSideHome {
			teamID = *lockedGame.HomeTeamID
		} else {
			teamID = *lockedGame.AwayTeamID
		}

		hasForeignPlayer, err := tenancy.HasForeignIDs[models.ChampionshipPlayer](txCtx, []int64{in.ShooterID})
		if err != nil {
			return RecordEventResult{}, err
		}
		if hasForeignPlayer {
			return RecordEventResult{}, tenancy.ErrCrossTenantReference
		}

		shooterBelongs, err := tenancy.Query[models.ChampionshipPlayer](txCtx, func(q *tenancy.Filter[models.ChampionshipPlayer]) *tenancy.Filter[models.ChampionshipPlayer] {
			return q.WhereEq("championship_id", locked.ID).
				WhereEq("championship_team_id", teamID).
				WhereEq("id", in.ShooterID)
		}).Exists(txCtx)
		if err != nil {
			return RecordEventResult{}, err
		}
		if !shooterBelongs {
			return RecordEventResult{}, domain.NewError(domain.KindDomainRule, "O cobrador deve pertencer ao elenco da equipe na partida.")
		}

		if err := ensureEventLimits(txCtx, locked.ID, lockedGame.ID); err != nil {
			return RecordEventResult{}, err
		}

		shooterID := in.ShooterID
		round := in.Round
		scored := in.Scored
		sideCopy := side
		event := models.ChampionshipGameEvent{
			ChampionshipID:     locked.ID,
			ChampionshipGameID: lockedGame.ID,
			ClientUUID:         parsedUUID,
			Type:               domain.GameEventTypeShootoutAttempt,
			Side:               &sideCopy,
			TeamID:             &teamID,
			PrimaryPlayerID:    &shooterID,
			ShootoutRound:      &round,
			ShootoutScored:     &scored,
			RecordedAt:         nowUTC(txCtx),
		}
		if err := tenancy.Create(txCtx, &event); err != nil {
			return RecordEventResult{}, err
		}

		if _, err := recomputeGameScores(txCtx, lockedGame.ID); err != nil {
			return RecordEventResult{}, err
		}
		updatedGame, err := tenancy.FindByID[models.ChampionshipGame](txCtx, lockedGame.ID)
		if err != nil {
			return RecordEventResult{}, err
		}

		return RecordEventResult{Event: event, Game: updatedGame, Duplicate: false}, nil
	})
	if txErr != nil {
		if db.FailureOf(txErr) == db.UniqueViolation && parsedUUID != nil {
			existing, found, err := findExistingEvent(ctx, championshipID, gameID, *parsedUUID)
			if err == nil && found {
				_ = db.Transaction(ctx, func(txCtx context.Context) error {
					_, recErr := recomputeGameScores(txCtx, gameID)
					return recErr
				})
				updatedGame, gameErr := tenancy.FindByID[models.ChampionshipGame](ctx, gameID)
				if gameErr != nil {
					return RecordEventResult{}, gameErr
				}
				return RecordEventResult{Event: existing, Game: updatedGame, Duplicate: true}, nil
			}
		}
		return RecordEventResult{}, txErr
	}

	return res, nil
}

// RemoveEvent soft-deletes an active event in a live game, recomputes scores, and logs an audit entry.
func (e *Engine) RemoveEvent(ctx context.Context, championshipID, gameID, eventID int64, reason *string) error {
	_, err := e.RemoveEventWithResult(ctx, championshipID, gameID, eventID, reason)
	return err
}

// RemoveEventWithResult soft-deletes an active event in a live game (idempotently), recomputes scores,
// and returns the updated game alongside duplicate status.
func (e *Engine) RemoveEventWithResult(ctx context.Context, championshipID, gameID, eventID int64, reason *string) (RecordEventResult, error) {
	return db.TransactionValue(ctx, func(txCtx context.Context) (RecordEventResult, error) {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return RecordEventResult{}, err
		}
		lockedGame, err := tenancy.LockChampionshipGame(txCtx, locked.ID, gameID)
		if err != nil {
			return RecordEventResult{}, err
		}
		lockedEvent, err := tenancy.LockChampionshipGameEventWithTrashed(txCtx, locked.ID, lockedGame.ID, eventID)
		if err != nil {
			return RecordEventResult{}, err
		}

		if lockedEvent.IsDeleted() {
			return RecordEventResult{Event: lockedEvent, Game: lockedGame, Duplicate: true}, nil
		}

		gameStatus, err := domain.ParseGameStatus(string(lockedGame.Status))
		if err != nil {
			return RecordEventResult{}, err
		}
		eventType, err := domain.ParseGameEventType(string(lockedEvent.Type))
		if err != nil {
			return RecordEventResult{}, err
		}
		var sideVal any
		if lockedEvent.Side != nil {
			parsedSide, err := domain.ParseTeamSide(string(*lockedEvent.Side))
			if err != nil {
				return RecordEventResult{}, err
			}
			sideVal = string(parsedSide)
		}

		if gameStatus != domain.GameStatusLive {
			return RecordEventResult{}, domain.NewError(domain.KindDomainRule, "A partida precisa estar em andamento ou reaberta para remover eventos da súmula.")
		}

		beforeSnap := models.AuditSnapshot{
			"event_id":                lockedEvent.ID,
			"type":                    string(eventType),
			"side":                    sideVal,
			"team_id":                 lockedEvent.TeamID,
			"primary_player_id":       lockedEvent.PrimaryPlayerID,
			"first_assist_player_id":  lockedEvent.FirstAssistPlayerID,
			"second_assist_player_id": lockedEvent.SecondAssistPlayerID,
			"period":                  lockedEvent.Period,
			"is_overtime":             lockedEvent.IsOvertime,
			"shootout_round":          lockedEvent.ShootoutRound,
			"shootout_scored":         lockedEvent.ShootoutScored,
			"home_regular_score":      lockedGame.HomeRegularScore,
			"away_regular_score":      lockedGame.AwayRegularScore,
			"home_shootout_score":     lockedGame.HomeShootoutScore,
			"away_shootout_score":     lockedGame.AwayShootoutScore,
		}

		if _, err := tenancy.SoftDelete[models.ChampionshipGameEvent](txCtx, lockedEvent.ID); err != nil {
			return RecordEventResult{}, err
		}

		scoreSummary, err := recomputeGameScores(txCtx, lockedGame.ID)
		if err != nil {
			return RecordEventResult{}, err
		}

		afterSnap := models.AuditSnapshot{
			"home_regular_score":  scoreSummary.HomeRegularScore,
			"away_regular_score":  scoreSummary.AwayRegularScore,
			"home_shootout_score": scoreSummary.HomeShootoutScore,
			"away_shootout_score": scoreSummary.AwayShootoutScore,
			"went_to_overtime":    scoreSummary.WentToOvertime,
			"went_to_shootout":    scoreSummary.WentToShootout,
		}

		if err := writeAuditLog(txCtx, locked.ID, &lockedGame.ID, "event_removed", trimOptionalString(reason), beforeSnap, afterSnap, nowUTC(txCtx)); err != nil {
			return RecordEventResult{}, err
		}

		updatedGame, err := tenancy.FindByID[models.ChampionshipGame](txCtx, lockedGame.ID)
		if err != nil {
			return RecordEventResult{}, err
		}
		return RecordEventResult{Event: lockedEvent, Game: updatedGame, Duplicate: false}, nil
	})
}

// FinishGame recomputes scores, resolves the winner, advances knockout slots, completes the championship
// when all knockout games finish, and writes a game_finished audit log.
func (e *Engine) FinishGame(ctx context.Context, championshipID, gameID int64, finishedAt *time.Time) (models.ChampionshipGame, error) {
	res, err := e.FinishGameWithResult(ctx, championshipID, gameID, finishedAt)
	if err != nil {
		return models.ChampionshipGame{}, err
	}
	return res.Game, nil
}

// FinishGameWithResult finishes a game (idempotently) and returns whether it was already finished.
func (e *Engine) FinishGameWithResult(ctx context.Context, championshipID, gameID int64, finishedAt *time.Time) (FinishGameResult, error) {
	return db.TransactionValue(ctx, func(txCtx context.Context) (FinishGameResult, error) {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return FinishGameResult{}, err
		}
		lockedGame, err := tenancy.LockChampionshipGame(txCtx, locked.ID, gameID)
		if err != nil {
			return FinishGameResult{}, err
		}

		champStatus, err := domain.ParseChampionshipStatus(string(locked.Status))
		if err != nil {
			return FinishGameResult{}, err
		}
		gamePhase, err := domain.ParseGamePhase(string(lockedGame.Phase))
		if err != nil {
			return FinishGameResult{}, err
		}
		gameStatus, err := domain.ParseGameStatus(string(lockedGame.Status))
		if err != nil {
			return FinishGameResult{}, err
		}

		if gameStatus == domain.GameStatusFinished {
			return FinishGameResult{Game: lockedGame, Duplicate: true}, nil
		}
		if lockedGame.HomeTeamID == nil || lockedGame.AwayTeamID == nil {
			return FinishGameResult{}, domain.NewError(domain.KindGameFinish, "A partida precisa ter as duas equipes definidas para ser encerrada.")
		}

		scoreSummary, err := recomputeGameScores(txCtx, lockedGame.ID)
		if err != nil {
			return FinishGameResult{}, err
		}
		lockedGame.HomeRegularScore = scoreSummary.HomeRegularScore
		lockedGame.AwayRegularScore = scoreSummary.AwayRegularScore
		lockedGame.HomeShootoutScore = scoreSummary.HomeShootoutScore
		lockedGame.AwayShootoutScore = scoreSummary.AwayShootoutScore
		lockedGame.WentToOvertime = scoreSummary.WentToOvertime
		lockedGame.WentToShootout = scoreSummary.WentToShootout

		domainGame, err := toDomainGame(lockedGame)
		if err != nil {
			return FinishGameResult{}, err
		}
		decision, err := domain.DecideWinner(domainGame, locked.Rules.V)
		if err != nil {
			return FinishGameResult{}, err
		}

		now := nowUTC(txCtx)
		if finishedAt != nil {
			now = finishedAt.UTC()
		}
		startedAt := lockedGame.StartedAt
		if startedAt == nil {
			startedAt = &now
		}

		if _, err := tenancy.Update[models.ChampionshipGame](txCtx, lockedGame.ID, db.Values{
			"status":         domain.GameStatusFinished,
			"winner_team_id": decision.WinnerTeamID,
			"started_at":     startedAt,
			"finished_at":    &now,
		}); err != nil {
			return FinishGameResult{}, err
		}

		if gamePhase.IsKnockout() && decision.WinnerTeamID != nil {
			knockoutGames, err := tenancy.LockChampionshipGames(txCtx, locked.ID, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
				return q.WhereNe("phase", domain.GamePhaseGroup)
			})
			if err != nil {
				return FinishGameResult{}, err
			}
			domainKnockout, err := toDomainGames(knockoutGames)
			if err != nil {
				return FinishGameResult{}, err
			}
			if _, err := domain.AdvanceKnockout(knockoutSlotsFromGames(domainKnockout), lockedGame.SlotKey, *decision.WinnerTeamID, decision.LoserTeamID); err != nil {
				return FinishGameResult{}, err
			}

			winnerSource := "winner:" + lockedGame.SlotKey
			if _, err := tenancy.UpdateWhere[models.ChampionshipGame](txCtx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
				return q.WhereEq("championship_id", locked.ID).WhereEq("home_source", winnerSource)
			}, db.Values{"home_team_id": *decision.WinnerTeamID}); err != nil {
				return FinishGameResult{}, err
			}
			if _, err := tenancy.UpdateWhere[models.ChampionshipGame](txCtx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
				return q.WhereEq("championship_id", locked.ID).WhereEq("away_source", winnerSource)
			}, db.Values{"away_team_id": *decision.WinnerTeamID}); err != nil {
				return FinishGameResult{}, err
			}

			if decision.LoserTeamID != nil {
				loserSource := "loser:" + lockedGame.SlotKey
				if _, err := tenancy.UpdateWhere[models.ChampionshipGame](txCtx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
					return q.WhereEq("championship_id", locked.ID).WhereEq("home_source", loserSource)
				}, db.Values{"home_team_id": *decision.LoserTeamID}); err != nil {
					return FinishGameResult{}, err
				}
				if _, err := tenancy.UpdateWhere[models.ChampionshipGame](txCtx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
					return q.WhereEq("championship_id", locked.ID).WhereEq("away_source", loserSource)
				}, db.Values{"away_team_id": *decision.LoserTeamID}); err != nil {
					return FinishGameResult{}, err
				}
			}

			refreshedKnockout, err := tenancy.Query[models.ChampionshipGame](txCtx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
				return q.WhereEq("championship_id", locked.ID).WhereNe("phase", domain.GamePhaseGroup)
			}).OrderBy("id").Get(txCtx)
			if err != nil {
				return FinishGameResult{}, err
			}
			refreshedDomain, err := toDomainGames(refreshedKnockout)
			if err != nil {
				return FinishGameResult{}, err
			}
			complete, err := domain.IsChampionshipComplete(locked.Rules.V, refreshedDomain)
			if err != nil {
				return FinishGameResult{}, err
			}
			if complete {
				if _, err := tenancy.Update[models.Championship](txCtx, locked.ID, db.Values{
					"status":       domain.ChampionshipStatusCompleted,
					"completed_at": now,
				}); err != nil {
					return FinishGameResult{}, err
				}
				champStatus = domain.ChampionshipStatusCompleted
			}
		}

		updatedGame, err := tenancy.FindByID[models.ChampionshipGame](txCtx, lockedGame.ID)
		if err != nil {
			return FinishGameResult{}, err
		}

		if err := writeAuditLog(txCtx, locked.ID, &updatedGame.ID, "game_finished", nil, nil, gameSnapshot(updatedGame, champStatus), now); err != nil {
			return FinishGameResult{}, err
		}

		return FinishGameResult{Game: updatedGame, Duplicate: false}, nil
	})
}

// ReopenGame reopens a finished game, resetting the bracket or dependent downstream slots when permitted.
func (e *Engine) ReopenGame(ctx context.Context, championshipID, gameID int64, in ReopenGameInput) (models.ChampionshipGame, error) {
	return db.TransactionValue(ctx, func(txCtx context.Context) (models.ChampionshipGame, error) {
		locked, err := tenancy.LockChampionship(txCtx, championshipID)
		if err != nil {
			return models.ChampionshipGame{}, err
		}
		lockedGame, err := tenancy.LockChampionshipGame(txCtx, locked.ID, gameID)
		if err != nil {
			return models.ChampionshipGame{}, err
		}

		champStatus, err := domain.ParseChampionshipStatus(string(locked.Status))
		if err != nil {
			return models.ChampionshipGame{}, err
		}
		targetDomainGame, err := toDomainGame(lockedGame)
		if err != nil {
			return models.ChampionshipGame{}, err
		}

		allGames, err := tenancy.LockChampionshipGames(txCtx, locked.ID, nil)
		if err != nil {
			return models.ChampionshipGame{}, err
		}
		allDomainGames, err := toDomainGames(allGames)
		if err != nil {
			return models.ChampionshipGame{}, err
		}

		var knockoutIDs []int64
		var knockoutGames []models.ChampionshipGame
		for _, g := range allGames {
			if g.Phase != domain.GamePhaseGroup {
				knockoutIDs = append(knockoutIDs, g.ID)
				knockoutGames = append(knockoutGames, g)
			}
		}
		knockoutHasEvents := false
		if len(knockoutIDs) > 0 {
			knockoutHasEvents, err = tenancy.QueryWithTrashed[models.ChampionshipGameEvent](txCtx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
				return q.WhereIn("championship_game_id", knockoutIDs)
			}).Exists(txCtx)
			if err != nil {
				return models.ChampionshipGame{}, err
			}
		}

		winnerSource := "winner:" + lockedGame.SlotKey
		loserSource := "loser:" + lockedGame.SlotKey
		var dependentIDs []int64
		for _, g := range allGames {
			if g.HomeSource == winnerSource || g.HomeSource == loserSource || g.AwaySource == winnerSource || g.AwaySource == loserSource {
				dependentIDs = append(dependentIDs, g.ID)
			}
		}
		dependentHasEvents := false
		if len(dependentIDs) > 0 {
			dependentHasEvents, err = tenancy.QueryWithTrashed[models.ChampionshipGameEvent](txCtx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
				return q.WhereIn("championship_game_id", dependentIDs)
			}).Exists(txCtx)
			if err != nil {
				return models.ChampionshipGame{}, err
			}
		}

		plan, err := domain.PlanReopenGame(
			targetDomainGame,
			allDomainGames,
			domain.ReopenState{
				Status:             champStatus,
				BracketGenerated:   locked.BracketGeneratedAt != nil,
				KnockoutHasEvents:  knockoutHasEvents,
				DependentHasEvents: dependentHasEvents,
			},
			in.Reason,
			in.ResetBracket,
		)
		if err != nil {
			return models.ChampionshipGame{}, err
		}

		now := nowUTC(txCtx)
		trimmedReason := strings.TrimSpace(in.Reason)
		newChampStatus := plan.NewChampionshipStatus

		if plan.ShouldResetBracket {
			bracketSlots := make([]map[string]any, len(knockoutGames))
			for i, ko := range knockoutGames {
				bracketSlots[i] = map[string]any{
					"slot_key":     ko.SlotKey,
					"home_team_id": ko.HomeTeamID,
					"away_team_id": ko.AwayTeamID,
					"status":       string(ko.Status),
				}
			}
			var bracketGenAt any
			if locked.BracketGeneratedAt != nil {
				bracketGenAt = locked.BracketGeneratedAt.UTC().Format(time.RFC3339)
			}
			bracketBeforeSnap := models.AuditSnapshot{
				"status":               string(champStatus),
				"bracket_generated_at": bracketGenAt,
				"slots":                bracketSlots,
			}

			if _, err := tenancy.DeleteWhere[models.ChampionshipGame](txCtx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
				return q.WhereEq("championship_id", locked.ID).WhereNe("phase", domain.GamePhaseGroup)
			}); err != nil {
				return models.ChampionshipGame{}, err
			}

			if _, err := tenancy.Update[models.Championship](txCtx, locked.ID, db.Values{
				"status":               newChampStatus,
				"bracket_generated_at": nil,
				"completed_at":         nil,
			}); err != nil {
				return models.ChampionshipGame{}, err
			}

			bracketAfterSnap := models.AuditSnapshot{
				"status":               string(newChampStatus),
				"bracket_generated_at": nil,
				"slots":                []any{},
			}
			if err := writeAuditLog(txCtx, locked.ID, &lockedGame.ID, "bracket_reset", &trimmedReason, bracketBeforeSnap, bracketAfterSnap, now); err != nil {
				return models.ChampionshipGame{}, err
			}
		} else {
			for _, dc := range plan.DependentClears {
				clearVals := db.Values{}
				if dc.ClearHome {
					clearVals["home_team_id"] = nil
				}
				if dc.ClearAway {
					clearVals["away_team_id"] = nil
				}
				if len(clearVals) > 0 {
					if _, err := tenancy.UpdateWhere[models.ChampionshipGame](txCtx, func(q *tenancy.Filter[models.ChampionshipGame]) *tenancy.Filter[models.ChampionshipGame] {
						return q.WhereEq("championship_id", locked.ID).WhereEq("slot_key", dc.SlotKey)
					}, clearVals); err != nil {
						return models.ChampionshipGame{}, err
					}
				}
			}

			if newChampStatus != champStatus || plan.ClearCompletedAt {
				champVals := db.Values{"status": newChampStatus}
				if plan.ClearCompletedAt {
					champVals["completed_at"] = nil
				}
				if _, err := tenancy.Update[models.Championship](txCtx, locked.ID, champVals); err != nil {
					return models.ChampionshipGame{}, err
				}
			}
		}

		beforeSnap := gameSnapshot(lockedGame, champStatus)

		if _, err := tenancy.Update[models.ChampionshipGame](txCtx, lockedGame.ID, db.Values{
			"status":         domain.GameStatusLive,
			"winner_team_id": nil,
			"finished_at":    nil,
		}); err != nil {
			return models.ChampionshipGame{}, err
		}

		updatedGame, err := tenancy.FindByID[models.ChampionshipGame](txCtx, lockedGame.ID)
		if err != nil {
			return models.ChampionshipGame{}, err
		}

		afterSnap := gameSnapshot(updatedGame, newChampStatus)
		if err := writeAuditLog(txCtx, locked.ID, &updatedGame.ID, "game_reopened", &trimmedReason, beforeSnap, afterSnap, now); err != nil {
			return models.ChampionshipGame{}, err
		}

		return updatedGame, nil
	})
}

func parseOptionalUUID(raw *string) (*uuid.UUID, error) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}
	parsed, err := uuid.Parse(trimmed)
	if err != nil {
		return nil, domain.NewError(domain.KindInvalidInput, "client_uuid inválido.")
	}
	return &parsed, nil
}

func findExistingEvent(ctx context.Context, championshipID, gameID int64, clientUUID uuid.UUID) (models.ChampionshipGameEvent, bool, error) {
	if _, err := tenancy.FindByID[models.Championship](ctx, championshipID); err != nil {
		return models.ChampionshipGameEvent{}, false, err
	}
	return findExistingEventInLockedGame(ctx, championshipID, gameID, clientUUID)
}

func findExistingEventInLockedGame(ctx context.Context, championshipID, gameID int64, clientUUID uuid.UUID) (models.ChampionshipGameEvent, bool, error) {
	rows, err := tenancy.QueryWithTrashed[models.ChampionshipGameEvent](ctx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_id", championshipID).WhereEq("championship_game_id", gameID).WhereEq("client_uuid", clientUUID)
	}).Limit(1).Get(ctx)
	if err != nil {
		return models.ChampionshipGameEvent{}, false, err
	}
	if len(rows) == 0 {
		return models.ChampionshipGameEvent{}, false, nil
	}
	return rows[0], true, nil
}

func ensureEventLimits(ctx context.Context, championshipID, gameID int64) error {
	gameCount, err := tenancy.QueryWithTrashed[models.ChampionshipGameEvent](ctx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_game_id", gameID)
	}).Count(ctx)
	if err != nil {
		return err
	}
	if gameCount >= MaxEventsPerGame {
		return domain.NewError(domain.KindLimitExceeded, fmt.Sprintf("A partida atingiu o limite máximo de %d eventos.", MaxEventsPerGame))
	}

	champCount, err := tenancy.QueryWithTrashed[models.ChampionshipGameEvent](ctx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_id", championshipID)
	}).Count(ctx)
	if err != nil {
		return err
	}
	if champCount >= MaxEventsPerChampionship {
		return domain.NewError(domain.KindLimitExceeded, fmt.Sprintf("O campeonato atingiu o limite máximo de %d eventos.", MaxEventsPerChampionship))
	}

	return nil
}

func recomputeGameScores(ctx context.Context, gameID int64) (domain.GameScoreSummary, error) {
	events, err := tenancy.Query[models.ChampionshipGameEvent](ctx, func(q *tenancy.Filter[models.ChampionshipGameEvent]) *tenancy.Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_game_id", gameID)
	}).OrderBy("id").Get(ctx)
	if err != nil {
		return domain.GameScoreSummary{}, err
	}

	domainEvents, err := toDomainEvents(events)
	if err != nil {
		return domain.GameScoreSummary{}, err
	}

	summary := domain.ComputeGameScores(domainEvents)
	if _, err := tenancy.Update[models.ChampionshipGame](ctx, gameID, db.Values{
		"home_regular_score":  summary.HomeRegularScore,
		"away_regular_score":  summary.AwayRegularScore,
		"went_to_overtime":    summary.WentToOvertime,
		"went_to_shootout":    summary.WentToShootout,
		"home_shootout_score": summary.HomeShootoutScore,
		"away_shootout_score": summary.AwayShootoutScore,
	}); err != nil {
		return domain.GameScoreSummary{}, err
	}

	return summary, nil
}
