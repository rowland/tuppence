package ir

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/source"
)

func TestCollectTypeDeclarationsPreservesPendingNamedTupleDefault(t *testing.T) {
	src := source.NewSource([]byte("Foo = type(value: 0)"), "test.tup")
	literal := ast.NewDecimalLiteral("0", 0, src, 18, 1)
	member := ast.NewLabeledTupleTypeMember(nil, ast.NewIdentifier("value", src, 12, 5), nil, literal)
	declaration := ast.NewTypeDeclaration(
		ast.NewTypeDeclarationLHS(nil, ast.NewTypeIdentifier("Foo", src, 0, 3), nil),
		ast.NewTypeTuple(ast.NewTupleType([]ast.TupleTypeMemberNode{member})),
	)

	collected := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(1), DeclID(10), []*ast.TypeDeclaration{declaration})
	if len(collected.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %#v", collected.Diagnostics)
	}
	if len(collected.PendingDefaults) != 1 {
		t.Fatalf("pending defaults = %#v, want one record", collected.PendingDefaults)
	}
	pending := collected.PendingDefaults[0]
	if !pending.Valid() || pending.Name != "value" || pending.Element != 0 || pending.Expression != literal {
		t.Fatalf("pending default was not preserved and validated: %#v", pending)
	}
	if pending.StructuredType != TypeID(11) {
		t.Fatalf("pending default structured type = %d, want declaration type 11", pending.StructuredType)
	}
}
