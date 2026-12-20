package ir

import "testing"

// Exercise type-batch scheduling, not the language's module cycle policy.
func TestTupleUnrelatedImport(t *testing.T) {
	for _, provider := range []string{"alib", "zlib"} {
		for _, tc := range []struct{ name, source string }{
			{"unbounded", `lib = import("` + provider + `")
Word: type(internal.I64)
Pair[v] = type(x: v, y: v)`},
			{"bounded", `lib = import("` + provider + `")
(Other: Alias) = import("` + provider + `")
Word: type(internal.I64)
Unused[a] = contract(
 convert[Other, a] = fn(a) lib.Alias
)
Sum[a] = contract(
 add = fn(a, Word) a
)
Pair[v: Sum] = type(x: v, y: v)`},
		} {
			t.Run(provider+"/"+tc.name, func(t *testing.T) {
				p, r := buildSelectiveFunctions(t, provider, `app = import("main")
Alias: app.Word`, tc.source)
				var word, alias TypeID
				for _, typ := range p.Types {
					if typ.Name == "Word" {
						word = typ.ID
					}
				}
				for _, decl := range p.Declarations {
					if decl.Name == "Alias" {
						a, _ := p.Aliases.Find(decl.ID)
						alias = a.Target
					}
				}
				if len(r.Diagnostics) != 0 || !word.Valid() || alias != word {
					t.Fatalf("Word=%v Alias=%v: %v", word, alias, r.Formatted)
				}
			})
		}
	}
}
