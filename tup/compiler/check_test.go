package compiler

import (
	"os"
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
	coreSource, err := os.ReadFile("../../lib/coremin.tup")
	if err != nil {
		t.Fatal(err)
	}
	if string(coreSource) != embeddedCore {
		t.Fatal("embedded coremin is stale: run go generate ./compiler from tup/")
	}
	target := fixture(t, map[string]string{
		"app.tup":     `main = fn() _ { debug(42) }`,
		"coremin.tup": string(coreSource),
	})
	target.PrologPaths = []string{target.ModuleRoots.ProgramRoot + "/coremin"}
	target.PrologExclusions = []string{target.ModuleRoots.ProgramRoot + "/coremin"}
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
	if len(program.Calls) != 1 {
		t.Fatalf("calls = %+v, want debug call", program.Calls)
	}
	call := program.Calls[0]
	call.Arguments[0] = ir.CallArgument{Type: intTypes[0]}
	if got := program.FindCallCandidates(call); len(got) != 1 {
		t.Fatalf("debug candidates = %v, want one", got)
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
