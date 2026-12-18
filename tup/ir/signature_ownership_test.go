package ir

import (
	"reflect"
	"slices"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func signatureSentinel[S ~[]E, E any](t *testing.T, s S, spare int, sentinel E) (S, func()) {
	all := make(S, len(s)+spare)
	copy(all, s)
	for i := len(s); i < len(all); i++ {
		all[i] = sentinel
	}
	want := slices.Clone(all)
	return all[:len(s)], func() {
		t.Helper()
		if !reflect.DeepEqual(all, want) {
			t.Fatalf("shared %T overwritten", s)
		}
	}
}

func TestSignaturePhaseOwnership(t *testing.T) {
	for _, spare := range []int{0, 64} {
		build := func() IndexedProgram {
			return compileTypeAliasFixture(t, "Word = type(internal.I64)\nkeep = fn(x: Word) Word { x }\n")
		}
		p, oracle := build(), build()
		if !p.Valid() || len(p.Functions) != 1 {
			t.Fatal(p.Dump())
		}
		var checkD, checkF, checkR, checkT, checkE, checkS, checkO func()
		p.Functions[0].OverloadSelectors, checkO = signatureSentinel(t, p.Functions[0].OverloadSelectors, spare, TypeID(999))
		p.Functions, checkF = signatureSentinel(t, p.Functions, spare, Function{ID: 999})
		p.Declarations, checkD = signatureSentinel(t, p.Declarations, spare, Declaration{ID: 999})
		p.TypeReferences, checkR = signatureSentinel(t, p.TypeReferences, spare, ResolvedTypeReference{Type: 999})
		p.Types, checkT = signatureSentinel(t, p.Types, spare, Type{ID: 999})
		root := ScopeID(p.Modules[0].ID)
		idx, _ := p.scopeIndex(root)
		p.Scopes[idx].Entries, checkE = signatureSentinel(t, p.Scopes[idx].Entries, spare, ScopeEntry{Name: "sentinel"})
		p.Scopes, checkS = signatureSentinel(t, p.Scopes, spare, Scope{ID: 999})
		old := p
		phase := beginSignaturePhase(&p)
		var bodies, refs []parsedValueBodyReference
		for step, text := range []string{"", "second = fn(x: Word) Word { x }", "bad = fn(x: Word) [2]Word { [x] }", "retry = fn(x: Word) [2]Word { [x,x] }"} {
			m, err := parse.Module(source.NewSource([]byte(text+"\n"), "main.tup"), ast.NewModule("main"))
			if err != nil {
				t.Fatal(err)
			}
			install := func(q *IndexedProgram, s *signaturePhase, b *[]parsedValueBodyReference) (bool, []Diagnostic) {
				return compileParsedModuleFunctionDeclarations(q, m, q.Modules[0].ID, root, q.SourceFiles, nextDeclarationID(q.Declarations), b, nil, numericTuplePreflight(m, q.SourceFiles), nil, s)
			}
			got, ds := install(&p, phase, &bodies)
			want, wd := install(&oracle, nil, &refs)
			fresh := newSignaturePhase(p)
			fresh.families = phase.families
			if got != want || (step > 0 && got != (step != 2)) || !reflect.DeepEqual(ds, wd) || !reflect.DeepEqual(p, oracle) || !reflect.DeepEqual(phase, fresh) || !reflect.DeepEqual(bodies, refs) || !p.Valid() || !old.Valid() {
				t.Fatalf("step %d got %v %v want %v %v\n%s", step, got, ds, want, wd, p.Dump())
			}
			checkD()
			checkF()
			checkR()
			checkT()
			checkE()
			checkS()
			checkO()
		}
	}
}
