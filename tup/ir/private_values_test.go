package ir

import (
	"strings"
	"testing"
)

func TestPrivateValueNamedImport(t *testing.T) {
	const imp = `v = import("lib")`
	for _, binding := range []string{`v = 7`, `v = mut 7`, `v = "text"`, `x, ...v = (1,2,3)`, `(v: x) = (x: 7)`} {
		for _, src := range []string{imp + "\n" + binding, binding + "\n" + imp, binding} {
			text := src + "\nkeep = import(\"lib\")\n"
			p, r := buildSelectiveFunctions(t, "lib", "other: 1\n", text)
			m, _ := p.Modules.Find(p.PrimaryModule)
			id, ok := p.ResolveValueReference(ScopeID(m.ID), "v")
			d, _ := p.Declarations.Find(id)
			if !p.Valid() || !ok || d.Exported || (d.IntegerLiteral != nil) != (binding == "v = 7") || len(m.Imports) != 1 || m.Imports[0].LocalName != "keep" {
				t.Errorf("%s: invalid binding set: %v", src, r.Formatted)
			}
			if src == binding && len(r.Diagnostics) != 0 || src != binding && (len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "IMPORT_NAME_DUPLICATE" || int(r.Diagnostics[0].Origin.Primary.Start) != strings.Index(src, imp)) {
				t.Errorf("%s: %v", src, r.Formatted)
			}
		}
	}
}

func TestPrivateModuleInteger(t *testing.T) {
	const collision = `(local: answer) = import("lib")` + "\n"
	const binding = "local = 42\n"
	for _, text := range []string{binding, collision + binding, binding + collision} {
		p, report := buildSelectiveFunctions(t, "lib", "answer: 7\n", text)
		if text == binding && len(report.Diagnostics) != 0 || text != binding && (len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "IMPORT_NAME_DUPLICATE") {
			t.Fatal(report.Formatted)
		}
		id, ok := p.ResolveValueReference(ScopeID(p.PrimaryModule), "local")
		decl, _ := p.Declarations.Find(id)
		if !ok || decl.Exported || decl.IntegerLiteral == nil || decl.IntegerLiteral.Text != "42" || len(p.ImportAliases) != 0 || !p.Valid() {
			t.Fatalf("private value lost: %s", p.Dump())
		}
		if _, visible := p.findExportedModuleValue(p.PrimaryModule, "local"); visible {
			t.Fatal("private value leaked")
		}
	}
}
