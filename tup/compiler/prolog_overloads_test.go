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
