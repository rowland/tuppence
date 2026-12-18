package ir

import "testing"

func TestQueryBodyOwners(t *testing.T) {
	fn := func(id FunctionID, s Span) Function { return Function{ID: id, Origin: Origin{Primary: s}} }
	p := IndexedProgram{
		Scopes: ScopeTable{
			{ID: 9, Kind: ScopeFunction, Function: 7},
			{ID: 12, Kind: ScopeModule, Function: 7},
			{ID: 3, Kind: ScopeFunction, Function: 8},
			{ID: 2, Kind: ScopeFunction, Function: 8},
		},
		Functions: FunctionTable{
			fn(8, Span{1, 20, 30}), fn(7, Span{1, 0, 100}),
			fn(12, Span{1, 20, 30}), fn(9, Span{1, 20, 40}),
			fn(3, Span{2, 0, 100}), fn(4, Span{3, 10, 50}),
			fn(5, Span{3, 40, 60}), fn(10, Span{1, 21, 26}),
		},
	}
	p.Functions[7].GeneratedConstructor = true
	q := p.Query().program
	for _, id := range []FunctionID{0, 7, 8, 9} {
		got, ok := q.functionBodyScope(id)
		want, found := p.functionBodyScope(id)
		if got != want || ok != found {
			t.Fatalf("scope %d: %d %v want %d %v", id, got, ok, want, found)
		}
	}
	for _, s := range []Span{{1, 21, 25}, {1, 20, 30}, {1, 29, 31}, {1, 30, 30}, {1, 31, 45}, {2, 21, 25}, {3, 41, 44}, {3, 41, 57}, {4, 1, 2}} {
		if got, want := q.templateFunction(s), p.templateFunction(s); got != want {
			t.Fatalf("owner %v: %d want %d", s, got, want)
		}
	}
	// Poison only the raw fallback, not the derived buckets, to catch rescans.
	q.Scopes = append(q.Scopes, Scope{ID: 42, Kind: ScopeFunction, Function: 7})
	q.Functions = append(q.Functions, fn(42, Span{1, 21, 25}))
	if got, ok := q.functionBodyScope(7); !ok || got != 9 {
		t.Error("rescanned scopes")
	}
	if q.templateFunction(Span{1, 21, 25}) != 12 {
		t.Error("rescanned spans")
	}
}

func TestQueryBodyReorderedSpans(t *testing.T) {
	var p IndexedProgram
	for i := uint32(512); i > 0; i-- {
		start := i * 70001
		for _, width := range []uint32{17, 300, 17} {
			p.Functions = append(p.Functions, Function{ID: FunctionID(len(p.Functions) + 1), Origin: Origin{Primary: Span{1, start, start + width}}})
		}
	}
	q := p.Query().program
	if q.index.functionSpans[1] == nil {
		t.Fatal("valid spans fell back to scan")
	}
	for _, f := range p.Functions {
		at := f.Origin.Primary
		if got, want := q.templateFunction(at), p.templateFunction(at); got != want {
			t.Fatalf("%v: got %d want %d", at, got, want)
		}
	}
}

func TestQueryBodyCalls(t *testing.T) {
	p := IndexedProgram{Expressions: ExpressionTable{{ID: 1000000}, {ID: 2}}, Calls: CallTable{{ID: 95, Name: "first"}, {ID: 95, Name: "second"}, {ID: 3}}}
	base := p.Query().program
	for _, name := range []string{"trial", "winner"} {
		trial := base
		for _, id := range []ExprID{1000001, 1000002, 1000008, 1000009, 95} {
			c := CallExpr{ID: id, Name: name, Scope: 1, Origin: Origin{Primary: Span{1, 2, 3}}}
			if !trial.recordCallExpr(c, nil, nil) {
				t.Fatal("record", id)
			}
			raw := trial
			raw.index = nil
			if got, want := trial.nextCallExprID(), raw.nextCallExprID(); got != want {
				t.Fatalf("next %d want %d", got, want)
			}
			for _, lookup := range []ExprID{95, 3, 1000001, 1000002, 1000005, id, raw.nextCallExprID()} {
				got, ok := trial.findCall(lookup)
				want, found := trial.Calls.Find(lookup)
				if ok != found || got.Name != want.Name || got.ID != want.ID {
					t.Fatalf("lookup %d = %q %v want %q %v", lookup, got.Name, ok, want.Name, found)
				}
			}
		}
		if _, ok := base.findCall(1000001); ok || base.nextCallExprID() != 1000001 {
			t.Fatal("trial changed base")
		}
	}
}
