package ir

import (
	"strings"
	"testing"
)

const loopTypes = conditionalTypes + `gt? = fn(a: Int,b: Int) Bool { internal.gt?(a.0,b.0) }
sub = fn(a: Int,b: Int) Int { internal.sub(a.0,b.0) }
`
const loopDown = loopTypes + `down = fn(x: Int) Int { for n = x; n > 0 { n - 1 } }`

func TestCheckedLoop(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, loopDown)
	if !p.Valid() || !strings.Contains(p.Dump(), "loop owner=") || len(p.Calls) != 2 {
		t.Fatalf("no checked loop: %d calls", len(p.Calls))
	}
	fn, _ := functionByName(p, "down")
	l, ok := p.LoopBody(fn.ID, fn.Result)
	gt, _ := functionByName(p, "gt?")
	sub, _ := functionByName(p, "sub")
	truth, _ := functionByName(p, "true?")
	if !ok || l.Result != 0 || len(l.Initial) != 1 || l.Initial[0].Operations[0].Uses[0].Parameter != 1 || l.Truth.Predicate != truth.ID {
		t.Fatal(l)
	}
	cond, step := l.Condition.Operations[0], l.Step[0].Operations[0]
	if cond.Plan.Function != gt.ID || cond.Uses[0].Parameter != 2 || cond.Plan.Arguments[1].Source.IntegerLiteral.Text != "0" || step.Plan.Function != sub.ID || step.Uses[0].Parameter != 2 || step.Plan.Arguments[1].Source.IntegerLiteral.Text != "1" {
		t.Fatal(l)
	}
}

const loopRotate = loopTypes + `rotate = fn(x: Int, y: Int, k: Int) Int {
 first, _, _ = for a, b, n = (x, y, k); n > 0 { (b, a, n - 1) }
 first
}`

func TestCheckedLoopTuple(t *testing.T) {
	for i, names := range []string{"first, _, _", "_, first, _", "_, _, first"} {
		p := buildParsedSignatureTestProgram(t, strings.Replace(loopRotate, "first, _, _", names, 1))
		fn, _ := functionByName(p, "rotate")
		l, ok := p.LoopBody(fn.ID, fn.Result)
		if !ok || !p.Valid() || l.Result != i || len(l.Initial) != 3 || l.Condition.Operations[0].Uses[0].Parameter != 6 {
			t.Fatalf("missing or wrong projected loop: %+v", l)
		}
		for j, want := range []int{5, 4, 6} {
			if l.Initial[j].Operations[0].Uses[0].Parameter != j+1 || l.Step[j].Operations[0].Uses[0].Parameter != want {
				t.Fatal(l)
			}
		}
	}
}
func TestCheckedLoopZeroAndShadow(t *testing.T) {
	src := strings.Replace(loopDown, "n = x; n > 0 { n - 1 }", "x = x; x > 0; x - 1 {}", 1)
	p := buildParsedSignatureTestProgram(t, src)
	fn, _ := functionByName(p, "down")
	l, ok := p.LoopBody(fn.ID, fn.Result)
	if !ok || len(fn.Parameters) != 1 || l.Initial[0].Operations[0].Uses[0].Parameter != 1 || l.Condition.Operations[0].Uses[0].Parameter != 2 || l.Step[0].Operations[0].Uses[0].Parameter != 2 {
		t.Fatal(l)
	}
	src = strings.Replace(loopDown, "n = x", "n = 0", 1)
	p = buildParsedSignatureTestProgram(t, src)
	fn, _ = functionByName(p, "down")
	l, ok = p.LoopBody(fn.ID, fn.Result)
	if !ok || l.Initial[l.Result].Operations[0].Integer.IntegerLiteral.Text != "0" || !l.Initial[0].constructor.Valid() {
		t.Fatal(l)
	}
}

func TestCheckedLoopLocal(t *testing.T) {
	src := strings.Replace(loopRotate, "{ (b, a, n - 1) }", "{ z = n - 1\n (b, a, z) }", 1)
	p := buildParsedSignatureTestProgram(t, src)
	fn, _ := functionByName(p, "rotate")
	l, ok := p.LoopBody(fn.ID, fn.Result)
	if !ok || !p.Valid() || len(p.Calls) != 2 || l.Step[2].Operations[0].Uses[0].Parameter != 7 {
		t.Fatal(l)
	}
}

func TestCheckedLoopLocalEvidence(t *testing.T) {
	src := strings.Replace(loopRotate, "(b, a, n - 1)", "n = n - 1\n x = sub(x, n)\n (x, n, n)", 1)
	p := buildParsedSignatureTestProgram(t, src)
	fn, _ := functionByName(p, "rotate")
	l, ok := p.LoopBody(fn.ID, fn.Result)
	if !ok || !p.Valid() || len(l.Locals) != 2 || len(p.Calls) != 3 || !strings.Contains(p.Dump(), "local n definition=") {
		t.Fatal(l)
	}
	for _, local := range l.Locals {
		d := local.Definition
		if src[d.Start:d.End] != local.Name {
			t.Fatal(local)
		}
	}
	first, second := l.Locals[0].Value.Operations[0], l.Locals[1].Value.Operations[0]
	if first.Uses[0].Parameter != 6 || second.Uses[0].Parameter != 1 || second.Uses[1].Parameter != 7 || l.Step[0].Operations[0].Uses[0].Parameter != 8 || l.Step[1].Operations[0].Uses[0].Parameter != 7 || l.Step[2].Operations[0].Uses[0].Parameter != 7 {
		t.Fatal(l)
	}
	first.Plan.Arguments[1].Source.IntegerLiteral.Magnitude[0]++
	second.Uses[0].Parameter = 0
	l.Locals[0].Name = "bad"
	if !p.Valid() {
		t.Fatal("aliased locals")
	}
	for name, corrupt := range map[string]func(*CheckedLoop){
		"file":      func(l *CheckedLoop) { l.Locals[0].Definition.File++ },
		"length":    func(l *CheckedLoop) { l.Locals[0].Definition.End++ },
		"order":     func(l *CheckedLoop) { l.Locals[1].Definition = l.Locals[0].Definition },
		"rhs":       func(l *CheckedLoop) { l.Locals[0].Definition = l.Locals[0].Value.Operations[0].Uses[0].Origin },
		"forward":   func(l *CheckedLoop) { l.Locals[0].Value.Operations[0].Uses[0].Parameter = 7 },
		"shadow":    func(l *CheckedLoop) { l.Step[1].Operations[0].Uses[0].Parameter = 6 },
		"condition": func(l *CheckedLoop) { l.Condition.Operations[0].Uses[0].Parameter = 7 },
		"plan":      func(l *CheckedLoop) { l.Locals[0].Value.Operations[0].Plan.Function = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			p := buildParsedSignatureTestProgram(t, src)
			fn, _ := functionByName(p, "rotate")
			corrupt(fn.loop)
			if _, ok := p.LoopBody(fn.ID, fn.Result); ok || p.Valid() {
				t.Fatal("accepted forged local")
			}
		})
	}
}

func TestCheckedLoopLocalDeniedWrites(t *testing.T) {
	for _, name := range []string{"z", "n", "x"} {
		for _, rhs := range []string{"n - 1", "sub(n, n)", "1", "missing", "1 / 0", "sub(n, missing)", "sub(sub(missing, n), n)", "sub(n, 1 / 0)", "missing > 0", "n > missing", "gt?(missing, 0)"} {
			src := strings.Replace(loopDown, "{ n - 1 }", "{ "+name+" = n - 1\n "+name+" = "+rhs+"\n "+name+" }", 1)
			p, r := buildSelectiveFunctions(t, "lib", "", src)
			want := map[string]int{"BODY_DUPLICATE_BINDING": 1}
			if strings.Contains(rhs, "missing") {
				want["BODY_UNDEFINED_IDENTIFIER"] = 1
			}
			if strings.Contains(rhs, "1 / 0") {
				want["INTEGER_DIVISION_BY_ZERO"] = 1
			}
			for _, d := range r.Diagnostics {
				want[string(d.Code)]--
			}
			for _, n := range want {
				if n != 0 {
					t.Errorf("%s = %s: %v", name, rhs, r.Formatted)
					break
				}
			}
			fn, _ := functionByName(p, "down")
			if fn.loop != nil || len(p.Calls) != 0 {
				t.Fatal("published rejected write")
			}
		}
	}
}

func TestCheckedLoopLocalErrors(t *testing.T) {
	src := strings.Replace(loopRotate, "n > 0 { (b, a, n - 1) }", `later > 0 {
  z = absent - 1
  later = z - 1
  k = other - 1
  (later, missing, k)
 }`, 1)
	p, r := buildSelectiveFunctions(t, "lib", "", src)
	fn, _ := functionByName(p, "rotate")
	want := []string{"later", "absent", "other", "missing"}
	if len(r.Diagnostics) != len(want) || fn.loop != nil || len(p.Calls) != 0 || !p.Valid() {
		t.Fatal(r.Formatted)
	}
	for i, s := range want {
		if r.Diagnostics[i].Code != "BODY_UNDEFINED_IDENTIFIER" || !strings.Contains(r.Formatted[i], s) {
			t.Fatal(r.Formatted)
		}
	}
	for _, f := range p.Functions {
		if f.Storage.Valid() {
			t.Fatal("leaked constructor")
		}
	}
}

func TestCheckedLoopIndependentErrors(t *testing.T) {
	src := strings.Replace(loopDown, "n > 0 { n - 1 }", "absent > 0 { n - missing }", 1)
	p, r := buildSelectiveFunctions(t, "lib", "", src)
	if len(p.Calls) != 0 || len(r.Diagnostics) != 2 || !strings.Contains(r.Formatted[0], "absent") || !strings.Contains(r.Formatted[1], "missing") {
		t.Fatal(r.Formatted)
	}
}

func TestCheckedLoopProjectedStep(t *testing.T) {
	const src = loopRotate + `
triple = fn(a: Int,b: Int,n: Int) (Int, Int, Int) { (a,b,n) }`
	for _, tc := range []struct{ condition, step, want string }{
		{"n > 0", "a - 1", "BODY_LOOP_SHAPE"},
		{"n > 0", "bad = n / (1 / 0)\n bad.abs(1)", "INTEGER_DIVISION_BY_ZERO"},
		{"n > 0", "bad = n / (1 / 0)\n bad.abs().missing()", "INTEGER_DIVISION_BY_ZERO"},
		{"n > 0", "bad = n / (1 / 0)\n bad.abs(missing)", "INTEGER_DIVISION_BY_ZERO;BODY_UNDEFINED_IDENTIFIER"},
		{"n > 0", "sub(a,b)", "BODY_LOOP_SHAPE"},
		{"bad > 0", "a - 1", "BODY_UNDEFINED_IDENTIFIER;BODY_LOOP_SHAPE"},
		{"n > 0", "missing", "BODY_UNDEFINED_IDENTIFIER"},
		{"n > 0", "1 / 0", "INTEGER_DIVISION_BY_ZERO"},
		{"n > 0", "triple(a,b,n)", ""},
		{"n > 0", "n > 1", "BODY_LOOP_SHAPE"},
		{"n > 0", "z = n - 1\n z > 0", "BODY_LOOP_SHAPE"},
		{"n > 0", "z = absent - 1\n z > 1", "BODY_UNDEFINED_IDENTIFIER"},
		{"n > 0", "z = absent - 1\n gt?(z,0)", "BODY_UNDEFINED_IDENTIFIER"},
		{"n > 0", "z = absent - 1\n z > missing", "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"n > 0", "z = absent - 1\n n > z", "BODY_UNDEFINED_IDENTIFIER"},
		{"n > 0", "z = absent - 1\n z > sub(missing,n)", "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"n > 0", "z = absent - 1\n z > 1 / 0", "BODY_UNDEFINED_IDENTIFIER;INTEGER_DIVISION_BY_ZERO"},
		{"n > 0", "z = absent - 1\n sub(missing,n) > z", "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"n > 0", "z = n - 1\n z = missing > 0\n (b,a,z)", "BODY_UNDEFINED_IDENTIFIER;BODY_DUPLICATE_BINDING"},
		{"n > 0", "z = absent - 1\n (z > 0,missing,1 / 0)", "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER;INTEGER_DIVISION_BY_ZERO"},
		{"n > 0", "gt?(n,0)", "BODY_LOOP_SHAPE"},
		{"n > 0", "missing > 1", "BODY_UNDEFINED_IDENTIFIER"},
		{"bad > 0", "missing > 1", "BODY_UNDEFINED_IDENTIFIER;BODY_UNDEFINED_IDENTIFIER"},
		{"n > 0", "(b,missing)", "BODY_UNDEFINED_IDENTIFIER;BODY_LOOP_SHAPE"},
		{"n > 0", "(missing,1 / 0)", "BODY_UNDEFINED_IDENTIFIER;INTEGER_DIVISION_BY_ZERO;BODY_LOOP_SHAPE"},
	} {
		t.Run(tc.condition+"/"+tc.step, func(t *testing.T) {
			replace := strings.NewReplacer("n > 0", tc.condition, "(b, a, n - 1)", tc.step)
			p, r := buildSelectiveFunctions(t, "lib", "", replace.Replace(src))
			fn, found := functionByName(p, "rotate")
			var codes []string
			for _, d := range r.Diagnostics {
				codes = append(codes, d.Code)
			}
			if !found || !p.Valid() || fn.loop != nil || len(p.Calls) != 0 || strings.Join(codes, ";") != tc.want {
				t.Fatalf("want %s and no loop or calls, got %v, loop=%v calls=%d", tc.want, r.Formatted, fn.loop, len(p.Calls))
			}
		})
	}
}

func TestCheckedLoopReject(t *testing.T) {
	for _, tc := range []struct{ src, old, repl, want string }{
		{loopRotate, "b, a, n - 1", "b, a", "BODY_LOOP_SHAPE"},
		{loopRotate, "(b, a, n - 1)", "a", "BODY_LOOP_SHAPE"},
		{loopRotate, "(x, y, k)", "(x, y)", "BODY_LOOP_SHAPE"},
		{loopDown, "n = x; n > 0 { n - 1 }", "sub = x; sub > 0 { sub - 1 }", ""},
		{loopRotate, "first, _, _", "first, _", "BODY_LOOP_SHAPE"},
		{loopRotate, "a, b, n = (x, y, k); n > 0 { (b, a, n - 1) }", "state = (x,y,k); k > 0 { state }", ""},
		{loopRotate, "b, a, n - 1", "b, a, gt?(n,0)", "BODY_LOOP_SHAPE"},
		{loopRotate, "n - 1", "missing - 1", "BODY_UNDEFINED_IDENTIFIER"},
		{loopRotate, "n > 0", "missing > 0", "BODY_UNDEFINED_IDENTIFIER"},
		{loopRotate, "x, y, k);", "x, a, k);", "BODY_UNDEFINED_IDENTIFIER"},
		{loopRotate, "a, b, n =", "a, a, n =", ""},
		{loopRotate, "n > 0", "n", ""},
		{loopRotate, "{ (b, a, n - 1) }", "{ z = mut n - 1\n (b, a, z) }", ""},
		{loopDown, "{ n - 1 }", "; z { z = n - 1 }", ""},
		{loopDown, "{ n - 1 }", "{ sub = n - 1\n sub - 1 }", ""},
		{loopDown, "{ n - 1 }", "{ z = 1 + 2\n n - z }", ""},
		{loopDown, "{ n - 1 }", "{ z = 9223372036854775808\n n - (z - 9223372036854775807) }", ""},
		{loopDown, "{ n - 1 }", "{ z = n - 1\n missing - z }", "BODY_UNDEFINED_IDENTIFIER"},
		{loopDown, "{ n - 1 }", "{ z = n - 1\n z > 0 }", "BODY_LOOP_SHAPE"},
		{loopDown, "{ n - 1 }", "{ z = n - 1\n z = z - 1\n z }", "BODY_DUPLICATE_BINDING"},
		{loopDown, "n - 1", "(n, n)", "BODY_LOOP_SHAPE"},
		{loopDown, "n - 1", "n > 1", "BODY_LOOP_SHAPE"},
		{loopDown, "sub = fn", "sub = fx", "BODY_EFFECT"},
		{loopDown, "gt? = fn", "gt? = fx", "BODY_EFFECT"},
		{loopDown, "n = x", "n = n", "BODY_UNDEFINED_IDENTIFIER"},
	} {
		t.Run(tc.repl, func(t *testing.T) {
			src := strings.Replace(tc.src, tc.old, tc.repl, 1)
			p, r := buildSelectiveFunctions(t, "lib", "", src)
			name := "rotate"
			if tc.src == loopDown {
				name = "down"
			}
			fn, found := functionByName(p, name)
			if !found || !p.Valid() || fn.loop != nil || len(p.Calls) != 0 {
				t.Fatalf("published rejected loop: %v %v", fn.loop, p.Calls)
			}
			for _, f := range p.Functions {
				if f.Storage.Valid() {
					t.Fatal("leaked constructor")
				}
			}
			if tc.want == "" && len(r.Diagnostics) != 0 || tc.want != "" && (len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != tc.want) {
				t.Fatalf("want %s, got %v", tc.want, r.Formatted)
			}
		})
	}
}

func TestCheckedLoopUnusedLocalName(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, strings.Replace(loopDown, "{ n - 1 }", "{ tmp = n - 1\n n - 1 }", 1))
	fn, _ := functionByName(p, "down")
	if fn.loop == nil || !p.Valid() {
		t.Fatal("missing valid loop")
	}
	fn.loop.Locals[0].Name = "a b"
	if _, ok := p.LoopBody(fn.ID, fn.Result); ok || p.Valid() {
		t.Fatal("malformed local accepted")
	}
}

func TestCheckedLoopUnusedName(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, strings.Replace(loopRotate, "b, a, n - 1", "b, b, n - 1", 1))
	fn, _ := functionByName(p, "rotate")
	if _, ok := p.LoopBody(fn.ID, fn.Result); !ok || !p.Valid() {
		t.Fatal("missing valid loop with unused a")
	}
	fn.loop.names[0] = "a b"
	if _, ok := p.LoopBody(fn.ID, fn.Result); ok {
		t.Error("LoopBody accepted malformed unused name")
	}
	if p.Valid() {
		t.Error("Valid accepted malformed unused name")
	}
}

func TestCheckedLoopEvidence(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, loopRotate)
	fn, _ := functionByName(p, "rotate")
	if _, ok := p.LoopBody(fn.ID, 0); ok {
		t.Fatal("accepted wrong Int")
	}
	q, ok := p.LoopBody(fn.ID, fn.Result)
	if !ok {
		t.Fatal("loop not checked")
	}
	q.names[0] = "bad"
	q.Initial[0].Operations[0].Uses[0].Name = "bad"
	q.Condition.Operations[0].Plan.Arguments[1].Source.IntegerLiteral.Text = "1"
	q.Step[2].Operations[0].Plan.Arguments[1].Source.IntegerLiteral.Magnitude[0]++
	q.Step[0] = CheckedRegion{}
	if _, ok := p.LoopBody(fn.ID, fn.Result); !ok || !p.Valid() {
		t.Fatal("query aliases checked evidence")
	}
	for name, corrupt := range map[string]func(*CheckedLoop){
		"owner":        func(l *CheckedLoop) { l.owner++ },
		"scope":        func(l *CheckedLoop) { l.scope++ },
		"origin":       func(l *CheckedLoop) { l.Origin.File++ },
		"step arity":   func(l *CheckedLoop) { l.Step = l.Step[:2] },
		"slot":         func(l *CheckedLoop) { l.Result = 3 },
		"step order":   func(l *CheckedLoop) { l.Step[0], l.Step[1] = l.Step[1], l.Step[0] },
		"initial read": func(l *CheckedLoop) { l.Initial[0].Operations[0].Uses[0].Parameter = 4 },
		"step read":    func(l *CheckedLoop) { l.Step[0].Operations[0].Uses[0].Parameter = 4 },
		"binding":      func(l *CheckedLoop) { l.names[0] = "b" },
		"predicate":    func(l *CheckedLoop) { l.Truth.Predicate = 0 },
		"comparison":   func(l *CheckedLoop) { l.Condition.Operations[0].Plan.Function = 0 },
		"literal":      func(l *CheckedLoop) { l.Step[2].Operations[0].Plan.Arguments[1].Source.IntegerLiteral.Magnitude[0]++ },
	} {
		t.Run(name, func(t *testing.T) {
			p := buildParsedSignatureTestProgram(t, loopRotate)
			fn, _ := functionByName(p, "rotate")
			corrupt(fn.loop)
			if _, ok := p.LoopBody(fn.ID, fn.Result); ok || p.Valid() {
				t.Fatal("accepted forged loop")
			}
		})
	}
}
func TestCheckedLoopOrdinaryOperands(t *testing.T) {
	src := strings.Replace(loopDown, "n = x; n > 0 { n - 1 }", "n = sub(x,1); n > x { sub(n - x, 1 + 2) }", 1)
	p := buildParsedSignatureTestProgram(t, src)
	fn, _ := functionByName(p, "down")
	l, ok := p.LoopBody(fn.ID, fn.Result)
	if !ok || !p.Valid() || len(l.Step[0].Operations) != 2 {
		t.Fatal(l)
	}
	op := l.Step[0].Operations
	if op[0].Uses[0].Parameter != 2 || op[0].Uses[1].Parameter != 1 || op[1].Uses[0].Definition != 1 || op[1].Plan.Arguments[1].Source.FoldedSource != "1 + 2" || op[0].Plan.Function != op[1].Plan.Function || op[0].Plan.Function != l.Initial[0].Operations[0].Plan.Function {
		t.Fatal(op)
	}
}
