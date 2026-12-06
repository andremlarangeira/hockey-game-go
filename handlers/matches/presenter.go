package matches

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.laravel.com/inertia"

	"app/models"
	"app/rules"
)

const removedPlayerLabel = "Jogador removido"

var hhmmOrHHMMSSRe = regexp.MustCompile(`^\d{2}:\d{2}(:\d{2})?$`)

type ShowRosterPlayerView struct {
	Name         string `json:"name"`
	JerseyNumber int    `json:"jersey_number"`
}

type ShowRosterTeamView struct {
	Name    string                 `json:"name"`
	Color   string                 `json:"color"`
	Players []ShowRosterPlayerView `json:"players"`
}

type ShowTimelineEventView struct {
	At             string `json:"at"`
	Type           string `json:"type"`
	Period         *int   `json:"period"`
	ElapsedSeconds int    `json:"elapsed_seconds"`
}

type PublicMatchView struct {
	HomeScore  int                     `json:"home_score"`
	AwayScore  int                     `json:"away_score"`
	Roster     ShowRosterView          `json:"roster"`
	Timeline   []ShowTimelineEventView `json:"timeline"`
	StartedAt  *string                 `json:"started_at"`
	FinishedAt *string                 `json:"finished_at"`
}

type ShowMatchView struct {
	ID int64 `json:"id"`
	PublicMatchView
}

type ShowRosterView struct {
	Home ShowRosterTeamView `json:"home"`
	Away ShowRosterTeamView `json:"away"`
}

type ShowGoalView struct {
	ID               int64   `json:"id"`
	Team             string  `json:"team"`
	ScorerName       string  `json:"scorer_name"`
	AssistName       *string `json:"assist_name"`
	Period           int     `json:"period"`
	ElapsedSeconds   int     `json:"elapsed_seconds"`
	RemainingSeconds int     `json:"remaining_seconds"`
	RecordedAt       *string `json:"recorded_at"`
}

type ShowPlayerStatView struct {
	Name         string `json:"name"`
	JerseyNumber *int   `json:"jersey_number"`
	Team         string `json:"team"`
	Goals        int    `json:"goals"`
	Assists      int    `json:"assists"`
	Points       int    `json:"points"`
}

type ShowPlayerStatsView struct {
	Home []ShowPlayerStatView `json:"home"`
	Away []ShowPlayerStatView `json:"away"`
}

type rosterLookupEntry struct {
	name         *string
	jerseyNumber int
}

type rosterLookup struct {
	byID   map[int64]rosterLookupEntry
	byName map[string]rosterLookupEntry
}

func buildPublicMatchParts(match models.HockeyMatch, goals []models.Goal, loc *time.Location) (PublicMatchView, []ShowGoalView, ShowPlayerStatsView) {
	if loc == nil {
		loc = time.UTC
	}

	homeLookup := buildRosterLookup(match.Roster.V.Home)
	awayLookup := buildRosterLookup(match.Roster.V.Away)
	lookups := map[string]rosterLookup{
		"home": homeLookup,
		"away": awayLookup,
	}

	var timelineRaw []models.TimelineEvent
	if match.Timeline != nil {
		timelineRaw = match.Timeline.V
	}

	formattedMatch := PublicMatchView{
		HomeScore: match.HomeScore,
		AwayScore: match.AwayScore,
		Roster: ShowRosterView{
			Home: formatRosterTeam(match.Roster.V.Home),
			Away: formatRosterTeam(match.Roster.V.Away),
		},
		Timeline:   formatTimeline(timelineRaw, loc),
		StartedAt:  FormatDisplayDateTime(match.StartedAt, loc),
		FinishedAt: FormatDisplayDateTime(match.FinishedAt, loc),
	}

	return formattedMatch, formatShowGoals(goals, lookups, loc), buildShowPlayerStats(goals, lookups)
}

// BuildPublicProps builds the sanitized Inertia props for the public match page (without id or public_link).
func BuildPublicProps(match models.HockeyMatch, goals []models.Goal, loc *time.Location) inertia.Props {
	publicMatch, formattedGoals, playerStats := buildPublicMatchParts(match, goals, loc)
	return inertia.Props{
		"match":        publicMatch,
		"goals":        formattedGoals,
		"player_stats": playerStats,
	}
}

// ExtractUniqueScorers returns up to limit distinct non-empty scorer names in goal order.
func ExtractUniqueScorers(goals []ShowGoalView, limit int) []string {
	if limit <= 0 || len(goals) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, limit)
	out := make([]string, 0, min(limit, len(goals)))
	for _, g := range goals {
		if g.ScorerName == "" {
			continue
		}
		if _, ok := seen[g.ScorerName]; ok {
			continue
		}
		seen[g.ScorerName] = struct{}{}
		out = append(out, g.ScorerName)
		if len(out) == limit {
			break
		}
	}
	return out
}

// ExtractUniqueScorersFromGoals returns up to limit distinct non-empty scorer names
// directly from match goals without building full Inertia match props.
func ExtractUniqueScorersFromGoals(roster models.MatchRoster, goals []models.Goal, limit int) []string {
	if limit <= 0 || len(goals) == 0 {
		return nil
	}

	var lookups map[string]rosterLookup
	seen := make(map[string]struct{}, limit)
	out := make([]string, 0, min(limit, len(goals)))

	for _, g := range goals {
		var scorerName string
		if clean := sanitizeName(g.ScorerName); clean != nil {
			scorerName = *clean
		} else {
			if lookups == nil {
				lookups = map[string]rosterLookup{
					"home": buildRosterLookup(roster.Home),
					"away": buildRosterLookup(roster.Away),
				}
			}
			side := "home"
			if g.Team == "away" {
				side = "away"
			}
			scorerName, _ = resolvePlayerInfo(g.ScorerID, &g.ScorerName, lookups[side])
		}
		if scorerName == "" {
			continue
		}
		if _, ok := seen[scorerName]; ok {
			continue
		}
		seen[scorerName] = struct{}{}
		out = append(out, scorerName)
		if len(out) == limit {
			break
		}
	}

	return out
}

func buildShowProps(match models.HockeyMatch, goals []models.Goal, loc *time.Location, publicLink map[string]any) inertia.Props {
	publicMatch, formattedGoals, playerStats := buildPublicMatchParts(match, goals, loc)

	return inertia.Props{
		"match": ShowMatchView{
			ID:              match.ID,
			PublicMatchView: publicMatch,
		},
		"goals":        formattedGoals,
		"player_stats": playerStats,
		"public_link":  publicLink,
	}
}

func formatRosterTeam(team models.RosterTeam) ShowRosterTeamView {
	players := make([]ShowRosterPlayerView, len(team.Players))
	for i, p := range team.Players {
		name := sanitizeName(p.Name)
		if name == nil {
			fallback := removedPlayerLabel
			name = &fallback
		}
		players[i] = ShowRosterPlayerView{
			Name:         *name,
			JerseyNumber: p.JerseyNumber,
		}
	}
	return ShowRosterTeamView{
		Name:    team.Name,
		Color:   team.Color,
		Players: players,
	}
}

func formatTimeline(events []models.TimelineEvent, loc *time.Location) []ShowTimelineEventView {
	out := make([]ShowTimelineEventView, 0, len(events))
	for _, ev := range events {
		out = append(out, ShowTimelineEventView{
			At:             formatTimeFromISO(ev.At, loc),
			Type:           ev.Type,
			Period:         ev.Period,
			ElapsedSeconds: ev.ElapsedSeconds,
		})
	}
	return out
}

func formatShowGoals(goals []models.Goal, lookups map[string]rosterLookup, loc *time.Location) []ShowGoalView {
	out := make([]ShowGoalView, 0, len(goals))
	for _, g := range goals {
		side := "home"
		if g.Team == "away" {
			side = "away"
		}
		lookup := lookups[side]
		scorerName, _ := resolvePlayerInfo(g.ScorerID, &g.ScorerName, lookup)

		var assistName *string
		if g.AssistID != nil || sanitizePtrName(g.AssistName) != nil {
			resolvedAssist, _ := resolvePlayerInfo(g.AssistID, g.AssistName, lookup)
			assistName = &resolvedAssist
		}

		var recordedAt *string
		if !g.RecordedAt.IsZero() {
			s := g.RecordedAt.In(loc).Format("15:04")
			recordedAt = &s
		}

		out = append(out, ShowGoalView{
			ID:               g.ID,
			Team:             side,
			ScorerName:       scorerName,
			AssistName:       assistName,
			Period:           g.Period,
			ElapsedSeconds:   g.ElapsedSeconds,
			RemainingSeconds: g.RemainingSeconds,
			RecordedAt:       recordedAt,
		})
	}
	return out
}

func buildShowPlayerStats(goals []models.Goal, lookups map[string]rosterLookup) ShowPlayerStatsView {
	buckets := map[string]map[string]*ShowPlayerStatView{
		"home": {},
		"away": {},
	}
	var homeKeys, awayKeys []string

	for _, g := range goals {
		side := "home"
		keysPtr := &homeKeys
		if g.Team == "away" {
			side = "away"
			keysPtr = &awayKeys
		}
		lookup := lookups[side]

		scorerName, scorerJersey := resolvePlayerInfo(g.ScorerID, &g.ScorerName, lookup)
		scorerKey := playerAggregationKey(side, g.ScorerID, scorerName)
		accumulateStat(buckets[side], keysPtr, scorerKey, side, scorerName, scorerJersey, 1, 0)

		if g.AssistID != nil || sanitizePtrName(g.AssistName) != nil {
			assistName, assistJersey := resolvePlayerInfo(g.AssistID, g.AssistName, lookup)
			assistKey := playerAggregationKey(side, g.AssistID, assistName)
			accumulateStat(buckets[side], keysPtr, assistKey, side, assistName, assistJersey, 0, 1)
		}
	}

	return ShowPlayerStatsView{
		Home: sortTeamStats(buckets["home"], homeKeys),
		Away: sortTeamStats(buckets["away"], awayKeys),
	}
}

func accumulateStat(
	teamBucket map[string]*ShowPlayerStatView,
	keys *[]string,
	key, side, name string,
	jerseyNumber *int,
	goals, assists int,
) {
	entry, exists := teamBucket[key]
	if !exists {
		entry = &ShowPlayerStatView{
			Name:         name,
			JerseyNumber: jerseyNumber,
			Team:         side,
		}
		teamBucket[key] = entry
		*keys = append(*keys, key)
	} else {
		if entry.Name == removedPlayerLabel && name != removedPlayerLabel {
			entry.Name = name
		}
		if entry.JerseyNumber == nil && jerseyNumber != nil {
			entry.JerseyNumber = jerseyNumber
		}
	}

	entry.Goals += goals
	entry.Assists += assists
	entry.Points = entry.Goals + entry.Assists
}

func sortTeamStats(bucket map[string]*ShowPlayerStatView, keys []string) []ShowPlayerStatView {
	rows := make([]ShowPlayerStatView, 0, len(keys))
	for _, k := range keys {
		rows = append(rows, *bucket[k])
	}
	slices.SortStableFunc(rows, func(a, b ShowPlayerStatView) int {
		if c := cmp.Compare(b.Points, a.Points); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Goals, a.Goals); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Assists, a.Assists); c != 0 {
			return c
		}
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		if a.JerseyNumber != nil && b.JerseyNumber != nil {
			return cmp.Compare(*a.JerseyNumber, *b.JerseyNumber)
		}
		if a.JerseyNumber != nil {
			return -1
		}
		if b.JerseyNumber != nil {
			return 1
		}
		return 0
	})
	return rows
}

func buildRosterLookup(team models.RosterTeam) rosterLookup {
	byID := make(map[int64]rosterLookupEntry, len(team.Players))
	byName := make(map[string]rosterLookupEntry, len(team.Players))
	for _, p := range team.Players {
		clean := sanitizeName(p.Name)
		entry := rosterLookupEntry{
			name:         clean,
			jerseyNumber: p.JerseyNumber,
		}
		byID[p.ID] = entry
		if clean != nil {
			byName[normalizePresenterName(*clean)] = entry
		}
	}
	return rosterLookup{byID: byID, byName: byName}
}

func resolvePlayerInfo(playerID *int64, rawName *string, lookup rosterLookup) (string, *int) {
	cleanName := sanitizePtrName(rawName)
	var entry *rosterLookupEntry

	if playerID != nil {
		if found, ok := lookup.byID[*playerID]; ok {
			entry = &found
		}
	}
	if entry == nil && cleanName != nil {
		if found, ok := lookup.byName[normalizePresenterName(*cleanName)]; ok {
			entry = &found
		}
	}

	resolvedName := removedPlayerLabel
	if cleanName != nil {
		resolvedName = *cleanName
	} else if entry != nil && entry.name != nil {
		resolvedName = *entry.name
	}

	var jerseyNumber *int
	if entry != nil {
		jn := entry.jerseyNumber
		jerseyNumber = &jn
	}

	return resolvedName, jerseyNumber
}

func playerAggregationKey(side string, playerID *int64, resolvedName string) string {
	if playerID != nil {
		return fmt.Sprintf("%s:id:%d", side, *playerID)
	}
	return fmt.Sprintf("%s:name:%s", side, normalizePresenterName(resolvedName))
}

func sanitizePtrName(name *string) *string {
	if name == nil {
		return nil
	}
	return sanitizeName(*name)
}

func sanitizeName(name string) *string {
	collapsed := strings.Join(strings.Fields(name), " ")
	if collapsed == "" {
		return nil
	}
	return &collapsed
}

func normalizePresenterName(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), " "))
}

// FormatDisplayDateTime formats a timestamp in loc as "02/01/2006 15:04", returning nil if nil or zero.
func FormatDisplayDateTime(t *time.Time, loc *time.Location) *string {
	if t == nil || t.IsZero() {
		return nil
	}
	formatted := t.In(loc).Format("02/01/2006 15:04")
	return &formatted
}

func formatTimeFromISO(raw string, loc *time.Location) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if hhmmOrHHMMSSRe.MatchString(trimmed) {
		return trimmed
	}
	if parsed, ok := rules.ParseFlexibleDateTime(trimmed); ok {
		return parsed.In(loc).Format("15:04:05")
	}
	return trimmed
}
