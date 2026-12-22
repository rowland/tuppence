package ir

import "testing"

func TestGenericAnonymousTupleResultConstructor(t *testing.T) {
	for _, tc := range []struct {
		name, signature, args string
		closed                bool
	}{
		{"positional", "fn(x: t) (t, t) { (x, x) }", "x", false},
		{"labeled", "fn(x: t) (first: t, second: t) { (x,x) }", "x", false},
		{"mixed", "fn(x: t, w: Word) (Word, t) { (w, x) }", "x, x", false},
		{"nested", "fn(x: t, w: Word) (Word, (t, t)) { (w, (x, x)) }", "x, x", false},
		{"closed", "fn(x: t, w: Word) (Word, Word) { (w, w) }", "x, x", true},
	} {
		for _, called := range []bool{false, true} {
			call := ""
			name := tc.name + "/uncalled"
			if called {
				call = "\nrun = fn(x: Word) Word { pair(" + tc.args + ") }"
				name = tc.name + "/called"
			}
			t.Run(name, func(t *testing.T) {
				p, _ := buildSelectiveFunctions(t, "lib", "", `Word = type(internal.I64)
pair[t] = `+tc.signature+call)
				pair, ok := functionByName(p, "pair")
				result, found := p.Types.Find(pair.Result)
				if !ok || !pair.Generic || !found || result.Kind != TypeTuple || result.DefaultConstructor.Valid() != tc.closed {
					t.Fatalf("unexpected generic tuple result: %+v\n%s", result, p.Dump())
				}
			})
		}
	}
}
