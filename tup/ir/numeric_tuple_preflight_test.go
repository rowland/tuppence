package ir

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
	"github.com/rowland/tuppence/tup/tok"
	"slices"
	"testing"
)

func TestNumericTuplePreflightExactProvenance(t *testing.T) {
	paths := []string{"main-a.tup", "main-b.tup"}
	texts := []string{"x = (0: 1)\ny = (0: [1])\n", "z = (9, 2: [1], 1: 3)\nw = (1: 4, 0: 5)\n"}
	program, report := buildModuleInlineImportFixture(t, paths, texts, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"})
	var got []Span
	for _, d := range report.Diagnostics {
		if d.Code == "NUMERIC_TUPLE_UNSUPPORTED" {
			got = append(got, d.Origin.Primary)
		}
	}
	var ids []FileID
	for _, path := range paths {
		for _, f := range program.SourceFiles {
			if f.Path == path {
				ids = append(ids, f.ID)
			}
		}
	}
	if len(ids) != 2 {
		t.Fatalf("files: %+v", program.SourceFiles)
	}
	want := []Span{{File: ids[0], Start: 5, End: 6}, {File: ids[0], Start: 16, End: 17}, {File: ids[1], Start: 8, End: 9}, {File: ids[1], Start: 27, End: 28}}
	if !slices.Equal(got, want) {
		t.Fatalf("got spans %+v, want %+v; diagnostics %+v", got, want, report.Diagnostics)
	}
}

func TestNumericTuplePreflightFallbackToTupleSpan(t *testing.T) {
	module := ast.NewModule("main")
	src := source.NewSource([]byte("x = (0: [1])"), "main-b.tup")
	if _, err := parse.Module(src, module); err != nil {
		t.Fatal(err)
	}
	walkParsedSyntax(module.TopLevelItems[0], func(node ast.Node) {
		if tuple, ok := node.(*ast.TupleLiteral); ok {
			tuple.SetPos(src, 4, 8)
			tuple.Members[0].Source = nil
		}
	})
	got := numericTuplePreflight(module, SourceFileTable{{ID: 1, Path: "main-a.tup"}, {ID: 2, Path: "main-b.tup"}})
	if len(got) != 1 || len(got[0]) != 1 || got[0][0].Origin.Primary != (Span{File: 2, Start: 4, End: 12}) {
		t.Fatalf("got %+v", got)
	}
}

func TestNumericTuplePreflightNilMember(t *testing.T) {
	module := ast.NewModule("main")
	// Parse normally, then emulate a malformed caller-built AST.
	src := source.NewSource([]byte("x = (0: 1)"), "main.tup")
	if _, err := parse.Module(src, module); err != nil {
		t.Fatal(err)
	}
	walkParsedSyntax(module.TopLevelItems[0], func(node ast.Node) {
		if tuple, ok := node.(*ast.TupleLiteral); ok {
			tuple.Members = append([]*ast.TupleMember{nil}, tuple.Members...)
		}
	})
	got := numericTuplePreflight(module, SourceFileTable{{ID: 1, Path: "main.tup"}})
	if len(got) != 1 || len(got[0]) != 1 || got[0][0].Origin.Primary != (Span{File: 1, Start: 5, End: 6}) {
		t.Fatalf("got %+v", got)
	}
}

func TestNumericTuplePreflightWithFailedTypeImport(t *testing.T) {
	text := "Bad = import(\"missing\").Thing\nx = (0: 1)\ny = (0: 3)\n"
	_, report := buildModuleInlineImportFixture(t, []string{"main.tup"}, []string{text}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"})
	var numeric []Diagnostic
	var other int
	for _, d := range report.Diagnostics {
		if d.Code == "NUMERIC_TUPLE_UNSUPPORTED" {
			numeric = append(numeric, d)
		} else {
			other++
		}
	}
	if other == 0 || len(numeric) != 2 || numeric[0].Origin.Primary.Start >= numeric[1].Origin.Primary.Start {
		t.Fatalf("expected import error and two ordered numeric tuple diagnostics, got %+v", report.Diagnostics)
	}
}

func TestNumericTuplePreflightSourceOrder(t *testing.T) {
	for _, text := range []string{
		"x = ((0: 1), 1: 2)\n",
		"x = (0: 1)\nf: fn() _ { (0: 2) }\n",
		"f: fn() _ { (0: 2) }\nx = (0: 1)\n",
		"Bad = import(\"missing\").Thing\nx = ((0: 1), 1: 2)\n",
	} {
		t.Run(text, func(t *testing.T) {
			_, report := buildModuleInlineImportFixture(t, []string{"main.tup"}, []string{text}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"})
			var offsets []uint32
			for _, d := range report.Diagnostics {
				if d.Code == "NUMERIC_TUPLE_UNSUPPORTED" {
					offsets = append(offsets, uint32(d.Origin.Primary.Start))
				}
			}
			if len(offsets) != 2 || offsets[0] >= offsets[1] {
				t.Fatalf("numeric diagnostics not in source order: %v (%+v)", offsets, report.Diagnostics)
			}
		})
	}
}

func TestPrivateNumericTupleDoesNotBlockExportedFunction(t *testing.T) {
	text := "x = (0: 1)\nf: fn() _ { 1 }\n"
	program, report := buildModuleInlineImportFixture(t, []string{"main.tup"}, []string{text}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"})
	if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "NUMERIC_TUPLE_UNSUPPORTED" {
		t.Fatalf("expected numeric tuple diagnostic: %+v", report.Diagnostics)
	}
	if len(program.Functions) != 1 {
		t.Fatalf("expected exported function published, got functions=%+v declarations=%+v", program.Functions, program.Declarations)
	}
}

func TestNumericTupleFunctionPublicationPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, text          string
		functions           int
		exportedDeclaration bool
	}{
		{"export declaration only", "bad: fn() _ { (0: 1) }\ngood: fn() _ { 1 }\n", 1, true},
		{"private function batch atomic", "bad = fn() _ { (0: 1) }\ngood: fn() _ { 1 }\n", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			program, report := buildModuleInlineImportFixture(t, []string{"main.tup"}, []string{tc.text}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"})
			if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "NUMERIC_TUPLE_UNSUPPORTED" || len(program.Functions) != tc.functions {
				t.Fatalf("unexpected diagnostics or functions: %+v %+v", report.Diagnostics, program.Functions)
			}
			found := false
			for _, decl := range program.Declarations {
				if decl.Name == "bad" && decl.Exported && decl.Kind == DeclFunction {
					found = true
				}
			}
			if found != tc.exportedDeclaration {
				t.Fatalf("bad export declaration = %v; declarations: %+v", found, program.Declarations)
			}
		})
	}
}

func TestNumericTuplePreflight(t *testing.T) {
	text := "f = fn() Int { x = (0: 1)\n 1 }"
	tokens, err := tok.Tokenize([]byte(text), "main.tup")
	if err != nil {
		t.Fatal(err)
	}
	decl, _, err := parse.FunctionDeclaration(tokens)
	if err != nil {
		t.Fatal(err)
	}
	module := ast.NewModule("main")
	module.AddTopLevelItem(decl)
	_, report, _ := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{}, map[ModuleID]*ast.Module{1: module}, nil)
	count := 0
	for _, d := range report.Diagnostics {
		if d.Code == "NUMERIC_TUPLE_UNSUPPORTED" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected one unsupported numeric tuple diagnostic: %v", report.Diagnostics)
	}
}
