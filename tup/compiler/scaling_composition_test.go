package compiler

import (
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

// Select by definition, independently of the caller's lookup and import aliases.
func compositionFunctions(p ir.IndexedProgram, module, name string) []ir.Function {
	var matches []ir.Function
	for _, f := range p.Functions {
		d, _ := p.Declarations.Find(f.Declaration)
		if d.Name != name {
			continue
		}
		s, _ := p.Scopes.Find(d.Scope)
		m, _ := p.Modules.Find(s.Module)
		if m.Name == module {
			matches = append(matches, f)
		}
	}
	return matches
}

func compositionFunction(t *testing.T, p ir.IndexedProgram, module, name string) ir.Function {
	t.Helper()
	fs := compositionFunctions(p, module, name)
	if len(fs) != 1 {
		t.Fatalf("%s.%s: got %d definitions", module, name, len(fs))
	}
	return fs[0]
}

func compositionGeneric(t *testing.T, p ir.IndexedProgram, c ir.CallExpr, fn ir.Function, typ ir.TypeID) []ir.GenericOperationEvidence {
	t.Helper()
	r := p.FindCallCandidatesWithResolution(c)
	if !fn.Generic || !slices.Equal(r.Functions, []ir.FunctionID{fn.ID}) || len(r.GenericBindings) != 1 {
		t.Fatal(c.Name, r.Functions, r.GenericBindings)
	}
	b := r.GenericBindings[0]
	if b.Candidate != fn.ID || b.Deferred || !slices.Equal(b.TypeArguments, []ir.TypeID{typ}) {
		t.Fatal(c.Name, b)
	}
	plan, ok := p.ResolveCallPlan(r.Call, fn.ID)
	if !ok || plan.Function != fn.ID || len(plan.Arguments) != 1 ||
		plan.Arguments[0].Parameter != 0 || plan.Arguments[0].Source.Type != typ || plan.Arguments[0].Adaptation != ir.AdaptExact {
		t.Fatal(c.Name, plan)
	}
	return r.OperationEvidence
}

// Check recorded sites, not execution: nested template reads are outside
// the straight-line body subset. Only compare source order within inner.
func TestScalingComposition(t *testing.T) {
	const app = `(send: emit) = import("sink")
(identity) = import("sink")
outer = fx() Int {
 scalar = 7
 inner = fx() Int {
  integer, real = (8, 2.5)
  send(scalar)
  send(real)
  send(integer)
 }
 inner()
}
apply = fn(n: Int) Int { identity(n) }`
	for _, tc := range []struct{ name, last string }{{"resolved", "send(integer)"}, {"wrongType", "send[Int, Int](real)"}} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.Replace(app, "send(integer)", tc.last, 1)
			target := fixture(t, map[string]string{
				"app.tup": src,
				"sink-a.tup": `emit[Int, Int]: fx(n: Int) Int { n }
emit[Int, Float]: fx(n: Float) Int { 1 }`,
				"sink-b.tup": `identity[t]: fn(n: t) t { n }`,
			})
			target.PrologPaths = []string{DefaultProlog}
			target.PrologExclusions = []string{DefaultProlog}
			p, r, err := scaleLoad(t, target).Check()
			if err != nil || !p.Valid() {
				t.Fatalf("invalid composition: %v %v", err, r.Formatted)
			}
			if !p.Prolog.Enabled || len(p.Prolog.Modules) != 1 ||
				p.Modules.ResolutionPath(p.Prolog.Modules[0]) != DefaultProlog {
				t.Fatal(err, r.Formatted, p.Prolog)
			}

			wrong := tc.name == "wrongType"
			if wrong {
				if len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "OVERLOAD_CALL_UNRESOLVED" {
					t.Fatal(r.Formatted)
				}
			} else if len(r.Diagnostics) != 0 {
				t.Fatal(r.Formatted)
			}

			outer := compositionFunction(t, p, "app", "outer")
			inner := compositionFunction(t, p, "app", "inner")
			identity := compositionFunction(t, p, "sink", "identity")
			emit := compositionFunctions(p, "sink", "emit")
			if len(emit) != 2 {
				t.Fatal("emit overloads", len(emit))
			}
			di, _ := p.Declarations.Find(identity.Declaration)
			scope, _ := p.Scopes.Find(di.Scope)
			sink, _ := p.Modules.Find(scope.Module)
			if len(sink.Files) != 2 || di.Origin.Primary.File != sink.Files[1] || !di.Exported {
				t.Fatal(di)
			}

			var sends, generic, nested []ir.CallExpr
			for _, c := range p.Calls {
				s, _ := p.Scopes.Find(c.Scope)
				if s.Module != p.PrimaryModule {
					continue
				}
				switch c.Name {
				case "inner":
					nested = append(nested, c)
				case "send":
					sends = append(sends, c)
				case "identity":
					generic = append(generic, c)
				}
			}
			if len(sends) != 3 || len(generic) != 1 {
				t.Fatal(sends, generic)
			}
			if len(nested) != 1 || !slices.Equal(p.FindCallCandidates(nested[0]), []ir.FunctionID{inner.ID}) {
				t.Fatal("nested call", nested)
			}

			integer, ok := p.ResolveTypeName(sends[0].Scope, "Int")
			real, found := p.ResolveTypeName(sends[0].Scope, "Float")
			if !ok || !found || integer == real || outer.Result != integer || inner.Result != integer {
				t.Fatal(integer, real)
			}
			compositionGeneric(t, p, generic[0], identity, integer)
			for i, typ := range []ir.TypeID{integer, real} {
				f := emit[i]
				d, _ := p.Declarations.Find(f.Declaration)
				if d.Origin.Primary.File != sink.Files[0] || !d.Exported || f.Result != integer || len(f.Parameters) != 1 || f.Parameters[0].Type != typ ||
					!slices.Equal(f.OverloadSelectors, []ir.TypeID{integer, typ}) {
					t.Fatal(d, f)
				}
			}
			if !slices.ContainsFunc(p.ImportAliases, func(a ir.ImportAlias) bool {
				return a.LocalName == "send" && a.Module == sink.ID && slices.Equal(a.Overloads, []ir.DeclID{emit[0].Declaration, emit[1].Declaration})
			}) {
				t.Fatal("lost ordered selective overloads")
			}

			expected := []struct {
				name, text string
				owner      ir.FunctionID
				function   ir.Function
				storage    ir.StorageKind
			}{
				{"scalar", "7", outer.ID, emit[0], ir.StorageI64},
				{"real", "2.5", inner.ID, emit[1], ir.StorageF64},
				{"integer", "8", inner.ID, emit[0], ir.StorageI64},
			}
			for i, c := range sends {
				site := c.Origin.Primary
				if (i > 0 && site.Start < sends[i-1].Origin.Primary.End) || len(c.LocalTemplates) != 1 {
					t.Fatal(c)
				}
				res := p.FindCallCandidatesWithResolution(c)
				if wrong && i == 2 {
					if len(res.Functions) != 0 || !slices.Equal(c.SelectorTypes, []ir.TypeID{integer, integer}) ||
						r.Diagnostics[0].Origin.Primary != site || src[site.Start:site.End] != tc.last {
						t.Fatal(site, res.Functions, r.Formatted)
					}
					continue
				}
				want := expected[i]
				u := c.LocalTemplates[0]
				if u.Name != want.name || u.Text != want.text || u.Owner != want.owner || u.Argument != 0 ||
					src[u.Use.Start:u.Use.End] != want.name || src[u.Initializer.Start:u.Initializer.End] != want.text ||
					src[u.Definition.Start:u.Definition.End] != want.name {
					t.Fatal(i, u)
				}
				f := want.function
				if !slices.Equal(res.Functions, []ir.FunctionID{f.ID}) {
					t.Fatal(i, res.Functions, f.ID)
				}
				plan, ok := p.ResolveCallPlan(res.Call, f.ID)
				if !ok || plan.Function != f.ID || len(plan.Arguments) != 1 {
					t.Fatal(i, plan)
				}
				a := plan.Arguments[0]
				ctor, exists := p.Functions.Find(a.Constructor)
				typ, _ := p.Types.Find(f.Parameters[0].Type)
				decl, _ := p.Declarations.Find(ctor.Declaration)
				if !exists || a.Parameter != 0 || a.Adaptation != ir.AdaptLiteral || a.Storage != want.storage ||
					ctor.Result != typ.ID || typ.HomeModule != p.Prolog.Modules[0] || decl.OwnerType != typ.Declaration ||
					decl.Name != "new" || len(ctor.Parameters) != 1 || ctor.Parameters[0].Storage != want.storage {
					t.Fatal(i, a, ctor.ID, typ.Name)
				}
			}
		})
	}
}

// Both arms depend on leaf.Word. A private home operation must fall back
// to the generic's lexical provider, not the caller's or the other arm's.
func TestScalingCompositionReceiver(t *testing.T) {
	for _, tc := range []struct{ name, separator, provider string }{{"exported", ":", "leaf"}, {"private", " =", "left"}} {
		t.Run(tc.name, func(t *testing.T) {
			target := fixture(t, map[string]string{
				"app.tup": `l = import("left")
r = import("right")
(Word) = import("leaf")
add = fn(x: Word, y: Word) Word { x }
use = fn(x: Word) Word { l.twice(x) }`,
				"left.tup": `Token = Later
Later = src.Word
src = import("leaf")
Addable[a] = contract(
 add[a] = fn(a,a) a
)
twice[t: Addable]: fn(x: t) t {
 result = x.add(x)
 result
}
add = fn(x: Token, y: Token) Token { x }`,
				"right.tup": `Token = src.Word
src = import("leaf")
add: fn(x: Token, y: Token) Token { y }`,
				"leaf-a.tup": `Word: type(internal.I64)`,
				"leaf-b.tup": "add" + tc.separator + ` fn(x: Word, y: Word) Word { y }`,
			})
			p := scaleCheck(t, scaleLoad(t, target))
			if !p.Valid() || len(p.Calls) != 1 || p.Calls[0].Name != "twice" || p.Calls[0].Qualifier != "l" {
				t.Fatal(p.Calls)
			}
			twice := compositionFunction(t, p, "left", "twice")
			use := compositionFunction(t, p, "app", "use")
			word, ok := p.Types.Find(use.Result)
			home, _ := p.Modules.Find(word.HomeModule)
			if !ok || word.Name != "Word" || home.Name != "leaf" || len(home.Files) != 2 {
				t.Fatal(word, home)
			}
			var want ir.FunctionID
			for _, module := range []string{"app", "left", "right", "leaf"} {
				add := compositionFunction(t, p, module, "add")
				if len(add.Parameters) != 2 || add.Parameters[0].Type != word.ID || add.Parameters[1].Type != word.ID || add.Result != word.ID {
					t.Fatal(module, add)
				}
				if module == tc.provider {
					want = add.ID
				}
			}
			evidence := compositionGeneric(t, p, p.Calls[0], twice, word.ID)
			if len(evidence) != 1 || evidence[0].Candidate != twice.ID || evidence[0].Operation != want {
				t.Fatal(evidence, "want", want)
			}
		})
	}
}

func TestScalingCompositionLocalAliases(t *testing.T) {
	const app = `src = import("leaf")
Word = src.Word
healthy = fn(x: []Word) Word { 1 }
outer = fn() _ {
 pick = fn(x: Local) Local { x }
 Local = Later
 Later = src.Word
 1
}`
	const duplicate = "pick = fn(x: Word) Word { x }"
	for _, tc := range []struct{ name, extra string }{{"forward", ""}, {"lateDuplicate", duplicate}} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.Replace(app, "\n 1", "\n "+tc.extra+"\n 1", 1)
			target := fixture(t, map[string]string{
				"app.tup": src,
				"leaf.tup": `Word: type(internal.I64)
keep: fn(x: Word) Word { x }`,
			})
			p, r, err := scaleLoad(t, target).Check()
			if err != nil || !p.Valid() {
				t.Fatal(err, r.Formatted)
			}
			keep := compositionFunction(t, p, "leaf", "keep")
			word, ok := p.Types.Find(keep.Result)
			if !ok || word.Name != "Word" || len(keep.Parameters) != 1 || keep.Parameters[0].Type != word.ID ||
				len(p.Aliases) == 0 || p.Aliases[0].Target != word.ID {
				t.Fatal(keep, p.Aliases)
			}
			if tc.extra != "" {
				if len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "DUPLICATE_FUNCTION_SIGNATURE" {
					t.Fatal(r.Formatted)
				}
				site := r.Diagnostics[0].Origin.Primary
				file, _ := p.SourceFiles.Find(site.File)
				if file.Module.ModuleName != "app" || int(site.Start) != strings.Index(src, duplicate) || src[site.Start:site.End] != "pick" {
					t.Fatal(site, r.Formatted)
				}
				// The independent provider and module alias survive, not the earlier
				// private signature, its generated array, or either speculative alias.
				if len(p.Aliases) != 1 || len(p.Functions) != 1 || slices.ContainsFunc(p.Types, func(ty ir.Type) bool { return ty.Kind == ir.TypeArray }) {
					t.Fatal(p.Dump())
				}
				for _, d := range p.Declarations {
					s, _ := p.Scopes.Find(d.Scope)
					if s.Module == p.PrimaryModule && d.Name != "Word" {
						t.Fatal("leaked declaration", d)
					}
				}
				return
			}
			if len(r.Diagnostics) != 0 || len(p.Aliases) != 3 {
				t.Fatal(r.Formatted, p.Aliases)
			}
			pick := compositionFunction(t, p, "app", "pick")
			healthy := compositionFunction(t, p, "app", "healthy")
			if len(pick.Parameters) != 1 || pick.Parameters[0].Type != word.ID || pick.Result != word.ID || len(healthy.Parameters) != 1 || healthy.Result != word.ID {
				t.Fatal(pick, healthy)
			}
			array, ok := p.Types.Find(healthy.Parameters[0].Type)
			if !ok || array.Kind != ir.TypeArray || array.Element != word.ID {
				t.Fatal(array)
			}
			decl, _ := p.Declarations.Find(pick.Declaration)
			for i, name := range []string{"Local", "Later"} {
				a := p.Aliases[i+1]
				d, _ := p.Declarations.Find(a.Declaration)
				if d.Name != name || d.Scope != decl.Scope || a.Target != word.ID {
					t.Fatal(d, a)
				}
			}
		})
	}
}
