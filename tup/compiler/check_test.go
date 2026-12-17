package compiler

import (
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestCheck(t *testing.T) {
	target := fixture(t, map[string]string{"app.tup": `lib = import("aaa")
main = fn() _ { 1 }`, "aaa.tup": `main = fn() _ { 2 }`, "core.tup": `Thing: type()`})
	d := target.ModuleRoots.ProgramRoot
	target.PrologPaths = []string{d + "/core"}
	g, err := Load(target)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(g.Order, []string{d + "/core", d + "/aaa", d + "/app"}) {
		t.Fatal(g.Order)
	}
	p, report, err := g.Check()
	if err != nil || len(report.Diagnostics) != 0 || !p.Valid() {
		t.Fatalf("%v %v valid=%v", err, report.Formatted, p.Valid())
	}
	primary, _ := p.Modules.Find(p.PrimaryModule)
	if primary.Path != target.PrimaryPath || !p.Prolog.Enabled {
		t.Fatal(primary, p.Prolog)
	}
	var mains int
	for _, decl := range p.Declarations {
		if decl.Name == "main" {
			mains++
		}
	}
	if mains != 2 {
		t.Fatal(p.Declarations)
	}
}
func TestPrivateValueAcrossFiles(t *testing.T) {
	g, err := Load(fixture(t, map[string]string{"app.a.tup": `read = fn() _ { five }`, "app.z.tup": `five = 5`}))
	if err != nil {
		t.Fatal(err)
	}
	p, report, err := g.Check()
	if err != nil || len(report.Diagnostics) != 0 || !p.Valid() || len(p.Expressions) != 1 || len(p.Functions) != 1 {
		t.Fatalf("%v %v expressions=%v", err, report.Formatted, p.Expressions)
	}
	expr := p.Expressions[0]
	decl, ok := p.Declarations.Find(expr.Declaration)
	if !ok || decl.Name != "five" || decl.Exported || decl.IntegerLiteral == nil || decl.IntegerLiteral.Text != "5" || p.Functions[0].BodyReference != expr.ID || decl.Origin.Primary.File == expr.Origin.Primary.File {
		t.Fatal(decl, expr)
	}
}

func TestCheckDiagnostic(t *testing.T) {
	g, err := Load(fixture(t, map[string]string{"app.tup": `lib = import("aaa")`, "aaa.a.tup": "", "aaa.z.tup": `Broken = type(value: Missing)`}))
	if err != nil {
		t.Fatal(err)
	}
	_, report, err := g.Check()
	if err != nil || len(report.Formatted) != 1 || !strings.Contains(report.Formatted[0], "aaa.z.tup:1:") || !strings.Contains(report.Formatted[0], "Missing") {
		t.Fatal(err, report.Formatted)
	}
}

func TestCheckExposesPrologIntegerDebug(t *testing.T) {
	target := fixture(t, map[string]string{"app.tup": `main = fx() _ { debug(42) }`})
	target.PrologPaths = []string{DefaultProlog}
	target.PrologExclusions = []string{DefaultProlog}
	graph, err := Load(target)
	if err != nil {
		t.Fatal(err)
	}
	program, report, err := graph.Check()
	if err != nil || len(report.Diagnostics) != 0 || !program.Valid() {
		t.Fatalf("check error=%v diagnostics=%v valid=%v", err, report.Formatted, program.Valid())
	}
	if len(program.Prolog.Modules) != 1 {
		t.Fatalf("prolog modules = %v, want one", program.Prolog.Modules)
	}
	appScope, _ := program.Scopes.Find(ir.ScopeID(program.PrimaryModule))
	core, ok := program.Modules.Find(program.Prolog.Modules[0])
	if !ok {
		t.Fatal("missing core prolog module")
	}
	coreScope, _ := program.Scopes.Find(ir.ScopeID(core.ID))
	for _, alias := range program.ImportAliases {
		if alias.Scope == coreScope.Parent {
			t.Fatalf("excluded core module received prolog alias: %+v", alias)
		}
		if alias.Scope == appScope.Parent && alias.LocalName == "debug" && (alias.Module != core.ID || alias.Source != ir.ImportAliasSourceProlog) {
			t.Fatalf("unexpected debug alias: %+v", alias)
		}
	}
	if !slices.ContainsFunc(program.ImportAliases, func(alias ir.ImportAlias) bool {
		return alias.Scope == appScope.Parent && alias.LocalName == "debug" && alias.Module == core.ID && alias.Source == ir.ImportAliasSourceProlog
	}) {
		t.Fatal("missing prolog debug alias")
	}
	intTypes := program.FindTypeCandidates(ir.ScopeID(program.PrimaryModule), "Int")
	if len(intTypes) != 1 {
		t.Fatalf("prolog Int candidates = %v, want one", intTypes)
	}
	calls := primaryCalls(program)
	if len(calls) != 1 {
		t.Fatalf("calls = %+v, want debug call", calls)
	}
	call := calls[0]
	ids := program.FindCallCandidates(call)
	if len(ids) != 1 {
		t.Fatalf("literal debug candidates = %v, want one", ids)
	}
	plan, ok := program.ResolveCallPlan(call, ids[0])
	if !ok || len(plan.Arguments) != 1 {
		t.Fatalf("missing call plan: %+v", plan)
	}
	arg := plan.Arguments[0]
	ctor, ok := program.Functions.Find(arg.Constructor)
	if arg.Adaptation != ir.AdaptLiteral || arg.Storage != ir.StorageI64 || !ok || ctor.Result != intTypes[0] {
		t.Fatalf("unexpected adaptation: %+v", arg)
	}
}
func TestDefaultPrologExcludesDependency(t *testing.T) {
	target := fixture(t, map[string]string{"app.tup": `dep = import("dep")`, "dep.tup": `Thing: type()`})
	dep := target.ModuleRoots.ProgramRoot + "/dep"
	target.PrologPaths = []string{DefaultProlog}
	target.PrologExclusions = []string{DefaultProlog, dep}
	g, err := Load(target)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(g.Dependencies[target.PrimaryPath], []string{dep, DefaultProlog}) || len(g.Dependencies[dep]) != 0 {
		t.Fatal(g.Dependencies)
	}
	p, report, err := g.Check()
	if err != nil || len(report.Diagnostics) != 0 || !p.Valid() {
		t.Fatalf("%v %v", err, report.Formatted)
	}
	for _, mod := range p.Modules {
		scope, _ := p.Scopes.Find(ir.ScopeID(mod.ID))
		for _, alias := range p.ImportAliases {
			if alias.Scope == scope.Parent && alias.Source == ir.ImportAliasSourceProlog && mod.ID != p.PrimaryModule {
				t.Fatalf("unexpected alias on %s", mod.Path)
			}
		}
	}
}

func TestPrologSignatureTypes(t *testing.T) {
	for _, tc := range []struct{ name, prefix string }{
		{"default", ""}, {"local shadows prolog", "Int = type(internal.I32)\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := fixture(t, map[string]string{"app.tup": tc.prefix + `Number = Int
Pair = type(value: Int, empty: Nil)
convert = fn(x: Int) Nil { nil }`})
			target.PrologPaths = []string{DefaultProlog}
			target.PrologExclusions = []string{DefaultProlog}
			g, err := Load(target)
			if err != nil {
				t.Fatal(err)
			}
			p, report, err := g.Check()
			if err != nil || len(report.Diagnostics) != 0 || !p.Valid() {
				t.Fatalf("check: %v valid=%v diagnostics=%v", err, p.Valid(), report.Formatted)
			}
			lookup := func(module ir.ModuleID, name string) ir.TypeID {
				t.Helper()
				ids := p.FindTypeCandidates(ir.ScopeID(module), name)
				if len(ids) != 1 {
					t.Fatalf("%s in %d: %v", name, module, ids)
				}
				return ids[0]
			}
			provider := p.Prolog.Modules[0]
			consumer := p.PrimaryModule
			integer, empty := lookup(consumer, "Int"), lookup(provider, "Nil")
			if shadowed := integer != lookup(provider, "Int"); shadowed != (tc.prefix != "") {
				t.Fatalf("unexpected Int shadowing: %v", shadowed)
			}
			if lookup(consumer, "Number") != integer {
				t.Fatal("alias lost type identity")
			}
			pair, ok := p.Types.Find(lookup(consumer, "Pair"))
			if !ok || !slices.Equal(pair.Elements, []ir.TypeID{integer, empty}) {
				t.Fatalf("tuple fields: %v", pair.Elements)
			}
			for _, fn := range p.Functions {
				decl, _ := p.Declarations.Find(fn.Declaration)
				if decl.Name == "convert" && decl.Scope == ir.ScopeID(consumer) {
					if len(fn.Parameters) != 1 || fn.Parameters[0].Type != integer || fn.Result != empty {
						t.Fatal(fn)
					}
					return
				}
			}
			t.Fatal("missing consumer function")
		})
	}
}

func TestExplicitPrologTypeVisibility(t *testing.T) {
	for _, tc := range []struct {
		name, core       string
		exclude, missing bool
	}{
		{"exported alias", "Base = type(internal.I64)\nInt: Base", false, false},
		{"private", "Int = type(internal.I64)", false, true},
		{"excluded", "Int: type(internal.I64)", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := fixture(t, map[string]string{"app.tup": `dep = import("dep")`, "dep.tup": `id = fn(x: Int) Int { x }`, "zcore.tup": tc.core})
			root := target.ModuleRoots.ProgramRoot
			target.PrologPaths = []string{root + "/zcore"}
			if tc.exclude {
				target.PrologExclusions = []string{root + "/dep"}
			}
			g, err := Load(target)
			if err != nil {
				t.Fatal(err)
			}
			p, report, err := g.Check()
			if err != nil {
				t.Fatal(err)
			}
			if tc.missing {
				if len(report.Diagnostics) == 0 || report.Diagnostics[0].Code != "TYPE_NOT_FOUND" || !strings.Contains(report.Formatted[0], "dep.tup:") {
					t.Fatalf("want missing type in dependency: %v", report.Formatted)
				}
				return
			}
			if len(report.Diagnostics) != 0 || !p.Valid() {
				t.Fatalf("valid=%v diagnostics=%v", p.Valid(), report.Formatted)
			}
		})
	}
}
