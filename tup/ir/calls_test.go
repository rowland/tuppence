package ir

import "testing"

func TestCallExpressionValidity(t *testing.T) {
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(2), Name: "parse", Arguments: []CallArgument{{Type: TypeID(3)}}, Origin: testOrigin()}
	if !call.Valid() {
		t.Fatal("complete call expression must be valid")
	}
}

func TestCallExpressionAllowsPositionalPrefixAndNamedSuffix(t *testing.T) {
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(2), Name: "parse", Arguments: []CallArgument{{Type: TypeID(3)}, {Name: "base", Type: TypeID(4)}}, Curry: true, Origin: testOrigin()}
	if !call.Valid() {
		t.Fatal("call with positional prefix, named suffix, and curry marker must be valid")
	}
}

func TestCallExpressionRejectsPositionalAfterNamed(t *testing.T) {
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(2), Name: "parse", Arguments: []CallArgument{{Name: "base", Type: TypeID(3)}, {Type: TypeID(4)}}, Origin: testOrigin()}
	if call.Valid() {
		t.Fatal("positional argument after named argument must be invalid")
	}
}

func TestCallExpressionRejectsDuplicateNamedArguments(t *testing.T) {
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(2), Name: "parse", Arguments: []CallArgument{{Name: "base", Type: TypeID(3)}, {Name: "base", Type: TypeID(4)}}, Origin: testOrigin()}
	if call.Valid() {
		t.Fatal("duplicate named arguments must be invalid")
	}
}
func TestCallExpressionAllowsCalleeStage(t *testing.T) {
	call := CallExpr{ID: ExprID(2), Scope: ScopeID(2), Callee: ExprID(1), Arguments: []CallArgument{{Type: TypeID(3)}}, Origin: testOrigin()}
	if !call.Valid() {
		t.Fatal("call stage with a callee expression must be valid")
	}
}
func TestCallExpressionAllowsQualifiedName(t *testing.T) {
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(2), Qualifier: "foo", Name: "bar", Arguments: []CallArgument{{Type: TypeID(3)}}, Origin: testOrigin()}
	if !call.Valid() {
		t.Fatal("qualified call expression must be valid")
	}
}

func TestCallExpressionRejectsMissingName(t *testing.T) {
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(2), Origin: testOrigin()}
	if call.Valid() {
		t.Fatal("call expression without a name must be invalid")
	}
}

func TestCallArgumentAllowsLiteralTemplate(t *testing.T) {
	call := CallExpr{
		ID:    ExprID(1),
		Scope: ScopeID(2),
		Name:  "parse",
		Arguments: []CallArgument{{
			Literal:         LiteralInteger,
			LiteralTemplate: true,
		}},
		Origin: testOrigin(),
	}
	if !call.Valid() {
		t.Fatal("immutable literal template argument must be valid")
	}
}

func TestCallArgumentValidatesExactIntegerLiteralTemplate(t *testing.T) {
	template := IntegerLiteralTemplate{
		Text:      "42",
		Origin:    testOrigin(),
		Sign:      IntegerLiteralSignPositive,
		Base:      10,
		Magnitude: []byte{42},
	}
	argument := CallArgument{
		Literal:              LiteralInteger,
		LiteralTemplate:      true,
		LiteralApplicability: template.Applicability(),
		IntegerLiteral:       &template,
	}
	if !argument.Valid() {
		t.Fatal("matching exact integer literal facts must be valid")
	}

	mutations := map[string]func(*CallArgument){
		"text": func(a *CallArgument) { a.IntegerLiteral.Text = "43" },
		"sign": func(a *CallArgument) { a.IntegerLiteral.Sign = IntegerLiteralSignNegative },
		"base": func(a *CallArgument) { a.IntegerLiteral.Base = 16 },
		"magnitude": func(a *CallArgument) {
			a.IntegerLiteral.Magnitude = []byte{43}
		},
		"origin":          func(a *CallArgument) { a.IntegerLiteral.Origin = Origin{} },
		"applicability":   func(a *CallArgument) { a.LiteralApplicability = IntegerLiteralApplicability{} },
		"category":        func(a *CallArgument) { a.Literal = LiteralFloat },
		"template marker": func(a *CallArgument) { a.LiteralTemplate = false },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			got := argument
			literal := *argument.IntegerLiteral
			literal.Magnitude = append([]byte(nil), literal.Magnitude...)
			got.IntegerLiteral = &literal
			mutate(&got)
			if got.Valid() {
				t.Fatal("inconsistent integer literal metadata must be invalid")
			}
		})
	}
}

func TestCallArgumentRejectsUnresolvedNonLiteral(t *testing.T) {
	call := CallExpr{
		ID:        ExprID(1),
		Scope:     ScopeID(2),
		Name:      "parse",
		Arguments: []CallArgument{{}},
		Origin:    testOrigin(),
	}
	if call.Valid() {
		t.Fatal("argument without a type or literal category must be invalid")
	}
}

func TestCallArgumentRejectsLiteralTemplateWithoutLiteral(t *testing.T) {
	call := CallExpr{
		ID:        ExprID(1),
		Scope:     ScopeID(2),
		Name:      "parse",
		Arguments: []CallArgument{{LiteralTemplate: true}},
		Origin:    testOrigin(),
	}
	if call.Valid() {
		t.Fatal("literal template marker without a literal category must be invalid")
	}
}
