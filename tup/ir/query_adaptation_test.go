package ir

import (
	"slices"
	"testing"
)

func TestAdaptationVisibilityCycles(t *testing.T) {
	p := literalVisibilityFixture()
	p.Scopes = ScopeTable{{ID: 1, Parent: 2, Kind: ScopeFunction}, {ID: 2, Parent: 1, Kind: ScopeBlock}}
	p.ImportAliases = ImportAliasTable{{Scope: 2, LocalName: "other", Declaration: 2}}
	for _, v := range []IndexedProgram{p, p.Query().program} {
		if v.typeVisible(1, 20) || v.importAliasVisible(1, 2) || len(v.findSelectorTypeBindings(1, "missing")) != 0 {
			t.Fatal("cycle exposed an inaccessible binding")
		}
	}
}

func TestAdaptationRenamedBindings(t *testing.T) {
	p := ordinaryNamedModuleAliasLiteralFixture()
	p.Declarations[1].Name = "Byte"
	p.Scopes[0].Entries[0].Name = "Byte"
	p.Declarations = append(p.Declarations, Declaration{ID: 5, Scope: 2, Kind: DeclFunction, Name: "convert", Exported: true, Origin: testOrigin()})
	p.Functions = append(p.Functions, Function{ID: 5, Declaration: 5, Cast: true, Effect: EffectPure, Parameters: []FunctionParameter{{Type: 10}}, Result: 20, Origin: testOrigin()})
	p.ImportAliases = ImportAliasTable{{Scope: 1, LocalName: "convert", Module: 2, Declaration: 5, Origin: testOrigin()}}
	arg := CallArgument{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}
	q := p.Query().program
	for _, v := range []IndexedProgram{p, q} {
		if id, _, ok := v.literalConstructor(1, 20, arg); !ok || id != 900 {
			t.Fatalf("renamed type constructor %d, ok=%v", id, ok)
		}
		if got := v.FindCastFunctions(1, 10, 20); !slices.Equal(got, []FunctionID{5}) {
			t.Fatalf("imported cast %v", got)
		}
	}
	delete(q.index.aliasEntries, scopedAliasTarget{1, 20})
	delete(q.index.aliasesByDecl, 5)
	if q.typeVisible(1, 20) || q.importAliasVisible(1, 5) {
		t.Fatal("visibility bypassed alias buckets")
	}
}

func TestAdaptationSelectorRows(t *testing.T) {
	p := literalVisibilityFixture()
	// Raw selectors retain duplicate declaration rows, even with inconsistent names.
	p.Types = append(p.Types, Type{ID: 21, Kind: TypeNominal, Declaration: 1, Name: "Other"})
	q := p.Query().program
	for _, v := range []IndexedProgram{p, q} {
		if got := v.appendSelectorTypes(nil, 1); !slices.Equal(got, []TypeID{20, 21}) {
			t.Fatalf("types %v", got)
		}
	}
	delete(q.index.declaredTypes, 1)
	if got := q.appendSelectorTypes(nil, 1); got != nil {
		t.Fatalf("selector bypassed declaration bucket: %v", got)
	}
}

func TestAdaptationDiscoveryBuckets(t *testing.T) {
	p := literalVisibilityFixture()
	p.Scopes = ScopeTable{{ID: 1, Kind: ScopeModule, Module: 1, Initial: true, Entries: []ScopeEntry{{Name: "I8", Declaration: 1}}}}
	arg := CallArgument{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}
	cast := Function{ID: 7, Declaration: 2, Cast: true, Effect: EffectPure, Parameters: []FunctionParameter{{Type: 10}}, Result: 20}
	p.Functions = append(p.Functions, cast)
	cast.ID, cast.Result = 5, 11
	p.Functions = append(p.Functions, cast)
	cast.ID, cast.Result = 3, 20
	p.Functions = append(p.Functions, cast)
	q := p.Query().program
	for _, v := range []IndexedProgram{p, q} {
		if id, s, ok := v.literalConstructor(1, 20, arg); !ok || id != 900 || s != StorageI8 {
			t.Fatalf("constructor %d storage %v ok %v", id, s, ok)
		}
		if got := v.FindCastFunctions(1, 10, 20); !slices.Equal(got, []FunctionID{7, 3}) {
			t.Fatalf("casts %v", got)
		}
	}
	if got := q.index.casts[castPair{10, 20}]; !slices.Equal(got, []int{2, 4}) {
		t.Fatalf("cast rows %v", got)
	}
	delete(q.index.casts, castPair{10, 20})
	if got := q.FindCastFunctions(1, 10, 20); got != nil {
		t.Errorf("casts bypassed pair bucket: %v", got)
	}
	// A missing owned bucket must not trigger a full-table fallback.
	delete(q.index.owned, memberName{1, "new"})
	if _, _, ok := q.literalConstructor(1, 20, arg); ok {
		t.Fatal("constructor discovery bypassed owned bucket")
	}
}
