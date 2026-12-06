package draw

import (
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"app/support/teamcolors"
)

func drawPlayers(count int) []Player {
	players := make([]Player, count)
	for i := range count {
		id := i + 1
		players[i] = Player{
			ID:           int64(id),
			Name:         fmt.Sprintf("Jogador %d", id),
			JerseyNumber: id,
			Level:        float64(id%5 + 1),
			PhotoURL:     nil,
			Present:      true,
		}
	}
	return players
}

func teamPlayerIDs(result Result) []int64 {
	var ids []int64
	for _, team := range result.Teams {
		for _, p := range team.Players {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// 1. BalancedDrawTest: o modo padrão respeita o tamanho e envia a sobra para reservas
func TestDefaultPlayersModeRespectsSizeAndSendsRemainderToReserves(t *testing.T) {
	result, err := (BalancedDraw{}).Draw(drawPlayers(18), "players", 4, nil, "", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Teams) != 4 {
		t.Fatalf("teams len = %d, want 4", len(result.Teams))
	}
	if len(result.Reserves) != 2 {
		t.Fatalf("reserves len = %d, want 2", len(result.Reserves))
	}
	for i, team := range result.Teams {
		if len(team.Players) != 4 {
			t.Errorf("team[%d] players len = %d, want 4", i, len(team.Players))
		}
	}

	unique := make(map[int64]struct{})
	minTotal := result.Teams[0].Total
	maxTotal := result.Teams[0].Total
	for _, team := range result.Teams {
		for _, p := range team.Players {
			unique[p.ID] = struct{}{}
		}
		if team.Total < minTotal {
			minTotal = team.Total
		}
		if team.Total > maxTotal {
			maxTotal = team.Total
		}
	}
	if len(unique) != 16 {
		t.Fatalf("unique drawn players = %d, want 16", len(unique))
	}
	if maxTotal-minTotal > 3 {
		t.Fatalf("team total spread = %.2f, want <= 3", maxTotal-minTotal)
	}
}

// 2. BalancedDrawTest: o número de equipes é respeitado com diferença de no máximo um jogador
func TestTeamsModeRespectsTeamCountWithAtMostOnePlayerDifference(t *testing.T) {
	result, err := (BalancedDraw{}).Draw(drawPlayers(11), "teams", 3, nil, "", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Teams) != 3 {
		t.Fatalf("teams len = %d, want 3", len(result.Teams))
	}
	if len(result.Reserves) != 0 {
		t.Fatalf("reserves len = %d, want 0", len(result.Reserves))
	}

	minSize := len(result.Teams[0].Players)
	maxSize := len(result.Teams[0].Players)
	unique := make(map[int64]struct{})
	for _, team := range result.Teams {
		if len(team.Players) < minSize {
			minSize = len(team.Players)
		}
		if len(team.Players) > maxSize {
			maxSize = len(team.Players)
		}
		for _, p := range team.Players {
			unique[p.ID] = struct{}{}
		}
	}
	if maxSize-minSize > 1 {
		t.Fatalf("team size diff = %d, want <= 1", maxSize-minSize)
	}
	if len(unique) != 11 {
		t.Fatalf("unique drawn players = %d, want 11", len(unique))
	}
}

// 3. BalancedDrawTest: rejeita uma equipe incompleta no modo por quantidade
func TestRejectsIncompleteTeamInTeamsMode(t *testing.T) {
	_, err := (BalancedDraw{}).Draw(drawPlayers(5), "teams", 4, nil, "", "")
	if !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("err = %v, want ErrInvalidArgument", err)
	}
}

// 4. BalancedDrawTest: cada presente aparece uma única vez entre equipes e reservas
func TestEveryPresentPlayerAppearsOnceAcrossTeamsAndReserves(t *testing.T) {
	cases := []struct {
		count int
		mode  string
		size  int
	}{
		{14, "players", 4},
		{18, "players", 4},
		{15, "teams", 3},
	}

	for _, tc := range cases {
		t.Run(fmt.Sprintf("%d_%s_%d", tc.count, tc.mode, tc.size), func(t *testing.T) {
			players := drawPlayers(tc.count)
			result, err := (BalancedDraw{}).Draw(players, tc.mode, tc.size, nil, "", "")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			presentIDs := make(map[int64]bool, len(players))
			for _, p := range players {
				if p.Present {
					presentIDs[p.ID] = true
				}
			}

			seen := make(map[int64]int, len(players))
			for _, id := range teamPlayerIDs(result) {
				if !presentIDs[id] {
					t.Fatalf("unexpected non-present player ID %d in teams", id)
				}
				seen[id]++
			}
			for _, p := range result.Reserves {
				if !presentIDs[p.ID] {
					t.Fatalf("unexpected non-present player ID %d in reserves", p.ID)
				}
				seen[p.ID]++
			}

			if len(seen) != len(presentIDs) {
				t.Fatalf("distributed unique count = %d, want %d", len(seen), len(presentIDs))
			}
			for id, count := range seen {
				if count != 1 {
					t.Errorf("player ID %d appeared %d times, want 1", id, count)
				}
			}
		})
	}
}

// 5. BalancedDrawTest: sorteios repetidos têm grupos diferentes
func TestRepeatedDrawsProduceDifferentGroups(t *testing.T) {
	svc := BalancedDraw{}
	firstResult, err := svc.Draw(drawPlayers(18), "players", 4, nil, "", "")
	if err != nil {
		t.Fatalf("first draw failed: %v", err)
	}
	first := teamPlayerIDs(firstResult)

	different := false
	for range 4 {
		nextResult, err := svc.Draw(drawPlayers(18), "players", 4, nil, "", "")
		if err != nil {
			t.Fatalf("next draw failed: %v", err)
		}
		if !slices.Equal(first, teamPlayerIDs(nextResult)) {
			different = true
			break
		}
	}
	if !different {
		t.Fatal("expected repeated random draws to produce different team orders")
	}
}

// 6. BalancedDrawTest: apenas presentes participam e grupos inválidos são rejeitados
func TestOnlyPresentPlayersParticipateAndInvalidGroupsRejected(t *testing.T) {
	players := drawPlayers(10)
	for i := range players {
		players[i].Present = i < 8
	}

	result, err := (BalancedDraw{}).Draw(players, "players", 4, nil, "", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, id := range teamPlayerIDs(result) {
		if id > 8 {
			t.Fatalf("absent player ID %d was drawn into a team", id)
		}
	}
	for _, p := range result.Reserves {
		if p.ID > 8 {
			t.Fatalf("absent player ID %d leaked into reserves", p.ID)
		}
	}

	errCases := []struct {
		name    string
		players []Player
		mode    string
		size    int
		wantMsg string
	}{
		{
			name:    "less than 2 present",
			players: drawPlayers(1),
			mode:    "players",
			size:    2,
			wantMsg: "Marque pelo menos 2 jogadores presentes e escolha um tamanho válido.",
		},
		{
			name:    "invalid mode",
			players: drawPlayers(8),
			mode:    "invalid",
			size:    4,
			wantMsg: "Marque pelo menos 2 jogadores presentes e escolha um tamanho válido.",
		},
		{
			name:    "size zero",
			players: drawPlayers(8),
			mode:    "players",
			size:    0,
			wantMsg: "Marque pelo menos 2 jogadores presentes e escolha um tamanho válido.",
		},
		{
			name:    "players mode cannot form 2 complete teams",
			players: drawPlayers(5),
			mode:    "players",
			size:    3,
			wantMsg: "São necessários jogadores para pelo menos 2 equipes completas.",
		},
		{
			name:    "teams mode less than 2 teams",
			players: drawPlayers(6),
			mode:    "teams",
			size:    1,
			wantMsg: "Escolha de 2 a 8 equipes, com pelo menos 2 jogadores em cada. Ajuste o número de equipes ou use o modo por jogadores.",
		},
		{
			name:    "teams mode more than 8 teams",
			players: drawPlayers(20),
			mode:    "teams",
			size:    9,
			wantMsg: "Escolha de 2 a 8 equipes, com pelo menos 2 jogadores em cada. Ajuste o número de equipes ou use o modo por jogadores.",
		},
		{
			name:    "teams mode fewer than 2 players per team",
			players: drawPlayers(3),
			mode:    "teams",
			size:    3,
			wantMsg: "Escolha de 2 a 8 equipes, com pelo menos 2 jogadores em cada. Ajuste o número de equipes ou use o modo por jogadores.",
		},
	}

	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Draw(tc.players, tc.mode, tc.size, nil, "", "")
			if !errors.Is(err, ErrInvalidArgument) {
				t.Fatalf("err = %v, want ErrInvalidArgument", err)
			}
			var inv *InvalidArgumentError
			if !errors.As(err, &inv) {
				t.Fatalf("err type = %T, want *InvalidArgumentError", err)
			}
			if inv.Message != tc.wantMsg {
				t.Fatalf("message = %q, want %q", inv.Message, tc.wantMsg)
			}
		})
	}
}

// 7. BalancedDrawTest: usa as cores de Meu time nas duas primeiras equipes e mantém o restante da paleta sem duplicar
func TestUsesTeamColorsForFirstTwoTeamsWithoutDuplicatingPalette(t *testing.T) {
	svc := BalancedDraw{}

	defaults, err := svc.Draw(drawPlayers(16), "teams", 4, nil, "#166534", "#f59e0b")
	if err != nil {
		t.Fatalf("defaults draw failed: %v", err)
	}
	gotDefaults := []string{defaults.Teams[0].Color, defaults.Teams[1].Color, defaults.Teams[2].Color, defaults.Teams[3].Color}
	wantDefaults := []string{"#166534", "#f59e0b", "#eab308", "#16a34a"}
	if !slices.Equal(gotDefaults, wantDefaults) {
		t.Fatalf("defaults colors = %v, want %v", gotDefaults, wantDefaults)
	}

	deduplicated, err := svc.Draw(drawPlayers(16), "teams", 4, nil, "#eab308", "#16a34a")
	if err != nil {
		t.Fatalf("deduplicated draw failed: %v", err)
	}
	gotDedup := []string{deduplicated.Teams[0].Color, deduplicated.Teams[1].Color, deduplicated.Teams[2].Color, deduplicated.Teams[3].Color}
	wantDedup := []string{"#eab308", "#16a34a", "#9333ea", "#ea580c"}
	if !slices.Equal(gotDedup, wantDedup) {
		t.Fatalf("deduplicated colors = %v, want %v", gotDedup, wantDedup)
	}
}

// 8. BalancedDrawTest: usa azul e vermelho como fallback quando as cores não são informadas ou são inválidas
func TestFallsBackToBlueAndRedWhenColorsMissingOrInvalid(t *testing.T) {
	svc := BalancedDraw{}

	withoutCustom, err := svc.Draw(drawPlayers(12), "teams", 3, nil, "", "")
	if err != nil {
		t.Fatalf("withoutCustom failed: %v", err)
	}
	if got := []string{withoutCustom.Teams[0].Color, withoutCustom.Teams[1].Color, withoutCustom.Teams[2].Color}; !slices.Equal(got, []string{"#2563eb", "#dc2626", "#eab308"}) {
		t.Fatalf("withoutCustom colors = %v", got)
	}

	invalidBoth, err := svc.Draw(drawPlayers(12), "teams", 3, nil, "", "nao-hex")
	if err != nil {
		t.Fatalf("invalidBoth failed: %v", err)
	}
	if got := []string{invalidBoth.Teams[0].Color, invalidBoth.Teams[1].Color, invalidBoth.Teams[2].Color}; !slices.Equal(got, []string{"#2563eb", "#dc2626", "#eab308"}) {
		t.Fatalf("invalidBoth colors = %v", got)
	}

	partialValid, err := svc.Draw(drawPlayers(8), "teams", 2, nil, "#0f766e", "#123")
	if err != nil {
		t.Fatalf("partialValid failed: %v", err)
	}
	if got := []string{partialValid.Teams[0].Color, partialValid.Teams[1].Color}; !slices.Equal(got, []string{"#0f766e", "#dc2626"}) {
		t.Fatalf("partialValid colors = %v", got)
	}
}

// 9. BalancedDrawTest: calcula texto legível por contraste e protege utilitários contra hex inválido
func TestTeamColorsReadableTextAndInvalidHexGuard(t *testing.T) {
	cases := []struct {
		hex  string
		want string
	}{
		{"#166534", "#ffffff"},
		{"#2563eb", "#ffffff"},
		{"#dc2626", "#ffffff"},
		{"#f59e0b", "#0f172a"},
		{"#eab308", "#0f172a"},
		{"#ffffff", "#0f172a"},
		{"invalida", "#ffffff"},
	}

	for _, tc := range cases {
		if got := teamcolors.ReadableText(tc.hex); got != tc.want {
			t.Errorf("ReadableText(%q) = %q, want %q", tc.hex, got, tc.want)
		}
	}

	if got := teamcolors.AdjustForLightText("invalida"); got != "#2563eb" {
		t.Errorf("AdjustForLightText(\"invalida\") = %q, want \"#2563eb\"", got)
	}
}

func TestSeededDrawIsDeterministic(t *testing.T) {
	players := drawPlayers(14)
	first, err := Draw(players, "players", 4, lcg(123456), "", "")
	if err != nil {
		t.Fatalf("first draw failed: %v", err)
	}
	second, err := Draw(players, "players", 4, lcg(123456), "", "")
	if err != nil {
		t.Fatalf("second draw failed: %v", err)
	}
	if !resultsEqual(first, second) {
		t.Fatal("expected identical results for identical seed")
	}
}

func TestDrawDoesNotMutateInputPlayersSlice(t *testing.T) {
	players := drawPlayers(14)
	snapshot := slices.Clone(players)

	if _, err := Draw(players, "players", 4, lcg(123456), "", ""); err != nil {
		t.Fatalf("draw failed: %v", err)
	}

	if !slices.Equal(players, snapshot) {
		t.Fatal("Draw mutated the caller's players slice")
	}
}

func TestCryptoRandomIntRespectsBounds(t *testing.T) {
	got, err := cryptoRandomInt(7, 7)
	if err != nil || got != 7 {
		t.Fatalf("cryptoRandomInt(7, 7) = (%d, %v), want (7, nil)", got, err)
	}

	seen := make(map[int]bool, 101)
	for range 5000 {
		v, err := cryptoRandomInt(0, 100)
		if err != nil {
			t.Fatalf("cryptoRandomInt(0, 100) error: %v", err)
		}
		if v < 0 || v > 100 {
			t.Fatalf("cryptoRandomInt(0, 100) out of bounds: %d", v)
		}
		seen[v] = true
	}
	if !seen[0] || !seen[100] || len(seen) < 95 {
		t.Fatalf("expected cryptoRandomInt(0, 100) to cover bounds uniformly, got %d distinct values (0=%v, 100=%v)", len(seen), seen[0], seen[100])
	}
}

type failingReader struct {
	err error
}

func (f failingReader) Read([]byte) (int, error) {
	return 0, f.err
}

func TestDrawPropagatesCryptoRandErrorWithoutPanic(t *testing.T) {
	orig := cryptoRandReader
	sentinel := errors.New("entropy unavailable")
	cryptoRandReader = failingReader{err: sentinel}
	defer func() { cryptoRandReader = orig }()

	if _, err := cryptoRandomInt(0, 10); !errors.Is(err, sentinel) {
		t.Fatalf("cryptoRandomInt error = %v, want wrapping %v", err, sentinel)
	}

	if _, err := Draw(drawPlayers(8), "players", 4, nil, "", ""); !errors.Is(err, sentinel) {
		t.Fatalf("Draw error = %v, want wrapping %v", err, sentinel)
	}
}

func TestDrawPackageHasNoLaravelImports(t *testing.T) {
	dirs := []string{".", filepath.Join("..", "support", "teamcolors")}
	fset := token.NewFileSet()
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read dir %s: %v", dir, err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
				continue
			}
			path := filepath.Join(dir, entry.Name())
			parsed, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("parse %s: %v", path, err)
			}
			for _, imp := range parsed.Imports {
				importPath := strings.Trim(imp.Path.Value, `"`)
				if strings.HasPrefix(importPath, "go.laravel.com") {
					t.Fatalf("%s imports forbidden framework package %q", path, importPath)
				}
			}
		}
	}
}
