package shareimage

import (
	"bytes"
	"go/parser"
	"go/token"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/image/font"
)

func decodePNGForTest(t *testing.T, raw []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("png.Decode failed: %v", err)
	}
	if b := img.Bounds(); b.Dx() != Width || b.Dy() != Height {
		t.Fatalf("PNG bounds = %dx%d, want %dx%d", b.Dx(), b.Dy(), Width, Height)
	}
	return img
}

func assertPixelColor(t *testing.T, img image.Image, x, y int, want color.RGBA, label string) {
	t.Helper()
	got := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
	if got != want {
		t.Fatalf("%s pixel (%d,%d) = %v, want %v", label, x, y, got, want)
	}
}

func countNonBackgroundPixels(img image.Image, rect image.Rectangle, bg color.RGBA) int {
	count := 0
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			got := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
			if got != bg {
				count++
			}
		}
	}
	return count
}

func TestParseHexColor(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		fallback string
		want     color.RGBA
	}{
		{name: "valid_lower", input: "#0f766e", fallback: DefaultPrimaryHex, want: color.RGBA{R: 0x0f, G: 0x76, B: 0x6e, A: 255}},
		{name: "valid_upper", input: "#AABBCC", fallback: DefaultPrimaryHex, want: color.RGBA{R: 0xaa, G: 0xbb, B: 0xcc, A: 255}},
		{name: "empty_uses_fallback", input: "", fallback: "#f59e0b", want: color.RGBA{R: 0xf5, G: 0x9e, B: 0x0b, A: 255}},
		{name: "short_hex_invalid", input: "#fff", fallback: DefaultPrimaryHex, want: color.RGBA{R: 0x16, G: 0x65, B: 0x34, A: 255}},
		{name: "css_injection_invalid", input: "red;background:url(x)", fallback: DefaultSecondaryHex, want: color.RGBA{R: 0xf5, G: 0x9e, B: 0x0b, A: 255}},
		{name: "non_hex_chars", input: "#12345g", fallback: DefaultPrimaryHex, want: color.RGBA{R: 0x16, G: 0x65, B: 0x34, A: 255}},
		{name: "invalid_fallback_uses_default_primary", input: "bad", fallback: "also-bad", want: color.RGBA{R: 0x16, G: 0x65, B: 0x34, A: 255}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseHexColor(tc.input, tc.fallback)
			if got != tc.want {
				t.Fatalf("ParseHexColor(%q, %q) = %v, want %v", tc.input, tc.fallback, got, tc.want)
			}
		})
	}
}

func TestSanitizeTextAndAdversarialInputsNoPanic(t *testing.T) {
	combiningSpam := "A" + strings.Repeat("\u0301", 60) + "ndr" + "e\u0301"
	huge10k := strings.Repeat("Hockey ", 1500)

	cases := []struct {
		name      string
		input     string
		want      string
		checkWant bool
		contains  string
	}{
		{name: "empty", input: "", want: "", checkWant: true},
		{name: "whitespace_only", input: "   \t\n\r  ", want: "", checkWant: true},
		{name: "pt_br_accents_preserved", input: "  João   André Ção Érico Úrsula  ", want: "João André Ção Érico Úrsula", checkWant: true},
		{name: "decomposed_nfd_composed", input: "Andre\u0301 Joa\u0303o", want: "André João", checkWant: true},
		{name: "rtl_and_zero_width_stripped", input: "\u202eVerdes\u200b \ufeffAzuis\u200d", want: "Verdes Azuis", checkWant: true},
		{name: "control_chars_stripped", input: "Time\x00\x07\n\tA", want: "Time A", checkWant: true},
		{name: "emoji_discarded_and_cjk_fallback", input: "Falcões 🏒🔥 東京", want: "Falcões ??", checkWant: true},
		{name: "emoji_only_discarded", input: "🏒🔥", want: "", checkWant: true},
		{name: "emoji_zwj_flags_vs_discarded", input: "Time 👨‍👩‍👧‍👦 🇧🇷 ✅ ⭐ A", want: "Time A", checkWant: true},
		{name: "keycap_emoji_vs_discarded", input: "1️⃣", want: "1", checkWant: true},
		{name: "cyrillic_fallback", input: "Иван", want: "????", checkWant: true},
		{name: "special_latin_with_glyphs_preserved", input: "Straße Łódź Œuvre", want: "Straße Łódź Œuvre", checkWant: true},
		{name: "special_latin_without_glyph_translit", input: "ﬀ ŉ ĸ ﬄ", want: "ff n k ffl", checkWant: true},
		{name: "combining_spam_bounded", input: combiningSpam, contains: "ndré"},
		{name: "huge_10k_truncated", input: huge10k},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SanitizeText(tc.input, MaxTextRunes)
			if utf8.RuneCountInString(got) > 52 {
				t.Fatalf("SanitizeText rune count = %d > 52", utf8.RuneCountInString(got))
			}
			if tc.checkWant && got != tc.want {
				t.Fatalf("SanitizeText(%q) = %q, want %q", tc.input, got, tc.want)
			}
			if tc.contains != "" && !strings.Contains(got, tc.contains) {
				t.Fatalf("SanitizeText(%q) = %q, expected to contain %q", tc.input, got, tc.contains)
			}
		})
	}

	// RenderMatch & RenderPlayer under adversarial inputs must never panic and must finish quickly.
	start := time.Now()
	matchPNG, err := RenderMatch(MatchData{
		HomeName:  huge10k,
		HomeColor: "invalid-color",
		HomeScore: 99,
		AwayName:  "🏒🔥\u202e東京\x00",
		AwayColor: "also-bad",
		AwayScore: 88,
		DateLabel: combiningSpam,
		Scorers:   []string{huge10k, "Иван", "André", "Ignored 4th"},
	})
	if err != nil {
		t.Fatalf("RenderMatch adversarial failed: %v", err)
	}
	_ = decodePNGForTest(t, matchPNG)

	last := huge10k
	playerPNG, err := RenderPlayer(PlayerData{
		Name:           "",
		JerseyNumber:   99,
		Level:          5.0,
		Archived:       true,
		Games:          10,
		Goals:          20,
		Assists:        30,
		Points:         50,
		PointsPerGame:  nil,
		Frequency:      100.0,
		LastMatchAt:    &last,
		PrimaryColor:   "bad",
		SecondaryColor: "<script>",
	})
	if err != nil {
		t.Fatalf("RenderPlayer adversarial failed: %v", err)
	}
	_ = decodePNGForTest(t, playerPNG)

	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("adversarial renders took too long: %v", elapsed)
	}
}

func TestRenderMatchPNGLayoutPixelsAndFallback(t *testing.T) {
	raw, err := RenderMatch(MatchData{
		HomeName:  "Verdes",
		HomeColor: "#112233",
		HomeScore: 3,
		AwayName:  "Azuis",
		AwayColor: "#445566",
		AwayScore: 1,
		DateLabel: "18/11/2026 21:30",
		Scorers:   []string{"João", "Pedro", "Carlos", "Quarto Ignorado"},
	})
	if err != nil {
		t.Fatalf("RenderMatch failed: %v", err)
	}

	img := decodePNGForTest(t, raw)
	assertPixelColor(t, img, 10, 300, color.RGBA{R: 0x11, G: 0x22, B: 0x33, A: 255}, "home stripe")
	assertPixelColor(t, img, 1190, 300, color.RGBA{R: 0x44, G: 0x55, B: 0x66, A: 255}, "away stripe")
	assertPixelColor(t, img, 600, 10, ColorNavy, "navy background")

	// Score / text pixels must actually be drawn inside the central band.
	if drawn := countNonBackgroundPixels(img, image.Rect(400, 220, 800, 340), ColorNavy); drawn == 0 {
		t.Fatal("expected rendered score text pixels in central region")
	}

	// Invalid colors must fall back to #166534 (default primary).
	fallbackRaw, err := RenderMatch(MatchData{
		HomeName:  "Mandante",
		HomeColor: "not-a-hex",
		HomeScore: 0,
		AwayName:  "Visitante",
		AwayColor: "#12",
		AwayScore: 0,
	})
	if err != nil {
		t.Fatalf("RenderMatch fallback failed: %v", err)
	}
	fallbackImg := decodePNGForTest(t, fallbackRaw)
	wantDefault := ParseHexColor(DefaultPrimaryHex, DefaultPrimaryHex)
	assertPixelColor(t, fallbackImg, 10, 300, wantDefault, "home fallback stripe")
	assertPixelColor(t, fallbackImg, 1190, 300, wantDefault, "away fallback stripe")
}

func TestRenderPlayerPNGLayoutPixelsArchivedAndFallback(t *testing.T) {
	ppg := 2.5
	last := "18/11/2026 21:30"
	activeRaw, err := RenderPlayer(PlayerData{
		Name:           "Craque",
		JerseyNumber:   10,
		Level:          4.5,
		Archived:       false,
		Games:          2,
		Goals:          3,
		Assists:        2,
		Points:         5,
		PointsPerGame:  &ppg,
		Frequency:      100.0,
		LastMatchAt:    &last,
		PrimaryColor:   "#0f766e",
		SecondaryColor: "#eab308",
	})
	if err != nil {
		t.Fatalf("RenderPlayer active failed: %v", err)
	}

	img := decodePNGForTest(t, activeRaw)
	wantPrimary := color.RGBA{R: 0x0f, G: 0x76, B: 0x6e, A: 255}
	wantSecondary := color.RGBA{R: 0xea, G: 0xb3, B: 0x08, A: 255}
	assertPixelColor(t, img, 10, 300, wantPrimary, "left stripe")
	assertPixelColor(t, img, 1190, 300, wantSecondary, "right stripe")
	assertPixelColor(t, img, 600, 10, ColorNavy, "navy background")
	assertPixelColor(t, img, 600, 55, wantPrimary, "card top bar")
	assertPixelColor(t, img, 600, 575, wantSecondary, "card bottom bar")
	assertPixelColor(t, img, 210, 100, ColorCardBg, "card background")

	if drawn := countNonBackgroundPixels(img, image.Rect(300, 160, 900, 450), ColorCardBg); drawn == 0 {
		t.Fatal("expected rendered player text pixels inside card")
	}

	archivedRaw, err := RenderPlayer(PlayerData{
		Name:           "Craque",
		JerseyNumber:   10,
		Level:          4.5,
		Archived:       true,
		Games:          2,
		Goals:          3,
		Assists:        2,
		Points:         5,
		PointsPerGame:  &ppg,
		Frequency:      100.0,
		LastMatchAt:    &last,
		PrimaryColor:   "#0f766e",
		SecondaryColor: "#eab308",
	})
	if err != nil {
		t.Fatalf("RenderPlayer archived failed: %v", err)
	}
	if bytes.Equal(activeRaw, archivedRaw) {
		t.Fatal("expected archived badge to produce distinct PNG bytes from active card")
	}

	// Invalid colors fall back to #166534 / #f59e0b.
	fallbackRaw, err := RenderPlayer(PlayerData{
		Name:           "Sem Cores",
		JerseyNumber:   7,
		Level:          3.0,
		PrimaryColor:   "invalid",
		SecondaryColor: "",
	})
	if err != nil {
		t.Fatalf("RenderPlayer fallback failed: %v", err)
	}
	fallbackImg := decodePNGForTest(t, fallbackRaw)
	assertPixelColor(t, fallbackImg, 10, 300, ParseHexColor(DefaultPrimaryHex, DefaultPrimaryHex), "fallback primary")
	assertPixelColor(t, fallbackImg, 1190, 300, ParseHexColor(DefaultSecondaryHex, DefaultSecondaryHex), "fallback secondary")
}

func TestRenderConcurrentRaceFree(t *testing.T) {
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			mRaw, err := RenderMatch(MatchData{
				HomeName:  "Time Casa",
				HomeColor: "#166534",
				HomeScore: idx,
				AwayName:  "Time Fora",
				AwayColor: "#2563eb",
				AwayScore: idx + 1,
				DateLabel: "06/12/2026 08:00",
				Scorers:   []string{"Jogador Um", "Jogador Dois"},
			})
			if err != nil {
				t.Errorf("concurrent RenderMatch[%d]: %v", idx, err)
				return
			}
			_ = decodePNGForTest(t, mRaw)

			pRaw, err := RenderPlayer(PlayerData{
				Name:           "Atleta Concorrente",
				JerseyNumber:   idx + 1,
				Level:          4.0,
				Games:          5,
				Goals:          3,
				Assists:        2,
				Points:         5,
				Frequency:      80.0,
				PrimaryColor:   "#0f766e",
				SecondaryColor: "#eab308",
			})
			if err != nil {
				t.Errorf("concurrent RenderPlayer[%d]: %v", idx, err)
				return
			}
			_ = decodePNGForTest(t, pRaw)
		}(i)
	}
	wg.Wait()
}

func TestShareImagePackageHasNoLaravelImports(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read shareimage dir: %v", err)
	}
	fset := token.NewFileSet()
	forbiddenPrefixes := []string{
		"go.laravel.com",
		"app/models",
		"app/tenancy",
		"app/handlers",
		"app/services",
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		path := filepath.Join(".", entry.Name())
		parsed, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		for _, imp := range parsed.Imports {
			importPath := strings.Trim(imp.Path.Value, `"`)
			for _, prefix := range forbiddenPrefixes {
				if importPath == prefix || strings.HasPrefix(importPath, prefix+"/") {
					t.Fatalf("%s imports forbidden package %q", path, importPath)
				}
			}
		}
	}
}

func TestFitTextTruncatesWithEllipsisAndRespectsWidth(t *testing.T) {
	fonts, err := getFonts()
	if err != nil {
		t.Fatalf("getFonts: %v", err)
	}
	faces, err := acquireFaceSet(fonts)
	if err != nil {
		t.Fatalf("acquireFaceSet: %v", err)
	}
	defer faceSetPool.Put(faces)

	longName := strings.Repeat("W", 50)
	got := fitText(faces.barlow42, longName, 340)
	if got == "" || got == longName {
		t.Fatalf("expected truncated text, got %q", got)
	}
	if !strings.HasSuffix(got, "…") && !strings.HasSuffix(got, "...") {
		t.Fatalf("expected fitText output %q to end with ellipsis", got)
	}
	if w := font.MeasureString(faces.barlow42, got).Ceil(); w > 340 {
		t.Fatalf("fitText width = %d > 340 for %q", w, got)
	}
	if short := fitText(faces.barlow42, "Verdes", 340); short != "Verdes" {
		t.Fatalf("short text altered: %q", short)
	}
}

func TestDrawCenteredTextClampsMinXAndMaxX(t *testing.T) {
	fonts, err := getFonts()
	if err != nil {
		t.Fatalf("getFonts: %v", err)
	}
	faces, err := acquireFaceSet(fonts)
	if err != nil {
		t.Fatalf("acquireFaceSet: %v", err)
	}
	defer faceSetPool.Put(faces)

	dst := image.NewRGBA(image.Rect(0, 0, Width, Height))
	fillRect(dst, image.Rect(0, 0, Width, Height), ColorNavy)

	// Center near left edge (centerX=50 with wide text) must clamp x >= 20, leaving [0, 20) untouched.
	drawCenteredText(dst, faces.barlow42, ColorWhite, "WWWWWWWWWW", 50, 205, 400)
	if leaked := countNonBackgroundPixels(dst, image.Rect(0, 140, 20, 220), ColorNavy); leaked != 0 {
		t.Fatalf("expected 0 pixels in left margin [0,20), got %d", leaked)
	}
	if drawn := countNonBackgroundPixels(dst, image.Rect(20, 140, 120, 220), ColorNavy); drawn == 0 {
		t.Fatal("expected clamped text pixels starting at x >= 20")
	}

	// Center near right edge must clamp x+w <= Width-20, leaving [Width-20, Width) untouched.
	fillRect(dst, image.Rect(0, 0, Width, Height), ColorNavy)
	drawCenteredText(dst, faces.barlow42, ColorWhite, "WWWWWWWWWW", Width-50, 205, 400)
	if leaked := countNonBackgroundPixels(dst, image.Rect(Width-20, 140, Width, 220), ColorNavy); leaked != 0 {
		t.Fatalf("expected 0 pixels in right margin [%d,%d), got %d", Width-20, Width, leaked)
	}
	if drawn := countNonBackgroundPixels(dst, image.Rect(Width-120, 140, Width-20, 220), ColorNavy); drawn == 0 {
		t.Fatal("expected clamped text pixels ending at x <= Width-20")
	}

	// Text wider than Width-40 pushed left by right-clamp must still clamp x >= 20.
	fillRect(dst, image.Rect(0, 0, Width, Height), ColorNavy)
	drawCenteredText(dst, faces.barlow42, ColorWhite, strings.Repeat("W", 50), Width/2, 205, Width+100)
	if leaked := countNonBackgroundPixels(dst, image.Rect(0, 140, 20, 220), ColorNavy); leaked != 0 {
		t.Fatalf("expected 0 pixels in left margin [0,20) for oversized text, got %d", leaked)
	}
	if drawn := countNonBackgroundPixels(dst, image.Rect(20, 140, 120, 220), ColorNavy); drawn == 0 {
		t.Fatal("expected oversized text to start at clamped x >= 20")
	}
}

func TestRenderMatchDrawsAtMostThreeScorers(t *testing.T) {
	base := MatchData{
		HomeName:  "Verdes",
		HomeColor: "#166534",
		HomeScore: 4,
		AwayName:  "Azuis",
		AwayColor: "#2563eb",
		AwayScore: 0,
		DateLabel: "06/12/2026 09:00",
	}

	two := base
	two.Scorers = []string{"A1", "B2"}
	three := base
	three.Scorers = []string{"A1", "B2", "C3"}
	four := base
	four.Scorers = []string{"A1", "B2", "C3", "D4"}

	png2, err := RenderMatch(two)
	if err != nil {
		t.Fatalf("RenderMatch(2 scorers): %v", err)
	}
	png3, err := RenderMatch(three)
	if err != nil {
		t.Fatalf("RenderMatch(3 scorers): %v", err)
	}
	png4, err := RenderMatch(four)
	if err != nil {
		t.Fatalf("RenderMatch(4 scorers): %v", err)
	}

	if bytes.Equal(png2, png3) {
		t.Fatal("expected 3rd scorer to change rendered match PNG")
	}
	if !bytes.Equal(png3, png4) {
		t.Fatal("expected 4th scorer to be ignored (max 3 scorers)")
	}
}

func TestRenderMatchEmptyDateDrawsFallbackLabel(t *testing.T) {
	emptyDate := MatchData{
		HomeName:  "Verdes",
		HomeColor: "#166534",
		HomeScore: 1,
		AwayName:  "Azuis",
		AwayColor: "#2563eb",
		AwayScore: 0,
		DateLabel: "",
	}
	explicitFallback := emptyDate
	explicitFallback.DateLabel = "Partida salva"

	pngEmpty, err := RenderMatch(emptyDate)
	if err != nil {
		t.Fatalf("RenderMatch(empty date): %v", err)
	}
	pngExplicit, err := RenderMatch(explicitFallback)
	if err != nil {
		t.Fatalf("RenderMatch(explicit fallback): %v", err)
	}
	if !bytes.Equal(pngEmpty, pngExplicit) {
		t.Fatal("expected empty DateLabel to render exact fallback 'Partida salva'")
	}

	img := decodePNGForTest(t, pngEmpty)
	if drawn := countNonBackgroundPixels(img, image.Rect(420, 355, 780, 410), ColorNavy); drawn == 0 {
		t.Fatal("expected rendered fallback date text pixels in date band")
	}
}

func TestSanitizeTextEnforcesNumericLimit52(t *testing.T) {
	got := SanitizeText(strings.Repeat("a", 100), MaxTextRunes)
	if n := utf8.RuneCountInString(got); n != 52 {
		t.Fatalf("SanitizeText rune count = %d, want 52", n)
	}

	makeMatch := func(n int) MatchData {
		return MatchData{
			HomeName:  "Verdes",
			HomeColor: "#166534",
			HomeScore: 1,
			AwayName:  "Azuis",
			AwayColor: "#2563eb",
			AwayScore: 0,
			DateLabel: strings.Repeat("i", n),
		}
	}
	png51, err := RenderMatch(makeMatch(51))
	if err != nil {
		t.Fatalf("RenderMatch(51): %v", err)
	}
	png52, err := RenderMatch(makeMatch(52))
	if err != nil {
		t.Fatalf("RenderMatch(52): %v", err)
	}
	png60, err := RenderMatch(makeMatch(60))
	if err != nil {
		t.Fatalf("RenderMatch(60): %v", err)
	}

	if bytes.Equal(png51, png52) {
		t.Fatal("expected 52nd rune in DateLabel to change rendered PNG")
	}
	if !bytes.Equal(png52, png60) {
		t.Fatal("expected runes beyond 52 to be truncated before rendering")
	}
}

func assertRectSolidColor(t *testing.T, img image.Image, rect image.Rectangle, want color.RGBA, label string) {
	t.Helper()
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			got := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
			if got != want {
				t.Fatalf("%s: unexpected non-stripe pixel at (%d,%d) = %v, want %v", label, x, y, got, want)
			}
		}
	}
}

func TestRenderStripesHaveZeroTextPixels(t *testing.T) {
	homeCol := color.RGBA{R: 0x16, G: 0x65, B: 0x34, A: 255}
	awayCol := color.RGBA{R: 0x25, G: 0x63, B: 0xeb, A: 255}
	matchRaw, err := RenderMatch(MatchData{
		HomeName:  strings.Repeat("W", 80),
		HomeColor: "#166534",
		HomeScore: 12,
		AwayName:  strings.Repeat("M", 80),
		AwayColor: "#2563eb",
		AwayScore: 9,
		DateLabel: "06/12/2026 09:04",
		Scorers:   []string{strings.Repeat("W", 52), "André Silva", "João Pedro"},
	})
	if err != nil {
		t.Fatalf("RenderMatch hostile layout: %v", err)
	}
	matchImg := decodePNGForTest(t, matchRaw)
	assertRectSolidColor(t, matchImg, image.Rect(0, 0, 180, Height), homeCol, "match left stripe")
	assertRectSolidColor(t, matchImg, image.Rect(1020, 0, Width, Height), awayCol, "match right stripe")

	primaryCol := color.RGBA{R: 0x0f, G: 0x76, B: 0x6e, A: 255}
	secondaryCol := color.RGBA{R: 0xea, G: 0xb3, B: 0x08, A: 255}
	last := strings.Repeat("W", 80)
	playerRaw, err := RenderPlayer(PlayerData{
		Name:           strings.Repeat("W", 80),
		JerseyNumber:   99,
		Level:          5.0,
		Archived:       true,
		Games:          100,
		Goals:          200,
		Assists:        150,
		Points:         350,
		Frequency:      100.0,
		LastMatchAt:    &last,
		PrimaryColor:   "#0f766e",
		SecondaryColor: "#eab308",
	})
	if err != nil {
		t.Fatalf("RenderPlayer hostile layout: %v", err)
	}
	playerImg := decodePNGForTest(t, playerRaw)
	assertRectSolidColor(t, playerImg, image.Rect(0, 0, 140, Height), primaryCol, "player left stripe")
	assertRectSolidColor(t, playerImg, image.Rect(1060, 0, Width, Height), secondaryCol, "player right stripe")
}

func TestSanitizeTextOneMillionCombiningMarksFast(t *testing.T) {
	input := "A" + strings.Repeat("\u0301", 1_000_000) + "B"
	start := time.Now()
	got := SanitizeText(input, MaxTextRunes)
	elapsed := time.Since(start)

	if elapsed > 100*time.Millisecond {
		t.Fatalf("1M combining marks took %v (> 100ms)", elapsed)
	}
	if utf8.RuneCountInString(got) > 52 {
		t.Fatalf("unexpected rune count %d", utf8.RuneCountInString(got))
	}
	if !strings.HasPrefix(got, "Á") && !strings.HasPrefix(got, "A") {
		t.Fatalf("expected leading A/Á to survive, got %q", got)
	}
	if strings.Contains(got, "B") {
		t.Fatalf("expected maxScan to bound scan before reaching trailing B, got %q", got)
	}
}

func TestEmbeddedFontLicensesPresent(t *testing.T) {
	licenses := Licenses()
	if len(licenses) != 2 {
		t.Fatalf("Licenses() len = %d, want 2", len(licenses))
	}
	for _, lic := range licenses {
		if strings.TrimSpace(lic.Text) == "" {
			t.Fatalf("empty license text for %s", lic.Font)
		}
		if !strings.Contains(lic.Text, "SIL Open Font License") {
			t.Fatalf("license for %s missing 'SIL Open Font License'", lic.Font)
		}
	}
}

func TestRenderChampionshipAndGameLayoutPixelsStripesAndFallback(t *testing.T) {
	champRaw, err := RenderChampionship(ChampionshipData{
		Name:           "Copa Paulista de Hóquei",
		City:           "São Paulo",
		Venue:          "Ginásio Central",
		StatusLabel:    "Fase de grupos",
		PrimaryColor:   "#0f766e",
		SecondaryColor: "#eab308",
		TeamsCount:     8,
		TotalGames:     12,
		FinishedGames:  6,
		TotalGoals:     34,
		ChampionName:   "",
		HasLiveGame:    true,
	})
	if err != nil {
		t.Fatalf("RenderChampionship failed: %v", err)
	}
	champImg := decodePNGForTest(t, champRaw)
	primaryCol := ParseHexColor("#0f766e", DefaultPrimaryHex)
	secondaryCol := ParseHexColor("#eab308", DefaultSecondaryHex)
	assertRectSolidColor(t, champImg, image.Rect(0, 0, 140, Height), primaryCol, "championship left stripe")
	assertRectSolidColor(t, champImg, image.Rect(1060, 0, Width, Height), secondaryCol, "championship right stripe")
	assertPixelColor(t, champImg, 600, 10, ColorNavy, "championship top navy")
	assertPixelColor(t, champImg, 210, 100, ColorCardBg, "championship card bg")
	assertPixelColor(t, champImg, 600, 55, primaryCol, "championship top bar")
	assertPixelColor(t, champImg, 600, 575, secondaryCol, "championship bottom bar")

	// Completed championship with champion produces distinct PNG bytes.
	champDoneRaw, err := RenderChampionship(ChampionshipData{
		Name:           "Copa Paulista de Hóquei",
		City:           "São Paulo",
		Venue:          "Ginásio Central",
		StatusLabel:    "Finalizado",
		PrimaryColor:   "#0f766e",
		SecondaryColor: "#eab308",
		TeamsCount:     8,
		TotalGames:     16,
		FinishedGames:  16,
		TotalGoals:     50,
		ChampionName:   "Lobos HC",
		HasLiveGame:    false,
	})
	if err != nil {
		t.Fatalf("RenderChampionship done failed: %v", err)
	}
	if bytes.Equal(champRaw, champDoneRaw) {
		t.Fatal("expected completed championship card to differ from live card")
	}

	// Adversarial long text must never invade side stripes.
	longText := strings.Repeat("W", 120) + " 🏒 \u202e" + strings.Repeat("\u0301", 200)
	hostileChampRaw, err := RenderChampionship(ChampionshipData{
		Name:           longText,
		City:           longText,
		Venue:          longText,
		StatusLabel:    longText,
		PrimaryColor:   "invalid-color",
		SecondaryColor: "not-hex",
		TeamsCount:     64,
		TotalGames:     200,
		FinishedGames:  150,
		TotalGoals:     999,
		ChampionName:   longText,
		HasLiveGame:    true,
	})
	if err != nil {
		t.Fatalf("RenderChampionship hostile failed: %v", err)
	}
	hostileChampImg := decodePNGForTest(t, hostileChampRaw)
	assertRectSolidColor(t, hostileChampImg, image.Rect(0, 0, 140, Height), ParseHexColor(DefaultPrimaryHex, DefaultPrimaryHex), "fallback championship left stripe")
	assertRectSolidColor(t, hostileChampImg, image.Rect(1060, 0, Width, Height), ParseHexColor(DefaultSecondaryHex, DefaultSecondaryHex), "fallback championship right stripe")

	// Championship game card: side stripes, shootout/OT, scorers cap at 3, hostile text safe.
	homeCol := ParseHexColor("#1d4ed8", DefaultPrimaryHex)
	awayCol := ParseHexColor("#b91c1c", DefaultSecondaryHex)
	gameRaw, err := RenderChampionshipGame(ChampionshipGameData{
		ChampionshipName:  longText,
		PhaseLabel:        "Semifinal",
		GroupCode:         "A",
		StatusLabel:       "Encerrado",
		HomeName:          longText,
		HomeColor:         "#1d4ed8",
		HomeScore:         3,
		AwayName:          longText,
		AwayColor:         "#b91c1c",
		AwayScore:         3,
		WentToOvertime:    true,
		WentToShootout:    true,
		HomeShootoutScore: 2,
		AwayShootoutScore: 1,
		DateLabel:         "18/12/2026 20:00",
		Scorers:           []string{"Alpha", "Beta", "Gamma", "DeltaIgnored"},
	})
	if err != nil {
		t.Fatalf("RenderChampionshipGame failed: %v", err)
	}
	gameImg := decodePNGForTest(t, gameRaw)
	assertRectSolidColor(t, gameImg, image.Rect(0, 0, 180, Height), homeCol, "game left stripe")
	assertRectSolidColor(t, gameImg, image.Rect(1020, 0, Width, Height), awayCol, "game right stripe")
	assertPixelColor(t, gameImg, 600, 10, ColorNavy, "game navy bg")

	// 4th scorer must be ignored (MaxMatchScorers = 3).
	gameThreeRaw, err := RenderChampionshipGame(ChampionshipGameData{
		ChampionshipName:  longText,
		PhaseLabel:        "Semifinal",
		GroupCode:         "A",
		StatusLabel:       "Encerrado",
		HomeName:          longText,
		HomeColor:         "#1d4ed8",
		HomeScore:         3,
		AwayName:          longText,
		AwayColor:         "#b91c1c",
		AwayScore:         3,
		WentToOvertime:    true,
		WentToShootout:    true,
		HomeShootoutScore: 2,
		AwayShootoutScore: 1,
		DateLabel:         "18/12/2026 20:00",
		Scorers:           []string{"Alpha", "Beta", "Gamma"},
	})
	if err != nil {
		t.Fatalf("RenderChampionshipGame 3 scorers failed: %v", err)
	}
	if !bytes.Equal(gameRaw, gameThreeRaw) {
		t.Fatal("expected RenderChampionshipGame to cap scorers at MaxMatchScorers (3)")
	}

	// BYE game renders cleanly with fallback colors.
	byeRaw, err := RenderChampionshipGame(ChampionshipGameData{
		ChampionshipName: "Copa",
		PhaseLabel:       "Quartas de final",
		HomeName:         "Lobos",
		IsBye:            true,
	})
	if err != nil {
		t.Fatalf("RenderChampionshipGame BYE failed: %v", err)
	}
	byeImg := decodePNGForTest(t, byeRaw)
	assertRectSolidColor(t, byeImg, image.Rect(0, 0, 180, Height), ParseHexColor(DefaultPrimaryHex, DefaultPrimaryHex), "bye fallback left stripe")
	assertRectSolidColor(t, byeImg, image.Rect(1020, 0, Width, Height), ParseHexColor(DefaultSecondaryHex, DefaultSecondaryHex), "bye fallback right stripe")
}
