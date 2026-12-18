package parse

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

func TestReturnExpressionSpan(t *testing.T) {
	for _, want := range []string{"return", "return n", "return-1", "return (n + 1)"} {
		for _, suffix := range []string{"   \n", "  # trailing\n"} {
			input := "  " + want + suffix
			tokens, err := tok.Tokenize([]byte(input), "test.tup")
			if err != nil {
				t.Fatal(err)
			}
			ret, _, err := ReturnExpression(tokens)
			if err != nil || ret == nil {
				t.Fatal(input, err)
			}
			if got := input[ret.Pos().Offset:ret.End().Offset]; got != want {
				t.Errorf("%q: span %q, want %q", input, got, want)
			}
		}
	}
}

func TestReturnExpression(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    *ast.ReturnExpression
		wantErr bool
	}{
		{
			name:  "bare return",
			input: "return",
			want:  ast.NewReturnExpression(nil),
		},
		{
			name:  "return with value",
			input: "return i",
			want: ast.NewReturnExpression(
				ast.NewIdentifier("i", nil, 0, 1),
			),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			RunParseTest(t, test.name, test.input, test.want, test.wantErr,
				"ReturnExpression", ReturnExpression, StringerCheck[*ast.ReturnExpression])
		})
	}
}
