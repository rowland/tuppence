package ir

import (
	"strings"
	"testing"
)

func TestConstantExpressions(t *testing.T) {
	for _, tc := range []struct {
		defs, text string
		neg        bool
	}{
		{"limit = middle\nmiddle = base\nbase = 7", "7", false},
		{"limit = (base + 1) * 2\nbase = 4", "10", false},
		{"limit = -17 / 3", "5", true}, {"limit = -17 % 3", "2", true},
		{"limit = 18446744073709551616 - 18446744073709551613", "3", false},
		{"limit = Int.value + Int.value\nInt.value = 2", "4", false},
	} {
		for _, decl := range []string{"pick = fn(x: limit) Int { x }\nrun = fn() Int { pick() }", "Box = type(x: limit)\nrun = fn() Box { Box() }"} {
			p, d := buildSelectiveFunctions(t, "cfg", "", "Int = type(internal.I64)\n"+decl+"\n"+tc.defs)
			if len(d.Formatted) != 0 || len(p.Defaults) != 1 || len(p.Calls) != 1 {
				t.Error(tc, decl, d.Formatted)
				continue
			}
			e, _ := p.Expressions.Find(p.Defaults[0].Expression)
			if e.LiteralText != tc.text || e.LiteralNegated != tc.neg || len(p.FindCallCandidates(p.Calls[0])) != 1 {
				t.Error(tc, e)
			}
		}
	}
}

func TestConstantFailure(t *testing.T) {
	for _, tc := range []struct{ defs, code string }{{"n = n", "CONSTANT_DEFAULT_CYCLE"}, {"n = m + 1\nm = n", "CONSTANT_DEFAULT_CYCLE"}, {"n = 5 / z\nz = 3 - 3", "INTEGER_DIVISION_BY_ZERO"}, {"n = 1 % 0", "INTEGER_DIVISION_BY_ZERO"}, {"n = 1 ?/ 2", "CONSTANT_DEFAULT_UNRESOLVED"}, {"n = base\nbase = mut 7", "CONSTANT_DEFAULT_UNRESOLVED"}} {
		for _, decl := range []string{"pick = fn(x: n) Int { x }", "Box = type(x: n)"} {
			p, d := buildSelectiveFunctions(t, "cfg", "", "Int = type(internal.I64)\n"+tc.defs+"\n"+decl)
			if len(d.Formatted) != 1 || !strings.Contains(d.Formatted[0], tc.code) || len(p.Defaults) != 0 {
				t.Error(tc, d.Formatted)
			}
		}
	}
}

func TestConstantEnumAlias(t *testing.T) {
	for _, decl := range []string{"pick = fn(x: favorite) Fruit { x }", "Box = type(x: favorite)"} {
		p, d := buildSelectiveFunctions(t, "cfg", "", fruitEnum+"favorite = first\nfirst = Fruit.apple\n"+decl)
		if len(d.Formatted) != 0 || len(p.Defaults) != 1 {
			t.Error(d.Formatted)
			continue
		}
		e, _ := p.Expressions.Find(p.Defaults[0].Expression)
		if e.Enum.String() != "Fruit.apple" || e.InsertedDefault {
			t.Error(e)
		}
	}
}

func TestConstantImportedAlias(t *testing.T) {
	for _, mod := range []string{"cfg", "zcfg"} {
		p, d := buildSelectiveFunctions(t, mod, "limit: 20\n", "conf = import(\""+mod+"\")\nInt = type(internal.I64)\nbase = 1\ntwice = conf.limit * 2\ncount = twice + 2\nBox = type(x: count)\n")
		if len(d.Formatted) != 0 || len(p.Defaults) != 1 {
			t.Error(d.Formatted)
			continue
		}
		e, _ := p.Expressions.Find(p.Defaults[0].Expression)
		if e.LiteralText != "42" {
			t.Error(e)
		}
	}
}
func TestConstantImportedEnum(t *testing.T) {
	const lib = "Fruit: enum(\n apple\n pear\n)\nOptions: type(internal.I32)\nOptions.favorite: Fruit.apple\n"
	for _, provider := range []string{"cfg", "zcfg"} {
		for _, shadow := range []string{"", "Fruit = enum(\n apple\n)\n"} {
			for _, decl := range []string{"Box = type(x: c.Options.favorite)", "f = fn(x: c.Options.favorite) _ { x }"} {
				p, d := buildSelectiveFunctions(t, provider, lib, "c = import(\""+provider+"\")\n"+shadow+decl)
				if len(d.Formatted) != 0 || len(p.Defaults) != 1 {
					t.Error(provider, shadow, decl, d.Formatted)
					continue
				}
				e, _ := p.Expressions.Find(p.Defaults[0].Expression)
				if e.Enum.String() != "c.Fruit.apple" || !p.validEnumReference(e.Scope, e.ResolvedType, e.Enum) {
					t.Error(e.Enum)
				}
			}
		}
	}
}

func TestConstantPrivateEnum(t *testing.T) {
	const lib = "Fruit = enum(\n apple\n)\nOptions: type(internal.I32)\nOptions.favorite: Fruit.apple\n"
	p, d := buildSelectiveFunctions(t, "cfg", lib, "c = import(\"cfg\")\nFruit = enum(\n apple\n)\nBox = type(x: c.Options.favorite)")
	if len(d.Formatted) != 1 || !strings.Contains(d.Formatted[0], "CONSTANT_DEFAULT_UNRESOLVED") || len(p.Defaults) != 0 {
		t.Fatal(d.Formatted)
	}
}

func TestConstantPrivateDependency(t *testing.T) {
	for _, provider := range []string{"cfg", "zcfg"} {
		p, d := buildSelectiveFunctions(t, provider, "Options: type(internal.I32)\nbase = 20\nOptions.limit: base * 2\n", "conf = import(\""+provider+"\")\nInt = type(internal.I64)\nbase = 1\nBox = type(x: conf.Options.limit)\n")
		if len(d.Formatted) != 0 || len(p.Defaults) != 1 {
			t.Error(d.Formatted)
			continue
		}
		e, _ := p.Expressions.Find(p.Defaults[0].Expression)
		if e.LiteralText != "40" {
			t.Error(e)
		}
	}
}
func TestConstantFoldLimit(t *testing.T) {
	src := "Int = type(internal.I64)\nx = 2\n"
	prev := "x"
	for i := 0; i < 17; i++ {
		name := prev + "x"
		src += name + " = " + prev + " * " + prev + "\n"
		prev = name
	}
	p, d := buildSelectiveFunctions(t, "cfg", "", src+"Box = type(n: "+prev+")")
	if len(d.Formatted) != 1 || !strings.Contains(d.Formatted[0], "INTEGER_FOLD_LIMIT") || len(p.Defaults) != 0 {
		t.Error(d.Formatted)
	}
}
