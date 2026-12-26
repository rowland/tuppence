package ir

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

const entryCore = `Word: type(internal.I64)
Int: Word
@false
Nil: type()`

func entryProgram(t *testing.T, core, main string) IndexedProgram {
	t.Helper()
	target := CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main", PrologPaths: []string{"core"}}
	p, invalid := BuildIndexedProgram([]string{"core.tup", "main.tup"}, target, PrologConfig{Enabled: true})
	if len(invalid) != 0 {
		t.Fatal(invalid)
	}
	parsed := make(map[ModuleID]*ast.Module)
	for _, m := range p.Modules {
		text := map[string]string{"core": core, "main": main}[m.Name]
		mod, err := parse.Module(source.NewSource([]byte(text), m.Name+".tup"), ast.NewModule(m.Name))
		if err != nil {
			t.Fatal(err)
		}
		parsed[m.ID] = mod
	}
	if err := p.CompileParsedModulesWithProlog(parsed, nil); err != nil || !p.Valid() || len(p.Diagnostics) != 0 {
		t.Fatalf("%v: %s", err, p.Dump())
	}
	return p
}

func TestEntryTypes(t *testing.T) {
	p := entryProgram(t, entryCore, `Int = type(internal.I64)
Nil = type()`)
	integer, nilType := p.EntryTypes()
	word, _ := p.ResolveTypeName(ScopeID(p.PrimaryModule), "Word")
	empty, _ := p.ResolveTypeName(ScopeID(p.Prolog.Modules[0]), "Nil")
	for _, name := range []string{"Int", "Nil"} {
		local, found := p.ResolveTypeName(ScopeID(p.PrimaryModule), name)
		if got, ok := p.EntryResult(local); !found || ok || got != 0 {
			t.Errorf("local %s: (%d,%t)", name, got, ok)
		}
	}
	if !integer.Valid() || integer != word || !nilType.Valid() || nilType != empty {
		t.Fatalf("entry types = %d, %d; want %d, %d", integer, nilType, word, empty)
	}
}

func TestEntryTypesIndependent(t *testing.T) {
	for _, tc := range []struct {
		core           string
		integer, empty bool
	}{
		{"Int: type(internal.I32)\nNil: type()", false, true},
		{"Int: type(internal.I64)\nNil: type(internal.I64)", true, false},
		{"Int: type(internal.I64)\nNil: error ()", true, false},
	} {
		p := entryProgram(t, tc.core, "Other = type()")
		integer, empty := p.EntryTypes()
		if integer.Valid() != tc.integer || empty.Valid() != tc.empty {
			t.Errorf("%s: entry types = %d, %d", tc.core, integer, empty)
		}
	}
}

func TestEntryResult(t *testing.T) {
	p := entryProgram(t, entryCore, `Code = Int
Problem = error ()
Other = error ()
Status = Code | Problem
Combined = Other | Status | Code
Done = Problem | Nil
Mixed = Status | Nil
Failures = Problem | Other
Wrong = type(internal.I64)
Bad = Wrong | Problem
single = fn(x: Int) !Int { x }`)
	integer, empty := p.EntryTypes()
	for name, want := range map[string]TypeID{
		"Code": integer, "Status": integer, "Combined": integer, "Nil": empty, "Done": empty,
		"Mixed": 0, "Failures": 0, "Problem": 0, "Wrong": 0, "Bad": 0,
	} {
		id, found := p.ResolveTypeName(ScopeID(p.PrimaryModule), name)
		if !found {
			t.Fatal(name)
		}
		if got, ok := p.EntryResult(id); got != want || ok != want.Valid() {
			t.Errorf("%s: got (%d,%t), want %d", name, got, ok, want)
		}
	}
	f, _ := functionByName(p, "single")
	u, _ := p.findType(f.Result)
	if got, ok := p.EntryResult(f.Result); u.Kind != TypeUnion || len(u.Elements) != 1 || !ok || got != integer {
		t.Errorf("singleton %v: got (%d,%t)", u.Elements, got, ok)
	}
}

func TestEntryResultUnresolved(t *testing.T) {
	p := entryProgram(t, entryCore, `Problem = error (Int)
Status = Int | Problem`)
	integer, _ := p.EntryTypes()
	problem, _ := p.ResolveTypeName(ScopeID(p.PrimaryModule), "Problem")
	status, _ := p.ResolveTypeName(ScopeID(p.PrimaryModule), "Status")
	const (
		open    TypeID = 1001
		anyType TypeID = 1002
		fake    TypeID = 1003
		union   TypeID = 1004
	)
	p.Types = append(p.Types,
		Type{ID: open, Kind: TypeOpenError, Origin: testOrigin()},
		Type{ID: anyType, Kind: TypeAny, Origin: testOrigin()},
		Type{ID: fake, Kind: TypeTuple, Elements: []TypeID{}, IsError: true, Truth: TruthFalse, Origin: testOrigin()},
		Type{ID: union, Kind: TypeUnion, Origin: testOrigin()})
	if got, ok := p.EntryResult(0); ok || got != 0 {
		t.Error("accepted pending result")
	}
	for _, id := range []TypeID{0, open, anyType, fake} {
		p.Types[len(p.Types)-1].Elements = []TypeID{integer, id}
		if got, ok := p.EntryResult(union); ok || got != 0 {
			t.Errorf("accepted member %d", id)
		}
	}
	for j := range p.Types {
		if p.Types[j].ID == problem {
			p.Types[j].Elements = []TypeID{open}
		}
	}
	if got, ok := p.EntryResult(status); ok || got != 0 {
		t.Error("accepted pending error payload")
	}
}
