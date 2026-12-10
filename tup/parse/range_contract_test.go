package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
	"reflect"
	"testing"
)

func TestSwitchRangeContracts(t *testing.T) {
	for _, tc := range []struct {
		name, input, wantAST, wantErr string
		offset                        int
	}{
		{"valid", "switch value { 1..2 { 3 } else { 4 } } trailing", "switch value {\n  1..2 { 3 }\n  else { 4 }\n}", "", 14},
		{"malformed", "switch value { 1.. { 3 } } trailing", "", "error: expecting \"function block\", got \"}\"\n--> switch.tup:1:26", 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tokens, err := tok.Tokenize([]byte(tc.input), "switch.tup")
			if err != nil {
				t.Fatal(err)
			}
			node, rest, err := SwitchExpression(tokens)
			if tc.wantErr != "" {
				if err == nil || err.Error() != tc.wantErr || node != nil {
					t.Fatalf("AST = %#v, error = %v; want nil, %q", node, err, tc.wantErr)
				}
			} else {
				if err != nil || node == nil {
					t.Fatalf("AST = %#v, error = %v", node, err)
				}
				if len(node.Cases) != 1 {
					t.Fatalf("cases = %d, want 1", len(node.Cases))
				}
				if _, ok := node.Cases[0].Condition.(*ast.Range); !ok {
					t.Fatalf("condition = %T, want *ast.Range", node.Cases[0].Condition)
				}
				if got := node.String(); got != tc.wantAST {
					t.Fatalf("AST = %q, want %q", got, tc.wantAST)
				}
			}
			wantRest := tokens[tc.offset:]
			if !reflect.DeepEqual(rest, wantRest) || (rest == nil) != (wantRest == nil) || len(rest) != len(wantRest) || cap(rest) != cap(wantRest) || (cap(rest) > 0 && &rest[:1][0] != &wantRest[:1][0]) {
				t.Fatalf("remainder = %#v, want %#v", rest, wantRest)
			}
		})
	}
}

func TestRangeDirectContracts(t *testing.T) {
	for _, tc := range []struct {
		input            string
		offset           int
		err              string
		noMatch, matched bool
	}{
		{"1..2 trailing", 3, "", false, true},
		{"identifier other", 0, "no match", true, false},
		{"!", 0, "no match", true, false},
		{"(a, b)", 0, "no match", true, false},
		{"1..", 2, "error: expecting \"range bound\", got \"\"\n--> range.tup:1:4", false, false},
	} {
		t.Run(tc.input, func(t *testing.T) {
			tokens, err := tok.Tokenize([]byte(tc.input), "range.tup")
			if err != nil {
				t.Fatal(err)
			}
			node, rest, err := Range(tokens)
			if (err == ErrNoMatch) != tc.noMatch || (err == nil) != (tc.err == "") || (err != nil && err.Error() != tc.err) {
				t.Fatalf("error = %v", err)
			}
			wantRest := tokens[tc.offset:]
			if !reflect.DeepEqual(rest, wantRest) || (rest == nil) != (wantRest == nil) || len(rest) != len(wantRest) || cap(rest) != cap(wantRest) || (cap(rest) > 0 && &rest[:1][0] != &wantRest[:1][0]) {
				t.Fatalf("remainder = %#v, want %#v", rest, wantRest)
			}
			if tc.matched {
				start, _, e := RangeBound(tokens)
				if e != nil {
					t.Fatal(e)
				}
				end, _, e := RangeBound(tokens[2:])
				if e != nil {
					t.Fatal(e)
				}
				if !reflect.DeepEqual(node, ast.NewRange(start, end)) {
					t.Fatalf("AST = %#v", node)
				}
			} else if node != nil {
				t.Fatalf("unexpected AST %#v", node)
			}
		})
	}
}
