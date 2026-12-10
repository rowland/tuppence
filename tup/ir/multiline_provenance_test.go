package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/tok"
)

func TestMultilineInterpolationNumericTupleProvenance(t *testing.T) {
	paths := []string{"/app/main-a.tup", "/app/main-b.tup"}
	texts := []string{
		"a = ```\n    é \\n \\(1)\n      \\((\n        0: 17))\n    ```\n",
		"b = ```\n\tfirst \\((0: 23))\n\tsecond \\(\"nested \\((0: 31))\")\n\t```\n",
	}
	for i, text := range texts {
		tokens, err := tok.Tokenize([]byte(text), paths[i])
		if err != nil {
			t.Fatal(err)
		}
		src := tokens[0].File
		item, _, err := parse.TopLevelItem(tokens)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		{
			walkParsedSyntax(item, func(node ast.Node) {
				member, ok := node.(*ast.TupleMember)
				if !ok || member.NumericLabel == "" {
					return
				}
				count++
				if member.Source != src || member.StartOffset < 0 || int(member.StartOffset) >= len(text) || text[member.StartOffset] != '0' {
					t.Errorf("tuple member has wrong original source or byte position: %+v", member.BaseNode)
				}
			})
		}
		if count != []int{1, 2}[i] {
			t.Fatalf("got %d numeric members", count)
		}
	}
	p, report := buildModuleInlineImportFixture(t, paths, texts, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "/app/main"})
	want := map[Span]bool{}
	for i, needles := range [][]string{{"0: 17"}, {"0: 23", "0: 31"}} {
		var id FileID
		for _, file := range p.SourceFiles {
			if file.Path == paths[i] {
				id = file.ID
			}
		}
		if id == 0 {
			t.Fatalf("missing source file %s", paths[i])
		}
		for _, needle := range needles {
			off := strings.Index(texts[i], needle)
			if off < 0 {
				t.Fatal(needle)
			}
			want[Span{File: id, Start: uint32(off), End: uint32(off + 1)}] = true
		}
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
