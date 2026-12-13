package compiler

import (
	"slices"
	"strings"
	"testing"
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
