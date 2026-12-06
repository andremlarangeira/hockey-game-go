package draw

import (
	"cmp"
	crand "crypto/rand"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"slices"

	"app/support/teamcolors"
)

const drawAttempts = 240

var cryptoRandReader io.Reader = crand.Reader

// ErrInvalidArgument is the sentinel error matched via errors.Is for invalid draw inputs.
var ErrInvalidArgument = errors.New("invalid draw argument")

// InvalidArgumentError reports a domain validation failure during balanced team drawing.
type InvalidArgumentError struct {
	Message string
}

func (e *InvalidArgumentError) Error() string {
	return e.Message
}

func (e *InvalidArgumentError) Is(target error) bool {
	return target == ErrInvalidArgument
}

type Player struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	JerseyNumber int     `json:"jersey_number"`
	Level        float64 `json:"level"`
	PhotoURL     *string `json:"photo_url"`
	Present      bool    `json:"present"`
}

type Team struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Color   string   `json:"color"`
	Players []Player `json:"players"`
	Total   float64  `json:"total"`
	Average float64  `json:"average"`
}

type Result struct {
	Teams    []Team   `json:"teams"`
	Reserves []Player `json:"reserves"`
}

type BalancedDraw struct{}

func (BalancedDraw) Draw(players []Player, mode string, size int, rnd func(min, max int) int, primary, secondary string) (Result, error) {
	return Draw(players, mode, size, rnd, primary, secondary)
}

type scoredPlayer struct {
	player Player
	score  float64
}

// Draw distributes present players into balanced teams using 240 randomized snake-draft
// attempts and returns the lowest-spread arrangement along with any reserves.
func Draw(players []Player, mode string, size int, rnd func(min, max int) int, primary, secondary string) (Result, error) {
	present := make([]Player, 0, len(players))
	for _, p := range players {
		if p.Present {
			present = append(present, p)
		}
	}

	if len(present) < 2 || (mode != "players" && mode != "teams") || size < 1 {
		return Result{}, &InvalidArgumentError{
			Message: "Marque pelo menos 2 jogadores presentes e escolha um tamanho válido.",
		}
	}

	var teamCount int
	var participantCount int
	if mode == "players" {
		teamCount = len(present) / size
		if teamCount < 2 {
			return Result{}, &InvalidArgumentError{
				Message: "São necessários jogadores para pelo menos 2 equipes completas.",
			}
		}
		participantCount = teamCount * size
	} else {
		teamCount = size
		minimum := len(present) / teamCount
		if minimum == 1 {
			participantCount = teamCount
		} else {
			participantCount = len(present)
		}
	}

	if teamCount < 2 || teamCount > 8 || teamCount > len(present)/2 {
		return Result{}, &InvalidArgumentError{
			Message: "Escolha de 2 a 8 equipes, com pelo menos 2 jogadores em cada. Ajuste o número de equipes ou use o modo por jogadores.",
		}
	}

	var best [][]Player
	bestScore := math.MaxFloat64
	reserves := make([]Player, 0)

	for attempt := 0; attempt < drawAttempts; attempt++ {
		shuffled, err := shuffle(present, rnd)
		if err != nil {
			return Result{}, err
		}
		chosen := shuffled[:participantCount]

		scored := make([]scoredPlayer, participantCount)
		for i, p := range chosen {
			noise, err := randomInt(0, 100, rnd)
			if err != nil {
				return Result{}, err
			}
			scored[i] = scoredPlayer{
				player: p,
				score:  p.Level + float64(noise)/100000.0,
			}
		}

		// Stable descending sort preserves tie order matching PHP arsort / JS Array.prototype.sort.
		slices.SortStableFunc(scored, func(a, b scoredPlayer) int {
			return cmp.Compare(b.score, a.score)
		})

		teams := make([][]Player, teamCount)
		direction := 1
		index := 0
		for _, sp := range scored {
			teams[index] = append(teams[index], sp.player)
			if direction == 1 && index == teamCount-1 {
				direction = -1
			} else if direction == -1 && index == 0 {
				direction = 1
			} else {
				index += direction
			}
		}

		minTotal := math.MaxFloat64
		maxTotal := -math.MaxFloat64
		for _, team := range teams {
			sum := 0.0
			for _, p := range team {
				sum += p.Level
			}
			if sum < minTotal {
				minTotal = sum
			}
			if sum > maxTotal {
				maxTotal = sum
			}
		}
		score := maxTotal - minTotal

		if score < bestScore {
			indices := make([]int, teamCount)
			for i := range indices {
				indices[i] = i
			}
			order, err := shuffle(indices, rnd)
			if err != nil {
				return Result{}, err
			}
			best = make([][]Player, teamCount)
			for i, idx := range order {
				best[i] = teams[idx]
			}

			drawnIDs := make(map[int64]struct{}, len(chosen))
			for _, p := range chosen {
				drawnIDs[p.ID] = struct{}{}
			}
			reserves = make([]Player, 0, len(present)-len(chosen))
			for _, p := range present {
				if _, ok := drawnIDs[p.ID]; !ok {
					reserves = append(reserves, p)
				}
			}
			bestScore = score
		}
	}

	if best == nil {
		return Result{}, &InvalidArgumentError{
			Message: "Não foi possível sortear as equipes.",
		}
	}

	palette := teamcolors.DrawPalette(primary, secondary)
	teamsOut := make([]Team, len(best))
	for i, teamPlayers := range best {
		total := 0.0
		for _, p := range teamPlayers {
			total += p.Level
		}
		avg := math.Round((total/float64(len(teamPlayers)))*100) / 100
		teamsOut[i] = Team{
			ID:      fmt.Sprintf("equipe-%d", i+1),
			Name:    fmt.Sprintf("Equipe %d", i+1),
			Color:   palette[i],
			Players: teamPlayers,
			Total:   total,
			Average: avg,
		}
	}

	return Result{
		Teams:    teamsOut,
		Reserves: reserves,
	}, nil
}

func shuffle[T any](items []T, rnd func(min, max int) int) ([]T, error) {
	out := slices.Clone(items)
	for i := len(out) - 1; i > 0; i-- {
		swap, err := randomInt(0, i, rnd)
		if err != nil {
			return nil, err
		}
		out[i], out[swap] = out[swap], out[i]
	}
	return out, nil
}

func randomInt(min, max int, rnd func(min, max int) int) (int, error) {
	if rnd != nil {
		return rnd(min, max), nil
	}
	return cryptoRandomInt(min, max)
}

func cryptoRandomInt(min, max int) (int, error) {
	if max <= min {
		return min, nil
	}
	span := int64(max - min + 1)
	n, err := crand.Int(cryptoRandReader, big.NewInt(span))
	if err != nil {
		return 0, fmt.Errorf("draw: crypto/rand failed: %w", err)
	}
	return min + int(n.Int64()), nil
}
