package ir

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/tok"
)

func TestBooleanLiteralBoundary(t *testing.T) {
	p := literalVisibilityFixture()
	p.Types[0].Name = "Int8"
	p.Declarations[0].Name = "Int8"
	p.Scopes = ScopeTable{{ID: 1, Kind: ScopeModule, Module: 1, Initial: true, Origin: testOrigin(), Entries: []ScopeEntry{{Name: "Int8", Declaration: 1}}}}
	for value, text := range []string{"false", "true"} {
		tokens, err := tok.Tokenize([]byte(text), "flag.tup")
		if err != nil {
			t.Fatal(err)
		}
		literal, _, err := parse.BooleanLiteral(tokens)
		if err != nil {
			t.Fatal(err)
		}
		arg, ok := p.parsedCallArgumentFromExpression(1, testOrigin(), literal, 0)
		if !ok || !arg.Valid() || arg.Literal != LiteralBoolean || arg.BooleanValue != uint8(value) {
			t.Fatal(arg)
		}
		if _, ok := p.defaultLiteralType(1, arg); ok {
			t.Fatal("invented intrinsic Bool")
		}
		if _, _, ok := p.literalConstructor(1, 20, arg); ok {
			t.Fatal("implicit BOOL to I8")
		}
		p.Functions[1].Storage = StorageBOOL
		p.Functions[1].Parameters[0].Storage = StorageBOOL
		if id, s, ok := p.literalConstructor(1, 20, arg); !ok || id != 900 || s != StorageBOOL {
			t.Fatal(id, s, ok)
		}
		plan, ok := p.ResolveCallPlan(CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{arg}, Origin: testOrigin()}, 1)
		if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Source.BooleanValue != uint8(value) || plan.Arguments[0].Constructor != 900 {
			t.Fatal(plan)
		}
		p.Functions[1].Storage = StorageI8
		p.Functions[1].Parameters[0].Storage = StorageI8
	}
	p.Types[0].Name = "Bool"
	p.Declarations[0].Name = "Bool"
	p.Scopes[0].Entries[0].Name = "Bool"
	arg := CallArgument{Literal: LiteralBoolean, LiteralTemplate: true}
	if id, ok := p.defaultLiteralType(1, arg); !ok || id != 20 {
		t.Fatal(id, ok)
	}
	p.Functions[1].Storage = StorageBOOL
	p.Functions[1].Parameters[0].Storage = StorageBOOL
	if ctor, ok := p.defaultLiteralConstructor(CallExpr{Scope: 1}, arg, 20); !ok || ctor != 900 {
		t.Fatal(ctor, ok)
	}
	if _, ok := SelectLiteralStorage(LiteralInteger, []StorageKind{StorageBOOL}); ok {
		t.Fatal("integer matched BOOL")
	}
	if _, ok := p.parsedCallArgumentFromExpression(1, testOrigin(), ast.NewBooleanLiteral("true", false, nil, 0, 4), 0); ok {
		t.Fatal("accepted inconsistent literal")
	}
	for _, bad := range []CallArgument{{Literal: LiteralBoolean, BooleanValue: 2}, {Literal: LiteralInteger, BooleanValue: 1}, {Literal: LiteralBoolean, LiteralNegated: true}, {Literal: LiteralBoolean, LiteralOutOfIntegerRange: true}} {
		if bad.Valid() {
			t.Fatal(bad)
		}
	}
}
