package ir

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func collectDefaultSites(t *testing.T, text string, names ...string) []scopedParsedFunction {
	t.Helper()
	mod, err := parse.Module(source.NewSource([]byte(text), "main.tup"), ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var sites []scopedParsedFunction
	var next ScopeID = 1
	for _, item := range mod.TopLevelItems {
		decl, _ := parsedModuleFunction(item)
		sites = collectScopedParsedFunctions(sites, decl, 1, func(ScopeID, *ast.FunctionDeclaration) ScopeID { next++; return next })
	}
	if len(sites) != len(names) {
		t.Fatalf("got %d declarations, want %v", len(sites), names)
	}
	for j, site := range sites {
		if got := site.declaration.LHS.Name.Name; got != names[j] {
			t.Fatalf("declaration %d: got %s, want %s", j, got, names[j])
		}
	}
	return sites
}

func TestDefaultLexicalDefinitionSite(t *testing.T) {
	sites := collectDefaultSites(t, `global = 8
outer = fn() Int {
 base = 7
 alias = base
 early = fn(n: alias) Int { n }
 total = alias + 1
 middle = fn(base: Int) Int {
  inner = fn(n: total) Int { n }
  inner()
 }
 last = fn(n: total) Int { n }
 last()
}`, "outer", "early", "middle", "inner", "last")
	for j, want := range []ScopeID{1, 2, 2, 3, 2} {
		if sites[j].scope != want {
			t.Fatalf("scope %d: got %d, want %d", j, sites[j].scope, want)
		}
	}
	body := sites[0].declaration.Body.Body.Statements
	inner := sites[3].defaults
	if got, _, ok := inner.lookup("base"); !ok || got != nil {
		t.Fatalf("inner parameter shadow: %v, found %v", got, ok)
	}
	rhs, before, found := inner.lookup("total")
	if !found || rhs != body[3].(*ast.Assignment).Right {
		t.Fatalf("total: got %v, found %v", rhs, found)
	}
	rhs, before, found = before.lookup("alias")
	if !found || rhs != body[1].(*ast.Assignment).Right {
		t.Fatalf("alias: got %v, found %v", rhs, found)
	}
	if _, _, ok := before.lookup("alias"); ok {
		t.Error("alias sees itself")
	}
	base := body[0].(*ast.Assignment).Right
	for _, env := range []*defaultLexical{before, sites[1].defaults, sites[4].defaults} {
		if got, _, ok := env.lookup("base"); !ok || got != base {
			t.Errorf("lost outer base: %v", got)
		}
	}
	if _, _, ok := sites[1].defaults.lookup("total"); ok {
		t.Error("later assignment visible too early")
	}
	for _, env := range []*defaultLexical{sites[0].defaults, inner} {
		if _, _, ok := env.lookup("global"); ok {
			t.Error("module name in lexical environment")
		}
	}
}
func TestDefaultLexicalShadows(t *testing.T) {
	sites := collectDefaultSites(t, `outer[t, u] = fn(cfg: t, arg: u) Int {
 count = mut 3
 count = 4
 left, right, ...tail = parts
 (local: original) = record
 (selected: source) = import("lib")
 middle[v: Bound] = fn(x: v) Int {
  inner = fn(n: cfg.limit) Int { n }
  inner()
 }
 sibling = fn() Int { 1 }
 sibling()
}`, "outer", "middle", "inner", "sibling")
	for _, name := range []string{"it", "t", "u", "cfg", "arg", "count", "left", "right", "tail", "local", "selected", "middle", "sibling", "v", "x", "inner"} {
		if rhs, _, ok := sites[2].defaults.lookup(name); !ok || rhs != nil {
			t.Errorf("%s: want shadow, got %v, found %v", name, rhs, ok)
		}
	}
	for _, name := range []string{"outer", "original", "x", "v", "inner"} {
		if _, _, ok := sites[1].defaults.lookup(name); ok {
			t.Errorf("unexpected name at middle declaration: %s", name)
		}
	}
}
