package ir

import (
	"fmt"
	"slices"
	"strings"
)

// CheckedSwitch evaluates Subject once. Cases and their keys retain source
// order. Else is optional in the grammar but required for an open Int domain.
type CheckedSwitch struct {
	Origin  Span
	Subject CheckedRegion
	Equal   FunctionID
	Truth   TruthPlan
	Cases   []CheckedCase
	Else    *CheckedRegion
	Result  TypeID
	owner   FunctionID
	scope   ScopeID
}

// CheckedCase shares one body across all literal alternatives.
type CheckedCase struct {
	Keys []CheckedRegion
	Body CheckedRegion
}

// SwitchBody returns a detached checked body for an ordinary function or a
// single lexical Int substitution. Callers still check generic requirements
// and use the call plan to supply omitted fixed Int defaults.
func (p IndexedProgram) SwitchBody(id FunctionID, integer TypeID) (*CheckedSwitch, bool) {
	f, ok := p.findFunction(id)
	if !ok || f.selection == nil || integer != f.Result || !p.validSwitchBody(f) {
		return nil, false
	}
	return f.selection.clone(), true
}

func (p IndexedProgram) switchSignature(f Function) bool {
	return p.scalarRegionSignature(f, 0)
}

func (p IndexedProgram) scalarRegionSignature(f Function, collection TypeID) bool {
	if !f.Valid() || f.hasRest() || !p.checkedScalar(f.Result) {
		return false
	}
	bound := false
	for _, param := range f.Parameters {
		if !param.Valid() {
			return false
		}
		if param.Type == f.Result || collection.Valid() && param.Type == collection {
			continue
		}
		t, ok := p.findType(param.Type)
		if !ok || !f.Generic || param.Default.Valid() || len(f.GenericParameters) != 1 || t.Kind != TypeGenericParameter || t.Declaration != f.Declaration || t.Name != f.GenericParameters[0] {
			return false
		}
		bound = true
	}
	return bound == f.Generic
}

func (p IndexedProgram) validSwitchBody(fn Function) bool {
	d, ok := p.findDeclaration(fn.Declaration)
	if !ok || !p.switchSignature(fn) {
		return false
	}
	scope, found := p.functionBodyScope(fn.ID)
	if !found {
		scope = d.Scope
	}
	integer, ok := p.ResolveTypeName(scope, "Int")
	return ok && integer == fn.Result && p.validSelection(fn, fn.selection, scope, fn.Origin.Primary)
}

func (p IndexedProgram) validSelection(fn Function, s *CheckedSwitch, scope ScopeID, parent Span) bool {
	if s == nil || s.owner != fn.ID || s.scope != scope || s.Result != fn.Result || !parent.contains(s.Origin) || parent == s.Origin || s.Origin.Start >= s.Origin.End || len(s.Cases) == 0 || s.Else == nil {
		return false
	}
	equal, truth, ok := p.switchTest(fn, scope)
	if !ok || s.Equal != equal || s.Truth != truth {
		return false
	}
	prev := s.Origin.Start
	ordered := func(r CheckedRegion) bool {
		if !s.Origin.contains(r.Origin) || r.Origin.Start <= prev || r.Origin.End <= r.Origin.Start {
			return false
		}
		prev = r.Origin.End
		if r.Switch != nil {
			return r.Origin == r.Switch.Origin && len(r.Operations) == 0 && r.constructor == 0 && p.validSelection(fn, r.Switch, scope, s.Origin)
		}
		return p.validRegion(fn, scope, r)
	}
	if !ordered(s.Subject) || s.Subject.Origin.Start-s.Origin.Start < uint32(len("switch")) {
		return false
	}
	for _, arm := range s.Cases {
		if len(arm.Keys) == 0 {
			return false
		}
		for _, key := range arm.Keys {
			if len(key.Operations) != 1 || key.Switch != nil || !ordered(key) {
				return false
			}
			a := key.Operations[0].Integer
			if a == nil || a.FoldedSource != "" || a.LiteralNegated || a.IntegerLiteral.Origin.Primary != key.Origin {
				return false
			}
		}
		if !ordered(arm.Body) {
			return false
		}
	}
	return ordered(*s.Else) && s.Origin.End-prev >= 2
}

func (s *CheckedSwitch) clone() *CheckedSwitch {
	if s == nil {
		return nil
	}
	out := *s
	out.Subject = s.Subject.clone()
	out.Cases = slices.Clone(s.Cases)
	for i := range out.Cases {
		arm := &out.Cases[i]
		arm.Keys = slices.Clone(arm.Keys)
		for j, k := range arm.Keys {
			arm.Keys[j] = k.clone()
		}
		arm.Body = arm.Body.clone()
	}
	if s.Else != nil {
		fallback := s.Else.clone()
		out.Else = &fallback
	}
	return &out
}

func (s *CheckedSwitch) dump(out *strings.Builder) {
	fmt.Fprintf(out, "  switch owner=%d scope=%d at=%v result=%d equal=%d truth=%d predicate=%d\n", s.owner, s.scope, s.Origin, s.Result, s.Equal, s.Truth.Mode, s.Truth.Predicate)
	region := func(role string, r CheckedRegion) {
		fmt.Fprintf(out, "    %s at=%v constructor=%d\n", role, r.Origin, r.constructor)
		if r.Switch != nil {
			r.Switch.dump(out)
		} else {
			dumpBodyOperations(out, r.Operations)
		}
	}
	region("subject", s.Subject)
	for _, arm := range s.Cases {
		for _, key := range arm.Keys {
			region("key", key)
		}
		region("body", arm.Body)
	}
	if s.Else != nil {
		region("else", *s.Else)
	}
	out.WriteString("  end switch\n")
}
