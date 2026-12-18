package championshipstages

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	champdomain "app/championships"
	"app/handlers/championships"
	"app/rules"
	championshipsvc "app/services/championships"
)

type DrawGroupsRequest struct {
	Refazer        validation.Sometimes[any] `json:"refazer"`
	Redraw         validation.Sometimes[any] `json:"redraw"`
	ForceRedraw    validation.Sometimes[any] `json:"force_redraw"`
	Motivo         *string                   `json:"motivo"`
	Reason         *string                   `json:"reason"`
	Groups         map[string][]int64        `json:"groups"`
	ExplicitGroups map[string][]int64        `json:"explicit_groups"`
}

func (f *DrawGroupsRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Refazer, rules.Required(), rules.StrictBoolean()).Label("refazer"),
		rule.Field(&f.Redraw, rules.Required(), rules.StrictBoolean()).Label("redraw"),
		rule.Field(&f.ForceRedraw, rules.Required(), rules.StrictBoolean()).Label("force_redraw"),
		rule.Field(&f.Motivo, rules.Max(500)).Label("motivo"),
		rule.Field(&f.Reason, rules.Max(500)).Label("motivo"),
	)
}

func (f *DrawGroupsRequest) RedrawBool() bool {
	if raw, ok := f.Refazer.Get(); ok {
		if b, valid := rules.ParseStrictBool(raw); valid {
			return b
		}
	}
	r1 := false
	if raw, ok := f.Redraw.Get(); ok {
		if b, valid := rules.ParseStrictBool(raw); valid {
			r1 = b
		}
	}
	r2 := false
	if raw, ok := f.ForceRedraw.Get(); ok {
		if b, valid := rules.ParseStrictBool(raw); valid {
			r2 = b
		}
	}
	return r1 || r2
}

func (f *DrawGroupsRequest) ResolvedReason() string {
	if f.Motivo != nil {
		return *f.Motivo
	}
	if f.Reason != nil {
		return *f.Reason
	}
	return ""
}

func (f *DrawGroupsRequest) ResolvedExplicitGroups() map[string][]int64 {
	if len(f.Groups) > 0 {
		return f.Groups
	}
	if len(f.ExplicitGroups) > 0 {
		return f.ExplicitGroups
	}
	return nil
}

type ResolveGroupTieRequest struct {
	GroupCode      *string `json:"group_code"`
	Group          *string `json:"group"`
	Grupo          *string `json:"grupo"`
	OrderedTeamIDs []int64 `json:"ordered_team_ids"`
	TeamIDs        []int64 `json:"team_ids"`
	OrdemTimes     []int64 `json:"ordem_times"`
	Motivo         *string `json:"motivo"`
	Reason         *string `json:"reason"`
}

func (f *ResolveGroupTieRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.GroupCode, rule.When(f.Group == nil && f.Grupo == nil, rules.Required()), rules.Max(8)).
			Label("grupo"),
		rule.Field(&f.Group, rules.Max(8)).Label("grupo"),
		rule.Field(&f.Grupo, rules.Max(8)).Label("grupo"),
		rule.Field(&f.OrderedTeamIDs,
			rule.When(len(f.TeamIDs) == 0 && len(f.OrdemTimes) == 0, rules.Required()),
			rules.MinItems(2),
			rule.Each(rules.Required(), rules.Distinct()),
		).Label("ordem das equipes"),
		rule.Field(&f.TeamIDs, rules.MinItems(2), rule.Each(rules.Required(), rules.Distinct())).
			Label("ordem das equipes"),
		rule.Field(&f.OrdemTimes, rules.MinItems(2), rule.Each(rules.Required(), rules.Distinct())).
			Label("ordem das equipes"),
		rule.Field(&f.Motivo, rule.When(f.Reason == nil, rules.Required()), rules.Max(500)).
			Label("motivo"),
		rule.Field(&f.Reason, rules.Max(500)).Label("motivo"),
	)
}

func (f *ResolveGroupTieRequest) ResolvedGroup() string {
	if f.GroupCode != nil {
		return *f.GroupCode
	}
	if f.Group != nil {
		return *f.Group
	}
	if f.Grupo != nil {
		return *f.Grupo
	}
	return ""
}

func (f *ResolveGroupTieRequest) ResolvedTeamIDs() []int64 {
	if len(f.OrderedTeamIDs) > 0 {
		return f.OrderedTeamIDs
	}
	if len(f.TeamIDs) > 0 {
		return f.TeamIDs
	}
	return f.OrdemTimes
}

func (f *ResolveGroupTieRequest) ResolvedReason() string {
	if f.Motivo != nil {
		return *f.Motivo
	}
	if f.Reason != nil {
		return *f.Reason
	}
	return ""
}

func Draw(r *web.Request) *web.Response {
	champ, err := championships.FindChampionship(r)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	form, err := r.Validate[DrawGroupsRequest]()
	if err != nil {
		return web.Fail(err)
	}

	redraw := form.RedrawBool()
	if champ.Status != champdomain.ChampionshipStatusDraft && !redraw {
		return web.Fail(champdomain.NewError(
			champdomain.KindDomainRule,
			"Os grupos já foram sorteados. Confirme a opção de refazer sorteio e informe o motivo.",
		))
	}

	if _, err := championshipsvc.New().DrawGroups(r, champ.ID, championshipsvc.DrawGroupsInput{
		Redraw:         redraw,
		Reason:         form.ResolvedReason(),
		ExplicitGroups: form.ResolvedExplicitGroups(),
	}); err != nil {
		return championships.FailOrNotFound(err)
	}

	return web.Back().With("success", rules.ChampionshipGroupsDrawnMessage)
}

func ResolveTie(r *web.Request) *web.Response {
	champ, err := championships.FindChampionship(r)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	form, err := r.Validate[ResolveGroupTieRequest]()
	if err != nil {
		return web.Fail(err)
	}

	if _, err := championshipsvc.New().ResolveTie(r, champ.ID, championshipsvc.ResolveTieInput{
		Group:          form.ResolvedGroup(),
		OrderedTeamIDs: form.ResolvedTeamIDs(),
		Reason:         form.ResolvedReason(),
	}); err != nil {
		return championships.FailOrNotFound(err)
	}

	return web.Back().With("success", rules.ChampionshipTieResolvedMessage)
}

func GenerateBracket(r *web.Request) *web.Response {
	champ, err := championships.FindChampionship(r)
	if err != nil {
		return championships.FailOrNotFound(err)
	}

	if _, err := championshipsvc.New().GenerateBracket(r, champ.ID); err != nil {
		return championships.FailOrNotFound(err)
	}

	return web.Back().With("success", rules.ChampionshipBracketGeneratedMessage)
}
