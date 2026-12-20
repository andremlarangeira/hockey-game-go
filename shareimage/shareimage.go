package shareimage

import (
	"bytes"
	"embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/unicode/norm"

	"app/support/teamcolors"
)

const (
	Width           = 1200
	Height          = 630
	MaxTextRunes    = 52
	MaxMatchScorers = 3

	DefaultPrimaryHex   = "#166534"
	DefaultSecondaryHex = "#f59e0b"
)

var (
	ColorNavy   = color.RGBA{R: 8, G: 15, B: 30, A: 255}
	ColorCardBg = color.RGBA{R: 15, G: 23, B: 42, A: 255}
	ColorWhite  = color.RGBA{R: 248, G: 250, B: 252, A: 255}
	ColorMuted  = color.RGBA{R: 148, G: 163, B: 184, A: 255}
)

//go:embed fonts/BarlowCondensed-Bold.ttf fonts/PlusJakartaSans-Bold.ttf fonts/PlusJakartaSans-SemiBold.ttf
var embeddedFonts embed.FS

//go:embed fonts/OFL-BarlowCondensed.txt fonts/OFL-PlusJakartaSans.txt
var embeddedLicenses embed.FS

// FontLicense holds the embedded SIL Open Font License text for a font family.
type FontLicense struct {
	Font string
	Text string
}

// Licenses returns the embedded license texts for all bundled fonts.
func Licenses() []FontLicense {
	read := func(path string) string {
		raw, err := embeddedLicenses.ReadFile(path)
		if err != nil {
			return ""
		}
		return string(raw)
	}
	return []FontLicense{
		{Font: "Barlow Condensed", Text: read("fonts/OFL-BarlowCondensed.txt")},
		{Font: "Plus Jakarta Sans", Text: read("fonts/OFL-PlusJakartaSans.txt")},
	}
}

// MatchData holds already-resolved match details for pure PNG rendering without DB access.
type MatchData struct {
	HomeName  string
	HomeColor string
	HomeScore int
	AwayName  string
	AwayColor string
	AwayScore int
	DateLabel string
	Scorers   []string
}

// PlayerData holds already-resolved player card details for pure PNG rendering without DB access.
type PlayerData struct {
	Name           string
	JerseyNumber   int
	Level          float64
	Archived       bool
	Games          int
	Goals          int
	Assists        int
	Points         int
	PointsPerGame  *float64
	Frequency      float64
	LastMatchAt    *string
	PrimaryColor   string
	SecondaryColor string
}

// ChampionshipData holds already-resolved championship overview details for pure PNG rendering without DB access.
type ChampionshipData struct {
	Name           string
	City           string
	Venue          string
	StatusLabel    string
	PrimaryColor   string
	SecondaryColor string
	TeamsCount     int
	TotalGames     int
	FinishedGames  int
	TotalGoals     int
	ChampionName   string
	HasLiveGame    bool
}

// ChampionshipGameData holds already-resolved championship game details for pure PNG rendering without DB access.
type ChampionshipGameData struct {
	ChampionshipName  string
	PhaseLabel        string
	GroupCode         string
	StatusLabel       string
	HomeName          string
	HomeColor         string
	HomeScore         int
	AwayName          string
	AwayColor         string
	AwayScore         int
	IsBye             bool
	WentToOvertime    bool
	WentToShootout    bool
	HomeShootoutScore int
	AwayShootoutScore int
	DateLabel         string
	Scorers           []string
}

type parsedFonts struct {
	barlowBold      *opentype.Font
	jakartaBold     *opentype.Font
	jakartaSemiBold *opentype.Font
}

type faceSet struct {
	barlow28      font.Face
	barlow30      font.Face
	barlow42      font.Face
	barlow44      font.Face
	barlow48      font.Face
	barlow84      font.Face
	jakartaBold18 font.Face
	jakartaBold22 font.Face
	jakartaBold24 font.Face
	jakartaSemi16 font.Face
	jakartaSemi18 font.Face
	jakartaSemi24 font.Face
}

var (
	fontsOnce    sync.Once
	loadedFonts  parsedFonts
	fontsLoadErr error

	faceSetPool sync.Pool
	rgbaPool    = sync.Pool{
		New: func() any {
			return image.NewRGBA(image.Rect(0, 0, Width, Height))
		},
	}
)

// Warmup eagerly parses the embedded fonts so the first HTTP render pays no parse latency.
func Warmup() error {
	_, err := getFonts()
	return err
}

func getFonts() (parsedFonts, error) {
	fontsOnce.Do(func() {
		parse := func(path string) (*opentype.Font, error) {
			raw, err := embeddedFonts.ReadFile(path)
			if err != nil {
				return nil, err
			}
			return opentype.Parse(raw)
		}

		var err error
		if loadedFonts.barlowBold, err = parse("fonts/BarlowCondensed-Bold.ttf"); err != nil {
			fontsLoadErr = fmt.Errorf("shareimage: parse BarlowCondensed-Bold: %w", err)
			return
		}
		if loadedFonts.jakartaBold, err = parse("fonts/PlusJakartaSans-Bold.ttf"); err != nil {
			fontsLoadErr = fmt.Errorf("shareimage: parse PlusJakartaSans-Bold: %w", err)
			return
		}
		if loadedFonts.jakartaSemiBold, err = parse("fonts/PlusJakartaSans-SemiBold.ttf"); err != nil {
			fontsLoadErr = fmt.Errorf("shareimage: parse PlusJakartaSans-SemiBold: %w", err)
			return
		}
	})
	return loadedFonts, fontsLoadErr
}

func newFace(f *opentype.Font, size float64) (font.Face, error) {
	return opentype.NewFace(f, &opentype.FaceOptions{
		Size:    size,
		DPI:     72,
		Hinting: font.HintingFull,
	})
}

// acquireFaceSet returns a goroutine-exclusive faceSet because opentype's font.Face
// holds mutable rasterizer state and is not safe for concurrent use.
func acquireFaceSet(f parsedFonts) (*faceSet, error) {
	if cached := faceSetPool.Get(); cached != nil {
		return cached.(*faceSet), nil
	}

	var err error
	fs := &faceSet{}
	if fs.barlow28, err = newFace(f.barlowBold, 28); err != nil {
		return nil, err
	}
	if fs.barlow30, err = newFace(f.barlowBold, 30); err != nil {
		return nil, err
	}
	if fs.barlow42, err = newFace(f.barlowBold, 42); err != nil {
		return nil, err
	}
	if fs.barlow44, err = newFace(f.barlowBold, 44); err != nil {
		return nil, err
	}
	if fs.barlow48, err = newFace(f.barlowBold, 48); err != nil {
		return nil, err
	}
	if fs.barlow84, err = newFace(f.barlowBold, 84); err != nil {
		return nil, err
	}
	if fs.jakartaBold18, err = newFace(f.jakartaBold, 18); err != nil {
		return nil, err
	}
	if fs.jakartaBold22, err = newFace(f.jakartaBold, 22); err != nil {
		return nil, err
	}
	if fs.jakartaBold24, err = newFace(f.jakartaBold, 24); err != nil {
		return nil, err
	}
	if fs.jakartaSemi16, err = newFace(f.jakartaSemiBold, 16); err != nil {
		return nil, err
	}
	if fs.jakartaSemi18, err = newFace(f.jakartaSemiBold, 18); err != nil {
		return nil, err
	}
	if fs.jakartaSemi24, err = newFace(f.jakartaSemiBold, 24); err != nil {
		return nil, err
	}
	return fs, nil
}

// ParseHexColor validates a strict #RRGGBB hex string and falls back to fallback
// (or DefaultPrimaryHex) when invalid.
func ParseHexColor(hex, fallback string) color.RGBA {
	resolved := DefaultPrimaryHex
	if teamcolors.IsValidHex(fallback) {
		resolved = fallback
	}
	if teamcolors.IsValidHex(hex) {
		resolved = hex
	}

	r, _ := strconv.ParseUint(resolved[1:3], 16, 8)
	g, _ := strconv.ParseUint(resolved[3:5], 16, 8)
	b, _ := strconv.ParseUint(resolved[5:7], 16, 8)
	return color.RGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 255}
}

var latinTranslit = map[rune]string{
	'ª': "a", 'º': "o",
	'ß': "ss", 'ẞ': "SS",
	'æ': "ae", 'Æ': "AE",
	'ð': "d", 'Ð': "D",
	'ø': "o", 'Ø': "O",
	'þ': "th", 'Þ': "TH",
	'đ': "d", 'Đ': "D",
	'ħ': "h", 'Ħ': "H",
	'ı': "i", 'İ': "I",
	'ĳ': "ij", 'Ĳ': "IJ",
	'ĸ': "k",
	'ŀ': "l", 'Ŀ': "L",
	'ł': "l", 'Ł': "L",
	'ŉ': "n",
	'ŋ': "n", 'Ŋ': "N",
	'œ': "oe", 'Œ': "OE",
	'ŧ': "t", 'Ŧ': "T",
	'ſ': "s",
	'ﬀ': "ff", 'ﬁ': "fi", 'ﬂ': "fl", 'ﬃ': "ffi", 'ﬄ': "ffl", 'ﬅ': "st", 'ﬆ': "st",
}

func isDiscardableEmoji(r rune) bool {
	switch {
	case r >= 0x1F000 && r <= 0x1FAFF:
		return true
	case r >= 0x2600 && r <= 0x27BF:
		return true
	case r >= 0x2B00 && r <= 0x2BFF:
		return true
	case r >= 0xFE00 && r <= 0xFE0F:
		return true
	case r >= 0xE0100 && r <= 0xE01EF:
		return true
	case r >= 0xE0020 && r <= 0xE007F:
		return true
	case r == 0x20E3:
		return true
	case r == 0x231A || r == 0x231B || r == 0x2328 || r == 0x23CF || (r >= 0x23E9 && r <= 0x23FA):
		return true
	case r == 0x25AA || r == 0x25AB || r == 0x25B6 || r == 0x25C0 || (r >= 0x25FB && r <= 0x25FE):
		return true
	case r == 0x3030 || r == 0x303D || r == 0x3297 || r == 0x3299:
		return true
	default:
		return false
	}
}

func hasGlyph(f *opentype.Font, buf *sfnt.Buffer, r rune) bool {
	if f == nil {
		return r >= 0x20 && r <= 0x7e
	}
	idx, err := f.GlyphIndex(buf, r)
	return err == nil && idx != 0
}

// SanitizeText normalizes whitespace, removes control/format characters, preserves
// glyphs supported by the embedded fonts (including Latin accents), transliterates
// unsupported Latin runes or replaces missing glyphs with '?', and truncates to maxRunes.
func SanitizeText(raw string, maxRunes int) string {
	fonts, err := getFonts()
	if err != nil {
		return sanitizeForFont(raw, maxRunes, nil)
	}
	return sanitizeForFont(raw, maxRunes, fonts.barlowBold)
}

func sanitizeForFont(raw string, maxRunes int, f *opentype.Font) string {
	if maxRunes <= 0 || raw == "" {
		return ""
	}

	maxScan := max(maxRunes*8, 256)
	var pre strings.Builder
	pre.Grow(min(len(raw), maxScan*4))

	scanned := 0
	combiningStreak := 0
	lastSpace := true
	for _, r := range raw {
		if scanned >= maxScan {
			break
		}
		scanned++
		if r == utf8.RuneError || unicode.Is(unicode.Cf, r) || isDiscardableEmoji(r) {
			continue
		}
		if unicode.IsSpace(r) {
			combiningStreak = 0
			if !lastSpace {
				pre.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		if unicode.Is(unicode.Cc, r) {
			continue
		}
		if unicode.Is(unicode.Mn, r) {
			if lastSpace || combiningStreak >= 4 {
				continue
			}
			combiningStreak++
			pre.WriteRune(r)
			continue
		}
		combiningStreak = 0
		pre.WriteRune(r)
		lastSpace = false
	}

	trimmed := strings.TrimSpace(pre.String())
	if trimmed == "" {
		return ""
	}

	composed := norm.NFC.String(trimmed)
	var out strings.Builder
	out.Grow(min(len(composed), maxRunes*4))

	var glyphBuf sfnt.Buffer
	count := 0
	lastOutSpace := true

	appendRune := func(r rune) bool {
		if count >= maxRunes {
			return false
		}
		if r == ' ' {
			if lastOutSpace {
				return true
			}
			out.WriteByte(' ')
			lastOutSpace = true
			count++
			return true
		}
		out.WriteRune(r)
		lastOutSpace = false
		count++
		return true
	}

	for _, r := range composed {
		if count >= maxRunes {
			break
		}
		if r == ' ' {
			appendRune(' ')
			continue
		}
		if hasGlyph(f, &glyphBuf, r) {
			appendRune(r)
			continue
		}
		if unicode.Is(unicode.Mn, r) {
			continue
		}

		var asciiRepl strings.Builder
		if mapped, ok := latinTranslit[r]; ok {
			asciiRepl.WriteString(mapped)
		} else {
			for _, dr := range norm.NFD.String(string(r)) {
				if unicode.Is(unicode.Mn, dr) {
					continue
				}
				if mapped, ok := latinTranslit[dr]; ok {
					asciiRepl.WriteString(mapped)
				} else if dr > 0x20 && dr < 0x7f && hasGlyph(f, &glyphBuf, dr) {
					asciiRepl.WriteRune(dr)
				}
			}
		}

		emitted := false
		for _, ar := range asciiRepl.String() {
			if ar > 0x20 && ar < 0x7f && hasGlyph(f, &glyphBuf, ar) {
				if !appendRune(ar) {
					break
				}
				emitted = true
			}
		}
		if !emitted {
			appendRune('?')
		}
	}

	return strings.TrimSpace(out.String())
}

// RenderMatch renders a fixed 1200x630 PNG share card for a match.
func RenderMatch(data MatchData) ([]byte, error) {
	fonts, err := getFonts()
	if err != nil {
		return nil, err
	}
	faces, err := acquireFaceSet(fonts)
	if err != nil {
		return nil, err
	}
	defer faceSetPool.Put(faces)

	dst := rgbaPool.Get().(*image.RGBA)
	defer rgbaPool.Put(dst)
	fillRect(dst, image.Rect(0, 0, Width, Height), ColorNavy)

	homeCol := ParseHexColor(data.HomeColor, DefaultPrimaryHex)
	awayCol := ParseHexColor(data.AwayColor, DefaultPrimaryHex)
	fillRect(dst, image.Rect(0, 0, 180, Height), homeCol)
	fillRect(dst, image.Rect(1020, 0, Width, Height), awayCol)

	drawText(dst, faces.barlow30, ColorWhite, "HOCKEY GAME", 200, 66)

	homeName := sanitizeForFont(data.HomeName, MaxTextRunes, fonts.barlowBold)
	awayName := sanitizeForFont(data.AwayName, MaxTextRunes, fonts.barlowBold)
	drawCenteredText(dst, faces.barlow42, ColorWhite, homeName, 390, 205, 340)
	drawCenteredText(dst, faces.barlow42, ColorWhite, awayName, 810, 205, 340)

	scoreText := fmt.Sprintf("%d  x  %d", data.HomeScore, data.AwayScore)
	drawCenteredText(dst, faces.barlow84, ColorWhite, scoreText, 600, 310, 780)

	dateLabel := sanitizeForFont(data.DateLabel, MaxTextRunes, fonts.jakartaSemiBold)
	if dateLabel == "" {
		dateLabel = "Partida salva"
	}
	drawCenteredText(dst, faces.jakartaSemi24, ColorMuted, dateLabel, 600, 390, 780)

	scorers := make([]string, 0, MaxMatchScorers)
	for _, s := range data.Scorers {
		clean := sanitizeForFont(s, MaxTextRunes, fonts.jakartaBold)
		if clean == "" {
			continue
		}
		scorers = append(scorers, clean)
		if len(scorers) == MaxMatchScorers {
			break
		}
	}
	if len(scorers) > 0 {
		drawText(dst, faces.jakartaBold18, ColorMuted, "ARTILHEIROS", 200, 478)
		scorersLine := sanitizeForFont(strings.Join(scorers, " · "), MaxTextRunes, fonts.jakartaBold)
		drawCenteredText(dst, faces.jakartaBold24, ColorWhite, scorersLine, 600, 525, 780)
	}

	drawText(dst, faces.jakartaSemi18, ColorMuted, "Placar compartilhável", 200, 582)

	return encodePNG(dst)
}

// RenderPlayer renders a fixed 1200x630 PNG share card for a player.
func RenderPlayer(data PlayerData) ([]byte, error) {
	fonts, err := getFonts()
	if err != nil {
		return nil, err
	}
	faces, err := acquireFaceSet(fonts)
	if err != nil {
		return nil, err
	}
	defer faceSetPool.Put(faces)

	dst := rgbaPool.Get().(*image.RGBA)
	defer rgbaPool.Put(dst)
	fillRect(dst, image.Rect(0, 0, Width, Height), ColorNavy)

	primary := ParseHexColor(data.PrimaryColor, DefaultPrimaryHex)
	secondary := ParseHexColor(data.SecondaryColor, DefaultSecondaryHex)

	fillRect(dst, image.Rect(0, 0, 140, Height), primary)
	fillRect(dst, image.Rect(1060, 0, Width, Height), secondary)
	fillRect(dst, image.Rect(200, 50, 1000, 580), ColorCardBg)
	fillRect(dst, image.Rect(200, 50, 1000, 60), primary)
	fillRect(dst, image.Rect(200, 570, 1000, 580), secondary)

	drawText(dst, faces.barlow28, ColorWhite, "HOCKEY GAME", 240, 106)
	badge := "CARTÃO DO JOGADOR"
	if data.Archived {
		badge = "CARTÃO DO JOGADOR - ARQUIVADO"
	}
	drawText(dst, faces.jakartaSemi16, ColorMuted, badge, 240, 134)

	rawTitle := fmt.Sprintf("#%d", data.JerseyNumber)
	if strings.TrimSpace(data.Name) != "" {
		rawTitle = fmt.Sprintf("%s #%d", data.Name, data.JerseyNumber)
	}
	title := sanitizeForFont(rawTitle, MaxTextRunes, fonts.barlowBold)
	drawCenteredText(dst, faces.barlow48, ColorWhite, title, 600, 212, 720)

	ptsPerGame := "--"
	if data.PointsPerGame != nil {
		ptsPerGame = strings.ReplaceAll(fmt.Sprintf("%.2f", *data.PointsPerGame), ".", ",")
	}
	levelLabel := strings.ReplaceAll(fmt.Sprintf("%.1f", data.Level), ".", ",")
	subtitle := sanitizeForFont(fmt.Sprintf("PTS/J %s  |  NÍVEL %s ESTRELAS", ptsPerGame, levelLabel), MaxTextRunes, fonts.jakartaBold)
	drawCenteredText(dst, faces.jakartaBold22, secondary, subtitle, 600, 262, 720)

	stats1 := fmt.Sprintf("%d JOG   %d GOL   %d AST", data.Games, data.Goals, data.Assists)
	drawCenteredText(dst, faces.barlow44, ColorWhite, stats1, 600, 362, 720)

	freqLabel := strings.ReplaceAll(fmt.Sprintf("%.1f", data.Frequency), ".", ",") + "%"
	stats2 := fmt.Sprintf("%d PTS   %s FRQ", data.Points, freqLabel)
	drawCenteredText(dst, faces.barlow44, ColorWhite, stats2, 600, 425, 720)

	lastLabel := "SEM PARTIDAS NO PERÍODO"
	if data.LastMatchAt != nil && strings.TrimSpace(*data.LastMatchAt) != "" {
		lastLabel = "ÚLTIMA PARTIDA: " + strings.TrimSpace(*data.LastMatchAt)
	}
	lastLabel = sanitizeForFont(lastLabel, MaxTextRunes, fonts.jakartaSemiBold)
	drawCenteredText(dst, faces.jakartaSemi18, ColorMuted, lastLabel, 600, 496, 720)

	drawText(dst, faces.jakartaSemi16, ColorMuted, "Cartão de estatísticas compartilhável", 240, 548)

	return encodePNG(dst)
}

// RenderChampionship renders a fixed 1200x630 PNG share card for a public championship overview.
func RenderChampionship(data ChampionshipData) ([]byte, error) {
	fonts, err := getFonts()
	if err != nil {
		return nil, err
	}
	faces, err := acquireFaceSet(fonts)
	if err != nil {
		return nil, err
	}
	defer faceSetPool.Put(faces)

	dst := rgbaPool.Get().(*image.RGBA)
	defer rgbaPool.Put(dst)
	fillRect(dst, image.Rect(0, 0, Width, Height), ColorNavy)

	primary := ParseHexColor(data.PrimaryColor, DefaultPrimaryHex)
	secondary := ParseHexColor(data.SecondaryColor, DefaultSecondaryHex)

	fillRect(dst, image.Rect(0, 0, 140, Height), primary)
	fillRect(dst, image.Rect(1060, 0, Width, Height), secondary)
	fillRect(dst, image.Rect(200, 50, 1000, 580), ColorCardBg)
	fillRect(dst, image.Rect(200, 50, 1000, 60), primary)
	fillRect(dst, image.Rect(200, 570, 1000, 580), secondary)

	drawText(dst, faces.barlow28, ColorWhite, "HOCKEY GAME", 240, 106)

	badgeParts := []string{"CAMPEONATO"}
	if status := sanitizeForFont(data.StatusLabel, MaxTextRunes, fonts.jakartaSemiBold); status != "" {
		badgeParts = append(badgeParts, strings.ToUpper(status))
	}
	if data.HasLiveGame {
		badgeParts = append(badgeParts, "AO VIVO")
	}
	badge := fitText(faces.jakartaSemi16, strings.Join(badgeParts, " · "), 720)
	drawText(dst, faces.jakartaSemi16, ColorMuted, badge, 240, 134)

	name := sanitizeForFont(data.Name, MaxTextRunes, fonts.barlowBold)
	if name == "" {
		name = "Campeonato"
	}
	drawCenteredText(dst, faces.barlow48, ColorWhite, name, 600, 218, 720)

	locationParts := make([]string, 0, 2)
	if city := sanitizeForFont(data.City, MaxTextRunes, fonts.jakartaBold); city != "" {
		locationParts = append(locationParts, city)
	}
	if venue := sanitizeForFont(data.Venue, MaxTextRunes, fonts.jakartaBold); venue != "" {
		locationParts = append(locationParts, venue)
	}
	if len(locationParts) > 0 {
		location := sanitizeForFont(strings.Join(locationParts, " · "), MaxTextRunes, fonts.jakartaBold)
		drawCenteredText(dst, faces.jakartaBold22, secondary, location, 600, 268, 720)
	}

	statsLine := fmt.Sprintf("%d EQUIPES   %d/%d JOGOS   %d GOLS", data.TeamsCount, data.FinishedGames, data.TotalGames, data.TotalGoals)
	drawCenteredText(dst, faces.barlow44, ColorWhite, statsLine, 600, 366, 720)

	callout := "Em disputa"
	if champ := sanitizeForFont(data.ChampionName, MaxTextRunes, fonts.barlowBold); champ != "" {
		callout = "CAMPEÃO: " + champ
	} else if status := sanitizeForFont(data.StatusLabel, MaxTextRunes, fonts.barlowBold); status != "" {
		callout = status
	}
	callout = sanitizeForFont(callout, MaxTextRunes, fonts.barlowBold)
	drawCenteredText(dst, faces.barlow30, secondary, callout, 600, 444, 720)

	drawText(dst, faces.jakartaSemi16, ColorMuted, "Classificação, jogos e estatísticas", 240, 548)

	return encodePNG(dst)
}

// RenderChampionshipGame renders a fixed 1200x630 PNG share card for a public championship game.
func RenderChampionshipGame(data ChampionshipGameData) ([]byte, error) {
	fonts, err := getFonts()
	if err != nil {
		return nil, err
	}
	faces, err := acquireFaceSet(fonts)
	if err != nil {
		return nil, err
	}
	defer faceSetPool.Put(faces)

	dst := rgbaPool.Get().(*image.RGBA)
	defer rgbaPool.Put(dst)
	fillRect(dst, image.Rect(0, 0, Width, Height), ColorNavy)

	homeCol := ParseHexColor(data.HomeColor, DefaultPrimaryHex)
	awayCol := ParseHexColor(data.AwayColor, DefaultSecondaryHex)
	fillRect(dst, image.Rect(0, 0, 180, Height), homeCol)
	fillRect(dst, image.Rect(1020, 0, Width, Height), awayCol)

	champTitle := sanitizeForFont(data.ChampionshipName, MaxTextRunes, fonts.barlowBold)
	if champTitle == "" {
		champTitle = "HOCKEY GAME"
	}
	drawText(dst, faces.barlow30, ColorWhite, fitText(faces.barlow30, champTitle, 780), 200, 66)

	subParts := make([]string, 0, 3)
	if phase := sanitizeForFont(data.PhaseLabel, MaxTextRunes, fonts.jakartaSemiBold); phase != "" {
		subParts = append(subParts, phase)
	}
	if group := sanitizeForFont(data.GroupCode, MaxTextRunes, fonts.jakartaSemiBold); group != "" {
		subParts = append(subParts, "Grupo "+group)
	}
	if status := sanitizeForFont(data.StatusLabel, MaxTextRunes, fonts.jakartaSemiBold); status != "" {
		subParts = append(subParts, status)
	}
	if len(subParts) > 0 {
		subLine := sanitizeForFont(strings.Join(subParts, " · "), MaxTextRunes, fonts.jakartaSemiBold)
		drawText(dst, faces.jakartaSemi18, ColorMuted, fitText(faces.jakartaSemi18, subLine, 780), 200, 100)
	}

	homeName := sanitizeForFont(data.HomeName, MaxTextRunes, fonts.barlowBold)
	if homeName == "" {
		homeName = "A definir"
	}
	awayName := sanitizeForFont(data.AwayName, MaxTextRunes, fonts.barlowBold)
	if awayName == "" {
		awayName = "A definir"
	}
	drawCenteredText(dst, faces.barlow42, ColorWhite, homeName, 390, 205, 340)
	drawCenteredText(dst, faces.barlow42, ColorWhite, awayName, 810, 205, 340)

	scoreText := fmt.Sprintf("%d  x  %d", data.HomeScore, data.AwayScore)
	if data.IsBye {
		scoreText = "BYE"
	}
	drawCenteredText(dst, faces.barlow84, ColorWhite, scoreText, 600, 310, 780)

	detailLine := ""
	switch {
	case data.WentToShootout && data.WentToOvertime:
		detailLine = fmt.Sprintf("Prorrogação · Pênaltis %d-%d", data.HomeShootoutScore, data.AwayShootoutScore)
	case data.WentToShootout:
		detailLine = fmt.Sprintf("Pênaltis %d-%d", data.HomeShootoutScore, data.AwayShootoutScore)
	case data.WentToOvertime:
		detailLine = "Prorrogação"
	default:
		detailLine = sanitizeForFont(data.DateLabel, MaxTextRunes, fonts.jakartaSemiBold)
		if detailLine == "" {
			detailLine = "Partida do campeonato"
		}
	}
	drawCenteredText(dst, faces.jakartaSemi24, ColorMuted, detailLine, 600, 388, 780)

	scorers := make([]string, 0, MaxMatchScorers)
	for _, s := range data.Scorers {
		clean := sanitizeForFont(s, MaxTextRunes, fonts.jakartaBold)
		if clean == "" {
			continue
		}
		scorers = append(scorers, clean)
		if len(scorers) == MaxMatchScorers {
			break
		}
	}
	if len(scorers) > 0 {
		drawText(dst, faces.jakartaBold18, ColorMuted, "ARTILHEIROS", 200, 476)
		scorersLine := sanitizeForFont(strings.Join(scorers, " · "), MaxTextRunes, fonts.jakartaBold)
		drawCenteredText(dst, faces.jakartaBold24, ColorWhite, scorersLine, 600, 522, 780)
	}

	drawText(dst, faces.jakartaSemi18, ColorMuted, "Placar do campeonato", 200, 582)

	return encodePNG(dst)
}

func fillRect(dst *image.RGBA, rect image.Rectangle, col color.RGBA) {
	draw.Draw(dst, rect, &image.Uniform{C: col}, image.Point{}, draw.Src)
}

func drawText(dst *image.RGBA, face font.Face, col color.RGBA, text string, x, baselineY int) {
	if text == "" {
		return
	}
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(col),
		Face: face,
		Dot:  fixed.Point26_6{X: fixed.I(x), Y: fixed.I(baselineY)},
	}
	d.DrawString(text)
}

func fitText(face font.Face, text string, maxWidthPx int) string {
	if text == "" || maxWidthPx <= 0 {
		return ""
	}
	if font.MeasureString(face, text).Ceil() <= maxWidthPx {
		return text
	}

	ellipsis := "…"
	if _, ok := face.GlyphAdvance('…'); !ok {
		ellipsis = "..."
	}

	runes := []rune(text)
	for len(runes) > 0 {
		candidate := strings.TrimRight(string(runes), " ") + ellipsis
		if font.MeasureString(face, candidate).Ceil() <= maxWidthPx {
			return candidate
		}
		runes = runes[:len(runes)-1]
	}

	if font.MeasureString(face, ellipsis).Ceil() <= maxWidthPx {
		return ellipsis
	}
	return ""
}

func drawCenteredText(dst *image.RGBA, face font.Face, col color.RGBA, text string, centerX, baselineY, maxWidthPx int) {
	fitted := fitText(face, text, maxWidthPx)
	if fitted == "" {
		return
	}
	w := font.MeasureString(face, fitted).Ceil()
	x := centerX - w/2
	if x+w > Width-20 {
		x = Width - 20 - w
	}
	if x < 20 {
		x = 20
	}
	drawText(dst, face, col, fitted, x, baselineY)
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
