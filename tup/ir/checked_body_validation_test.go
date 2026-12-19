package ir

import (
	"os"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

const checkedBodySource = `Word = type(internal.I64)
get = fx(n: Word) Word { n }
run = fx() Word {
 abc = 1
 get(abc)
}`

func TestCheckedBodyHeadVisibility(t *testing.T) {
	t.Run("earlier local", func(t *testing.T) {
		p := buildParsedSignatureTestProgram(t, checkedBodySource)
		if !p.Valid() || p.Functions[1].StraightLine == nil {
			t.Fatal("invalid control")
		}
		p.Functions[1].StraightLine.Operations[0].Name = "get"
		p.Functions[1].StraightLine.Operations[1].Uses[0].Name = "get"
		if p.Valid() {
			t.Fatal("accepted shadowed get")
		}
	})
	t.Run("parameter", func(t *testing.T) {
		p := buildParsedSignatureTestProgram(t, `Word = type(internal.I64)
get = fx() Word { 1 }
run = fx(abc: Word) Word { get() }`)
		if !p.Valid() || p.Functions[1].StraightLine == nil {
			t.Fatal("invalid control")
		}
		p.Functions[1].Parameters[0].Name = "get"
		if p.Valid() {
			t.Fatal("accepted shadowing parameter")
		}
	})
	t.Run("qualifier not member", func(t *testing.T) {
		p, _ := buildSelectiveFunctions(t, "lib", `Word: type(internal.I64)
get: fx() Word { 1 }`, `lib = import("lib")
Word = type(internal.I64)
run = fx() _ {
 get = 1
 lib.get()
 put(get)
}
put = fx(n: Word) Word { n }`)
		b := p.Functions[1].StraightLine
		if b == nil {
			t.Fatal("local member spelling hid qualified call")
		}
		b.Operations[0].Name = "lib"
		b.Operations[2].Uses[0].Name = "lib"
		if p.Valid() {
			t.Fatal("accepted shadowed qualifier")
		}
	})
	t.Run("later local", func(t *testing.T) {
		p := buildParsedSignatureTestProgram(t, `Word = type(internal.I64)
get = fx() Word { 1 }
put = fx(n: Word) Word { n }
run = fx() Word {
 get()
 get = 1
 put(get)
}`)
		if !p.Valid() || p.Functions[2].StraightLine == nil {
			t.Fatal("later local hid earlier call")
		}
	})
}

func TestCheckedBodyMalformedDefinition(t *testing.T) {
	m, err := parse.Module(source.NewSource([]byte(checkedBodySource), "main.tup"), ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	stmt := m.TopLevelItems[2].(*ast.FunctionDeclaration).Body.Body.Statements[0].(*ast.Assignment)
	stmt.Left.(*ast.OrdinalAssignmentLHS).Identifiers[0].Length--
	p, report, invalid := BuildIndexedProgramWithParsedModulesReport(
		[]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{},
		map[ModuleID]*ast.Module{1: m}, nil,
	)
	if len(invalid) != 0 || len(report.Diagnostics) != 0 || len(p.Functions) != 3 || len(p.Calls) != 1 || !p.Valid() || p.Functions[1].StraightLine != nil {
		t.Fatalf("malformed body publication: %v %v\n%s", invalid, report.Formatted, p.Dump())
	}
}

func TestCheckedBodyObserveTypedNil(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, checkedBodySource)
	for name, node := range map[string]ast.Node{
		"assignment": (*ast.Assignment)(nil),
		"lhs":        &ast.Assignment{Left: (*ast.OrdinalAssignmentLHS)(nil)},
		"call":       (*ast.FunctionCall)(nil),
	} {
		t.Run(name, func(t *testing.T) {
			var b CheckedBody
			b.observe(&p, p.Functions[1], node, 0, false, nil)
			if !b.Unsupported.Valid() || len(b.Operations) != 0 {
				t.Fatal("accepted typed nil")
			}
		})
	}
}

func TestCheckedBodyCorruption(t *testing.T) {
	data, err := os.ReadFile("testdata/input/success/checked_body.tup")
	if err != nil {
		t.Fatal(err)
	}
	for name, corrupt := range map[string]func(*CheckedBody){
		"owner":     func(b *CheckedBody) { b.Owner = 1 },
		"scope":     func(b *CheckedBody) { b.Scope++ },
		"drop":      func(b *CheckedBody) { b.Operations = b.Operations[1:] },
		"duplicate": func(b *CheckedBody) { b.Operations[2] = b.Operations[0] },
		"reorder":   func(b *CheckedBody) { ops := b.Operations; ops[0], ops[1] = ops[1], ops[0] },
		"terminal":  func(b *CheckedBody) { b.Result = 3 },
		"partial":   func(b *CheckedBody) { b.Unsupported = b.Operations[0].Origin },
		"call":      func(b *CheckedBody) { b.Operations[4].Call = b.Operations[2].Call },
		"same value links": func(b *CheckedBody) {
			u := b.Operations[4].Uses
			u[0].Definition, u[1].Definition = u[1].Definition, u[0].Definition
		},
		"parameter":         func(b *CheckedBody) { b.Operations[2].Uses[0].Parameter = 2 },
		"use origin":        func(b *CheckedBody) { b.Operations[4].Uses[1].Origin = b.Operations[2].Uses[1].Origin },
		"definition origin": func(b *CheckedBody) { b.Operations[1].Definition = b.Operations[3].Definition },
		"stale sign":        func(b *CheckedBody) { b.Operations[1].Integer.LiteralNegated = false },
		"stale inline plan": func(b *CheckedBody) {
			l := b.Operations[2].Plan.Arguments[2].Source.IntegerLiteral
			l.Text, l.Magnitude = "43", []byte{43}
		},
		"stale initializer": func(b *CheckedBody) {
			l := b.Operations[1].Integer.IntegerLiteral
			l.Text = "18"
			l.Magnitude = []byte{18}
		},
		"effect":      func(b *CheckedBody) { b.Operations[4].Effect = EffectPure },
		"result":      func(b *CheckedBody) { b.Operations[4].Result = 0 },
		"callee":      func(b *CheckedBody) { b.Operations[4].Plan.Function = 1 },
		"adaptation":  func(b *CheckedBody) { b.Operations[4].Plan.Arguments[0].Storage = StorageI8 },
		"missing use": func(b *CheckedBody) { b.Operations[4].Uses = nil },
	} {
		t.Run(name, func(t *testing.T) {
			p := buildParsedSignatureTestProgram(t, string(data))
			if !p.Valid() {
				t.Fatal("invalid control")
			}
			corrupt(p.Functions[2].StraightLine)
			if p.Valid() {
				t.Error("accepted corrupt body")
			}
		})
	}
}
