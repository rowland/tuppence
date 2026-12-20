package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

const loopIndexTypes = loopTypes + `Byte = type(internal.U8)
String = type([]Byte)
index = fn(s: String, n: Int) !Byte { internal.index(s.0, n.0) }
int = fn(x: Byte) Int { 0 }
add = fn(a: Int,b: Int) Int { internal.add(a.0,b.0) }
`
const loopIndexSrc = `total = fn(n: Int) Int {
    digits = "0123456789ABCDEF"
    _, sum = for i, acc = (n, 0); i > 0 {
        pos = i - 1
        b = digits[pos] || { return -1 }
        (pos, acc + int(b))
    }
    sum
}
`

func TestLoopIndexLinks(t *testing.T) {
	for _, name := range []string{"int", "extend"} {
		src := strings.NewReplacer("int(", name+"(", "int = fn", name+" = fn").Replace(loopIndexTypes + loopIndexSrc)
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
		f, _ := functionByName(p, "total")
		l, ok := p.LoopBody(f.ID, f.Result)
		if !ok || len(d.Diagnostics) != 0 || len(p.Calls) != 4 || len(l.Prefix) != 1 || len(l.Locals) != 2 || l.Result != 1 || len(f.Parameters) != 1 {
			t.Fatal(d.Formatted, l)
		}
		s, x := l.Prefix[0].Value.Operations[0], l.Locals[1].Value.Operations[0]
		c, a := l.Step[1].Operations[0], l.Step[1].Operations[1]
		provider, _ := functionByName(p, "index")
		conv, _ := functionByName(p, name)
		add, _ := functionByName(p, "add")
		text := func(s Span) string { return src[s.Start:s.End] }
		if s.StringLiteral.Value != "0123456789ABCDEF" || text(s.Origin) != s.StringLiteral.Text || s.Result != provider.Parameters[0].Type ||
			x.Index.Function != provider.ID || x.Result != conv.Parameters[0].Type || text(x.Index.Access) != "digits[pos]" ||
			text(x.Origin) != "digits[pos] || { return -1 }" || text(x.Index.Fallback.Origin) != "-1" ||
			x.Index.Fallback.Result != f.Result || !x.Index.Fallback.Integer.LiteralNegated ||
			x.Uses[0].Parameter != 2 || x.Uses[1].Parameter != 5 || c.Uses[0].Parameter != 6 || c.Plan.Function != conv.ID ||
			a.Plan.Function != add.ID || a.Uses[0].Parameter != 4 || a.Uses[1].Definition != 1 || a.Plan.Arguments[1].Source.FromCall != c.Call {
			t.Fatal(p.Dump())
		}
		s.StringLiteral.Value = ""
		x.Index.Function = 0
		x.Index.Fallback.Integer.IntegerLiteral.Text = "0"
		if !p.Valid() {
			t.Fatal("detached query aliases original")
		}
	}
}

func TestLoopIndexReject(t *testing.T) {
	for _, tc := range []struct{ from, to string }{
		{"digits = ", "digits = mut "}, {"b = digits", "b = mut digits"},
		{"digits[pos]", "digits[n]"}, {"digits[pos]", "digits[i]"}, {"digits[pos]", "digits[i - 1]"},
		{"return -1", "return n"}, {"return -1", "return 9223372036854775808"}, {"return -1", "-1"},
		{"index = fn", "index = fx"}, {"index = fn", "get = fn"}, {"pos", "index"}, {"digits", "index"},
		{"int = fn", "int = fx"}, {"int = fn(x: Byte)", "int = fn(x: any)"},
		{"int = fn(x: Byte)", "Other = type(internal.U8)\nint = fn(x: Other)"},
		{"index = fn(s: String, n: Int) !Byte", "Other = type(internal.U8)\nindex = fn(s: String, n: Int) !Other"},
		{"int(b)", "int(b) + int(b)"}, {"int(b)", "acc"}, {"int(b)", "b"},
		{"int(b)", "int(b) + missing"}, {"pos = i - 1", "pos = i"},
		{"b = digits[pos] || { return -1 }\n        (pos, acc + int(b))", "(pos, acc + pos)"},
	} {
		t.Run(tc.to, func(t *testing.T) {
			src := strings.ReplaceAll(loopIndexTypes+loopIndexSrc, tc.from, tc.to)
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
			f, ok := functionByName(p, "total")
			if !ok || f.loop != nil || f.StraightLine != nil || len(p.Calls) != 0 {
				t.Fatalf("%v loop=%v calls=%d", d.Formatted, f.loop != nil, len(p.Calls))
			}
			if strings.Contains(tc.to, "missing") && (len(d.Diagnostics) != 2 || d.Diagnostics[0].Code != "PARSED_CALL_ARGS_UNSUPPORTED" ||
				int(d.Diagnostics[0].Origin.Primary.Start) != strings.Index(src, "int(b)") || d.Diagnostics[1].Code != "BODY_UNDEFINED_IDENTIFIER" ||
				int(d.Diagnostics[1].Origin.Primary.Start) != strings.Index(src, "missing")) {
				t.Fatal(d.Formatted)
			}
		})
	}
}

func TestLoopIndexCorrupt(t *testing.T) {
	for name, mutate := range map[string]func(s, x, c, a *BodyOperation){
		"literal":  func(s, x, c, a *BodyOperation) { s.StringLiteral.Value = "" },
		"source":   func(s, x, c, a *BodyOperation) { s.StringLiteral.Origin.Primary.Start++ },
		"provider": func(s, x, c, a *BodyOperation) { x.Index.Function = c.Plan.Function },
		"extra":    func(s, x, c, a *BodyOperation) { x.Call = c.Call },
		"key":      func(s, x, c, a *BodyOperation) { x.Uses[1].Parameter = 4; x.Uses[1].Name = "acc" },
		"object":   func(s, x, c, a *BodyOperation) { x.Uses[0].Parameter = 1 },
		"access":   func(s, x, c, a *BodyOperation) { x.Index.Access.Start++ },
		"fallback": func(s, x, c, a *BodyOperation) { x.Index.Fallback.Integer.LiteralNegated = false },
		"derived": func(s, x, c, a *BodyOperation) {
			x.Index.Fallback.Integer.IntegerLiteral.Origin.DerivedFrom = []OriginID{1}
		},
		"payload":  func(s, x, c, a *BodyOperation) { c.Uses[0].Parameter = 5 },
		"producer": func(s, x, c, a *BodyOperation) { a.Uses[1].Definition = 0 },
		"plan":     func(s, x, c, a *BodyOperation) { a.Plan.Arguments[1].Source.FromCall = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			p, _ := buildSelectiveFunctions(t, "lib", "answer: 1\n", loopIndexTypes+loopIndexSrc)
			f, _ := functionByName(p, "total")
			l := f.loop
			if l == nil {
				t.Fatal("missing checked loop")
			}
			mutate(&l.Prefix[0].Value.Operations[0], &l.Locals[1].Value.Operations[0], &l.Step[1].Operations[0], &l.Step[1].Operations[1])
			if _, ok := p.LoopBody(f.ID, f.Result); ok || p.Valid() {
				t.Fatal("corrupt loop accepted")
			}
		})
	}
}

func TestLoopIndexSource(t *testing.T) {
	for _, token := range []string{"0123456789ABCDEF", "digits[pos]", "pos]", "-1", "b = digits"} {
		t.Run(token, func(t *testing.T) {
			const src = loopIndexTypes + loopIndexSrc
			s := source.NewSource([]byte(src), "main.tup")
			m, err := parse.Module(s, ast.NewModule("main"))
			if err != nil {
				t.Fatal(err)
			}
			s.Contents[strings.Index(src, token)] = 'z'
			p, _, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"}, CompilationTarget{
				OS: "linux", Architecture: "amd64", PrimaryPath: "main",
			}, PrologConfig{}, map[ModuleID]*ast.Module{1: m}, map[FileID]*source.Source{1: s})
			f, ok := functionByName(p, "total")
			if !ok || len(invalid) != 0 || !p.Valid() || f.loop != nil || len(p.Calls) != 0 {
				t.Fatal("stale index accepted", ok, invalid, len(p.Calls))
			}
		})
	}
}
