package ir

import (
	"strings"
	"testing"
)

func TestNamedDefault(t *testing.T) {
	for _, tc := range []struct{ name, defs, lib string }{
		{"limit", "limit = 7\n", ""},
		{"Int.limit", "Int.limit = 7\n", ""},
		{"cfg.limit", "cfg = import(\"cfg\")\n", "limit: 7\n"},
		{"cfg.Options.limit", "cfg = import(\"cfg\")\n", "Options: type(internal.I32)\nOptions.limit: 7\n"},
	} {
		for _, decl := range []string{"choose = fn(n: " + tc.name + ") Int { n }\nx = fn() Int { choose() }\n", "OptionsLocal = type(n: " + tc.name + ")\nx = fn() OptionsLocal { OptionsLocal() }\n"} {
			for _, src := range []string{decl + tc.defs, tc.defs + decl} {
				p, d := buildSelectiveFunctions(t, "cfg", tc.lib, "Int = type(internal.I64)\n"+src)
				if len(d.Formatted) != 0 || !p.Valid() || len(p.Defaults) != 1 || len(p.Calls) != 1 {
					t.Errorf("%s: %v defaults=%d calls=%d", src, d.Formatted, len(p.Defaults), len(p.Calls))
					continue
				}
				call := p.Calls[0]
				ids := p.FindCallCandidates(call)
				if len(ids) != 1 {
					t.Fatal(ids)
				}
				plan, ok := p.ResolveCallPlan(call, ids[0])
				if !ok || len(plan.Defaults) != 1 {
					t.Fatal(plan)
				}
				def, _ := p.Defaults.Find(plan.Defaults[0].Default)
				e, _ := p.Expressions.Find(def.Expression)
				if e.LiteralText != "7" || !strings.Contains(p.Dump(), "constant="+tc.name+" ") {
					t.Error(p.Dump())
				}
			}
		}
	}
}

func TestNamedDefaultBoundary(t *testing.T) {
	for _, tc := range []struct{ name, defs, lib string }{
		{"limit", "limit = mut 7\n", ""},
		{"limit", "limit = supply()\nsupply = fn() Int { 7 }\n", ""},
		{"cfg.limit", "cfg = import(\"cfg\")\n", "limit = 7\n"},
		{"cfg.Options.limit", "cfg = import(\"cfg\")\n", "Options: type(internal.I32)\nOptions.limit = 7\n"},
		{"Int.limit", "Int.limit = 7\nInt.limit = 8\n", ""},
	} {
		for _, decl := range []string{"choose = fn(n: " + tc.name + ") Int { n }", "Basket = type(n: " + tc.name + ")"} {
			p, d := buildSelectiveFunctions(t, "cfg", tc.lib, "Int = type(internal.I64)\n"+tc.defs+decl)
			if len(d.Formatted) != 1 || !strings.Contains(d.Formatted[0], "CONSTANT_DEFAULT_UNRESOLVED") || len(p.Defaults) != 0 {
				t.Error(decl, d.Formatted, len(p.Defaults))
			}
		}
	}
}

func TestNamedDefaultBinder(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "cfg", "", "Int = type(internal.I64)\nt = 7\nid[t] = fn(x: t) t { x }\nget = fn(x: t) Int { x }")
	id, _ := functionByName(p, "id")
	if len(d.Formatted) != 0 || len(p.Defaults) != 1 || !id.Generic || id.Parameters[0].Default != 0 {
		t.Fatal(d.Formatted, p.Dump())
	}
}

func TestNamedDefaultChecked(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "cfg", "limit: 123\n", loopIndexTypes+`cfg = import("cfg")
limit = 7
produce = fn(a: limit, b: cfg.limit) String { "AB" }
relay = fn() String { produce() }
`)
	f, _ := functionByName(p, "relay")
	if len(d.Formatted) != 0 || !p.StringForward(f.ID) {
		t.Fatal(d.Formatted, "no checked relay")
	}
	args, ok := p.IntegerDefaults(f.StraightLine.Operations[0])
	if !ok || len(args) != 2 || args[0].Source.IntegerLiteral.Text != "7" || args[1].Source.IntegerLiteral.Text != "123" {
		t.Fatal(args)
	}
}

func TestNamedDefaultFloat(t *testing.T) {
	for _, decl := range []string{"use = fn(x: sample) Float { x }", "Box = type(x: sample)"} {
		p, d := buildSelectiveFunctions(t, "cfg", "", "Float = type(internal.F64)\nsample = 1.25\n"+decl)
		if len(d.Formatted) != 0 || len(p.Defaults) != 1 {
			t.Error(decl, d.Formatted)
		}
	}
}

func TestNamedDefaultMissingConstructor(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "cfg", "", "String = type(internal.I64)\nsample = \"abc\"\nuse = fn(x: sample) String { x }")
	if len(d.Formatted) != 1 || !strings.Contains(d.Formatted[0], "FUNCTION_DEFAULT_UNAVAILABLE") || len(p.Defaults) != 0 {
		t.Fatal(d.Formatted)
	}
}

func TestNamedDefaultDefinitionScope(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "cfg", "Int: type(internal.I64)\nlimit = 7\nchoose: fn(n: limit) Int { n }\n", "cfg = import(\"cfg\")\nInt = cfg.Int\nlimit = 9\nrun = fn() Int { cfg.choose() }\n")
	if len(d.Formatted) != 0 || len(p.Calls) != 1 || len(p.Defaults) != 1 {
		t.Fatal(d.Formatted, p.Dump())
	}
	e, _ := p.Expressions.Find(p.Defaults[0].Expression)
	if e.LiteralText != "7" {
		t.Error(e)
	}
}

func TestNamedDefaultEvidence(t *testing.T) {
	for _, corrupt := range []string{"lost", "changed", "wrong file", "literal", "spelling"} {
		p, d := buildSelectiveFunctions(t, "cfg", "limit: 7\n", "cfg = import(\"cfg\")\nInt = type(internal.I64)\nchoose = fn(n: cfg.limit) Int { n }\nx = fn() Int { choose() }\n")
		if len(d.Formatted) != 0 || len(p.Calls) != 1 {
			t.Fatal(d.Formatted)
		}
		call := p.Calls[0]
		id := p.FindCallCandidates(call)[0]
		for i := range p.Expressions {
			e := &p.Expressions[i]
			if e.constant == nil {
				continue
			}
			switch corrupt {
			case "spelling":
				e.constant.spelling = "cfg.other"
			case "lost":
				e.constant = nil
			case "changed":
				e.constant.definition.Start++
				e.constant.definition.End++
			case "wrong file":
				e.constant.definition.File = e.Origin.Primary.File
			case "literal":
				e.LiteralText = "8"
			}
		}
		if _, ok := p.ResolveCallPlan(call, id); ok || p.Valid() || len(p.FindCallCandidates(call)) != 0 {
			t.Error(corrupt)
		}
	}
}

func TestNamedDefaultScopeBoundary(t *testing.T) {
	for _, tc := range []struct{ decl, want string }{
		{"f[t] = fn(x: t, n: limit) t { x }", "7"},
		{"f[t] = fn(x: t, n: Int.zero) t { x }", "0"},
		{"f[cfg] = fn(x: cfg, n: cfg.limit) cfg { x }", ""},
		{"outer = fn() Int { inner = fn(x: Int.zero) Int { x }; inner() }", "0"},
		{"outer = fn() Int { inner = fn(x: limit) Int { x }; inner() }", "7"},
		{"outer = fn() Int { size = 3; inner = fn(x: size) Int { x }; inner() }", "3"},
		{"outer = fn() Int { limit = 2; size = limit + 3; inner = fn(x: size) Int { x }; inner() }", "5"},
		{"outer = fn(limit: Int) Int { inner = fn(x: limit) Int { x }; inner() }", ""},
		{"outer = fn() Int { limit = mut 2; inner = fn(x: limit) Int { x }; inner() }", ""},
		{"outer = fn(cfg: Int) Int { inner = fn(x: cfg.limit) Int { x }; inner() }", ""},
		{"outer = fn() Int { inner = fn(x: limit) Int { x }; limit = 5; inner() }", "7"},
		{"outer = fn() Int { size = limit; limit = 5; inner = fn(x: size) Int { x }; inner() }", "7"},
	} {
		p, d := buildSelectiveFunctions(t, "cfg", "limit: 7\n", "cfg = import(\"cfg\")\nInt = type(internal.I64)\nInt.zero = 0\nlimit = 7\n"+tc.decl)
		if tc.want == "" {
			if len(d.Formatted) == 0 || len(p.Defaults) != 0 {
				t.Error(tc.decl, d.Formatted, len(p.Defaults))
			}
			continue
		}
		if len(d.Formatted) != 0 || len(p.Defaults) != 1 {
			t.Error(tc.decl, d.Formatted, len(p.Defaults))
			continue
		}
		e, _ := p.Expressions.Find(p.Defaults[0].Expression)
		if e.LiteralText != tc.want {
			t.Error(tc.decl, e.LiteralText)
		}
	}
}
