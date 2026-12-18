package championships

import (
	"go.laravel.com/date"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"

	champdomain "app/championships"
	"app/rules"
)

// RulesFields holds optional championship rule parameters validated strictly on HTTP input.
type RulesFields struct {
	GroupsCount                  validation.Sometimes[int]      `json:"groups_count"`
	QualifiersPerGroup           validation.Sometimes[int]      `json:"qualifiers_per_group"`
	ExtraBestQualifiers          validation.Sometimes[int]      `json:"extra_best_qualifiers"`
	DoubleRoundRobin             validation.Sometimes[any]      `json:"double_round_robin"`
	PointsWin                    validation.Sometimes[int]      `json:"points_win"`
	PointsDraw                   validation.Sometimes[int]      `json:"points_draw"`
	PointsLoss                   validation.Sometimes[int]      `json:"points_loss"`
	AllowGroupOvertimeOrShootout validation.Sometimes[any]      `json:"allow_group_overtime_or_shootout"`
	GroupTieMode                 validation.Sometimes[string]   `json:"group_tie_mode"`
	PointsOvertimeWin            validation.Sometimes[int]      `json:"points_overtime_win"`
	PointsOvertimeLoss           validation.Sometimes[int]      `json:"points_overtime_loss"`
	TieBreakOrder                validation.Sometimes[[]string] `json:"tie_break_order"`
	PeriodMinutes                validation.Sometimes[int]      `json:"period_minutes"`
	PeriodsCount                 validation.Sometimes[int]      `json:"periods_count"`
	RestSeconds                  validation.Sometimes[int]      `json:"rest_seconds"`
	CountdownSeconds             validation.Sometimes[int]      `json:"countdown_seconds"`
	OvertimeMinutes              validation.Sometimes[int]      `json:"overtime_minutes"`
	KnockoutTieResolution        validation.Sometimes[string]   `json:"knockout_tie_resolution"`
	HasThirdPlaceMatch           validation.Sometimes[any]      `json:"has_third_place_match"`
	MaxAssistsPerGoal            validation.Sometimes[int]      `json:"max_assists_per_goal"`
}

func (f *RulesFields) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.GroupsCount, rules.Required(), rules.BetweenInt(1, 8)).
			Label("quantidade de grupos").
			Invalid("Informe um número inteiro válido para a quantidade de grupos."),
		rule.Field(&f.QualifiersPerGroup, rules.Required(), rules.BetweenInt(1, 8)).
			Label("classificados por grupo").
			Invalid("Informe um número inteiro válido para os classificados por grupo."),
		rule.Field(&f.ExtraBestQualifiers, rules.Required(), rules.BetweenInt(0, 8)).
			Label("melhores classificados extras").
			Invalid("Informe um número inteiro válido para os classificados extras."),
		rule.Field(&f.DoubleRoundRobin, rules.Required(), rules.StrictBoolean()).
			Label("turno e returno"),
		rule.Field(&f.PointsWin, rules.Required(), rules.BetweenInt(0, 10)).
			Label("pontos por vitória").
			Invalid("Informe um número inteiro válido para os pontos por vitória."),
		rule.Field(&f.PointsDraw, rules.Required(), rules.BetweenInt(0, 10)).
			Label("pontos por empate").
			Invalid("Informe um número inteiro válido para os pontos por empate."),
		rule.Field(&f.PointsLoss, rules.Required(), rules.BetweenInt(0, 10)).
			Label("pontos por derrota").
			Invalid("Informe um número inteiro válido para os pontos por derrota."),
		rule.Field(&f.AllowGroupOvertimeOrShootout, rules.Required(), rules.StrictBoolean()).
			Label("desempate na fase de grupos"),
		rule.Field(&f.GroupTieMode, rules.Required(), rules.In("allow_draw", "overtime_shootout")).
			Label("modo de empate nos grupos"),
		rule.Field(&f.PointsOvertimeWin, rules.Required(), rules.BetweenInt(0, 10)).
			Label("pontos por vitória na prorrogação").
			Invalid("Informe um número inteiro válido para os pontos por vitória na prorrogação."),
		rule.Field(&f.PointsOvertimeLoss, rules.Required(), rules.BetweenInt(0, 10)).
			Label("pontos por derrota na prorrogação").
			Invalid("Informe um número inteiro válido para os pontos por derrota na prorrogação."),
		rule.Field(&f.TieBreakOrder, rules.Required(), rules.MinItems(1),
			rule.Each(
				rules.Required(),
				rules.Distinct(),
				rules.In(
					string(champdomain.TieBreakPoints),
					string(champdomain.TieBreakHeadToHead),
					string(champdomain.TieBreakGoalDifference),
					string(champdomain.TieBreakGoalsFor),
					string(champdomain.TieBreakWins),
					string(champdomain.TieBreakFewestGoalsAgainst),
					string(champdomain.TieBreakManualDraw),
				),
			).Label("critério de desempate"),
		).Label("ordem de desempate"),
		rule.Field(&f.PeriodMinutes, rules.Required(), rules.BetweenInt(1, 120)).
			Label("minutos por período").
			Invalid("Informe um número inteiro válido para os minutos por período."),
		rule.Field(&f.PeriodsCount, rules.Required(), rules.BetweenInt(1, 6)).
			Label("número de períodos").
			Invalid("Informe um número inteiro válido para o número de períodos."),
		rule.Field(&f.RestSeconds, rules.Required(), rules.BetweenInt(0, 3600)).
			Label("intervalo em segundos").
			Invalid("Informe um número inteiro válido para o intervalo."),
		rule.Field(&f.CountdownSeconds, rules.Required(), rules.BetweenInt(0, 120)).
			Label("contagem regressiva").
			Invalid("Informe um número inteiro válido para a contagem regressiva."),
		rule.Field(&f.OvertimeMinutes, rules.Required(), rules.BetweenInt(1, 60)).
			Label("minutos da prorrogação").
			Invalid("Informe um número inteiro válido para a prorrogação."),
		rule.Field(&f.KnockoutTieResolution, rules.Required(), rules.In(
			string(champdomain.KnockoutTieResolutionOvertimeThenShootout),
			string(champdomain.KnockoutTieResolutionShootoutOnly),
		)).Label("desempate no mata-mata"),
		rule.Field(&f.HasThirdPlaceMatch, rules.Required(), rules.StrictBoolean()).
			Label("disputa de 3º lugar"),
		rule.Field(&f.MaxAssistsPerGoal, rules.Required(), rules.BetweenInt(0, 2)).
			Label("máximo de assistências por gol").
			Invalid("Informe um número inteiro válido para o máximo de assistências."),
	)
}

// ApplyTo merges only the fields sent in the validated struct onto base.
func (f *RulesFields) ApplyTo(base champdomain.Rules) champdomain.Rules {
	out := base
	if v, ok := f.GroupsCount.Get(); ok {
		out.GroupsCount = v
	}
	if v, ok := f.QualifiersPerGroup.Get(); ok {
		out.QualifiersPerGroup = v
	}
	if v, ok := f.ExtraBestQualifiers.Get(); ok {
		out.ExtraBestQualifiers = v
	}
	if raw, ok := f.DoubleRoundRobin.Get(); ok {
		if b, valid := rules.ParseStrictBool(raw); valid {
			out.DoubleRoundRobin = b
		}
	}
	if v, ok := f.PointsWin.Get(); ok {
		out.PointsWin = v
	}
	if v, ok := f.PointsDraw.Get(); ok {
		out.PointsDraw = v
	}
	if v, ok := f.PointsLoss.Get(); ok {
		out.PointsLoss = v
	}
	if raw, ok := f.AllowGroupOvertimeOrShootout.Get(); ok {
		if b, valid := rules.ParseStrictBool(raw); valid {
			out.AllowGroupOvertimeOrShootout = b
		}
	} else if mode, ok := f.GroupTieMode.Get(); ok {
		out.AllowGroupOvertimeOrShootout = mode == "overtime_shootout"
	}
	if v, ok := f.PointsOvertimeWin.Get(); ok {
		out.PointsOvertimeWin = v
	}
	if v, ok := f.PointsOvertimeLoss.Get(); ok {
		out.PointsOvertimeLoss = v
	}
	if list, ok := f.TieBreakOrder.Get(); ok {
		criteria := make([]champdomain.TieBreakCriterion, len(list))
		for i, item := range list {
			criteria[i] = champdomain.TieBreakCriterion(item)
		}
		out.TieBreakOrder = criteria
	}
	if v, ok := f.PeriodMinutes.Get(); ok {
		out.PeriodMinutes = v
	}
	if v, ok := f.PeriodsCount.Get(); ok {
		out.PeriodsCount = v
	}
	if v, ok := f.RestSeconds.Get(); ok {
		out.RestSeconds = v
	}
	if v, ok := f.CountdownSeconds.Get(); ok {
		out.CountdownSeconds = v
	}
	if v, ok := f.OvertimeMinutes.Get(); ok {
		out.OvertimeMinutes = v
	}
	if v, ok := f.KnockoutTieResolution.Get(); ok {
		out.KnockoutTieResolution = champdomain.KnockoutTieResolution(v)
	}
	if raw, ok := f.HasThirdPlaceMatch.Get(); ok {
		if b, valid := rules.ParseStrictBool(raw); valid {
			out.HasThirdPlaceMatch = b
		}
	}
	if v, ok := f.MaxAssistsPerGoal.Get(); ok {
		out.MaxAssistsPerGoal = v
	}
	return out
}

type StoreChampionshipRequest struct {
	Name     string     `json:"name"`
	City     string     `json:"city"`
	Venue    *string    `json:"venue"`
	StartsOn *date.Date `json:"starts_on"`
	EndsOn   *date.Date `json:"ends_on"`
	RulesFields
	NestedRules validation.Sometimes[RulesFields] `json:"rules"`
}

func (f *StoreChampionshipRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rules.Required(), rules.Max(120)).Label("nome"),
		rule.Field(&f.City, rules.Required(), rules.Max(100)).Label("cidade"),
		rule.Field(&f.Venue, rules.Max(140)).Label("local"),
		rule.Field(&f.StartsOn).
			Label("data de início").
			Invalid("O campo data de início deve ser uma data válida."),
		rule.Field(&f.EndsOn, rule.When(f.StartsOn != nil, rules.AfterOrEqual(&f.StartsOn))).
			Label("data de término").
			Invalid("O campo data de término deve ser uma data válida."),
	)
}

func (f *StoreChampionshipRequest) ChampionshipRules() champdomain.Rules {
	merged := f.RulesFields.ApplyTo(champdomain.DefaultRules())
	if nested, ok := f.NestedRules.Get(); ok {
		merged = nested.ApplyTo(merged)
	}
	return merged
}

type UpdateDetailsRequest struct {
	Name     string     `json:"name"`
	City     string     `json:"city"`
	Venue    *string    `json:"venue"`
	StartsOn *date.Date `json:"starts_on"`
	EndsOn   *date.Date `json:"ends_on"`
}

func (f *UpdateDetailsRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rules.Required(), rules.Max(120)).Label("nome"),
		rule.Field(&f.City, rules.Required(), rules.Max(100)).Label("cidade"),
		rule.Field(&f.Venue, rules.Max(140)).Label("local"),
		rule.Field(&f.StartsOn).
			Label("data de início").
			Invalid("O campo data de início deve ser uma data válida."),
		rule.Field(&f.EndsOn, rule.When(f.StartsOn != nil, rules.AfterOrEqual(&f.StartsOn))).
			Label("data de término").
			Invalid("O campo data de término deve ser uma data válida."),
	)
}

type UpdateRulesRequest struct {
	RulesFields
	NestedRules validation.Sometimes[RulesFields] `json:"rules"`
}

func (f *UpdateRulesRequest) MergeOnto(current champdomain.Rules) champdomain.Rules {
	merged := f.RulesFields.ApplyTo(current)
	if nested, ok := f.NestedRules.Get(); ok {
		merged = nested.ApplyTo(merged)
	}
	return merged
}
