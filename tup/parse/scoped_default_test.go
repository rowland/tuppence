package parse

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

func scopedTokens(t *testing.T, s string) []tok.Token {
	t.Helper()
	ts, e := tok.Tokenize([]byte(s), "defaults.tup")
	if e != nil {
		t.Fatal(e)
	}
	return ts
}

func TestScopedDefault(t *testing.T) {
	for _, s := range []string{"foo", "foo.bar", "foo.bar.baz", "Fruit.apple", "foo.Bar.baz", "foo.bar.Fruit.apple"} {
		t.Run(s, func(t *testing.T) {
			ts := scopedTokens(t, s)
			name, rest, e := ScopedIdentifier(ts)
			if e != nil || peek(rest).Type != tok.TokEOF || name.String() != s {
				t.Error(s, e, rest)
			}
			match, rest, e := MatchElement(ts)
			if _, ok := match.(*ast.Constant); !ok || e != nil || peek(rest).Type != tok.TokEOF || match.String() != s {
				t.Error(s, match, rest, e)
			}
			for _, src := range []string{
				"pick = fn(fruit: " + s + ") Fruit { fruit }",
				"pick = fn(" + s + ") Fruit { it }",
				"pick = fx(x: " + s + ", y: 2) { x }",
				"Basket = type(fruit: " + s + ")",
				"Basket = type(" + s + ")",
				"pick = fn(fruit: Fruit) Fruit { switch fruit { " + s + " { fruit } } }",
			} {
				item, r, err := TopLevelItem(scopedTokens(t, src))
				if err != nil || peek(r).Type != tok.TokEOF {
					t.Error(src, err, r)
					continue
				}
				printed := item.String()
				again, r, err := TopLevelItem(scopedTokens(t, printed))
				if err != nil || peek(r).Type != tok.TokEOF || again.String() != printed {
					t.Error(printed, err, r)
				}
			}
		})
	}
}

func TestScopedDefaultBoundary(t *testing.T) {
	for _, s := range []string{"Fruit.", "foo.Bar.Baz.boom", "foo.Bar.baz.boom", "Foo.Bar", "foo..bar", "foo.Fruit.apple()", "Fruit.apple + 1", ".apple", "foo.bar."} {
		for _, src := range []string{"pick = fn(x: " + s + ") Word { x }",
			"Basket = type(x: " + s + ")"} {
			if v, r, e := TopLevelItem(scopedTokens(t, src)); e == nil && peek(r).Type == tok.TokEOF {
				t.Error(src, v)
			}
		}
	}
	for _, s := range []string{"Fruit", "foo.Bar", "foo.bar.Fruit"} {
		ts := scopedTokens(t, s)
		if v, r, e := ScopedIdentifier(ts); e == nil && peek(r).Type == tok.TokEOF {
			t.Error(v)
		}
		m, r, e := MatchElement(ts)
		if _, ok := m.(*ast.TypeReference); !ok || e != nil || peek(r).Type != tok.TokEOF {
			t.Error(s, m, r, e)
		}
		x, r, e := Parameter(ts)
		if e != nil || peek(r).Type != tok.TokEOF {
			t.Fatal(s, r, e)
		}
		if _, ok := x.Type.(*ast.TypeReference); !ok {
			t.Error(x)
		}
	}
	for _, s := range []string{"t", "favorite"} {
		v, r, e := Parameter(scopedTokens(t, s))
		if e != nil || peek(r).Type != tok.TokEOF {
			t.Fatal(s, r, e)
		}
		if _, ok := v.Type.(*ast.Identifier); !ok {
			t.Error(v)
		}
	}
}
func TestScopedDefaultIdentity(t *testing.T) {
	const src = "fruit: foods.Fruit.apple"
	v, r, e := LabeledParameter(scopedTokens(t, src))
	if e != nil || peek(r).Type != tok.TokEOF {
		t.Fatal(e, r)
	}
	name, ok := v.Type.(*ast.ScopedIdentifier)
	if !ok || len(name.Path) != 2 || int(name.StartOffset) != len("fruit: ") || int(name.Length) != len("foods.Fruit.apple") {
		t.Fatalf("%#v", v.Type)
	}
	owner, ok := name.Path[0].(*ast.TypeReference)
	if !ok || owner.String() != "foods.Fruit" || name.Path[1].String() != "apple" {
		t.Fatal(name)
	}
	field, r, e := LabeledTupleTypeMember(scopedTokens(t, src))
	if e != nil || peek(r).Type != tok.TokEOF || field.Type != nil || field.Default == nil || field.Default.String() != name.String() {
		t.Fatal(field, r, e)
	}
}
