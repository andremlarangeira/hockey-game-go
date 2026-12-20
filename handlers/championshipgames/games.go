package championshipgames

import (
	"net/http"
	"strings"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	champdomain "app/championships"
	"app/handlers/championships"
	"app/rules"
	championshipsvc "app/services/championships"
)

type ScheduleGameRequest struct {
	Venue       *string `json:"venue"`
	Local       *string `json:"local"`
	ScheduledAt *string `json:"scheduled_at"`
	DataHora    *string `json:"data_hora"`
}

func (f *ScheduleGameRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Venue, rules.Max(140)).Label("local"),
		rule.Field(&f.Local, rules.Max(140)).Label("local"),
		rule.Field(&f.ScheduledAt, rules.DateTimeLike()).Label("data e hora"),
		rule.Field(&f.DataHora, rules.DateTimeLike()).Label("data e hora"),
	)
}

func (f *ScheduleGameRequest) ToInput() championshipsvc.ScheduleGameInput {
	venue := f.Venue
	if venue == nil {
		venue = f.Local
	}
	rawScheduled := f.ScheduledAt
	if rawScheduled == nil {
		rawScheduled = f.DataHora
	}
	var scheduledAt *time.Time
	if rawScheduled != nil {
		if parsed, ok := rules.ParseFlexibleDateTime(*rawScheduled); ok {
			scheduledAt = &parsed
		}
	}
	return championshipsvc.ScheduleGameInput{
		Venue:       venue,
		ScheduledAt: scheduledAt,
	}
}

type StartGameRequest struct {
	StartedAt *string `json:"started_at"`
}

func (f *StartGameRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.StartedAt, rules.DateTimeLike()).Label("início"),
	)
}

func (f *StartGameRequest) ResolvedStartedAt() *time.Time {
	if f.StartedAt == nil {
		return nil
	}
	if parsed, ok := rules.ParseFlexibleDateTime(*f.StartedAt); ok {
		return &parsed
	}
	return nil
}

type RecordGoalRequest struct {
	Side             string                         `json:"side"`
	ScorerID         int64                          `json:"scorer_id"`
	AssistIDs        validation.Sometimes[[]*int64] `json:"assist_ids"`
	FirstAssistID    *int64                         `json:"first_assist_id"`
	SecondAssistID   *int64                         `json:"second_assist_id"`
	AssistID         *int64                         `json:"assist_id"`
	Period           validation.Sometimes[int]      `json:"period"`
	IsOvertime       validation.Sometimes[any]      `json:"is_overtime"`
	Overtime         validation.Sometimes[any]      `json:"overtime"`
	ElapsedSeconds   validation.Sometimes[int]      `json:"elapsed_seconds"`
	RemainingSeconds validation.Sometimes[int]      `json:"remaining_seconds"`
	ClientUUID       *string                        `json:"client_uuid"`
}

func (f *RecordGoalRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Side, rules.Required(), rules.In(
			string(champdomain.TeamSideHome),
			string(champdomain.TeamSideAway),
		)).Label("lado"),
		rule.Field(&f.ScorerID, rules.Required()).
			Label("autor do gol").
			Invalid("Informe um identificador válido para o autor do gol."),
		rule.Field(&f.AssistIDs, rule.Each().Invalid("Informe identificadores válidos para as assistências.")).
			Label("assistências"),
		rule.Field(&f.FirstAssistID).Label("1ª assistência").Invalid("Informe um identificador válido para a 1ª assistência."),
		rule.Field(&f.SecondAssistID).Label("2ª assistência").Invalid("Informe um identificador válido para a 2ª assistência."),
		rule.Field(&f.AssistID).Label("assistência").Invalid("Informe um identificador válido para a assistência."),
		rule.Field(&f.Period, rules.Required(), rules.BetweenInt(1, 10)).
			Label("período").
			Invalid("Informe um número inteiro válido para o período."),
		rule.Field(&f.IsOvertime, rules.Required(), rules.StrictBoolean()).Label("prorrogação"),
		rule.Field(&f.Overtime, rules.Required(), rules.StrictBoolean()).Label("prorrogação"),
		rule.Field(&f.ElapsedSeconds, rules.Required(), rules.MinInt(0)).
			Label("tempo decorrido").
			Invalid("Informe um número inteiro válido para o tempo decorrido."),
		rule.Field(&f.RemainingSeconds, rules.Required(), rules.MinInt(0)).
			Label("tempo restante").
			Invalid("Informe um número inteiro válido para o tempo restante."),
		rule.Field(&f.ClientUUID, rules.UUID()).Label("identificador do evento"),
	)
}

func (f *RecordGoalRequest) ToInput() championshipsvc.GoalInput {
	var assistIDs []int64
	if rawList, ok := f.AssistIDs.Get(); ok {
		for _, id := range rawList {
			if id != nil {
				assistIDs = append(assistIDs, *id)
			}
		}
	} else {
		if f.FirstAssistID != nil {
			assistIDs = append(assistIDs, *f.FirstAssistID)
		} else if f.AssistID != nil {
			assistIDs = append(assistIDs, *f.AssistID)
		}
		if f.SecondAssistID != nil {
			assistIDs = append(assistIDs, *f.SecondAssistID)
		}
	}

	period := 1
	if p, ok := f.Period.Get(); ok {
		period = p
	}

	ot1 := false
	if raw, ok := f.IsOvertime.Get(); ok {
		if b, valid := rules.ParseStrictBool(raw); valid {
			ot1 = b
		}
	}
	ot2 := false
	if raw, ok := f.Overtime.Get(); ok {
		if b, valid := rules.ParseStrictBool(raw); valid {
			ot2 = b
		}
	}

	elapsed := 0
	if v, ok := f.ElapsedSeconds.Get(); ok {
		elapsed = v
	}
	remaining := 0
	if v, ok := f.RemainingSeconds.Get(); ok {
		remaining = v
	}

	return championshipsvc.GoalInput{
		Side:             champdomain.TeamSide(f.Side),
		ScorerID:         f.ScorerID,
		AssistIDs:        assistIDs,
		Period:           period,
		Overtime:         ot1 || ot2,
		ElapsedSeconds:   elapsed,
		RemainingSeconds: remaining,
		ClientUUID:       cleanOptionalUUID(f.ClientUUID),
	}
}

type RecordShootoutRequest struct {
	Side        string                    `json:"side"`
	ShooterID   *int64                    `json:"shooter_id"`
	PlayerID    *int64                    `json:"player_id"`
	Scored      validation.Sometimes[any] `json:"scored"`
	Convertido  validation.Sometimes[any] `json:"convertido"`
	Round       validation.Sometimes[int] `json:"round"`
	RoundNumber validation.Sometimes[int] `json:"round_number"`
	Rodada      validation.Sometimes[int] `json:"rodada"`
	ClientUUID  *string                   `json:"client_uuid"`
}

func (f *RecordShootoutRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Side, rules.Required(), rules.In(
			string(champdomain.TeamSideHome),
			string(champdomain.TeamSideAway),
		)).Label("lado"),
		rule.Field(&f.ShooterID, rule.When(f.PlayerID == nil, rules.Required())).
			Label("cobrador").
			Invalid("Informe um identificador válido para o cobrador."),
		rule.Field(&f.PlayerID).
			Label("cobrador").
			Invalid("Informe um identificador válido para o cobrador."),
		rule.Field(&f.Scored, rule.When(!f.Convertido.Present, rules.Required()), rules.StrictBoolean()).
			Label("convertido"),
		rule.Field(&f.Convertido, rules.Required(), rules.StrictBoolean()).
			Label("convertido"),
		rule.Field(&f.Round, rules.Required(), rules.BetweenInt(1, 50)).
			Label("rodada").
			Invalid("Informe um número inteiro válido para a rodada."),
		rule.Field(&f.RoundNumber, rules.Required(), rules.BetweenInt(1, 50)).
			Label("rodada").
			Invalid("Informe um número inteiro válido para a rodada."),
		rule.Field(&f.Rodada, rules.Required(), rules.BetweenInt(1, 50)).
			Label("rodada").
			Invalid("Informe um número inteiro válido para a rodada."),
		rule.Field(&f.ClientUUID, rules.UUID()).Label("identificador da cobrança"),
	)
}

func (f *RecordShootoutRequest) ToInput() championshipsvc.ShootoutAttemptInput {
	var shooterID int64
	if f.ShooterID != nil {
		shooterID = *f.ShooterID
	} else if f.PlayerID != nil {
		shooterID = *f.PlayerID
	}

	scored := false
	if raw, ok := f.Scored.Get(); ok {
		if b, valid := rules.ParseStrictBool(raw); valid {
			scored = b
		}
	} else if raw, ok := f.Convertido.Get(); ok {
		if b, valid := rules.ParseStrictBool(raw); valid {
			scored = b
		}
	}

	round := 1
	if v, ok := f.Round.Get(); ok {
		round = v
	} else if v, ok := f.RoundNumber.Get(); ok {
		round = v
	} else if v, ok := f.Rodada.Get(); ok {
		round = v
	}

	return championshipsvc.ShootoutAttemptInput{
		Side:       champdomain.TeamSide(f.Side),
		ShooterID:  shooterID,
		Scored:     scored,
		Round:      round,
		ClientUUID: cleanOptionalUUID(f.ClientUUID),
	}
}

type RemoveEventRequest struct {
	Motivo     *string `json:"motivo"`
	Reason     *string `json:"reason"`
	ClientUUID *string `json:"client_uuid"`
}

func (f *RemoveEventRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Motivo, rules.Max(500)).Label("motivo"),
		rule.Field(&f.Reason, rules.Max(500)).Label("motivo"),
		rule.Field(&f.ClientUUID, rules.UUID()).Label("identificador"),
	)
}

func (f *RemoveEventRequest) ResolvedReason() *string {
	if f.Motivo != nil {
		return f.Motivo
	}
	return f.Reason
}

type FinishGameRequest struct {
	FinishedAt *string `json:"finished_at"`
	ClientUUID *string `json:"client_uuid"`
}

func (f *FinishGameRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.FinishedAt, rules.DateTimeLike()).Label("término"),
		rule.Field(&f.ClientUUID, rules.UUID()).Label("identificador"),
	)
}

func (f *FinishGameRequest) ResolvedFinishedAt() *time.Time {
	if f.FinishedAt == nil {
		return nil
	}
	if parsed, ok := rules.ParseFlexibleDateTime(*f.FinishedAt); ok {
		return &parsed
	}
	return nil
}

type ReopenGameRequest struct {
	Motivo                *string                   `json:"motivo"`
	Reason                *string                   `json:"reason"`
	ResetarChave          validation.Sometimes[any] `json:"resetar_chave"`
	ResetBracket          validation.Sometimes[any] `json:"reset_bracket"`
	ResetUnstartedBracket validation.Sometimes[any] `json:"reset_unstarted_bracket"`
}

func (f *ReopenGameRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Motivo, rule.When(f.Reason == nil, rules.Required()), rules.Max(500)).
			Label("motivo"),
		rule.Field(&f.Reason, rules.Max(500)).Label("motivo"),
		rule.Field(&f.ResetarChave, rules.Required(), rules.StrictBoolean()).Label("resetar chave"),
		rule.Field(&f.ResetBracket, rules.Required(), rules.StrictBoolean()).Label("resetar chave"),
		rule.Field(&f.ResetUnstartedBracket, rules.Required(), rules.StrictBoolean()).Label("resetar chave"),
	)
}

func (f *ReopenGameRequest) ResolvedReason() string {
	if f.Motivo != nil {
		return *f.Motivo
	}
	if f.Reason != nil {
		return *f.Reason
	}
	return ""
}

func (f *ReopenGameRequest) ResolvedResetBracket() bool {
	if raw, ok := f.ResetarChave.Get(); ok {
		if b, valid := rules.ParseStrictBool(raw); valid {
			return b
		}
	}
	rb1 := false
	if raw, ok := f.ResetBracket.Get(); ok {
		if b, valid := rules.ParseStrictBool(raw); valid {
			rb1 = b
		}
	}
	rb2 := false
	if raw, ok := f.ResetUnstartedBracket.Get(); ok {
		if b, valid := rules.ParseStrictBool(raw); valid {
			rb2 = b
		}
	}
	return rb1 || rb2
}

func ShowLive(r *web.Request) *web.Response {
	champ, err := championships.FindChampionship(r)
	if err != nil {
		return championships.FailOrNotFound(err)
	}
	game, err := championships.FindGame(r, champ.ID)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	props, err := championships.LiveGameProps(r, champ, game)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	return inertia.Render("championships/GameLive", props)
}

func Schedule(r *web.Request) *web.Response {
	champ, err := championships.FindChampionship(r)
	if err != nil {
		return championships.FailOrNotFound(err)
	}
	game, err := championships.FindGame(r, champ.ID)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	form, err := r.Validate[ScheduleGameRequest]()
	if err != nil {
		return web.Fail(err)
	}

	if _, err := championshipsvc.New().ScheduleGame(r, champ.ID, game.ID, form.ToInput()); err != nil {
		return championships.FailOrNotFound(err)
	}

	return web.Back().With("success", rules.ChampionshipGameScheduledMessage)
}

func Start(r *web.Request) *web.Response {
	champ, err := championships.FindChampionship(r)
	if err != nil {
		return championships.FailOrNotFound(err)
	}
	game, err := championships.FindGame(r, champ.ID)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	form, err := r.Validate[StartGameRequest]()
	if err != nil {
		return web.Fail(err)
	}

	if _, err := championshipsvc.New().StartGame(r, champ.ID, game.ID, form.ResolvedStartedAt()); err != nil {
		return championships.FailOrNotFound(err)
	}

	return web.Back().With("success", rules.ChampionshipGameStartedMessage)
}

func RecordGoal(r *web.Request) *web.Response {
	champ, err := championships.FindChampionship(r)
	if err != nil {
		return championships.FailOrNotFound(err)
	}
	game, err := championships.FindGame(r, champ.ID)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	form, err := r.Validate[RecordGoalRequest]()
	if err != nil {
		return web.Fail(err)
	}

	res, err := championshipsvc.New().RecordGoalWithResult(r, champ.ID, game.ID, form.ToInput())
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	if championships.WantsJSON(r) {
		status := http.StatusCreated
		if res.Duplicate {
			status = http.StatusOK
		}
		return web.JSON(map[string]any{
			"id":                 res.Event.ID,
			"event_id":           res.Event.ID,
			"game_id":            res.Game.ID,
			"home_regular_score": res.Game.HomeRegularScore,
			"away_regular_score": res.Game.AwayRegularScore,
			"duplicate":          res.Duplicate,
		}).WithStatus(status)
	}

	return web.Back().With("success", rules.ChampionshipGoalRecordedMessage)
}

func RecordShootout(r *web.Request) *web.Response {
	champ, err := championships.FindChampionship(r)
	if err != nil {
		return championships.FailOrNotFound(err)
	}
	game, err := championships.FindGame(r, champ.ID)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	form, err := r.Validate[RecordShootoutRequest]()
	if err != nil {
		return web.Fail(err)
	}

	res, err := championshipsvc.New().RecordShootoutAttemptWithResult(r, champ.ID, game.ID, form.ToInput())
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	if championships.WantsJSON(r) {
		status := http.StatusCreated
		if res.Duplicate {
			status = http.StatusOK
		}
		return web.JSON(map[string]any{
			"id":                  res.Event.ID,
			"event_id":            res.Event.ID,
			"game_id":             res.Game.ID,
			"home_shootout_score": res.Game.HomeShootoutScore,
			"away_shootout_score": res.Game.AwayShootoutScore,
			"duplicate":           res.Duplicate,
		}).WithStatus(status)
	}

	return web.Back().With("success", rules.ChampionshipShootoutRecordedMessage)
}

func RemoveEvent(r *web.Request) *web.Response {
	champ, err := championships.FindChampionship(r)
	if err != nil {
		return championships.FailOrNotFound(err)
	}
	game, err := championships.FindGame(r, champ.ID)
	if err != nil {
		return championships.FailOrNotFound(err)
	}
	event, err := championships.FindEventWithTrashed(r, champ.ID, game.ID)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	form, err := r.Validate[RemoveEventRequest]()
	if err != nil {
		return web.Fail(err)
	}

	res, err := championshipsvc.New().RemoveEventWithResult(r, champ.ID, game.ID, event.ID, form.ResolvedReason())
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	if championships.WantsJSON(r) {
		return web.JSON(map[string]any{
			"id":                 res.Event.ID,
			"event_id":           res.Event.ID,
			"game_id":            res.Game.ID,
			"home_regular_score": res.Game.HomeRegularScore,
			"away_regular_score": res.Game.AwayRegularScore,
			"duplicate":          res.Duplicate,
		})
	}

	return web.Back().With("success", rules.ChampionshipEventRemovedMessage)
}

func Finish(r *web.Request) *web.Response {
	champ, err := championships.FindChampionship(r)
	if err != nil {
		return championships.FailOrNotFound(err)
	}
	game, err := championships.FindGame(r, champ.ID)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	form, err := r.Validate[FinishGameRequest]()
	if err != nil {
		return web.Fail(err)
	}

	res, err := championshipsvc.New().FinishGameWithResult(r, champ.ID, game.ID, form.ResolvedFinishedAt())
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	if championships.WantsJSON(r) {
		return web.JSON(map[string]any{
			"id":                 res.Game.ID,
			"game_id":            res.Game.ID,
			"status":             string(res.Game.Status),
			"winner_team_id":     res.Game.WinnerTeamID,
			"home_regular_score": res.Game.HomeRegularScore,
			"away_regular_score": res.Game.AwayRegularScore,
			"duplicate":          res.Duplicate,
		})
	}

	return web.Back().With("success", rules.ChampionshipGameFinishedMessage)
}

func Reopen(r *web.Request) *web.Response {
	champ, err := championships.FindChampionship(r)
	if err != nil {
		return championships.FailOrNotFound(err)
	}
	game, err := championships.FindGame(r, champ.ID)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	form, err := r.Validate[ReopenGameRequest]()
	if err != nil {
		return web.Fail(err)
	}

	if _, err := championshipsvc.New().ReopenGame(r, champ.ID, game.ID, championshipsvc.ReopenGameInput{
		Reason:       form.ResolvedReason(),
		ResetBracket: form.ResolvedResetBracket(),
	}); err != nil {
		return championships.FailOrNotFound(err)
	}

	return web.Back().With("success", rules.ChampionshipGameReopenedMessage)
}

func cleanOptionalUUID(raw *string) *string {
	if raw == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}
