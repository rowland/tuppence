package compiler

import (
	"path/filepath"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func primaryCalls(p ir.IndexedProgram) []ir.CallExpr {
	var calls []ir.CallExpr
	for _, call := range p.Calls {
		if scope, ok := p.Scopes.Find(call.Scope); ok && scope.Module == p.PrimaryModule {
			calls = append(calls, call)
		}
	}
	return calls
}

func TestFullCoreProlog(t *testing.T) {
	core, err := filepath.Abs("../../lib/core")
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range []string{core, DefaultProlog} {
		t.Run(filepath.Base(provider)+"_"+filepath.Base(filepath.Dir(provider)), func(t *testing.T) {
			target := fixture(t, map[string]string{"app.tup": `compare = fn(a: Int, b: Int) Bool { eq?(a,b) }
small = fn(a: UInt8, b: UInt8) Bool { eq?(a,b) }`})
			target.PrologPaths = []string{provider}
			target.PrologExclusions = []string{provider}
			g, err := Load(target)
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := g.Check()
			if err != nil || len(d.Diagnostics) != 0 || !p.Valid() {
				t.Fatalf("%v %v", err, d.Formatted)
			}
			calls := primaryCalls(p)
			if len(calls) != 2 {
				t.Fatalf("consumer calls: %d", len(calls))
			}
			var chosen ir.FunctionID
			for _, call := range calls {
				ids := p.FindCallCandidates(call)
				if len(ids) != 1 || ids[0] == chosen {
					t.Fatalf("wrong candidates: %v", ids)
				}
				chosen = ids[0]
				fn, _ := p.Functions.Find(chosen)
				decl, _ := p.Declarations.Find(fn.Declaration)
				if decl.Scope != ir.ScopeID(p.Prolog.Modules[0]) || fn.Parameters[0].Type != call.Arguments[0].Type {
					t.Fatal("wrong overload")
				}
			}
			for i, a := range p.ImportAliases {
				if a.LocalName == "eq?" {
					if len(a.Overloads) < 2 {
						t.Fatal("missing overload set")
					}
					p.ImportAliases[i].Overloads = a.Overloads[:len(a.Overloads)-1]
					if p.Valid() || len(p.FindCallCandidates(calls[0])) != 0 {
						t.Fatal("accepted incomplete set")
					}
					return
				}
			}
			t.Fatal("no eq? alias")
		})
	}
}

func TestIntegerOverloadDefault(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"integer_default", "Word"}, {"integer_shadow", "Byte"}, {"integer_unusable", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := fixture(t, map[string]string{"app.tup": bodyFixture(t, tc.name), "provider.tup": bodyFixture(t, "integer_overloads") + "\nInt: Word\n"})
			target.PrologPaths = []string{target.ModuleRoots.ProgramRoot + "/provider"}
			target.PrologExclusions = target.PrologPaths
			g, err := Load(target)
			if err != nil {
				t.Fatal(err)
			}
			p, report, err := g.Check()
			calls := primaryCalls(p)
			if err != nil || !p.Valid() || len(calls) != 1 {
				t.Fatalf("%v %v calls=%d", err, report.Formatted, len(calls))
			}
			call := calls[0]
			result := p.FindCallCandidatesWithResolution(call)
			if len(p.FindCallCandidates(call)) != 2 || call.Arguments[0].LiteralAmbiguous {
				t.Fatal("defaulting changed raw candidates or source argument")
			}
			if tc.want == "" {
				if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "OVERLOAD_CALL_AMBIGUOUS" || len(result.Functions) != 2 {
					t.Fatalf("hidden default used: %v %v", result.Functions, report.Formatted)
				}
				return
			}
			if len(report.Diagnostics) != 0 || result.OverloadAmbiguity != nil || len(result.Functions) != 1 {
				t.Fatalf("%v %v", result.Functions, report.Formatted)
			}
			want, ok := p.ResolveTypeName(call.Scope, tc.want)
			if !ok {
				t.Fatal(tc.want)
			}
			plan, ok := p.ResolveCallPlan(result.Call, result.Functions[0])
			if !ok || len(plan.Arguments) != 1 {
				t.Fatal(plan)
			}
			arg := plan.Arguments[0]
			ctor, ok := p.Functions.Find(arg.Constructor)
			fn, _ := p.Functions.Find(plan.Function)
			if !ok || ctor.Result != want || fn.Parameters[0].Type != want || arg.ResolvedType != want || arg.Adaptation != ir.AdaptLiteral || arg.Source.IntegerLiteral.Text != "17" {
				t.Fatalf("wrong plan: %+v", plan)
			}
		})
	}
}

func TestIntegerOverloads(t *testing.T) {
	for _, name := range []string{"integer_signed", "integer_ambiguous"} {
		t.Run(name, func(t *testing.T) {
			target := fixture(t, map[string]string{"app.tup": bodyFixture(t, name), "provider.tup": bodyFixture(t, "integer_overloads")})
			target.PrologPaths = []string{target.ModuleRoots.ProgramRoot + "/provider"}
			target.PrologExclusions = target.PrologPaths
			g, err := Load(target)
			if err != nil {
				t.Fatal(err)
			}
			p, report, err := g.Check()
			calls := primaryCalls(p)
			if err != nil || !p.Valid() || len(calls) != 1 {
				t.Fatalf("%v %v calls=%d", err, report.Formatted, len(calls))
			}
			result := p.FindCallCandidatesWithResolution(calls[0])
			if name == "integer_ambiguous" {
				if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "OVERLOAD_CALL_AMBIGUOUS" || len(result.Functions) != 2 {
					t.Fatalf("expected ambiguity, got %v %v", result.Functions, report.Formatted)
				}
				return
			}
			if len(report.Diagnostics) != 0 || len(result.Functions) != 1 {
				t.Fatalf("%v %v", result.Functions, report.Formatted)
			}
			plan, ok := p.ResolveCallPlan(result.Call, result.Functions[0])
			if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Storage != ir.StorageI64 || plan.Arguments[0].Adaptation != ir.AdaptLiteral {
				t.Fatalf("wrong plan: %+v", plan)
			}
		})
	}
}

func TestPrologOverloadIntegrity(t *testing.T) {
	const provider = `A: type(internal.I32)
B: type(internal.I64)
pick[A,A]: fn(x: A) A { x }
pick[B,B]: fn(x: B) B { x }`
	target := fixture(t, map[string]string{"app.tup": `use = fn(x: A) A { pick(x) }
shadow = fn(pick: A, x: A) A { pick(x) }`, "provider.tup": provider, "other.tup": `pick: fn() _ { 7 }`})
	root := target.ModuleRoots.ProgramRoot
	target.PrologPaths = []string{root + "/provider"}
	target.PrologExclusions = target.PrologPaths
	g, err := Load(target)
	if err != nil {
		t.Fatal(err)
	}
	p, d, err := g.Check()
	if err != nil || len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(err, d.Formatted)
	}
	calls := primaryCalls(p)
	if len(calls) != 2 || len(p.FindCallCandidates(calls[0])) != 1 || len(p.FindCallCandidates(calls[1])) != 0 {
		t.Fatal("overload shadowing")
	}
	found := false
	for j, a := range p.ImportAliases {
		if a.LocalName != "pick" {
			continue
		}
		found = true
		if len(a.Overloads) != 2 {
			t.Fatal(a)
		}
		first, second := a.Overloads[0], a.Overloads[1]
		for _, ids := range [][]ir.DeclID{{first, first}, {second, first}, {first}, nil} {
			bad := a
			bad.Overloads = ids
			if ids == nil {
				bad.Declaration = first
			}
			p.ImportAliases[j] = bad
			if p.Valid() || len(p.FindCallCandidates(calls[0])) != 0 {
				t.Errorf("accepted malformed alias: %+v", bad)
			}
		}
	}
	if !found {
		t.Fatal("missing pick")
	}
	target.PrologPaths = append(target.PrologPaths, root+"/other")
	target.PrologExclusions = target.PrologPaths
	g, err = Load(target)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = g.Check(); err == nil {
		t.Fatal("merged unrelated providers")
	}
}
