package ir

import (
	"slices"
	"testing"
)

func TestCallPlanMapsReorderedNamesToCanonicalSlots(t *testing.T) {
	program := IndexedProgram{
		Declarations: DeclarationTable{{ID: 1, Scope: 1, Name: "foo", Kind: DeclFunction, Origin: testOrigin()}},
		Functions: FunctionTable{{ID: 1, Declaration: 1, Effect: EffectPure, Origin: testOrigin(),
			Parameters: []FunctionParameter{{Name: "bar", Type: 10}, {Name: "baz", Type: 11}}}},
		Scopes: ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Origin: testOrigin()}},
	}
	for _, test := range []struct {
		name  string
		args  []CallArgument
		slots []int
	}{
		{"positional", []CallArgument{{Type: 10}, {Type: 11}}, []int{0, 1}},
		{"reordered named", []CallArgument{{Name: "baz", Type: 11}, {Name: "bar", Type: 10}}, []int{1, 0}},
	} {
		t.Run(test.name, func(t *testing.T) {
			call := CallExpr{ID: 1, Scope: 1, Name: "foo", Arguments: test.args, Origin: testOrigin()}
			if result := program.FindCallCandidatesWithResolution(call); !slices.Equal(result.Functions, []FunctionID{1}) {
				t.Fatalf("expected the same overload: %+v", result)
			}
			plan, ok := program.ResolveCallPlan(call, 1)
			if !ok || len(plan.Arguments) != len(test.args) {
				t.Fatalf("expected a plan: %+v, ok=%t", plan, ok)
			}
			canonical := make([]TypeID, len(test.args))
			for i, arg := range plan.Arguments {
				if arg.Source != test.args[i] || arg.Parameter != test.slots[i] || arg.Adaptation != AdaptExact {
					t.Fatalf("source argument %d mapped incorrectly: %+v", i, arg)
				}
				canonical[arg.Parameter] = arg.Source.Type
			}
			if !slices.Equal(canonical, []TypeID{10, 11}) {
				t.Fatalf("incorrect canonical argument order: %v", canonical)
			}
		})
	}
}

func TestIndexedProgramResolvesLiteralConstructor(t *testing.T) {
	program := IndexedProgram{
		Types: TypeTable{{ID: TypeID(20), Name: "I8", Kind: TypeNominal, Declaration: DeclID(2), HomeModule: ModuleID(1), Origin: testOrigin()}},
		Constructors: TypeConstructorTable{
			{Type: TypeID(20), Storage: StorageF32, Origin: testOrigin()},
			{Type: TypeID(20), Storage: StorageI32, Origin: testOrigin()},
		},
		Declarations: DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()}, {ID: DeclID(2), Scope: ScopeID(1), Name: "I8", Kind: DeclType, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "I8", Declaration: DeclID(2)}}, Origin: testOrigin()}},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralTemplate: true}}, Origin: testOrigin()}
	if got := program.FindCallCandidates(call); len(got) != 0 {
		t.Fatalf("unexpected legacy constructor candidate: %v", got)
	}
	if plan, ok := program.ResolveCallPlan(call, 1); ok {
		t.Fatalf("legacy constructor unexpectedly adapted literal: %+v", plan)
	}
}

func TestIndexedProgramLiteralVisibilityRejectsScopeLessOtherwiseValidTarget(t *testing.T) {
	program := literalVisibilityFixture()
	call := CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	if _, ok := program.ResolveCallPlan(call, 1); ok {
		t.Fatal("literal storage must reject a scope-less target even when its type and constructor records are otherwise valid")
	}
}

func TestIndexedProgramLiteralVisibilityRejectsTargetWithoutBindingEntry(t *testing.T) {
	program := literalVisibilityFixture()
	program.Scopes = ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Origin: testOrigin()}}
	call := CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	if _, ok := program.ResolveCallPlan(call, 1); ok {
		t.Fatal("literal storage must reject a target with valid declaration scope but no visible binding entry or import alias")
	}
}

func TestIndexedProgramRejectsLiteralWithoutConstructor(t *testing.T) {
	program := IndexedProgram{
		Declarations: DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Effect: EffectPure, Origin: testOrigin()}},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	if _, ok := program.ResolveCallPlan(call, FunctionID(1)); ok {
		t.Fatal("literal call plan must reject a parameter without a storage constructor")
	}
}

func addLiteralNew(p *IndexedProgram, owner DeclID, storage StorageKind) {
	d, ok := p.Declarations.Find(owner)
	if !ok {
		return
	}
	p.Declarations = append(p.Declarations, Declaration{ID: 900, Scope: d.Scope, Name: "new", OwnerType: owner, Kind: DeclFunction, Origin: testOrigin()})
	p.Functions = append(p.Functions, Function{ID: 900, Declaration: 900, Parameters: []FunctionParameter{{Storage: storage}}, Result: 20, Storage: storage, Effect: EffectPure, Origin: testOrigin()})
}

func literalVisibilityFixture() IndexedProgram {
	program := IndexedProgram{
		Declarations: DeclarationTable{
			{ID: 1, Scope: 1, Name: "I8", Kind: DeclType, Origin: testOrigin()},
			{ID: 2, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()},
		},
		Types:        TypeTable{{ID: 20, Name: "I8", Kind: TypeNominal, Declaration: 1, HomeModule: 1, Origin: testOrigin()}},
		Constructors: TypeConstructorTable{{Type: 20, Storage: StorageI8, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 2, Parameters: []FunctionParameter{{Name: "value", Type: 20}}, Effect: EffectPure, Origin: testOrigin()}},
	}
	addLiteralNew(&program, 1, StorageI8)
	return program
}

func TestIndexedProgramLiteralVisibilityRejectsAbsentTargetTypeRecord(t *testing.T) {
	program := literalVisibilityFixture()
	program.Types = nil
	call := CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	if _, ok := program.ResolveCallPlan(call, 1); ok {
		t.Fatal("literal storage must reject a target TypeID absent from the type table")
	}
}

func TestIndexedProgramLiteralVisibilityRejectsInvalidTargetTypeID(t *testing.T) {
	program := literalVisibilityFixture()
	program.Functions[0].Parameters[0].Type = 0
	call := CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	if _, ok := program.ResolveCallPlan(call, 1); ok {
		t.Fatal("literal storage must reject an invalid zero target TypeID")
	}
}

func TestIndexedProgramLiteralVisibilityRejectsForgedTargetInPartialFixture(t *testing.T) {
	program := literalVisibilityFixture()
	program.Types[0].Declaration = 99
	program.Scopes = nil
	call := CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	if _, ok := program.ResolveCallPlan(call, 1); ok {
		t.Fatal("partial fixtures must still reject a target type whose declaration is absent")
	}
}

func TestIndexedProgramLiteralStorageRequiresVisibleDescriptorBinding(t *testing.T) {
	prolog := ScopeID(0x80000001)
	base := IndexedProgram{
		Modules: ModuleTable{
			{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()},
			{ID: 2, Name: "runtime", Files: []FileID{2}, Origin: Origin{Primary: Span{File: 2, End: 1}}},
		},
		Prolog: PrologConfig{Enabled: true, Modules: []ModuleID{2}, Architecture: "amd64"},
		Scopes: ScopeTable{
			{ID: prolog, Module: 1, Kind: ScopeProlog, Origin: testOrigin()},
			{ID: 1, Parent: prolog, Module: 1, Kind: ScopeModule, Initial: true, Origin: testOrigin()},
			{ID: 2, Module: 2, Kind: ScopeModule, Initial: true, Origin: Origin{Primary: Span{File: 2, End: 1}}},
		},
		ImportAliases: ImportAliasTable{{Scope: prolog, LocalName: "I8", Module: 2, Declaration: 3, Source: ImportAliasSourceProlog, Origin: testOrigin()}},
		Declarations: DeclarationTable{
			{ID: 1, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: 3, Scope: 2, Name: "I8", Kind: DeclType, Exported: true, Origin: Origin{Primary: Span{File: 2, End: 1}}},
		},
		Types:        TypeTable{{ID: 20, Name: "I8", Kind: TypeNominal, Declaration: 3, HomeModule: 2, Origin: Origin{Primary: Span{File: 2, End: 1}}}},
		Constructors: TypeConstructorTable{{Type: 20, Storage: StorageI8, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Name: "value", Type: 20}}, Effect: EffectPure, Origin: testOrigin()}},
	}
	addLiteralNew(&base, 3, StorageI8)
	call := CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	if got := base.FindCallCandidates(call); len(got) != 1 || got[0] != 1 {
		t.Fatalf("prolog-visible storage descriptor must keep the ordinary candidate: %v", got)
	}
	if plan, ok := base.ResolveCallPlan(call, 1); !ok || plan.Arguments[0].Storage != StorageI8 || plan.Arguments[0].Constructor != 900 {
		t.Fatalf("prolog-visible storage descriptor must adapt without becoming callable: %+v, ok=%t", plan, ok)
	}

	forged := base
	forged.ImportAliases = nil
	if _, ok := forged.ResolveCallPlan(call, 1); ok {
		t.Fatal("literal storage must not use a hidden descriptor or global storage name")
	}
	forgedAlias := base
	forgedAlias.ImportAliases = slices.Clone(base.ImportAliases)
	forgedAlias.ImportAliases[0].Origin = Origin{Primary: Span{File: 2, End: 1}}
	if _, ok := forgedAlias.ResolveCallPlan(call, 1); ok {
		t.Fatal("literal storage must reject forged prolog alias provenance")
	}

	local := base
	local.ImportAliases = nil
	local.Types = slices.Clone(base.Types)
	local.Types[0].Name = "Canonical"
	local.Types[0].Declaration = 5
	local.Types[0].HomeModule = 1
	local.Scopes = slices.Clone(base.Scopes)
	local.Scopes[1].Entries = []ScopeEntry{{Name: "Canonical", Declaration: 5}}
	local.Scopes = append(local.Scopes, Scope{ID: 3, Parent: 1, Module: 1, Kind: ScopeFunction, Function: 1, Origin: testOrigin(), Entries: []ScopeEntry{{Name: "I8", Declaration: 4}}})
	local.Declarations = append(local.Declarations,
		Declaration{ID: 4, Scope: 3, Name: "I8", Kind: DeclType, Origin: Origin{Primary: Span{File: 1, Start: 0, End: 10}}},
		Declaration{ID: 5, Scope: 1, Name: "Canonical", Kind: DeclType, Origin: testOrigin()},
	)
	local.Aliases = TypeAliasTable{{Declaration: 4, Target: 20, Origin: Origin{Primary: Span{File: 1, Start: 2, End: 10}}}}
	local.TypeReferences = []ResolvedTypeReference{{
		Reference: TypeReference{ID: 1, Scope: 3, Name: "Canonical", Origin: Origin{Primary: Span{File: 1, Start: 2, End: 10}}},
		Type:      20,
	}}
	local.Declarations = slices.Clone(local.Declarations)
	for i := range local.Declarations {
		if local.Declarations[i].ID == 900 {
			local.Declarations[i].OwnerType = 5
			local.Declarations[i].Scope = 1
		}
	}
	call.Scope = 3
	if plan, ok := local.ResolveCallPlan(call, 1); !ok || plan.Arguments[0].Storage != StorageI8 || plan.Arguments[0].Constructor != 900 {
		t.Fatalf("local descriptor alias must adapt without becoming callable: %+v, ok=%t", plan, ok)
	}
}

func TestIndexedProgramLiteralVisibilityRejectsForgedLocalAlias(t *testing.T) {
	program := IndexedProgram{
		Scopes: ScopeTable{
			{ID: 1, Module: 1, Kind: ScopeModule, Origin: testOrigin(), Entries: []ScopeEntry{{Name: "I8", Declaration: 4}}},
			{ID: 2, Parent: 1, Module: 1, Kind: ScopeFunction, Function: 1, Origin: testOrigin(), Entries: []ScopeEntry{{Name: "I8", Declaration: 3}}},
		},
		Declarations: DeclarationTable{
			{ID: 1, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: 3, Scope: 2, Name: "I8", Kind: DeclType, Origin: testOrigin()},
			{ID: 4, Scope: 1, Name: "I8", Kind: DeclType, Origin: testOrigin()},
		},
		Types:        TypeTable{{ID: 20, Name: "I8", Kind: TypeNominal, Declaration: 4, HomeModule: 1, Origin: testOrigin()}},
		Aliases:      TypeAliasTable{{Declaration: 3, Target: 20, Origin: testOrigin()}},
		Constructors: TypeConstructorTable{{Type: 20, Storage: StorageI8, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Name: "value", Type: 20}}, Effect: EffectPure, Origin: testOrigin()}},
	}
	addLiteralNew(&program, 4, StorageI8)
	call := CallExpr{ID: 1, Scope: 2, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	if _, ok := program.ResolveCallPlan(call, 1); ok {
		t.Fatal("forged local type alias must not make a literal storage descriptor visible")
	}
}

func TestIndexedProgramLiteralVisibilityRejectsForgedLocalAliasForAmbiguousDefault(t *testing.T) {
	program := IndexedProgram{
		Scopes: ScopeTable{
			{ID: 1, Module: 1, Kind: ScopeModule, Origin: testOrigin(), Entries: []ScopeEntry{{Name: "I8", Declaration: 4}}},
			{ID: 2, Parent: 1, Module: 1, Kind: ScopeFunction, Function: 1, Origin: testOrigin(), Entries: []ScopeEntry{{Name: "I8", Declaration: 3}}},
		},
		Declarations: DeclarationTable{
			{ID: 1, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: 3, Scope: 2, Name: "I8", Kind: DeclType, Origin: testOrigin()},
			{ID: 4, Scope: 1, Name: "I8", Kind: DeclType, Origin: testOrigin()},
		},
		Types:           TypeTable{{ID: 20, Name: "I8", Kind: TypeNominal, Declaration: 4, HomeModule: 1, Origin: testOrigin()}},
		Aliases:         TypeAliasTable{{Declaration: 3, Target: 20, Origin: testOrigin()}},
		LiteralDefaults: LiteralDefaults{Int: 20},
		Functions:       FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Name: "value", Type: 20}}, Effect: EffectPure, Origin: testOrigin()}},
	}
	call := CallExpr{ID: 1, Scope: 2, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralAmbiguous: true}}, Origin: testOrigin()}
	if plan, ok := program.ResolveCallPlan(call, 1); ok {
		t.Fatalf("forged local type alias must not default an ambiguous literal: %+v", plan)
	}
}

func TestIndexedProgramLiteralVisibilityRejectsForgedModuleAlias(t *testing.T) {
	program := IndexedProgram{
		Scopes: ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Origin: Origin{Primary: Span{File: 1, Start: 0, End: 20}}, Entries: []ScopeEntry{{Name: "I8", Declaration: 3}}}},
		Declarations: DeclarationTable{
			{ID: 1, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: 3, Scope: 1, Name: "I8", Kind: DeclType, Origin: Origin{Primary: Span{File: 1, Start: 2, End: 10}}},
			{ID: 4, Scope: 1, Name: "I8", Kind: DeclType, Origin: Origin{Primary: Span{File: 1, Start: 0, End: 1}}},
		},
		Types:        TypeTable{{ID: 20, Name: "I8", Kind: TypeNominal, Declaration: 4, HomeModule: 1, Origin: testOrigin()}},
		Aliases:      TypeAliasTable{{Declaration: 3, Target: 20}},
		Constructors: TypeConstructorTable{{Type: 20, Storage: StorageI8, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Name: "value", Type: 20}}, Effect: EffectPure, Origin: testOrigin()}},
	}
	addLiteralNew(&program, 4, StorageI8)
	call := CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	if _, ok := program.ResolveCallPlan(call, 1); ok {
		t.Fatal("forged module type alias must not make a literal storage descriptor visible")
	}
}

func TestIndexedProgramLiteralVisibilityRejectsForgedAliasesOutsideValidatedScopes(t *testing.T) {
	for _, kind := range []ScopeKind{ScopeBlock, ScopeLoop, ScopeProlog} {
		t.Run(kind.String(), func(t *testing.T) {
			const (
				moduleScope   = ScopeID(1)
				functionScope = ScopeID(2)
				useScope      = ScopeID(3)
			)
			program := IndexedProgram{
				Scopes: ScopeTable{
					{ID: moduleScope, Module: 1, Kind: ScopeModule, Initial: true, Origin: testOrigin()},
					{ID: functionScope, Parent: moduleScope, Module: 1, Kind: ScopeFunction, Function: 1, Origin: testOrigin()},
					{ID: useScope, Parent: functionScope, Module: 1, Kind: kind, Origin: testOrigin(), Entries: []ScopeEntry{{Name: "I8", Declaration: 3}}},
				},
				Declarations: DeclarationTable{
					{ID: 1, Scope: moduleScope, Name: "take", Kind: DeclFunction, Origin: testOrigin()},
					{ID: 2, Scope: functionScope, Name: "I8", Kind: DeclType, Origin: testOrigin()},
					{ID: 3, Scope: functionScope, Name: "I8", Kind: DeclType, Origin: testOrigin()},
				},
				Types:   TypeTable{{ID: 20, Name: "I8", Kind: TypeNominal, Declaration: 2, HomeModule: 1, Origin: testOrigin()}},
				Aliases: TypeAliasTable{{Declaration: 3, Target: 20, Origin: Origin{Primary: Span{File: 1, Start: 2, End: 10}}}},
				TypeReferences: []ResolvedTypeReference{{
					Reference: TypeReference{ID: 1, Scope: functionScope, Name: "I8", Origin: Origin{Primary: Span{File: 1, Start: 2, End: 10}}},
					Type:      20,
				}},
				Constructors: TypeConstructorTable{{Type: 20, Storage: StorageI8, Origin: testOrigin()}},
				Functions:    FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Name: "value", Type: 20}}, Effect: EffectPure, Origin: testOrigin()}},
			}
			addLiteralNew(&program, 2, StorageI8)
			if kind == ScopeProlog {
				program.Scopes[1] = Scope{}
				program.Scopes[2] = Scope{ID: useScope, Module: 1, Kind: ScopeProlog, Origin: testOrigin(), Entries: []ScopeEntry{{Name: "I8", Declaration: 3}}}
				program.Declarations[1].Scope = useScope
				program.TypeReferences[0].Reference.Scope = useScope
			}
			call := CallExpr{ID: 1, Scope: useScope, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
			if _, ok := program.ResolveCallPlan(call, 1); ok {
				t.Fatalf("forged %s-scope type alias must not expose literal storage", kind)
			}
		})
	}
}

func TestIndexedProgramLiteralVisibilityAcceptsLegitimateBlockAndLoopBindings(t *testing.T) {
	for _, kind := range []ScopeKind{ScopeBlock, ScopeLoop} {
		t.Run(kind.String(), func(t *testing.T) {
			program := literalVisibilityFixture()
			program.Scopes = ScopeTable{
				{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Origin: testOrigin()},
				{ID: 2, Parent: 1, Module: 1, Kind: ScopeFunction, Function: 1, Origin: testOrigin()},
				{ID: 3, Parent: 2, Module: 1, Kind: kind, Origin: testOrigin()},
			}
			program.Declarations[0].Scope = 1
			program.Scopes[0].Entries = []ScopeEntry{{Name: "I8", Declaration: 1}}
			program.Functions[0].Declaration = 2
			program.Declarations = append(program.Declarations, Declaration{ID: 2, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()})
			call := CallExpr{ID: 1, Scope: 3, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
			if plan, ok := program.ResolveCallPlan(call, 1); !ok || plan.Arguments[0].Storage != StorageI8 {
				t.Fatalf("legitimate %s-scope lookup must retain literal storage: %+v, ok=%t", kind, plan, ok)
			}
		})
	}
}

func (k ScopeKind) String() string {
	switch k {
	case ScopeModule:
		return "module"
	case ScopeFunction:
		return "function"
	case ScopeBlock:
		return "block"
	case ScopeLoop:
		return "loop"
	case ScopeProlog:
		return "prolog"
	default:
		return "unknown"
	}
}

func TestIndexedProgramLiteralVisibilityAcceptsLegitimateModuleAlias(t *testing.T) {
	program := IndexedProgram{
		Scopes: ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Origin: Origin{Primary: Span{File: 1, Start: 0, End: 20}}, Entries: []ScopeEntry{{Name: "I8", Declaration: 3}, {Name: "Word", Declaration: 4}}}},
		Declarations: DeclarationTable{
			{ID: 1, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: 3, Scope: 1, Name: "I8", Kind: DeclType, Origin: Origin{Primary: Span{File: 1, Start: 2, End: 10}}},
			{ID: 4, Scope: 1, Name: "Word", Kind: DeclType, Origin: Origin{Primary: Span{File: 1, Start: 0, End: 1}}},
		},
		Types:   TypeTable{{ID: 20, Name: "Word", Kind: TypeNominal, Declaration: 4, HomeModule: 1, Origin: testOrigin()}},
		Aliases: TypeAliasTable{{Declaration: 3, Target: 20, Origin: Origin{Primary: Span{File: 1, Start: 3, End: 9}}}},
		TypeReferences: []ResolvedTypeReference{{
			Reference: TypeReference{ID: 3, Scope: 1, Name: "Word", Origin: Origin{Primary: Span{File: 1, Start: 3, End: 9}}},
			Type:      20,
		}},
		Constructors: TypeConstructorTable{{Type: 20, Storage: StorageI8, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Name: "value", Type: 20}}, Effect: EffectPure, Origin: testOrigin()}},
	}
	addLiteralNew(&program, 4, StorageI8)
	call := CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	if plan, ok := program.ResolveCallPlan(call, 1); !ok || plan.Arguments[0].Storage != StorageI8 {
		t.Fatalf("legitimate module type alias must expose its literal storage descriptor: %+v, ok=%t", plan, ok)
	}
}

func ordinaryNamedModuleAliasLiteralFixture() IndexedProgram {
	program := IndexedProgram{
		Modules: ModuleTable{
			{ID: 1, Name: "main", Files: []FileID{1}, Imports: []ImportBinding{{LocalName: "lib", Path: "lib", Target: 2, Origin: testOrigin()}}, Origin: testOrigin()},
			{ID: 2, Name: "lib", Files: []FileID{2}, Origin: testOrigin()},
		},
		Scopes: ScopeTable{
			{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Origin: Origin{Primary: Span{File: 1, Start: 0, End: 20}}, Entries: []ScopeEntry{{Name: "I8", Declaration: 3}}},
			{ID: 2, Module: 2, Kind: ScopeModule, Initial: true, Origin: Origin{Primary: Span{File: 2, Start: 0, End: 1}}},
		},
		Declarations: DeclarationTable{
			{ID: 1, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: 3, Scope: 1, Name: "I8", Kind: DeclType, Origin: Origin{Primary: Span{File: 1, Start: 0, End: 9}}},
			{ID: 4, Scope: 2, Name: "I8", Kind: DeclType, Exported: true, Origin: Origin{Primary: Span{File: 2, Start: 0, End: 1}}},
		},
		Types:   TypeTable{{ID: 20, Name: "I8", Kind: TypeNominal, Declaration: 4, HomeModule: 2, Origin: testOrigin()}},
		Aliases: TypeAliasTable{{Declaration: 3, Target: 20, Origin: Origin{Primary: Span{File: 1, Start: 3, End: 9}}, NamedImportRHS: 3}},
		TypeReferences: []ResolvedTypeReference{{
			Reference: TypeReference{ID: 3, Scope: 1, Name: "I8", Origin: Origin{Primary: Span{File: 1, Start: 3, End: 9}}},
			Qualifier: "lib",
			Type:      20,
		}},
		Constructors: TypeConstructorTable{{Type: 20, Storage: StorageI8, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Name: "value", Type: 20}}, Effect: EffectPure, Origin: testOrigin()}},
	}
	addLiteralNew(&program, 4, StorageI8)
	return program
}

func TestIndexedProgramLiteralVisibilityAcceptsOrdinaryNamedModuleAlias(t *testing.T) {
	program := ordinaryNamedModuleAliasLiteralFixture()
	call := CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	if plan, ok := program.ResolveCallPlan(call, 1); !ok || plan.Arguments[0].Storage != StorageI8 {
		t.Fatalf("legitimate named module type alias must expose its literal storage descriptor: %+v, ok=%t", plan, ok)
	}
}

func TestIndexedProgramLiteralVisibilityRejectsForgedNamedModuleAliasRHS(t *testing.T) {
	program := ordinaryNamedModuleAliasLiteralFixture()
	program.Types[0].HomeModule = 1
	program.TypeReferences = slices.Clone(program.TypeReferences)
	program.TypeReferences[0].Qualifier = "forged"
	declaration, _ := program.Declarations.Find(3)
	scope, _ := program.Scopes.Find(1)
	target, _ := program.Types.Find(20)
	if program.validModuleLiteralAlias(program.Aliases[0], declaration, scope, target) {
		t.Fatal("forged named module RHS qualifier must not expose literal storage")
	}
}

func TestIndexedProgramLiteralVisibilityRejectsForgedTargetTypeRecord(t *testing.T) {
	program := IndexedProgram{
		Scopes: ScopeTable{
			{ID: 1, Module: 1, Kind: ScopeModule, Origin: testOrigin()},
			{ID: 2, Parent: 1, Module: 1, Kind: ScopeFunction, Function: 1, Origin: testOrigin(), Entries: []ScopeEntry{{Name: "I8", Declaration: 3}}},
		},
		Declarations: DeclarationTable{
			{ID: 1, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: 3, Scope: 2, Name: "I8", Kind: DeclType, Origin: testOrigin()},
		},
		// The forged type record points at a declaration that is not present,
		// while its matching constructor still makes the storage path usable.
		Types:   TypeTable{{ID: 20, Name: "I8", Kind: TypeNominal, Declaration: 99, HomeModule: 1, Origin: testOrigin()}},
		Aliases: TypeAliasTable{{Declaration: 3, Target: 20, Origin: Origin{Primary: Span{File: 1, Start: 2, End: 10}}}},
		TypeReferences: []ResolvedTypeReference{{
			Reference: TypeReference{ID: 1, Scope: 2, Name: "I8", Origin: Origin{Primary: Span{File: 1, Start: 2, End: 10}}},
			Type:      20,
		}},
		Constructors: TypeConstructorTable{{Type: 20, Storage: StorageI8, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Name: "value", Type: 20}}, Effect: EffectPure, Origin: testOrigin()}},
	}
	call := CallExpr{ID: 1, Scope: 2, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	if _, ok := program.ResolveCallPlan(call, 1); ok {
		t.Fatal("a forged target type record must not make a local alias literal storage visible")
	}
}

func TestIndexedProgramLiteralVisibilityIgnoresStaleAliasOutsideActiveScope(t *testing.T) {
	prolog := ScopeID(0x80000001)
	program := IndexedProgram{
		Modules: ModuleTable{
			{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()},
			{ID: 2, Name: "runtime", Files: []FileID{2}, Origin: Origin{Primary: Span{File: 2, End: 1}}},
		},
		Prolog: PrologConfig{Enabled: true, Modules: []ModuleID{2}, Architecture: "amd64"},
		Scopes: ScopeTable{
			{ID: prolog, Module: 1, Kind: ScopeProlog, Origin: testOrigin()},
			{ID: 1, Parent: prolog, Module: 1, Kind: ScopeModule, Initial: true, Origin: testOrigin()},
			{ID: 2, Module: 2, Kind: ScopeModule, Initial: true, Origin: Origin{Primary: Span{File: 2, End: 1}}},
		},
		ImportAliases: ImportAliasTable{
			{Scope: prolog, LocalName: "I8", Module: 2, Declaration: 3, Source: ImportAliasSourceProlog, Origin: testOrigin()},
			// This stale row names the same declaration and spelling, but is
			// unrelated to the active prolog binding.
			{Scope: 2, LocalName: "I8", Module: 2, Declaration: 3, Source: ImportAliasSourceUser, Origin: testOrigin()},
		},
		Declarations: DeclarationTable{
			{ID: 1, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: 3, Scope: 2, Name: "I8", Kind: DeclType, Exported: true, Origin: Origin{Primary: Span{File: 2, End: 1}}},
		},
		Types:        TypeTable{{ID: 20, Name: "I8", Kind: TypeNominal, Declaration: 3, HomeModule: 2, Origin: Origin{Primary: Span{File: 2, End: 1}}}},
		Constructors: TypeConstructorTable{{Type: 20, Storage: StorageI8, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Name: "value", Type: 20}}, Effect: EffectPure, Origin: testOrigin()}},
	}
	addLiteralNew(&program, 3, StorageI8)
	call := CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	if plan, ok := program.ResolveCallPlan(call, 1); !ok || plan.Arguments[0].Storage != StorageI8 {
		t.Fatalf("active prolog binding must ignore stale alias in unrelated scope: %+v, ok=%t", plan, ok)
	}

	withoutActive := program
	withoutActive.ImportAliases = ImportAliasTable{program.ImportAliases[1]}
	if _, ok := withoutActive.ResolveCallPlan(call, 1); ok {
		t.Fatal("stale alias outside the active scope must not make the literal type visible")
	}

	wrongScope := program
	wrongScope.ImportAliases = ImportAliasTable{
		{Scope: 2, LocalName: "I8", Module: 2, Declaration: 3, Source: ImportAliasSourceProlog, Origin: testOrigin()},
	}
	if _, ok := wrongScope.ResolveCallPlan(call, 1); ok {
		t.Fatal("a valid-looking alias in the wrong scope must not make the literal type visible")
	}

	shadowed := program
	shadowed.Modules = slices.Clone(program.Modules)
	shadowed.Modules[0].Imports = []ImportBinding{{LocalName: "runtime", Path: "runtime", Target: 2, Origin: testOrigin()}}
	shadowed.Scopes = append(shadowed.Scopes, Scope{ID: 3, Parent: 1, Module: 1, Kind: ScopeFunction, Function: 1, Origin: testOrigin()})
	shadowed.Declarations = append(shadowed.Declarations, Declaration{ID: 4, Scope: 2, Name: "Other", Kind: DeclType, Exported: true, Origin: Origin{Primary: Span{File: 2, End: 1}}})
	shadowed.ImportAliases = append(shadowed.ImportAliases, ImportAlias{Scope: 3, LocalName: "I8", Module: 2, Declaration: 4, Source: ImportAliasSourceUser, Origin: testOrigin()})
	call.Scope = 3
	if _, ok := shadowed.ResolveCallPlan(call, 1); ok {
		t.Fatal("a nearer valid alias for another declaration must shadow the outer valid descriptor alias")
	}
}

func TestIndexedProgramDefaultLiteralRequiresVisibleDescriptorBinding(t *testing.T) {
	prolog := ScopeID(0x80000001)
	program := IndexedProgram{
		Modules:       ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}, {ID: 2, Name: "runtime", Files: []FileID{2}, Origin: Origin{Primary: Span{File: 2, End: 1}}}},
		Prolog:        PrologConfig{Enabled: true, Modules: []ModuleID{2}, Architecture: "amd64"},
		Scopes:        ScopeTable{{ID: prolog, Module: 1, Kind: ScopeProlog, Origin: testOrigin()}, {ID: 1, Parent: prolog, Module: 1, Kind: ScopeModule, Initial: true, Origin: testOrigin()}, {ID: 2, Module: 2, Kind: ScopeModule, Initial: true, Origin: Origin{Primary: Span{File: 2, End: 1}}}},
		ImportAliases: ImportAliasTable{{Scope: prolog, LocalName: "I8", Module: 2, Declaration: 3, Source: ImportAliasSourceProlog, Origin: testOrigin()}},
		Declarations: DeclarationTable{
			{ID: 1, Scope: 1, Name: "pick", Kind: DeclFunction, Origin: testOrigin()},
			{ID: 2, Scope: 2, Name: "new", OwnerType: 3, Kind: DeclFunction, Origin: Origin{Primary: Span{File: 2, End: 1}}},
			{ID: 3, Scope: 2, Name: "I8", Kind: DeclType, Exported: true, Origin: Origin{Primary: Span{File: 2, End: 1}}},
		},
		Types:           TypeTable{{ID: 20, Name: "I8", Kind: TypeNominal, Declaration: 3, HomeModule: 2, Origin: Origin{Primary: Span{File: 2, End: 1}}}},
		LiteralDefaults: LiteralDefaults{Int: 20, IntConstructor: 2},
		Functions: FunctionTable{
			{ID: 1, Declaration: 1, Generic: true, GenericParameters: []string{"t"}, Parameters: []FunctionParameter{{Name: "value", Type: 21}}, Result: 21, Effect: EffectPure, Origin: testOrigin()},
			{ID: 2, Declaration: 2, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 20, Storage: StorageI8, Effect: EffectPure, Origin: Origin{Primary: Span{File: 2, End: 1}}},
		},
	}
	program.ImportAliases = append(program.ImportAliases, ImportAlias{Scope: prolog, LocalName: "Int", Module: 2, Declaration: 3, Source: ImportAliasSourceProlog, Origin: testOrigin()})
	program.Types = append(program.Types, Type{ID: 21, Name: "t", Kind: TypeGenericParameter, Declaration: 1, Origin: testOrigin()})
	call := CallExpr{ID: 1, Scope: 1, Name: "pick", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralAmbiguous: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	plan, ok := program.ResolveCallPlan(call, 1)
	if !ok || plan.Arguments[0].Constructor != 2 || plan.Arguments[0].ResolvedType != 20 {
		t.Fatalf("defaulting must use the visible ordinary constructor after descriptor lookup: %+v, ok=%t", plan, ok)
	}
	program.ImportAliases = nil
	if _, ok := program.ResolveCallPlan(call, 1); ok {
		t.Fatal("defaulting must reject a hidden storage descriptor")
	}
}

func TestIndexedProgramDefaultsAmbiguousLiteralBeforeCast(t *testing.T) {
	program := IndexedProgram{
		Types:           TypeTable{{ID: TypeID(10), Name: "Int", Kind: TypeNominal, Declaration: DeclID(3), HomeModule: ModuleID(1), Origin: testOrigin()}},
		LiteralDefaults: LiteralDefaults{Int: TypeID(10)},
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(2), Scope: ScopeID(1), Name: "cast", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(3), Scope: ScopeID(1), Name: "Int", Kind: DeclType, Origin: testOrigin()},
			{ID: 4, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 3, Origin: testOrigin()},
		},
		Scopes: ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Int", Declaration: DeclID(3)}}, Origin: testOrigin()}},
		Functions: FunctionTable{
			{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(11)}}, Effect: EffectPure, Origin: testOrigin()},
			{ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}}, Result: TypeID(11), Effect: EffectPure, Cast: true, Origin: testOrigin()},
			{ID: 3, Declaration: 4, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 10, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()},
		},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralAmbiguous: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	plan, ok := program.ResolveCallPlan(call, FunctionID(1))
	if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Adaptation != AdaptCast || plan.Arguments[0].ResolvedType != TypeID(10) || plan.Arguments[0].Cast != FunctionID(2) {
		t.Fatal("ambiguous literal must default to Int before cast insertion")
	}
}

func TestNumericDefaultRejectsAbsentNameEvenWhenConfigured(t *testing.T) {
	program := IndexedProgram{LiteralDefaults: LiteralDefaults{Int: 20}, Scopes: ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Origin: testOrigin()}}}
	if id, ok := program.defaultLiteralType(1, CallArgument{Literal: LiteralInteger}); ok {
		t.Fatalf("absent Int resolved configured type %d", id)
	}
}

func TestNumericDefaultUsesRenamedPrologAlias(t *testing.T) {
	program := IndexedProgram{
		Modules:       ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}, {ID: 2, Name: "runtime", Files: []FileID{2}, Origin: Origin{Primary: Span{File: 2, End: 1}}}},
		Prolog:        PrologConfig{Enabled: true, Modules: []ModuleID{2}, Architecture: "amd64"},
		Scopes:        ScopeTable{{ID: 3, Module: 1, Kind: ScopeProlog, Origin: testOrigin()}, {ID: 1, Parent: 3, Module: 1, Kind: ScopeModule, Initial: true, Origin: testOrigin()}, {ID: 2, Module: 2, Kind: ScopeModule, Initial: true, Origin: Origin{Primary: Span{File: 2, End: 1}}}},
		Declarations:  DeclarationTable{{ID: 3, Scope: 2, Name: "Word", Kind: DeclType, Exported: true, Origin: Origin{Primary: Span{File: 2, End: 1}}}},
		Types:         TypeTable{{ID: 20, Name: "Word", Kind: TypeNominal, Declaration: 3, HomeModule: 2, Origin: Origin{Primary: Span{File: 2, End: 1}}}},
		ImportAliases: ImportAliasTable{{Scope: 3, LocalName: "Int", Module: 2, Declaration: 3, Source: ImportAliasSourceProlog, Origin: testOrigin()}},
	}
	if id, ok := program.defaultLiteralType(1, CallArgument{Literal: LiteralInteger}); !ok || id != 20 {
		t.Fatalf("renamed prolog alias: id=%d ok=%t", id, ok)
	}
	program.Declarations[0].Kind = DeclFunction
	if id, ok := program.defaultLiteralType(1, CallArgument{Literal: LiteralInteger}); ok {
		t.Fatalf("forged wrong-kind target resolved %d", id)
	}
}

func TestOrdinaryAndNumericTypeLookupRejectFunctionShadowOfProlog(t *testing.T) {
	program := IndexedProgram{
		Modules:       ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}, {ID: 2, Name: "runtime", Files: []FileID{2}, Origin: Origin{Primary: Span{File: 2, End: 1}}}},
		Prolog:        PrologConfig{Enabled: true, Modules: []ModuleID{2}, Architecture: "amd64"},
		Scopes:        ScopeTable{{ID: 3, Module: 1, Kind: ScopeProlog, Origin: testOrigin()}, {ID: 1, Parent: 3, Module: 1, Kind: ScopeModule, Initial: true, Origin: testOrigin()}, {ID: 2, Module: 2, Kind: ScopeModule, Initial: true, Origin: Origin{Primary: Span{File: 2, End: 1}}}, {ID: 4, Parent: 1, Module: 1, Kind: ScopeFunction, Entries: []ScopeEntry{{Name: "Int", Declaration: 4}}, Origin: testOrigin()}},
		Declarations:  DeclarationTable{{ID: 3, Scope: 2, Name: "Int", Kind: DeclType, Exported: true, Origin: Origin{Primary: Span{File: 2, End: 1}}}, {ID: 4, Scope: 4, Name: "Int", Kind: DeclFunction, Origin: testOrigin()}},
		Types:         TypeTable{{ID: 20, Name: "Int", Kind: TypeNominal, Declaration: 3, HomeModule: 2, Origin: Origin{Primary: Span{File: 2, End: 1}}}},
		ImportAliases: ImportAliasTable{{Scope: 3, LocalName: "Int", Module: 2, Declaration: 3, Source: ImportAliasSourceProlog, Origin: testOrigin()}},
	}
	if id, ok := program.ResolveTypeName(4, "Int"); ok {
		t.Errorf("ordinary lookup bypassed function shadow: %d", id)
	}
	if id, ok := program.defaultLiteralType(4, CallArgument{Literal: LiteralInteger}); ok {
		t.Errorf("numeric default bypassed function shadow: %d", id)
	}
	if _, ok, diagnostic := program.ResolveTypeNameWithDiagnostic(4, "Int", testOrigin()); ok || diagnostic.Code != "TYPE_NOT_FOUND" {
		t.Errorf("diagnostic lookup bypassed function shadow: %+v", diagnostic)
	}
}

func TestNumericDefaultRejectsWrongKindShadow(t *testing.T) {
	program := IndexedProgram{
		Types:        TypeTable{{ID: 12, Name: "Float", Kind: TypeNominal, Declaration: 2, HomeModule: 1, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: 2, Scope: 1, Name: "Float", Kind: DeclType, Origin: testOrigin()}, {ID: 3, Scope: 2, Name: "Float", Kind: DeclFunction, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Float", Declaration: 2}}, Origin: testOrigin()}, {ID: 2, Parent: 1, Module: 1, Kind: ScopeBlock, Entries: []ScopeEntry{{Name: "Float", Declaration: 3}}, Origin: testOrigin()}},
	}
	if id, ok := program.defaultLiteralType(2, CallArgument{Literal: LiteralFloat}); ok {
		t.Fatalf("wrong-kind shadow resolved outer type %d", id)
	}
}

func TestNumericDefaultUsesLexicalNameWithoutConfiguredTypeID(t *testing.T) {
	program := IndexedProgram{
		Types:        TypeTable{{ID: 12, Name: "Float", Kind: TypeNominal, Declaration: 2, HomeModule: 1, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: 1, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()}, {ID: 2, Scope: 1, Name: "Float", Kind: DeclType, Origin: testOrigin()}, {ID: 3, Scope: 1, Name: "new", OwnerType: 2, Kind: DeclFunction, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Float", Declaration: 2}}, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Type: 12}}, Effect: EffectPure, Origin: testOrigin()}, {ID: 2, Declaration: 3, Parameters: []FunctionParameter{{Storage: StorageF32}}, Result: 12, Storage: StorageF32, Effect: EffectPure, Origin: testOrigin()}},
	}
	call := CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralAmbiguous: true, LiteralOutOfIntegerRange: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1, 0, 0, 0, 0, 0, 0, 0, 0})}}, Origin: testOrigin()}
	plan, ok := program.ResolveCallPlan(call, 1)
	if !ok || plan.Arguments[0].ResolvedType != 12 {
		t.Fatalf("lexical Float default: plan=%+v ok=%t", plan, ok)
	}
}

func TestIndexedProgramDefaultsOutOfRangeLiteralToFloat(t *testing.T) {
	program := IndexedProgram{
		Types:           TypeTable{{ID: TypeID(12), Name: "Float", Kind: TypeNominal, Declaration: DeclID(2), HomeModule: ModuleID(1), Origin: testOrigin()}},
		LiteralDefaults: LiteralDefaults{Float: TypeID(12)},
		Declarations:    DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()}, {ID: DeclID(2), Scope: ScopeID(1), Name: "Float", Kind: DeclType, Origin: testOrigin()}, {ID: 3, Scope: 1, Name: "new", OwnerType: 2, Kind: DeclFunction, Origin: testOrigin()}},
		Scopes:          ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Float", Declaration: DeclID(2)}}, Origin: testOrigin()}},
		Functions:       FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(12)}}, Effect: EffectPure, Origin: testOrigin()}, {ID: 2, Declaration: 3, Parameters: []FunctionParameter{{Storage: StorageF32}}, Result: 12, Storage: StorageF32, Effect: EffectPure, Origin: testOrigin()}},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralAmbiguous: true, LiteralOutOfIntegerRange: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1, 0, 0, 0, 0, 0, 0, 0, 0})}}, Origin: testOrigin()}
	plan, ok := program.ResolveCallPlan(call, FunctionID(1))
	if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Adaptation != AdaptLiteral || plan.Arguments[0].ResolvedType != TypeID(12) {
		t.Fatal("out-of-range ambiguous integer must default to Float")
	}
}

func TestIndexedProgramFiltersLiteralConstructorByApplicability(t *testing.T) {
	program := IndexedProgram{
		Types:        TypeTable{{ID: TypeID(20), Name: "I8", Kind: TypeNominal, Declaration: DeclID(2), HomeModule: ModuleID(1), Origin: testOrigin()}},
		Constructors: TypeConstructorTable{{Type: TypeID(20), Storage: StorageI8, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()}, {ID: DeclID(2), Scope: ScopeID(1), Name: "I8", Kind: DeclType, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "I8", Declaration: DeclID(2)}}, Origin: testOrigin()}},
	}
	addLiteralNew(&program, 2, StorageI8)
	for _, tc := range []struct {
		name        string
		magnitude   []byte
		negated     bool
		want        bool
		wantStorage StorageKind
	}{
		{name: "positive 127", magnitude: []byte{127}, want: true, wantStorage: StorageI8},
		{name: "positive 128", magnitude: []byte{128}, want: false},
		{name: "negated 128", magnitude: []byte{128}, negated: true, want: true, wantStorage: StorageI8},
		{name: "negated 129", magnitude: []byte{129}, negated: true, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralTemplate: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude(tc.magnitude), LiteralNegated: tc.negated}}, Origin: testOrigin()}
			if got := program.FindCallCandidates(call); (len(got) == 1) != tc.want {
				t.Fatalf("FindCallCandidates=%v, want match=%t", got, tc.want)
			}
			plan, ok := program.ResolveCallPlan(call, FunctionID(1))
			if ok != tc.want {
				t.Fatalf("ResolveCallPlan ok=%t, want %t; plan=%+v", ok, tc.want, plan)
			}
			if tc.want && plan.Arguments[0].Storage != tc.wantStorage {
				t.Fatalf("storage=%v, want %v", plan.Arguments[0].Storage, tc.wantStorage)
			}
		})
	}
}

func TestLegacySemanticConstructorRejectsCategoryOnlyInteger(t *testing.T) {
	program := IndexedProgram{
		Types:        TypeTable{{ID: 20, Name: "Int8", Kind: TypeNominal, Declaration: 20, HomeModule: 1, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: 1, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()}, {ID: 2, Scope: 1, Name: "Int8", Kind: DeclFunction, Origin: testOrigin()}, {ID: 20, Scope: 1, Name: "Int8", Kind: DeclType, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Type: 20}}, Effect: EffectPure, Origin: testOrigin()}, {ID: 2, Declaration: 2, Parameters: []FunctionParameter{{Type: 20}}, Result: 20, Effect: EffectPure, Storage: StorageI8, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Int8", Declaration: 20}}, Origin: testOrigin()}},
	}
	call := CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger}}, Origin: testOrigin()}
	if got := program.FindCallCandidates(call); len(got) != 0 {
		t.Fatalf("unexpected legacy constructor candidate: %v", got)
	}
	if plan, ok := program.ResolveCallPlan(call, 1); ok {
		t.Fatalf("legacy constructor unexpectedly adapted literal: %+v", plan)
	}
}

func TestIndexedProgramPlansConcreteLiteralConstructorFromFunctionStorage(t *testing.T) {
	program := IndexedProgram{
		Types: TypeTable{{ID: TypeID(20), Name: "Int8", Kind: TypeNominal, Declaration: DeclID(20), HomeModule: ModuleID(1), Origin: testOrigin()}},
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(2), Scope: ScopeID(1), Name: "new", OwnerType: 20, Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(20), Scope: ScopeID(1), Name: "Int8", Kind: DeclType, Origin: testOrigin()},
		},
		Functions: FunctionTable{
			{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Effect: EffectPure, Origin: testOrigin()},
			{ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: TypeID(20), Effect: EffectPure, Storage: StorageI8, Origin: testOrigin()},
		},
		Scopes: ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Int8", Declaration: DeclID(20)}}, Origin: testOrigin()}},
	}
	for _, tc := range []struct {
		name      string
		magnitude []byte
		negated   bool
		want      bool
	}{
		{name: "positive 128", magnitude: []byte{128}},
		{name: "negative 128", magnitude: []byte{128}, negated: true, want: true},
		{name: "negative 129", magnitude: []byte{129}, negated: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			argument := CallArgument{Literal: LiteralInteger, LiteralTemplate: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude(tc.magnitude), LiteralNegated: tc.negated}
			call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "take", Arguments: []CallArgument{argument}, Origin: testOrigin()}
			plan, ok := program.ResolveCallPlan(call, FunctionID(1))
			if ok != tc.want {
				t.Fatalf("ResolveCallPlan ok=%t, want %t; plan=%+v", ok, tc.want, plan)
			}
			if tc.want && (plan.Arguments[0].Constructor != FunctionID(2) || plan.Arguments[0].Storage != StorageI8) {
				t.Fatalf("concrete literal plan=%+v, want constructor %d and storage %d", plan, FunctionID(2), StorageI8)
			}
		})
	}
}

func TestLiteralConstructorRepresentationSafety(t *testing.T) {
	for _, representation := range []string{"table", "semantic", "storage"} {
		t.Run(representation, func(t *testing.T) {
			program := IndexedProgram{
				Types:        TypeTable{{ID: 20, Name: "Number", Kind: TypeNominal, Declaration: 20, HomeModule: 1, Origin: testOrigin()}},
				Declarations: DeclarationTable{{ID: 1, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()}, {ID: 2, Scope: 1, Name: "Number", Kind: DeclFunction, Origin: testOrigin()}, {ID: 20, Scope: 1, Name: "Number", Kind: DeclType, Origin: testOrigin()}},
				Functions:    FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Type: 20}}, Effect: EffectPure, Origin: testOrigin()}},
				Scopes:       ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Number", Declaration: 20}}, Origin: testOrigin()}},
			}
			if representation == "table" {
				program.Constructors = TypeConstructorTable{{Type: 20, Storage: StorageU8, Origin: testOrigin()}}
			} else {
				param := FunctionParameter{Type: 20}
				if representation == "storage" {
					program.Declarations[1].Name = "new"
					program.Declarations[1].OwnerType = 20
					param = FunctionParameter{Storage: StorageU8}
				}
				program.Functions = append(program.Functions, Function{ID: 2, Declaration: 2, Parameters: []FunctionParameter{param}, Result: 20, Effect: EffectPure, Storage: StorageU8, Origin: testOrigin()})
			}
			for _, tc := range []struct {
				name string
				arg  CallArgument
				want bool
			}{
				{"unknown positive", CallArgument{Literal: LiteralInteger}, false},
				{"unknown negative", CallArgument{Literal: LiteralInteger, LiteralNegated: true}, false},
				{"known positive", CallArgument{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}, representation == "storage"},
				{"known negative", CallArgument{Literal: LiteralInteger, LiteralNegated: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}, false},
			} {
				t.Run(tc.name, func(t *testing.T) {
					call := CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{tc.arg}, Origin: testOrigin()}
					if got := program.FindCallCandidates(call); (len(got) == 1) != tc.want {
						t.Errorf("candidates=%v, want match %t", got, tc.want)
					}
					if plan, ok := program.ResolveCallPlan(call, 1); ok != tc.want {
						t.Errorf("plan=%+v ok=%t, want %t", plan, ok, tc.want)
					}
				})
			}
		})
	}
}

func TestIndexedProgramPlansConcreteLiteralConstructorFromStorageInput(t *testing.T) {
	program := IndexedProgram{
		Types:        TypeTable{{ID: 20, Name: "Int8", Kind: TypeNominal, Declaration: 20, HomeModule: 1, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: 1, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()}, {ID: 2, Scope: 1, Name: "new", OwnerType: 20, Kind: DeclFunction, Origin: testOrigin()}, {ID: 20, Scope: 1, Name: "Int8", Kind: DeclType, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Type: 20}}, Effect: EffectPure, Origin: testOrigin()}, {ID: 2, Declaration: 2, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 20, Effect: EffectPure, Storage: StorageI8, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Int8", Declaration: 20}}, Origin: testOrigin()}},
	}
	for _, negated := range []bool{false, true} {
		call := CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralNegated: negated}}, Origin: testOrigin()}
		if plan, ok := program.ResolveCallPlan(call, 1); ok {
			t.Errorf("unknown applicability negated=%t accepted: %+v", negated, plan)
		}
	}
	for _, tc := range []struct {
		magnitude     byte
		negated, want bool
	}{{127, false, true}, {128, false, false}, {128, true, true}, {129, true, false}} {
		argument := CallArgument{Literal: LiteralInteger, LiteralTemplate: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{tc.magnitude}), LiteralNegated: tc.negated}
		call := CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{argument}, Origin: testOrigin()}
		plan, ok := program.ResolveCallPlan(call, 1)
		if ok != tc.want || ok && (plan.Arguments[0].Constructor != 2 || plan.Arguments[0].Storage != StorageI8) {
			t.Errorf("magnitude %d negated %t: plan=%+v ok=%t, want %t", tc.magnitude, tc.negated, plan, ok, tc.want)
		}
	}
}

func TestIndexedProgramRejectsInvalidConcreteLiteralConstructorMetadata(t *testing.T) {
	program := IndexedProgram{
		Types: TypeTable{{ID: TypeID(20), Name: "Int8", Kind: TypeNominal, Declaration: DeclID(20), HomeModule: ModuleID(1), Origin: testOrigin()}},
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(2), Scope: ScopeID(1), Name: "new", OwnerType: 20, Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(20), Scope: ScopeID(1), Name: "Int8", Kind: DeclType, Origin: testOrigin()},
		},
		Functions: FunctionTable{
			{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Effect: EffectPure, Origin: testOrigin()},
			{ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: TypeID(20), Effect: Effectful, Storage: StorageI8, Origin: testOrigin()},
		},
	}
	program.Scopes = ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Int8", Declaration: 20}}, Origin: testOrigin()}}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralTemplate: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	if _, ok := program.ResolveCallPlan(call, FunctionID(1)); ok {
		t.Fatal("effectful constructor metadata must not adapt a literal")
	}
}

func TestIndexedProgramDefaultsGenericLiteralToSemanticInt(t *testing.T) {
	program := IndexedProgram{
		Types:           TypeTable{{ID: TypeID(20), Name: "a", Kind: TypeGenericParameter, Declaration: DeclID(1)}, {ID: TypeID(10), Name: "Int", Kind: TypeNominal, Declaration: DeclID(10), HomeModule: ModuleID(1), Origin: testOrigin()}},
		LiteralDefaults: LiteralDefaults{Int: TypeID(10), IntConstructor: FunctionID(2)},
		Declarations:    DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "bar", Kind: DeclFunction, Origin: testOrigin()}, {ID: DeclID(2), Scope: ScopeID(1), Name: "new", OwnerType: 10, Kind: DeclFunction, Origin: testOrigin()}, {ID: DeclID(10), Scope: ScopeID(1), Name: "Int", Kind: DeclType, Origin: testOrigin()}},
		Functions:       FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Generic: true, GenericParameters: []string{"a"}, Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Result: TypeID(20), Effect: EffectPure, Origin: testOrigin()}, {ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: TypeID(10), Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:          ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Int", Declaration: DeclID(10)}}, Origin: testOrigin()}},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "bar", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralAmbiguous: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	plan, ok := program.ResolveCallPlan(call, FunctionID(1))
	if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Adaptation != AdaptLiteral || plan.Arguments[0].ResolvedType != TypeID(10) || plan.Arguments[0].Constructor != FunctionID(2) || plan.Arguments[0].Storage != StorageI8 {
		t.Fatalf("generic literal must record the type-owned Int.new and its storage: %+v, ok=%t", plan, ok)
	}
}

func TestAmbiguousStorageInputDefaultConstructorApplicability(t *testing.T) {
	program := IndexedProgram{
		Types:           TypeTable{{ID: 10, Name: "Int", Kind: TypeNominal, Declaration: 10, HomeModule: 1, Origin: testOrigin()}, {ID: 11, Name: "Other", Kind: TypeNominal, Declaration: 11, HomeModule: 1, Origin: testOrigin()}},
		LiteralDefaults: LiteralDefaults{Int: 10, IntConstructor: 2},
		Declarations:    DeclarationTable{{ID: 1, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()}, {ID: 2, Scope: 1, Name: "new", OwnerType: 10, Kind: DeclFunction, Origin: testOrigin()}, {ID: 3, Scope: 1, Name: "convert", Kind: DeclFunction, Origin: testOrigin()}, {ID: 10, Scope: 1, Name: "Int", Kind: DeclType, Origin: testOrigin()}, {ID: 11, Scope: 1, Name: "Other", Kind: DeclType, Origin: testOrigin()}},
		Functions:       FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Type: 10}}, Effect: EffectPure, Origin: testOrigin()}, {ID: 2, Declaration: 2, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 10, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}, {ID: 3, Declaration: 3, Parameters: []FunctionParameter{{Type: 10}}, Result: 11, Cast: true, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:          ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Int", Declaration: 10}, {Name: "convert", Declaration: 3}}, Origin: testOrigin()}},
	}
	for _, cast := range []bool{false, true} {
		if cast {
			program.Functions[0].Parameters[0].Type = 11
		}
		for _, negated := range []bool{false, true} {
			call := CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralAmbiguous: true, LiteralNegated: negated}}, Origin: testOrigin()}
			if plan, ok := program.ResolveCallPlan(call, 1); ok {
				t.Errorf("cast=%t unknown applicability negated=%t accepted: %+v", cast, negated, plan)
			}
		}
		for _, tc := range []struct {
			magnitude     byte
			negated, want bool
		}{{128, false, false}, {128, true, true}, {129, true, false}} {
			argument := CallArgument{Literal: LiteralInteger, LiteralAmbiguous: true, LiteralTemplate: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{tc.magnitude}), LiteralNegated: tc.negated}
			call := CallExpr{ID: 1, Scope: 1, Name: "take", Arguments: []CallArgument{argument}, Origin: testOrigin()}
			plan, ok := program.ResolveCallPlan(call, 1)
			if ok != tc.want {
				t.Errorf("cast=%t magnitude=%d negative=%t: ok=%t plan=%+v", cast, tc.magnitude, tc.negated, ok, plan)
				continue
			}
			if ok && (plan.Arguments[0].Constructor != 2 || plan.Arguments[0].Storage != StorageI8 || plan.Arguments[0].ResolvedType != 10 || cast && (plan.Arguments[0].Adaptation != AdaptCast || plan.Arguments[0].Cast != 3) || !cast && plan.Arguments[0].Adaptation != AdaptLiteral) {
				t.Errorf("cast=%t: invalid plan %+v", cast, plan)
			}
		}
	}
}

func TestStorageInputDefaultConstructorApplicability(t *testing.T) {
	program := IndexedProgram{
		Types:           TypeTable{{ID: 20, Name: "a", Kind: TypeGenericParameter, Declaration: 1}, {ID: 10, Name: "Int", Kind: TypeNominal, Declaration: 10, HomeModule: 1, Origin: testOrigin()}},
		LiteralDefaults: LiteralDefaults{Int: 10, IntConstructor: 2},
		Declarations:    DeclarationTable{{ID: 1, Scope: 1, Name: "bar", Kind: DeclFunction, Origin: testOrigin()}, {ID: 2, Scope: 1, Name: "new", OwnerType: 10, Kind: DeclFunction, Origin: testOrigin()}, {ID: 10, Scope: 1, Name: "Int", Kind: DeclType, Origin: testOrigin()}},
		Functions:       FunctionTable{{ID: 1, Declaration: 1, Generic: true, GenericParameters: []string{"a"}, Parameters: []FunctionParameter{{Type: 20}}, Result: 20, Effect: EffectPure, Origin: testOrigin()}, {ID: 2, Declaration: 2, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 10, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:          ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Int", Declaration: 10}}, Origin: testOrigin()}},
	}
	for _, negated := range []bool{false, true} {
		call := CallExpr{ID: 1, Scope: 1, Name: "bar", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralNegated: negated}}, Origin: testOrigin()}
		if plan, ok := program.ResolveCallPlan(call, 1); ok {
			t.Errorf("unknown applicability negated=%t accepted: %+v", negated, plan)
		}
	}
	for _, tc := range []struct {
		magnitude byte
		want      bool
	}{{127, true}, {128, false}} {
		argument := CallArgument{Literal: LiteralInteger, LiteralTemplate: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{tc.magnitude})}
		call := CallExpr{ID: 1, Scope: 1, Name: "bar", Arguments: []CallArgument{argument}, Origin: testOrigin()}
		plan, ok := program.ResolveCallPlan(call, 1)
		if ok != tc.want || ok && (plan.Arguments[0].Constructor != 2 || plan.Arguments[0].Storage != StorageI8) {
			t.Errorf("magnitude %d: plan=%+v ok=%t, want %t", tc.magnitude, plan, ok, tc.want)
		}
	}
}

func TestIndexedProgramDefaultsSingleCandidateGenericTemplateLiteral(t *testing.T) {
	program := IndexedProgram{
		Types:           TypeTable{{ID: TypeID(20), Name: "a", Kind: TypeGenericParameter, Declaration: DeclID(1)}, {ID: TypeID(10), Name: "Int", Kind: TypeNominal, Declaration: DeclID(10), HomeModule: ModuleID(1), Origin: testOrigin()}},
		LiteralDefaults: LiteralDefaults{Int: TypeID(10), IntConstructor: FunctionID(2)},
		Declarations:    DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "bar", Kind: DeclFunction, Origin: testOrigin()}, {ID: DeclID(2), Scope: ScopeID(1), Name: "new", OwnerType: 10, Kind: DeclFunction, Origin: testOrigin()}, {ID: DeclID(10), Scope: ScopeID(1), Name: "Int", Kind: DeclType, Origin: testOrigin()}},
		Functions:       FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Generic: true, GenericParameters: []string{"a"}, Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Result: TypeID(20), Effect: EffectPure, Origin: testOrigin()}, {ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: TypeID(10), Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:          ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Int", Declaration: DeclID(10)}}, Origin: testOrigin()}},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "bar", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralTemplate: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	if got := program.FindCallCandidates(call); !slices.Equal(got, []FunctionID{1}) {
		t.Fatalf("single generic candidate was not retained: %v", got)
	}
	plan, ok := program.ResolveCallPlan(call, FunctionID(1))
	if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Adaptation != AdaptLiteral || plan.Arguments[0].ResolvedType != TypeID(10) || plan.Arguments[0].Constructor != FunctionID(2) || plan.Arguments[0].Storage != StorageI8 {
		t.Fatalf("single generic literal must record type-owned Int.new and its storage: %+v, ok=%t", plan, ok)
	}
}

func TestIndexedProgramRejectsForgedGenericLiteralConstructor(t *testing.T) {
	program := IndexedProgram{
		Types:           TypeTable{{ID: TypeID(20), Name: "a", Kind: TypeGenericParameter, Declaration: DeclID(1)}, {ID: TypeID(10), Name: "Int", Kind: TypeNominal, Declaration: DeclID(10), HomeModule: ModuleID(1), Origin: testOrigin()}, {ID: TypeID(11), Name: "Other", Kind: TypeNominal, Declaration: DeclID(11), HomeModule: ModuleID(1), Origin: testOrigin()}},
		LiteralDefaults: LiteralDefaults{Int: TypeID(10), IntConstructor: FunctionID(2)},
		Declarations:    DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "bar", Kind: DeclFunction, Origin: testOrigin()}, {ID: DeclID(2), Scope: ScopeID(1), Name: "Int", Kind: DeclFunction, Origin: testOrigin()}, {ID: DeclID(10), Scope: ScopeID(1), Name: "Int", Kind: DeclType, Origin: testOrigin()}},
		Functions:       FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Generic: true, GenericParameters: []string{"a"}, Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Result: TypeID(20), Effect: EffectPure, Origin: testOrigin()}, {ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}}, Result: TypeID(11), Effect: EffectPure, Origin: testOrigin()}},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "bar", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralTemplate: true}}, Origin: testOrigin()}
	if _, ok := program.ResolveCallPlan(call, FunctionID(1)); ok {
		t.Fatal("generic defaulting must reject a constructor whose result is not the semantic default type")
	}
}

func TestIndexedProgramGenericDefaultPrefersTypeOwnedConstructor(t *testing.T) {
	program := IndexedProgram{
		Types:           TypeTable{{ID: TypeID(20), Name: "a", Kind: TypeGenericParameter, Declaration: DeclID(1)}, {ID: TypeID(10), Name: "Int", Kind: TypeNominal, Declaration: DeclID(10), HomeModule: ModuleID(1), Origin: testOrigin()}},
		Constructors:    TypeConstructorTable{{Type: TypeID(10), Storage: StorageI64, Origin: testOrigin()}},
		LiteralDefaults: LiteralDefaults{Int: TypeID(10), IntConstructor: FunctionID(2)},
		Declarations:    DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "bar", Kind: DeclFunction, Origin: testOrigin()}, {ID: DeclID(2), Scope: ScopeID(1), Name: "new", OwnerType: 10, Kind: DeclFunction, Origin: testOrigin()}, {ID: DeclID(10), Scope: ScopeID(1), Name: "Int", Kind: DeclType, Origin: testOrigin()}},
		Functions:       FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Generic: true, GenericParameters: []string{"a"}, Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Result: TypeID(20), Effect: EffectPure, Origin: testOrigin()}, {ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: TypeID(10), Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:          ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Int", Declaration: DeclID(10)}}, Origin: testOrigin()}},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "bar", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralTemplate: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	plan, ok := program.ResolveCallPlan(call, FunctionID(1))
	if !ok || plan.Arguments[0].Constructor != FunctionID(2) || plan.Arguments[0].Storage != StorageI8 {
		t.Fatalf("generic default must use type-owned Int.new rather than descriptor-only storage: %+v, ok=%t", plan, ok)
	}
}

func TestIndexedProgramRejectsIntegerApplicabilityOnFloatLiteral(t *testing.T) {
	program := IndexedProgram{
		Types:        TypeTable{{ID: TypeID(20), Name: "Float", Kind: TypeNominal, Declaration: DeclID(2), HomeModule: ModuleID(1), Origin: testOrigin()}},
		Constructors: TypeConstructorTable{{Type: TypeID(20), Storage: StorageF32, Origin: testOrigin()}, {Type: TypeID(20), Storage: StorageI8, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()}, {ID: DeclID(2), Scope: ScopeID(1), Name: "Float", Kind: DeclType, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Float", Declaration: DeclID(2)}}, Origin: testOrigin()}},
	}
	addLiteralNew(&program, 2, StorageF32)
	for _, tc := range []struct {
		name          string
		applicability IntegerLiteralApplicability
		wantValid     bool
	}{
		{name: "forged integer facts", applicability: IntegerLiteralApplicability{Positive: storageKindBit(StorageI8)}, wantValid: false},
		{name: "ordinary float", wantValid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			argument := CallArgument{Literal: LiteralFloat, LiteralTemplate: true, LiteralApplicability: tc.applicability}
			if got := argument.Valid(); got != tc.wantValid {
				t.Fatalf("CallArgument.Valid()=%t, want %t", got, tc.wantValid)
			}
			call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "take", Arguments: []CallArgument{argument}, Origin: testOrigin()}
			plan, ok := program.ResolveCallPlan(call, FunctionID(1))
			if ok != tc.wantValid {
				t.Fatalf("float constructor plan=%+v, ok=%t; want ok=%t", plan, ok, tc.wantValid)
			}
			if ok && plan.Arguments[0].Storage != StorageF32 {
				t.Fatalf("float constructor plan=%+v; want storage %v", plan, StorageF32)
			}
		})
	}
}
