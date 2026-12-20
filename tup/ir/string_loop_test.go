package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

const forwardCopy = `copy = fn(n: Int) String {
    text = "AB"
    _, result = for j, out = (0, array(Byte, 1)); j < n {
        pos = j + 0
        b = text[pos] || { return "!" }
        (j + 1, out << b)
    }
    String(result)
}
`
const reverseCopy = `copy = fn(n: Int) String {
    source = "AB"
    ordered, _ = for out, remaining = (array(Byte, 2), n); remaining > 0 {
        i = remaining - 1
        next = source[i] || { return "!" }
        (out << next, i)
    }
    String(ordered)
}
`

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
	for _, body := range []string{forwardCopy, reverseCopy} {
		src := loopIndexTypes + body
		for _, token := range []string{"String(", "!\"", " = for", "AB"} {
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
	for _, bad := range []string{`return 7`, `return "!"`} {
		src := strings.NewReplacer(`return "!"`, bad, "j + 1", "j + missing").Replace(forwardCopy) + "later = fn(n: Int) Int { add(n, absent) }\n"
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
