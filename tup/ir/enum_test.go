package ir

import (
	"strings"
	"testing"
)

const fruitEnum = `Fruit = enum(
 apple
 banana
 plum = 0x10
 pear
 melon = 18446744073709551615
 mango
)
`

func TestEnumDeclaration(t *testing.T) {
	for _, src := range []string{fruitEnum + "Chosen = Fruit\n", "Chosen = Fruit\n" + fruitEnum} {
		p, d := buildSelectiveFunctions(t, "lib", "", src+"pick = fn(f: Chosen) Fruit { f }")
		if len(d.Formatted) != 0 {
			t.Fatal(d.Formatted)
		}
		if !strings.Contains(p.Dump(), "apple=0 banana=1 plum=16 pear=17 melon=18446744073709551615 mango=18446744073709551616") {
			t.Fatal(p.Dump())
		}
	}
}

func TestEnumDeclarationDuplicate(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "", "Fruit = enum(\n apple\n apple\n)")
	if len(d.Formatted) != 1 || !strings.Contains(d.Formatted[0], "ENUM_MEMBER_DUPLICATE") || len(p.Types) != 0 {
		t.Fatal(d.Formatted, p.Types)
	}
}

func TestEnumDefaults(t *testing.T) {
	for _, src := range []string{fruitEnum + "pick = fn(f: Fruit.apple) Fruit { f }", "pick = fn(f: Chosen.apple) Fruit { f }\nChosen = Fruit\n" + fruitEnum, "pick = fn(Fruit.apple) Fruit { it }\n" + fruitEnum} {
		p, d := buildSelectiveFunctions(t, "lib", "", src+"\nOther = enum(\n apple\n)\n")
		if len(d.Formatted) != 0 || len(p.Defaults) != 1 || len(p.Functions) != 1 {
			t.Fatal(d.Formatted, p.Dump())
		}
		fn := p.Functions[0]
		formal := fn.Parameters[0]
		def := p.Defaults[0]
		if formal.Type != fn.Result || formal.Default != def.ID || !strings.Contains(p.Dump(), ".apple") {
			t.Fatal(p.Dump())
		}
		call := CallExpr{ID: 1, Scope: def.Scope, Name: "pick", Origin: def.Origin}
		plan, ok := p.ResolveCallPlan(call, fn.ID)
		if !ok || len(plan.Defaults) != 1 || plan.Defaults[0].Default != def.ID {
			t.Fatal(plan, ok)
		}
		call.Arguments = []CallArgument{{Type: fn.Result}}
		if plan, ok := p.ResolveCallPlan(call, fn.ID); !ok || len(plan.Defaults) != 0 {
			t.Fatal(plan, ok)
		}
		other, ok := p.ResolveTypeName(def.Scope, "Other")
		if !ok {
			t.Fatal("missing Other")
		}
		call.Arguments[0].Type = other
		if len(p.FindCallCandidates(call)) != 0 {
			t.Fatal("accepted unrelated enum")
		}
	}
}

func TestEnumFields(t *testing.T) {
	for _, field := range []string{"fruit: Fruit.banana", "Fruit.banana"} {
		p, d := buildSelectiveFunctions(t, "lib", "", "Basket = type("+field+")\n"+fruitEnum)
		if len(d.Formatted) != 0 || len(p.Defaults) != 1 || len(p.Functions) != 1 || p.Functions[0].Parameters[0].Default != p.Defaults[0].ID {
			t.Fatal(d.Formatted, p.Dump())
		}
	}
}

func TestEnumMissing(t *testing.T) {
	for _, s := range []string{"pick = fn(f: Fruit.missing) Fruit { f }", "Basket = type(fruit: Fruit.missing)"} {
		p, d := buildSelectiveFunctions(t, "lib", "", fruitEnum+s)
		if len(d.Formatted) != 1 || !strings.Contains(d.Formatted[0], "ENUM_DEFAULT_UNRESOLVED") || len(p.Defaults)+len(p.Expressions)+len(p.Functions) != 0 {
			t.Fatal(d.Formatted, p.Dump())
		}
	}
}

func TestEnumSourceCalls(t *testing.T) {
	for _, arg := range []string{"", "Fruit.banana", "f: Fruit.plum", "Other.apple"} {
		p, d := buildSelectiveFunctions(t, "lib", "", fruitEnum+"Other = enum(\n apple\n)\npick = fn(f: Fruit.apple) Fruit { f }\nuse = fn() Fruit { pick("+arg+") }")
		if arg == "Other.apple" {
			if len(d.Formatted) != 1 || !strings.Contains(d.Formatted[0], "BODY_CALL_UNRESOLVED") {
				t.Fatal(d.Formatted)
			}
			continue
		}
		if len(d.Formatted) != 0 || len(p.Calls) != 1 {
			t.Fatal(arg, d.Formatted)
		}
		call := p.Calls[0]
		ids := p.FindCallCandidates(call)
		if len(ids) != 1 {
			t.Fatal(ids)
		}
		plan, ok := p.ResolveCallPlan(call, ids[0])
		if !ok {
			t.Fatal(plan)
		}
		if arg == "" {
			if len(plan.Defaults) != 1 {
				t.Fatal(plan)
			}
			def, _ := p.Defaults.Find(plan.Defaults[0].Default)
			e, _ := p.Expressions.Find(def.Expression)
			if e.Enum.String() != "Fruit.apple" || e.InsertedDefault || e.Constructor != 0 {
				t.Fatal(e)
			}
			p.Expressions[0].Enum.Member = "banana"
			if p.Valid() {
				t.Fatal("forged default")
			}
			continue
		}
		if len(plan.Defaults) != 0 || len(call.Arguments) != 1 || call.Arguments[0].Enum == nil || call.Arguments[0].Enum.String() != strings.TrimPrefix(arg, "f: ") {
			t.Fatal(call, plan)
		}
		call.Arguments[0].Enum.Member = "apple"
		if p.Valid() || len(p.FindCallCandidates(call)) != 0 {
			t.Fatal("forged member")
		}
		if _, ok := p.ResolveCallPlan(call, ids[0]); ok {
			t.Fatal("forged plan")
		}
	}
}

func TestEnumImport(t *testing.T) {
	for _, provider := range []string{"foods", "zfood"} {
		for _, export := range []bool{true, false} {
			library := fruitEnum
			if export {
				library = strings.Replace(library, "Fruit =", "Fruit:", 1)
			}
			p, d := buildSelectiveFunctions(t, provider, library, "lib = import(\""+provider+"\")\npick = fn(f: lib.Fruit.apple) _ { f }")
			if export {
				if len(d.Formatted) != 0 || len(p.Defaults) != 1 {
					t.Error(provider, d.Formatted)
				}
			} else if len(p.Defaults) != 0 || len(d.Formatted) == 0 {
				t.Fatal(d.Formatted)
			}
		}
	}
}

func TestEnumFieldProviderOrder(t *testing.T) {
	for _, provider := range []string{"foods", "zfood"} {
		lib := strings.Replace(fruitEnum, "Fruit =", "Fruit:", 1)
		for _, body := range []string{"Basket = type(f: lib.Fruit.apple)", "F = lib.Fruit\npick = fn(f: F.apple) F { f }\nrun = fn() F { pick(F.banana) }"} {
			p, d := buildSelectiveFunctions(t, provider, lib, "lib = import(\""+provider+"\")\n"+body)
			if len(d.Formatted) != 0 || len(p.Defaults) != 1 {
				t.Fatal(provider, body, d.Formatted)
			}
		}
	}
}

func TestEnumSnapshot(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "", fruitEnum+"pick = fn(f: Fruit.apple, g: Fruit.banana) Fruit { f }")
	if len(d.Formatted) != 0 || len(p.Defaults) != 2 {
		t.Fatal(d.Formatted)
	}
	v := p.Types[0]
	if !v.Origin.Primary.contains(v.Members[0].Origin.Primary) {
		t.Error("declaration excludes its members")
	}
	p.Types[0].Members[1].Origin = p.Types[0].Members[2].Origin
	if p.Valid() {
		t.Error("forged member span")
	}
	p, d = buildSelectiveFunctions(t, "lib", "", fruitEnum+"pick = fn(f: Fruit.apple, g: Fruit.banana) Fruit { f }")
	if len(d.Formatted) != 0 {
		t.Fatal(d.Formatted)
	}
	params := p.Functions[0].Parameters
	params[0].Default, params[1].Default = params[1].Default, params[0].Default
	if p.Valid() {
		t.Error("swapped same-type defaults")
	}
}
