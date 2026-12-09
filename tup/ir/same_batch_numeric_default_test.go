package ir

import (
	"encoding/json"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestSameBatchNumericDefaultAlias(t *testing.T) {
	src := source.NewSource([]byte("Foo = type(value: 0)\nInt = Word"), "test.tup")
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
	if len(declarations) != 2 {
		t.Fatalf("got %d type declarations", len(declarations))
	}
	alias := declarations[1]
	if alias.Pos().Offset != 21 || alias.End().Offset != 31 || alias.RHS.Pos().Offset != 27 || alias.RHS.End().Offset != 31 {
		t.Fatalf("alias spans: declaration [%d,%d), RHS [%d,%d)", alias.Pos().Offset, alias.End().Offset, alias.RHS.Pos().Offset, alias.RHS.End().Offset)
	}
	collected := CollectTypeDeclarations(1, 1, 1, 10, declarations)
	if span := collected.Declarations[1].Origin.Primary; span.Start != 21 || span.End != 31 {
		t.Fatalf("collected alias declaration span: %+v", span)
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
	// A reference extending beyond its declaration must still be rejected, and
	// failure must not publish any part of the batch into the original program.
	before, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	invalid := collected
	invalid.Declarations = append(DeclarationTable(nil), collected.Declarations...)
	invalid.Declarations[1].Origin.Primary.End--
	if p.InstallCollectedTypeDeclarations(1, invalid) {
		t.Fatal("accepted alias RHS outside its declaration")
	}
	if len(p.Diagnostics) == 0 {
		t.Fatal("expected a diagnostic for the invalid alias")
	}
	p.Diagnostics = nil
	after, err := json.Marshal(p)
	if err != nil || string(before) != string(after) {
		t.Fatalf("failed installation changed program: %v\nbefore %s\nafter %s", err, before, after)
	}
	if !p.InstallCollectedTypeDeclarations(1, collected) {
		t.Fatalf("installation failed: %#v", p.Diagnostics)
	}
	foo, ok := p.Types.Find(11)
	if !ok || len(foo.Elements) != 1 || foo.Elements[0] != 20 || len(foo.ElementDefaults) != 1 {
		t.Fatalf("wrong default: %#v", foo)
	}
	if !p.Valid() {
		t.Fatalf("invalid program: %s", p.Dump())
	}
}
