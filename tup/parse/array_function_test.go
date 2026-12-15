package parse

import (
	"github.com/rowland/tuppence/tup/tok"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
)

func TestArrayFunctionCall(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    *ast.ArrayFunctionCall
		wantErr bool
	}{
		{
			name:  "type only",
			input: "array(Int)",
			want: ast.NewArrayFunctionCall(
				ast.NewTypeIdentifier("Int", nil, 0, 3),
				nil,
			),
		},
		{
			name:  "type and size",
			input: "array(Int, 10)",
			want: ast.NewArrayFunctionCall(
				ast.NewTypeIdentifier("Int", nil, 0, 3),
				ast.NewDecimalLiteral("10", 10, nil, 0, 2),
			),
		},
		{
			name:    "missing type",
			input:   "array()",
			wantErr: true,
		},
		{
			name:    "lowercase type is invalid",
			input:   "array(int)",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		RunParseTest(
			t,
			tt.name,
			tt.input,
			tt.want,
			tt.wantErr,
			"ArrayFunctionCall",
			ArrayFunctionCall,
			StringerCheck[*ast.ArrayFunctionCall],
		)
	}
}
func TestArrayInitializerBlock(t *testing.T) {
	for _, input := range []string{"array(Int, n) { |i| i * 2 }", "array(Int, 10) { it }"} {
		tokens, err := tok.Tokenize([]byte(input), "app.tup")
		if err != nil {
			t.Fatal(err)
		}
		node, rest, err := ArrayFunctionCall(tokens)
		if err != nil || len(rest) != 1 || rest[0].Type != tok.TokEOF || node.String() != input {
			t.Fatalf("%v %v %v", node, rest, err)
		}
	}
}
