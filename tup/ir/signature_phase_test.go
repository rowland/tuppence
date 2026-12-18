package ir

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/tok"
	"reflect"
	"testing"
)

func TestSignatureTypePositions(t *testing.T) {
	const high TypeID = 0x73000000
	p := IndexedProgram{Types: TypeTable{{ID: high, Name: "first"}, {ID: 2}, {ID: high, Name: "duplicate"}, {ID: 0}}}
	s := newSignaturePhase(p)
	check := func(q IndexedProgram) {
		t.Helper()
		q.builderRows = &s.rows
		for _, id := range []TypeID{0, 1, 2, high, high + 1, high + 2} {
			got, ok := q.findType(id)
			want, found := q.Types.Find(id)
			if ok != found || !reflect.DeepEqual(got, want) {
				t.Fatal(id, got, want)
			}
		}
	}
	check(p)
	trial := p
	trial.Types = append(trial.Types, Type{ID: high + 1, Name: "rejected"})
	check(trial)
	check(p)
	id := signatureTypeIDs(s.rows.types)()
	if id != high+1 {
		t.Fatal(id)
	}
	winner := p
	winner.Types = append(winner.Types, Type{ID: id, Name: "accepted"}, Type{ID: 2, Name: "later"})
	s.extend(p, winner)
	check(winner)
	if signatureTypeIDs(s.rows.types)() != high+2 {
		t.Fatal(s.rows.types)
	}
	delete(s.rows.types, high)
	winner.builderRows = &s.rows
	if _, ok := winner.findType(high); ok {
		t.Fatal("scanned committed prefix on miss")
	}
}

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
