package ir

import (
	"strings"
	"testing"
)

const scalarTruth = `@bool
Int = type(internal.I64)
@bool
Bool = type(internal.BOOL)
true?[Bool,Bool] = fn(b:Bool) Bool { b }
lt? = fn(a:Int,b:Int) Bool { internal.lt?(a.0,b.0) }
true?[Bool,Int] = fn(x:Int) Bool { lt?(x,0) }
trace = fx(x:Int) Int { x }
`

func TestCheckedFallback(t *testing.T) {
	for _, ann := range []string{"@bool", "@false", "@true"} {
		for _, body := range []string{"a || b || c", "return trace(a) || trace(b) || trace(c)", "v = trace(a)\n u = v\n u || u || trace(c)"} {
			src := strings.Replace(scalarTruth, "@bool", ann, 1) + `choose = fx(a:Int,b:Int,c:Int) Int { ` + body + ` }`
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			if !p.Valid() || len(d.Diagnostics) > 0 {
				t.Fatal(d.Formatted)
			}
			f, _ := functionByName(p, "choose")
			if f.StraightLine == nil || f.StraightLine.Unsupported.Valid() {
				t.Fatal(ann, body, "missing checked chain")
			}
			b := f.StraightLine
			tests := b.FallbackTests()
			plan, ok := p.PlanTruthTest(f.Result)
			if !ok || len(tests) != 2 || tests[0] != plan || tests[1] != plan || plan.Predicate.Valid() != (ann == "@bool") {
				t.Fatal(ann, tests)
			}
			tests[1] = TruthPlan{Mode: TruthRuntime}
			if p.Valid() {
				t.Fatal("forged truth")
			}
			tests[1] = plan
			b.fallback = tests[:1]
			if p.Valid() {
				t.Fatal("dropped operand")
			}
			b.fallback = nil
			if p.Valid() {
				t.Fatal("lost short circuit", ann, body)
			}
			b.fallback = tests
			first := b.fallbackStart
			b.fallbackStart = 0
			if p.Valid() {
				t.Fatal("lost fallback boundary")
			}
			b.fallbackStart = first
			if strings.HasPrefix(body, "v =") {
				if len(b.Operations) != 5 || b.Operations[2].Uses[0].Definition != 2 || b.Operations[3].Uses[0].Definition != 2 {
					t.Fatal("alias replayed")
				}
			}
			if !p.Valid() {
				t.Fatal("failed to restore")
			}

			for _, g := range p.Functions {
				if decl, _ := p.Declarations.Find(g.Declaration); decl.Name == "true?" && g.Parameters[0].Type == f.Result && (g.StraightLine == nil || g.StraightLine.Unsupported.Valid()) {
					t.Fatal("predicate missing")
				}
			}
		}
	}
}
func TestCheckedFallbackBoundary(t *testing.T) {
	for _, tc := range []struct{ expr, code string }{
		{"x || y", ""}, {"x || pass(y)", ""}, {"pass(y) || x", "BODY_RESULT_MISMATCH"}, {"x || missing", "BODY_UNDEFINED_IDENTIFIER"}, {"x || pass[Missing](y)", "TYPE_NOT_FOUND"}, {"x || trace(x)", "BODY_EFFECT"},
	} {
		src := strings.Replace(scalarTruth, "@bool", "@true", 1) + `Other = type(internal.I64)
pass = fn(y:Other) Other { y }
choose = fn(x:Int,y:Other) Int { ` + tc.expr + ` }`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, _ := functionByName(p, "choose")
		if !p.Valid() || f.StraightLine != nil || !(tc.code == "" && len(d.Diagnostics) == 0 || len(d.Diagnostics) == 1 && d.Diagnostics[0].Code == tc.code) {
			t.Error(tc, d.Formatted, f.StraightLine != nil)
		}
	}
}
