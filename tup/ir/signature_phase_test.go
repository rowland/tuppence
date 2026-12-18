package ir

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/tok"
	"reflect"
	"testing"
)

func TestSignaturePhaseRollback(t *testing.T) {
	p, invalid := BuildIndexedProgram([]string{"app.tup", "lib.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "app"}, PrologConfig{})
	if len(invalid) > 0 {
		t.Fatal(invalid)
	}
	oracle := p
	phase := beginSignaturePhase(&p)
	for i, text := range []string{"bad = fn(x: Missing) Missing { x }", "same[t] = fn(x: t) t { x }", "same[t] = fn(x: t) t { x }"} {
		m := p.Modules[max(0, i-1)]
		syntax := ast.NewModule(m.Name)
		tokens, err := tok.Tokenize([]byte(text), m.Name+".tup")
		if err != nil {
			t.Fatal(err)
		}
		f, rest, err := parse.FunctionDeclaration(tokens)
		if err != nil || len(rest) != 1 {
			t.Fatal(rest, err)
		}
		syntax.AddTopLevelItem(f)
		got, ds := compileParsedModuleFunctionDeclarations(&p, syntax, m.ID, ScopeID(m.ID), p.SourceFiles, phase.nextDecl, nil, nil, numericTuplePreflight(syntax, p.SourceFiles), nil, phase)
		want, expected := CompileParsedModuleFunctionDeclarations(&oracle, syntax, m.ID, ScopeID(m.ID), oracle.SourceFiles, nextDeclarationID(oracle.Declarations))
		fresh := newSignaturePhase(p)
		fresh.families = phase.families
		if got != (i != 0) || want != got || !reflect.DeepEqual(ds, expected) || !reflect.DeepEqual(oracle, p) || !reflect.DeepEqual(fresh, phase) || !p.Valid() {
			t.Fatalf("step %d: %v %v %v\n%s", i, got, ds, expected, p.Dump())
		}
	}
}
