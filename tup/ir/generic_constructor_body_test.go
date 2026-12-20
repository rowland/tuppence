package ir

import (
	"strings"
	"testing"
)

func TestInferredConstructorBody(t *testing.T) {
	for _, tc := range []struct{ body, call string }{
		{"a(0)", "a(0)"},
		{"a.new(0)", "a.new(0)"},
		{"return a(-0x80)", "a(-0x80)"},
		{"zero = a(0)\n copy = zero\n copy", "a(0)"},
		{"a = a(100_000)\n a", "a(100_000)"},
	} {
		t.Run(tc.body, func(t *testing.T) {
			src := "make_value[a] = fn(x: a) a {\n " + tc.body + "\n}\n"
			p := buildParsedSignatureTestProgram(t, src)
			if !p.Valid() || len(p.Functions) != 1 || len(p.Functions[0].Requirements) != 1 {
				t.Fatal(p.Dump())
			}
			if len(p.Calls) != 0 {
				t.Fatal("binder was recorded as a free function", p.Calls)
			}
			f := p.Functions[0]
			op := f.Requirements[0]
			start := uint32(strings.Index(src, tc.call))
			if op.Name != "new" || op.Result != f.Result || op.Effect != EffectPure || op.Origin.Primary != (Span{File: 1, Start: start, End: start + uint32(len(tc.call))}) {
				t.Fatal(op)
			}
		})
	}
}

func TestConstructorBodyLiteralBindings(t *testing.T) {
	for _, head := range []string{"a", "a.new"} {
		for _, value := range []string{"0", "-0x80", "18446744073709551615"} {
			for _, formal := range []string{"", value, "Int"} {
				src, bound := "Int = type(internal.I64)\n", ""
				if formal != "" {
					src += "Bound[t] = contract(\n new = fn(" + formal + ") t\n)\n"
					bound = ": Bound"
				}
				src += "make_value[a" + bound + "] = fn(x: a, n: Int) a { m = " + value + "; alias = m; " + head + "(alias) }\n"
				p, d := buildModuleInlineImportFixture(t, []string{"main.tup"}, []string{src}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"})
				f, ok := functionByName(p, "make_value")
				if formal == "Int" {
					if ok || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "GENERIC_CONTRACT_UNCOVERED" {
						t.Errorf("%s: %v", src, d.Formatted)
					}
					continue
				}
				if !ok || !p.Valid() || len(d.Diagnostics) != 0 || len(f.Requirements) != 1 || len(f.Requirements[0].Literals) != 1 || operationIntegerText(f.Requirements[0].Literals[0]) != value {
					t.Errorf("%s: %v %+v", src, d.Formatted, f.Requirements)
				}
			}
		}
	}
}

func TestConstructorBodyOrdinalBindings(t *testing.T) {
	for _, head := range []string{"a", "a.new"} {
		for _, tc := range []struct{ init, arg, formal string }{
			{"m, q = (0, n)", "m", "0"},
			{"m, q = (0, n)", "q", "Int"},
			{"_, m = (n, 0)", "m", "0"},
			{"k = 0; m, q = (n, k)", "q", "0"},
		} {
			for _, formal := range []string{"", "0", "Int"} {
				src, bound := "Int = type(internal.I64)\n", ""
				if formal != "" {
					src += "Bound[t] = contract(\n new = fn(" + formal + ") t\n)\n"
					bound = ": Bound"
				}
				src += "mk[a" + bound + "] = fn(n: Int) a { " + tc.init + "; " + head + "(" + tc.arg + ") }\n"
				p, d := buildModuleInlineImportFixture(t, []string{"main.tup"}, []string{src}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"})
				f, ok := functionByName(p, "mk")
				if formal != "" && formal != tc.formal {
					if ok || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "GENERIC_CONTRACT_UNCOVERED" {
						t.Errorf("%s: %v", src, d.Formatted)
					}
					continue
				}
				if !ok || !p.Valid() || len(d.Diagnostics) != 0 || len(f.Requirements) != 1 {
					t.Errorf("%s: %v %+v", src, d.Formatted, f.Requirements)
					continue
				}
				arg := f.Requirements[0].argument(0)
				if tc.formal == "Int" && arg.Type != f.Parameters[0].Type || tc.formal == "0" && (arg.IntegerLiteral == nil || operationIntegerText(arg) != "0") {
					t.Errorf("%s: %+v", src, arg)
				}
			}
		}
	}
}

func TestTypedConstructorBody(t *testing.T) {
	for _, bound := range []string{"", ": Bound"} {
		for _, body := range []string{"a(n)", "m = n; a(m)", "a.new(n)"} {
			t.Run(bound+body, func(t *testing.T) {
				src := "Int = type(internal.I64)\n"
				if bound != "" {
					src += "Bound[t] = contract(\n new = fn(Int) t\n)\n"
				}
				src += "make_value[a" + bound + "] = fn(n: Int) a { " + body + " }\n"
				p := buildParsedSignatureTestProgram(t, src)
				f, ok := functionByName(p, "make_value")
				if !ok || !p.Valid() || len(f.Requirements) != 1 || len(p.Calls) != 0 {
					t.Fatal(p.Dump())
				}
				op := f.Requirements[0]
				if op.Name != "new" || op.Result != f.Result || len(op.Parameters) != 1 || op.Parameters[0] != f.Parameters[0].Type || len(op.Literals) != 0 || op.UFCS {
					t.Fatal(op)
				}
			})
		}
	}
}

func TestConstructorBodyArgumentIdentity(t *testing.T) {
	for _, tc := range []struct{ formal, call string }{
		{"Int", "a.new(0)"},
		{"0", "a(n)"},
		{"0", "a.new(n)"},
	} {
		src := "Int = type(internal.I64)\nn = 0\nBound[t] = contract(\n new = fn(" + tc.formal + ") t\n)\nmake_value[a: Bound] = fn(n: Int) a { " + tc.call + " }\n"
		p, d := buildModuleInlineImportFixture(t, []string{"main.tup"}, []string{src}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"})
		start := uint32(strings.Index(src, tc.call))
		if _, ok := functionByName(p, "make_value"); ok || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "GENERIC_CONTRACT_UNCOVERED" || d.Diagnostics[0].Origin.Primary != (Span{File: 1, Start: start, End: start + uint32(len(tc.call))}) {
			t.Errorf("%s against new(%s): %v", tc.call, tc.formal, d.Formatted)
		}
	}
}

func TestUncoveredConstructorBody(t *testing.T) {
	for _, body := range []string{"a(0)", "return a(0)", "zero = a(0)\n zero", "x + a(0)"} {
		t.Run(body, func(t *testing.T) {
			src := "Bound[a] = contract(\n add = fn(a,a) a\n new = fn(1) a\n)\nmake_value[a: Bound] = fn(x: a) a {\n " + body + "\n}\n"
			p, d := buildModuleInlineImportFixture(t, []string{"main.tup"}, []string{src}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"})
			start := uint32(strings.Index(src, "a(0)"))
			if len(p.Functions) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "GENERIC_CONTRACT_UNCOVERED" || d.Diagnostics[0].Origin.Primary != (Span{File: 1, Start: start, End: start + 4}) {
				t.Fatal(d.Formatted)
			}
		})
	}
}

func TestShadowedConstructorBody(t *testing.T) {
	for _, src := range []string{
		"make_value[a] = fn(a: a) a { a(0) }",
		"make_value[a] = fn(a: a) a { a.new(0) }",
		"make_value[a] = fn(x: a) a { a = x; a.new(0) }",
		"make_value[a] = fn(x: a) a { a = x; a(0) }",
		"make_value[t] = fn(a: t) t { a(0) }",
	} {
		p := buildParsedSignatureTestProgram(t, src+"\n")
		if !p.Valid() || len(p.Functions) != 1 || len(p.Functions[0].Requirements) != 0 || len(p.Calls) != 1 {
			t.Fatal(p.Dump())
		}
	}
}

func TestInferredConstructorOperands(t *testing.T) {
	const src = `combine[t] = fn(x: t) t {
    z = t(0)
    sum = z + x
    sum + t(0x0)
}
`
	p := buildParsedSignatureTestProgram(t, src)
	if !p.Valid() || len(p.Functions) != 1 {
		t.Fatal(p.Dump())
	}
	ops := p.Functions[0].Requirements
	if len(ops) != 2 || ops[0].Name != "new" || ops[1].Name != "add" {
		t.Fatal(ops)
	}
	for i, want := range []string{"t(0)", "z + x"} {
		at := ops[i].Origin.Primary
		if src[at.Start:at.End] != want {
			t.Fatal(ops[i])
		}
	}
}

func TestDeclaredConstructorBody(t *testing.T) {
	for _, body := range []string{"t(0)", "t.new(0)", "return t(0x0)", "zero = t(0)\n zero", "x + t(0)"} {
		t.Run(body, func(t *testing.T) {
			src := `Bound[a] = contract(
    new = fn(0) a
    add = fn(a,a) a
)
make_value[t: Bound] = fn(x: t, y: t) t {
    ` + body + `
}
`
			p := buildParsedSignatureTestProgram(t, src)
			if !p.Valid() || len(p.Functions) != 1 || len(p.Functions[0].Requirements) != 2 {
				t.Fatal(p.Dump())
			}
			op := p.Functions[0].Requirements[0]
			if op.Name != "new" || op.Origin.Primary.Start != uint32(strings.Index(src, "new =")) {
				t.Fatal(op)
			}
		})
	}
}

func TestConstructorResultBinder(t *testing.T) {
	for _, src := range []string{
		"zero[t] = fn() t { t(0) }",
		"Bound[a] = contract(\n new = fn(0) a\n)\nzero[t: Bound] = fn() t { t(0) }",
	} {
		p := buildParsedSignatureTestProgram(t, src+"\n")
		if !p.Valid() || len(p.Functions) != 1 || len(p.Functions[0].Requirements) != 1 || len(p.EffectiveGenericContracts(p.Functions[0].ID)) != 1 {
			t.Error("expected a constructor on the generic result", src)
		}
	}
}
