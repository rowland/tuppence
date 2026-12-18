package compiler

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

// Each template remains live across the intervening definitions. Use it
// immediately at I16 and again in reverse at I64, or twice via real debug.
func scaleTarget(t testing.TB, n int, core, bad bool) ir.CompilationTarget {
	dir := t.TempDir()
	target := ir.CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: dir + "/app", ModuleRoots: ir.ModuleResolutionConfig{ProgramRoot: dir}}
	var src strings.Builder
	small, wide := "small", "wide"
	if core {
		target.PrologPaths = []string{DefaultProlog}
		target.PrologExclusions = []string{DefaultProlog}
		small, wide = "debug", "debug"
	} else {
		src.WriteString(`Narrow = type(internal.I16)
Wide = type(internal.I64)
small = fx(x: Narrow) Narrow { x }
wide = fx(x: Wide) Wide { x }
`)
	}
	src.WriteString("main = fx() _ {\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&src, "v%d = %d\n%s(v%d)\n", i, i+1, small, i)
	}
	for i := n - 1; i >= 0; i-- {
		fmt.Fprintf(&src, "%s(v%d)\n", wide, i)
	}
	if bad {
		fmt.Fprintf(&src, "%s(missing)\n", wide)
	}
	src.WriteString("}\n")
	if err := os.WriteFile(target.PrimaryPath+".tup", []byte(src.String()), 0600); err != nil {
		t.Fatal(err)
	}
	return target
}

func scaleLoad(t testing.TB, target ir.CompilationTarget) *Graph {
	g, err := Load(target)
	if err != nil {
		t.Fatal(err)
	}
	return g
}
func scaleCheck(t testing.TB, g *Graph) ir.IndexedProgram {
	p, report, err := g.Check()
	if err != nil || len(report.Diagnostics) != 0 {
		t.Fatalf("check: %v %v", err, report.Formatted)
	}
	return p
}

func verifyScaledBody(t testing.TB, p ir.IndexedProgram, n int, core bool) {
	t.Helper()
	if !p.Valid() {
		t.Fatal("invalid snapshot")
	}
	var b *ir.CheckedBody
	for _, fn := range p.Functions {
		decl, _ := p.Declarations.Find(fn.Declaration)
		if decl.Name == "main" {
			b = fn.StraightLine
			if b == nil || b.Owner != fn.ID {
				t.Fatal("missing checked main")
			}
			break
		}
	}
	if b == nil || b.Unsupported.Valid() || len(b.Operations) != 3*n || b.Result != 3*n {
		t.Fatalf("expected complete %d-operation main", 3*n)
	}
	calls := make(map[ir.ExprID]ir.CallExpr)
	for _, call := range p.Calls {
		if call.Scope == b.Scope {
			calls[call.ID] = call
		}
	}
	if len(calls) != 2*n {
		t.Fatalf("got %d calls for %d bindings", len(calls), n)
	}
	checkUse := func(pos, i int, name, typ string, storage ir.StorageKind) {
		t.Helper()
		if core {
			name, typ, storage = "debug", "Int64", ir.StorageI64
		}
		op := b.Operations[pos]
		call, ok := calls[op.Call]
		delete(calls, op.Call)
		if !ok || call.Name != name || call.Origin.Primary != op.Origin || op.Effect != ir.Effectful || len(op.Uses) != 1 || len(op.Plan.Arguments) != 1 {
			t.Fatalf("op %d: want distinct %s call, got %+v", pos+1, name, op)
		}
		use, arg := op.Uses[0], op.Plan.Arguments[0]
		if use.Name != fmt.Sprintf("v%d", i) || use.Definition != 2*i+1 || use.Parameter != 0 || arg.Source.IntegerLiteral == nil || arg.Source.IntegerLiteral.Text != fmt.Sprint(i+1) || !arg.Source.LiteralTemplate {
			t.Fatalf("op %d: wrong v%d use: %+v %+v", pos+1, i, use, arg)
		}
		fn, _ := p.Functions.Find(op.Plan.Function)
		decl, _ := p.Declarations.Find(fn.Declaration)
		ctor, _ := p.Functions.Find(arg.Constructor)
		target, _ := p.Types.Find(ctor.Result)
		if decl.Name != name || len(fn.Parameters) != 1 || fn.Parameters[0].Type != target.ID || target.Name != typ || arg.Adaptation != ir.AdaptLiteral || arg.Storage != storage || ctor.Storage != storage || op.Result != fn.Result || (!core && op.Result != target.ID) {
			t.Fatalf("op %d: want %s via %s, got %+v", pos+1, name, typ, op)
		}
	}
	for i := 0; i < n; i++ {
		op := b.Operations[2*i]
		if op.Name != fmt.Sprintf("v%d", i) || op.Integer == nil || op.Integer.IntegerLiteral == nil || op.Integer.IntegerLiteral.Text != fmt.Sprint(i+1) {
			t.Fatalf("definition %d: %+v", i, op)
		}
		checkUse(2*i+1, i, "small", "Narrow", ir.StorageI16)
		checkUse(2*n+i, n-1-i, "wide", "Wide", ir.StorageI64)
	}
}

func TestCheckedBodyScale(t *testing.T) {
	// Guard allocation growth, not elapsed time. Four times as many live
	// bindings should be near 4x; allow 6x for table growth and toolchain
	// variation. Allocation-free scans are visible only in the benchmark.
	measure := func(n int) (float64, float64) {
		g := scaleLoad(t, scaleTarget(t, n, false, false))
		var p ir.IndexedProgram
		check := testing.AllocsPerRun(2, func() { p = scaleCheck(t, g) })
		verifyScaledBody(t, p, n, false)
		valid := testing.AllocsPerRun(2, func() {
			if !p.Valid() {
				t.Fatal("invalid snapshot")
			}
		})
		return check, valid
	}
	c1, v1 := measure(32)
	c2, v2 := measure(128)
	if c2 > 6*c1 || v2 > 6*v1 {
		t.Fatalf("allocations 32 -> 128 bindings: Check %.0f -> %.0f, Valid %.0f -> %.0f (limit 6x)", c1, c2, v1, v2)
	}
}

func TestCheckedBodyLateInvalid(t *testing.T) {
	target := scaleTarget(t, 128, false, true)
	p, r, err := scaleLoad(t, target).Check()
	if err != nil || !p.Valid() || len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "PARSED_CALL_ARGS_UNSUPPORTED" {
		t.Fatalf("check: %v %v", err, r.Formatted)
	}
	src, err := os.ReadFile(target.PrimaryPath + ".tup")
	if err != nil {
		t.Fatal(err)
	}
	span := r.Diagnostics[0].Origin.Primary
	if string(src[span.Start:span.End]) != "wide(missing)" {
		t.Fatal(r.Formatted)
	}
	for _, fn := range p.Functions {
		decl, _ := p.Declarations.Find(fn.Declaration)
		if decl.Name == "main" {
			if b := fn.StraightLine; b != nil && (len(b.Operations) != 0 || b.Result != 0) {
				t.Fatal("published partial body")
			}
			return
		}
	}
	t.Fatal("lost main declaration")
}

// go test ./compiler -run '^$' -bench CheckedBodyScale -benchmem -benchtime=1x
func BenchmarkCheckedBodyScale(b *testing.B) {
	for _, core := range []bool{false, true} {
		for _, n := range []int{2, 32, 128, 512, 1024} {
			b.Run(fmt.Sprintf("core=%v/%d", core, n), func(b *testing.B) {
				target := scaleTarget(b, n, core, false)
				b.Run("Load", func(b *testing.B) {
					for b.Loop() {
						scaleLoad(b, target)
					}
				})
				g := scaleLoad(b, target)
				var p ir.IndexedProgram
				b.Run("Check", func(b *testing.B) {
					for b.Loop() {
						p = scaleCheck(b, g)
					}
					verifyScaledBody(b, p, n, core)
				})
				b.Run("Valid", func(b *testing.B) {
					if p.Functions == nil {
						p = scaleCheck(b, g)
						verifyScaledBody(b, p, n, core)
					}
					for b.Loop() {
						if !p.Valid() {
							b.Fatal("invalid")
						}
					}
				})
			})
		}
	}
}
