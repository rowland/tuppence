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
