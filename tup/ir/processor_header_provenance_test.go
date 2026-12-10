package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/tok"
)

func TestProcessorHeaderNumericTupleProvenance(t *testing.T) {
	paths := []string{"/app/main-a.tup", "/app/main-b.tup"}
	texts := []string{
		"# café\na = ```render((0: 1))\n  body\n  ```\n",
		"# λ\nb = ```render(wrap((1: 23, 0: 42)))\n  body\n  ```\n",
	}
	needles := [][]string{{"0: 1"}, {"1: 23", "0: 42"}}
	for i, text := range texts {
		tokens, err := tok.Tokenize([]byte(text), paths[i])
		if err != nil {
			t.Fatal(err)
		}
		item, _, err := parse.TopLevelItem(tokens)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		walkParsedSyntax(item, func(node ast.Node) {
			member, ok := node.(*ast.TupleMember)
			if !ok || member.NumericLabel == "" {
				return
			}
			if count >= len(needles[i]) {
				t.Errorf("%s: unexpected extra numeric member", paths[i])
				return
			}
			wantOffset := strings.Index(text, needles[i][count])
			count++
			if member.Source != tokens[0].File || int(member.StartOffset) != wantOffset {
				t.Errorf("%s member source/offset = %+v, want %d", paths[i], member.BaseNode, wantOffset)
			}
		})
		if count != len(needles[i]) {
			t.Fatalf("%s: got %d members", paths[i], count)
		}
	}
	p, report := buildModuleInlineImportFixture(t, paths, texts, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "/app/main"})
	want := map[Span]bool{}
	for i, path := range paths {
		var id FileID
		for _, file := range p.SourceFiles {
			if file.Path == path {
				id = file.ID
			}
		}
		if id == 0 {
			t.Fatalf("missing file %s", path)
		}
		off := strings.Index(texts[i], needles[i][0])
		want[Span{File: id, Start: uint32(off), End: uint32(off + 1)}] = true
	}
	for _, d := range report.Diagnostics {
		if d.Code == "NUMERIC_TUPLE_UNSUPPORTED" {
			if !want[d.Origin.Primary] {
				t.Errorf("unexpected span %+v; want %v", d.Origin.Primary, want)
			}
			delete(want, d.Origin.Primary)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing spans %v; diagnostics %+v", want, report.Diagnostics)
	}
}
