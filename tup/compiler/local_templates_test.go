package compiler

import (
	"os"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestBodyLocalTemplates(t *testing.T) {
	tuple := bodyFixture(t, "local_templates")
	single := strings.Replace(tuple, `i, f, s = (123, 456.789, "x")`, `i = 123
    f = 456.789
    s = "x"`, 1)
	for _, src := range []string{single, tuple} {
		p := checkPrologBody(t, src, false)
		calls := primaryCalls(p)
		if len(calls) != 3 || calls[1].Name != "debug" || calls[2].Name != "take" {
			t.Fatal(calls)
		}
		debug, take := calls[1], calls[2]
		checkTemplatePlan(t, p, src, debug, []string{"Int"})
		checkTemplatePlan(t, p, src, take, []string{"Int", "Float", "String"})
		if debug.LocalTemplates[0].Definition != take.LocalTemplates[0].Definition || debug.LocalTemplates[0].Use == take.LocalTemplates[0].Use {
			t.Fatal("lost shared definition")
		}
		if b := entryBody(t, p); !b.Unsupported.Valid() || len(b.Operations) != 0 {
			t.Fatal("partial executable body")
		}
	}
}

func checkTemplatePlan(t *testing.T, p ir.IndexedProgram, src string, call ir.CallExpr, names []string) {
	t.Helper()
	result := p.FindCallCandidatesWithResolution(call)
	if len(result.Functions) != 1 || result.OverloadAmbiguity != nil {
		t.Fatal(result)
	}
	plan, ok := p.ResolveCallPlan(result.Call, result.Functions[0])
	if !ok || plan.Function != result.Functions[0] || len(plan.Arguments) != len(names) || len(call.LocalTemplates) != len(names) {
		t.Fatal(call, plan)
	}
	fn, _ := p.Functions.Find(plan.Function)
	decl, _ := p.Declarations.Find(fn.Declaration)
	if call.Name == "debug" && decl.Scope != ir.ScopeID(p.Prolog.Modules[0]) {
		t.Fatal("not core debug")
	}
	if decl.Name != call.Name || len(fn.Parameters) != len(names) {
		t.Fatal(decl)
	}
	for j, name := range names {
		u := call.LocalTemplates[j]
		if u.Name != []string{"i", "f", "s"}[j] || u.Argument != j || u.Text != []string{"123", "456.789", `"x"`}[j] ||
			src[u.Initializer.Start:u.Initializer.End] != u.Text || src[u.Definition.Start:u.Definition.End] != u.Name || src[u.Use.Start:u.Use.End] != u.Name {
			t.Fatalf("bad use: %+v", u)
		}
		typ, found := p.ResolveTypeName(call.Scope, name)
		arg := plan.Arguments[j]
		ctor, exists := p.Functions.Find(arg.Constructor)
		if !found || arg.Parameter != j || !exists || ctor.Result != typ || ctor.Storage != arg.Storage ||
			fn.Parameters[j].Type != typ || arg.Adaptation != ir.AdaptLiteral ||
			!arg.Source.LiteralTemplate || arg.Source.Literal != []ir.LiteralKind{ir.LiteralInteger, ir.LiteralFloat, ir.LiteralString}[j] {
			t.Fatalf("%s: %+v", name, arg)
		}
	}
}

func TestBodyLocalTemplateCustom(t *testing.T) {
	data, err := os.ReadFile("../ir/testdata/input/success/local_templates.tup")
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	p, d := checkTemplateSource(t, src)
	if len(d.Diagnostics) != 0 || len(p.Calls) != 2 {
		t.Fatal(d.Formatted, p.Calls)
	}
	for _, call := range p.Calls {
		checkTemplatePlan(t, p, src, call, []string{"Small", "Wide", "Text"})
	}
	// Equal source spellings in another function are not interchangeable.
	parts := &p.Calls[1].LocalTemplates[1]
	saved := *parts
	parts.Definition, parts.Initializer = p.Calls[0].LocalTemplates[1].Definition, p.Calls[0].LocalTemplates[1].Initializer
	if p.Valid() {
		t.Error("accepted definition from sibling function")
	}
	*parts = saved
	for _, change := range []func(*ir.LocalTemplateUse){
		func(u *ir.LocalTemplateUse) { u.Argument = 3 },
		func(u *ir.LocalTemplateUse) { u.Definition.File++ },
		func(u *ir.LocalTemplateUse) { u.Initializer = u.Use },
		func(u *ir.LocalTemplateUse) { u.Use = u.Definition },
		func(u *ir.LocalTemplateUse) { u.Text = "invalid" },
	} {
		u := &p.Calls[0].LocalTemplates[1]
		saved := *u
		change(u)
		if p.Valid() {
			t.Errorf("accepted %+v", u)
		}
		*u = saved
	}
}

func checkTemplateSource(t *testing.T, src string) (ir.IndexedProgram, ir.DiagnosticReport) {
	t.Helper()
	g, err := Load(fixture(t, map[string]string{"app.tup": src}))
	if err != nil {
		t.Fatal(err)
	}
	p, d, err := g.Check()
	if err != nil || !p.Valid() {
		t.Fatalf("%v: %v", err, d.Formatted)
	}
	return p, d
}

func TestBodyLocalTemplateOverloadPeers(t *testing.T) {
	const src = `Small = type(internal.F32)
Wide = type(internal.F64)
show[Small] = fn(x: Small) Small { x }
show[Wide] = fn(x: Wide) Wide { x }
run = fn() Small {
 a = 1.2
 show(a)
}
`
	const peer = `only = fn(y: Small) Small { y }
peer = fn() Small {
 z = 1.2
 only(z)
}
`
	mixed := "Word = type(internal.I8)\n" + strings.NewReplacer("fn(x: ", "fn(n: Word, x: ", "show(a)", "show(1, a)").Replace(src)
	for _, tc := range []struct {
		source string
		index  int
	}{{src, 0}, {src + peer, 0}, {peer + src, 1}, {mixed + peer, 0}} {
		p, d := checkTemplateSource(t, tc.source)
		if len(p.Calls) <= tc.index || p.Calls[tc.index].Name != "show" {
			t.Fatalf("missing show: %v", d.Formatted)
		}
		call := p.Calls[tc.index]
		matches := p.FindCallCandidatesWithResolution(call).Functions
		if len(matches) != 2 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "OVERLOAD_CALL_AMBIGUOUS" || d.Diagnostics[0].Origin.Primary != call.Origin.Primary {
			t.Errorf("show candidates %v: %v", matches, d.Formatted)
		}
	}
}

func TestBodyLocalTemplateMismatch(t *testing.T) {
	data, err := os.ReadFile("../ir/testdata/input/error/local_templates.tup")
	if err != nil {
		t.Fatal(err)
	}
	// An applicable peer must not make another call valid through shared constructors.
	src := string(data) + `control = fn() Small {
    i, f, s = (123, 456.789, "x")
    take(i, f, s)
}`
	p, d := checkTemplateSource(t, src)
	if len(d.Diagnostics) != 3 || len(p.Calls) != 4 {
		t.Fatal(d.Formatted, p.Calls)
	}
	checkTemplatePlan(t, p, src, p.Calls[3], []string{"Small", "Wide", "Text"})
	for i, diag := range d.Diagnostics {
		call := p.Calls[i]
		if diag.Code != "BODY_CALL_UNRESOLVED" || diag.Origin.Primary != call.Origin.Primary || len(p.FindCallCandidatesWithResolution(call).Functions) != 0 {
			t.Fatalf("%+v: %+v", diag, call)
		}
	}
}

func TestBodyLocalTemplateEntryRange(t *testing.T) {
	const pre = `Word = type(internal.I8)
show = fx(x: Word) Word { x }
main = fx() _ {
 `
	for _, binding := range []string{`a, b = (9223372036854775808, "x")`, `a = 9223372036854775808`, `b = "x"
 a = 9223372036854775808`} {
		p, d := checkTemplateSource(t, pre+binding+"\n show(a)\n}")
		if len(p.Calls) != 1 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" || d.Diagnostics[0].Origin.Primary != p.Calls[0].Origin.Primary {
			t.Errorf("%s: %v", binding, d.Formatted)
		}
	}
	for _, prefix := range []string{"b = 1.2\n ", "missing(1)\n "} {
		_, d := checkTemplateSource(t, "main = fx() _ {\n "+prefix+"a = 9223372036854775808\n show(a)\n}")
		if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" {
			t.Errorf("%s: %v", prefix, d.Formatted)
		}
	}
}

func TestBodyLocalTemplateErrors(t *testing.T) {
	const pre = `Word = type(internal.I8)
show = fn(x: Word) Word { x }
run = fn(i: Word) Word {
 `
	// The original string still reaches show after the denied write; the
	// independently incompatible argument must not disappear with it.
	t.Run("duplicate retains initializer", func(t *testing.T) {
		p, d := checkTemplateSource(t, pre+`a = "x"
 a = 1
 show(a)
}`)
		if len(d.Diagnostics) != 2 || d.Diagnostics[0].Code != "BODY_DUPLICATE_BINDING" || d.Diagnostics[1].Code != "BODY_CALL_UNRESOLVED" || len(p.Calls) != 1 || len(p.FindCallCandidates(p.Calls[0])) != 0 {
			t.Fatal(d.Formatted, p.Calls)
		}
	})
	t.Run("parameter hides callee", func(t *testing.T) {
		p, d := checkTemplateSource(t, strings.Replace(pre, "run = fn(i:", "run = fn(show:", 1)+"a = 1.25\n show(a)\n}")
		if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "PARSED_CALL_LOCAL_UNSUPPORTED" || len(p.Calls) != 0 {
			t.Fatalf("%v: %v", d.Formatted, p.Calls)
		}
	})
	for _, tc := range []struct{ body, code string }{
		{`a, b = (1, 2, 3)
 show(a)`, "BODY_BINDING_ARITY"},
		{`a, b, c = (1, 2)
 show(a)`, "BODY_BINDING_ARITY"},
		{`a, a = (1, 2)
 show(a)`, "BODY_DUPLICATE_BINDING"},
		{`i, b = (1, 2)
 show(i)`, "BODY_BINDING_UNSUPPORTED"},
		{`show, b = (1, 2)
 show(b)`, "PARSED_CALL_LOCAL_UNSUPPORTED"},
		{`i, b = (1, (2, 3))
 show(i)`, "PARSED_CALL_ARGS_UNSUPPORTED"},
		{`a = mut 1
 show(a)`, "PARSED_CALL_ARGS_UNSUPPORTED"},
		{`a = 9223372036854775808
 show(a)`, "BODY_CALL_UNRESOLVED"},
		{`show = mut 1
 a = 1
 show(a)`, "PARSED_CALL_LOCAL_UNSUPPORTED"},
		{`a = 128
 show(a)`, "BODY_CALL_UNRESOLVED"},
	} {
		t.Run(tc.body, func(t *testing.T) {
			p, d := checkTemplateSource(t, pre+tc.body+"\n}")
			if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code {
				t.Errorf("want %s: %v", tc.code, d.Formatted)
			}
			for _, call := range p.Calls {
				if len(p.FindCallCandidatesWithResolution(call).Functions) != 0 {
					t.Errorf("stale call: %+v", call)
				}
			}
		})
	}
}
