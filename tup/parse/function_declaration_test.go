package parse

import (
	"slices"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/source"
	"github.com/rowland/tuppence/tup/tok"
)

func TestBoundedTypeParameterIsDeclarationOnly(t *testing.T) {
	tokenize := func(input string) []tok.Token {
		t.Helper()
		tokens, err := tok.Tokenize([]byte(input), "binder.tup")
		if err != nil {
			t.Fatal(err)
		}
		return tokens
	}
	for _, input := range []string{"sum[t: Addable]", "sum[t:Addable]"} {
		lhs, rest, err := FunctionDeclarationLHS(tokenize(input))
		if err != nil || lhs == nil || peek(rest).Type != tok.TokEOF || lhs.ParameterTypes != nil || lhs.BoundedTypeParameter == nil || lhs.BoundedTypeParameter.Name.Name != "t" || lhs.BoundedTypeParameter.Contract.Name != "Addable" {
			t.Fatalf("%q: expected a separate binder node, got %v (%v)", input, lhs, err)
		}
	}
	for _, input := range []string{"sum[t:]", "sum[_: Addable]", "sum[t: Addable, u]", "sum[u, t: Addable]", "sum[t: Addable, u: Addable]", "sum[Int, t: Addable,]"} {
		if _, _, err := FunctionDeclarationLHS(tokenize(input)); err == nil {
			t.Errorf("%q: expected invalid bounded binder", input)
		}
	}
	for _, input := range []string{"sum[t: Addable](x, y)", "sum[Int, t: Addable](x, y)"} {
		if _, _, err := FunctionCall(tokenize(input)); err == nil {
			t.Errorf("binder declaration was accepted in a call: %q", input)
		}
	}
}

func TestMixedFunctionDeclarationRejectsBinderDependentSelectors(t *testing.T) {
	for _, selector := range []string{
		"?t",
		"!t",
		"!Box[t]",
		"!Box[Inner[t]]",
		"!Result(value: ?t)",
		"!Box[(Int | t)]",
		"!Box[fn(t) Int]",
		"!Box[fn(Int) !t]",
		"!Box[fn(values: ...List[t]) Int]",
		"!Box[error(value: t)]",
		"!Box[fn() union(\nResult(value: t)\nerror\n)]",
		"!contract(\nvalue: t\n)",
		"!contract(\nread[!t] = fn() Int\n)",
	} {
		for _, list := range []string{selector + ", t: Addable", "t: Addable, " + selector} {
			input := "pick[" + list + "]"
			t.Run(input, func(t *testing.T) {
				tokens, err := tok.Tokenize([]byte(input), "mixed.tup")
				if err != nil {
					t.Fatal(err)
				}
				lhs, _, err := FunctionDeclarationLHS(tokens)
				if diagnostic, ok := err.(*Error); !ok || diagnostic.Expecting != "a concrete overload selector independent of the constrained type parameter" || diagnostic.Got != "t" {
					t.Fatalf("expected diagnostic at the binder reference, got %v (%v)", lhs, err)
				}
			})
		}
	}
}

func TestMixedFunctionDeclarationAcceptsConcreteWrappedSelectors(t *testing.T) {
	input := "pick[?t.Int, t: Addable, !Box[fn(t: Int) Int]]"
	tokens, err := tok.Tokenize([]byte(input), "mixed.tup")
	if err != nil {
		t.Fatal(err)
	}
	lhs, rest, err := FunctionDeclarationLHS(tokens)
	if err != nil || lhs == nil || peek(rest).Type != tok.TokEOF || lhs.BoundedTypeParameter == nil || lhs.ParameterTypes == nil {
		t.Fatalf("expected a binder and concrete wrapped selectors, got %v (%v)", lhs, err)
	}
	if got := lhs.String(); got != input {
		t.Fatalf("expected %s, got %s", input, got)
	}
}

func TestBinderDependentSelectorCheckDoesNotAffectLegacySyntax(t *testing.T) {
	for _, input := range []string{"pick[?t, t]", "pick[!t, t]", "pick[!Box[t], t]"} {
		tokens, err := tok.Tokenize([]byte(input), "legacy.tup")
		if err != nil {
			t.Fatal(err)
		}
		lhs, rest, err := FunctionDeclarationLHS(tokens)
		if err != nil || lhs == nil || peek(rest).Type != tok.TokEOF || lhs.String() != input {
			t.Fatalf("expected legacy declaration %s, got %v (%v)", input, lhs, err)
		}
		tokens, err = tok.Tokenize([]byte(input+"(x)"), "legacy.tup")
		if err != nil {
			t.Fatal(err)
		}
		if call, rest, err := functionCallTail(lhs.Name, tokens[1:]); err != nil || call == nil || call.ParameterTypes == nil || peek(rest).Type != tok.TokEOF {
			t.Errorf("expected legacy call %s(x), got %v (%v)", input, call, err)
		}
	}
}

func TestMixedFunctionDeclarationSelectors(t *testing.T) {
	for _, input := range []string{"pick[t: Addable, Int, Bytes]", "pick[Int, t: Addable, Bytes]", "pick[Int, Bytes, t: Addable]"} {
		t.Run(input, func(t *testing.T) {
			tokens, err := tok.Tokenize([]byte(input), "mixed.tup")
			if err != nil {
				t.Fatal(err)
			}
			lhs, rest, err := FunctionDeclarationLHS(tokens)
			if err != nil || lhs == nil || peek(rest).Type != tok.TokEOF || lhs.BoundedTypeParameter == nil || lhs.ParameterTypes == nil {
				t.Fatalf("expected a binder and selector list: %v (%v)", lhs, err)
			}
			var selectors []string
			for _, selector := range lhs.ParameterTypes.Parameters {
				selectors = append(selectors, selector.String())
			}
			if !slices.Equal(selectors, []string{"Int", "Bytes"}) || lhs.BoundedTypeParameter.Name.Name != "t" || lhs.BoundedTypeParameter.Contract.Name != "Addable" || lhs.String() != input {
				t.Fatalf("want return-first selectors, distinct binder, and preserved source order: selectors=%v, got %s", selectors, lhs)
			}
		})
	}
}

func TestRestOverloadSelector(t *testing.T) {
	tokens := func(input string) []tok.Token {
		t.Helper()
		ts, err := tok.Tokenize([]byte(input), "selector.tup")
		if err != nil {
			t.Fatal(err)
		}
		return ts
	}
	check := func(t *testing.T, types *ast.FunctionParameterTypes) {
		t.Helper()
		if types == nil || len(types.Parameters) != 2 || types.String() != "[Bag, ...Int]" {
			t.Fatalf("unexpected selectors: %v", types)
		}
		rest, ok := types.Parameters[1].(*ast.RestParameter)
		if !ok || rest.Type.String() != "Int" {
			t.Fatalf("unexpected rest selector: %#v", types.Parameters[1])
		}
	}
	for _, head := range []string{"collect[Bag, ...Int]", "Bag.new[Bag, ...Int]"} {
		t.Run(head+" declaration", func(t *testing.T) {
			ts := tokens(head + " = fn(args: ...Int) Bag { Bag() }")
			item, left, err := TopLevelItem(ts)
			if err != nil || peek(left).Type != tok.TokEOF {
				t.Fatalf("declaration: %v, remaining %v", err, left)
			}
			switch d := item.(type) {
			case *ast.FunctionDeclaration:
				check(t, d.LHS.ParameterTypes)
			case *ast.TypeQualifiedFunctionDeclaration:
				check(t, d.Function.LHS.ParameterTypes)
			default:
				t.Fatalf("unexpected declaration %T", item)
			}
		})
		t.Run(head+" call", func(t *testing.T) {
			expr, left, err := Expression(tokens(head + "(1)"))
			if err != nil || peek(left).Type != tok.TokEOF {
				t.Fatalf("call: %v, remaining %v", err, left)
			}
			call, ok := expr.(*ast.FunctionCall)
			if !ok {
				t.Fatalf("unexpected call %T", expr)
			}
			check(t, call.ParameterTypes)
		})
	}
}

func TestRestSelectorNotTypeArgument(t *testing.T) {
	ts, err := tok.Tokenize([]byte("Bag[Bag, ...Int](1)"), "selector.tup")
	if err != nil {
		t.Fatal(err)
	}
	if expr, left, err := Expression(ts); err == nil && peek(left).Type == tok.TokEOF {
		t.Fatalf("accepted rest selector on type head: %v", expr)
	}
}

func TestFunctionDeclarationLHS(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    *ast.FunctionDeclarationLHS
		wantErr bool
	}{
		{
			name:  "simple lhs",
			input: "atoi",
			want: ast.NewFunctionDeclarationLHS(
				ast.NewFunctionIdentifier("atoi", nil, 0, 4),
				nil,
			),
		},
		{
			name:  "lhs with selector types",
			input: "read[String]",
			want: ast.NewFunctionDeclarationLHS(
				ast.NewFunctionIdentifier("read", nil, 0, 4),
				ast.NewFunctionParameterTypes([]ast.FunctionParameterType{
					ast.NewTypeReference(nil, ast.NewTypeIdentifier("String", nil, 0, 6), nil, 0, 6),
				}),
			),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			RunParseTest(t, test.name, test.input, test.want, test.wantErr,
				"FunctionDeclarationLHS", FunctionDeclarationLHS, StringerCheck[*ast.FunctionDeclarationLHS])
		})
	}
}

func TestFunctionDeclarationSupportsGenericSelectorIdentifier(t *testing.T) {
	input := "identity[t] = fn(value: t) t { value }"
	src := source.NewSource([]byte(input), "test.tup")
	tokens, err := tok.Tokenize(src.Contents, src.Filename)
	if err != nil {
		t.Fatalf("Tokenize(%q) = %v", input, err)
	}
	got, remainder, err := FunctionDeclaration(tokens)
	if err != nil {
		t.Fatalf("FunctionDeclaration(%q) unexpected error: %v", input, err)
	}
	if len(remainder) != 1 || remainder[0].Type != tok.TokEOF {
		t.Fatalf("FunctionDeclaration(%q) left remainder: %v", input, remainder)
	}
	if got.LHS == nil || got.LHS.ParameterTypes == nil || len(got.LHS.ParameterTypes.Parameters) != 1 || got.LHS.ParameterTypes.Parameters[0].String() != "t" {
		t.Fatalf("generic selector was not preserved: %#v", got.LHS)
	}
}

func TestFunctionDeclarationLHSStringRoundTrip(t *testing.T) {
	input := "read[?String, !Handle]"
	src := source.NewSource([]byte(input), "test.tup")
	tokens, err := tok.Tokenize(src.Contents, src.Filename)
	if err != nil {
		t.Fatalf("Tokenize(%q) = %v", input, err)
	}

	got, remainder, err := FunctionDeclarationLHS(tokens)
	if err != nil {
		t.Fatalf("FunctionDeclarationLHS(%q) unexpected error: %v", input, err)
	}
	if len(remainder) != 1 || remainder[0].Type != tok.TokEOF {
		t.Fatalf("FunctionDeclarationLHS(%q) left remainder: %v", input, remainder)
	}
	if got.String() != input {
		t.Fatalf("FunctionDeclarationLHS(%q) = %q, want %q", input, got.String(), input)
	}
}

func TestFunctionDeclarationType(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    *ast.FunctionDeclarationType
		wantErr bool
	}{
		{
			name:  "pure declaration type with explicit return",
			input: "fn(v: String) !Int",
			want: ast.NewFunctionDeclarationType(
				false,
				[]ast.FunctionTypeParameter{
					ast.NewLabeledParameter(
						ast.NewAnnotations(nil),
						ast.NewIdentifier("v", nil, 0, 1),
						ast.NewTypeReference(nil, ast.NewTypeIdentifier("String", nil, 0, 6), nil, 0, 6),
					),
				},
				ast.NewReturnType(ast.NewUnionWithError([]ast.UnionMemberType{
					ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", nil, 0, 3), nil, 0, 3),
				}, true)),
				false,
			),
		},
		{
			name:  "pure declaration type with inferred return",
			input: "fn() _",
			want: ast.NewFunctionDeclarationType(
				false,
				nil,
				nil,
				true,
			),
		},
		{
			name:  "effectful declaration type with omitted return",
			input: "fx(message: String)",
			want: ast.NewFunctionDeclarationType(
				true,
				[]ast.FunctionTypeParameter{
					ast.NewLabeledParameter(
						ast.NewAnnotations(nil),
						ast.NewIdentifier("message", nil, 0, 7),
						ast.NewTypeReference(nil, ast.NewTypeIdentifier("String", nil, 0, 6), nil, 0, 6),
					),
				},
				nil,
				false,
			),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			RunParseTest(t, test.name, test.input, test.want, test.wantErr,
				"FunctionDeclarationType", FunctionDeclarationType, StringerCheck[*ast.FunctionDeclarationType])
		})
	}
}

func TestFunctionDeclaration(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    *ast.FunctionDeclaration
		wantErr bool
	}{
		{
			name:  "simple pure function declaration",
			input: "sqr = fn(i: Int) Int { i * i }",
			want: ast.NewFunctionDeclaration(
				nil,
				ast.NewFunctionDeclarationLHS(
					ast.NewFunctionIdentifier("sqr", nil, 0, 3),
					nil,
				),
				ast.NewFunctionDeclarationType(
					false,
					[]ast.FunctionTypeParameter{
						ast.NewLabeledParameter(
							ast.NewAnnotations(nil),
							ast.NewIdentifier("i", nil, 0, 1),
							ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", nil, 0, 3), nil, 0, 3),
						),
					},
					ast.NewReturnType(
						ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", nil, 0, 3), nil, 0, 3),
					),
					false,
				),
				ast.NewBlock(
					ast.NewBlockBody(
						[]ast.Statement{},
						ast.NewMulDivExpression(
							ast.NewIdentifier("i", nil, 0, 1),
							ast.OpMul,
							ast.NewIdentifier("i", nil, 0, 1),
						),
					),
				),
			),
		},
		{
			name:  "effectful function declaration with omitted return",
			input: "log = fx(message: String) { message }",
			want: ast.NewFunctionDeclaration(
				nil,
				ast.NewFunctionDeclarationLHS(
					ast.NewFunctionIdentifier("log", nil, 0, 3),
					nil,
				),
				ast.NewFunctionDeclarationType(
					true,
					[]ast.FunctionTypeParameter{
						ast.NewLabeledParameter(
							ast.NewAnnotations(nil),
							ast.NewIdentifier("message", nil, 0, 7),
							ast.NewTypeReference(nil, ast.NewTypeIdentifier("String", nil, 0, 6), nil, 0, 6),
						),
					},
					nil,
					false,
				),
				ast.NewBlock(
					ast.NewBlockBody(
						[]ast.Statement{},
						ast.NewIdentifier("message", nil, 0, 7),
					),
				),
			),
		},
		{
			name:  "function declaration with selector types and inferred return",
			input: "read[!String] = fn(handle: Handle) _ { handle }",
			want: ast.NewFunctionDeclaration(
				nil,
				ast.NewFunctionDeclarationLHS(
					ast.NewFunctionIdentifier("read", nil, 0, 4),
					ast.NewFunctionParameterTypes([]ast.FunctionParameterType{
						ast.NewFallibleType(
							ast.NewTypeReference(nil, ast.NewTypeIdentifier("String", nil, 0, 6), nil, 0, 6),
						),
					}),
				),
				ast.NewFunctionDeclarationType(
					false,
					[]ast.FunctionTypeParameter{
						ast.NewLabeledParameter(
							ast.NewAnnotations(nil),
							ast.NewIdentifier("handle", nil, 0, 6),
							ast.NewTypeReference(nil, ast.NewTypeIdentifier("Handle", nil, 0, 6), nil, 0, 6),
						),
					},
					nil,
					true,
				),
				ast.NewBlock(
					ast.NewBlockBody(
						[]ast.Statement{},
						ast.NewIdentifier("handle", nil, 0, 6),
					),
				),
			),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			RunParseTest(t, test.name, test.input, test.want, test.wantErr,
				"FunctionDeclaration", FunctionDeclaration, StringerCheck[*ast.FunctionDeclaration])
		})
	}
}

func TestFunctionParameterAcceptsParenthesizedTupleType(t *testing.T) {
	for _, row := range []struct {
		input string
		kind  string
		names []string
	}{
		{"a = fn(p: (Int, Int)) Int { 1 }", "tuple", nil},
		{"a = fn((Int, Int)) Int { 1 }", "tuple", nil},
		{"a = fn(p: (x: Int, y: Int)) Int { 1 }", "tuple", []string{"x", "y"}},
		{"a = fn(p: ()) Int { 1 }", "tuple", nil},
		{"a = fn(p: (Int | String)) Int { 1 }", "union", nil},
	} {
		t.Run(row.input, func(t *testing.T) {
			src := source.NewSource([]byte(row.input), "main.tup")
			tokens, err := tok.Tokenize(src.Contents, src.Filename)
			if err != nil {
				t.Fatal(err)
			}
			decl, rest, err := FunctionDeclaration(tokens)
			if err != nil || decl == nil || len(rest) != 1 || rest[0].Type != tok.TokEOF || len(decl.Type.Parameters) != 1 {
				t.Fatalf("declaration = %v rest = %v err = %v", decl, rest, err)
			}
			var paramType ast.FunctionTypeParameterType
			switch parameter := decl.Type.Parameters[0].(type) {
			case *ast.LabeledParameter:
				paramType = parameter.Type
			case *ast.Parameter:
				paramType = parameter.Type
			default:
				t.Fatalf("parameter = %T", decl.Type.Parameters[0])
			}
			switch row.kind {
			case "tuple":
				tuple, ok := paramType.(*ast.TupleType)
				if !ok {
					t.Fatalf("parameter type = %T, want tuple", paramType)
				}
				var names []string
				for _, member := range tuple.Members {
					if labeled, ok := member.(*ast.LabeledTupleTypeMember); ok && labeled.Identifier != nil {
						names = append(names, labeled.Identifier.Name)
					}
				}
				if !slices.Equal(names, row.names) {
					t.Fatalf("field names = %v, want %v", names, row.names)
				}
			case "union":
				if _, ok := paramType.(*ast.InlineUnion); !ok {
					t.Fatalf("parameter type = %T, want inline union", paramType)
				}
			}
		})
	}
}
