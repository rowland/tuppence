package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

const forwardCopy = arrayShl + forwardCopyBody
const forwardCopyBody = `copy = fn(n: Int) String {
    text = "AB"
    _, result = for j, out = (0, array(Byte, 1)); j < n {
        pos = j + 0
        b = text[pos] || { return "!" }
        (j + 1, out << b)
    }
    String(result)
}
`
const reverseCopy = arrayShl + reverseCopyBody
const reverseCopyBody = `copy = fn(n: Int) String {
    source = "AB"
    ordered, _ = for out, remaining = (array(Byte, 2), n); remaining > 0 {
        i = remaining - 1
        next = source[i] || { return "!" }
        (out << next, i)
    }
    String(ordered)
}
`

func TestStringLoopGuard(t *testing.T) {
	const types = loopIndexTypes + `eq? = fn(a: Int, b: Int) Bool { internal.eq?(a.0, b.0) }
`
	src := strings.Replace(reverseCopy, "source =", `zero = Int(0)
    if n == zero { return "0" }
    source =`, 1)
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", types+src)
	f, _ := functionByName(p, "copy")
	l, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
	if !ok || !p.Valid() || len(d.Diagnostics) != 0 || len(l.Guards) != 1 {
		t.Fatal(d.Formatted, ok, p.Valid())
	}
	eq, _ := functionByName(p, "eq?")
	guard := l.Guards[0]
	op := guard.Condition.Operations[0]
	if guard.After != 1 || op.Plan.Function != eq.ID || op.InvertsEquality() || op.Uses[0].Parameter != 1 || op.Uses[1].Parameter != 2 || guard.True.StringLiteral.Value != "0" {
		t.Fatal(guard)
	}
	op.Uses[1].Parameter = 1
	guard.True.StringLiteral.Value = "X"
	if !p.Valid() {
		t.Fatal("aliased guard")
	}
	guards := f.loop.Guards
	g := &guards[0]
	for _, corrupt := range []func(){
		func() { g.After++ },
		func() { g.GuardReturn.End-- },
		func() { g.True.StringLiteral.Text = `"X"`; g.True.StringLiteral.Value = "X" },
		func() { f.loop.Guards = nil },
	} {
		saved, literal := *g, *g.True.StringLiteral
		corrupt()
		if _, ok := p.LoopBody(f.ID, f.Parameters[0].Type); ok || p.Valid() {
			t.Fatal("accepted corrupt guard")
		}
		f.loop.Guards = guards
		*g = saved
		*g.True.StringLiteral = literal
	}
	for _, tc := range []struct {
		replace []string
		want    string
	}{
		{[]string{"n == zero", "missing == zero", `return "0"`, `return absent`, "out << next", "out << n"}, "BODY_UNDEFINED_IDENTIFIER:missing;BODY_UNDEFINED_IDENTIFIER:absent;ARRAY_SHIFT_MISMATCH:out << n"},
		{[]string{"out << next", "out << n"}, "ARRAY_SHIFT_MISMATCH:out << n"},
		{[]string{`return "0"`, `return 0`}, ""},
		{[]string{`n == zero { return "0" }`, `missing == zero { return "0" } else { zero }`}, "BODY_UNDEFINED_IDENTIFIER:missing"},
		{[]string{`{ return "0" }`, `{ return absent } else { other }`}, "BODY_UNDEFINED_IDENTIFIER:absent;BODY_UNDEFINED_IDENTIFIER:other"},
		{[]string{`n == zero { return "0" }`, `missing == zero { return absent } else { other }`, "out << next", "out << n"}, "BODY_UNDEFINED_IDENTIFIER:missing;BODY_UNDEFINED_IDENTIFIER:absent;BODY_UNDEFINED_IDENTIFIER:other;ARRAY_SHIFT_MISMATCH:out << n"},
		{[]string{`n == zero { return "0" }`, `missing == zero { absent }`}, "BODY_UNDEFINED_IDENTIFIER:missing;BODY_UNDEFINED_IDENTIFIER:absent"},
	} {
		text := types + strings.NewReplacer(tc.replace...).Replace(src)
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", text)
		f, ok := functionByName(p, "copy")
		var got []string
		for _, diag := range d.Diagnostics {
			at := diag.Origin.Primary
			got = append(got, diag.Code+":"+text[at.Start:at.End])
		}
		if !ok || f.loop != nil || !p.Valid() || len(p.Calls) != 0 || strings.Join(got, ";") != tc.want {
			t.Errorf("%v: %v calls=%d", tc.replace, got, len(p.Calls))
		}
	}
}

func TestStringLoopCompoundGuard(t *testing.T) {
	const types = loopIndexTypes + `eq? = fn(a: Int, b: Int) Bool { internal.eq?(a.0, b.0) }
`
	src := strings.Replace(reverseCopy, "source =", `if n < 3 || n > 9 { return "range" }
    bound = Int(4)
    if n == bound { return "equal" }
    source =`, 1)
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", types+src)
	f, _ := functionByName(p, "copy")
	l, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
	if !ok || !p.Valid() || len(d.Diagnostics) != 0 {
		t.Fatal("missing checked guards", d.Formatted)
	}
	if len(l.Prefix) != 2 || len(p.Calls) < 4 || len(l.Guards) != 2 || l.Guards[0].After != 0 || l.Guards[1].After != 1 || l.Guards[0].Logical != "||" || l.Guards[0].Right == nil {
		t.Fatal(p.Dump())
	}
	for i, name := range []string{"lt?", "gt?", "new", "eq?"} {
		if p.Calls[i].Name != name {
			t.Fatal(p.Dump())
		}
	}
	lt, _ := functionByName(p, "lt?")
	gt, _ := functionByName(p, "gt?")
	if l.Guards[0].Condition.Operations[0].Plan.Function != lt.ID || l.Guards[0].Right.Operations[0].Plan.Function != gt.ID || l.Guards[1].Condition.Operations[0].Uses[1].Parameter != 2 {
		t.Fatal(p.Dump())
	}
	l.Guards[0].Right.Operations[0].Uses[0].Parameter = 2
	if !p.Valid() {
		t.Fatal("aliased rhs")
	}
	for _, corrupt := range []func(*CheckedLoop){
		func(l *CheckedLoop) { l.Guards[0].Logical = "&&" },
		func(l *CheckedLoop) { l.Guards[0].Right = nil },
		func(l *CheckedLoop) { l.Guards[0].Right.Operations[0].Uses[0].Parameter = 2 },
		func(l *CheckedLoop) { l.Guards[0].Right.Operations[0].Plan.Function = lt.ID },
		func(l *CheckedLoop) { l.Guards[0].After = 1 },
		func(l *CheckedLoop) { l.Guards = l.Guards[1:] },
	} {
		saved := f.loop.cloneStages()
		corrupt(f.loop)
		if _, ok := p.LoopBody(f.ID, f.Parameters[0].Type); ok || p.Valid() {
			t.Fatal("accepted corrupt compound guard")
		}
		*f.loop = *saved
	}
}

func TestStringLoopCompoundGuardRollback(t *testing.T) {
	for _, tc := range []struct{ guard, want string }{
		{`if n < bound || absent > 4 { return bad }`, "BODY_UNDEFINED_IDENTIFIER:bound;BODY_UNDEFINED_IDENTIFIER:absent;BODY_UNDEFINED_IDENTIFIER:bad;"},
		{`if n < 3 || n > 4 { return "range" }`, ""},
	} {
		text := loopIndexTypes + strings.NewReplacer("source =", tc.guard+"\n    bound = Int(4)\n    if missing > bound { return other }\n    source =", "out << next", "out << n").Replace(reverseCopy)
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", text)
		f, ok := functionByName(p, "copy")
		var got []string
		for _, diag := range d.Diagnostics {
			at := diag.Origin.Primary
			got = append(got, diag.Code+":"+text[at.Start:at.End])
		}
		if !ok || !p.Valid() || f.loop != nil || len(p.Calls) != 0 || strings.Join(got, ";") != tc.want+"BODY_UNDEFINED_IDENTIFIER:missing;BODY_UNDEFINED_IDENTIFIER:other;ARRAY_SHIFT_MISMATCH:out << n" {
			t.Errorf("%s: %v calls=%d", tc.guard, got, len(p.Calls))
		}
	}
}

func TestStringLoopConstructorPrefix(t *testing.T) {
	for _, rhs := range []string{"Int(0)", "Int.new(0)"} {
		t.Run(rhs, func(t *testing.T) {
			src := strings.NewReplacer("n: Int", "n: Int, zero: Int", "source =", "zero = "+rhs+"\n    source =", "remaining > 0", "remaining > zero").Replace(reverseCopy)
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+src)
			f, _ := functionByName(p, "copy")
			integer := f.Parameters[0].Type
			l, ok := p.LoopBody(f.ID, integer)
			if !ok || !p.Valid() || len(d.Diagnostics) != 0 || l.ReturnType != f.Result || integer == f.Result || len(l.Prefix) != 2 {
				t.Fatal(d.Formatted, ok, p.Valid())
			}
			op := l.Prefix[0].Value.Operations[0]
			ctor, found := p.findFunction(op.Plan.Function)
			if !found || ctor.Result != integer || op.Result != integer || !op.Call.Valid() || op.Plan.Arguments[0].Source.IntegerLiteral.Text != "0" || l.Condition.Operations[0].Uses[1].Parameter != 3 {
				t.Fatal(op, l.Condition)
			}
			f.loop.Condition.Operations[0].Uses[1].Parameter = 2
			if _, ok := p.LoopBody(f.ID, integer); ok || p.Valid() {
				t.Fatal("accepted shadowed parameter")
			}
		})
	}
}

func TestStringLoopConstructorPrefixRollback(t *testing.T) {
	for _, tc := range []struct{ prefix, code string }{
		{"zero = Int(0)\n    zero = Int.new(1)", "BODY_DUPLICATE_BINDING"},
		{"zero = Byte(0)", "STORAGE_CONSTRUCTOR_ARGUMENTS"},
	} {
		src := strings.Replace(reverseCopy, "source =", tc.prefix+"\n    source =", 1)
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+src)
		f, _ := functionByName(p, "copy")
		if !p.Valid() || f.loop != nil || len(p.Calls) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code {
			t.Errorf("%s: calls=%d errors=%v", tc.prefix, len(p.Calls), d.Formatted)
		}
	}
}

func parameterCopy() string { return arrayShl + parameterCopyBody() }

func parameterCopyBody() string {
	return strings.NewReplacer("fn(n: Int)", "fn(source: String, n: Int)", "    source = \"AB\"\n", "", "Byte, 2", "Byte, n").Replace(reverseCopyBody)
}

func TestStringLoopIndexParameter(t *testing.T) {
	base := parameterCopy()
	for _, tc := range []struct {
		src                   string
		source, capacity, key int
	}{
		{base, 1, 2, 5},
		{"Text = String\n" + strings.Replace(base, "source: String, n: Int", "n: Int, second: String, source: Text", 1), 3, 1, 6},
	} {
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+tc.src)
		f, _ := functionByName(p, "copy")
		integer := f.Parameters[tc.capacity-1].Type
		l, ok := p.LoopBody(f.ID, integer)
		if !ok || !p.Valid() || len(d.Diagnostics) != 0 || len(l.Prefix) != 0 || l.Result != 0 || l.Construction == nil || l.Construction.Name != "ordered" || len(l.Locals) != 2 {
			t.Fatalf("%s: loop=%v %v", tc.src, ok, d.Formatted)
		}
		read := l.Locals[1].Value.Operations[0]
		reserve := l.Initial[0].Operations[0]
		if reserve.Reserve == nil || reserve.Reserve.Capacity.Type != integer || reserve.Uses[0].Parameter != tc.capacity || read.Index == nil || read.Uses[0].Parameter != tc.source || read.Uses[1].Parameter != tc.key || read.Index.Fallback.Result != f.Result || read.Index.Fallback.StringLiteral.Value != "!" || l.Step[0].Operations[0].Shift == nil {
			t.Fatal(p.Dump())
		}
		if tc.source == 3 {
			u := &f.loop.Locals[1].Value.Operations[0].Uses[0]
			u.Name, u.Parameter = "second", 2
			if _, ok := p.LoopBody(f.ID, integer); ok || p.Valid() {
				t.Fatal("retargeted source")
			}
		}
	}
}

func TestStringLoopIndexParameterReject(t *testing.T) {
	for _, tc := range [][2]string{
		{"source: String", "source: Other"}, {"source[i]", "source[n]"},
		{"Byte, n", "Byte, source"}, {"ordered, _", "source = n + 0\n    ordered, _"},
		{"n: Int", "n: Int, index: Int"}, {`return "!"`, "return -1"},
	} {
		src := loopIndexTypes + "Other = type([]Byte)\n" + strings.Replace(parameterCopy(), tc[0], tc[1], 1)
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
		f, ok := functionByName(p, "copy")
		if !ok || !p.Valid() || f.loop != nil || len(p.Calls) != 0 || len(d.Diagnostics) == 0 {
			t.Errorf("%v loop=%v calls=%d %v", tc, f.loop != nil, len(p.Calls), d.Formatted)
		}
	}
}

func TestLoopIndexParameterIntegerResult(t *testing.T) {
	src := strings.NewReplacer("fn(n: Int)", "fn(n: Int, digits: String)", `digits = "0123456789ABCDEF"`, "cap = n + 0").Replace(loopIndexSrc)
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+src)
	f, _ := functionByName(p, "total")
	l, ok := p.LoopBody(f.ID, f.Result)
	if !ok || !p.Valid() || len(d.Diagnostics) != 0 || len(l.Prefix) != 1 || l.Construction != nil {
		t.Fatal(d.Formatted)
	}
	op := l.Locals[1].Value.Operations[0]
	if op.Index == nil || op.Index.Fallback.Integer == nil || op.Uses[0].Parameter != 2 || op.Uses[1].Parameter != 6 {
		t.Fatal(p.Dump())
	}
}

func TestStringLoop(t *testing.T) {
	for i, src := range []string{reverseCopy, forwardCopy} {
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+src)
		f, _ := functionByName(p, "copy")
		l, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
		if !ok || !p.Valid() || len(d.Diagnostics) != 0 || l.Result != i || l.Initial[i].Operations[0].Reserve == nil || l.Locals[1].Value.Operations[0].Index.Fallback.Result != f.Result {
			t.Fatalf("copy %d: loop=%v %v", i, ok, d.Formatted)
		}
		if _, ok := p.LoopBody(f.ID, f.Result); ok {
			t.Fatal("result used as integer")
		}
		c := l.Construction
		if len(l.Outputs) != len(l.Initial) || l.Outputs[i] != c.LoopOutput {
			t.Fatal(l.Outputs, c)
		}
		ctor, _ := p.findFunction(c.Function)
		literal := l.Locals[1].Value.Operations[0].Index.Fallback.StringLiteral
		if !ctor.GeneratedConstructor || ctor.Parameters[0].Type != l.slotType(i, 0) || ctor.Result != l.ReturnType || f.Result != l.ReturnType || l.Integer != f.Parameters[0].Type || l.Initial[i].Operations[0].Reserve.Capacity.Type != l.Integer || literal.Value != "!" || l.Step[i].Operations[0].Shift == nil {
			t.Fatal(p.Dump())
		}
		text := func(s Span) string { return (loopIndexTypes + src)[s.Start:s.End] }
		if text(c.Definition) != c.Name || text(c.Use) != c.Name || text(c.Origin) != "String("+c.Name+")" || text(literal.Origin.Primary) != literal.Text {
			t.Fatal(c, literal)
		}
		literal.Value = "?"
		c.Function = 0
		if !p.Valid() {
			t.Fatal("query aliases stored loop")
		}
	}
}

func TestStringLoopCorruption(t *testing.T) {
	for name, mutate := range map[string]func(*CheckedLoop){
		"integer":     func(l *CheckedLoop) { l.Integer = l.ReturnType },
		"return":      func(l *CheckedLoop) { l.ReturnType = l.Integer },
		"projection":  func(l *CheckedLoop) { l.Result = 0 },
		"head":        func(l *CheckedLoop) { l.Construction.TypeName = "Alias" },
		"definition":  func(l *CheckedLoop) { l.Construction.Definition.Start++ },
		"constructor": func(l *CheckedLoop) { l.Construction.Function = l.owner },
		"parameter":   func(l *CheckedLoop) { l.Condition.Operations[0].Uses[1].Parameter = 3 },
		"retarget":    func(l *CheckedLoop) { u := &l.Condition.Operations[0].Uses[1]; u.Name, u.Parameter = "j", 3 },
		"fallback": func(l *CheckedLoop) {
			s := l.Locals[1].Value.Operations[0].Index.Fallback.StringLiteral
			s.Text, s.Value = `"?"`, "?"
		},
		"source": func(l *CheckedLoop) {
			s := l.Prefix[0].Value.Operations[0].StringLiteral
			s.Text, s.Value = `"BA"`, "BA"
		},
	} {
		t.Run(name, func(t *testing.T) {
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+"Alias = String\n"+forwardCopy)
			f, _ := functionByName(p, "copy")
			if f.loop == nil || !p.Valid() {
				t.Fatal(d.Formatted)
			}
			mutate(f.loop)
			if _, ok := p.LoopBody(f.ID, f.Parameters[0].Type); ok || p.Valid() {
				t.Fatal("forged loop accepted")
			}
		})
	}
}

func TestStringLoopConstructorParameter(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+forwardCopy)
	f, _ := functionByName(p, "copy")
	if f.loop == nil || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	ctor, _ := p.findFunction(f.loop.Construction.Function)
	ctor.Parameters[0].Name = "forged"
	if _, ok := p.LoopBody(f.ID, f.Parameters[0].Type); ok || p.Valid() {
		t.Fatal("forged generated parameter accepted")
	}
}

func TestStringLoopStale(t *testing.T) {
	for _, body := range []string{forwardCopy, reverseCopy, parameterCopy()} {
		src := loopIndexTypes + body
		for _, token := range []string{"String(", "!\"", " = for", "AB", "||"} {
			if !strings.Contains(body, token) {
				continue
			}
			s := source.NewSource([]byte(src), "main.tup")
			m, err := parse.Module(s, ast.NewModule("main"))
			if err != nil {
				t.Fatal(err)
			}
			s.Contents[strings.LastIndex(src, token)] = 'z'
			p, _, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{}, map[ModuleID]*ast.Module{1: m}, map[FileID]*source.Source{1: s})
			f, ok := functionByName(p, "copy")
			if !ok || len(invalid) > 0 || !p.Valid() || f.loop != nil || len(p.Calls) != 0 {
				t.Errorf("stale %q published", token)
			}
		}
	}
}

func TestStringLoopRollback(t *testing.T) {
	for _, body := range []string{forwardCopy, strings.Replace(parameterCopy(), "out << next, i", "out << next, i + missing", 1)} {
		for _, bad := range []string{`return 7`, `return "!"`} {
			src := strings.NewReplacer(`return "!"`, bad, "j + 1", "j + missing").Replace(body) + "later = fn(n: Int) Int { add(n, absent) }\n"
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+src)
			f, _ := functionByName(p, "copy")
			want := "BODY_UNDEFINED_IDENTIFIER,PARSED_CALL_ARGS_UNSUPPORTED"
			if bad == `return 7` {
				want = "BODY_UNDEFINED_IDENTIFIER,TUPLE_CONSTRUCTOR_ARGUMENTS,PARSED_CALL_ARGS_UNSUPPORTED"
			}
			var codes []string
			for _, diag := range d.Diagnostics {
				codes = append(codes, diag.Code)
			}
			if !p.Valid() || f.loop != nil || len(p.Calls) != 0 || strings.Join(codes, ",") != want {
				t.Errorf("%s calls=%d errors=%v", bad, len(p.Calls), d.Formatted)
			}
		}
	}
}

func TestStringLoopZeroAlias(t *testing.T) {
	for _, body := range []string{strings.Replace(forwardCopy, "j < n", "j < 0", 1), strings.Replace(reverseCopy, ", n);", ", 0);", 1)} {
		src := loopIndexTypes + "Text = String\n" + strings.Replace(body, "String(", "Text(", 1)
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
		f, _ := functionByName(p, "copy")
		l, ok := p.LoopBody(f.ID, f.Parameters[0].Type)
		if !ok || !p.Valid() || len(d.Diagnostics) != 0 || l.Construction.TypeName != "Text" || l.Initial[l.Result].Operations[0].Reserve == nil {
			t.Fatal(d.Formatted)
		}
	}
}

func TestStringLoopReject(t *testing.T) {
	for _, tc := range [][2]string{{`return "!"`, `return -1`}, {"String(result)", "Other(result)"}, {"_, result", "result, _"}, {"String(result)", "String(n)"}, {"j + 0", "j + absent"}, {"pos =", "index ="}} {
		src := loopIndexTypes + "Other = type([]Byte)\n" + strings.Replace(forwardCopy, tc[0], tc[1], 1)
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
		f, _ := functionByName(p, "copy")
		if !p.Valid() || f.loop != nil || len(p.Calls) != 0 || len(d.Diagnostics) == 0 {
			t.Errorf("%v loop=%v %v", tc, f.loop != nil, d.Formatted)
		}
	}
}
