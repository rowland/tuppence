package ir

import (
	"fmt"
	"strings"
	"testing"
)

// Replay one selected Box[t] result with growing unrelated inventory.
// Exclude candidate matching and constructor publication from timing.
func BenchmarkTupleReplay(b *testing.B) {
	for _, n := range []int{8, 512} {
		var src strings.Builder
		src.WriteString(`Word = type(internal.I64)
Box[t] = type(value: t)
makebox[t] = fn(x: t) Box[t] { (value: x) }
`)
		for i := 0; i < n; i++ {
			fmt.Fprintf(&src, "Extra%d = type(internal.I64)\n", i)
		}
		p, d := buildSelectiveFunctions(b, "lib", "", src.String())
		if !p.Valid() || len(d.Diagnostics) > 0 {
			b.Fatal(d.Formatted)
		}
		fn, _ := functionByName(p, "makebox")
		var word TypeID
		for _, v := range p.Types {
			if v.Name == "Word" {
				word = v.ID
			}
		}
		r := CallCandidateResult{
			Call: CallExpr{Origin: fn.Origin},
			GenericBindings: []GenericCandidateBindings{{
				Candidate:           fn.ID,
				GenericCallBindings: GenericCallBindings{TypeArguments: []TypeID{word}},
			}},
		}
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			measure := func(name string, read func() TypeID, want TypeID) {
				b.Run(name, func(b *testing.B) {
					for b.Loop() {
						if got := read(); got != want {
							b.Fatalf("got %d want %d", got, want)
						}
					}
				})
			}
			replay := func() TypeID { return p.boundCallResult(fn, r) }
			measure("miss", replay, 0)
			tx := p.bodyTupleBuilder()
			id := resolveBoundResult(p, fn, r, tx)
			if !id.Valid() || len(*tx.extra) != 1 {
				b.Fatal("missing application", id)
			}
			measure("reuse", func() TypeID { return resolveBoundResult(p, fn, r, tx) }, id)
			if len(*tx.extra) != 1 {
				b.Fatal("duplicate application")
			}
			p.Types = append(p.Types, (*tx.extra)...)
			measure("hit", replay, id)
		})
	}
}
