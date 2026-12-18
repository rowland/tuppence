package ir

import (
	"slices"
	"testing"
)

func aliasQueryFixture(t *testing.T) (IndexedProgram, ImportAlias) {
	t.Helper()
	p, report := buildSelectiveFunctions(t, "alib", "take: fn() _ { 1 }\nother: fn() _ { 1 }\ntake: fn(x: any) _ { x }\n", "(pick: take) = import(\"alib\")\n")
	if len(report.Diagnostics) != 0 || len(p.ImportAliases) != 1 || len(p.ImportAliases[0].Overloads) != 2 {
		t.Fatal(p.Dump())
	}
	return p, p.ImportAliases[0]
}

func TestAliasRoutes(t *testing.T) {
	p, a := aliasQueryFixture(t)
	c := CallExpr{Scope: a.Scope, Name: a.LocalName}
	var want []functionRoute
	for i, f := range p.Functions {
		if slices.Contains(a.Overloads, f.Declaration) {
			want = append(want, functionRoute{i, 0})
		}
	}
	checkRoutes(t, p, c, want...)
	q := p.Query().program
	delete(q.index.aliases, scopedFunctionName{a.Scope, a.LocalName})
	for range q.visibleFunctions(c) {
		t.Fatal("alias miss rescanned inventory")
	}
	c.Name = a.ExportName
	checkRoutes(t, p, c)
	c.Name = a.LocalName
	p.ImportAliases = append(p.ImportAliases, a)
	checkRoutes(t, p, c)
}

func TestAliasQueryUsesLocalBuckets(t *testing.T) {
	p, a := aliasQueryFixture(t)
	k := scopedFunctionName{a.Scope, a.LocalName}
	// Inject conflicts only into the derived buckets to detect raw rescans.
	for _, conflict := range []string{"alias", "entry", "import"} {
		q := p.Query().program
		if !q.validImportAliasBinding(a) {
			t.Fatal("valid alias rejected")
		}
		switch conflict {
		case "alias":
			q.index.aliases[k] = append(q.index.aliases[k], a)
		case "entry":
			q.index.entries[k] = []ScopeEntry{{Name: a.LocalName}}
		case "import":
			q.index.imports[moduleSpelling{p.PrimaryModule, a.LocalName}] = []ImportBinding{{LocalName: a.LocalName}}
		}
		if q.validImportAliasBinding(a) || !p.validImportAliasBinding(a) {
			t.Errorf("missed %s bucket conflict or changed raw oracle", conflict)
		}
	}
}

func TestAliasQueryProvenance(t *testing.T) {
	p, a := aliasQueryFixture(t)
	check := func(label string, want bool) {
		t.Helper()
		raw, indexed := p.validImportAliasBinding(a), p.Query().program.validImportAliasBinding(a)
		if raw != want || indexed != want {
			t.Fatalf("%s: raw=%v indexed=%v want=%v", label, raw, indexed, want)
		}
	}
	p.Declarations = append(p.Declarations, Declaration{Scope: a.Scope, Name: a.LocalName})
	check("declaration without entry", false)
	p.Declarations = p.Declarations[:len(p.Declarations)-1]
	p.Modules = append(ModuleTable{{ID: 99, Path: a.ImportPath}}, p.Modules...)
	check("first matching path wins", false)
	p.Modules = p.Modules[1:]
	a.Source, a.LocalName, a.ExportName, a.ImportPath = ImportAliasSourceProlog, a.ExportName, "", ""
	p.Prolog.Enabled = true
	p.Prolog.Modules = []ModuleID{a.Module}
	for i, s := range p.Scopes {
		if s.ID == a.Scope {
			p.Scopes[i].Kind = ScopeProlog
		}
	}
	p.ImportAliases[0] = a
	check("prolog set", true)
	var routes []functionRoute
	for i, f := range p.Functions {
		if slices.Contains(a.Overloads, f.Declaration) {
			routes = append(routes, functionRoute{i, 1})
		}
	}
	p.Scopes = append(p.Scopes, Scope{ID: 991, Module: p.PrimaryModule, Parent: a.Scope})
	c := CallExpr{Scope: 991, Name: a.LocalName}
	checkRoutes(t, p, c, routes...)
	p.Scopes[len(p.Scopes)-1].Entries = []ScopeEntry{{Name: c.Name}}
	checkRoutes(t, p, c)
	p.Scopes = p.Scopes[:len(p.Scopes)-1]
	a.Declaration, a.Overloads = a.Overloads[0], nil
	p.ImportAliases[0] = a
	check("incomplete prolog set", false)
	a.Source = ImportAliasSourceUser
	p.ImportAliases[0] = a
	check("missing import", false)
	for i, m := range p.Modules {
		if m.ID == p.PrimaryModule {
			p.Modules[i].Imports = []ImportBinding{{Target: a.Module, LocalName: "provider"}}
		}
	}
	check("user import by target", true)
	pos := slices.IndexFunc(p.Functions, func(f Function) bool { return f.Declaration == a.Declaration })
	for _, n := range []int{1, 8, 64} {
		p.ImportAliases = nil
		for i := range n {
			a.LocalName = "pick" + string(rune('A'+i))
			p.ImportAliases = append(p.ImportAliases, a)
		}
		checkRoutes(t, p, CallExpr{Scope: a.Scope, Name: a.LocalName}, functionRoute{pos, 0})
		checkRoutes(t, p, CallExpr{Scope: a.Scope, Name: "take"}, functionRoute{pos, 0})
	}
	a.Origin.Primary.File = 99
	check("foreign origin", false)
}

func TestAliasQueryNoSignatureFallback(t *testing.T) {
	p, a := aliasQueryFixture(t)
	q := p.Query().program
	delete(q.index.byDeclaration, a.Overloads[1])
	if ids, complete := q.findExportedModuleFunctionDeclarations(a.Module, a.ExportName); complete || ids != nil {
		t.Fatalf("rescanned functions after signature miss: %v %v", ids, complete)
	}
}

func TestAliasQueryExportOrderAndCompleteness(t *testing.T) {
	p, a := aliasQueryFixture(t)
	slices.Reverse(p.Declarations)
	slices.Reverse(p.Functions)
	// A malformed first signature must not hide a usable duplicate.
	p.Functions = append(FunctionTable{{Declaration: a.Overloads[0]}}, p.Functions...)
	for _, complete := range []bool{true, false} {
		if !complete {
			p.Functions = p.Functions[:len(p.Functions)-1]
		}
		want, ok := p.findExportedModuleFunctionDeclarations(a.Module, a.ExportName)
		if ok != complete || complete && !slices.Equal(want, []DeclID{a.Overloads[1], a.Overloads[0]}) {
			t.Fatalf("unexpected oracle %v %v", want, ok)
		}
		q := p.Query().program
		got, valid := q.findExportedModuleFunctionDeclarations(a.Module, a.ExportName)
		if valid != ok || !slices.Equal(got, want) || q.validImportAliasBinding(a) {
			t.Fatalf("exports %v %v, want %v %v; stale alias must fail", got, valid, want, ok)
		}
		if ids, ok := q.findExportedModuleFunctionDeclarations(a.Module, "missing"); !ok || ids != nil {
			t.Fatalf("missing export: %v %v", ids, ok)
		}
	}
}
