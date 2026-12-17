package compiler

import (
	"os"
	"strings"
	"testing"
)

func TestClosureFailedCaptureGrowth(t *testing.T) {
	// Each version references its predecessor twice, in addition to the
	// rebinding check. The valid operand n emits a step, making repeated
	// compilation of the invalid initializer observable without a timer.
	allocs := func(versions int) float64 {
		src := `Int = type(internal.I64)
apply = fn(value: Int, transform: fn(Int) Int) Int { transform(value) }
result = fn(n: Int) Int {
    x = mut missing + n
` + strings.Repeat("    x = x + x\n", versions) + `    apply(n) { x }
}`
		graph, err := Load(fixture(t, map[string]string{"app.tup": src}))
		if err != nil {
			t.Fatal(err)
		}
		return testing.AllocsPerRun(2, func() {
			p, d, err := graph.Check()
			if err != nil || len(d.Diagnostics) == 0 || !p.Valid() {
				t.Fatal(err, d.Formatted)
			}
		})
	}
	if short, long := allocs(5), allocs(10); long > 6*short {
		t.Fatalf("doubling failed capture history grew allocations from %.0f to %.0f", short, long)
	}
}

func TestClosureFlow(t *testing.T) {
	for _, name := range []string{"guard", "named", "branch", "tuple", "snapshot", "wrong_tail"} {
		t.Run(name, func(t *testing.T) {
			kind := "success"
			if name == "wrong_tail" {
				kind = "error"
			}
			src, err := os.ReadFile("../ir/testdata/input/" + kind + "/closure_flow_" + name + ".tup")
			if err != nil {
				t.Fatal(err)
			}
			graph, err := Load(fixture(t, map[string]string{"app.tup": string(src)}))
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := graph.Check()
			if err != nil || !p.Valid() {
				t.Fatal(err, d.Formatted)
			}
			if kind == "error" {
				if len(d.Diagnostics) != 1 || len(p.Calls) != 1 || p.Calls[0].Indirect == nil {
					t.Fatal(d.Formatted, p.Calls)
				}
				for _, f := range p.Functions {
					if f.Storage.Valid() {
						t.Fatal("guard leaked constructor")
					}
				}
				return
			}
			if len(d.Diagnostics) != 0 || len(p.Calls) < 2 {
				t.Fatal(d.Formatted)
			}
			call := p.Calls[len(p.Calls)-1]
			e := call.Arguments[len(call.Arguments)-1].Callback.Expression
			reject := func(reason string) {
				t.Helper()
				if p.Valid() {
					t.Fatal("accepted " + reason)
				}
			}
			switch name {
			case "snapshot":
				first := p.Calls[1].Arguments[1].Callback.Expression
				if len(first.Captures) != 1 || len(e.Captures) != 2 || first.Body[0].Binding != e.Captures[0].Site.Primary.Start || e.Body[0].Binding != e.Captures[1].Site.Primary.Start {
					t.Fatal(first, e)
				}
				e.Body[0].Binding = first.Body[0].Binding
				reject("stale capture")
				history := e.Captures
				e.Captures = history[:1]
				reject("truncated capture history")
				e.Captures = history
				e.Body[0].Binding = e.Captures[1].Site.Primary.Start
				e.CaptureSites[1].Start++
				reject("wrong formation site")
				e.CaptureSites[1].Start--
				e.Captures[0].Mutable = false
				reject("immutable rebinding")
				e.Captures[0].Mutable = true
				old := e.Captures[1].Site
				e.Captures[1].Site = e.Site
				reject("future capture")
				e.Captures[1].Site = old
			case "branch":
				step := &e.Flow[0].Return[0]
				if !step.BranchIt || step.Type == e.TypeArguments[0] {
					t.Fatal(e)
				}
				step.BranchIt = false
				step.Parameter = "it"
				reject("outer it in branch")
				step.BranchIt = true
				step.Parameter = ""
			case "tuple":
				step := &e.Flow[1].Return[0]
				if step.Binding != e.Flow[0].Site.Primary.Start || step.InputMember != 2 {
					t.Fatal(e)
				}
				step.Binding++
				reject("wrong alias")
				step.Binding--
			default:
				if e.Definition.Valid() != (name == "named") || len(e.Flow) != 1 || len(e.Flow[0].Value) != 3 || e.Flow[0].Value[2].Operator != "lt?" {
					t.Fatal(e)
				}
				guard := &e.Flow[0]
				old := guard.Value[2].Callee
				guard.Value[2].Callee = 0
				reject("missing comparison provider")
				guard.Value[2].Callee = old
				saved := guard.Return
				guard.Return = nil
				reject("missing guard result")
				guard.Return = saved
			}
			if !p.Valid() {
				t.Fatal("restore failed")
			}
		})
	}
}
