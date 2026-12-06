package playernames

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// RemovedPlayerNormalized is the normalized sentinel label excluded from automatic relinking.
const RemovedPlayerNormalized = "jogador removido"

// PlayerRecord carries the minimal player fields needed to build a unique relink lookup.
type PlayerRecord struct {
	ID   int64
	Name string
}

// latinSpecialASCII maps lowercased Latin/ligature/ordinal runes that NFD does not
// decompose to ASCII, aligned with PHP's Illuminate\Support\Str::ascii (voku/portable-ascii).
var latinSpecialASCII = map[rune]string{
	'ª': "a",
	'º': "o",
	'ß': "ss",
	'æ': "ae",
	'ð': "d",
	'ø': "o",
	'þ': "th",
	'đ': "d",
	'ħ': "h",
	'ı': "i",
	'ĳ': "ij",
	'ĸ': "k",
	'ŀ': "l",
	'ł': "l",
	'ŉ': "n",
	'ŋ': "n",
	'œ': "oe",
	'ŧ': "t",
	'ſ': "s",
	'ƒ': "f",
	'ƚ': "l",
	'ƶ': "z",
	'ǉ': "lj",
	'ǌ': "nj",
	'ǳ': "dz",
	'ȸ': "db",
	'ȹ': "qp",
	'ȼ': "c",
	'ɇ': "e",
	'ɉ': "j",
	'ɏ': "y",
	'ﬀ': "ff",
	'ﬁ': "fi",
	'ﬂ': "fl",
	'ﬃ': "ffi",
	'ﬄ': "ffl",
	'ﬅ': "st",
	'ﬆ': "st",
}

// NormalizeName strips Unicode format characters (category Cf), collapses whitespace,
// transliterates Latin diacritics and special Latin characters to ASCII (aligned with
// voku/portable-ascii), lowercases the string, and normalizes non-Latin spans with NFC
// so distinct non-Latin scripts keep canonical equivalence without collapsing to "".
func NormalizeName(name string) string {
	var cleaned strings.Builder
	cleaned.Grow(len(name))
	for _, r := range name {
		if unicode.Is(unicode.Cf, r) {
			continue
		}
		cleaned.WriteRune(r)
	}

	collapsed := strings.Join(strings.Fields(cleaned.String()), " ")
	if collapsed == "" {
		return ""
	}

	lowered := strings.ToLower(collapsed)
	var b strings.Builder
	b.Grow(len(lowered))

	var nonLatin strings.Builder
	flushNonLatin := func() {
		if nonLatin.Len() == 0 {
			return
		}
		b.WriteString(norm.NFC.String(nonLatin.String()))
		nonLatin.Reset()
	}

	lastWasLatin := false
	for _, r := range lowered {
		switch {
		case r <= unicode.MaxASCII:
			flushNonLatin()
			b.WriteRune(r)
			lastWasLatin = (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		case latinSpecialASCII[r] != "":
			flushNonLatin()
			b.WriteString(latinSpecialASCII[r])
			lastWasLatin = true
		case unicode.Is(unicode.Latin, r):
			flushNonLatin()
			for _, dr := range norm.NFD.String(string(r)) {
				if unicode.Is(unicode.Mn, dr) {
					continue
				}
				if repl, ok := latinSpecialASCII[dr]; ok {
					b.WriteString(repl)
				} else {
					b.WriteRune(dr)
				}
			}
			lastWasLatin = true
		case unicode.Is(unicode.Mn, r):
			// Strip combining marks attached to Latin letters (e.g. Turkish İ -> i+\u0307
			// or pre-decomposed NFD input), while keeping non-Latin marks for NFC composition.
			if !lastWasLatin {
				nonLatin.WriteRune(r)
			}
		default:
			nonLatin.WriteRune(r)
			lastWasLatin = false
		}
	}
	flushNonLatin()

	return strings.Join(strings.Fields(strings.ToLower(b.String())), " ")
}

// UniquePlayerMap maps each uniquely occurring normalized player name to its player ID.
// Names that are empty, equal to "jogador removido", or shared by more than one player
// are omitted so ambiguous matches remain nil.
func UniquePlayerMap(records []PlayerRecord) map[string]int64 {
	candidates := make(map[string][]int64, len(records))
	for _, rec := range records {
		normalized := NormalizeName(rec.Name)
		if normalized == "" || normalized == RemovedPlayerNormalized {
			continue
		}
		candidates[normalized] = append(candidates[normalized], rec.ID)
	}

	unique := make(map[string]int64, len(candidates))
	for normalized, ids := range candidates {
		if len(ids) == 1 {
			unique[normalized] = ids[0]
		}
	}
	return unique
}
