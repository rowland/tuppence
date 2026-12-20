package ir

import "testing"

func TestReceiverSiblings(t *testing.T) {
	for _, head := range []string{"keep(n).pick(", "n.pick(", "pick(n,"} {
		for _, args := range []string{"1/0,missing", "missing,1/0"} {
			t.Run(head+args, func(t *testing.T) {
				p, _ := buildSelectiveFunctions(t, "lib", `Int: type(internal.I64)
pick: fn(a: Int,b: Int,c: Int) Int { a }
`, `(Number: Int) = import("lib")
keep = fn(a: Number) Number { a }
pick = fn(a: Number,b: Number,c: Number) Number { a }
digit = fn(n: Number) Number { `+head+args+`) }
`)
				first, second := "INTEGER_DIVISION_BY_ZERO", "BODY_UNDEFINED_IDENTIFIER"
				if args[0] == 'm' {
					first, second = second, first
				}
				if !p.Valid() || len(p.Diagnostics) != 2 || p.Diagnostics[0].Code != first || p.Diagnostics[1].Code != second {
					t.Error(p.Diagnostics)
				}
				for _, c := range p.Calls {
					if c.Name == "pick" {
						t.Error("rejected consumer retained")
					}
				}
			})
		}
	}
}
