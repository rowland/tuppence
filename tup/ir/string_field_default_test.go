package ir

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"

	"testing"
)

func TestStringFieldDefaultUsesLexicalConstructor(t *testing.T) {
	const spelling = `"hello\n\xFF"`
	src := source.NewSource([]byte("Foo = type(value: "+spelling+")"), "test.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var decls []*ast.TypeDeclaration
	for _, item := range module.TopLevelItems {
		if d, ok := item.(*ast.TypeDeclaration); ok {
			decls = append(decls, d)
		}
	}
	collected := CollectTypeDeclarations(1, 1, 1, 10, decls)
	p := IndexedProgram{
		Modules:      ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles:  SourceFileTable{{ID: 1, Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Declarations: DeclarationTable{{ID: 20, Scope: 1, Name: "Text", Kind: DeclType, Origin: testOrigin()}, {ID: 21, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 20, Origin: testOrigin()}},
		Types:        TypeTable{{ID: 20, Name: "Text", Kind: TypeNominal, Declaration: 20, HomeModule: 1, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 21, Parameters: []FunctionParameter{{Storage: StorageBytes}}, Result: 20, Storage: StorageBytes, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 0x80000001, Module: 1, Kind: ScopeProlog, Origin: testOrigin()}, {ID: 1, Parent: 0x80000001, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Text", Declaration: 20}}, Origin: testOrigin()}},
	}
	addNumericDefaultAlias(&p, "String", "Text", 30, 20)
	if !p.Valid() {
		t.Fatalf("invalid fixture: %s", p.Dump())
	}
	if !p.InstallCollectedTypeDeclarations(1, collected) {
		t.Fatalf("installation failed: %#v", p.Diagnostics)
	}
	foo, ok := p.Types.Find(11)
	if !ok || len(foo.Elements) != 1 || foo.Elements[0] != 20 || len(foo.ElementDefaults) != 1 {
		t.Fatalf("wrong field: %#v", foo)
	}
	d, ok := p.Defaults.Find(foo.ElementDefaults[0])
	if !ok {
		t.Fatal("missing default")
	}
	e, ok := p.Expressions.Find(d.Expression)
	if !ok || e.LiteralText != spelling || e.ResolvedType != 20 || e.Constructor != 1 {
		t.Fatalf("wrong expression: %#v", e)
	}
	if e.LiteralValue != "hello\n\xff" {
		t.Fatalf("decoded value: %q", e.LiteralValue)
	}
	ctor, ok := p.functionByDeclaration(foo.DefaultConstructor)
	if !ok || len(ctor.Parameters) != 1 || ctor.Parameters[0].Default != d.ID {
		t.Fatalf("wrong generated constructor: %#v", ctor)
	}
	if !p.Valid() {
		t.Fatalf("invalid program: %s", p.Dump())
	}
	original := p.Expressions[0]
	for name, tamper := range map[string]func(*ReferenceExpr){
		"bad escape":             func(e *ReferenceExpr) { e.LiteralText = `"hello\qxxx"` },
		"wrong decoded value":    func(e *ReferenceExpr) { e.LiteralValue = "wrong" },
		"negated":                func(e *ReferenceExpr) { e.LiteralNegated = true },
		"out of range":           func(e *ReferenceExpr) { e.LiteralOutOfRange = true },
		"ambiguous":              func(e *ReferenceExpr) { e.LiteralAmbiguous = true },
		"positive applicability": func(e *ReferenceExpr) { e.LiteralApplicability.Positive = 1 },
		"negative applicability": func(e *ReferenceExpr) { e.LiteralApplicability.Negated = 1 },
		"wrong owner scope":      func(e *ReferenceExpr) { e.Scope = 0x80000001 },
		"missing provenance":     func(e *ReferenceExpr) { e.InsertedDefault = false },
		"wrong constructor":      func(e *ReferenceExpr) { e.Constructor = 999 },
	} {
		t.Run(name, func(t *testing.T) {
			p.Expressions[0] = original
			tamper(&p.Expressions[0])
			if p.Valid() {
				t.Fatal("accepted tampered string default")
			}
		})
	}
	p.Expressions[0] = original
}
