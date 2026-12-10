package ir

import (
	"reflect"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/tok"
)

func TestContractRejectsForgedNonDecimalOrdinal(t *testing.T) {
	for _, tc := range []struct {
		text string
		want bool
	}{{"0", true}, {"0x0", false}, {"0b0", false}, {"-0", false}, {"0 trailing", false}} {
		t.Run(tc.text, func(t *testing.T) {
			tokens, err := tok.Tokenize([]byte("add(0: v.id, 1: v.id)"), "test.tup")
			if err != nil {
				t.Fatal(err)
			}
			expr, _, err := parse.Expression(tokens)
			if err != nil {
				t.Fatal(err)
			}
			expr.(*ast.FunctionCall).Arguments.LabeledArgs.Args[0].Ordinal.Value = tc.text
			_, ok := parsedFieldBoundCall(expr, "v", SourceFileTable{{ID: 1, Path: "test.tup"}})
			if ok != tc.want {
				t.Fatalf("ordinal %q: got %v want %v", tc.text, ok, tc.want)
			}
		})
	}
}

func TestNumericCallSlots(t *testing.T) {
	numeric := func(index int) CallArgument {
		a := CallArgument{Type: 1}
		field := reflect.ValueOf(&a).Elem().FieldByName("Ordinal")
		if !field.IsValid() || field.Kind() != reflect.Ptr || field.Type().Elem().Kind() != reflect.Int {
			t.Fatalf("CallArgument needs a distinct optional ordinal")
		}
		field.Set(reflect.ValueOf(&index))
		return a
	}
	params := []FunctionParameter{{Name: "a", Type: 1}, {Name: "b", Type: 1}, {Name: "c", Type: 1}}
	cases := []struct {
		name  string
		args  []CallArgument
		curry bool
		want  []int
		ok    bool
	}{
		{"reordered", []CallArgument{numeric(2), numeric(0), {Name: "b", Type: 1}}, false, []int{2, 0, 1}, true},
		{"overlap named", []CallArgument{numeric(0), {Name: "a", Type: 1}}, true, nil, false},
		{"overlap positional", []CallArgument{{Type: 1}, numeric(0)}, true, nil, false},
		{"out of range", []CallArgument{numeric(3)}, true, nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got []int
			ok := mapCallArgumentSlots(CallExpr{Arguments: tc.args, Curry: tc.curry}, params, func(_ CallArgument, i int) bool { got = append(got, i); return true })
			if ok != tc.ok || ok && !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v %v, want %v %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}
