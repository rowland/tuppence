package parse

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/source"
	"github.com/rowland/tuppence/tup/tok"
)

func TestMetaExpressionRejectsNumericKey(t *testing.T) {
	for _, input := range []string{"$(0: x)", "$(name: x, 2: y)"} {
		tokens, err := tok.Tokenize([]byte(input), "test.tup")
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = Expression(tokens)
		if err == nil || !strings.Contains(err.Error(), "meta expression key") {
			t.Fatalf("Expression(%q): expected meta expression key diagnostic, got %v", input, err)
		}
	}
}

func TestMetaExpression(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    map[string]string
		wantErr bool
	}{
		{
			name:  "single key",
			input: `$(file: "config.json")`,
			want: map[string]string{
				"file": `"config.json"`,
			},
		},
		{
			name:  "multiple keys with trailing comma",
			input: `$(hash: "hello", algorithm: "sha256",)`,
			want: map[string]string{
				"hash":      `"hello"`,
				"algorithm": `"sha256"`,
			},
		},
		{
			name:  "trailing comma followed by comment",
			input: "$(name: x, # comment\n)",
			want:  map[string]string{"name": "x"},
		},
		{
			name:    "missing labeled arguments",
			input:   `$()`,
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			src := source.NewSource([]byte(test.input), "test.tup")
			tokens, err := tok.Tokenize(src.Contents, src.Filename)
			if err != nil {
				t.Fatalf("Tokenize(%q) = %v", test.input, err)
			}

			got, _, err := MetaExpression(tokens)
			if test.wantErr {
				if err == nil {
					t.Fatalf("MetaExpression(%q): want error, got nil", test.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("MetaExpression(%q): got error %v, want nil", test.input, err)
			}
			if len(got.KeyValues) != len(test.want) {
				t.Fatalf("MetaExpression(%q): got %d keys, want %d", test.input, len(got.KeyValues), len(test.want))
			}
			for key, wantValue := range test.want {
				value, ok := got.KeyValues[key]
				if !ok {
					t.Fatalf("MetaExpression(%q): missing key %q", test.input, key)
				}
				if value.String() != wantValue {
					t.Fatalf("MetaExpression(%q): key %q = %q, want %q", test.input, key, value.String(), wantValue)
				}
			}
		})
	}
}
