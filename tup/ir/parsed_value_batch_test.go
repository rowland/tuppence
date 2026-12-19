package ir

import (
	"reflect"
	"testing"
)

func TestValueBodyBatchScopePositions(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "answer: 42\n", `(pick: answer) = import("lib")
first = fn() _ { pick }
shadow = fn(pick: any) _ { pick }
last = fn() _ { pick }
dangling = fn() _ { missing }
`)
	if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "BODY_UNDEFINED_IDENTIFIER" || len(p.Expressions) != 2 || len(p.Functions) != 4 {
		t.Fatal(p.Dump())
	}
	// Replay on a partial snapshot. A failed reference consumes a scope ID
	// but not its row or expression ID. Later declarations may refer to either
	// a committed parent or the hole left by rollback.
	first, last := p.Expressions[0], p.Expressions[1]
	p.Expressions = nil
	for i := range p.Functions {
		p.Functions[i].BodyReference = 0
	}
	var scopes ScopeTable
	for _, scope := range p.Scopes {
		if scope.Kind != ScopeFunction {
			scopes = append(scopes, scope)
		}
	}
	p.Scopes = scopes[:len(scopes):len(scopes)]
	for i, d := range p.Declarations {
		if d.ID == p.Functions[2].Declaration {
			p.Declarations[i].Scope = first.Scope
		} else if d.ID == p.Functions[3].Declaration {
			p.Declarations[i].Scope = first.Scope + 1
		}
	}
	p.lowerParsedValueBodyReferences([]parsedValueBodyReference{
		{function: 0, name: "pick", origin: first.Origin},
		{function: 1, name: "pick", origin: first.Origin},
		{function: 3, name: "pick", origin: last.Origin},
		{function: 2, name: "pick", origin: last.Origin},
	})
	if len(p.Scopes) != len(scopes)+2 || !reflect.DeepEqual(p.Expressions, ExpressionTable{first, last}) ||
		p.Scopes[len(scopes)+1].Parent != first.Scope || p.Functions[1].BodyReference != 0 {
		t.Fatal(p.Dump())
	}
}
