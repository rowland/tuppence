package ir

import "testing"

func TestParsedAliasConstructorRanksOnlyMatchingLabels(t *testing.T) {
	p := compileTypeAliasFixture(t, "Foo = Seed\n")
	for i, spec := range []struct {
		name    string
		storage StorageKind
	}{{"a", StorageI8}, {"b", StorageI16}, {"b", StorageI64}} {
		d := DeclID(200 + i)
		p.Declarations = append(p.Declarations, Declaration{ID: d, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 100, Origin: p.Modules[0].Origin})
		p.Functions = append(p.Functions, Function{ID: FunctionID(200 + i), Declaration: d, Parameters: []FunctionParameter{{Name: spec.name, Storage: spec.storage}}, Result: 100, Storage: spec.storage, Effect: EffectPure, Origin: p.Modules[0].Origin})
	}
	arg := CallArgument{Name: "b", Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}
	call := CallExpr{ID: 1, Scope: 1, Name: "Foo", Arguments: []CallArgument{arg}, Origin: p.Modules[0].Origin}
	ids := p.FindCallCandidates(call)
	if len(ids) != 1 || ids[0] != 201 {
		t.Fatalf("candidates = %v; want [201]", ids)
	}
	if _, ok := p.ResolveCallPlan(call, ids[0]); !ok {
		t.Fatal("selected constructor plan failed")
	}
}

func TestParsedEmptyTupleConstructorOwner(t *testing.T) {
	p := compileTypeAliasFixture(t, "Foo = type()\nAlias = Foo\n")
	for _, name := range []string{"Foo", "Alias"} {
		call := CallExpr{ID: 1, Scope: ScopeID(p.PrimaryModule), Name: name, Origin: p.Modules[0].Origin}
		ids := p.FindCallCandidates(call)
		if len(ids) != 1 {
			t.Fatalf("%s() candidates = %v\n%s", name, ids, p.Dump())
		}
		f, _ := p.Functions.Find(ids[0])
		if !f.GeneratedConstructor {
			t.Fatalf("not generated: %+v", f)
		}
		if _, ok := p.ResolveCallPlan(call, ids[0]); !ok {
			t.Fatalf("%s() plan failed", name)
		}
	}
}
