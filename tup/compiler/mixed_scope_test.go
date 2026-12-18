package compiler

import (
	"fmt"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

// In the leaf all 288 bindings are visible. Every call draws its three
// arguments from three different scopes. Rotate which scope supplies each
// type so that no definition goes unread, including the oldest ones.
func TestManyMixedBindingsInScope(t *testing.T) {
	const width = 32
	var src strings.Builder
	src.WriteString(`Word = type(internal.I16)
Real = type(internal.F64)
Octet = type(internal.U8)
Text = type([]Octet)
String = Text
take = fx(a: Word, b: Real, c: Text) Word { a }
`)
	for level := 0; level < 3; level++ {
		fmt.Fprintf(&src, "scope%d = fx() Word {\n", level)
		for j := 0; j < width; j++ {
			n := level*width + j
			if j%2 == 0 {
				fmt.Fprintf(&src, "i%[1]d, f%[1]d, s%[1]d = (%[1]d, %[1]d.25, \"v%[1]d\")\n", n)
			} else {
				fmt.Fprintf(&src, "i%[1]d = %[1]d\nf%[1]d = %[1]d.25\ns%[1]d = \"v%[1]d\"\n", n)
			}
		}
	}
	for j := width - 1; j >= 0; j-- {
		for k := 0; k < 3; k++ {
			fmt.Fprintf(&src, "take(i%d, f%d, s%d)\n", k*width+j, (k+1)%3*width+j, (k+2)%3*width+j)
		}
	}
	src.WriteString("}\nscope2()\n}\nscope1()\n}\n")
	program := src.String()
	p, d := checkTemplateSource(t, program)
	if len(d.Diagnostics) != 0 {
		t.Fatal(d.Formatted)
	}
	seen := map[string]bool{}
	for _, c := range p.Calls {
		if c.Name != "take" {
			continue
		}
		result := p.FindCallCandidatesWithResolution(c)
		if len(result.Functions) != 1 || len(c.LocalTemplates) != 3 {
			t.Fatal(c)
		}
		plan, ok := p.ResolveCallPlan(result.Call, result.Functions[0])
		if !ok || len(plan.Arguments) != 3 {
			t.Fatal(plan)
		}
		for j, u := range c.LocalTemplates {
			name := program[u.Use.Start:u.Use.End]
			var n int
			if _, err := fmt.Sscanf(name, []string{"i%d", "f%d", "s%d"}[j], &n); err != nil || n < 0 || n >= 3*width || seen[name] {
				t.Fatal(name, err)
			}
			seen[name] = true
			owner, _ := p.Functions.Find(u.Owner)
			decl, _ := p.Declarations.Find(owner.Declaration)
			text := fmt.Sprintf([]string{"%d", "%d.25", `"v%d"`}[j], n)
			if decl.Name != fmt.Sprintf("scope%d", n/width) || u.Name != name || program[u.Definition.Start:u.Definition.End] != name || u.Text != text || program[u.Initializer.Start:u.Initializer.End] != text {
				t.Fatal(u, decl.Name)
			}
			arg := plan.Arguments[j]
			ctor, found := p.Functions.Find(arg.Constructor)
			typ, exists := p.ResolveTypeName(c.Scope, []string{"Word", "Real", "Text"}[j])
			if !exists || !found || arg.Adaptation != ir.AdaptLiteral || arg.Parameter != j || ctor.Result != typ {
				t.Fatal(name, arg)
			}
		}
	}
	if len(seen) != 9*width {
		t.Fatalf("checked %d of %d bindings", len(seen), 9*width)
	}
}
