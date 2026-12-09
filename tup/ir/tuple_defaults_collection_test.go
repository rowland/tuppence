package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestCollectTypeDeclarationsPreservesPendingNamedTupleDefault(t *testing.T) {
	src := source.NewSource([]byte("Foo = type(value: 0)"), "test.tup")
	literal := ast.NewDecimalLiteral("0", 0, src, 18, 1)
	member := ast.NewLabeledTupleTypeMember(nil, ast.NewIdentifier("value", src, 12, 5), nil, literal)
	declaration := ast.NewTypeDeclaration(
		ast.NewTypeDeclarationLHS(nil, ast.NewTypeIdentifier("Foo", src, 0, 3), nil),
		ast.NewTypeTuple(ast.NewTupleType([]ast.TupleTypeMemberNode{member})),
	)

	collected := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(1), DeclID(10), []*ast.TypeDeclaration{declaration})
	if len(collected.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %#v", collected.Diagnostics)
	}
	if len(collected.PendingDefaults) != 1 {
		t.Fatalf("pending defaults = %#v, want one record", collected.PendingDefaults)
	}
	pending := collected.PendingDefaults[0]
	if !pending.Valid() || pending.Name != "value" || pending.Element != 0 || pending.Expression != literal {
		t.Fatalf("pending default was not preserved and validated: %#v", pending)
	}
	if pending.StructuredType != TypeID(11) {
		t.Fatalf("pending default structured type = %d, want declaration type 11", pending.StructuredType)
	}
}

func TestInstallCollectedTypeDeclarationsSkipsNestedAnonymousTupleConstructor(t *testing.T) {
	src := source.NewSource([]byte("Foo = type((Word, Word))"), "test.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var declarations []*ast.TypeDeclaration
	for _, item := range module.TopLevelItems {
		if declaration, ok := item.(*ast.TypeDeclaration); ok {
			declarations = append(declarations, declaration)
		}
	}
	collected := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(1), DeclID(10), declarations)
	program := IndexedProgram{
		Modules:      ModuleTable{{ID: ModuleID(1), Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles:  SourceFileTable{{ID: FileID(1), Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Declarations: DeclarationTable{{ID: DeclID(20), Scope: ScopeID(1), Name: "Word", Kind: DeclType, Origin: Origin{Primary: Span{File: FileID(1), Start: 0, End: 25}}}},
		Types:        TypeTable{{ID: TypeID(20), Kind: TypeNominal, Declaration: DeclID(20), HomeModule: ModuleID(1), Name: "Word", Origin: Origin{Primary: Span{File: FileID(1), Start: 0, End: 25}}}},
		Scopes:       ScopeTable{{ID: ScopeID(0x80000001), Module: ModuleID(1), Kind: ScopeProlog, Origin: testOrigin()}, {ID: ScopeID(1), Parent: ScopeID(0x80000001), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Word", Declaration: DeclID(20)}}, Origin: testOrigin()}},
	}
	if !program.InstallCollectedTypeDeclarations(ModuleID(1), collected) {
		t.Fatalf("nested tuple declaration should install atomically: diagnostics=%#v\n%s", program.Diagnostics, program.Dump())
	}
	if !program.Types.Valid() || !program.Declarations.Valid() || !program.Functions.Valid() || !program.Scopes.Valid() {
		t.Fatalf("installed tuple batch must leave valid tables:\n%s", program.Dump())
	}
	outer, ok := program.Types.Find(TypeID(11))
	if !ok || outer.Kind != TypeTuple || !outer.DefaultConstructor.Valid() {
		t.Fatalf("declared outer tuple should have a constructor: %#v", outer)
	}
	inner, ok := program.Types.Find(TypeID(0x60000b01))
	if !ok || inner.Kind != TypeTuple || inner.DefaultConstructor.Valid() {
		t.Fatalf("nested anonymous tuple must not have a constructor: %#v", inner)
	}
	if len(program.Functions) != 1 || program.Functions[0].Declaration != outer.DefaultConstructor {
		t.Fatalf("only the declared tuple constructor should be generated: %#v", program.Functions)
	}
}

func TestInstallCollectedTypeDeclarationsGeneratesConstructorWithoutDefaults(t *testing.T) {
	src := source.NewSource([]byte("Foo = type(value: Word)"), "test.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var declarations []*ast.TypeDeclaration
	for _, item := range module.TopLevelItems {
		if declaration, ok := item.(*ast.TypeDeclaration); ok {
			declarations = append(declarations, declaration)
		}
	}
	collected := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(1), DeclID(10), declarations)
	program := IndexedProgram{
		Modules:     ModuleTable{{ID: ModuleID(1), Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles: SourceFileTable{{ID: FileID(1), Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Declarations: DeclarationTable{
			{ID: DeclID(20), Scope: ScopeID(1), Name: "Word", Kind: DeclType, Origin: testOrigin()},
		},
		Types:  TypeTable{{ID: TypeID(20), Name: "Word", Kind: TypeNominal, Declaration: DeclID(20), HomeModule: ModuleID(1), Origin: testOrigin()}},
		Scopes: ScopeTable{{ID: ScopeID(0x80000001), Module: ModuleID(1), Kind: ScopeProlog, Origin: testOrigin()}, {ID: ScopeID(1), Parent: ScopeID(0x80000001), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Word", Declaration: DeclID(20)}}, Origin: testOrigin()}},
	}
	if !program.InstallCollectedTypeDeclarations(ModuleID(1), collected) {
		t.Fatalf("tuple without defaults should install: diagnostics=%#v", program.Diagnostics)
	}
	foo, ok := program.Types.Find(TypeID(11))
	if !ok || !foo.DefaultConstructor.Valid() || len(foo.ElementDefaults) != 1 || foo.ElementDefaults[0].Valid() {
		t.Fatalf("tuple without defaults did not get a default constructor: %#v", foo)
	}
	constructor, ok := program.functionByDeclaration(foo.DefaultConstructor)
	if !ok || len(constructor.Parameters) != 1 || constructor.Parameters[0].Type != TypeID(20) || constructor.Parameters[0].Default.Valid() {
		t.Fatalf("generated constructor did not preserve required field: %#v", constructor)
	}
	foundConstructorEntry := false
	for _, entry := range program.Scopes[1].Entries {
		if entry.Name == "new" && entry.Declaration == foo.DefaultConstructor {
			foundConstructorEntry = true
			break
		}
	}
	if !foundConstructorEntry {
		t.Fatalf("generated constructor is missing from the owning module scope: %#v", program.Scopes[1].Entries)
	}
}

func addNumericDefaultAlias(program *IndexedProgram, name, target string, id DeclID, targetID TypeID) {
	declOrigin := Origin{Primary: Span{File: 1, Start: 10, End: 20}}
	rhsOrigin := Origin{Primary: Span{File: 1, Start: 15, End: 19}}
	program.Declarations = append(program.Declarations, Declaration{ID: id, Scope: 1, Name: name, Kind: DeclType, Origin: declOrigin})
	program.Aliases = append(program.Aliases, TypeAlias{Declaration: id, Target: targetID, Origin: rhsOrigin})
	program.TypeReferences = append(program.TypeReferences, ResolvedTypeReference{Reference: TypeReference{ID: TypeReferenceID(id), Scope: 1, Name: target, Origin: rhsOrigin}, Type: targetID})
	program.Scopes[1].Entries = append(program.Scopes[1].Entries, ScopeEntry{Name: name, Declaration: id})
}

func TestInstallCollectedTypeDeclarationsLowersConfiguredFloatDefault(t *testing.T) {
	const spelling = "12.345678901234567890123456789e+500"
	src := source.NewSource([]byte("Foo = type(value: "+spelling+")"), "test.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var declarations []*ast.TypeDeclaration
	for _, item := range module.TopLevelItems {
		if declaration, ok := item.(*ast.TypeDeclaration); ok {
			declarations = append(declarations, declaration)
		}
	}
	collected := CollectTypeDeclarations(1, 1, 1, 10, declarations)
	program := IndexedProgram{
		Modules:         ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles:     SourceFileTable{{ID: 1, Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Declarations:    DeclarationTable{{ID: 20, Scope: 1, Name: "Real", Kind: DeclType, Origin: testOrigin()}, {ID: 21, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 20, Origin: testOrigin()}},
		Types:           TypeTable{{ID: 20, Name: "Real", Kind: TypeNominal, Declaration: 20, HomeModule: 1, Origin: testOrigin()}},
		Functions:       FunctionTable{{ID: 1, Declaration: 21, Parameters: []FunctionParameter{{Storage: StorageF32}}, Result: 20, Storage: StorageF32, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:          ScopeTable{{ID: 0x80000001, Module: 1, Kind: ScopeProlog, Origin: testOrigin()}, {ID: 1, Parent: 0x80000001, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Real", Declaration: 20}}, Origin: testOrigin()}},
		LiteralDefaults: LiteralDefaults{Float: 20, FloatConstructor: 1},
	}
	addNumericDefaultAlias(&program, "Float", "Real", 30, 20)
	t.Run("forged collected field type is rejected atomically", func(t *testing.T) {
		forged := collected
		forged.Structured = append([]CollectedStructuredType(nil), collected.Structured...)
		forged.Structured[0].ElementOrder = append([]CollectedStructuredElement(nil), collected.Structured[0].ElementOrder...)
		forged.Structured[0].ElementOrder[0].Type = 22
		candidate := program
		candidate.Types = append(append(TypeTable(nil), program.Types...), Type{ID: 22, Kind: TypeArray, Element: 20, Origin: testOrigin()})
		before := candidate.Dump()
		if candidate.InstallCollectedTypeDeclarations(1, forged) {
			t.Fatal("inconsistent float field type was installed")
		}
		if candidate.Dump() != before {
			t.Fatal("failed installation changed the program")
		}
	})
	missingConstructor := program
	missingConstructor.Functions = nil
	if missingConstructor.InstallCollectedTypeDeclarations(1, collected) || len(missingConstructor.Diagnostics) != 1 || !strings.Contains(missingConstructor.Diagnostics[0].Message, "float") {
		t.Fatalf("unavailable float constructor should report float context: %#v", missingConstructor.Diagnostics)
	}
	if !program.InstallCollectedTypeDeclarations(1, collected) {
		t.Fatalf("float default should install: diagnostics=%#v", program.Diagnostics)
	}
	foo, ok := program.Types.Find(11)
	if !ok || len(foo.Elements) != 1 || foo.Elements[0] != 20 || len(foo.ElementDefaults) != 1 {
		t.Fatalf("wrong contextual field: %#v", foo)
	}
	constructor, ok := program.functionByDeclaration(foo.DefaultConstructor)
	if !ok || len(constructor.Parameters) != 1 || constructor.Parameters[0].Type != 20 || constructor.Parameters[0].Default != foo.ElementDefaults[0] {
		t.Fatalf("wrong constructor: %#v", constructor)
	}
	value, ok := program.Defaults.Find(foo.ElementDefaults[0])
	if !ok {
		t.Fatal("missing default")
	}
	expr, ok := program.Expressions.Find(value.Expression)
	if !ok || expr.Literal != LiteralFloat || expr.LiteralText != spelling || !expr.LiteralTemplate || expr.LiteralApplicability != (IntegerLiteralApplicability{}) || expr.ResolvedType != 20 || expr.Constructor != 1 || expr.Adaptation != AdaptLiteral {
		t.Fatalf("wrong expression: %#v", expr)
	}
	if !program.Valid() {
		t.Fatalf("invalid program:\n%s", program.Dump())
	}
	t.Run("snapshot rejects mismatched literal field type", func(t *testing.T) {
		forged := program
		forged.Types = append(TypeTable(nil), program.Types...)
		forged.Functions = append(FunctionTable(nil), program.Functions...)
		forged.Types = append(forged.Types, Type{ID: 22, Kind: TypeArray, Element: 20, Origin: testOrigin()})
		for i := range forged.Types {
			if forged.Types[i].ID == foo.ID {
				forged.Types[i].Elements = []TypeID{22}
			}
		}
		for i := range forged.Functions {
			if forged.Functions[i].Declaration == foo.DefaultConstructor {
				forged.Functions[i].Parameters = append([]FunctionParameter(nil), forged.Functions[i].Parameters...)
				forged.Functions[i].Parameters[0].Type = 22
			}
		}
		if forged.Valid() {
			t.Fatal("snapshot accepted a field default resolved to a different type")
		}
	})
}

func TestInstallCollectedTypeDeclarationsLowersConfiguredIntegerDefault(t *testing.T) {
	src := source.NewSource([]byte("Foo = type(value: 0)"), "test.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var declarations []*ast.TypeDeclaration
	for _, item := range module.TopLevelItems {
		if declaration, ok := item.(*ast.TypeDeclaration); ok {
			declarations = append(declarations, declaration)
		}
	}
	collected := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(1), DeclID(10), declarations)
	program := IndexedProgram{
		Modules:     ModuleTable{{ID: ModuleID(1), Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles: SourceFileTable{{ID: FileID(1), Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Declarations: DeclarationTable{
			{ID: DeclID(20), Scope: ScopeID(1), Name: "Word", Kind: DeclType, Origin: testOrigin()},
			{ID: DeclID(21), Scope: ScopeID(1), Name: "new", Kind: DeclFunction, OwnerType: 20, Origin: testOrigin()},
		},
		Types:           TypeTable{{ID: TypeID(20), Name: "Word", Kind: TypeNominal, Declaration: DeclID(20), HomeModule: ModuleID(1), Origin: testOrigin()}},
		Functions:       FunctionTable{{ID: FunctionID(1), Declaration: DeclID(21), Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: TypeID(20), Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:          ScopeTable{{ID: ScopeID(0x80000001), Module: ModuleID(1), Kind: ScopeProlog, Origin: testOrigin()}, {ID: ScopeID(1), Parent: ScopeID(0x80000001), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Word", Declaration: DeclID(20)}}, Origin: testOrigin()}},
		LiteralDefaults: LiteralDefaults{Int: TypeID(20), IntConstructor: FunctionID(1)},
	}
	addNumericDefaultAlias(&program, "Int", "Word", 30, 20)
	if !program.InstallCollectedTypeDeclarations(ModuleID(1), collected) {
		t.Fatalf("configured integer default should install: diagnostics=%#v", program.Diagnostics)
	}
	foo, ok := program.Types.Find(TypeID(11))
	if !ok || len(foo.ElementDefaults) != 1 || !foo.DefaultConstructor.Valid() || foo.Elements[0] != TypeID(20) {
		t.Fatalf("configured default did not contextualize Foo: %#v", foo)
	}
	constructor, ok := program.Functions.Find(FunctionID(2))
	if !ok || constructor.Declaration != foo.DefaultConstructor || constructor.Parameters[0].Type != TypeID(20) || !constructor.Parameters[0].Default.Valid() {
		t.Fatalf("generated constructor did not mirror contextual field: %#v", constructor)
	}
	defaultValue, _ := program.Defaults.Find(constructor.Parameters[0].Default)
	expression, ok := program.Expressions.Find(defaultValue.Expression)
	if !ok || expression.Literal != LiteralInteger || expression.ResolvedType != TypeID(20) || expression.Constructor != FunctionID(1) || expression.Adaptation != AdaptLiteral {
		t.Fatalf("default expression did not record ordinary constructor adaptation: %#v", expression)
	}
	if !expression.Valid() || !program.typeVisible(expression.Scope, expression.ResolvedType) {
		t.Fatalf("literal expression cross-check failed: valid=%t visible=%t", expression.Valid(), program.typeVisible(expression.Scope, expression.ResolvedType))
	}
	if dump := program.Dump(); !strings.Contains(dump, `literal_text="0"`) || !strings.Contains(dump, "constructor=1 adaptation=3") {
		t.Fatalf("semantic dump must retain contextual constructor adaptation: %s", dump)
	}
}

func TestInstallCollectedTypeDeclarationsRejectsMalformedGeneratedConstructorAtomically(t *testing.T) {
	src := source.NewSource([]byte("Foo = type(value: Word)"), "test.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var declarations []*ast.TypeDeclaration
	for _, item := range module.TopLevelItems {
		if declaration, ok := item.(*ast.TypeDeclaration); ok {
			declarations = append(declarations, declaration)
		}
	}
	collected := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(1), DeclID(10), declarations)
	if len(collected.Structured) != 1 {
		t.Fatalf("expected one collected structured type: %#v", collected.Structured)
	}
	collected.Structured[0].Origin = Origin{}
	program := IndexedProgram{
		Modules:      ModuleTable{{ID: ModuleID(1), Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles:  SourceFileTable{{ID: FileID(1), Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Declarations: DeclarationTable{{ID: DeclID(20), Scope: ScopeID(1), Name: "Word", Kind: DeclType, Origin: testOrigin()}},
		Types:        TypeTable{{ID: TypeID(20), Name: "Word", Kind: TypeNominal, Declaration: DeclID(20), HomeModule: ModuleID(1), Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: ScopeID(0x80000001), Module: ModuleID(1), Kind: ScopeProlog, Origin: testOrigin()}, {ID: ScopeID(1), Parent: ScopeID(0x80000001), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Word", Declaration: DeclID(20)}}, Origin: testOrigin()}},
	}
	before := program.Dump()
	if program.InstallCollectedTypeDeclarations(ModuleID(1), collected) {
		t.Fatal("malformed generated constructor metadata must be rejected")
	}
	if got := program.Dump(); got != before || len(program.Declarations) != 1 || len(program.Types) != 1 || len(program.Functions) != 0 || len(program.Scopes[1].Entries) != 1 || len(program.Expressions) != 0 || len(program.Defaults) != 0 {
		t.Fatalf("rejected constructor batch partially published:\n%s", got)
	}
}

func TestInstallCollectedTypeDeclarationsRejectsInvalidPreexistingProgramAtomically(t *testing.T) {
	src := source.NewSource([]byte("Foo = type(value: Word)"), "test.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var declarations []*ast.TypeDeclaration
	for _, item := range module.TopLevelItems {
		if declaration, ok := item.(*ast.TypeDeclaration); ok {
			declarations = append(declarations, declaration)
		}
	}
	collected := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(1), DeclID(10), declarations)
	program := IndexedProgram{
		Modules:      ModuleTable{{ID: ModuleID(1), Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles:  SourceFileTable{{ID: FileID(1), Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Declarations: DeclarationTable{{ID: DeclID(0), Scope: ScopeID(1), Name: "invalid", Kind: DeclType, Origin: testOrigin()}, {ID: DeclID(20), Scope: ScopeID(1), Name: "Word", Kind: DeclType, Origin: testOrigin()}},
		Types:        TypeTable{{ID: TypeID(20), Name: "Word", Kind: TypeNominal, Declaration: DeclID(20), HomeModule: ModuleID(1), Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: ScopeID(0x80000001), Module: ModuleID(1), Kind: ScopeProlog, Origin: testOrigin()}, {ID: ScopeID(1), Parent: ScopeID(0x80000001), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Word", Declaration: DeclID(20)}}, Origin: testOrigin()}},
	}
	if program.Valid() {
		t.Fatal("test fixture must start with an invalid preexisting program")
	}
	before := program.Dump()
	if program.InstallCollectedTypeDeclarations(ModuleID(1), collected) {
		t.Fatal("installation must fail when the preexisting program is invalid")
	}
	if got := program.Dump(); got != before || len(program.Declarations) != 2 || len(program.Types) != 1 || len(program.Functions) != 0 || len(program.Scopes[1].Entries) != 1 {
		t.Fatalf("invalid preexisting program published a batch:\n%s", got)
	}
}

func TestInstallCollectedTypeDeclarationsRejectsUnresolvedStructuredReferenceAtomically(t *testing.T) {
	src := source.NewSource([]byte("Foo = type(Missing)"), "test.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var declarations []*ast.TypeDeclaration
	for _, item := range module.TopLevelItems {
		if declaration, ok := item.(*ast.TypeDeclaration); ok {
			declarations = append(declarations, declaration)
		}
	}
	collected := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(1), DeclID(10), declarations)
	program := IndexedProgram{
		Modules:     ModuleTable{{ID: ModuleID(1), Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles: SourceFileTable{{ID: FileID(1), Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Scopes:      ScopeTable{{ID: ScopeID(0x80000001), Module: ModuleID(1), Kind: ScopeProlog, Origin: testOrigin()}, {ID: ScopeID(1), Parent: ScopeID(0x80000001), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Origin: testOrigin()}},
	}
	if program.InstallCollectedTypeDeclarations(ModuleID(1), collected) {
		t.Fatal("unresolved structured references must reject the whole batch")
	}
	if len(program.Declarations) != 0 || len(program.Types) != 0 || len(program.Scopes[1].Entries) != 0 {
		t.Fatalf("unresolved structured reference partially published:\n%s", program.Dump())
	}
	if len(program.Diagnostics) == 0 || program.Diagnostics[0].Code == "" {
		t.Fatalf("unresolved structured reference should report a diagnostic: %#v", program.Diagnostics)
	}
}

func TestInstallCollectedTypeDeclarationsRejectsForgedPendingDefaultOwnership(t *testing.T) {
	for name, forge := range map[string]func(*CollectedPendingDefault){
		"declaration": func(pending *CollectedPendingDefault) { pending.Declaration = DeclID(999) },
		"name":        func(pending *CollectedPendingDefault) { pending.Name = "forged" },
		"element":     func(pending *CollectedPendingDefault) { pending.Element = 1 },
	} {
		t.Run(name, func(t *testing.T) {
			src := source.NewSource([]byte("Foo = type(value: 0)"), "test.tup")
			module, err := parse.Module(src, ast.NewModule("main"))
			if err != nil {
				t.Fatal(err)
			}
			var declarations []*ast.TypeDeclaration
			for _, item := range module.TopLevelItems {
				if declaration, ok := item.(*ast.TypeDeclaration); ok {
					declarations = append(declarations, declaration)
				}
			}
			collected := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(1), DeclID(10), declarations)
			if len(collected.PendingDefaults) != 1 {
				t.Fatalf("expected one pending default: %#v", collected.PendingDefaults)
			}
			forge(&collected.PendingDefaults[0])
			program := IndexedProgram{
				Modules:         ModuleTable{{ID: ModuleID(1), Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
				SourceFiles:     SourceFileTable{{ID: FileID(1), Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
				Declarations:    DeclarationTable{{ID: DeclID(20), Scope: ScopeID(1), Name: "Word", Kind: DeclType, Origin: testOrigin()}, {ID: DeclID(21), Scope: ScopeID(1), Name: "Word", Kind: DeclFunction, Origin: testOrigin()}},
				Types:           TypeTable{{ID: TypeID(20), Name: "Word", Kind: TypeNominal, Declaration: DeclID(20), HomeModule: ModuleID(1), Origin: testOrigin()}},
				Functions:       FunctionTable{{ID: FunctionID(1), Declaration: DeclID(21), Parameters: []FunctionParameter{{Type: TypeID(20)}}, Result: TypeID(20), Effect: EffectPure, Origin: testOrigin()}},
				Scopes:          ScopeTable{{ID: ScopeID(0x80000001), Module: ModuleID(1), Kind: ScopeProlog, Origin: testOrigin()}, {ID: ScopeID(1), Parent: ScopeID(0x80000001), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Word", Declaration: DeclID(20)}}, Origin: testOrigin()}},
				LiteralDefaults: LiteralDefaults{Int: TypeID(20), IntConstructor: FunctionID(1)},
			}
			addNumericDefaultAlias(&program, "Int", "Word", 30, 20)
			before := program.Dump()
			if program.InstallCollectedTypeDeclarations(ModuleID(1), collected) {
				t.Fatal("forged pending ownership must be rejected")
			}
			if got := program.Dump(); got != before || len(program.Types) != 1 || len(program.Declarations) != 3 || len(program.Functions) != 1 || len(program.Expressions) != 0 || len(program.Defaults) != 0 || len(program.Scopes[1].Entries) != 2 {
				t.Fatalf("forged pending default partially published:\n%s", got)
			}
		})
	}
}

func TestInstallCollectedTypeDeclarationsRejectsDuplicatePendingDefaultsAtomically(t *testing.T) {
	src := source.NewSource([]byte("Foo = type(value: 0)"), "test.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var declarations []*ast.TypeDeclaration
	for _, item := range module.TopLevelItems {
		if declaration, ok := item.(*ast.TypeDeclaration); ok {
			declarations = append(declarations, declaration)
		}
	}
	collected := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(1), DeclID(10), declarations)
	if len(collected.PendingDefaults) != 1 {
		t.Fatalf("expected one collected pending default: %#v", collected.PendingDefaults)
	}
	collected.PendingDefaults = append(collected.PendingDefaults, collected.PendingDefaults[0])
	program := IndexedProgram{
		Modules:         ModuleTable{{ID: ModuleID(1), Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles:     SourceFileTable{{ID: FileID(1), Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Declarations:    DeclarationTable{{ID: DeclID(20), Scope: ScopeID(1), Name: "Word", Kind: DeclType, Origin: testOrigin()}, {ID: DeclID(21), Scope: ScopeID(1), Name: "Word", Kind: DeclFunction, Origin: testOrigin()}},
		Types:           TypeTable{{ID: TypeID(20), Name: "Word", Kind: TypeNominal, Declaration: DeclID(20), HomeModule: ModuleID(1), Origin: testOrigin()}},
		Functions:       FunctionTable{{ID: FunctionID(1), Declaration: DeclID(21), Parameters: []FunctionParameter{{Type: TypeID(20)}}, Result: TypeID(20), Effect: EffectPure, Origin: testOrigin()}},
		Scopes:          ScopeTable{{ID: ScopeID(0x80000001), Module: ModuleID(1), Kind: ScopeProlog, Origin: testOrigin()}, {ID: ScopeID(1), Parent: ScopeID(0x80000001), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Word", Declaration: DeclID(20)}}, Origin: testOrigin()}},
		LiteralDefaults: LiteralDefaults{Int: TypeID(20), IntConstructor: FunctionID(1)},
	}
	addNumericDefaultAlias(&program, "Int", "Word", 30, 20)
	before := program.Dump()
	if program.InstallCollectedTypeDeclarations(ModuleID(1), collected) {
		t.Fatal("duplicate pending defaults must be rejected")
	}
	if got := program.Dump(); got != before || len(program.Declarations) != 3 || len(program.Types) != 1 || len(program.Functions) != 1 || len(program.Scopes[1].Entries) != 2 || len(program.Expressions) != 0 || len(program.Defaults) != 0 {
		t.Fatalf("duplicate pending defaults partially published:\n%s", got)
	}
}
