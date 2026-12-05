package ir

import (
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestParsedNamedTuplePreservesFieldOrder(t *testing.T) {
	const input = "Row = type (id: Token, count: Count)\nOrdinal: type (Count, Token)\n"
	module, err := parse.Module(source.NewSource([]byte(input), "main.tup"), ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	program, invalid := BuildIndexedProgram([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{})
	for i, name := range []string{"Token", "Count"} {
		id := DeclID(10 + i)
		program.Declarations = append(program.Declarations, Declaration{ID: id, Name: name, Kind: DeclType, Scope: 1, Origin: testOrigin()})
		program.Types = append(program.Types, Type{ID: TypeID(id), Name: name, Kind: TypeNominal, Declaration: id, HomeModule: 1, Origin: testOrigin()})
	}
	installed, report := CompileParsedModuleTypeDeclarations(&program, module, 1, 1, program.SourceFiles, 12, nil)
	if len(invalid) != 0 || !installed || len(report.Diagnostics) != 0 || !program.Valid() {
		t.Fatalf("invalid tuple fixture: %+v\n%s", report, program.Dump())
	}
	row, _ := program.Types.Find(13)
	ordinal, _ := program.Types.Find(14)
	if row.Kind != TypeTuple || !slices.Equal(row.Elements, []TypeID{10, 11}) || !slices.Equal(row.ElementNames, []string{"id", "count"}) || !strings.Contains(program.Dump(), `element_names=["id" "count"]`) {
		t.Fatalf("field labels must follow the member type order:\n%s", program.Dump())
	}
	const rhs = "(id: Token, count: Count)"
	start := uint32(strings.Index(input, rhs))
	if want := (Span{File: 1, Start: start, End: start + uint32(len(rhs))}); row.Origin.Primary != want {
		t.Errorf("tuple root span = %+v, want %+v", row.Origin.Primary, want)
	}
	if ordinal.Kind != TypeTuple || !slices.Equal(ordinal.Elements, []TypeID{11, 10}) || strings.Count(program.Dump(), " element_names=") != 1 {
		t.Fatalf("ordinal tuple should not acquire names:\n%s", program.Dump())
	}
	program.Aliases[0].Origin.Primary.End++
	if program.Valid() {
		t.Fatal("a declaration-derived tuple alias must retain its root's origin")
	}
	program.Types[2].Origin.Primary = ordinal.Origin.Primary
	program.Aliases[0].Origin.Primary = ordinal.Origin.Primary
	if program.Valid() {
		t.Fatal("matching spans on a different declaration do not prove root ownership")
	}
}

func TestParsedNamedTupleRejectsDuplicateFieldLabels(t *testing.T) {
	const input = "Row = type (id: Token, id: Token)\n"
	module, err := parse.Module(source.NewSource([]byte(input), "main.tup"), ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	program, _ := BuildIndexedProgram([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{})
	installed, report := CompileParsedModuleTypeDeclarations(&program, module, 1, 1, program.SourceFiles, 1, nil)
	if installed || len(report.Diagnostics) == 0 || report.Diagnostics[0].Code != "TUPLE_FIELD_NAMES_INVALID" || len(program.Types) != 0 || len(program.Declarations) != 0 {
		t.Fatalf("duplicate labels should diagnose without publishing the tuple:\n%s", program.Dump())
	}
	start := uint32(strings.LastIndex(input, "id:"))
	if want := (Span{File: 1, Start: start, End: start + 2}); report.Diagnostics[0].Origin.Primary != want {
		t.Fatalf("duplicate label diagnostic = %+v, want %+v", report.Diagnostics[0].Origin.Primary, want)
	}
}

func TestNamedTupleShapeRejectsInvalidLabels(t *testing.T) {
	for _, test := range []struct {
		kind  TypeKind
		names []string
	}{
		{TypeTuple, []string{"only"}},
		{TypeTuple, []string{"same", "same"}},
		{TypeTuple, []string{"valid", "not a field"}},
		{TypeTuple, []string{"valid", "Upper"}},
		{TypeTuple, []string{"valid", "if"}},
		{TypeUnion, []string{"left", "right"}},
	} {
		typ := Type{ID: 1, Kind: test.kind, Elements: []TypeID{2, 3}, ElementNames: test.names, Origin: testOrigin()}
		if typ.Valid() {
			t.Errorf("invalid labels accepted: %+v", typ)
		}
	}
}
