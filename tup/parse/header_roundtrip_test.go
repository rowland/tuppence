package parse

import (
	"testing"

	"github.com/rowland/tuppence/tup/tok"
)

// An AST printer may relocate grouping, but it must never turn a closure
// into a control body or drop a body from the end of the expression.
func TestHeaderRoundTrip(t *testing.T) {
	for _, src := range []string{
		"if f(x) { y }",
		"if (f(x) { |v| v }) { y }",
		"if ready(f(x) { |v| v }) { y }",
		"if a || f(x) { y }",
		"if a || (f(x) { |v| v }) { y }",
		"if (apply(x) { |v| v * 2 }) > 0 { y }",
		"if f(x) { y } else if (g(x) { |v| v }) { z }",
		"if (Box(x) { |v| v }) { y }",
		"if (array(Word, 2) { |v| v }) { y }",
		"if (f(x) { |v| v }).ready?() { y }",
		"switch (f(x) { |v| v }) { 1 { y } else { z } }",
		"if switch x { f() { |v| v }..9 { y } } { z }",
		"if (switch x { f() { |v| v }..9 { y } }) { z }",
		"if switch x { 0 { a } 1..f() { |v| v } { y } } { z }",
		"for item in items(x) { use(item) }",
		"for i = (f(x) { |v| v }); ready?(i); (next(i) { |v| v }) { i }",
		"inline for i in (items(x) { |v| v }) { i }",
	} {
		t.Run(src, func(t *testing.T) {
			format := func(s string) string {
				t.Helper()
				tokens, err := tok.Tokenize([]byte(s), "header.tup")
				if err != nil {
					t.Fatal(err)
				}
				n, rest, err := Expression(tokens)
				if err != nil || len(rest) != 1 || rest[0].Type != tok.TokEOF {
					t.Fatalf("%q: %v, remainder %v", s, err, rest)
				}
				return n.String()
			}
			first := format(src)
			if second := format(first); second != first {
				t.Errorf("unstable: %q -> %q", first, second)
			}
		})
	}
}
