package ir

import (
	"strings"
	"testing"
)

func TestTupleMemberAndFunctionParameterDefaultsAreValidatedAndDumped(t *testing.T) {
	program := defaultExpressionProgram()
	if !program.Valid() {
		t.Fatal("default expression metadata must be valid")
	}
	if got := program.Types[0].ElementDefaults; len(got) != 2 || got[0] != 0 || got[1] != DefaultID(1) {
		t.Fatalf("tuple element defaults = %v, want [0 1]", got)
	}
	if got := program.Functions[0].Parameters[1].Default; got != DefaultID(1) {
		t.Fatalf("generated constructor default = %d, want 1", got)
	}
	if dump := program.Dump(); !strings.Contains(dump, "element_defaults=[0 1]") || !strings.Contains(dump, "{\"value\" 20 storage=0 default=1}") {
		t.Fatalf("dump must retain default metadata:\n%s", dump)
	}
}

func TestIndexedProgramRejectsDefaultWithMissingExpression(t *testing.T) {
	program := defaultExpressionProgram()
	program.Defaults[0].Expression = ExprID(99)
	if program.Valid() {
		t.Fatal("default metadata must reference an existing expression")
	}
}

func TestIndexedProgramRejectsDefaultWithMismatchedEnvironment(t *testing.T) {
	program := defaultExpressionProgram()
	program.Defaults[0].Scope = ScopeID(2)
	if program.Valid() {
		t.Fatal("default metadata must preserve the expression environment")
	}
}

func TestOrdinaryFunctionDefaultMustBelongToFunctionDeclarationScope(t *testing.T) {
	program := defaultExpressionProgram()
	program.Scopes = append(program.Scopes, Scope{ID: ScopeID(2), Module: ModuleID(1), Kind: ScopeModule, Origin: testOrigin()})
	program.Declarations = append(program.Declarations, Declaration{ID: DeclID(3), Scope: ScopeID(2), Name: "ordinary", Kind: DeclFunction, Origin: testOrigin()})
	program.Functions = append(program.Functions, Function{ID: FunctionID(4), Declaration: DeclID(3), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20), Default: DefaultID(1)}}, Result: TypeID(20), Effect: EffectPure, Origin: testOrigin()})
	if program.Valid() {
		t.Fatal("ordinary function defaults must belong to the function declaration scope")
	}
}

func TestGeneratedConstructorDefaultMustBelongToOwningTypeScopeAcrossModules(t *testing.T) {
	program := defaultExpressionProgram()
	foreignOrigin := Origin{Primary: Span{File: FileID(2), Start: 0, End: 1}}
	program.Modules = append(program.Modules, Module{ID: ModuleID(2), Name: "foreign", Files: []FileID{FileID(2)}, Origin: foreignOrigin})
	program.Modules[0].Imports = []ImportBinding{{ID: BindingID(2), LocalName: "foreign", Path: "foreign", Target: ModuleID(2), Origin: testOrigin()}}
	program.Scopes = append(program.Scopes, Scope{ID: ScopeID(2), Module: ModuleID(2), Kind: ScopeModule, Origin: foreignOrigin})
	program.Declarations = append(program.Declarations, Declaration{ID: DeclID(30), Scope: ScopeID(2), Name: "foreignValue", Kind: DeclValue, Exported: true, Origin: foreignOrigin})
	program.Expressions[0] = ReferenceExpr{ID: ExprID(1), Scope: ScopeID(2), Declaration: DeclID(30), Origin: foreignOrigin}
	program.Defaults[0] = Default{ID: DefaultID(1), Expression: ExprID(1), Scope: ScopeID(2), Origin: foreignOrigin}
	if program.Valid() {
		t.Fatal("generated constructor defaults must belong to the owning type declaration scope")
	}
}

func TestDefaultsInDeclarationScopesAreAccepted(t *testing.T) {
	program := defaultExpressionProgram()
	program.Scopes = append(program.Scopes, Scope{ID: ScopeID(2), Module: ModuleID(1), Kind: ScopeModule, Origin: testOrigin()})
	program.Declarations = append(program.Declarations, Declaration{ID: DeclID(3), Scope: ScopeID(2), Name: "ordinary", Kind: DeclFunction, Origin: testOrigin()})
	program.Expressions = append(program.Expressions, ReferenceExpr{ID: ExprID(2), Scope: ScopeID(2), Declaration: DeclID(21), Origin: testOrigin()})
	program.Defaults = append(program.Defaults, Default{ID: DefaultID(2), Expression: ExprID(2), Scope: ScopeID(2), Origin: testOrigin()})
	program.Functions = append(program.Functions, Function{ID: FunctionID(4), Declaration: DeclID(3), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20), Default: DefaultID(2)}}, Result: TypeID(20), Effect: EffectPure, Origin: testOrigin()})
	if !program.Valid() {
		t.Fatal("defaults in their declaration scopes must be accepted")
	}
}

func defaultExpressionProgram() IndexedProgram {
	origin := testOrigin()
	return IndexedProgram{
		Modules: ModuleTable{{ID: ModuleID(1), Name: "main", Files: []FileID{FileID(1)}, Origin: origin}},
		Types: TypeTable{
			{ID: TypeID(1), Kind: TypeTuple, Elements: []TypeID{TypeID(20), TypeID(20)}, ElementNames: []string{"required", "value"}, ElementDefaults: []DefaultID{0, DefaultID(1)}, DefaultConstructor: DeclID(2), Origin: origin},
			{ID: TypeID(20), Name: "Int", Kind: TypeNominal, Declaration: DeclID(20), HomeModule: ModuleID(1), Origin: origin},
		},
		Scopes: ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Entries: []ScopeEntry{{Name: "new", Declaration: DeclID(2)}}, Origin: origin}},
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "Foo", Kind: DeclType, Origin: origin},
			{ID: DeclID(2), Scope: ScopeID(1), Name: "new", Kind: DeclFunction, OwnerType: DeclID(1), Origin: origin},
			{ID: DeclID(20), Scope: ScopeID(1), Name: "Int", Kind: DeclType, Origin: origin},
			{ID: DeclID(21), Scope: ScopeID(1), Name: "value", Kind: DeclValue, Origin: origin},
		},
		Expressions: ExpressionTable{{ID: ExprID(1), Scope: ScopeID(1), Declaration: DeclID(21), Origin: origin}},
		Defaults:    DefaultTable{{ID: DefaultID(1), Expression: ExprID(1), Scope: ScopeID(1), Origin: origin}},
		Functions:   FunctionTable{{ID: FunctionID(3), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "required", Type: TypeID(20)}, {Name: "value", Type: TypeID(20), Default: DefaultID(1)}}, Result: TypeID(1), Effect: EffectPure, GeneratedConstructor: true, Origin: origin}},
	}
}
