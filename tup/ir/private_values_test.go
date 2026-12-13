package ir

import "testing"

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
