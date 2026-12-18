package ir

import "testing"

func TestIndexedProgramFindsCallCandidatesWithNamedArguments(t *testing.T) {
	program := IndexedProgram{
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "parse", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(2), Scope: ScopeID(1), Name: "parse", Kind: DeclFunction, Origin: testOrigin()},
		},
		Functions: FunctionTable{
			{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}, {Name: "base", Type: TypeID(11)}}, Effect: EffectPure, Origin: testOrigin()},
			{ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}, {Name: "base", Type: TypeID(12)}}, Effect: EffectPure, Origin: testOrigin()},
		},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "parse", Arguments: []CallArgument{{Type: TypeID(10)}, {Name: "base", Type: TypeID(11)}}, Origin: testOrigin()}
	matches := program.FindCallCandidates(call)
	if len(matches) != 1 || matches[0] != FunctionID(1) {
		t.Fatal("call candidate lookup must match positional and named argument types")
	}
}

func TestIndexedProgramFindsCurriedCallCandidates(t *testing.T) {
	program := IndexedProgram{
		Declarations: DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "parse", Kind: DeclFunction, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}, {Name: "base", Type: TypeID(11)}}, Effect: EffectPure, Origin: testOrigin()}},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "parse", Arguments: []CallArgument{{Type: TypeID(10)}}, Curry: true, Origin: testOrigin()}
	matches := program.FindCallCandidates(call)
	if len(matches) != 1 || matches[0] != FunctionID(1) {
		t.Fatal("curried call candidate lookup must allow partial application")
	}
}

func TestIndexedProgramFindsFunctionsBySignatureKey(t *testing.T) {
	program := IndexedProgram{
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "parse", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(2), Scope: ScopeID(1), Name: "parse", Kind: DeclFunction, Origin: testOrigin()},
		},
		Functions: FunctionTable{
			{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}}, Effect: EffectPure, Origin: testOrigin()},
			{ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(11)}}, Effect: EffectPure, Origin: testOrigin()},
		},
	}
	key, ok := program.FunctionKey(FunctionID(2))
	if !ok || key.Scope != ScopeID(1) || key.Name != "parse" || len(key.Parameters) != 1 || key.Parameters[0].Type != TypeID(11) {
		t.Fatal("function key must preserve scope, name, and parameter types")
	}
	matches := program.FindFunctions(key)
	if len(matches) != 1 || matches[0] != FunctionID(2) {
		t.Fatal("function lookup must return the matching overload")
	}
}

func TestIndexedProgramMatchesLiteralThroughTypeConstructor(t *testing.T) {
	program := IndexedProgram{
		Types:        TypeTable{{ID: 20, Name: "Int", Kind: TypeNominal, Declaration: 2, HomeModule: 1, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Int", Declaration: 2}}, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: 1, Scope: 1, Name: "parse", Kind: DeclFunction, Origin: testOrigin()}, {ID: 2, Scope: 1, Name: "Int", Kind: DeclType, Origin: testOrigin()}, {ID: 3, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 2, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 1, Parameters: []FunctionParameter{{Name: "value", Type: 20}}, Effect: EffectPure, Origin: testOrigin()}, {ID: 2, Declaration: 3, Parameters: []FunctionParameter{{Storage: StorageI32}}, Result: 20, Storage: StorageI32, Effect: EffectPure, Origin: testOrigin()}},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "parse", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralTemplate: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	matches := program.FindCallCandidates(call)
	if len(matches) != 1 || matches[0] != FunctionID(1) {
		t.Fatal("literal argument must match a parameter with an admissible storage constructor")
	}
}

func TestIndexedProgramMarksAmbiguousLiteralCandidates(t *testing.T) {
	program := IndexedProgram{
		Types:  TypeTable{{ID: 20, Name: "Int32", Kind: TypeNominal, Declaration: 3, HomeModule: 1, Origin: testOrigin()}, {ID: 21, Name: "Int64", Kind: TypeNominal, Declaration: 4, HomeModule: 1, Origin: testOrigin()}},
		Scopes: ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Int32", Declaration: 3}, {Name: "Int64", Declaration: 4}}, Origin: testOrigin()}},
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(2), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: 3, Scope: 1, Name: "Int32", Kind: DeclType, Origin: testOrigin()},
			{ID: 4, Scope: 1, Name: "Int64", Kind: DeclType, Origin: testOrigin()},
			{ID: 5, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 3, Origin: testOrigin()},
			{ID: 6, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 4, Origin: testOrigin()},
		},
		Functions: FunctionTable{
			{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Effect: EffectPure, Origin: testOrigin()},
			{ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(21)}}, Effect: EffectPure, Origin: testOrigin()},
			{ID: 3, Declaration: 5, Parameters: []FunctionParameter{{Storage: StorageI32}}, Result: 20, Storage: StorageI32, Effect: EffectPure, Origin: testOrigin()},
			{ID: 4, Declaration: 6, Parameters: []FunctionParameter{{Storage: StorageI64}}, Result: 21, Storage: StorageI64, Effect: EffectPure, Origin: testOrigin()},
		},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "take", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: testOrigin()}
	result := program.FindCallCandidatesWithResolution(call)
	if len(result.Functions) != 2 || !result.Call.Arguments[0].LiteralAmbiguous {
		t.Fatal("multiple literal candidates must mark the literal ambiguous")
	}
	if call.Arguments[0].LiteralAmbiguous {
		t.Fatal("candidate discovery must not mutate the original call")
	}

	// A default distinct from both formals needs its own storage constructor.
	program.Types = append(program.Types, Type{ID: 22, Name: "Int", Kind: TypeNominal, Declaration: 7, HomeModule: 1, Representation: StorageI8, Origin: testOrigin()})
	program.Scopes[0].Entries = append(program.Scopes[0].Entries, ScopeEntry{Name: "Int", Declaration: 7}, ScopeEntry{Name: "widen", Declaration: 8})
	program.Declarations = append(program.Declarations,
		Declaration{ID: 7, Scope: 1, Name: "Int", Kind: DeclType, Origin: testOrigin()},
		Declaration{ID: 8, Scope: 1, Name: "widen", Kind: DeclFunction, Origin: testOrigin()})
	program.Functions = append(program.Functions, Function{ID: 5, Declaration: 8, Parameters: []FunctionParameter{{Type: 22}}, Result: 20, Cast: true, Effect: EffectPure, Origin: testOrigin()})
	program.prepareCallLiterals(call)
	result = program.FindCallCandidatesWithResolution(call)
	if len(result.Functions) != 1 || result.Functions[0] != 1 {
		t.Fatalf("expected unique widening path, got %v", result.Functions)
	}
	plan, ok := program.ResolveCallPlan(result.Call, 1)
	if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Cast != 5 || plan.Arguments[0].ResolvedType != 22 || plan.Arguments[0].Storage != StorageI8 || plan.Arguments[0].Adaptation != AdaptCast {
		t.Fatalf("missing default construction before cast: %+v", plan)
	}
	program.Declarations = append(program.Declarations, Declaration{ID: 10, Scope: 1, Name: "take", Kind: DeclFunction, Origin: testOrigin()})
	program.Functions = append(program.Functions, Function{ID: 7, Declaration: 10, Parameters: []FunctionParameter{{Type: 22}}, Effect: EffectPure, Origin: testOrigin()})
	result = program.FindCallCandidatesWithResolution(call)
	if len(result.Functions) != 1 || result.Functions[0] != 7 {
		t.Fatalf("exact Int must beat widening: %v", result.Functions)
	}

	// Both peers take Int first. Only the second argument needs widening
	// for the first peer, so looking at the first slot alone would tie.
	for i := range program.Functions {
		fn := &program.Functions[i]
		if fn.ID == 1 || fn.ID == 7 {
			fn.Parameters = append([]FunctionParameter{{Type: 22}}, fn.Parameters...)
		}
	}
	call.Arguments = append(call.Arguments, call.Arguments[0])
	result = program.FindCallCandidatesWithResolution(call)
	if len(program.FindCallCandidates(call)) != 2 || len(result.Functions) != 1 || result.Functions[0] != 7 {
		t.Fatalf("second-slot widening must lose to exact: %v", result.Functions)
	}
}

func TestIndexedProgramFindsCastFunctions(t *testing.T) {
	program := IndexedProgram{
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "cast", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(2), Scope: ScopeID(1), Name: "not_cast", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(3), Scope: ScopeID(2), Name: "cast", Kind: DeclFunction, Origin: testOrigin()},
		},
		Functions: FunctionTable{
			{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}}, Result: TypeID(11), Effect: EffectPure, Cast: true, Origin: testOrigin()},
			{ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}}, Result: TypeID(11), Effect: EffectPure, Origin: testOrigin()},
			{ID: FunctionID(3), Declaration: DeclID(3), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}}, Result: TypeID(11), Effect: EffectPure, Cast: true, Origin: testOrigin()},
		},
	}
	matches := program.FindCastFunctions(ScopeID(1), TypeID(10), TypeID(11))
	if len(matches) != 1 || matches[0] != FunctionID(1) {
		t.Fatal("cast lookup must return only marked casts in the requested scope")
	}
}

func TestIndexedProgramResolvesInsertedCast(t *testing.T) {
	program := IndexedProgram{
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "use_int64", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(2), Scope: ScopeID(1), Name: "cast", Kind: DeclFunction, Origin: testOrigin()},
		},
		Functions: FunctionTable{
			{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(11)}}, Effect: EffectPure, Origin: testOrigin()},
			{ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}}, Result: TypeID(11), Effect: EffectPure, Cast: true, Origin: testOrigin()},
		},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "use_int64", Arguments: []CallArgument{{Type: TypeID(10)}}, Origin: testOrigin()}
	plan, ok := program.ResolveCallPlan(call, FunctionID(1))
	if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Adaptation != AdaptCast || plan.Arguments[0].Cast != FunctionID(2) {
		t.Fatal("resolved call plan must record the inserted cast function")
	}
}

func TestIndexedProgramRejectsCallWithoutUniqueCast(t *testing.T) {
	program := IndexedProgram{
		Declarations: DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "use_int64", Kind: DeclFunction, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(11)}}, Effect: EffectPure, Origin: testOrigin()}},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "use_int64", Arguments: []CallArgument{{Type: TypeID(10)}}, Origin: testOrigin()}
	if _, ok := program.ResolveCallPlan(call, FunctionID(1)); ok {
		t.Fatal("call plan must reject a typed mismatch without a unique cast function")
	}
}

func TestIndexedProgramPrefersExactCandidateTier(t *testing.T) {
	program := IndexedProgram{
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(2), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(3), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()},
		},
		Functions: FunctionTable{
			{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}}, Effect: EffectPure, Generic: true, Origin: testOrigin()},
			{ID: FunctionID(2), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}}, Effect: EffectPure, Any: true, Origin: testOrigin()},
			{ID: FunctionID(3), Declaration: DeclID(3), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}}, Effect: EffectPure, Origin: testOrigin()},
		},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "take", Arguments: []CallArgument{{Type: TypeID(10)}}, Origin: testOrigin()}
	result := program.FindCallCandidatesWithResolution(call)
	if len(result.Functions) != 1 || result.Functions[0] != FunctionID(3) {
		t.Fatal("exact candidates must displace generic and any candidates")
	}
}

func TestIndexedProgramFindsOuterLexicalFunction(t *testing.T) {
	program := IndexedProgram{
		Scopes:       ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Origin: testOrigin()}, {ID: ScopeID(2), Parent: ScopeID(1), Module: ModuleID(1), Kind: ScopeBlock, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: DeclID(1), Scope: ScopeID(1), Name: "take", Kind: DeclFunction, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}}, Effect: EffectPure, Origin: testOrigin()}},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(2), Name: "take", Arguments: []CallArgument{{Type: TypeID(10)}}, Origin: testOrigin()}
	if matches := program.FindCallCandidates(call); len(matches) != 1 || matches[0] != FunctionID(1) {
		t.Fatal("call lookup must search outward through lexical scopes")
	}
}

func TestIndexedProgramFindsQualifiedAliasAsUnqualifiedFunction(t *testing.T) {
	program := IndexedProgram{
		Modules: ModuleTable{
			{ID: ModuleID(1), Name: "main", Files: []FileID{1}, Imports: []ImportBinding{{LocalName: "core", Path: "core", Target: ModuleID(2), Origin: testOrigin()}}, Origin: testOrigin()},
			{ID: ModuleID(2), Name: "core", Files: []FileID{2}, Origin: Origin{Primary: Span{File: 2, End: 1}}},
		},
		ImportAliases: ImportAliasTable{{Scope: ScopeID(1), LocalName: "cast", Module: ModuleID(2), Declaration: DeclID(1), Origin: testOrigin()}},
		Scopes:        ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Origin: testOrigin()}, {ID: ScopeID(2), Module: ModuleID(2), Kind: ScopeModule, Origin: testOrigin()}},
		Declarations:  DeclarationTable{{ID: DeclID(1), Scope: ScopeID(2), Name: "cast", Kind: DeclFunction, Exported: true, Origin: testOrigin()}},
		Functions:     FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}}, Result: TypeID(11), Effect: EffectPure, Cast: true, Origin: testOrigin()}},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "cast", Arguments: []CallArgument{{Type: TypeID(10)}}, Origin: testOrigin()}
	if matches := program.FindCastFunctions(ScopeID(1), TypeID(10), TypeID(11)); len(matches) != 1 || matches[0] != FunctionID(1) {
		t.Fatal("local import aliases must expose cast functions to the current scope")
	}
	if matches := program.FindCallCandidates(call); len(matches) != 1 || matches[0] != FunctionID(1) {
		t.Fatal("local import aliases must expose functions to unqualified lookup")
	}
}

func TestIndexedProgramRejectsUnqualifiedImportedFunction(t *testing.T) {
	program := IndexedProgram{
		Modules: ModuleTable{
			{ID: ModuleID(1), Name: "main", Files: []FileID{FileID(1)}, Imports: []ImportBinding{{LocalName: "core", Path: "core", Target: ModuleID(2), Origin: testOrigin()}}, Origin: testOrigin()},
			{ID: ModuleID(2), Name: "core", Files: []FileID{FileID(2)}, Origin: testOrigin()},
		},
		Scopes:       ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Origin: testOrigin()}, {ID: ScopeID(2), Module: ModuleID(2), Kind: ScopeModule, Origin: testOrigin()}},
		Declarations: DeclarationTable{{ID: DeclID(1), Scope: ScopeID(2), Name: "take", Kind: DeclFunction, Exported: true, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: FunctionID(1), Declaration: DeclID(1), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(10)}}, Effect: EffectPure, Origin: testOrigin()}},
	}
	call := CallExpr{ID: ExprID(1), Scope: ScopeID(1), Name: "take", Arguments: []CallArgument{{Type: TypeID(10)}}, Origin: testOrigin()}
	if matches := program.FindCallCandidates(call); len(matches) != 0 {
		t.Fatal("unqualified lookup must not expose functions from an imported module")
	}
	qualified := call
	qualified.Qualifier = "core"
	if matches := program.FindCallCandidates(qualified); len(matches) != 1 || matches[0] != FunctionID(1) {
		t.Fatal("qualified lookup must resolve exported functions through the local module alias")
	}
}
