package compiler

import (
	"github.com/rowland/tuppence/tup/ir"
	"os"
	"testing"
)

func TestTupleTemplate(t *testing.T) {
	p, d := checkSource(t, `Pair[a: Add, b]: type(first: a, second: b, extra: Word)
Box[a] = type(a)
Add[x] = contract(
 add[x] = fn(x,x) x
)`)
	if len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	id, _ := p.ResolveTypeName(ir.ScopeID(p.PrimaryModule), "Pair")
	typ, ok := p.Types.Find(id)
	if !ok || typ.Template == nil || len(typ.Template.Parameters) != 2 || len(typ.Template.Fields) != 3 || typ.DefaultConstructor.Valid() {
		t.Fatal(p.Dump())
	}
	a, _ := p.Types.Find(typ.Template.Parameters[0])
	if a.Declaration != typ.Declaration || a.Kind != ir.TypeGenericParameter || len(typ.Template.Requirements) != 1 || typ.Template.Fields[0].Type != a.ID {
		t.Fatal(p.Dump())
	}
	for i, t1 := range p.Types {
		if t1.Kind == ir.TypeGenericParameter && t1.Name == "a" && t1.Declaration != a.Declaration {
			p.Types[i].Declaration = a.Declaration
			if p.Valid() {
				t.Fatal("foreign owner")
			}
			return
		}
	}
	t.Fatal("missing Box binder")
}
func TestTupleTemplateErrors(t *testing.T) {
	for _, tc := range []struct{ src, code string }{{"Box[a,a] = type(a)", "TUPLE_PARAMETER_DUPLICATE"}, {"Box[a] = type(b)", "TUPLE_FIELD_TYPE"}, {"Box[a: Missing] = type(a)", "TUPLE_BOUND"}, {"Box[a] = type(x: a, x: a)", "TUPLE_FIELD_NAMES_INVALID"}} {
		p, d := checkSource(t, tc.src)
		if !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code {
			t.Error(tc, d.Formatted)
		}
	}
}
func TestTupleApplication(t *testing.T) {
	p, d := checkSource(t, `Range[a]: type(lo: a, hi: a)
Alias = Word
low[b]: fn(r: Range[b]) b { r.lo }
get = fn(r: Range[Word]) Word { r.hi }
same = fn(r: Range[Alias]) Range[Word] { r }
Pair[a] = type(lo: a, hi: a)
other = fn(r: Pair[Word]) Word { r.lo }`)
	if len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	ids := map[string]ir.TypeID{}
	for _, f := range p.Functions {
		decl, _ := p.Declarations.Find(f.Declaration)
		if len(f.Parameters) == 0 {
			continue
		}
		id := f.Parameters[0].Type
		ids[decl.Name] = id
		typ, _ := p.Types.Find(id)
		switch decl.Name {
		case "get", "low", "other":
			if typ.Kind != ir.TypeTuple || len(typ.Elements) != 2 || typ.Elements[0] != f.Result || typ.Elements[1] != f.Result || typ.ElementNames[1] != "hi" {
				t.Fatal(p.Dump())
			}
		case "same":
			if id != f.Result {
				t.Fatal(p.Dump())
			}
		}
	}
	if ids["get"] == 0 || ids["low"] == 0 || ids["other"] == 0 || ids["get"] != ids["same"] || ids["low"] == ids["get"] || ids["other"] == ids["get"] {
		t.Fatal(p.Dump())
	}
	for i := range p.Types {
		if p.Types[i].ID == ids["get"] {
			p.Types[i].Elements[0] = ids["other"]
			if p.Valid() {
				t.Fatal("accepted corrupt substitution")
			}
		}
	}
}
func TestTupleArity(t *testing.T) {
	for _, arg := range []string{"Box", "Box[Word,Word]", "Word[Word]"} {
		p, d := checkSource(t, "Box[x] = type(x)\nuse = fn(x: "+arg+") Word { x.0 }")
		if len(d.Diagnostics) != 1 || !p.Valid() || d.Diagnostics[0].Code != "TYPE_ARGUMENTS" {
			t.Error(arg, d.Formatted)
		}
	}
}
func TestCoreRange(t *testing.T) {
	src, err := os.ReadFile("../../lib/core-range.tup")
	if err != nil {
		t.Fatal(err)
	}
	p, d := checkSource(t, "Bool = Flag\n"+string(src))
	if len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	for _, f := range p.Functions {
		decl, _ := p.Declarations.Find(f.Declaration)
		if decl.Name != "include?" {
			continue
		}
		if len(f.Parameters) != 2 || len(f.Requirements) != 2 || len(f.FieldRequirements) != 0 {
			t.Fatal(p.Dump())
		}
		r, _ := p.Types.Find(f.Parameters[0].Type)
		for i, op := range []string{"gte?", "lte?"} {
			req := f.Requirements[i]
			if req.Name != op || req.Result != f.Result || len(req.Parameters) != 2 || req.Parameters[0] != f.Parameters[1].Type || req.Parameters[1] != r.Elements[i] {
				t.Fatal(p.Dump())
			}
		}
		return
	}
	t.Fatal("missing include?")
}
func TestTupleProjection(t *testing.T) {
	for _, tc := range []struct{ expr, code string }{{"r.hi", ""}, {"r.0", ""}, {"r.none", "TUPLE_FIELD_UNKNOWN"}, {"r.2", "TUPLE_FIELD_UNKNOWN"}, {"r.lo", "TUPLE_FIELD_RESULT"}} {
		result := "b"
		if tc.code == "TUPLE_FIELD_RESULT" {
			result = "Word"
		}
		p, d := checkSource(t, "Range[a] = type(lo: a, hi: a)\nget[b] = fn(r: Range[b]) "+result+" { "+tc.expr+" }")
		if !p.Valid() || tc.code == "" && len(d.Diagnostics) > 0 || tc.code != "" && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code) {
			t.Error(tc, d.Formatted)
		}
	}
}
func TestTupleBounds(t *testing.T) {
	for _, provider := range []string{"", "add = fn(x: Word, y: Word) Word { x }"} {
		p, d := checkSource(t, `Add[a] = contract(
 add[a] = fn(a,a) a
)
Box[a: Add] = type(value: a)
get = fn(b: Box[Word]) Word { b.value }
`+provider)
		if !p.Valid() || provider == "" && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "GENERIC_OPERATION_MISSING") || provider != "" && len(d.Diagnostics) > 0 {
			t.Error(provider, d.Formatted)
		}
	}
}
func TestTupleNested(t *testing.T) {
	p, d := checkSource(t, `Tree[a] = type(item: Box[a], children: []Tree[a])
Box[b] = type(value: b)
get = fn(r: Tree[Word]) Word { r.item.value }`)
	if len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	for _, f := range p.Functions {
		decl, _ := p.Declarations.Find(f.Declaration)
		if decl.Name != "get" {
			continue
		}
		tree, _ := p.Types.Find(f.Parameters[0].Type)
		box, _ := p.Types.Find(tree.Elements[0])
		a, _ := p.Types.Find(tree.Elements[1])
		if a.Element != tree.ID || box.Elements[0] != f.Result {
			t.Fatal(p.Dump())
		}
		return
	}
	t.Fatal("no nested application")
}
func TestTupleExpanding(t *testing.T) {
	p, d := checkSource(t, `Nest[a] = type(n: Nest[Box[a]])
Box[b] = type(value: b)
get = fn(r: Nest[Word]) Word { r.n }`)
	if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "TYPE_EXPANSION" || !p.Valid() {
		t.Fatal(d.Formatted)
	}
}
func TestTupleBindings(t *testing.T) {
	p, d := checkSource(t, `Bool = Flag
Range[a] = type(lo: a, hi: a)
Pair[a] = type(lo: a, hi: a)
low[b] = fn(r: Range[b]) b { r.lo }
include?[b] = fn(r: Range[b], v: b) Bool { v >= r.lo && v <= r.hi }
use = fn(x: Range[Word], y: Pair[Word], z: Word, w: Half) Word { z }
gte? = fn(x: Word, y: Word) Bool { true }
lte? = fn(x: Word, y: Word) Bool { false }`)
	if len(d.Diagnostics) > 0 || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	funcs := map[string]ir.Function{}
	for _, f := range p.Functions {
		decl, _ := p.Declarations.Find(f.Declaration)
		funcs[decl.Name] = f
	}
	u := funcs["use"]
	call := ir.CallExpr{ID: 1, Scope: ir.ScopeID(p.PrimaryModule), Name: "low", Origin: u.Origin, Arguments: []ir.CallArgument{{Type: u.Parameters[0].Type}}}
	b, ok := p.BindGenericCallArguments(call, funcs["low"].ID)
	if !ok || b.Deferred || b.TypeArguments[0] != u.Parameters[2].Type {
		t.Fatal(b, ok)
	}
	call.Name = "include?"
	call.Arguments = append(call.Arguments, ir.CallArgument{Type: u.Parameters[2].Type})
	r := p.FindCallCandidatesWithResolution(call)
	if len(r.OperationEvidence) != 2 {
		t.Fatal(r)
	}
	for _, pair := range [][2]int{{1, 2}, {0, 3}} {
		call.Arguments[0].Type = u.Parameters[pair[0]].Type
		call.Arguments[1].Type = u.Parameters[pair[1]].Type
		if _, ok := p.BindGenericCallArguments(call, funcs["include?"].ID); ok {
			t.Error(pair)
		}
	}
}
func TestTupleConstructor(t *testing.T) {
	for _, tc := range []struct{ body, code string }{
		{"fn(x: Word) Range[Word] { Range[Word](x,x) }", ""},
		{"fn(x: Word) Range[Word] { Range(hi: x, lo: x) }", ""},
		{"fn(x: Word) Range[Word] { Range[Half](x,x) }", "TUPLE_CONSTRUCTOR_ARGUMENTS"},
		{"fn(x: Word) Range[Word] { Range[Word](x) }", "TUPLE_CONSTRUCTOR_ARGUMENTS"},
		{"fn(x: Word, y: Half) Range[Word] { Range(x,y) }", "TUPLE_CONSTRUCTOR_ARGUMENTS"},
		{"fn() Range[Small] { Range(10,20) }", ""},
		{"fn() Range[Small] { Range(10,999) }", "TUPLE_CONSTRUCTOR_ARGUMENTS"},
	} {
		p, d := checkSource(t, "Small = type(internal.I8)\nRange[a] = type(lo: a, hi: a)\nmake = "+tc.body)
		if !p.Valid() {
			t.Fatal(tc, p.Dump())
		}
		if tc.code != "" {
			if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code {
				t.Error(tc, d.Formatted)
			}
			continue
		}
		if len(d.Diagnostics) != 0 || len(p.Calls) != 1 {
			t.Error(tc, d.Formatted, len(p.Calls))
			continue
		}
		site := p.Calls[0]
		ids := p.FindCallCandidates(site)
		if len(ids) != 1 || len(site.SelectorTypes) != 0 {
			t.Error(tc, ids)
			continue
		}
		f, _ := p.Functions.Find(ids[0])
		typ, _ := p.Types.Find(f.Result)
		if !f.GeneratedConstructor || !typ.DefaultConstructor.Valid() || typ.Application == nil || len(f.Parameters) != 2 {
			t.Fatal(p.Dump())
		}
		if _, ok := p.ResolveCallPlan(site, f.ID); !ok {
			t.Error("no plan", tc)
		}
	}
}
func TestStandaloneTupleConstructor(t *testing.T) {
	for _, expr := range []string{"Range(10,20)", "Range(10,x)", "Range(x,x)", "Range[Word](10,20)"} {
		p, d := checkSource(t, "Range[a] = type(lo: a, hi: a)\nuse = fn(x: Word) Word {\n r = "+expr+"\n x\n}")
		if len(d.Diagnostics) > 0 || !p.Valid() || len(p.Calls) != 1 {
			t.Error(expr, d.Formatted, len(p.Calls))
			continue
		}
		typ, _ := p.Types.Find(p.Calls[0].Constructed)
		id, _ := p.ResolveTypeName(ir.ScopeID(p.PrimaryModule), "Word")
		if typ.Application == nil || typ.Application.Arguments[0] != id {
			t.Error(expr, typ)
		}
	}
}
func TestTupleOpenBound(t *testing.T) {
	for _, binder := range []string{"x", "x: Add"} {
		p, d := checkSource(t, `Add[t] = contract(
 add[t] = fn(t,t) t
)
Box[a: Add] = type(value: a)
get[`+binder+`] = fn(b: Box[x]) x { b.value }
`)
		if len(d.Diagnostics) > 0 || !p.Valid() || len(p.Functions) != 1 {
			t.Error(binder, d.Formatted)
			continue
		}
		f := p.Functions[0]
		if len(f.Requirements) != 1 || f.Requirements[0].Name != "add" || f.Requirements[0].Parameters[0] != f.Result {
			t.Error(binder, f.Requirements)
		}
	}
}
func TestTupleMissingComparison(t *testing.T) {
	src, err := os.ReadFile("../../lib/core-range.tup")
	if err != nil {
		t.Fatal(err)
	}
	p, d := checkSource(t, "Bool = Flag\n"+string(src)+"\nuse = fn(r: Range[Word], x: Word) Bool { include?(r, x) }\ngte? = fn(x: Word, y: Word) Bool { true }")
	if !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "GENERIC_OPERATION_MISSING" {
		t.Error(d.Formatted)
	}
}
