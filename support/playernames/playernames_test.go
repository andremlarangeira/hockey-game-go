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
		{"garcom   veterano", "garcom veterano"},
		{"Garçom Veterano", "garcom veterano"},
		{"João   Pedro", "joao pedro"},
		{"LÉO ARQUIVADO", "leo arquivado"},
		{"Jogador Removido", "jogador removido"},
		{"Straße", "strasse"},
	}

	for _, tc := range cases {
		if got := NormalizeName(tc.in); got != tc.want {
			t.Errorf("NormalizeName(%q) = %q, want %q", tc.in, got, tc.want)
		}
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
	}

	got := UniquePlayerMap(records)
	if got["andre"] != 10 {
		t.Errorf("andre = %d, want 10", got["andre"])
	}
	if got["garcom veterano"] != 11 {
		t.Errorf("garcom veterano = %d, want 11", got["garcom veterano"])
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
	if len(got) != 2 {
		t.Errorf("len(UniquePlayerMap) = %d, want 2 (%v)", len(got), got)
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
