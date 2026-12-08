package parse

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
)

func TestTupleTypePreservesNamedLiteralDefault(t *testing.T) {
	var declaration *ast.TypeDeclaration
	RunParseTest(t, "named literal default", "Foo = type(value: 0)", ast.NewTypeDeclaration(nil, nil), false, "TypeDeclaration", TypeDeclaration, func(t *testing.T, _, _ string, got, _ *ast.TypeDeclaration) {
		declaration = got
	})
	if declaration == nil {
		t.Fatal("declaration was not parsed")
	}
	member := declaration.RHS.(*ast.TypeTuple).TupleType.Members[0].(*ast.LabeledTupleTypeMember)
	if member.Type != nil {
		t.Fatalf("literal default must not be discarded as a type: %#v", member.Type)
	}
	if got := member.Default.String(); got != "0" {
		t.Fatalf("default = %q, want 0", got)
	}
	if got := declaration.String(); got != "Foo = type(value: 0)" {
		t.Fatalf("String() = %q, want source-preserving form", got)
	}
}

func TestTupleTypePreservesNamedTupleLiteralDefault(t *testing.T) {
	var declaration *ast.TypeDeclaration
	RunParseTest(t, "named tuple literal default", "Foo = type(value: (1, 2))", ast.NewTypeDeclaration(nil, nil), false, "TypeDeclaration", TypeDeclaration, func(t *testing.T, _, _ string, got, _ *ast.TypeDeclaration) {
		declaration = got
	})
	if declaration == nil {
		t.Fatal("declaration was not parsed")
	}
	member := declaration.RHS.(*ast.TypeTuple).TupleType.Members[0].(*ast.LabeledTupleTypeMember)
	if member.Type != nil {
		t.Fatalf("tuple literal default must not be parsed as a type: %#v", member.Type)
	}
	tuple, ok := member.Default.(*ast.TupleLiteral)
	if !ok {
		t.Fatalf("default = %T, want *ast.TupleLiteral", member.Default)
	}
	if got := tuple.String(); got != "(1, 2)" {
		t.Fatalf("default = %q, want (1, 2)", got)
	}
}

func TestTupleTypePreservesOrdinalLiteralTypes(t *testing.T) {
	var declaration *ast.TypeDeclaration
	RunParseTest(t, "ordinal literal types", "Foo = type(0, \"x\")", ast.NewTypeDeclaration(nil, nil), false, "TypeDeclaration", TypeDeclaration, func(t *testing.T, _, _ string, got, _ *ast.TypeDeclaration) {
		declaration = got
	})
	if declaration == nil {
		t.Fatal("declaration was not parsed")
	}
	members := declaration.RHS.(*ast.TypeTuple).TupleType.Members
	integer, ok := members[0].(*ast.TupleTypeMember)
	if !ok || integer.Type == nil || integer.Default != nil {
		t.Fatalf("ordinal integer literal member = %#v, want Type", members[0])
	}
	if got := integer.Type.String(); got != "0" {
		t.Fatalf("ordinal integer type = %q, want 0", got)
	}
	string, ok := members[1].(*ast.TupleTypeMember)
	if !ok || string.Type == nil || string.Default != nil {
		t.Fatalf("ordinal string literal member = %#v, want Type", members[1])
	}
	if got := string.Type.String(); got != `"x"` {
		t.Fatalf("ordinal string type = %q, want %q", got, `"x"`)
	}
}

func TestTupleTypePreservesExistingOrdinalAndNamedTypes(t *testing.T) {
	var ordinal *ast.TypeDeclaration
	RunParseTest(t, "existing ordinal tuple types", "Foo = type(Int, String)", ast.NewTypeDeclaration(nil, nil), false, "TypeDeclaration", TypeDeclaration, func(t *testing.T, _, _ string, got, _ *ast.TypeDeclaration) {
		ordinal = got
	})
	if ordinal.RHS.(*ast.TypeTuple).TupleType.Members[0].(*ast.TupleTypeMember).Type == nil {
		t.Fatal("existing ordinal type-member parsing must remain intact")
	}
	var named *ast.TypeDeclaration
	RunParseTest(t, "existing named tuple types", "Bar = type(value: String)", ast.NewTypeDeclaration(nil, nil), false, "TypeDeclaration", TypeDeclaration, func(t *testing.T, _, _ string, got, _ *ast.TypeDeclaration) {
		named = got
	})
	tuple := named.RHS.(*ast.TypeTuple).TupleType
	if tuple.Members[0].(*ast.LabeledTupleTypeMember).Type == nil {
		t.Fatal("existing named type-member parsing must remain intact")
	}
}
