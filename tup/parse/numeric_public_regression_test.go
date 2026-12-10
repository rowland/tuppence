package parse

import (
	"github.com/rowland/tuppence/tup/tok"
	"testing"
)

func TestNumericLabelOverflowExplicit(t *testing.T) {
	for _, tc := range []struct {
		text     string
		overflow bool
		value    int64
	}{
		{"9223372036854775807", false, 9223372036854775807},
		{"9223372036854775808", true, 0},
		{"9_223_372_036_854_775_808", true, 0},
	} {
		tokens, err := tok.Tokenize([]byte(tc.text+": x"), "test.tup")
		if err != nil {
			t.Fatal(err)
		}
		arg, _, err := LabeledArgument(tokens)
		if err != nil {
			t.Fatal(err)
		}
		if arg.Ordinal.Overflow != tc.overflow || arg.Ordinal.IntegerValue != tc.value || arg.Ordinal.String() != tc.text {
			t.Errorf("label %s: got %+v, overflow %v", tc.text, arg.Ordinal, arg.Ordinal.Overflow)
		}
	}
}

func TestNumericConstructorCallAST(t *testing.T) {
	input := "Foo(x, 2: y, name: z, 0: w)"
	tokens, err := tok.Tokenize([]byte(input), "test.tup")
	if err != nil {
		t.Fatal(err)
	}
	call, rest, err := TypeConstructorCall(tokens)
	if err != nil || len(rest) != 1 || rest[0].Type != tok.TokEOF {
		t.Fatalf("constructor parse: %v %v", rest, err)
	}
	if call.String() != input || call.Arguments.Args == nil || len(call.Arguments.Args.Args) != 1 || call.Arguments.LabeledArgs == nil || len(call.Arguments.LabeledArgs.Args) != 3 {
		t.Fatalf("constructor AST: %+v", call)
	}
	labels := call.Arguments.LabeledArgs.Args
	if labels[0].Ordinal == nil || labels[0].Ordinal.String() != "2" || labels[0].Identifier != nil || labels[1].Identifier == nil || labels[1].Ordinal != nil || labels[2].Ordinal == nil || labels[2].Ordinal.String() != "0" {
		t.Fatalf("labels: %+v", labels)
	}
}

func TestInvalidNumericArgumentLabels(t *testing.T) {
	tokens, err := tok.Tokenize([]byte("12: x"), "test.tup")
	if err != nil {
		t.Fatal(err)
	}
	tokens[0].Invalid = true
	if arg, _, err := LabeledArgument(tokens); err == nil {
		t.Fatalf("accepted invalid decimal token: %+v", arg)
	}
	for _, input := range []string{"-1: x", "1.5: x", "0x10: x"} {
		t.Run(input, func(t *testing.T) {
			tokens, err := tok.Tokenize([]byte(input), "test.tup")
			if err != nil {
				return
			}
			if arg, _, err := LabeledArgument(tokens); err == nil {
				t.Fatalf("accepted %q as %+v", input, arg)
			}
		})
	}
}
