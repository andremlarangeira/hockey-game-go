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

// NormalizeName collapses whitespace, transliterates diacritics to ASCII, and lowercases
// the string, matching PHP's OrphanStatsRelinker::normalizeName.
func NormalizeName(name string) string {
	collapsed := strings.Join(strings.Fields(name), " ")
	if collapsed == "" {
		return ""
	}

	decomposed := norm.NFD.String(strings.ToLower(collapsed))
	var b strings.Builder
	b.Grow(len(decomposed))
	for _, r := range decomposed {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		switch r {
		case 'ß':
			b.WriteString("ss")
		case 'æ':
			b.WriteString("ae")
		case 'œ':
			b.WriteString("oe")
		case 'ø':
			b.WriteByte('o')
		case 'ł':
			b.WriteByte('l')
		case 'đ', 'ð':
			b.WriteByte('d')
		case 'þ':
			b.WriteString("th")
		default:
			if r <= unicode.MaxASCII {
				b.WriteRune(r)
			}
		}
	}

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
