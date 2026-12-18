package models

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"strconv"

	"app/championships"
)

type SoundPreference struct {
	Type     string  `json:"type"`
	File     *string `json:"file,omitempty"`
	Name     *string `json:"name,omitempty"`
	AudioURL *string `json:"audio_url,omitempty"`
}

type SoundSettings struct {
	Start   *SoundPreference `json:"start,omitempty"`
	End     *SoundPreference `json:"end,omitempty"`
	RestEnd *SoundPreference `json:"rest_end,omitempty"`
}

func (s *SoundSettings) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || bytes.Equal(trimmed, []byte("[]")) {
		*s = SoundSettings{}
		return nil
	}

	type alias SoundSettings
	var decoded alias
	if err := json.Unmarshal(trimmed, &decoded); err != nil {
		return err
	}
	*s = SoundSettings(decoded)
	return nil
}

type MatchSettings struct {
	Minutes          int           `json:"minutes"`
	Periods          int           `json:"periods"`
	RestSeconds      int           `json:"rest_seconds"`
	CountdownSeconds int           `json:"countdown_seconds"`
	Sounds           SoundSettings `json:"sounds"`
}

func DefaultMatchSettings() MatchSettings {
	return MatchSettings{
		Minutes:          10,
		Periods:          2,
		RestSeconds:      120,
		CountdownSeconds: 5,
	}
}

type RosterPlayer struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	JerseyNumber int     `json:"jersey_number"`
	Level        float64 `json:"level"`
	PhotoURL     *string `json:"photo_url,omitempty"`
	Present      *bool   `json:"present,omitempty"`
}

func (p *RosterPlayer) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID           int64   `json:"id"`
		Name         string  `json:"name"`
		JerseyNumber int     `json:"jersey_number"`
		Level        any     `json:"level"`
		PhotoURL     *string `json:"photo_url"`
		Present      *bool   `json:"present"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	level, err := parseFlexibleFloat(raw.Level)
	if err != nil {
		return fmt.Errorf("roster player level: %w", err)
	}

	p.ID = raw.ID
	p.Name = raw.Name
	p.JerseyNumber = raw.JerseyNumber
	p.Level = level
	p.PhotoURL = raw.PhotoURL
	p.Present = raw.Present
	return nil
}

func parseFlexibleFloat(v any) (float64, error) {
	switch val := v.(type) {
	case nil:
		return 0, nil
	case float64:
		return val, nil
	case int64:
		return float64(val), nil
	case string:
		if val == "" {
			return 0, nil
		}
		return strconv.ParseFloat(val, 64)
	default:
		return 0, fmt.Errorf("unsupported numeric value %T", v)
	}
}

type RosterTeam struct {
	Name    string         `json:"name"`
	Color   string         `json:"color"`
	Players []RosterPlayer `json:"players"`
}

type MatchRoster struct {
	Home RosterTeam `json:"home"`
	Away RosterTeam `json:"away"`
}

func (r MatchRoster) Team(side string) *RosterTeam {
	switch TeamSide(side) {
	case TeamSideHome:
		t := r.Home
		return &t
	case TeamSideAway:
		t := r.Away
		return &t
	default:
		return nil
	}
}

type TimelineEvent struct {
	At             string         `json:"at"`
	Type           string         `json:"type"`
	Period         *int           `json:"period"`
	ElapsedSeconds int            `json:"elapsed_seconds"`
	Details        map[string]any `json:"details,omitempty"`
}

type ChampionshipRules = championships.Rules

func DefaultTieBreakOrder() []TieBreakCriterion {
	return championships.DefaultTieBreakOrder()
}

func DefaultChampionshipRules() ChampionshipRules {
	return championships.DefaultRules()
}

type ManualTieResolutions = championships.ManualTieResolutions

type AuditSnapshot map[string]any

func (s *AuditSnapshot) UnmarshalJSON(data []byte) error {
	return unmarshalMapOrEmptyArray((*map[string]any)(s), data)
}

func unmarshalMapOrEmptyArray(target *map[string]any, data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || bytes.Equal(trimmed, []byte("[]")) {
		*target = map[string]any{}
		return nil
	}

	var decoded map[string]any
	if err := json.Unmarshal(trimmed, &decoded); err != nil {
		return err
	}
	if decoded == nil {
		decoded = map[string]any{}
	}
	*target = decoded
	return nil
}
