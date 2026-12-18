package models_test

import (
	"encoding/json/v2"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/numeric"

	"app/championships"
	"app/models"
)

func TestEnumsValidationAndLabels(t *testing.T) {
	for _, s := range []models.ChampionshipStatus{
		models.ChampionshipStatusDraft,
		models.ChampionshipStatusGroupStage,
		models.ChampionshipStatusKnockoutStage,
		models.ChampionshipStatusCompleted,
	} {
		if !s.IsValid() || s.Label() == "" {
			t.Fatalf("unexpected ChampionshipStatus %q", s)
		}
	}
	if models.ChampionshipStatus("invalid").IsValid() {
		t.Fatal("expected invalid ChampionshipStatus")
	}

	for _, p := range []models.GamePhase{
		models.GamePhaseGroup,
		models.GamePhaseRoundOf16,
		models.GamePhaseQuarterFinal,
		models.GamePhaseSemiFinal,
		models.GamePhaseThirdPlace,
		models.GamePhaseFinal,
	} {
		if !p.IsValid() || p.Label() == "" {
			t.Fatalf("unexpected GamePhase %q", p)
		}
		if want := p != models.GamePhaseGroup; p.IsKnockout() != want {
			t.Fatalf("GamePhase(%q).IsKnockout() = %v, want %v", p, p.IsKnockout(), want)
		}
	}
	if models.GamePhase("unknown").IsValid() {
		t.Fatal("expected invalid GamePhase")
	}
	if models.GamePhase("unknown").IsKnockout() {
		t.Fatal("expected unknown GamePhase.IsKnockout() to be false")
	}

	for _, s := range []models.GameStatus{
		models.GameStatusScheduled,
		models.GameStatusLive,
		models.GameStatusFinished,
	} {
		if !s.IsValid() || s.Label() == "" {
			t.Fatalf("unexpected GameStatus %q", s)
		}
	}
	if models.GameStatus("bad").IsValid() {
		t.Fatal("expected invalid GameStatus")
	}

	for _, e := range []models.GameEventType{
		models.GameEventTypeGoal,
		models.GameEventTypeShootoutAttempt,
		models.GameEventTypePeriodMark,
	} {
		if !e.IsValid() {
			t.Fatalf("unexpected GameEventType %q", e)
		}
	}
	if models.GameEventType("bad").IsValid() {
		t.Fatal("expected invalid GameEventType")
	}

	for _, p := range []models.PlayerPosition{
		models.PlayerPositionGoalkeeper,
		models.PlayerPositionDefender,
		models.PlayerPositionForward,
		models.PlayerPositionUniversal,
	} {
		if !p.IsValid() || p.Label() == "" {
			t.Fatalf("unexpected PlayerPosition %q", p)
		}
	}
	if models.PlayerPosition("bad").IsValid() {
		t.Fatal("expected invalid PlayerPosition")
	}

	if !models.TeamSideHome.IsValid() || !models.TeamSideAway.IsValid() || models.TeamSide("neutral").IsValid() {
		t.Fatal("unexpected TeamSide validation")
	}

	for _, r := range []models.KnockoutTieResolution{
		models.KnockoutTieResolutionOvertimeThenShootout,
		models.KnockoutTieResolutionShootoutOnly,
	} {
		if !r.IsValid() || r.Label() == "" {
			t.Fatalf("unexpected KnockoutTieResolution %q", r)
		}
	}
	if models.KnockoutTieResolution("bad").IsValid() {
		t.Fatal("expected invalid KnockoutTieResolution")
	}

	for _, c := range models.DefaultTieBreakOrder() {
		if !c.IsValid() || c.Label() == "" {
			t.Fatalf("unexpected TieBreakCriterion %q", c)
		}
	}
	if models.TieBreakCriterion("bad").IsValid() {
		t.Fatal("expected invalid TieBreakCriterion")
	}
}

func TestChampionshipRulesDefaultsAndJSONRoundTrip(t *testing.T) {
	defaults := models.DefaultChampionshipRules()
	if defaults.TotalQualifiers() != 4 {
		t.Fatalf("TotalQualifiers() = %d, want 4", defaults.TotalQualifiers())
	}

	var emptyDecoded models.ChampionshipRules
	if err := json.Unmarshal([]byte(`{}`), &emptyDecoded); err != nil {
		t.Fatalf("unmarshal empty rules: %v", err)
	}
	if !reflect.DeepEqual(emptyDecoded, defaults) {
		t.Fatalf("empty rules decoded = %+v, want %+v", emptyDecoded, defaults)
	}

	var partialDecoded models.ChampionshipRules
	if err := json.Unmarshal([]byte(`{"groups_count":3,"extra_best_qualifiers":2,"has_third_place_match":false,"tie_break_order":[]}`), &partialDecoded); err != nil {
		t.Fatalf("unmarshal partial rules: %v", err)
	}
	if partialDecoded.TotalQualifiers() != 8 {
		t.Fatalf("partial TotalQualifiers() = %d, want 8", partialDecoded.TotalQualifiers())
	}
	if partialDecoded.HasThirdPlaceMatch {
		t.Fatal("expected explicit false for has_third_place_match to be preserved")
	}
	if !reflect.DeepEqual(partialDecoded.TieBreakOrder, models.DefaultTieBreakOrder()) {
		t.Fatalf("expected empty tie_break_order to restore defaults, got %v", partialDecoded.TieBreakOrder)
	}

	custom := models.ChampionshipRules{
		GroupsCount:                  3,
		QualifiersPerGroup:           2,
		ExtraBestQualifiers:          2,
		DoubleRoundRobin:             true,
		PointsWin:                    3,
		PointsDraw:                   1,
		PointsLoss:                   0,
		AllowGroupOvertimeOrShootout: true,
		PointsOvertimeWin:            2,
		PointsOvertimeLoss:           1,
		TieBreakOrder: []models.TieBreakCriterion{
			models.TieBreakPoints,
			models.TieBreakWins,
			models.TieBreakHeadToHead,
			models.TieBreakGoalDifference,
			models.TieBreakGoalsFor,
			models.TieBreakFewestGoalsAgainst,
			models.TieBreakManualDraw,
		},
		PeriodMinutes:         15,
		PeriodsCount:          3,
		RestSeconds:           180,
		CountdownSeconds:      3,
		OvertimeMinutes:       5,
		KnockoutTieResolution: models.KnockoutTieResolutionShootoutOnly,
		HasThirdPlaceMatch:    false,
		MaxAssistsPerGoal:     1,
	}

	raw, err := json.Marshal(custom)
	if err != nil {
		t.Fatalf("marshal custom rules: %v", err)
	}
	var roundTripped models.ChampionshipRules
	if err := json.Unmarshal(raw, &roundTripped); err != nil {
		t.Fatalf("unmarshal custom rules: %v", err)
	}
	if !reflect.DeepEqual(roundTripped, custom) {
		t.Fatalf("custom rules round-trip mismatch:\ngot:  %+v\nwant: %+v", roundTripped, custom)
	}

	// Single source of truth: models.ChampionshipRules uses championships.Rules decoder
	// (accepting camelCase / legacy group_tie_mode and rejecting strict invalid scalars).
	var camelDecoded models.ChampionshipRules
	if err := json.Unmarshal([]byte(`{"groupsCount":4,"group_tie_mode":"overtime_shootout"}`), &camelDecoded); err != nil {
		t.Fatalf("unmarshal camelCase/legacy rules: %v", err)
	}
	if camelDecoded.GroupsCount != 4 || !camelDecoded.AllowGroupOvertimeOrShootout {
		t.Fatalf("unexpected camelCase/legacy rules: %+v", camelDecoded)
	}

	for _, badJSON := range []string{
		`{"double_round_robin":"false"}`,
		`{"groups_count":5.5}`,
	} {
		var bad models.ChampionshipRules
		err := json.Unmarshal([]byte(badJSON), &bad)
		if !errors.Is(err, championships.ErrInvalidRules) {
			t.Fatalf("unmarshal %s: err = %v, want championships.ErrInvalidRules", badJSON, err)
		}
	}
}

func TestMatchSettingsRosterAndSnapshotsJSON(t *testing.T) {
	// PHP SoundSettings legacy empty array [] decodes as empty SoundSettings.
	var settings models.MatchSettings
	if err := json.Unmarshal([]byte(`{"minutes":12,"periods":3,"rest_seconds":60,"countdown_seconds":5,"sounds":[]}`), &settings); err != nil {
		t.Fatalf("unmarshal MatchSettings with [] sounds: %v", err)
	}
	if settings.Minutes != 12 || settings.Periods != 3 || settings.Sounds.Start != nil {
		t.Fatalf("unexpected settings: %+v", settings)
	}

	// Object sounds round-trip.
	var withSounds models.MatchSettings
	if err := json.Unmarshal([]byte(`{"minutes":10,"periods":2,"rest_seconds":120,"countdown_seconds":5,"sounds":{"start":{"type":"builtin","file":"whistle.mp3"}}}`), &withSounds); err != nil {
		t.Fatalf("unmarshal MatchSettings with object sounds: %v", err)
	}
	if withSounds.Sounds.Start == nil || withSounds.Sounds.Start.Type != "builtin" || *withSounds.Sounds.Start.File != "whistle.mp3" {
		t.Fatalf("unexpected object sounds: %+v", withSounds.Sounds)
	}

	// MatchRoster accepts both float and numeric-string level (as emitted by PHP decimal:1 cast).
	var roster models.MatchRoster
	rosterJSON := `{
		"home":{"name":"Verde","color":"#166534","players":[{"id":1,"name":"Ana","jersey_number":10,"level":"4.5","photo_url":null}]},
		"away":{"name":"Azul","color":"#2563eb","players":[{"id":2,"name":"Bia","jersey_number":7,"level":3.5}]}
	}`
	if err := json.Unmarshal([]byte(rosterJSON), &roster); err != nil {
		t.Fatalf("unmarshal MatchRoster: %v", err)
	}
	if roster.Home.Players[0].Level != 4.5 || roster.Away.Players[0].Level != 3.5 {
		t.Fatalf("unexpected levels: home=%v away=%v", roster.Home.Players[0].Level, roster.Away.Players[0].Level)
	}
	if roster.Team("home") == nil || roster.Team("away") == nil || roster.Team("other") != nil {
		t.Fatal("unexpected Team() lookup result")
	}

	// ManualTieResolutions and AuditSnapshot treat [] as empty map.
	var mtr models.ManualTieResolutions
	if err := json.Unmarshal([]byte(`[]`), &mtr); err != nil {
		t.Fatalf("unmarshal ManualTieResolutions []: %v", err)
	}
	if mtr == nil || len(mtr) != 0 {
		t.Fatalf("expected empty non-nil ManualTieResolutions, got %#v", mtr)
	}

	var snap models.AuditSnapshot
	if err := json.Unmarshal([]byte(`[]`), &snap); err != nil {
		t.Fatalf("unmarshal AuditSnapshot []: %v", err)
	}
	if snap == nil || len(snap) != 0 {
		t.Fatalf("expected empty non-nil AuditSnapshot, got %#v", snap)
	}
}

func TestPublicTokenFieldsAreHiddenFromJSON(t *testing.T) {
	hash := strings.Repeat("a", 64)
	enc := crypt.NewEncrypted("secret-token-value")
	now := time.Now().UTC()

	player := models.Player{
		ID:              1,
		Name:            "Jogador",
		Level:           numeric.MustParse("3.5"),
		PublicTokenHash: &hash,
		PublicTokenEnc:  &enc,
		PublicEnabledAt: &now,
	}
	match := models.HockeyMatch{
		ID:              2,
		PublicTokenHash: &hash,
		PublicTokenEnc:  &enc,
		PublicEnabledAt: &now,
	}
	champ := models.Championship{
		ID:              3,
		Name:            "Copa",
		PublicTokenHash: &hash,
		PublicTokenEnc:  &enc,
		PublicEnabledAt: &now,
	}

	for name, val := range map[string]any{
		"player":       player,
		"match":        match,
		"championship": champ,
	} {
		data, err := json.Marshal(val)
		if err != nil {
			t.Fatalf("marshal %s: %v", name, err)
		}
		text := string(data)
		for _, forbidden := range []string{"public_token_hash", "public_token_enc", "public_enabled_at", hash, "secret-token-value"} {
			if strings.Contains(text, forbidden) {
				t.Fatalf("%s JSON leaked %q: %s", name, forbidden, text)
			}
		}
	}
}
