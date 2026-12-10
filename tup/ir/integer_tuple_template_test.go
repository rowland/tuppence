package ir

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func buildMalformedIntegerTuple(t *testing.T, mutate func(*ast.TupleLiteral)) (IndexedProgram, DiagnosticReport) {
	t.Helper()
	text := "pair: (0: 1, 1: 2)\n"
	src := source.NewSource([]byte(text), "lib.tup")
	module, err := parse.Module(src, ast.NewModule("lib"))
	if err != nil {
		t.Fatal(err)
	}
	walkParsedSyntax(module.TopLevelItems[0], func(node ast.Node) {
		if tuple, ok := node.(*ast.TupleLiteral); ok {
			mutate(tuple)
		}
	})
	p, report, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"lib.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "lib"}, PrologConfig{}, map[ModuleID]*ast.Module{1: module}, map[FileID]*source.Source{1: src})
	if len(invalid) != 0 {
		t.Fatalf("invalid files: %v", invalid)
	}
	return p, report
}

func TestMalformedCallerIntegerTupleDoesNotPublishTemplate(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*ast.TupleLiteral)
	}{
		{"gap", func(tuple *ast.TupleLiteral) { tuple.Members[1].NumericLabel = "2" }},
		{"duplicate", func(tuple *ast.TupleLiteral) { tuple.Members[1].NumericLabel = "00" }},
		{"oversized", func(tuple *ast.TupleLiteral) {
			tuple.Members[1].NumericLabel = "999999999999999999999999999999999999999999999999"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, report := buildMalformedIntegerTuple(t, tc.mutate)
			var numeric, unsupported int
			for _, diagnostic := range report.Diagnostics {
				switch diagnostic.Code {
				case "NUMERIC_TUPLE_UNSUPPORTED":
					numeric++
				case "EXPORTED_VALUE_INITIALIZER_UNSUPPORTED":
					unsupported++
				}
			}
			if numeric != 1 || unsupported != 1 || len(p.Declarations) != 1 || p.Declarations[0].IntegerTuple != nil || !p.Valid() {
				t.Fatalf("malformed tuple leaked an artifact: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
		})
	}
}

func TestUnsupportedNumericTupleContextsRemainDiagnosed(t *testing.T) {
	for _, tc := range []struct{ name, source string }{
		{"nested", "bad: (0: (0: 1))\n"},
		{"non-integer", "bad: (0: 1.5)\n"},
		{"private", "bad = (0: 1)\n"},
		{"function body", "bad: fn() _ { (0: 1) }\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, report := buildSelectiveFunctions(t, "lib", tc.source, "")
			numeric := 0
			for _, diagnostic := range report.Diagnostics {
				if diagnostic.Code == "NUMERIC_TUPLE_UNSUPPORTED" {
					numeric++
				}
			}
			if numeric == 0 || slices.ContainsFunc(p.Declarations, func(decl Declaration) bool { return decl.IntegerTuple != nil }) {
				t.Fatalf("unsupported tuple context was accepted: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
		})
	}
}

func TestExportedIntegerTupleTemplateIsReusableThroughSelection(t *testing.T) {
	consumer := "(pick: pair) = import(\"lib\")\nuse = fn() _ { pick }\n"
	p, report := buildSelectiveFunctions(t, "lib", "pair: (1: 20, 0: 10)\n", consumer)
	if len(report.Diagnostics) != 0 || len(p.ImportAliases) != 1 || len(p.Expressions) != 1 || !p.Valid() {
		t.Fatalf("tuple template selection was not reusable: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	index := slices.IndexFunc(p.Declarations, func(decl Declaration) bool { return decl.IntegerTuple != nil })
	if index < 0 || p.ImportAliases[0].Declaration != p.Declarations[index].ID || p.Expressions[0].Declaration != p.Declarations[index].ID {
		t.Fatalf("selection/reference lost tuple declaration identity: %s", p.Dump())
	}
}

func TestDuplicateExportedIntegerTupleIsNotClassifiedAsPublished(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "pair: (0: 1)\npair: (0: 2)\n", "")
	var numeric, duplicate int
	for _, diagnostic := range report.Diagnostics {
		switch diagnostic.Code {
		case "NUMERIC_TUPLE_UNSUPPORTED":
			numeric++
		case "EXPORTED_VALUE_NAME_DUPLICATE":
			duplicate++
		}
	}
	if numeric != 2 || duplicate != 2 || slices.ContainsFunc(p.Declarations, func(decl Declaration) bool { return decl.IntegerTuple != nil }) {
		t.Fatalf("unpublished duplicate suppressed diagnostics: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
}

func TestIntegerTupleTemplateMutationInvalidatesSnapshot(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "pair: (1: 0x2a, 0: 1_000)\n", "")
	if len(report.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(p.Dump())
	}
	for _, tc := range []struct {
		name string
		edit func(*IntegerTupleTemplate)
	}{
		{"label", func(tuple *IntegerTupleTemplate) { tuple.SourceMembers[0].Label = "0" }},
		{"slot", func(tuple *IntegerTupleTemplate) { tuple.SourceMembers[0].Slot = 0 }},
		{"logical order", func(tuple *IntegerTupleTemplate) { tuple.LogicalSlots[0] = 0 }},
		{"literal spelling", func(tuple *IntegerTupleTemplate) { tuple.SourceMembers[0].Literal.Text = "43" }},
		{"literal magnitude", func(tuple *IntegerTupleTemplate) { tuple.SourceMembers[0].Literal.Magnitude = []byte{43} }},
		{"literal origin", func(tuple *IntegerTupleTemplate) { tuple.SourceMembers[0].Literal.Origin.Primary.Start++ }},
		{"literal origin derived", func(tuple *IntegerTupleTemplate) { tuple.SourceMembers[0].Literal.Origin.DerivedFrom = []OriginID{0} }},
		{"member origin", func(tuple *IntegerTupleTemplate) { tuple.SourceMembers[0].Origin.Primary.Start++ }},
		{"tuple origin", func(tuple *IntegerTupleTemplate) { tuple.Origin.Primary.End-- }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			forged := p
			forged.Declarations = slices.Clone(p.Declarations)
			original := p.Declarations[0].IntegerTuple
			clone := *original
			clone.SourceMembers = slices.Clone(original.SourceMembers)
			clone.LogicalSlots = slices.Clone(original.LogicalSlots)
			for i := range clone.SourceMembers {
				clone.SourceMembers[i].Literal.Magnitude = bytes.Clone(original.SourceMembers[i].Literal.Magnitude)
			}
			forged.Declarations[0].IntegerTuple = &clone
			tc.edit(&clone)
			if forged.Valid() {
				t.Fatal("forged tuple snapshot was accepted")
			}
		})
	}
	t.Run("declaration origin coincides with tuple", func(t *testing.T) {
		forged := p
		forged.Declarations = slices.Clone(p.Declarations)
		forged.Declarations[0].Origin = forged.Declarations[0].IntegerTuple.Origin
		if forged.Valid() {
			t.Fatal("forged declaration origin coinciding with tuple was accepted")
		}
	})
}

func TestParsedExportedIntegerTupleSpellingProvenanceAndDump(t *testing.T) {
	const source = "pair: (0: 7, 0_1: 0b1_001)\n"
	p, report := buildSelectiveFunctions(t, "lib", source, "")
	if len(report.Diagnostics) != 0 || len(p.Declarations) != 1 || p.Declarations[0].IntegerTuple == nil || !p.Valid() {
		t.Fatalf("spelled tuple was not published: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	tuple := p.Declarations[0].IntegerTuple
	if tuple.SourceMembers[1].Label != "0_1" || tuple.SourceMembers[1].Literal.Text != "0b1_001" {
		t.Fatalf("exact spellings were not retained: %#v", tuple.SourceMembers[1])
	}
	if tuple.SourceMembers[1].Origin.Primary != (Span{File: 1, Start: 13, End: 16}) || tuple.SourceMembers[1].Literal.Origin.Primary != (Span{File: 1, Start: 18, End: 25}) {
		t.Fatalf("member/literal origins = %#v", tuple.SourceMembers[1])
	}
	dump := p.Dump()
	if dump != p.Dump() ||
		!strings.Contains(dump, `integer_tuple origin_file=1 origin_start=7 origin_end=25 source=[`) ||
		!strings.Contains(dump, `{slot=1 label="0_1" member_origin_file=1 member_origin_start=13 member_origin_end=16 literal="0b1_001" sign=1 base=2 magnitude=09 literal_origin_file=1 literal_origin_start=18 literal_origin_end=25}`) ||
		!strings.Contains(dump, `logical=[0:0,1:1]`) {
		t.Fatalf("tuple dump was not deterministic/complete:\n%s", dump)
	}
}

func TestParsedExportedIntegerTuplePositionalPrefix(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "pair: (7, 1: 9)\n", "")
	if len(report.Diagnostics) != 0 || len(p.Declarations) != 1 || p.Declarations[0].IntegerTuple == nil || !p.Valid() {
		t.Fatalf("positional prefix was not published: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	tuple := p.Declarations[0].IntegerTuple
	if len(tuple.SourceMembers) != 2 || tuple.SourceMembers[0].Label != "" || tuple.SourceMembers[0].Slot != 0 || !slices.Equal(tuple.LogicalSlots, []uint32{0, 1}) {
		t.Fatalf("positional source spelling/slots = %#v", tuple)
	}
}

func TestParsedExportedIntegerTupleTemplate(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "pair: (1: 0x2a, 0: 1_000)\n", "")
	if len(report.Diagnostics) != 0 || len(p.Declarations) != 1 || !p.Valid() {
		t.Fatalf("tuple template was not published: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	decl := p.Declarations[0]
	if decl.IntegerTuple == nil || len(decl.IntegerTuple.SourceMembers) != 2 || !slices.Equal(decl.IntegerTuple.LogicalSlots, []uint32{1, 0}) {
		t.Fatalf("tuple source/logical order was not preserved: %#v", decl.IntegerTuple)
	}
	first, second := decl.IntegerTuple.SourceMembers[0], decl.IntegerTuple.SourceMembers[1]
	if first.Label != "1" || first.Slot != 1 || first.Literal.Text != "0x2a" || first.Literal.Base != 16 || !bytes.Equal(first.Literal.Magnitude, []byte{0x2a}) {
		t.Fatalf("first source member = %#v", first)
	}
	if second.Label != "0" || second.Slot != 0 || second.Literal.Text != "1_000" || second.Literal.Base != 10 || !bytes.Equal(second.Literal.Magnitude, []byte{0x03, 0xe8}) {
		t.Fatalf("second source member = %#v", second)
	}
	if len(p.Types) != 0 || len(p.Constructors) != 0 || len(p.Bindings) != 0 || len(p.Expressions) != 0 {
		t.Fatalf("untyped template created runtime/type records: %s", p.Dump())
	}
}
