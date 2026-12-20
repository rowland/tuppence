package compiler

import (
	"fmt"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

// Each debug line names the expected RHS after #. A dash expects rejection.
// Match by source offset, not table order: parents are visited before children.
func TestLexicalIntegerReads(t *testing.T) {
	t.Parallel()
	var many strings.Builder
	levels := []string{"module", "outer", "middle", "leaf"}
	for depth, level := range levels {
		if level != "module" {
			fmt.Fprintf(&many, "%s = fx() Nil {\n", level)
		}
		for i := 0; i < 8; i++ {
			fmt.Fprintf(&many, "%s%d = %d\n", level, i, 1000+100*depth+i)
		}
	}
	for i := 7; i >= 0; i-- {
		for _, depth := range []int{3, 0, 1, 2, 1} {
			fmt.Fprintf(&many, "debug(%s%d) # %d\n", levels[depth], i, 1000+100*depth+i)
		}
	}
	many.WriteString("}\nnil\n}\nnil\n}\n")
	for name, source := range map[string]string{
		"many": many.String(),
		"module": `x = 12
show = fx() Nil {
debug(x) # 12
}`,
		"capture": `show = fx() Nil {
x = -12
inner = fx() Nil {
debug(x) # -12
}
nil
}`,
		"restore": `show = fx() Nil {
x = 12
inner = fx() Nil {
x = 13
debug(x) # 13
}
debug(x) # 12
}`,
		"shadow": `x = 21
show = fx() Nil {
x = 22
debug(x) # 22
mid = fx() Nil {
x = 23
debug(x) # 23
leaf = fx() Nil {
x = 24
debug(x) # 24
debug(x) # 24
}
nil
}
sibling = fx() Nil {
x = 25
debug(x) # 25
}
nil
}`,
		"nearest": `x = 31
show = fx() Nil {
x = 32
mid = fx() Nil {
x = 33
leaf = fx() Nil {
debug(x) # 33
}
nil
}
sibling = fx() Nil {
debug(x) # 32
}
nil
}`,
		"hidden": `show = fx() Nil {
left = fx() Nil {
x = 41
debug(x) # 41
}
right = fx() Nil {
debug(x) # -
}
debug(x) # -
}`,
		"partial": `x = 42
show = fx() Nil {
x = mut 7
if x { nil }
inner = fx() Nil {
debug(x) # -
}
nil
}`,
		"later": `show = fx() Nil {
inner = fx() Nil {
debug(x) # -
}
x = 51
nil
}`,
	} {
		t.Run(name, func(t *testing.T) {
			target := fixture(t, map[string]string{"app.tup": source})
			target.PrologPaths = []string{DefaultProlog}
			target.PrologExclusions = target.PrologPaths
			g, err := Load(target)
			if err != nil {
				t.Fatal(err)
			}
			p, report, err := g.Check()
			if err != nil || !p.Valid() {
				t.Fatalf("%v %v", err, report.Formatted)
			}
			var file ir.FileID
			for _, f := range p.SourceFiles {
				if strings.HasSuffix(f.Path, "/app.tup") {
					file = f.ID
				}
			}
			want := map[ir.Span]string{}
			offset := 0
			for _, line := range strings.Split(source, "\n") {
				if use, rhs, ok := strings.Cut(line, " # "); ok {
					want[ir.Span{File: file, Start: uint32(offset), End: uint32(offset + len(use))}] = rhs
				}
				offset += len(line) + 1
			}
			for _, diag := range report.Diagnostics {
				at := diag.Origin.Primary
				if diag.Code != "PARSED_CALL_ARGS_UNSUPPORTED" || want[at] != "-" {
					t.Fatal(report.Formatted[0])
				}
				delete(want, at)
			}
			for _, c := range primaryCalls(p) {
				at := c.Origin.Primary
				rhs := want[at]
				delete(want, at)
				if rhs == "" || rhs == "-" || c.Name != "debug" || len(c.Arguments) != 1 {
					t.Fatal(c)
				}
				use := source[at.Start:at.End]
				id := strings.TrimSuffix(strings.TrimPrefix(use, "debug("), ")")
				binding := id + " = " + rhs
				pos := strings.Index(source, binding+"\n")
				text := strings.TrimPrefix(rhs, "-")
				end := pos + len(binding)
				lit := c.Arguments[0].IntegerLiteral
				if pos < 0 || end > int(at.Start) || lit == nil || !lit.Valid() || lit.Text != text || c.Arguments[0].LiteralNegated != (text != rhs) || lit.Origin.Primary != (ir.Span{File: file, Start: uint32(end - len(text)), End: uint32(end)}) {
					t.Fatalf("%s at %v: want %s, got %+v", use, at, binding, lit)
				}
				if pos < strings.Index(source, " = fx(") {
					decl, found := p.ResolveValueReference(c.Scope, id)
					d, _ := p.Declarations.Find(decl)
					if !found || d.IntegerLiteral != lit || len(c.LocalTemplates) != 0 {
						t.Fatal("lost module binding", c)
					}
				} else if len(c.LocalTemplates) != 1 || c.LocalTemplates[0].Name != id || c.LocalTemplates[0].Text != rhs || int(c.LocalTemplates[0].Definition.Start) != pos {
					t.Fatal("lost local binding", c)
				}
				res := p.FindCallCandidatesWithResolution(c)
				if len(res.Functions) != 1 {
					t.Fatal(res.Functions)
				}
				plan, ok := p.ResolveCallPlan(res.Call, res.Functions[0])
				if !ok || len(plan.Arguments) != 1 {
					t.Fatal(plan)
				}
				a := plan.Arguments[0]
				typ, ok := p.ResolveTypeName(c.Scope, "Int")
				ctor, found := p.Functions.Find(a.Constructor)
				fn, _ := p.Functions.Find(plan.Function)
				decl, _ := p.Declarations.Find(fn.Declaration)
				if plan.Function != res.Functions[0] || decl.Scope != ir.ScopeID(p.Prolog.Modules[0]) || decl.Name != "debug" {
					t.Fatal(decl)
				}
				if !ok || !found || ctor.Result != typ || len(fn.Parameters) != 1 || fn.Parameters[0].Type != typ || (a.ResolvedType.Valid() && a.ResolvedType != typ) || a.Adaptation != ir.AdaptLiteral || a.Storage != ir.StorageI64 {
					t.Fatal(a)
				}
			}
			if len(want) != 0 {
				t.Fatal("missing sites", want)
			}
		})
	}
}
