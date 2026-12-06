package playernames

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeName(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"   \t\n  ", ""},
		{"André", "andre"},
		{"  ANDRE  ", "andre"},
		{"Andre\u0301", "andre"},
		{"garcom   veterano", "garcom veterano"},
		{"Garçom Veterano", "garcom veterano"},
		{"João   Pedro", "joao pedro"},
		{"LÉO ARQUIVADO", "leo arquivado"},
		{"Jogador Removido", "jogador removido"},
		{"Straße", "strasse"},
		{"カ\u3099", "ガ"},
	}

	for _, tc := range cases {
		if got := NormalizeName(tc.in); got != tc.want {
			t.Errorf("NormalizeName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestNormalizeNameStripsFormatCharsAndNormalizesNonLatinNFC(t *testing.T) {
	cases := []struct {
		name string
		a    string
		b    string
		want string
	}{
		{"zero-width space U+200B", "An\u200Ba", "Ana", "ana"},
		{"zero-width joiner U+200D", "An\u200Da", "Ana", "ana"},
		{"zero-width non-joiner U+200C", "An\u200Ca", "Ana", "ana"},
		{"soft hyphen U+00AD", "An\u00ADa", "Ana", "ana"},
		{"BOM U+FEFF", "\uFEFFAna", "Ana", "ana"},
		{"bidi controls U+202A-202E", "\u202AAn\u202Ea\u202C", "Ana", "ana"},
		{"cyrillic й NFC vs NFD", "\u0439", "\u0438\u0306", "й"},
		{"cyrillic Й uppercase vs NFD", "Й", "И\u0306", "й"},
		{"hangul 한 NFC vs NFD", "\uD55C", "\u1112\u1161\u11AB", "한"},
		{"mixed invisible + latin + non-latin NFD", "\uFEFFAndré \u200B\u0438\u0306 \u1112\u1161\u11AB", "andre й 한", "andre й 한"},
		{"only Cf chars collapses to empty", "\u200B\u200D\uFEFF\u00AD", "   ", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotA := NormalizeName(tc.a)
			gotB := NormalizeName(tc.b)
			if gotA != tc.want {
				t.Errorf("NormalizeName(%q) = %q, want %q", tc.a, gotA, tc.want)
			}
			if gotB != tc.want {
				t.Errorf("NormalizeName(%q) = %q, want %q", tc.b, gotB, tc.want)
			}
			if gotA != gotB {
				t.Errorf("mismatch between %q (%q) and %q (%q)", tc.a, gotA, tc.b, gotB)
			}
		})
	}
}

func TestNormalizeNameParity61Names(t *testing.T) {
	// 61-name table covering pt-BR, es/fr, Turkish, German, Nordic, Polish, Czech/Croatian/Maltese/Sami,
	// Catalan/special Latin, Vietnamese, Dutch Ĳ, ligatures, ordinals, Cyrillic, Greek, Arabic, CJK, and emoji/punctuation.
	// Latin names (52/61) match PHP Str::ascii(mb_strtolower(...)) 1:1 via portable-ascii mappings;
	// non-Latin/emoji names (9/61) intentionally retain lowercased original runes rather than stripping to "".
	cases := []struct {
		category string
		in       string
		wantGo   string
		phpASCII string
	}{
		// 1-8: pt-BR comuns
		{"pt-BR", "André Silva", "andre silva", "andre silva"},
		{"pt-BR", "João Pedro", "joao pedro", "joao pedro"},
		{"pt-BR", "Garçom Veterano", "garcom veterano", "garcom veterano"},
		{"pt-BR", "Léo Arquivado", "leo arquivado", "leo arquivado"},
		{"pt-BR", "São Paulo", "sao paulo", "sao paulo"},
		{"pt-BR", "Márcio Antônio", "marcio antonio", "marcio antonio"},
		{"pt-BR", "Cláudia Regina", "claudia regina", "claudia regina"},
		{"pt-BR", "Érica Conceição", "erica conceicao", "erica conceicao"},
		// 9-14: es/fr
		{"es/fr", "José Núñez", "jose nunez", "jose nunez"},
		{"es/fr", "Iñaki Peña", "inaki pena", "inaki pena"},
		{"es/fr", "François Côté", "francois cote", "francois cote"},
		{"es/fr", "Gaël Chloé", "gael chloe", "gael chloe"},
		{"es/fr", "Renée Noël", "renee noel", "renee noel"},
		{"es/fr", "Benoît Lefèvre", "benoit lefevre", "benoit lefevre"},
		// 15-19: turco
		{"turco", "Kılıç Arslan", "kilic arslan", "kilic arslan"},
		{"turco", "İstanbul Can", "istanbul can", "istanbul can"},
		{"turco", "İsmail Şahin", "ismail sahin", "ismail sahin"},
		{"turco", "Çağrı Yılmaz", "cagri yilmaz", "cagri yilmaz"},
		{"turco", "Gökhan Öztürk", "gokhan ozturk", "gokhan ozturk"},
		// 20-23: alemão
		{"alemão", "Straße Müller", "strasse muller", "strasse muller"},
		{"alemão", "GROẞE JÜRGEN", "grosse jurgen", "grosse jurgen"},
		{"alemão", "Björn Weiß", "bjorn weiss", "bjorn weiss"},
		{"alemão", "Käthe Schäfer", "kathe schafer", "kathe schafer"},
		// 24-30: nórdico
		{"nórdico", "Ægir Østergaard", "aegir ostergaard", "aegir ostergaard"},
		{"nórdico", "Søren Åkesson", "soren akesson", "soren akesson"},
		{"nórdico", "Þór Ðorsteinsson", "thor dorsteinsson", "thor dorsteinsson"},
		{"nórdico", "Håkon Løvland", "hakon lovland", "hakon lovland"},
		{"nórdico", "Æthelred Œdipus", "aethelred oedipus", "aethelred oedipus"},
		{"nórdico", "Ǽgir Ǿlaf", "aegir olaf", "aegir olaf"},
		{"nórdico", "Jón Þórsson", "jon thorsson", "jon thorsson"},
		// 31-35: polonês
		{"polonês", "Łukasz Żółć", "lukasz zolc", "lukasz zolc"},
		{"polonês", "Małgorzata Ćwik", "malgorzata cwik", "malgorzata cwik"},
		{"polonês", "Świętosław Źrebak", "swietoslaw zrebak", "swietoslaw zrebak"},
		{"polonês", "Paweł Wąsowicz", "pawel wasowicz", "pawel wasowicz"},
		{"polonês", "Zofia Śliwińska", "zofia sliwinska", "zofia sliwinska"},
		// 36-44: tcheco / croata / maltês / sami / latim especial
		{"tcheco", "Tomáš Dvořák", "tomas dvorak", "tomas dvorak"},
		{"tcheco", "Řehoř Šťastný", "rehor stastny", "rehor stastny"},
		{"tcheco", "Jiří Půlkrábek", "jiri pulkrabek", "jiri pulkrabek"},
		{"croata", "Đorđe Đoković", "dorde dokovic", "dorde dokovic"},
		{"croata", "ǈiljana ǋegoš", "ljiljana njegos", "ljiljana njegos"},
		{"maltês/sami", "Ħal Ŧor", "hal tor", "hal tor"},
		{"sami/groenl.", "Ŋilo ĸra", "nilo kra", "nilo kra"},
		{"latim esp.", "Ŀucas Ƒernando", "lucas fernando", "lucas fernando"},
		{"latim esp.", "ǲeni ſilva", "dzeni silva", "dzeni silva"},
		// 45-48: vietnamita
		{"vietnamita", "Nguyễn Văn Đức", "nguyen van duc", "nguyen van duc"},
		{"vietnamita", "Trần Thị Phượng", "tran thi phuong", "tran thi phuong"},
		{"vietnamita", "Phạm Hoàng Ở", "pham hoang o", "pham hoang o"},
		{"vietnamita", "Đặng Minh Hiếu", "dang minh hieu", "dang minh hieu"},
		// 49-52: holandês Ĳ / ligaduras / ordinais
		{"holandês Ĳ", "Ĳsbrand van Dĳk", "ijsbrand van dijk", "ijsbrand van dijk"},
		{"holandês Ĳ", "Johan Ĳzer", "johan ijzer", "johan ijzer"},
		{"ligaduras", "ﬁlip ﬂavio ﬀrank", "filip flavio ffrank", "filip flavio ffrank"},
		{"ordinais", "1º 2ª Júnior", "1o 2a junior", "1o 2a junior"},
		// 53-55: cirílico
		{"cirílico", "Дмитрий Орлов", "дмитрий орлов", "dmitrii orlov"},
		{"cirílico", "Александр Яшин", "александр яшин", "aleksandr iasin"},
		{"cirílico", "Евгений Женя", "евгений женя", "evgenii zenia"},
		// 56-57: grego
		{"grego", "Νίκος Παπαδόπουλος", "νίκος παπαδόπουλος", "nikos papadopoylos"},
		{"grego", "Γιώργος Αβραάμ", "γιώργος αβραάμ", "ghiwrghos avraam"},
		// 58: árabe
		{"árabe", "عمر محمد", "عمر محمد", "aamr mhmd"},
		// 59-60: CJK
		{"CJK", "田中 太郎", "田中 太郎", ""},
		{"CJK", "김철수", "김철수", ""},
		// 61: emoji / espaços / pontuação
		{"emoji/pontuação", "  Ana\t\n-Maria 🏒  ", "ana -maria 🏒", "ana -maria"},
	}

	if len(cases) != 61 {
		t.Fatalf("expected 61 parity cases, got %d", len(cases))
	}

	phpMatches := 0
	for i, tc := range cases {
		got := NormalizeName(tc.in)
		if got != tc.wantGo {
			t.Errorf("case %d (%s) NormalizeName(%q) = %q, want %q", i+1, tc.category, tc.in, got, tc.wantGo)
		}
		if got == tc.phpASCII {
			phpMatches++
		}
	}
	if phpMatches != 52 {
		t.Errorf("expected 52/61 exact PHP Str::ascii matches (all 52 Latin cases), got %d/61", phpMatches)
	}
}

func TestUniquePlayerMapExcludesAmbiguousBlankAndRemovedLabel(t *testing.T) {
	records := []PlayerRecord{
		{ID: 10, Name: "André"},
		{ID: 11, Name: "Garçom Veterano"},
		{ID: 12, Name: "Pedro"},
		{ID: 13, Name: "PEDRO"},
		{ID: 14, Name: "João Pedro"},
		{ID: 15, Name: "JOAO   PEDRO"},
		{ID: 16, Name: "Jogador Removido"},
		{ID: 17, Name: "   "},
		{ID: 18, Name: "田中 太郎"},
		{ID: 19, Name: "김철수"},
	}

	got := UniquePlayerMap(records)
	if got["andre"] != 10 {
		t.Errorf("andre = %d, want 10", got["andre"])
	}
	if got["garcom veterano"] != 11 {
		t.Errorf("garcom veterano = %d, want 11", got["garcom veterano"])
	}
	if got["田中 太郎"] != 18 {
		t.Errorf("田中 太郎 = %d, want 18", got["田中 太郎"])
	}
	if got["김철수"] != 19 {
		t.Errorf("김철수 = %d, want 19", got["김철수"])
	}
	if _, ok := got["pedro"]; ok {
		t.Errorf("expected ambiguous name pedro to be omitted, got %v", got["pedro"])
	}
	if _, ok := got["joao pedro"]; ok {
		t.Errorf("expected ambiguous name joao pedro to be omitted, got %v", got["joao pedro"])
	}
	if _, ok := got[RemovedPlayerNormalized]; ok {
		t.Errorf("expected sentinel %q to be omitted", RemovedPlayerNormalized)
	}
	if _, ok := got[""]; ok {
		t.Error("expected empty normalized name to be omitted")
	}
	if len(got) != 4 {
		t.Errorf("len(UniquePlayerMap) = %d, want 4 (%v)", len(got), got)
	}
}

func TestPlayernamesPackageHasNoLaravelImports(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Clean(e.Name()), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", e.Name(), err)
		}
		for _, imp := range file.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			if strings.HasPrefix(p, "go.laravel.com") || strings.HasPrefix(p, "app/models") || strings.HasPrefix(p, "app/tenancy") {
				t.Fatalf("%s imports forbidden package %q", e.Name(), p)
			}
		}
	}
}
