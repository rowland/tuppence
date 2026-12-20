package ir

import (
	"strings"
	"testing"
)

const dependentLoop = arrayShl + `flip = fn(n: Int) String {
    digits = "A\0é"
    cap = n + 0
    reversed, count = for acc, size = (array(Byte, cap), 0); size < n {
        digit = size + 0
        b = digits[digit] || { return "!" }
        (acc << b, size + 1)
    }
    source = String(reversed)
    ordered, _ = for out, remaining = (array(Byte, cap), count); remaining > 0 {
        i = remaining - 1
        next = source[i] || { return "?" }
        (out << next, i)
    }
    String(ordered)
}
`

func TestStringLoopUFCSFrame(t *testing.T) {
	for _, tc := range []struct{ name, src, receiver string }{
		{"copy", strings.Replace(forwardCopy, "j + 0", "j.add(0)", 1), "j"},
		{"flip", strings.Replace(dependentLoop, "remaining - 1", "remaining.sub(1)", 1), "remaining"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+tc.src)
			f, _ := functionByName(p, tc.name)
			integer := f.Parameters[0].Type
			l, ok := p.LoopBody(f.ID, integer)
			if !ok || !p.Valid() || len(d.Diagnostics) != 0 {
				t.Fatal(d.Formatted, ok, p.Valid())
			}
			stage := f.loop
			if tc.name == "flip" {
				stage = stage.Next
			}
			op := &stage.Locals[0].Value.Operations[0]
			for i := range p.Calls {
				c := &p.Calls[i]
				if c.ID != op.Call {
					continue
				}
				if c.Receiver != tc.receiver || c.Arguments[0].Type != integer || integer == l.ReturnType {
					t.Fatal(c)
				}
				orphan := *c
				orphan.ID = p.scanNextCallExprID()
				unowned := p
				unowned.Calls = append(unowned.Calls, orphan)
				if unowned.Valid() {
					t.Fatal("accepted receiver with no owning operation")
				}
				reject := func() {
					t.Helper()
					if _, ok := p.LoopBody(f.ID, integer); ok || p.Valid() {
						t.Fatal("accepted forged receiver")
					}
				}
				c.Arguments[0].Type = f.Result
				reject()
				c.Arguments[0].Type = integer
				op.Uses[0].Parameter = 1 // same type, different binding
				reject()
				return
			}
			t.Fatal("missing UFCS call")
		})
	}
}

func TestNonLoopUFCSFrame(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+`inc = fn(x: Int) Int { x.add(1) }`)
	if !p.Valid() || len(d.Diagnostics) != 0 {
		t.Fatal(d.Formatted)
	}
	for i := range p.Calls {
		c := &p.Calls[i]
		if c.Receiver == "x" {
			c.Receiver = "j"
			c.receiverToken.name = "j"
			if p.Valid() {
				t.Fatal("accepted non-parameter receiver")
			}
			return
		}
	}
	t.Fatal("missing UFCS call")
}

func TestDependentLoop(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+dependentLoop)
	f, _ := functionByName(p, "flip")
	integer := f.Parameters[0].Type
	l, ok := p.LoopBody(f.ID, integer)
	if !ok || !p.Valid() || len(d.Diagnostics) != 0 {
		t.Fatal(d.Formatted, ok)
	}
	next := l.Next
	if next == nil || next.Next != nil || len(next.Prefix) != 0 || len(l.Prefix) != 2 || l.Result != 0 || next.Result != 0 || l.Construction.Binding.Name != "source" || l.Construction.Function != next.Construction.Function || next.Construction.Binding != (LoopOutput{}) {
		t.Fatal(p.Dump())
	}
	ctor, _ := p.findFunction(l.Construction.Function)
	count := next.Initial[1].Operations[0].Uses[0]
	read := next.Locals[1].Value.Operations[0]
	if !ctor.GeneratedConstructor || count.Parameter != 5 || count.Origin != l.Outputs[1].Use || read.Uses[0].Origin != l.Construction.Binding.Use || read.Uses[0].Parameter != 6 || read.Uses[1].Parameter != 9 || next.Initial[0].Operations[0].Uses[0].Parameter != 3 || next.Step[0].Operations[0].Uses[1].Parameter != 10 || read.Index.Fallback.StringLiteral.Value != "?" {
		t.Fatal(p.Dump())
	}
	read.Index.Fallback.StringLiteral.Value = "!"
	l.Construction.Binding.Name = "digits"
	next.Initial[1].Operations[0].Uses[0].Parameter = 1
	if _, ok := p.LoopBody(f.ID, integer); !ok || !p.Valid() {
		t.Fatal("query aliases snapshot")
	}
	for i, mutate := range []func(*CheckedLoop){
		func(l *CheckedLoop) { l.Next = nil }, func(l *CheckedLoop) { l.Next = l },
		func(l *CheckedLoop) { l.terminalReads = []BodyUse{{Name: "stale"}} },
		func(l *CheckedLoop) { l.Next.terminalReads = []BodyUse{{Name: "stale"}} },
		func(l *CheckedLoop) { l.Next.Step = nil }, func(l *CheckedLoop) { l.Next.Origin.End++ },
		func(l *CheckedLoop) { l.Outputs[1].Use.Start++ }, func(l *CheckedLoop) { l.Construction.Binding.Definition.Start++ },
		func(l *CheckedLoop) { l.Construction.Function = f.ID }, func(l *CheckedLoop) { l.Next.Construction.Function = f.ID },
		func(l *CheckedLoop) { u := &l.Next.Initial[1].Operations[0].Uses[0]; u.Name, u.Parameter = "cap", 3 },
		func(l *CheckedLoop) {
			u := &l.Next.Locals[1].Value.Operations[0].Uses[0]
			u.Name, u.Parameter = "digits", 2
		},
	} {
		saved := *f.loop
		*f.loop = *f.loop.cloneStages()
		mutate(f.loop)
		if _, ok := p.LoopBody(f.ID, integer); ok || p.Valid() {
			t.Errorf("accepted corruption %d", i)
		}
		*f.loop = saved
	}
}

func TestDependentLoopDumpMalformed(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+dependentLoop)
	f, ok := functionByName(p, "flip")
	if !ok || f.loop == nil || f.loop.Next == nil || len(d.Diagnostics) != 0 {
		t.Fatal(d.Formatted)
	}
	f.loop.Construction = nil
	if got := p.Dump(); strings.Count(got, "  loop owner=") != 2 || !strings.Contains(got, "  bind construction <missing>\n") {
		t.Fatal(got)
	}
	f.loop.Next.Next = f.loop
	if got := p.Dump(); strings.Count(got, "  loop owner=") != 2 || strings.Count(got, "  loop <cycle>\n") != 1 {
		t.Fatal(got)
	}
}

func TestDependentLoopLogicalOrder(t *testing.T) {
	src := strings.NewReplacer("reversed, count", "count, reversed", "acc, size = (array(Byte, cap), 0)", "size, acc = (0, array(Byte, cap))", "acc << b, size + 1", "size + 1, acc << b").Replace(dependentLoop)
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+src)
	f, _ := functionByName(p, "flip")
	l, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
	if !ok || !p.Valid() || len(d.Diagnostics) != 0 || l.Result != 1 || l.Next.Initial[1].Operations[0].Uses[0].Parameter != 4 {
		t.Fatal(d.Formatted)
	}
}

func TestDependentLoopThreeStages(t *testing.T) {
	middle := `    again, length = for acc, size = (array(Byte, cap), 0); size < count {
        digit = size + 0
        b = source[digit] || { return "!" }
        (acc << b, size + 1)
    }
    text = String(again)
`
	src := strings.NewReplacer("    ordered, _", middle+"    ordered, _", "cap), count", "cap), length", "source[i]", "text[i]").Replace(dependentLoop)
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+src)
	f, _ := functionByName(p, "flip")
	l, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
	if !ok || !p.Valid() || len(d.Diagnostics) != 0 || l.Next.Next == nil || l.Next.Next.Initial[1].Operations[0].Uses[0].Parameter != 8 || l.Next.Next.Locals[1].Value.Operations[0].Uses[0].Parameter != 9 {
		t.Fatal(d.Formatted)
	}
}

func TestDependentLoopRecoveryKeepsEarlierCalls(t *testing.T) {
	const prior = `id = fn(i: Int) Int { i }
keep = fn(i: Int) Int { id(id(i)) }
`
	src := loopIndexTypes + prior + strings.NewReplacer("out, remaining =", "out, _ =", "remaining >", "n >", "remaining - 1", "n - 1", "size + 1", "early(n)", "out << next, i", "out << next, missing(n)").Replace(dependentLoop)
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
	f, ok := functionByName(p, "flip")
	if !ok || f.loop != nil || f.StraightLine != nil || !p.Valid() || len(d.Diagnostics) != 2 {
		t.Fatal(d.Formatted, p.Dump())
	}
	for i, site := range []string{"early(n)", "missing(n)"} {
		diag := d.Diagnostics[i]
		at := diag.Origin.Primary
		if diag.Code != "BODY_CALL_UNRESOLVED" || src[at.Start:at.End] != site {
			t.Fatal(d.Formatted)
		}
	}
	if len(p.Calls) != 2 || len(p.Calls[1].Arguments) != 1 || p.Calls[1].Arguments[0].FromCall != p.Calls[0].ID || int(p.Calls[1].Origin.Primary.Start) != strings.Index(src, "id(id(i))") {
		t.Fatalf("expected only earlier nested calls: %+v", p.Calls)
	}
}

func TestDependentLoopProjectionReplay(t *testing.T) {
	const header = "for acc, size = (array(Byte, cap), 0); size < n"
	const late = "BODY_CALL_UNRESOLVED:late(n)"
	const invalid = "TUPLE_CONSTRUCTOR_ARGUMENTS:String(reversed);"
	const unavailable = "TUPLE_CONSTRUCTOR_ARGUMENTS:String(ordered);"
	for _, tc := range []struct{ name, first, want string }{
		{"initialized", header, ""},
		{"no condition", "for acc, size = (array(Byte, cap), 0)", ""},
		{"duplicate", "for acc, acc = (array(Byte, cap), 0); n < n", ""},
		{"discard", "for acc, _ = (array(Byte, cap), 0); n < n", ""},
		{"longer", "for acc, size, more = (array(Byte, cap), 0); n < n", "BODY_LOOP_SHAPE:acc, size, more;"},
		{"shorter", "for acc, size = (array(Byte, cap), 0, n); n < n", "BODY_LOOP_SHAPE:acc, size;"},
		{"missing", "for acc, size = (array(Byte, cap), absent); n < n", "BODY_UNDEFINED_IDENTIFIER:absent;" + unavailable},
		{"unsupported", "for acc, size = unknown(n); n < n", invalid + unavailable + "BODY_CALL_UNRESOLVED:unknown(n);"},
		{"bare", "for", "BODY_UNDEFINED_IDENTIFIER:acc;" + invalid + unavailable},
		{"iterable", "for acc in digits", invalid + unavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := loopIndexTypes + strings.NewReplacer(header, tc.first, "size +", "n +", "cap), count", "count), n", "out << next, i", "out << next, late(n)").Replace(dependentLoop)
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
			f, ok := functionByName(p, "flip")
			var got []string
			for _, diag := range d.Diagnostics {
				at := diag.Origin.Primary
				got = append(got, diag.Code+":"+src[at.Start:at.End])
			}
			if !ok || f.loop != nil || f.StraightLine != nil || !p.Valid() || len(p.Calls) != 0 || strings.Join(got, ";") != tc.want+late {
				t.Errorf("%v calls=%d", got, len(p.Calls))
			}
		})
	}
}

func TestDependentLoopRepeatedTerminal(t *testing.T) {
	types := strings.Replace(loopIndexTypes, "add =", "add[Int] =", 1) + "add[String] = fn(a: String, b: String) String { b }\n"
	for _, expr := range []string{"packed + packed", "add(packed, packed)", "add(packed, add(packed, packed))"} {
		t.Run(expr, func(t *testing.T) {
			src := types + strings.Replace(dependentLoop, "String(ordered)", "packed = String(ordered)\n    "+expr, 1)
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
			f, _ := functionByName(p, "flip")
			integer := f.Parameters[0].Type
			l, ok := p.LoopBody(f.ID, integer)
			if !ok || !p.Valid() || len(d.Diagnostics) != 0 || l.Next == nil || l.Next.Terminal == nil {
				t.Fatal(d.Formatted, ok)
			}
			reads := l.Next.continuationReads()
			start := strings.LastIndex(src, expr)
			if int(l.Next.Construction.Binding.Use.Start) != start+strings.Index(expr, "packed") {
				t.Fatal("wrong first read", l.Next.Construction.Binding)
			}
			for i := 0; i < len(expr); i++ {
				if !strings.HasPrefix(expr[i:], "packed") {
					continue
				}
				found := 0
				for _, u := range reads {
					if u.Parameter == 8 && u.Name == "packed" && int(u.Origin.Start) == start+i && int(u.Origin.End) == start+i+len("packed") {
						found++
					}
				}
				if found != 1 {
					t.Fatal(i, reads)
				}
			}
			ops := l.Next.Terminal.Operations
			ops[0].Uses[1].Origin = ops[0].Uses[0].Origin
			l.Next.terminalReads[1].Origin.Start++
			if !p.Valid() {
				t.Fatal("shared query reads")
			}
			uses := f.loop.Next.Terminal.Operations[0].Uses
			saved := uses[1]
			for _, corrupt := range []func(){
				func() { uses[1].Origin = uses[0].Origin },
				func() { uses[1].Origin.Start--; uses[1].Origin.End-- },
				func() { uses[1].Name, uses[1].Parameter = "source", 6 },
			} {
				corrupt()
				if _, ok := p.LoopBody(f.ID, integer); ok || p.Valid() {
					t.Fatal("accepted forged read", uses)
				}
				uses[1] = saved
			}
		})
	}
}

func TestDependentLoopTerminal(t *testing.T) {
	types := strings.Replace(loopIndexTypes, "add =", "add[Int] =", 1) + "add[String] = fn(a: String, b: String) String { b }\n"
	for _, expr := range []string{"packed", `"!" + packed`, `add("!", packed)`} {
		src := types + strings.Replace(dependentLoop, "String(ordered)", "packed = String(ordered)\n    "+expr, 1)
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
		f, _ := functionByName(p, "flip")
		integer := f.Parameters[0].Type
		l, ok := p.LoopBody(f.ID, integer)
		if !ok || !p.Valid() || len(d.Diagnostics) != 0 || l.Next == nil || l.Next.Terminal == nil || len(l.Next.Terminal.Operations) != 1 {
			t.Fatal(expr, d.Formatted, ok)
		}
		op := l.Next.Terminal.Operations[0]
		u := &op.Uses[len(op.Uses)-1]
		if u.Parameter != 8 || u.Name != "packed" || u.Origin != l.Next.Construction.Binding.Use || src[op.Origin.Start:op.Origin.End] != expr || op.Result != f.Result {
			t.Fatal(op)
		}
		if expr != "packed" {
			c, found := p.findCall(op.Call)
			target, _ := p.findFunction(op.Plan.Function)
			if !found || c.Name != "add" || target.Result != f.Result || c.Arguments[0].StringLiteral.Value != "!" {
				t.Fatal(c)
			}
		}
		u.Name, u.Parameter = "source", 6
		if !p.Valid() {
			t.Fatal("aliased terminal")
		}
		for _, corrupt := range []func(*CheckedLoop){
			func(s *CheckedLoop) { s.Terminal = nil },
			func(s *CheckedLoop) { s.Construction.Binding.Use.Start++ },
			func(s *CheckedLoop) { s.Terminal.Origin.End++ },
			func(s *CheckedLoop) { uses := s.Terminal.Operations[0].Uses; uses[len(uses)-1] = *u },
		} {
			saved := f.loop.Next
			f.loop.Next = saved.cloneStages()
			corrupt(f.loop.Next)
			if _, ok := p.LoopBody(f.ID, integer); ok || p.Valid() {
				t.Fatal("accepted forged terminal", expr)
			}
			f.loop.Next = saved
		}
	}
}

func TestDependentLoopSizeof(t *testing.T) {
	terminal := strings.Replace(dependentLoop, "String(ordered)", "packed = String(ordered)\n    sizeof(packed)", 1)
	for _, src := range []string{
		terminal,
		"join = fn(a: String, b: String) String { b }\n" + strings.Replace(terminal, "sizeof(packed)", "join(sizeof(n), packed)", 1),
		strings.Replace(dependentLoop, "out << next, i", "out << next, i + sizeof(source)", 1),
		strings.Replace(dependentLoop, "size + 1", "sizeof(digits)", 1),
		strings.Replace(dependentLoop, "size + 1", "sizeof(b)", 1),
		strings.Replace(dependentLoop, "size + 1", "sizeof(acc)", 1),
	} {
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+src)
		f, ok := functionByName(p, "flip")
		if !ok || !p.Valid() || f.loop != nil || len(p.Calls) != 0 {
			line, _, _ := strings.Cut(src[strings.Index(src, "sizeof"):], "\n")
			t.Errorf("%s: loop=%v calls=%d diagnostics=%v", line, f.loop != nil, len(p.Calls), d.Formatted)
		}
	}

	src := loopIndexTypes + strings.Replace(dependentLoop, "size + 1", "sizeof(cap)", 1)
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
	f, _ := functionByName(p, "flip")
	integer := f.Parameters[0].Type
	l, ok := p.LoopBody(f.ID, integer)
	if !ok || !p.Valid() || len(d.Diagnostics) != 0 || l.Step[1].Operations[0].Sizeof != 3 {
		t.Fatal("integer step", d.Formatted, ok)
	}
	op := &f.loop.Step[1].Operations[0]
	op.Sizeof, op.Uses[0].Parameter, op.Uses[0].Name = 4, 4, "acc"
	// Keep read provenance consistent so only operand eligibility can reject it.
	f.loop.parameters = f.loop.parameterReads()
	if _, ok := p.LoopBody(f.ID, integer); ok || p.Valid() {
		t.Errorf("accepted sizeof(array) (query=%v valid=%v)", ok, p.Valid())
	}

	for _, name := range []string{"sizeof", "mirror"} {
		src := loopIndexTypes + name + " = fn(s: String) String { s }\n" + strings.Replace(terminal, "sizeof", name, 1)
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
		f, _ := functionByName(p, "flip")
		integer := f.Parameters[0].Type
		l, ok := p.LoopBody(f.ID, integer)
		if !ok || !p.Valid() || len(d.Diagnostics) != 0 || l.Next == nil || l.Next.Terminal == nil || len(l.Next.Terminal.Operations) != 1 {
			t.Fatal(name, d.Formatted, ok)
		}
		op := l.Next.Terminal.Operations[0]
		target, _ := functionByName(p, name)
		if op.Sizeof != 0 || !op.Call.Valid() || op.Plan.Function != target.ID {
			t.Fatal(name, op)
		}
		// Preserve the argument, span and result of the same-width ordinary call.
		f.loop.Next.Terminal.Operations[0] = BodyOperation{Origin: op.Origin, Uses: op.Uses, Result: op.Result, Sizeof: op.Uses[0].Parameter, Effect: EffectPure}
		if _, ok := p.LoopBody(f.ID, integer); ok || p.Valid() {
			t.Errorf("%s: accepted forged String sizeof (query=%v valid=%v)", name, ok, p.Valid())
		}
	}
}

func TestDependentLoopRollback(t *testing.T) {
	middle := `    again, length = for acc, size = (array(Byte, cap), 0); size < n {
        digit = size + 0
        b = source[digit] || { return "!" }
        (acc << b, size + 1)
    }
    text = String(again)
`
	for _, tc := range []struct {
		replace []string
		want    string
	}{
		{[]string{"String(ordered)", "packed = String(ordered)\n    late(packed)"}, "BODY_CALL_UNRESOLVED:late(packed)"},
		{[]string{"String(ordered)", "packed = String(ordered)\n    late(packed, packed)"}, "BODY_CALL_UNRESOLVED:late(packed, packed)"},
		{[]string{"String(ordered)", "packed = String(ordered)\n    next"}, "BODY_UNDEFINED_IDENTIFIER:next"},
		{[]string{"size + 1", "missing(size)", "out << next", "out << n, absent"}, "ARRAY_SHIFT_MISMATCH:out << n;BODY_UNDEFINED_IDENTIFIER:absent;BODY_LOOP_SHAPE:(out << n, absent, i);BODY_CALL_UNRESOLVED:missing(size)"},
		{[]string{"size + 1", "missing(size)", "out << next, i", "out << n, absent"}, "ARRAY_SHIFT_MISMATCH:out << n;BODY_UNDEFINED_IDENTIFIER:absent;BODY_CALL_UNRESOLVED:missing(size)"},
		{[]string{"acc << b", "acc << n", "out << next", "out << missing"}, "ARRAY_SHIFT_MISMATCH:acc << n;BODY_UNDEFINED_IDENTIFIER:missing"},
		{[]string{"ordered, _", "ordered, _, extra", "remaining - 1", "oops", "out << next", "out << missing"}, "BODY_LOOP_SHAPE:ordered, _, extra;BODY_UNDEFINED_IDENTIFIER:oops;BODY_UNDEFINED_IDENTIFIER:missing;TUPLE_CONSTRUCTOR_ARGUMENTS:String(ordered)"},
		{[]string{"cap), count", "cap), digit"}, "BODY_UNDEFINED_IDENTIFIER:digit"},
		{[]string{"(acc << b, size + 1)", "", "out << next, i", "out << n, late(n), absent"}, "ARRAY_SHIFT_MISMATCH:out << n;BODY_UNDEFINED_IDENTIFIER:absent;BODY_LOOP_SHAPE:(out << n, late(n), absent);BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"size < n {", "size < n; (acc, missing(n)) {", "(acc << b, size + 1)", "", "out << next, i", "out << n, late(n), absent"}, "ARRAY_SHIFT_MISMATCH:out << n;BODY_UNDEFINED_IDENTIFIER:absent;BODY_LOOP_SHAPE:(out << n, late(n), absent);BODY_CALL_UNRESOLVED:missing(n);BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"acc, size =", "acc, _ =", "out << next, i", "out << n, missing(n), absent"}, "BODY_UNDEFINED_IDENTIFIER:size;BODY_UNDEFINED_IDENTIFIER:size;BODY_UNDEFINED_IDENTIFIER:size;ARRAY_SHIFT_MISMATCH:out << n;BODY_UNDEFINED_IDENTIFIER:absent;BODY_LOOP_SHAPE:(out << n, missing(n), absent);BODY_CALL_UNRESOLVED:missing(n)"},
		{[]string{"acc, size =", "acc, size, size =", "cap), 0", "cap), absent", "size + 1", "missing(n)"}, "BODY_LOOP_SHAPE:acc, size, size;BODY_UNDEFINED_IDENTIFIER:absent;BODY_CALL_UNRESOLVED:missing(n)"},
		{[]string{"acc, size =", "acc, _ =", "size < n", "n < n", "size +", "n +"}, ""},
		{[]string{"acc, size =", "acc, acc =", "size < n", "n < n", "size +", "n +"}, ""},
		{[]string{"size + 1", "early(n)", "(array(Byte, cap), count)", "unknown(n)", "out << next, i", "out, missing(n)"}, "TUPLE_CONSTRUCTOR_ARGUMENTS:String(ordered);BODY_CALL_UNRESOLVED:early(n);BODY_CALL_UNRESOLVED:unknown(n);BODY_CALL_UNRESOLVED:missing(n)"},
		{[]string{"(array(Byte, cap), 0)", "(x: n, y: bad)", "size + 1", "early(n)", "out << next, i", "out << n, missing(n), absent"}, "BODY_UNDEFINED_IDENTIFIER:bad;TUPLE_CONSTRUCTOR_ARGUMENTS:String(reversed);ARRAY_SHIFT_MISMATCH:out << n;BODY_UNDEFINED_IDENTIFIER:absent;BODY_LOOP_SHAPE:(out << n, missing(n), absent);BODY_CALL_UNRESOLVED:early(n);BODY_CALL_UNRESOLVED:missing(n)"},
		{[]string{"acc, size =", "acc, size, extra =", "cap), 0", "cap), absent", "size + 1", "missing(n)"}, "BODY_LOOP_SHAPE:acc, size, extra;BODY_UNDEFINED_IDENTIFIER:absent;BODY_CALL_UNRESOLVED:missing(n)"},
		{[]string{"acc, size =", "acc, size, _ =", "cap), 0", "cap), absent", "size + 1", "missing(n)"}, "BODY_LOOP_SHAPE:acc, size, _;BODY_UNDEFINED_IDENTIFIER:absent;BODY_CALL_UNRESOLVED:missing(n)"},
		{[]string{"cap), 0", "cap), 0, absent", "size + 1", "missing(size)", "out << next", "out << n"}, "BODY_LOOP_SHAPE:acc, size;BODY_UNDEFINED_IDENTIFIER:absent;ARRAY_SHIFT_MISMATCH:out << n;BODY_CALL_UNRESOLVED:missing(size)"},
		{[]string{"reversed, count", "reversed, count, extra", "out << next, i", "out << n, missing(extra)"}, "BODY_LOOP_SHAPE:reversed, count, extra;ARRAY_SHIFT_MISMATCH:out << n"},
		{[]string{"reversed, count", "reversed, count, _", "out << next", "out << n"}, "BODY_LOOP_SHAPE:reversed, count, _;ARRAY_SHIFT_MISMATCH:out << n"},
		{[]string{"acc, size =", "acc, size, last =", "cap), 0", "cap), 0, n", "size + 1", "missing(last), last", "out << next", "out << n"}, "BODY_LOOP_SHAPE:reversed, count;ARRAY_SHIFT_MISMATCH:out << n;BODY_CALL_UNRESOLVED:missing(last)"},
		{[]string{"cap = n", "bad = oops\n    cap = n", "acc, size =", "acc, size, extra =", "size + 1", "missing(extra)", "out << next", "out << n, absent"}, "BODY_UNDEFINED_IDENTIFIER:oops;BODY_LOOP_SHAPE:acc, size, extra;ARRAY_SHIFT_MISMATCH:out << n;BODY_UNDEFINED_IDENTIFIER:absent;BODY_LOOP_SHAPE:(out << n, absent, i)"},
		{[]string{"reversed, count", "reversed, count, extra", "out << next", "out << n"}, "BODY_LOOP_SHAPE:reversed, count, extra;ARRAY_SHIFT_MISMATCH:out << n"},
		{[]string{"acc, size =", "acc, _, size =", "size + 1", "missing(size)", "out << next", "out << n"}, "BODY_LOOP_SHAPE:acc, _, size;ARRAY_SHIFT_MISMATCH:out << n"},
		{[]string{"acc, size =", "acc, size, extra =", "size + 1", "missing(size), absent", "out << next", "out << n"}, "BODY_LOOP_SHAPE:acc, size, extra;BODY_UNDEFINED_IDENTIFIER:absent;ARRAY_SHIFT_MISMATCH:out << n;BODY_CALL_UNRESOLVED:missing(size)"},
		{[]string{"acc, size =", "acc, size, last =", "cap), 0", "cap), 0, n", "reversed, count", "reversed, count, _", "acc << b", "acc << n", "size + 1", "missing(size)", "out << next", "out << n"}, "ARRAY_SHIFT_MISMATCH:acc << n;BODY_LOOP_SHAPE:(acc << n, missing(size));ARRAY_SHIFT_MISMATCH:out << n;BODY_CALL_UNRESOLVED:missing(size)"},
		{[]string{"reversed, count", "reversed, count, extra", "String(reversed)", "String(extra)", "out << next", "out << n"}, "BODY_LOOP_SHAPE:reversed, count, extra;ARRAY_SHIFT_MISMATCH:out << n"},
		{[]string{"reversed, count", "reversed, count, extra", "String(reversed)", "String(extra)", "out << next", "out << source"}, "BODY_LOOP_SHAPE:reversed, count, extra"},
		{[]string{"cap), count", "cap), n"}, "BODY_UNUSED_BINDING:count"},
		// A rejected projection cannot prove its constructor. A rejected
		// construction must leave the old capacity and shift operand intact.
		{[]string{"cap = n", "reversed = 1\n    cap = n", "cap), count", "source), count", "out << next, i", "out << next, late(n)"}, "BODY_DUPLICATE_BINDING:reversed;TUPLE_CONSTRUCTOR_ARGUMENTS:String(reversed);TUPLE_CONSTRUCTOR_ARGUMENTS:String(ordered);BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"cap = n", "reversed = n + 0\n    cap = n", "cap), count", "source), count", "out << next, i", "out << next, late(n)"}, "BODY_DUPLICATE_BINDING:reversed;TUPLE_CONSTRUCTOR_ARGUMENTS:String(reversed);TUPLE_CONSTRUCTOR_ARGUMENTS:String(ordered);BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"cap = n", "reversed = mut n\n    cap = n", "cap), count", "reversed), count", "out << next, i", "out << reversed, late(n)"}, "TUPLE_CONSTRUCTOR_ARGUMENTS:String(reversed);ARRAY_SHIFT_MISMATCH:out << reversed;BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"cap = n", "source = mut n\n    cap = n", "cap), count", "source), count", "out << next, i", "out << source, late(n)"}, "ARRAY_SHIFT_MISMATCH:out << source;BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"cap = n", "source = mut 1\n    cap = n", "cap), count", "source), count", "out << next, i", "out << source, late(n)"}, "ARRAY_SHIFT_MISMATCH:out << source;BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"cap = n", "alias = n + 0\n    source = mut alias\n    cap = n", "cap), count", "source), count", "out << next, i", "out << source, late(n)"}, "ARRAY_SHIFT_MISMATCH:out << source;BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"cap = n", "source = mut absent\n    cap = n", "cap), count", "source), count", "out << next, i", "out << source, late(n)"}, "BODY_UNDEFINED_IDENTIFIER:absent;TUPLE_CONSTRUCTOR_ARGUMENTS:String(ordered);BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"cap = n", "source = mut digits\n    cap = n", "cap), count", "source), count", "out << next, i", "out << next, late(n)"}, "ARRAY_CAPACITY_TYPE:array(Byte, source);TUPLE_CONSTRUCTOR_ARGUMENTS:String(ordered);BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"cap = n", "count = mut digits\n    cap = n", "cap), count", "count), n", "out << next, i", "out << next, late(n)"}, "ARRAY_CAPACITY_TYPE:array(Byte, count);TUPLE_CONSTRUCTOR_ARGUMENTS:String(ordered);BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"cap = n", "alias = n\n    source = mut alias\n    cap = n", "cap), count", "source), count", "out << next, i", "out << source, late(n)"}, "ARRAY_SHIFT_MISMATCH:out << source;BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"cap = n", "alias = 1\n    source = mut alias\n    cap = n", "cap), count", "source), count", "out << next, i", "out << source, late(n)"}, "ARRAY_SHIFT_MISMATCH:out << source;BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"cap = n", "source = mut 9223372036854775808\n    cap = n", "cap), count", "source), count", "out << next, i", "out << source, late(n)"}, "TUPLE_CONSTRUCTOR_ARGUMENTS:String(ordered);BODY_CALL_UNRESOLVED:late(n)"},
		// Only the first declaration grants reassignment, including on replay.
		{[]string{"cap = n", "source = mut digits\n    cap = n"}, ""},
		{[]string{"cap = n", "source = mut absent\n    cap = n", "out << next, i", "out << next, late(n)"}, "BODY_UNDEFINED_IDENTIFIER:absent;BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"cap = n", "source = mut digits\n    source = digits\n    cap = n", "out << next, i", "out << next, late(n)"}, "BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"cap = n", "source = mut digits\n    cap = n", "    ordered, _", strings.Replace(middle, "text =", "source =", 1) + "    ordered, _"}, ""},
		{[]string{"cap = n", "source = n + 0\n    cap = n", "out << next, i", "out << source, late(n)"}, "BODY_DUPLICATE_BINDING:source;ARRAY_SHIFT_MISMATCH:out << source;BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"cap = n", "count = mut n\n    cap = n", "    ordered, _", strings.Replace(middle, "again, length", "again, count", 1) + "    ordered, _"}, ""},
		{[]string{"cap = n", "count = n + 0\n    cap = n", "cap), 0", "cap), absent", "out << next, i", "out << count, late(n)"}, "BODY_UNDEFINED_IDENTIFIER:absent;BODY_DUPLICATE_BINDING:count;ARRAY_SHIFT_MISMATCH:out << count;BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"cap = n", "count = mut n\n    cap = n", "    ordered, _", strings.NewReplacer("again, length", "again, count", "cap), 0", "cap), absent").Replace(middle) + "    ordered, _", "out << next, i", "out << count, late(n)"}, "BODY_UNDEFINED_IDENTIFIER:absent;ARRAY_SHIFT_MISMATCH:out << count;BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"cap), 0", "cap), absent", "array(Byte, cap), count", "array(Unknown, count), n", "out << next, i", "out << next, late(n)"}, "BODY_UNDEFINED_IDENTIFIER:absent;ARRAY_TYPE_MISMATCH:array(Unknown, count);TUPLE_CONSTRUCTOR_ARGUMENTS:String(ordered);BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"cap), count", "reversed), n", "out << next, i", "out << next, late(n)"}, "ARRAY_CAPACITY_TYPE:array(Byte, reversed);TUPLE_CONSTRUCTOR_ARGUMENTS:String(ordered);BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"for acc, size = (array(Byte, cap), 0); size < n", "for", "cap), count", "count), n", "out << next, i", "out << n, late(n), absent"}, "BODY_UNDEFINED_IDENTIFIER:size;BODY_UNDEFINED_IDENTIFIER:acc;BODY_UNDEFINED_IDENTIFIER:size;TUPLE_CONSTRUCTOR_ARGUMENTS:String(reversed);BODY_UNDEFINED_IDENTIFIER:absent;BODY_LOOP_SHAPE:(out << n, late(n), absent);TUPLE_CONSTRUCTOR_ARGUMENTS:String(ordered);BODY_CALL_UNRESOLVED:late(n)"},
		{[]string{"cap), count", "count), count"}, ""}, // multiple uses are not an executable projection
		{[]string{"source[i]", "digits[i]"}, "BODY_UNUSED_BINDING:source"},
		{[]string{"source[i]", "digits[i]", "cap), count", "count), count"}, "BODY_UNUSED_BINDING:source"},
		{[]string{"source[i]", "digits[i]", "cap), count", "cap), n"}, "BODY_UNUSED_BINDING:count;BODY_UNUSED_BINDING:source"},
		{[]string{"cap), count", "cap), n", "remaining", "count"}, "BODY_UNUSED_BINDING:count"},                                              // carried count shadows the projection
		{[]string{"    ordered, _", strings.Replace(middle, "again, length", "again, _", 1) + "    ordered, _", "source[i]", "text[i]"}, ""}, // count skips a stage
		{[]string{"    ordered, _", middle + "    ordered, _", "cap), count", "cap), n", "source[i]", "digits[i]"}, "BODY_UNUSED_BINDING:count;BODY_UNUSED_BINDING:length;BODY_UNUSED_BINDING:text"},
	} {
		src := loopIndexTypes + strings.NewReplacer(tc.replace...).Replace(dependentLoop)
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
		f, ok := functionByName(p, "flip")
		var got []string
		for _, diag := range d.Diagnostics {
			at := diag.Origin.Primary
			got = append(got, diag.Code+":"+src[at.Start:at.End])
		}
		if !ok || f.loop != nil || f.StraightLine != nil || !p.Valid() || len(p.Calls) != 0 || strings.Join(got, ";") != tc.want {
			t.Errorf("%v: %v calls=%d", tc.replace, got, len(p.Calls))
		}
	}
}
