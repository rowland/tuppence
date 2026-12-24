package ir

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// Exclude setup and ordinary table growth. Time a cold request followed by
// hits (or repeated failures, which must all stay cold).
func BenchmarkTupleTransaction(b *testing.B) {
	for _, n := range []int{8, 512} {
		var text strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&text, "Extra%d = type(internal.I64)\n", i)
		}
		pre := text.String() + transactionTypes + "run = fx(x: Octet) _ {\n"
		base, d := buildSelectiveFunctions(b, "lib", "", pre+"x              \n}")
		if len(d.Diagnostics) != 0 {
			b.Fatal(d.Formatted)
		}
		for _, accept := range []bool{false, true} {
			src := pre + "Box[Octet](255)\n}"
			if !accept {
				// Borrow the parsed literal 256 from a wider constructor.
				src = strings.Replace(src, "internal.U8", "internal.U16", 1)
				src = strings.Replace(src, "(255)", "(256)", 1)
			}
			seed, d := buildSelectiveFunctions(b, "lib", "", src)
			if len(d.Diagnostics) != 0 || len(seed.Calls) != 1 {
				b.Fatal(d.Formatted)
			}
			for _, count := range []int{1, 64} {
				b.Run(fmt.Sprintf("types=%d/accept=%t/sites=%d", n, accept, count), func(b *testing.B) {
					b.ReportAllocs()
					for i := 0; i < b.N; i++ {
						b.StopTimer()
						p := base.constructorProbe().Query().program
						p.Types = slices.Grow(p.Types, 1)
						p.Functions = slices.Grow(p.Functions, 2)
						p.Declarations = slices.Grow(p.Declarations, 2)
						for i := range p.Scopes {
							p.Scopes[i].Entries = slices.Grow(p.Scopes[i].Entries, 2)
						}
						p.Calls = slices.Grow(p.Calls, count)
						p.Diagnostics = slices.Grow(p.Diagnostics, count)
						first := p.index
						c := seed.Calls[0]
						box, _ := p.ResolveTypeName(c.Scope, "Box")
						octet, _ := p.ResolveTypeName(c.Scope, "Octet")
						b.StartTimer()
						for j := 0; j < count; j++ {
							c.ID = p.nextCallExprID()
							tx := p.bodyTupleBuilder()
							c.Constructed = tx.apply(box, []TypeID{octet}, c.Origin, 0)
							p.commitTupleCall(c, *tx.extra, c.Origin)
						}
						b.StopTimer()
						calls, defs := 0, 0
						if accept {
							calls, defs = count, 1
						}
						if len(p.Calls) != calls || len(p.Diagnostics) != count-calls || len(p.Types) != len(base.Types)+defs || len(p.Functions) != len(base.Functions)+2*defs || len(p.Declarations) != len(base.Declarations)+2*defs || p.index != first || p.delta != nil {
							b.Fatal("unexpected publication", len(p.Calls), p.Diagnostics)
						}
						b.StartTimer()
					}
				})
			}
		}
	}
}
