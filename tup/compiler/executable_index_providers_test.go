package compiler

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/ir"
)

const indexProviderSource = `Octet: type(internal.U8)
Buffer: type([]Octet)
Word: type(internal.I64)
Word.new[Word, Octet]: fn(value: Octet) Word { internal.widen(value.0) }
read = fn(buf: Buffer, pos: Word) !Octet { internal.index(buf.0, pos.0) }
expand = fn(o: Octet) Word { Word(o) }`

func indexProviderFixture(t *testing.T, source string) (*executableLowerer, ir.Function, ir.Function) {
	t.Helper()
	index, conversion := "read", "expand"
	if source == "" {
		source = "main = fn() Int { 0 }"
		index, conversion = "index", "int"
	}
	target := fixture(t, map[string]string{"app.tup": source})
	if index == "index" {
		target.PrologPaths = []string{DefaultProlog}
		target.PrologExclusions = target.PrologPaths
	}
	g, err := Load(target)
	if err != nil {
		t.Fatal(err)
	}
	p, d, err := g.Check()
	if err != nil || len(d.Diagnostics) > 0 || !p.Valid() {
		t.Fatal(err, d.Formatted)
	}
	var ix, cv ir.Function
	for _, f := range p.Functions {
		decl, _ := p.Declarations.Find(f.Declaration)
		if decl.Name == index && len(f.Parameters) == 2 && p.IntrinsicStorage(f.Parameters[0].Type) == ir.StorageBytes {
			ix = f
		}
		if decl.Name == conversion && len(f.Parameters) == 1 && p.IntrinsicStorage(f.Parameters[0].Type) == ir.StorageU8 {
			cv = f
		}
	}
	if ix.ID == 0 || cv.ID == 0 {
		t.Fatal("missing provider declarations")
	}
	return &executableLowerer{p: p, graph: g}, ix, cv
}

func (l *executableLowerer) indexProviders(index, conversion ir.FunctionID, collection, integer, payload ir.TypeID) bool {
	return l.indexProvider(index, collection, integer, payload) && l.wideningProvider(conversion, integer, payload)
}

func TestIndexProviders(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		want         bool
	}{
		{"core", "", true},
		{"renamed", indexProviderSource, true},
		{"explicit constructor", strings.Replace(indexProviderSource, "Word(o)", "Word.new(o)", 1), true},
		{"different byte identity", strings.Replace(indexProviderSource, "Buffer: type([]Octet)", "Other: type(internal.U8)\nBuffer: type([]Other)", 1), false},
		{"different result identity", strings.Replace(indexProviderSource, "!Octet", "!Other", 1) + "\nOther: type(internal.U8)", false},
		{"index stub", strings.Replace(indexProviderSource, "internal.index(buf.0, pos.0)", "Octet(0)", 1), false},
		{"conversion stub", strings.Replace(indexProviderSource, "Word(o)", "Word(0)", 1), false},
		{"constructor stub", strings.Replace(indexProviderSource, "internal.widen(value.0)", "Word(0)", 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, ix, cv := indexProviderFixture(t, tc.source)
			if got := l.indexProviders(ix.ID, cv.ID, ix.Parameters[0].Type, cv.Result, cv.Parameters[0].Type); got != tc.want {
				t.Fatalf("indexProviders = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestIndexProvidersSwappedSource(t *testing.T) {
	l, ix, cv := indexProviderFixture(t, indexProviderSource)
	call := l.declaration(ix).Body.Body.Expression.(*ast.FunctionCall)
	args := call.Arguments.Args.Args
	args[0], args[1] = args[1], args[0]
	if l.indexProviders(ix.ID, cv.ID, ix.Parameters[0].Type, cv.Result, cv.Parameters[0].Type) {
		t.Fatal("accepted swapped source operands with intact intrinsic evidence")
	}
}

func TestIndexProvidersForged(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*ir.IntrinsicCall, *ir.IntrinsicCall, *ir.BodyOperation)
	}{
		{"swapped operands", func(i, w *ir.IntrinsicCall, op *ir.BodyOperation) { i.Operands = [3]int{1, 0} }},
		{"unchecked", func(i, w *ir.IntrinsicCall, op *ir.BodyOperation) { i.Signature.Checked = false }},
		{"wrong source", func(i, w *ir.IntrinsicCall, op *ir.BodyOperation) { i.Origin.Primary.Start++ }},
		{"other operation", func(i, w *ir.IntrinsicCall, op *ir.BodyOperation) { op.Sizeof = 1 }},
		{"wrong argument source", func(i, w *ir.IntrinsicCall, op *ir.BodyOperation) { op.Uses[0].Origin.Start++ }},
		{"wrong widening source", func(i, w *ir.IntrinsicCall, op *ir.BodyOperation) { w.Origin = i.Origin }},
		{"wrong widening result", func(i, w *ir.IntrinsicCall, op *ir.BodyOperation) { w.Signature.Result = ir.StorageU64 }},
		{"wrong widening", func(i, w *ir.IntrinsicCall, op *ir.BodyOperation) { w.Signature.Inputs[0] = ir.StorageI8 }},
		{"wrong owner", func(i, w *ir.IntrinsicCall, op *ir.BodyOperation) { w.Owner = i.Owner }},
		{"wrong parameter", func(i, w *ir.IntrinsicCall, op *ir.BodyOperation) { op.Uses[0].Parameter = 0 }},
		{"wrong constructor", func(i, w *ir.IntrinsicCall, op *ir.BodyOperation) { op.Plan.Function = i.Owner }},
		{"adapted", func(i, w *ir.IntrinsicCall, op *ir.BodyOperation) { op.Plan.Arguments[0].Adaptation = ir.AdaptCast }},
		{"wrong result", func(i, w *ir.IntrinsicCall, op *ir.BodyOperation) { op.Result = op.Plan.Arguments[0].Source.Type }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, ix, cv := indexProviderFixture(t, indexProviderSource)
			var index, widen *ir.IntrinsicCall
			for j, c := range l.p.Intrinsics {
				if c.Owner == ix.ID {
					index = &l.p.Intrinsics[j]
				} else {
					widen = &l.p.Intrinsics[j]
				}
			}
			tc.edit(index, widen, &cv.StraightLine.Operations[0])
			if l.indexProviders(ix.ID, cv.ID, ix.Parameters[0].Type, cv.Result, cv.Parameters[0].Type) {
				t.Fatal("accepted forged provider")
			}
		})
	}
}
