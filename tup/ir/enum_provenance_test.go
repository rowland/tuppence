package ir

import "testing"

func TestEnumDefaultProvenance(t *testing.T) {
	for _, tc := range []string{"swap", "duplicate", "delete", "retarget", "missing", "missing-retarget"} {
		t.Run(tc, func(t *testing.T) {
			for _, tuple := range []bool{false, true} {
				src := "pick = fn(f: Fruit.apple, g: Fruit.banana) Fruit { f }\nx = fn() Fruit { pick() }"
				if tuple {
					src = "Basket = type(f: Fruit.apple, g: Fruit.banana)\nx = fn() Basket { Basket() }"
				}
				p, d := buildSelectiveFunctions(t, "lib", "", fruitEnum+src)
				if len(d.Formatted) != 0 || len(p.Calls) != 1 {
					t.Fatal(d.Formatted, p.Dump())
				}
				call := p.Calls[0]
				ids := p.FindCallCandidates(call)
				if len(ids) != 1 {
					t.Fatal(ids)
				}
				id := ids[0]
				fn, _ := p.Functions.Find(id)
				if _, ok := p.ResolveCallPlan(call, id); !ok {
					t.Fatal("no original plan")
				}
				a, b := fn.Parameters[0].Default, fn.Parameters[1].Default
				switch tc {
				case "missing", "missing-retarget":
					for i := range p.Functions {
						if p.Functions[i].ID == id {
							p.Functions[i].defaultSpans = nil
						}
					}
					if tc == "missing-retarget" {
						p.Expressions[0].Enum.Member = "banana"
					}
				case "swap":
					a, b = b, a
				case "duplicate":
					b = a
				case "delete":
					a = 0
				case "retarget":
					p.Expressions[0].Enum.Member = "banana"
				}
				fn.Parameters[0].Default, fn.Parameters[1].Default = a, b
				if tuple {
					typ, _ := p.Types.Find(fn.Result)
					typ.ElementDefaults[0], typ.ElementDefaults[1] = a, b
				}
				if p.Valid() {
					t.Errorf("tuple=%t: invalid snapshot accepted", tuple)
				}
				if len(p.FindCallCandidates(call)) != 0 {
					t.Errorf("tuple=%t: invalid candidate", tuple)
				}
				if _, ok := p.ResolveCallPlan(call, id); ok {
					t.Errorf("tuple=%t: invalid plan", tuple)
				}
			}
		})
	}
}
