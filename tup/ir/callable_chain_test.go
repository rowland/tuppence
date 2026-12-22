package ir

import (
	"strings"
	"testing"
)

// Scalar-only calls still defer shadow diagnostics to the checked body.
func TestCallableScalarShadowControl(t *testing.T) {
	const prefix = `Word = type(internal.I64)
identity = fn(v: Word) Word {v}
use = fn(x: Word) Word {x}
run = fn(x: Word, identity: Word) Word {`
	for _, tc := range []struct {
		body  string
		calls int
	}{{"use(identity(x))", 2}, {"a = identity(x)\n a", 1}, {"identity(x)\n x", 1}, {"identity(x)", 1}} {
		p, d := buildSelectiveFunctions(t, "lib", "", prefix+tc.body+"}")
		if !p.Valid() || len(p.Calls) != tc.calls || len(d.Diagnostics) != 0 {
			t.Errorf("%s: calls=%d %v", tc.body, len(p.Calls), d.Formatted)
		}
	}
}

func TestCallableSelectorShadow(t *testing.T) {
	const prefix = `Word = type(internal.I64)
Other = type(internal.I32)
identity = fn(v: Word) Word {v}
produce[Other] = fn(x: Word) Other {0}
produce[t] = fn(x:t) fn(t) t {identity}
take = fn(cb: fn(Word) Word) Word {0}
run = fn(x: Word`
	for _, param := range []string{"", ", produce: Word"} {
		for _, body := range []string{"take(produce[Word](x))", "a = produce[Word](x)\n take(a)"} {
			p, d := buildSelectiveFunctions(t, "lib", "", prefix+param+") Word {"+body+"}")
			if !p.Valid() {
				t.Fatal(d.Formatted)
			}
			if param == "" {
				if len(p.Calls) != 2 || len(d.Diagnostics) != 0 || len(p.FindCallCandidates(p.Calls[1])) != 1 {
					t.Errorf("unshadowed %s: %v", body, d.Formatted)
				}
			} else if len(p.Calls) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "PARSED_CALL_LOCAL_UNSUPPORTED" {
				t.Errorf("shadowed %s: calls=%d %v", body, len(p.Calls), d.Formatted)
			}
		}
	}
}

func TestCallableChain(t *testing.T) {
	for _, producer := range []string{"produce = fn(x: Word) fn(Word) Word {identity}", "produce[t] = fn(x:t) fn(t) t {identity}"} {
		const base = `Word = type(internal.I64)
Other = type(internal.I32)
identity = fn(v: Word) Word {v}
mix = fn(cb: fn(Word) Word, other: fn(Word) Word) fn(Word) Word {cb}
take = fn(cb: fn(Word) Word) Word {0}
`
		for _, v := range []string{"mix(produce(x), identity)", "a", "b"} {
			prefix := ""
			if v == "a" || v == "b" {
				prefix = "a = mix(produce(x), identity)\n "
			}
			if v == "b" {
				prefix += "b = a\n "
			}
			for _, tc := range []struct {
				sig, body, code string
				count           int
			}{{"Word", "take(V)", "", 3}, {"fn(Word) Word", "V", "", 2}, {"fn(Other) Word", "V", "BODY_RESULT_MISMATCH", 2}} {
				src := base + producer + "\nrun = fn(x: Word) " + tc.sig + " {" + prefix + strings.ReplaceAll(tc.body, "V", v) + "}"
				p, d := buildSelectiveFunctions(t, "lib", "", src)
				if !p.Valid() || len(p.Calls) != tc.count || tc.code == "" && len(d.Diagnostics) != 0 || tc.code != "" && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code) {
					t.Errorf("%s %s %s: calls=%d %v", producer, v, tc.sig, len(p.Calls), d.Formatted)
				}
			}
		}
		for _, body := range []string{"take(produce(x))", "a = produce(x)\n take(a)", "a = produce(x)\n b = a\n take(b)"} {
			p, d := buildSelectiveFunctions(t, "lib", "", base+producer+"\nrun = fn(x: Word, produce: Word) Word {"+body+"}")
			if !p.Valid() || len(p.Calls) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "PARSED_CALL_LOCAL_UNSUPPORTED" {
				t.Errorf("shadowed %s: calls=%d %v", producer, len(p.Calls), d.Formatted)
			}
		}
	}
}
