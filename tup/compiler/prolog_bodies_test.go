package compiler

import (
	"os"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func bodyFixture(t *testing.T, name string) string {
	t.Helper()
	src, err := os.ReadFile("testdata/prolog/" + name + ".tup")
	if err != nil {
		t.Fatal(err)
	}
	return string(src)
}

func checkPrologBody(t *testing.T, src string, excluded bool) ir.IndexedProgram {
	t.Helper()
	target := fixture(t, map[string]string{"app.tup": src, "other.tup": "thing: 1"})
	target.PrologPaths = []string{DefaultProlog}
	target.PrologExclusions = []string{DefaultProlog}
	if excluded {
		target.PrologExclusions = append(target.PrologExclusions, target.PrimaryPath)
	}
	g, err := Load(target)
	if err != nil {
		t.Fatal(err)
	}
	p, report, err := g.Check()
	ok := len(report.Diagnostics) == 0
	if excluded {
		ok = len(report.Diagnostics) == 1 && report.Diagnostics[0].Code == "BODY_UNDEFINED_IDENTIFIER"
	}
	if err != nil || !ok || !p.Valid() {
		t.Fatalf("check: %v valid=%v diagnostics=%v", err, p.Valid(), report.Formatted)
	}
	return p
}

func TestPrologValueBody(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, src string
		excluded  bool
		want      string
	}{
		{"core", `read = fn() Nil { nil }`, false, "core"},
		{"local", "nil = 7\nread = fn() _ { nil }", false, "local"},
		{"parameter", `read = fn(nil: Int) Int { nil }`, false, ""},
		{"module", "nil = import(\"other\")\nread = fn() _ { nil }", false, ""},
		{"excluded", `read = fn() _ { nil }`, true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := checkPrologBody(t, tc.src, tc.excluded)
			for _, fn := range p.Functions {
				decl, _ := p.Declarations.Find(fn.Declaration)
				if decl.Name != "read" {
					continue
				}
				if tc.want == "" {
					if fn.BodyReference.Valid() {
						t.Fatal("resolved through shadow or exclusion")
					}
					return
				}
				expr, ok := p.Expressions.Find(fn.BodyReference)
				if !ok {
					t.Fatal("missing body reference")
				}
				owner := p.Prolog.Modules[0]
				if tc.want == "local" {
					owner = p.PrimaryModule
				}
				value, ok := p.Declarations.Find(expr.Declaration)
				if !ok || value.Name != "nil" || value.Scope != ir.ScopeID(owner) || value.Kind != ir.DeclValue {
					t.Fatalf("wrong value: %+v", value)
				}
				return
			}
			t.Fatal("missing read")
		})
	}
}

func TestPrologValueProvenance(t *testing.T) {
	p := checkPrologBody(t, `read = fn() Nil { nil }`, false)
	scope := ir.ScopeID(p.PrimaryModule)
	for i, a := range p.ImportAliases {
		if a.LocalName == "nil" {
			p.ImportAliases[i].Module = p.PrimaryModule
			if _, ok := p.ResolveValueReference(scope, "nil"); ok || p.Valid() {
				t.Fatal("accepted forged provider")
			}
			return
		}
	}
	t.Fatal("missing nil alias")
}

func TestPrologNestedCallBody(t *testing.T) {
	p := checkPrologBody(t, bodyFixture(t, "nested"), false)
	calls := primaryCalls(p)
	nilTypes := p.FindTypeCandidates(ir.ScopeID(p.PrimaryModule), "Nil")
	if len(nilTypes) != 1 {
		t.Fatal(nilTypes)
	}
	for _, call := range calls {
		if call.Name == "take" && len(call.Arguments) == 1 && call.Arguments[0].Type == nilTypes[0] {
			return
		}
	}
	t.Fatalf("nested debug result not resolved: %+v", calls)
}

func TestPrologNilArgument(t *testing.T) {
	p := checkPrologBody(t, `take = fn(value: Nil) Nil { value }
read = fn() Nil { take(nil) }`, false)
	calls := primaryCalls(p)
	nilTypes := p.FindTypeCandidates(ir.ScopeID(p.PrimaryModule), "Nil")
	if len(nilTypes) != 1 || len(calls) != 1 || len(calls[0].Arguments) != 1 || calls[0].Arguments[0].Type != nilTypes[0] {
		t.Fatalf("nil argument: %+v", calls)
	}
}

func TestPrologOuterOverload(t *testing.T) {
	p := checkPrologBody(t, `debug = fx(x: Nil) Nil { x }
show = fx(x: Int) Nil { debug(x) }`, false)
	calls := primaryCalls(p)
	if len(calls) != 1 || len(p.FindCallCandidates(calls[0])) != 1 {
		t.Fatal("missing applicable outer overload")
	}
}

func TestLocalIntegerEffects(t *testing.T) {
	p := checkPrologBody(t, bodyFixture(t, "local_integer"), false)
	calls := primaryCalls(p)
	if len(calls) != 2 || calls[0].ID == calls[1].ID || calls[0].Origin.Primary.End > calls[1].Origin.Primary.Start {
		t.Fatalf("missing ordered calls: %+v", calls)
	}
	var init ir.Span
	for i, c := range calls {
		result := p.FindCallCandidatesWithResolution(c)
		if len(result.Functions) != 1 {
			t.Fatal(result.Functions)
		}
		fn, ok := p.Functions.Find(result.Functions[0])
		if !ok || fn.Effect != ir.Effectful {
			t.Fatal("debug is not fx")
		}
		plan, ok := p.ResolveCallPlan(result.Call, fn.ID)
		if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Storage != ir.StorageI64 {
			t.Fatal(plan)
		}
		lit := plan.Arguments[0].Source.IntegerLiteral
		if lit == nil || lit.Text != "42" || lit.Origin.Primary.End > c.Origin.Primary.Start || (i > 0 && init != lit.Origin.Primary) {
			t.Fatalf("missing shared initializer: %+v", lit)
		}
		init = lit.Origin.Primary
	}
}

func TestMultipleIntegerBindings(t *testing.T) {
	p := checkPrologBody(t, bodyFixture(t, "local_integers"), false)
	calls := primaryCalls(p)
	if len(calls) != 3 {
		t.Fatal(calls)
	}
	var spans [3]ir.Span
	for i, c := range calls {
		if len(c.Arguments) != 1 {
			t.Fatal(c)
		}
		lit := c.Arguments[0].IntegerLiteral
		if lit == nil || lit.Text != []string{"42", "17", "42"}[i] {
			t.Fatalf("call %d: %+v", i, lit)
		}
		spans[i] = lit.Origin.Primary
	}
	if spans[0] != spans[2] || spans[0].End > spans[1].Start || spans[1].End > calls[0].Origin.Primary.Start {
		t.Fatal(spans)
	}
}

func TestInterleavedIntegerLocals(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, src    string
		uses, values []string
	}{
		{"interleaved", bodyFixture(t, "local_interleaved"), []string{"x", "y", "x"}, []string{"42", "-17", "42"}},
		{"reverse", "main = fx() _ {\n x = 42\n y = -17\n debug(y)\n debug(x)\n debug(y)\n}", []string{"y", "x", "y"}, []string{"-17", "42", "-17"}},
		{"non-entry", "show = fx() Nil {\n debug(1)\n x = +42\n debug(x)\n}", []string{"1", "x"}, []string{"1", "42"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := checkPrologBody(t, tc.src, false)
			calls := primaryCalls(p)
			if len(calls) != len(tc.uses) {
				t.Fatal(calls)
			}
			var end uint32
			defs := map[string]ir.Span{}
			for i, c := range calls {
				span := c.Origin.Primary
				use := tc.uses[i]
				if span.Start < end || tc.src[span.Start:span.End] != "debug("+use+")" {
					t.Fatal(span)
				}
				end = span.End
				result := p.FindCallCandidatesWithResolution(c)
				if len(result.Functions) != 1 {
					t.Fatal(result.Functions)
				}
				plan, ok := p.ResolveCallPlan(result.Call, result.Functions[0])
				if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Storage != ir.StorageI64 {
					t.Fatal(plan)
				}
				arg := plan.Arguments[0].Source
				lit := arg.IntegerLiteral
				if lit == nil || !lit.Valid() || lit.Text != strings.TrimPrefix(tc.values[i], "-") || arg.LiteralNegated != strings.HasPrefix(tc.values[i], "-") {
					t.Fatalf("call %d: %+v", i, arg)
				}
				def := lit.Origin.Primary
				if def.File != span.File || tc.src[def.Start:def.End] != lit.Text || (use != lit.Text && def.End > span.Start) {
					t.Fatal(def)
				}
				if prev, seen := defs[use]; seen && prev != def {
					t.Fatal(prev, def)
				}
				defs[use] = def
			}
		})
	}
}

func TestIntegerLocalVisibility(t *testing.T) {
	t.Parallel()
	for _, body := range []string{
		"debug(x)\n x = 42\n debug(x)",
		"x = 42\n debug(x)\n x = 17\n debug(x)",
		"x = 42\n debug(x)\n x = nil\n debug(x)",
	} {
		src := "main = fx() _ {\n " + body + "\n}"
		target := fixture(t, map[string]string{"app.tup": src})
		target.PrologPaths = []string{DefaultProlog}
		target.PrologExclusions = []string{DefaultProlog}
		g, err := Load(target)
		if err != nil {
			t.Fatal(err)
		}
		p, report, err := g.Check()
		calls := primaryCalls(p)
		bad := strings.Index(src, "debug")
		good := []int{strings.LastIndex(src, "debug")}
		code := "PARSED_CALL_ARGS_UNSUPPORTED"
		if strings.HasPrefix(body, "x =") {
			// A rejected write cannot change either read of the first literal.
			good = []int{bad, good[0]}
			bad, code = strings.LastIndex(src, "x ="), "BODY_DUPLICATE_BINDING"
		}
		if err != nil || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != code || int(report.Diagnostics[0].Origin.Primary.Start) != bad {
			t.Errorf("%s: %v %v", body, err, report.Formatted)
		}
		if len(calls) != len(good) {
			t.Fatalf("%s: calls=%v", body, calls)
		}
		for i, call := range calls {
			if int(call.Origin.Primary.Start) != good[i] || len(call.Arguments) != 1 || call.Arguments[0].IntegerLiteral == nil || call.Arguments[0].IntegerLiteral.Text != "42" {
				t.Errorf("%s: calls=%v", body, calls)
			}
		}
	}
}

func TestIntegerLocalParameter(t *testing.T) {
	src := "show = fx(x: Int) Nil {\n debug(x)\n x = 42\n debug(x)\n}"
	target := fixture(t, map[string]string{"app.tup": src})
	target.PrologPaths = []string{DefaultProlog}
	target.PrologExclusions = []string{DefaultProlog}
	g, err := Load(target)
	if err != nil {
		t.Fatal(err)
	}
	p, report, err := g.Check()
	if err != nil || !p.Valid() || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "BODY_BINDING_UNSUPPORTED" || int(report.Diagnostics[0].Origin.Primary.Start) != strings.Index(src, "x =") {
		t.Fatal(err, report.Formatted)
	}
	calls := primaryCalls(p)
	types := p.FindTypeCandidates(ir.ScopeID(p.PrimaryModule), "Int")
	if len(calls) != 1 || len(types) != 1 || int(calls[0].Origin.Primary.Start) != strings.Index(src, "debug") {
		t.Fatal(calls, types)
	}
	for _, c := range calls {
		if len(c.Arguments) != 1 || c.Arguments[0].Type != types[0] || c.Arguments[0].IntegerLiteral != nil {
			t.Fatal(c)
		}
	}
}

func TestTypedUFCSPrologExclusion(t *testing.T) {
	p := checkPrologBody(t, `digit = fn(n: Int, base: Int) Int { n.mod(base) }`, false)
	calls := primaryCalls(p)
	if len(calls) != 1 || calls[0].Receiver != "n" || len(p.FindCallCandidates(calls[0])) != 1 {
		t.Fatalf("missing home call: %v", calls)
	}
	for i, a := range p.ImportAliases {
		if a.Source == ir.ImportAliasSourceProlog && a.LocalName == "mod" {
			p.ImportAliases = append(p.ImportAliases[:i], p.ImportAliases[i+1:]...)
			break
		}
	}
	if len(p.FindCallCandidates(calls[0])) != 0 || len(p.Query().FindCallCandidates(calls[0])) != 0 {
		t.Fatal("Int alone exposed excluded mod")
	}
}

func TestPrologUnindexedLocals(t *testing.T) {
	t.Parallel()
	const prefix = "take = fn(a: Nil) Nil { a }\nshow = fx(x: Int) Nil {\n "
	for _, body := range []string{
		bodyFixture(t, "shadow"), prefix + "nil = 7\n take(nil)\n}", prefix + "debug = 7\n take(debug(x))\n}",
		prefix + "nil = 7\n inner = fx() Nil { take(nil) }\n nil\n}",
		prefix + "debug = 7\n inner = fx() Nil { take(debug(1)) }\n nil\n}",
		prefix + "debug = 7\n if x { nil }\n inner = fx() Nil { debug(1) }\n nil\n}",
	} {
		target := fixture(t, map[string]string{"app.tup": body})
		target.PrologPaths = []string{DefaultProlog}
		target.PrologExclusions = []string{DefaultProlog}
		g, err := Load(target)
		if err != nil {
			t.Fatal(err)
		}
		p, report, err := g.Check()
		calls := primaryCalls(p)
		if err != nil || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "PARSED_CALL_LOCAL_UNSUPPORTED" || len(calls) != 0 {
			t.Errorf("%s: %v %v calls=%d", body, err, report.Formatted, len(calls))
		}
	}
}

func TestPrologFunctionShadow(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		`debug = 7
show = fx(x: Int) Nil { debug(x) }`,
		`debug = import("other")
show = fx(x: Int) Nil { debug(x) }`,
		`show = fx(debug: Int, x: Int) Nil { debug(x) }`,
	} {
		p := checkPrologBody(t, src, false)
		calls := primaryCalls(p)
		if len(calls) != 1 || calls[0].Name != "debug" {
			t.Fatalf("missing debug call: %s", src)
		}
		if ids := p.FindCallCandidates(calls[0]); len(ids) != 0 {
			t.Errorf("shadowed debug resolved to %v: %s", ids, src)
		}
	}
}
