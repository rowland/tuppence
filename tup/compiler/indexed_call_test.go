package compiler

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestArrayFunctionCall(t *testing.T) {
	p, d := checkSource(t, `apply = fn(f: []Op, t: Int, x: Word) Word { f[t](x) }
Op = fn(Word) Word`)
	if len(d.Diagnostics) != 0 || !p.Valid() || !strings.Contains(p.Dump(), "indexed_call") {
		t.Fatal(d.Formatted, p.Dump())
	}
}
func TestBracketContexts(t *testing.T) {
	for _, tc := range []struct{ body, code string }{
		{`apply = fn(f: []Op,t: Int,x: Word) Word { (f[t])(x) }`, ""},
		{`Key = type(internal.U64)
apply = fn(f: []Op,t: Key,x: Word) Word { f[t](x) }`, ""},
		{`apply = fn(f: []Op,x: Word) Word { f[0](x) }`, ""},
		{`apply = fn(f: []Op,t: Half,x: Word) Word { f[t](x) }`, "INDEXED_CALL_KEY"},
		{`apply = fn(f: []Word,t: Int,x: Word) Word { f[t](x) }`, "INDEXED_CALL_NOT_CALLABLE"},
		{`apply = fn(f: []Op,t: Int,x: Half) Word { f[t](x) }`, "INDEXED_CALL_ARGUMENTS"},
		{`apply = fn(f: []Op,t: Int,x: Word) Word { f[t]() }`, "INDEXED_CALL_ARGUMENTS"},
	} {
		p, d := checkSource(t, "Op = fn(Word) Word\n"+tc.body)
		if tc.code == "" {
			if len(d.Diagnostics) != 0 || !p.Valid() || !strings.Contains(p.Dump(), "indexed_call") {
				t.Error(tc.body, d.Formatted)
			}
		} else if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code {
			t.Error(tc.body, d.Formatted)
		}
	}
}
func TestContextualSelector(t *testing.T) {
	p, d := checkSource(t, `pick[Word] = fn(x: Word) Word { x }
use[t] = fn(x: t) t { pick[t](x) }`)
	if len(d.Diagnostics) != 0 || !p.Valid() || !strings.Contains(p.Dump(), "deferred_selector") {
		t.Fatal(d.Formatted, p.Dump())
	}
}
func TestBracketResolutionGuards(t *testing.T) {
	for _, tc := range []struct{ src, code string }{
		{`use[t] = fn(x: t) t { missing[t](x) }`, "OVERLOAD_CALL_UNRESOLVED"},
		{`Op = fx(Word) Word
apply = fn(f: []Op,t: Int,x: Word) Word { f[t](x) }`, "INDEXED_CALL_EFFECT"},
		{`Op = fn(Word) Word
apply = fn(f: []Op,t: Int,x: Word) Half { f[t](x) }`, "INDEXED_CALL_RESULT"},
	} {
		_, d := checkSource(t, tc.src)
		if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code {
			t.Errorf("%s: %s %v", tc.code, tc.src, d.Formatted)
		}
	}
}
func TestNestedIndexedCall(t *testing.T) {
	p, d := checkSource(t, `Op = fn(Word) Word
consume = fn(x: Word) Word { x }
apply = fn(f: []Op,t: Int,x: Word) Word { consume(f[t](x)) }`)
	if len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 2 || p.Calls[0].Indexed == nil || p.Calls[1].Arguments[0].Type != p.Calls[0].Indexed.Result {
		t.Fatal(d.Formatted, p.Dump())
	}
}

// Both paths are possible until t is concrete. Only Word matches f's selector.
func TestBracketAmbiguityAtSpecialization(t *testing.T) {
	p, d := checkSource(t, `Op = fn(Word) Word
f[Word] = fn(x: Word) Word { x }
apply[t] = fn(f: []Op,t: Int,x: Word,v: t) Word { f[t](x) }`)
	if len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 1 {
		t.Fatal(d.Formatted, p.Dump())
	}
	for _, name := range []string{"Word", "Half"} {
		id, ok := p.ResolveTypeName(ir.ScopeID(p.PrimaryModule), name)
		if !ok {
			t.Fatal(name)
		}
		c, diag := p.ResolveBracketCall(p.Calls[0], ir.GenericCallBindings{TypeArguments: []ir.TypeID{id}})
		if name == "Word" {
			if diag == nil || diag.Code != "BRACKET_CALL_AMBIGUOUS" {
				t.Fatal(c, diag)
			}
		} else if diag != nil || c.Indexed == nil || c.DeferredOwner.Valid() {
			t.Fatal(c, diag)
		}
	}
}
func TestBoundSelector(t *testing.T) {
	p, d := checkSource(t, `pick[Word] = fn(x: Word) Word { x }
use[t] = fn(x: t) t { pick[t](x) }`)
	if len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 1 {
		t.Fatal(d.Formatted, p.Dump())
	}
	id, _ := p.ResolveTypeName(ir.ScopeID(p.PrimaryModule), "Word")
	c, diag := p.ResolveBracketCall(p.Calls[0], ir.GenericCallBindings{TypeArguments: []ir.TypeID{id}})
	if diag != nil || c.Indexed != nil || c.SelectorTypes[0] != id || c.Arguments[0].Type != id || len(p.FindCallCandidates(c)) != 1 || p.Calls[0].Arguments[0].Type == id {
		t.Fatal(c, diag)
	}
}
func TestUseSiteSpecializesSelector(t *testing.T) {
	for _, name := range []string{"Word", "Half"} {
		p, d := checkSource(t, `pick[Word] = fn(x: Word) Word { x }
use[t] = fn(x: t) t { pick[t](x) }
check = fn(x: `+name+`) `+name+` { use(x) }`)
		if !p.Valid() || name == "Word" && len(d.Diagnostics) != 0 || name == "Half" && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "OVERLOAD_CALL_UNRESOLVED") {
			t.Fatal(name, d.Formatted, p.Dump())
		}
	}
}
func TestIndexedCallSnapshot(t *testing.T) {
	p, d := checkSource(t, `Op = fn(Word) Word
apply = fn(f: []Op,t: Int,x: Word) Word { f[t](x) }
other = fn(f: []Op,t: Int,x: Word) Word { x }`)
	if len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 1 || p.Calls[0].Indexed == nil {
		t.Fatal(d.Formatted, p.Dump())
	}
	c := p.Calls[0].Indexed
	original := *c
	if c.Key != "t" || c.KeyArgument.Type != c.Result || len(p.FindCallCandidates(p.Calls[0])) != 0 {
		t.Fatal(c)
	}
	for label, mutate := range map[string]func(){"owner": func() { c.Owner = p.Functions[1].ID }, "array": func() { c.Array = c.Element }, "element": func() { c.Element = c.Result }, "key": func() { c.KeyArgument.Type = c.Element }, "result": func() { c.Result = c.Array }, "key name": func() { c.Key = "xmissing" }} {
		mutate()
		if p.Valid() {
			t.Error("accepted invalid", label)
		}
		*c = original
	}
}
