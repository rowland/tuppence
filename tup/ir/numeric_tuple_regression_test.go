package ir

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
	"testing"
)

func TestNumericTuplePreflightTypedNilValue(t *testing.T) {
	module := ast.NewModule("main")
	src := source.NewSource([]byte("x = (0: 1)"), "main.tup")
	if _, err := parse.Module(src, module); err != nil {
		t.Fatal(err)
	}
	walkParsedSyntax(module.TopLevelItems[0], func(node ast.Node) {
		if tuple, ok := node.(*ast.TupleLiteral); ok {
			tuple.Source = nil
			tuple.Members[0].Source = nil
			var value *ast.TupleLiteral
			tuple.Members[0].Value = value
		}
	})
	got := numericTuplePreflight(module, SourceFileTable{{ID: 1, Path: "main.tup"}})
	if len(got) != 1 || len(got[0]) != 1 || got[0][0].Code != "NUMERIC_TUPLE_UNSUPPORTED" {
		t.Fatalf("got %+v", got)
	}
}

func TestNumericTuplePreflightSourcelessValueFallsBackToItem(t *testing.T) {
	module := ast.NewModule("main")
	src := source.NewSource([]byte("\nx = (0: 1)"), "main.tup")
	if _, err := parse.Module(src, module); err != nil {
		t.Fatal(err)
	}
	walkParsedSyntax(module.TopLevelItems[0], func(node ast.Node) {
		if tuple, ok := node.(*ast.TupleLiteral); ok && len(tuple.Members) != 0 {
			tuple.Source = nil
			tuple.Members[0].Source = nil
			tuple.Members[0].Value = &ast.TupleLiteral{}
		}
	})
	module.TopLevelItems[0].(*ast.Assignment).SetPos(src, 2, 1)
	files := SourceFileTable{{ID: 1, Path: "main.tup"}}
	got := numericTuplePreflight(module, files)
	if len(got) != 1 || len(got[0]) != 1 || got[0][0].Origin.Primary != parsedFunctionOriginNode(module.TopLevelItems[0], files).Primary {
		t.Fatalf("got %+v", got)
	}
}

func TestExportNumericTupleReportsOwnSignatureError(t *testing.T) {
	text := "bad: fn(x: Missing) _ { (0: 1) }\ngood: fn() _ { 1 }\n"
	program, report := buildModuleInlineImportFixture(t, []string{"main.tup"}, []string{text}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"})
	counts := map[string]int{}
	for _, d := range report.Diagnostics {
		counts[d.Code]++
	}
	if counts["TYPE_NOT_FOUND"] != 1 || counts["NUMERIC_TUPLE_UNSUPPORTED"] != 1 || len(report.Diagnostics) != 2 {
		t.Fatalf("diagnostics: %+v", report.Diagnostics)
	}
	var bad DeclID
	for _, decl := range program.Declarations {
		if decl.Name == "bad" && decl.Exported && decl.Kind == DeclFunction {
			bad = decl.ID
		}
	}
	if !bad.Valid() || len(program.Functions) != 1 || program.Functions[0].Declaration == bad {
		t.Fatalf("expected declaration-only bad and callable good: declarations=%+v functions=%+v", program.Declarations, program.Functions)
	}
}

func TestNumericTuplePreservesUnrelatedSignatureDiagnostics(t *testing.T) {
	for _, text := range []string{
		"g = fn(x: Missing) _ { 1 }\nh = fn() _ { (0: 1) }\n",
		"h = fn() _ { (0: 1) }\ng = fn(x: Missing) _ { 1 }\n",
	} {
		t.Run(text, func(t *testing.T) {
			program, report := buildModuleInlineImportFixture(t, []string{"main.tup"}, []string{text}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"})
			counts := map[string]int{}
			for _, d := range report.Diagnostics {
				counts[d.Code]++
			}
			if counts["TYPE_NOT_FOUND"] != 1 || counts["NUMERIC_TUPLE_UNSUPPORTED"] != 1 || len(report.Diagnostics) != 2 {
				t.Fatalf("diagnostics: %+v", report.Diagnostics)
			}
			if len(program.Functions) != 0 {
				t.Fatalf("non-atomic publication: %+v", program.Functions)
			}
		})
	}
}
