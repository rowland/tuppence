package ir

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
	"testing"
)

func TestOrdinaryDefaultArgumentsPreserveSourceOrder(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, "f[t] = fn(a: t, b: t, c: t, d: t) t { a }\n")
	f := &p.Functions[0]
	f.Generic = false
	f.GenericParameters = nil
	for i := range f.Parameters {
		f.Parameters[i].Type = 100
	}
	f.Parameters[0].Default, f.Parameters[2].Default = 1, 2
	p.Defaults = append(p.Defaults, Default{ID: 1, Expression: 11, Scope: 1, Origin: testOrigin()}, Default{ID: 2, Expression: 12, Scope: 1, Origin: testOrigin()})
	typ := f.Parameters[0].Type
	call := CallExpr{ID: 1, Scope: 1, Name: "f", Arguments: []CallArgument{{Name: "d", Type: typ}, {Name: "b", Type: typ}}, Origin: testOrigin()}
	if ids := p.FindCallCandidates(call); len(ids) != 1 || ids[0] != f.ID {
		t.Fatalf("candidates: %v", ids)
	}
	plan, ok := p.ResolveCallPlan(call, f.ID)
	if !ok || len(plan.Arguments) != 2 || plan.Arguments[0].Parameter != 3 || plan.Arguments[1].Parameter != 1 || len(plan.Defaults) != 2 || plan.Defaults[0].Parameter != 0 || plan.Defaults[0].Default != 1 || plan.Defaults[1].Parameter != 2 || plan.Defaults[1].Default != 2 {
		t.Fatalf("plan: %+v, %v", plan, ok)
	}
	call.Curry = true
	plan, ok = p.ResolveCallPlan(call, f.ID)
	if !ok || len(plan.Defaults) != 0 || len(plan.Arguments) != 2 {
		t.Fatalf("curry: %+v, %v", plan, ok)
	}
}

func TestGenericDefaultCandidateHasConsistentPlan(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, "identity[t] = fn(a: t, b: t) t { a }\n")
	f := &p.Functions[0]
	f.Parameters[1].Default = 1
	p.Defaults = append(p.Defaults, Default{ID: 1, Expression: 1, Scope: 1, Origin: testOrigin()})
	call := CallExpr{ID: 1, Scope: 1, Name: "identity", Arguments: []CallArgument{{Type: 100}}, Origin: testOrigin()}
	if got := p.FindCallCandidates(call); len(got) != 1 || got[0] != f.ID {
		t.Fatalf("generic candidate: %v", got)
	}
	plan, ok := p.ResolveCallPlan(call, f.ID)
	if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Adaptation != AdaptExact || len(plan.Defaults) != 1 || plan.Defaults[0].Default != 1 {
		t.Fatalf("generic plan: %+v, %v", plan, ok)
	}
}

func TestGeneratedConstructorCallOmittingDefault(t *testing.T) {
	src := source.NewSource([]byte("Foo = type(required: Word, value: 0)\nBar = type(first: 0, second: 0)"), "test.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var declarations []*ast.TypeDeclaration
	for _, item := range module.TopLevelItems {
		if d, ok := item.(*ast.TypeDeclaration); ok {
			declarations = append(declarations, d)
		}
	}
	p := IndexedProgram{
		Modules:         ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles:     SourceFileTable{{ID: 1, Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Declarations:    DeclarationTable{{ID: 20, Scope: 1, Name: "Word", Kind: DeclType, Origin: testOrigin()}, {ID: 21, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 20, Origin: testOrigin()}},
		Types:           TypeTable{{ID: 20, Name: "Word", Kind: TypeNominal, Declaration: 20, HomeModule: 1, Origin: testOrigin()}},
		Functions:       FunctionTable{{ID: 1, Declaration: 21, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 20, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:          ScopeTable{{ID: 0x80000001, Module: 1, Kind: ScopeProlog, Origin: testOrigin()}, {ID: 1, Parent: 0x80000001, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Word", Declaration: 20}}, Origin: testOrigin()}},
		LiteralDefaults: LiteralDefaults{Int: 20, IntConstructor: 1},
	}
	addNumericDefaultAlias(&p, "Int", "Word", 30, 20)
	if !p.InstallCollectedTypeDeclarations(1, CollectTypeDeclarations(1, 1, 1, 10, declarations)) {
		t.Fatalf("install: %#v", p.Diagnostics)
	}
	zero := CallExpr{ID: 2, Scope: 1, Name: "Bar", Origin: testOrigin()}
	barIDs := p.FindCallCandidates(zero)
	if len(barIDs) != 1 {
		t.Fatalf("all-default constructor: %v", barIDs)
	}
	bar, _ := p.Functions.Find(barIDs[0])
	barPlan, ok := p.ResolveCallPlan(zero, bar.ID)
	if !ok || len(barPlan.Defaults) != 2 {
		t.Fatalf("all-default plan: %+v, %v", barPlan, ok)
	}
	barDecl, _ := p.Declarations.Find(bar.Declaration)
	p.Declarations = append(p.Declarations, Declaration{ID: 41, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: barDecl.OwnerType, Origin: testOrigin()})
	p.Functions = append(p.Functions, Function{ID: 41, Declaration: 41, Result: bar.Result, Effect: EffectPure, Origin: testOrigin()})
	if got := p.FindCallCandidates(zero); len(got) != 1 || got[0] != 41 {
		t.Fatalf("zero-arity overload must win: %v", got)
	}
	call := CallExpr{ID: 1, Scope: 1, Name: "Foo", Arguments: []CallArgument{{Type: 20}}, Origin: testOrigin()}
	ids := p.FindCallCandidates(call)
	if len(ids) != 1 {
		t.Fatalf("expected generated constructor, got %v", ids)
	}
	constructor, _ := p.Functions.Find(ids[0])
	plan, ok := p.ResolveCallPlan(call, ids[0])
	if !ok || len(plan.Defaults) != 1 || plan.Defaults[0].Parameter != 1 || plan.Defaults[0].Default != constructor.Parameters[1].Default {
		t.Fatalf("default mapping lost: %#v, ok=%v", plan, ok)
	}
	numeric := call
	numeric.Arguments = []CallArgument{numericArg(0, 20)}
	if got := p.FindCallCandidates(numeric); len(got) != 1 || got[0] != constructor.ID {
		t.Fatalf("numeric constructor candidate: %v", got)
	}
	if got, ok := p.ResolveCallPlan(numeric, constructor.ID); !ok || len(got.Arguments) != 1 || got.Arguments[0].Parameter != 0 || len(got.Defaults) != 1 {
		t.Fatalf("numeric constructor plan: %+v, %v", got, ok)
	}
	named := call
	named.Arguments = []CallArgument{{Name: "required", Type: 20}}
	if got := p.FindCallCandidates(named); len(got) != 1 {
		t.Fatalf("named candidate: %v", got)
	}
	missing := call
	missing.Arguments = nil
	if got := p.FindCallCandidates(missing); len(got) != 0 {
		t.Fatalf("missing required argument accepted: %v", got)
	}
	curried := call
	curried.Curry = true
	curried.Arguments = nil
	if plan, ok := p.ResolveCallPlan(curried, constructor.ID); !ok || len(plan.Defaults) != 0 {
		t.Fatalf("curry should leave parameters open: %#v, %v", plan, ok)
	}
	decl, _ := p.Declarations.Find(constructor.Declaration)
	p.Declarations = append(p.Declarations, Declaration{ID: 40, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: decl.OwnerType, Origin: testOrigin()})
	p.Functions = append(p.Functions, Function{ID: 40, Declaration: 40, Parameters: []FunctionParameter{{Name: "required", Type: 20}}, Result: constructor.Result, Effect: EffectPure, Origin: testOrigin()})
	ids = p.FindCallCandidates(call)
	if len(ids) != 1 || ids[0] != 40 {
		t.Fatalf("exact overload must win: %v", ids)
	}
	if got := p.FindCallCandidates(numeric); len(got) != 1 || got[0] != 40 {
		t.Fatalf("exact constructor overload must win for numeric label: %v", got)
	}
}
