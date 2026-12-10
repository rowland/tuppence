package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/source"
	"github.com/rowland/tuppence/tup/tok"
	"strings"
	"testing"
)

func TestMultilineInterpolationMappedCases(t *testing.T) {
	for _, tc := range []struct {
		name, input, marker string
		line, column        int
	}{
		{"crlf utf8 escape", "a = ```\r\n    first\r\n    é \\n \\((1: x))\r\n    ```", "1: x", 2, 13},
		{"nested interpolation", "a = ```\n    \\(\"inner \\((1: x))\")\n    ```", "1: x", 1, 16},
		{"across lines", "a = ```\n    \\((\n       1: x))\n    ```", "1: x", 2, 7},
		{"ordinary input", "a = (1: x)", "1: x", 0, 5},
		{"header", "a = ```render((1: x))\n    text\n    ```", "1: x", 0, 15},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Module(source.NewSource([]byte(tc.input), "real.tup"), &ast.Module{})
			e, ok := err.(*Error)
			if !ok {
				t.Fatalf("got %T: %v", err, err)
			}
			if e.Filename != "real.tup" || e.Line != tc.line || e.Column != tc.column || e.Expecting != "dense tuple slots" || e.Got != "1" {
				t.Fatalf("got %#v marker offset %d", e, strings.Index(tc.input, tc.marker))
			}
		})
	}
}

func TestMultilineErrorEOFAndSuberrors(t *testing.T) {
	original := source.NewSource([]byte("    x\r\n"), "real.tup")
	synthetic := source.NewSource([]byte("x\r\n"), "synthetic.tup")
	token := tok.Token{File: synthetic, Offset: 3, Type: tok.TokEOF}
	child := errorExpecting("value", []tok.Token{token})
	parent := errorExpectingOneOf("expression", []tok.Token{token}, []error{child})
	remapMultilineError(parent, synthetic, original, []int32{4, 5, 6}, 7)
	for _, e := range []*Error{parent, child} {
		if e.Filename != "real.tup" || e.Line != 1 || e.Column != 0 || e.offset != 7 {
			t.Fatalf("got %#v", e)
		}
	}
}

func TestMultilineInterpolationErrorProvenance(t *testing.T) {
	input := "a = ```\n    text \\((1: x))\n    ```"
	_, err := Module(source.NewSource([]byte(input), "real.tup"), &ast.Module{})
	e, ok := err.(*Error)
	if !ok {
		t.Fatalf("got %T: %v", err, err)
	}
	if e.Filename != "real.tup" || e.Line != 1 || e.Column != 12 || e.Expecting != "dense tuple slots" || e.Got != "1" {
		t.Fatalf("got %#v", e)
	}
}
