package ir

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestImportedStringAliasFieldDefault(t *testing.T) {
	p := compileSelectiveImportFixture(t, "zlib", "(String: Count) = import(\"zlib\")\n")
	addImportedLiteralConstructor(t, &p, 100)
	p.Functions[len(p.Functions)-1].Parameters[0].Storage = StorageBytes
	p.Functions[len(p.Functions)-1].Storage = StorageBytes
	if !p.Valid() || len(p.Diagnostics) != 0 {
		t.Fatalf("invalid fixture: %s", p.Dump())
	}
	if got := p.FindTypeCandidates(ScopeID(p.PrimaryModule), "String"); len(got) != 1 || got[0] != 100 {
		t.Fatalf("ordinary lookup did not find imported String: %v", got)
	}
	src := source.NewSource([]byte(`Foo = type(value: "hello")`), "main.tup")
	m, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var decls []*ast.TypeDeclaration
	for _, item := range m.TopLevelItems {
		if d, ok := item.(*ast.TypeDeclaration); ok {
			decls = append(decls, d)
		}
	}
	if !p.InstallCollectedTypeDeclarations(p.PrimaryModule, CollectTypeDeclarations(p.PrimaryModule, ScopeID(p.PrimaryModule), FileID(1), 200, decls)) {
		t.Fatalf("install: %s", p.Dump())
	}
	if len(p.Expressions) != 1 || p.Expressions[0].ResolvedType != 100 || p.Expressions[0].Constructor != FunctionID(1<<27) || p.Expressions[0].LiteralValue != "hello" {
		t.Fatalf("wrong expression: %+v", p.Expressions)
	}
	if !p.Valid() {
		t.Fatalf("invalid result: %s", p.Dump())
	}
}
