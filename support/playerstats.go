package support

import (
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"go.laravel.com/validation"

	"app/models"
)

const dateTimeFormatLayout = "2006-01-02 15:04:05"

var monthNamesPT = [13]string{
	"",
	"janeiro",
	"fevereiro",
	"março",
	"abril",
	"maio",
	"junho",
	"julho",
	"agosto",
	"setembro",
	"outubro",
	"novembro",
	"dezembro",
}

// PeriodFilter mirrors the PHP StatsController period payload.
type PeriodFilter struct {
	Key     string  `json:"key"`
	Year    *int    `json:"year"`
	Month   *string `json:"month"`
	From    *string `json:"from"`
	To      *string `json:"to"`
	Label   string  `json:"label"`
	UTCFrom *string `json:"utc_from"`
	UTCTo   *string `json:"utc_to"`

	startUTC *time.Time
	endUTC   *time.Time
}

// PlayerCardStats mirrors PlayerStatsCalculator::playerCardStats.
type PlayerCardStats struct {
	Goals         int      `json:"goals"`
	Assists       int      `json:"assists"`
	Points        int      `json:"points"`
	Games         int      `json:"games"`
	PointsPerGame *float64 `json:"points_per_game"`
	Frequency     float64  `json:"frequency"`
	LastMatchAt   *string  `json:"last_match_at"`
}

// PlayerMatchRow mirrors StatsController::playerMatchRow.
type PlayerMatchRow struct {
	ID        int64   `json:"id"`
	Date      *string `json:"date"`
	HomeName  string  `json:"home_name"`
	AwayName  string  `json:"away_name"`
	HomeScore int     `json:"home_score"`
	AwayScore int     `json:"away_score"`
	Side      string  `json:"side"`
	Goals     int     `json:"goals"`
	Assists   int     `json:"assists"`
	URL       string  `json:"url"`
}

// PlayerTrendPoint mirrors StatsController::playerTrend entries.
type PlayerTrendPoint struct {
	Month  string `json:"month"`
	Label  string `json:"label"`
	Points int    `json:"points"`
}

// LoadDisplayLocation loads tz, falling back to America/Sao_Paulo then UTC.
func LoadDisplayLocation(tz string) *time.Location {
	if trimmed := strings.TrimSpace(tz); trimmed != "" {
		if loc, err := time.LoadLocation(trimmed); err == nil {
			return loc
		}
	}
	if loc, err := time.LoadLocation("America/Sao_Paulo"); err == nil {
		return loc
	}
	return time.UTC
}

// AllPeriod returns the default unbounded period filter.
func AllPeriod() PeriodFilter {
	return PeriodFilter{
		Key:   "all",
		Label: "Tudo",
	}
}

// ParsePeriod parses and validates period query parameters in display timezone tz.
func ParsePeriod(query url.Values, tz string) (PeriodFilter, *validation.Errors) {
	loc := LoadDisplayLocation(tz)
	var errs validation.Errors

	key := strings.TrimSpace(query.Get("period"))
	if key == "" {
		key = "all"
	}
	switch key {
	case "all", "year", "month", "custom":
	default:
		errs.Add("period", "Período inválido.")
		return AllPeriod(), &errs
	}

	var yearVal *int
	if rawYear := strings.TrimSpace(query.Get("year")); rawYear != "" {
		parsed, err := strconv.Atoi(rawYear)
		if err != nil || parsed < 2000 || parsed > 2100 {
			errs.Add("year", "Informe um ano entre 2000 e 2100.")
			return AllPeriod(), &errs
		}
		yearVal = &parsed
	}

	var monthVal *string
	var parsedMonth time.Time
	if rawMonth := strings.TrimSpace(query.Get("month")); rawMonth != "" {
		parsed, err := time.ParseInLocation("2006-01", rawMonth, loc)
		if err != nil {
			errs.Add("month", "Informe o mês no formato AAAA-MM.")
			return AllPeriod(), &errs
		}
		monthVal = &rawMonth
		parsedMonth = parsed
	}

	var fromVal, toVal *string
	var parsedFrom, parsedTo time.Time
	if rawFrom := strings.TrimSpace(query.Get("from")); rawFrom != "" {
		parsed, err := time.ParseInLocation("2006-01-02", rawFrom, loc)
		if err != nil {
			errs.Add("from", "Informe a data inicial no formato AAAA-MM-DD.")
			return AllPeriod(), &errs
		}
		fromVal = &rawFrom
		parsedFrom = parsed
	}
	if rawTo := strings.TrimSpace(query.Get("to")); rawTo != "" {
		parsed, err := time.ParseInLocation("2006-01-02", rawTo, loc)
		if err != nil {
			errs.Add("to", "Informe a data final no formato AAAA-MM-DD.")
			return AllPeriod(), &errs
		}
		toVal = &rawTo
		parsedTo = parsed
	}
	if fromVal != nil && toVal != nil && parsedTo.Before(parsedFrom) {
		errs.Add("to", "A data final deve ser igual ou posterior à data inicial.")
		return AllPeriod(), &errs
	}

	label := "Tudo"
	var startLocal, endLocal *time.Time

	switch key {
	case "year":
		if yearVal == nil {
			errs.Add("year", "Informe a temporada.")
			return AllPeriod(), &errs
		}
		s := time.Date(*yearVal, time.January, 1, 0, 0, 0, 0, loc)
		e := time.Date(*yearVal, time.December, 31, 23, 59, 59, 999999999, loc)
		startLocal, endLocal = &s, &e
		label = fmt.Sprintf("Temporada %d", *yearVal)
	case "month":
		if monthVal == nil {
			errs.Add("month", "Informe o mês.")
			return AllPeriod(), &errs
		}
		s := time.Date(parsedMonth.Year(), parsedMonth.Month(), 1, 0, 0, 0, 0, loc)
		e := s.AddDate(0, 1, 0).Add(-time.Nanosecond)
		startLocal, endLocal = &s, &e
		label = MonthLabel(s)
	case "custom":
		if fromVal == nil || toVal == nil {
			if fromVal == nil {
				errs.Add("from", "Informe o início e o fim do intervalo.")
			}
			if toVal == nil {
				errs.Add("to", "Informe o início e o fim do intervalo.")
			}
			return AllPeriod(), &errs
		}
		s := time.Date(parsedFrom.Year(), parsedFrom.Month(), parsedFrom.Day(), 0, 0, 0, 0, loc)
		e := time.Date(parsedTo.Year(), parsedTo.Month(), parsedTo.Day(), 23, 59, 59, 999999999, loc)
		startLocal, endLocal = &s, &e
		label = fmt.Sprintf("%s a %s", s.Format("02/01/2006"), e.Format("02/01/2006"))
	}

	out := PeriodFilter{
		Key:   key,
		Year:  yearVal,
		Month: monthVal,
		From:  fromVal,
		To:    toVal,
		Label: label,
	}
	if startLocal != nil && endLocal != nil {
		sUTC := startLocal.UTC()
		eUTC := endLocal.UTC()
		fromStr := sUTC.Format(dateTimeFormatLayout)
		toStr := eUTC.Format(dateTimeFormatLayout)
		out.UTCFrom = &fromStr
		out.UTCTo = &toStr
		out.startUTC = &sUTC
		out.endUTC = &eUTC
	}

	return out, nil
}

// MonthLabel formats date as "<mês> de <ano>" in Portuguese.
func MonthLabel(t time.Time) string {
	return fmt.Sprintf("%s de %d", monthNamesPT[t.Month()], t.Year())
}

// BoundsUTC returns the inclusive UTC window [start, end] for p, or (nil, nil) for "all".
func (p PeriodFilter) BoundsUTC() (*time.Time, *time.Time) {
	return p.startUTC, p.endUTC
}

// ReferenceTimeFromParts resolves coalesce(finished_at, started_at, created_at).
func ReferenceTimeFromParts(finishedAt, startedAt *time.Time, createdAt time.Time) time.Time {
	if finishedAt != nil && !finishedAt.IsZero() {
		return *finishedAt
	}
	if startedAt != nil && !startedAt.IsZero() {
		return *startedAt
	}
	return createdAt
}

// MatchReferenceTime resolves coalesce(finished_at, started_at, created_at).
func MatchReferenceTime(m models.HockeyMatch) time.Time {
	return ReferenceTimeFromParts(m.FinishedAt, m.StartedAt, m.CreatedAt)
}

// PlayerTrendEntryInput represents one timestamped goal event for monthly trend bucketing.
type PlayerTrendEntryInput struct {
	ScorerID    *int64
	AssistID    *int64
	ReferenceAt time.Time
}

// FormatPlayerCardStats formats pre-aggregated SQL or in-memory counters into PlayerCardStats.
func FormatPlayerCardStats(
	totalMatches, games, scored, assisted int,
	lastMatch *time.Time,
	loc *time.Location,
) PlayerCardStats {
	if loc == nil {
		loc = time.UTC
	}

	points := scored + assisted
	var pointsPerGame *float64
	if games > 0 {
		avg := math.Round((float64(points)/float64(games))*100) / 100
		pointsPerGame = &avg
	}

	var frequency float64
	if totalMatches > 0 {
		frequency = math.Round((float64(games)/float64(totalMatches))*1000) / 10
	}

	var lastMatchAt *string
	if lastMatch != nil {
		formatted := lastMatch.In(loc).Format("02/01/2006 15:04")
		lastMatchAt = &formatted
	}

	return PlayerCardStats{
		Goals:         scored,
		Assists:       assisted,
		Points:        points,
		Games:         games,
		PointsPerGame: pointsPerGame,
		Frequency:     frequency,
		LastMatchAt:   lastMatchAt,
	}
}

// InPeriod reports whether timestamp t falls inside period p (inclusive).
func InPeriod(t time.Time, p PeriodFilter) bool {
	if p.startUTC == nil || p.endUTC == nil {
		return true
	}
	utc := t.UTC()
	return !utc.Before(*p.startUTC) && !utc.After(*p.endUTC)
}

// ComputePlayerCardStats aggregates goals, assists, points, games, average,
// frequency, and last match date for playerID within period p.
func ComputePlayerCardStats(
	playerID int64,
	matches []models.HockeyMatch,
	appearances []models.MatchPlayer,
	goals []models.Goal,
	p PeriodFilter,
	loc *time.Location,
) PlayerCardStats {
	if loc == nil {
		loc = time.UTC
	}

	periodMatches := make(map[int64]models.HockeyMatch, len(matches))
	for _, m := range matches {
		if InPeriod(MatchReferenceTime(m), p) {
			periodMatches[m.ID] = m
		}
	}

	totalMatches := len(periodMatches)

	var games int
	var lastMatch *time.Time
	for _, ap := range appearances {
		if !ap.Present || ap.PlayerID == nil || *ap.PlayerID != playerID {
			continue
		}
		m, ok := periodMatches[ap.MatchID]
		if !ok {
			continue
		}
		games++
		ref := MatchReferenceTime(m)
		if lastMatch == nil || ref.After(*lastMatch) {
			refCopy := ref
			lastMatch = &refCopy
		}
	}

	var scored, assisted int
	for _, g := range goals {
		if _, ok := periodMatches[g.MatchID]; !ok {
			continue
		}
		if g.ScorerID != nil && *g.ScorerID == playerID {
			scored++
		}
		if g.AssistID != nil && *g.AssistID == playerID {
			assisted++
		}
	}

	return FormatPlayerCardStats(totalMatches, games, scored, assisted, lastMatch, loc)
}

// BuildPlayerMatchRows builds ordered match history rows for playerID in period p.
func BuildPlayerMatchRows(
	playerID int64,
	matches []models.HockeyMatch,
	appearances []models.MatchPlayer,
	goals []models.Goal,
	p PeriodFilter,
	loc *time.Location,
) []PlayerMatchRow {
	if loc == nil {
		loc = time.UTC
	}

	matchesByID := make(map[int64]models.HockeyMatch, len(matches))
	for _, m := range matches {
		if InPeriod(MatchReferenceTime(m), p) {
			matchesByID[m.ID] = m
		}
	}

	type goalAgg struct {
		goals   int
		assists int
	}
	goalsByMatch := make(map[int64]goalAgg)
	for _, g := range goals {
		if _, ok := matchesByID[g.MatchID]; !ok {
			continue
		}
		agg := goalsByMatch[g.MatchID]
		if g.ScorerID != nil && *g.ScorerID == playerID {
			agg.goals++
		}
		if g.AssistID != nil && *g.AssistID == playerID {
			agg.assists++
		}
		goalsByMatch[g.MatchID] = agg
	}

	type rowEntry struct {
		ref time.Time
		row PlayerMatchRow
	}
	entries := make([]rowEntry, 0)
	seenMatches := make(map[int64]struct{})

	for _, ap := range appearances {
		if !ap.Present || ap.PlayerID == nil || *ap.PlayerID != playerID {
			continue
		}
		if _, dup := seenMatches[ap.MatchID]; dup {
			continue
		}
		m, ok := matchesByID[ap.MatchID]
		if !ok {
			continue
		}
		seenMatches[ap.MatchID] = struct{}{}

		ref := MatchReferenceTime(m)
		var formattedDate *string
		if !ref.IsZero() {
			s := ref.In(loc).Format("02/01/2006 15:04")
			formattedDate = &s
		}

		side := "home"
		if ap.Team == string(models.TeamSideAway) {
			side = "away"
		}
		agg := goalsByMatch[m.ID]

		entries = append(entries, rowEntry{
			ref: ref,
			row: PlayerMatchRow{
				ID:        m.ID,
				Date:      formattedDate,
				HomeName:  m.Roster.V.Home.Name,
				AwayName:  m.Roster.V.Away.Name,
				HomeScore: m.HomeScore,
				AwayScore: m.AwayScore,
				Side:      side,
				Goals:     agg.goals,
				Assists:   agg.assists,
				URL:       fmt.Sprintf("/partidas/%d", m.ID),
			},
		})
	}

	slices.SortFunc(entries, func(a, b rowEntry) int {
		if !a.ref.Equal(b.ref) {
			if a.ref.After(b.ref) {
				return -1
			}
			return 1
		}
		if a.row.ID > b.row.ID {
			return -1
		}
		if a.row.ID < b.row.ID {
			return 1
		}
		return 0
	})

	rows := make([]PlayerMatchRow, len(entries))
	for i, e := range entries {
		rows[i] = e.row
	}
	return rows
}

// BuildPlayerTrendFromEntries aggregates timestamped goal events by month in loc.
func BuildPlayerTrendFromEntries(
	playerID int64,
	entries []PlayerTrendEntryInput,
	loc *time.Location,
) []PlayerTrendPoint {
	if loc == nil {
		loc = time.UTC
	}

	buckets := make(map[string]int)
	monthStart := make(map[string]time.Time)

	for _, e := range entries {
		pts := 0
		if e.ScorerID != nil && *e.ScorerID == playerID {
			pts++
		}
		if e.AssistID != nil && *e.AssistID == playerID {
			pts++
		}
		if pts == 0 || e.ReferenceAt.IsZero() {
			continue
		}

		localRef := e.ReferenceAt.In(loc)
		key := localRef.Format("2006-01")
		buckets[key] += pts
		if _, exists := monthStart[key]; !exists {
			monthStart[key] = time.Date(localRef.Year(), localRef.Month(), 1, 0, 0, 0, 0, loc)
		}
	}

	keys := make([]string, 0, len(buckets))
	for k := range buckets {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	trend := make([]PlayerTrendPoint, 0, len(keys))
	for _, k := range keys {
		trend = append(trend, PlayerTrendPoint{
			Month:  k,
			Label:  MonthLabel(monthStart[k]),
			Points: buckets[k],
		})
	}
	return trend
}

// BuildPlayerTrend aggregates goals + assists by month in loc for playerID in period p.
func BuildPlayerTrend(
	playerID int64,
	matches []models.HockeyMatch,
	goals []models.Goal,
	p PeriodFilter,
	loc *time.Location,
) []PlayerTrendPoint {
	matchesByID := make(map[int64]models.HockeyMatch, len(matches))
	for _, m := range matches {
		matchesByID[m.ID] = m
	}

	entries := make([]PlayerTrendEntryInput, 0, len(goals))
	for _, g := range goals {
		m, ok := matchesByID[g.MatchID]
		if !ok {
			continue
		}
		ref := MatchReferenceTime(m)
		if !InPeriod(ref, p) {
			continue
		}
		entries = append(entries, PlayerTrendEntryInput{
			ScorerID:    g.ScorerID,
			AssistID:    g.AssistID,
			ReferenceAt: ref,
		})
	}
	return BuildPlayerTrendFromEntries(playerID, entries, loc)
}

// ExtractAvailableYears returns distinct match years in loc sorted descending.
func ExtractAvailableYears(matches []models.HockeyMatch, loc *time.Location) []int {
	if loc == nil {
		loc = time.UTC
	}

	seen := make(map[int]struct{})
	years := make([]int, 0)
	for _, m := range matches {
		ref := MatchReferenceTime(m)
		if ref.IsZero() {
			continue
		}
		y := ref.In(loc).Year()
		if _, ok := seen[y]; !ok {
			seen[y] = struct{}{}
			years = append(years, y)
		}
	}
	slices.SortFunc(years, func(a, b int) int {
		return b - a
	})
	return years
}
