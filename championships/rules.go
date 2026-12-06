package championships

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Rules mirrors App\Championships\Data\ChampionshipRules with identical JSON keys and order.
type Rules struct {
	GroupsCount                  int                   `json:"groups_count"`
	QualifiersPerGroup           int                   `json:"qualifiers_per_group"`
	ExtraBestQualifiers          int                   `json:"extra_best_qualifiers"`
	DoubleRoundRobin             bool                  `json:"double_round_robin"`
	PointsWin                    int                   `json:"points_win"`
	PointsDraw                   int                   `json:"points_draw"`
	PointsLoss                   int                   `json:"points_loss"`
	AllowGroupOvertimeOrShootout bool                  `json:"allow_group_overtime_or_shootout"`
	PointsOvertimeWin            int                   `json:"points_overtime_win"`
	PointsOvertimeLoss           int                   `json:"points_overtime_loss"`
	TieBreakOrder                []TieBreakCriterion   `json:"tie_break_order"`
	PeriodMinutes                int                   `json:"period_minutes"`
	PeriodsCount                 int                   `json:"periods_count"`
	RestSeconds                  int                   `json:"rest_seconds"`
	CountdownSeconds             int                   `json:"countdown_seconds"`
	OvertimeMinutes              int                   `json:"overtime_minutes"`
	KnockoutTieResolution        KnockoutTieResolution `json:"knockout_tie_resolution"`
	HasThirdPlaceMatch           bool                  `json:"has_third_place_match"`
	MaxAssistsPerGoal            int                   `json:"max_assists_per_goal"`
}

// DefaultTieBreakOrder returns the canonical group tie-breaking sequence.
func DefaultTieBreakOrder() []TieBreakCriterion {
	return []TieBreakCriterion{
		TieBreakPoints,
		TieBreakHeadToHead,
		TieBreakGoalDifference,
		TieBreakGoalsFor,
		TieBreakWins,
		TieBreakFewestGoalsAgainst,
		TieBreakManualDraw,
	}
}

// DefaultRules returns ChampionshipRules::defaults().
func DefaultRules() Rules {
	return Rules{
		GroupsCount:                  2,
		QualifiersPerGroup:           2,
		ExtraBestQualifiers:          0,
		DoubleRoundRobin:             false,
		PointsWin:                    3,
		PointsDraw:                   1,
		PointsLoss:                   0,
		AllowGroupOvertimeOrShootout: false,
		PointsOvertimeWin:            2,
		PointsOvertimeLoss:           1,
		TieBreakOrder:                DefaultTieBreakOrder(),
		PeriodMinutes:                10,
		PeriodsCount:                 2,
		RestSeconds:                  120,
		CountdownSeconds:             5,
		OvertimeMinutes:              5,
		KnockoutTieResolution:        KnockoutTieResolutionOvertimeThenShootout,
		HasThirdPlaceMatch:           true,
		MaxAssistsPerGoal:            2,
	}
}

// TotalQualifiers returns the total number of teams advancing to the knockout stage.
func (r Rules) TotalQualifiers() int {
	return (r.GroupsCount * r.QualifiersPerGroup) + r.ExtraBestQualifiers
}

// Validate mirrors TournamentEngine::validateRules with identical Portuguese error messages,
// followed by strict enum/tie-break/clock checks.
func (r Rules) Validate() error {
	if r.GroupsCount < 1 || r.GroupsCount > MaxGroups {
		return newError(KindInvalidRules, "O número de grupos deve estar entre 1 e 8.")
	}
	if r.QualifiersPerGroup < 1 || r.QualifiersPerGroup > 16 {
		return newError(KindInvalidRules, "O número de classificados por grupo deve ser pelo menos 1.")
	}
	if r.ExtraBestQualifiers < 0 {
		return newError(KindInvalidRules, "O número de melhores classificados extras não pode ser negativo.")
	}
	totalQualifiers := r.TotalQualifiers()
	if totalQualifiers < 2 || totalQualifiers > 16 {
		return newError(KindInvalidRules, "O total de equipes classificadas para o mata-mata deve estar entre 2 e 16.")
	}
	if r.MaxAssistsPerGoal < 0 || r.MaxAssistsPerGoal > 2 {
		return newError(KindInvalidRules, "O máximo de assistências por gol deve ser entre 0 e 2.")
	}
	if r.PeriodMinutes < 1 || r.PeriodsCount < 1 || r.OvertimeMinutes < 1 {
		return newError(KindInvalidRules, "As configurações de tempo e períodos devem ser maiores que zero.")
	}
	if !r.KnockoutTieResolution.IsValid() {
		return newError(KindInvalidRules, "Resolução de empate no mata-mata inválida.")
	}
	if err := validateTieBreakOrder(r.TieBreakOrder); err != nil {
		return err
	}
	if r.RestSeconds < 0 || r.CountdownSeconds < 0 {
		return newError(KindInvalidRules, "Os tempos de descanso e contagem regressiva não podem ser negativos.")
	}
	if r.PeriodMinutes > MaxPeriodMinutes {
		return newError(KindInvalidRules, "A duração do período deve estar entre 1 e 120 minutos.")
	}
	if r.PeriodsCount > MaxPeriodsCount {
		return newError(KindInvalidRules, "A quantidade de períodos deve estar entre 1 e 6.")
	}
	if r.OvertimeMinutes > MaxOvertimeMinutes {
		return newError(KindInvalidRules, "A duração da prorrogação deve estar entre 1 e 60 minutos.")
	}
	if r.RestSeconds > MaxRestSeconds {
		return newError(KindInvalidRules, "O tempo de descanso deve estar entre 0 e 3600 segundos.")
	}
	if r.CountdownSeconds > MaxCountdownSeconds {
		return newError(KindInvalidRules, "A contagem regressiva deve estar entre 0 e 120 segundos.")
	}
	return r.ValidateScoring()
}

// Upper bounds mirror UpdateChampionshipRulesRequest, preventing silent int overflow.
const (
	MaxPointsPerResult  = 10
	MaxPeriodMinutes    = 120
	MaxPeriodsCount     = 6
	MaxOvertimeMinutes  = 60
	MaxRestSeconds      = 3600
	MaxCountdownSeconds = 120
)

// ValidateScoring bounds the five point values to [0, 10] so standings sums never overflow int.
func (r Rules) ValidateScoring() error {
	fields := []struct {
		name  string
		value int
	}{
		{"points_win", r.PointsWin},
		{"points_draw", r.PointsDraw},
		{"points_loss", r.PointsLoss},
		{"points_overtime_win", r.PointsOvertimeWin},
		{"points_overtime_loss", r.PointsOvertimeLoss},
	}
	for _, f := range fields {
		if f.value < 0 || f.value > MaxPointsPerResult {
			return newError(KindInvalidRules, fmt.Sprintf("A pontuação por resultado (%s) deve estar entre 0 e %d.", f.name, MaxPointsPerResult))
		}
	}
	return nil
}

func validateTieBreakOrder(order []TieBreakCriterion) error {
	if len(order) == 0 {
		return newError(KindInvalidRules, "A ordem de desempate deve conter ao menos um critério.")
	}
	seen := make(map[TieBreakCriterion]struct{}, len(order))
	for _, criterion := range order {
		if !criterion.IsValid() {
			return newError(KindInvalidRules, fmt.Sprintf("Critério de desempate inválido: %q.", criterion))
		}
		if _, exists := seen[criterion]; exists {
			return newError(KindInvalidRules, fmt.Sprintf("Critério de desempate repetido: %q.", criterion))
		}
		seen[criterion] = struct{}{}
	}
	return nil
}

// MarshalJSON serializes Rules with the exact field set and key order of PHP ChampionshipRules::toArray().
func (r Rules) MarshalJSON() ([]byte, error) {
	type rulesAlias struct {
		GroupsCount                  int                   `json:"groups_count"`
		QualifiersPerGroup           int                   `json:"qualifiers_per_group"`
		ExtraBestQualifiers          int                   `json:"extra_best_qualifiers"`
		DoubleRoundRobin             bool                  `json:"double_round_robin"`
		PointsWin                    int                   `json:"points_win"`
		PointsDraw                   int                   `json:"points_draw"`
		PointsLoss                   int                   `json:"points_loss"`
		AllowGroupOvertimeOrShootout bool                  `json:"allow_group_overtime_or_shootout"`
		PointsOvertimeWin            int                   `json:"points_overtime_win"`
		PointsOvertimeLoss           int                   `json:"points_overtime_loss"`
		TieBreakOrder                []TieBreakCriterion   `json:"tie_break_order"`
		PeriodMinutes                int                   `json:"period_minutes"`
		PeriodsCount                 int                   `json:"periods_count"`
		RestSeconds                  int                   `json:"rest_seconds"`
		CountdownSeconds             int                   `json:"countdown_seconds"`
		OvertimeMinutes              int                   `json:"overtime_minutes"`
		KnockoutTieResolution        KnockoutTieResolution `json:"knockout_tie_resolution"`
		HasThirdPlaceMatch           bool                  `json:"has_third_place_match"`
		MaxAssistsPerGoal            int                   `json:"max_assists_per_goal"`
	}

	out := rulesAlias(r)
	if out.TieBreakOrder == nil {
		out.TieBreakOrder = []TieBreakCriterion{}
	} else {
		out.TieBreakOrder = slices.Clone(out.TieBreakOrder)
	}
	return json.Marshal(out)
}

// UnmarshalJSON decodes Rules accepting snake_case, camelCase, and legacy group_tie_mode.
func (r *Rules) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*r = DefaultRules()
		return nil
	}
	if trimmed[0] == '[' && bytes.Equal(bytes.TrimSpace(trimmed[1:len(trimmed)-1]), nil) {
		*r = DefaultRules()
		return nil
	}

	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()

	var raw any
	if err := dec.Decode(&raw); err != nil {
		return newError(KindInvalidRules, fmt.Sprintf("JSON de regras inválido: %v", err))
	}
	if raw == nil {
		*r = DefaultRules()
		return nil
	}

	m, ok := raw.(map[string]any)
	if !ok {
		return newError(KindInvalidRules, "As regras do campeonato devem ser um objeto JSON.")
	}

	parsed, err := RulesFromMap(m)
	if err != nil {
		return err
	}
	*r = parsed
	return nil
}

// RulesFromMap mirrors ChampionshipRules::fromArray, accepting snake_case, camelCase,
// and legacy group_tie_mode == "overtime_shootout", while rejecting non-numeric / non-boolean
// scalar coercions with a typed Error instead of PHP silent casting.
func RulesFromMap(data map[string]any) (Rules, error) {
	defaults := DefaultRules()
	if data == nil {
		return defaults, nil
	}

	tieBreakOrder, err := parseTieBreakOrderField(data)
	if err != nil {
		return Rules{}, err
	}

	knockoutRes, err := parseKnockoutResolutionField(data)
	if err != nil {
		return Rules{}, err
	}

	allowGroupOT, err := parseAllowGroupOTField(data)
	if err != nil {
		return Rules{}, err
	}

	groupsCount, err := parseIntField(data, "groups_count", "groupsCount", defaults.GroupsCount)
	if err != nil {
		return Rules{}, err
	}
	qualifiersPerGroup, err := parseIntField(data, "qualifiers_per_group", "qualifiersPerGroup", defaults.QualifiersPerGroup)
	if err != nil {
		return Rules{}, err
	}
	extraBestQualifiers, err := parseIntField(data, "extra_best_qualifiers", "extraBestQualifiers", defaults.ExtraBestQualifiers)
	if err != nil {
		return Rules{}, err
	}
	doubleRoundRobin, err := parseBoolField(data, "double_round_robin", "doubleRoundRobin", defaults.DoubleRoundRobin)
	if err != nil {
		return Rules{}, err
	}
	pointsWin, err := parseIntField(data, "points_win", "pointsWin", defaults.PointsWin)
	if err != nil {
		return Rules{}, err
	}
	pointsDraw, err := parseIntField(data, "points_draw", "pointsDraw", defaults.PointsDraw)
	if err != nil {
		return Rules{}, err
	}
	pointsLoss, err := parseIntField(data, "points_loss", "pointsLoss", defaults.PointsLoss)
	if err != nil {
		return Rules{}, err
	}
	pointsOTWin, err := parseIntField(data, "points_overtime_win", "pointsOvertimeWin", defaults.PointsOvertimeWin)
	if err != nil {
		return Rules{}, err
	}
	pointsOTLoss, err := parseIntField(data, "points_overtime_loss", "pointsOvertimeLoss", defaults.PointsOvertimeLoss)
	if err != nil {
		return Rules{}, err
	}
	periodMinutes, err := parseIntField(data, "period_minutes", "periodMinutes", defaults.PeriodMinutes)
	if err != nil {
		return Rules{}, err
	}
	periodsCount, err := parseIntField(data, "periods_count", "periodsCount", defaults.PeriodsCount)
	if err != nil {
		return Rules{}, err
	}
	restSeconds, err := parseIntField(data, "rest_seconds", "restSeconds", defaults.RestSeconds)
	if err != nil {
		return Rules{}, err
	}
	countdownSeconds, err := parseIntField(data, "countdown_seconds", "countdownSeconds", defaults.CountdownSeconds)
	if err != nil {
		return Rules{}, err
	}
	overtimeMinutes, err := parseIntField(data, "overtime_minutes", "overtimeMinutes", defaults.OvertimeMinutes)
	if err != nil {
		return Rules{}, err
	}
	hasThirdPlace, err := parseBoolField(data, "has_third_place_match", "hasThirdPlaceMatch", defaults.HasThirdPlaceMatch)
	if err != nil {
		return Rules{}, err
	}
	maxAssists, err := parseIntField(data, "max_assists_per_goal", "maxAssistsPerGoal", defaults.MaxAssistsPerGoal)
	if err != nil {
		return Rules{}, err
	}

	return Rules{
		GroupsCount:                  groupsCount,
		QualifiersPerGroup:           qualifiersPerGroup,
		ExtraBestQualifiers:          extraBestQualifiers,
		DoubleRoundRobin:             doubleRoundRobin,
		PointsWin:                    pointsWin,
		PointsDraw:                   pointsDraw,
		PointsLoss:                   pointsLoss,
		AllowGroupOvertimeOrShootout: allowGroupOT,
		PointsOvertimeWin:            pointsOTWin,
		PointsOvertimeLoss:           pointsOTLoss,
		TieBreakOrder:                tieBreakOrder,
		PeriodMinutes:                periodMinutes,
		PeriodsCount:                 periodsCount,
		RestSeconds:                  restSeconds,
		CountdownSeconds:             countdownSeconds,
		OvertimeMinutes:              overtimeMinutes,
		KnockoutTieResolution:        knockoutRes,
		HasThirdPlaceMatch:           hasThirdPlace,
		MaxAssistsPerGoal:            maxAssists,
	}, nil
}

func firstNonNil(data map[string]any, snake, camel string) (any, bool) {
	if v, ok := data[snake]; ok && v != nil {
		return v, true
	}
	if v, ok := data[camel]; ok && v != nil {
		return v, true
	}
	return nil, false
}

func parseTieBreakOrderField(data map[string]any) ([]TieBreakCriterion, error) {
	raw, ok := firstNonNil(data, "tie_break_order", "tieBreakOrder")
	if !ok {
		return DefaultTieBreakOrder(), nil
	}

	var items []TieBreakCriterion
	switch v := raw.(type) {
	case []TieBreakCriterion:
		if len(v) == 0 {
			return DefaultTieBreakOrder(), nil
		}
		items = slices.Clone(v)
	case []string:
		if len(v) == 0 {
			return DefaultTieBreakOrder(), nil
		}
		items = make([]TieBreakCriterion, len(v))
		for i, s := range v {
			items[i] = TieBreakCriterion(s)
		}
	case []any:
		if len(v) == 0 {
			return DefaultTieBreakOrder(), nil
		}
		items = make([]TieBreakCriterion, 0, len(v))
		for _, elem := range v {
			switch typed := elem.(type) {
			case TieBreakCriterion:
				items = append(items, typed)
			case string:
				items = append(items, TieBreakCriterion(typed))
			default:
				return nil, newError(KindInvalidRules, "Critério de desempate deve ser textual.")
			}
		}
	default:
		return nil, newError(KindInvalidRules, "A ordem de desempate deve ser uma lista.")
	}

	if err := validateTieBreakOrder(items); err != nil {
		return nil, err
	}
	return items, nil
}

func parseKnockoutResolutionField(data map[string]any) (KnockoutTieResolution, error) {
	raw, ok := firstNonNil(data, "knockout_tie_resolution", "knockoutTieResolution")
	if !ok {
		return KnockoutTieResolutionOvertimeThenShootout, nil
	}

	var res KnockoutTieResolution
	switch v := raw.(type) {
	case KnockoutTieResolution:
		res = v
	case string:
		res = KnockoutTieResolution(v)
	default:
		return "", newError(KindInvalidRules, "Resolução de empate no mata-mata deve ser textual.")
	}
	if !res.IsValid() {
		return "", newError(KindInvalidRules, fmt.Sprintf("Resolução de empate no mata-mata inválida: %q.", res))
	}
	return res, nil
}

func parseAllowGroupOTField(data map[string]any) (bool, error) {
	if raw, ok := firstNonNil(data, "allow_group_overtime_or_shootout", "allowGroupOvertimeOrShootout"); ok {
		b, err := coerceBool(raw)
		if err != nil {
			return false, newError(KindInvalidRules, fmt.Sprintf("Campo allow_group_overtime_or_shootout inválido: %v", err))
		}
		return b, nil
	}
	if modeRaw, ok := data["group_tie_mode"]; ok && modeRaw != nil {
		modeStr, ok := modeRaw.(string)
		if !ok {
			return false, newError(KindInvalidRules, "Campo group_tie_mode inválido.")
		}
		return modeStr == "overtime_shootout", nil
	}
	return false, nil
}

func parseIntField(data map[string]any, snake, camel string, fallback int) (int, error) {
	raw, ok := firstNonNil(data, snake, camel)
	if !ok {
		return fallback, nil
	}
	val, err := coerceInt(raw)
	if err != nil {
		return 0, newError(KindInvalidRules, fmt.Sprintf("Campo %s inválido: %v", snake, err))
	}
	return val, nil
}

func parseBoolField(data map[string]any, snake, camel string, fallback bool) (bool, error) {
	raw, ok := firstNonNil(data, snake, camel)
	if !ok {
		return fallback, nil
	}
	val, err := coerceBool(raw)
	if err != nil {
		return false, newError(KindInvalidRules, fmt.Sprintf("Campo %s inválido: %v", snake, err))
	}
	return val, nil
}

func coerceInt(raw any) (int, error) {
	switch v := raw.(type) {
	case int:
		return v, nil
	case int8:
		return int(v), nil
	case int16:
		return int(v), nil
	case int32:
		return int(v), nil
	case int64:
		if v > int64(math.MaxInt) || v < int64(math.MinInt) {
			return 0, fmt.Errorf("valor inteiro fora do intervalo")
		}
		return int(v), nil
	case uint:
		if v > uint(math.MaxInt) {
			return 0, fmt.Errorf("valor inteiro fora do intervalo")
		}
		return int(v), nil
	case uint64:
		if v > uint64(math.MaxInt) {
			return 0, fmt.Errorf("valor inteiro fora do intervalo")
		}
		return int(v), nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v || v >= float64(math.MaxInt) || v < float64(math.MinInt) {
			return 0, fmt.Errorf("valor inteiro inválido")
		}
		return int(v), nil
	case float32:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f || f >= float64(math.MaxInt) || f < float64(math.MinInt) {
			return 0, fmt.Errorf("valor inteiro inválido")
		}
		return int(f), nil
	case bool:
		if v {
			return 1, nil
		}
		return 0, nil
	case json.Number:
		return parseNumericString(v.String())
	case string:
		return parseNumericString(v)
	default:
		return 0, fmt.Errorf("esperado número inteiro, recebido %T", raw)
	}
}

func parseNumericString(s string) (int, error) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return 0, fmt.Errorf("valor numérico vazio")
	}
	iv, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("valor inteiro inválido %q", s)
	}
	if iv > int64(math.MaxInt) || iv < int64(math.MinInt) {
		return 0, fmt.Errorf("valor inteiro fora do intervalo")
	}
	return int(iv), nil
}

func coerceBool(raw any) (bool, error) {
	switch v := raw.(type) {
	case bool:
		return v, nil
	case int:
		return strictBoolInt64(int64(v))
	case int8:
		return strictBoolInt64(int64(v))
	case int16:
		return strictBoolInt64(int64(v))
	case int32:
		return strictBoolInt64(int64(v))
	case int64:
		return strictBoolInt64(v)
	case uint:
		if v == 0 {
			return false, nil
		}
		if v == 1 {
			return true, nil
		}
		return false, fmt.Errorf("valor booleano inválido %d", v)
	case uint8:
		return strictBoolInt64(int64(v))
	case uint16:
		return strictBoolInt64(int64(v))
	case uint32:
		return strictBoolInt64(int64(v))
	case uint64:
		if v == 0 {
			return false, nil
		}
		if v == 1 {
			return true, nil
		}
		return false, fmt.Errorf("valor booleano inválido %d", v)
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false, fmt.Errorf("número inválido")
		}
		if v == 0 {
			return false, nil
		}
		if v == 1 {
			return true, nil
		}
		return false, fmt.Errorf("valor booleano inválido %v", v)
	case float32:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return false, fmt.Errorf("número inválido")
		}
		if f == 0 {
			return false, nil
		}
		if f == 1 {
			return true, nil
		}
		return false, fmt.Errorf("valor booleano inválido %v", v)
	case json.Number:
		s := strings.TrimSpace(v.String())
		iv, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return false, fmt.Errorf("valor booleano inválido %q", v.String())
		}
		return strictBoolInt64(iv)
	case string:
		switch v {
		case "1":
			return true, nil
		case "0":
			return false, nil
		default:
			return false, fmt.Errorf("valor booleano inválido %q", v)
		}
	default:
		return false, fmt.Errorf("esperado booleano, recebido %T", raw)
	}
}

func strictBoolInt64(v int64) (bool, error) {
	switch v {
	case 0:
		return false, nil
	case 1:
		return true, nil
	default:
		return false, fmt.Errorf("valor booleano inválido %d", v)
	}
}
