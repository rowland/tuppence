package ir

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
)

func TestReferenceExpressionValidity(t *testing.T) {
	cases := []ReferenceExpr{
		{ID: ExprID(1), Scope: ScopeID(1), Declaration: DeclID(2), Origin: testOrigin()},
		{ID: ExprID(1), Scope: ScopeID(1), Declaration: DeclID(2), Function: FunctionID(3), Origin: testOrigin()},
		{ID: ExprID(1), Scope: ScopeID(1), Declaration: DeclID(2), Value: ValueID(4), Origin: testOrigin()},
	}
	for _, reference := range cases {
		if !reference.Valid() {
			t.Errorf("reference expression %#v must be valid", reference)
		}
	}
}

func TestReferenceExpressionRejectsNonliteralDecodedValue(t *testing.T) {
	r := ReferenceExpr{ID: 1, Scope: 1, Declaration: 2, LiteralValue: "forged", Origin: testOrigin()}
	if r.Valid() {
		t.Fatal("nonliteral reference accepted decoded literal value")
	}
}

func TestStringReferenceMetadataValidity(t *testing.T) {
	base := ReferenceExpr{ID: 1, Scope: 1, Literal: LiteralString, LiteralText: `"text"`, LiteralValue: "text", LiteralTemplate: true, ResolvedType: 1, Constructor: 1, Adaptation: AdaptLiteral, Origin: testOrigin()}
	ambiguous := base
	ambiguous.LiteralAmbiguous = true
	if !ambiguous.Valid() {
		t.Fatal("non-default string reference must permit ambiguity metadata")
	}
	for name, tamper := range map[string]func(*ReferenceExpr){
		"negated":                func(r *ReferenceExpr) { r.LiteralNegated = true },
		"out of range":           func(r *ReferenceExpr) { r.LiteralOutOfRange = true },
		"positive applicability": func(r *ReferenceExpr) { r.LiteralApplicability.Positive = 1 },
		"negative applicability": func(r *ReferenceExpr) { r.LiteralApplicability.Negated = 1 },
		"ambiguous default":      func(r *ReferenceExpr) { r.InsertedDefault = true; r.LiteralAmbiguous = true },
	} {
		t.Run(name, func(t *testing.T) {
			r := base
			tamper(&r)
			if r.Valid() {
				t.Fatal("accepted forged string metadata")
			}
		})
	}
}

func TestReferenceExpressionAcceptsParserDecodedEscapedImportPath(t *testing.T) {
	reference := ReferenceExpr{
		ID: ExprID(1), Scope: ScopeID(1), Declaration: DeclID(2), Name: "answer",
		ImportPath: "a'b", ImportPathLiteral: ast.NewStringLiteral("\"a\\'b\"", "a'b", nil, 0, 6).StringValue, ImportModule: ModuleID(3), ImportOrigin: testOrigin(), Origin: Origin{Primary: Span{File: FileID(1), Start: 0, End: 6}},
	}
	if !reference.Valid() {
		t.Fatal("parser-accepted escaped import path was rejected")
	}
	reference.ImportPath = "other"
	if reference.Valid() {
		t.Fatal("mutated escaped import path was accepted")
	}
}

func TestReferenceExpressionRejectsConflictingTargets(t *testing.T) {
	for name, reference := range map[string]ReferenceExpr{
		"missing id":          {Scope: ScopeID(1), Declaration: DeclID(2), Origin: testOrigin()},
		"missing scope":       {ID: ExprID(1), Declaration: DeclID(2), Origin: testOrigin()},
		"missing declaration": {ID: ExprID(1), Scope: ScopeID(1), Origin: testOrigin()},
		"missing origin":      {ID: ExprID(1), Scope: ScopeID(1), Declaration: DeclID(2)},
		"function and value":  {ID: ExprID(1), Scope: ScopeID(1), Declaration: DeclID(2), Function: FunctionID(3), Value: ValueID(4), Origin: testOrigin()},
	} {
		if reference.Valid() {
			t.Errorf("%s reference expression must be invalid", name)
		}
	}
}
