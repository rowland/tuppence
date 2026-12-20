package ir

import (
	"fmt"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

type overloadFamilyKey struct {
	scope ScopeID
	name  string
	owner DeclID
}

func overloadFamilyKeyFor(declaration Declaration) overloadFamilyKey {
	return overloadFamilyKey{scope: declaration.Scope, name: declaration.Name, owner: declaration.OwnerType}
}

func canonicalOverloadSelectors(fn Function) []TypeID {
	if fn.ResultPending || !fn.Result.Valid() {
		return nil
	}
	selectors := make([]TypeID, 0, 1+len(fn.Parameters))
	selectors = append(selectors, fn.Result)
	for _, parameter := range fn.Parameters {
		if !parameter.Type.Valid() {
			return nil
		}
		selectors = append(selectors, parameter.Type)
	}
	return selectors
}

func concreteOverloadSelectorAST(lhs *ast.FunctionDeclarationLHS) []ast.FunctionParameterType {
	if lhs == nil || lhs.ParameterTypes == nil || lhs.BoundedTypeParameter != nil {
		return nil
	}
	if len(parsedFunctionGenericParameters(lhs)) != 0 {
		return nil
	}
	return lhs.ParameterTypes.Parameters
}

func userWrittenOverloadSelectorCount(lhs *ast.FunctionDeclarationLHS) int {
	if lhs == nil {
		return 0
	}
	if lhs.BoundedTypeParameter != nil || len(parsedFunctionGenericParameters(lhs)) != 0 {
		return 0
	}
	return len(concreteOverloadSelectorAST(lhs))
}

func firstSelectorIndexDifference(left, right overloadFamilyMember, arrays map[TypeID]TypeID) int {
	a, b := left.canonical, right.canonical
	limit := len(a)
	if len(b) < limit {
		limit = len(b)
	}
	for i := 0; i < limit; i++ {
		same := a[i] == b[i] || (arrays[a[i]].Valid() && arrays[a[i]] == arrays[b[i]])
		if !same || (left.rest == i+1) != (right.rest == i+1) {
			return i
		}
	}
	if len(a) == len(b) {
		return -1
	}
	return limit
}

func requiredOverloadSelectorPrefix(group []overloadFamilyMember, index int, arrays map[TypeID]TypeID) int {
	canonical := group[index].canonical
	required := 0
	for j, other := range group {
		if j == index {
			continue
		}
		diff := firstSelectorIndexDifference(group[index], other, arrays)
		if diff < 0 {
			return len(canonical) + 1
		}
		// A shorter signature can end at the first difference. Its arity
		// distinguishes it; it has no additional parameter to spell.
		if need := min(diff+1, len(canonical)); need > required {
			required = need
		}
	}
	return required
}

func callMatchesOverloadSelectorPrefix(call CallExpr, function Function) bool {
	if !call.validSelectorRest() {
		return false
	}
	if len(call.SelectorTypes) == 0 {
		return true
	}
	if len(function.OverloadSelectors) < len(call.SelectorTypes) {
		return false
	}
	rest := functionSelectorRest(function)
	if rest > len(call.SelectorTypes) {
		rest = 0
	}
	if call.SelectorRest != rest {
		return false
	}
	for i, selector := range call.SelectorTypes {
		if function.OverloadSelectors[i] != selector {
			return false
		}
	}
	return true
}

type overloadFamilyMember struct {
	candidate   *pendingFunction
	functionIdx int // index in program.Functions when candidate is nil
	canonical   []TypeID
	rest        int
	written     int
	generated   bool
	origin      Origin
	name        string
}

// During the append-only module signature phase, successfully selected
// families in disjoint scopes cannot change. Preloaded functions and extra
// constructors break the prefix (count differs); use the full join then.
type selectorPrefix struct {
	count  int
	scopes map[ScopeID]bool
}

func validateAndAssignPendingOverloadSelectors(existing FunctionTable, reader IndexedProgram, pending []pendingFunction, files SourceFileTable, staged TypeTable) []Diagnostic {
	var diagnostics []Diagnostic
	pendingDecls := make(map[DeclID]bool, len(pending))
	for i := range pending {
		if pending[i].declaration.ID.Valid() {
			pendingDecls[pending[i].declaration.ID] = true
		}
	}
	groups := make(map[overloadFamilyKey][]overloadFamilyMember)
	addMember := func(key overloadFamilyKey, member overloadFamilyMember) {
		groups[key] = append(groups[key], member)
	}
	for i := range pending {
		candidate := &pending[i]
		if !candidate.function.ID.Valid() || candidate.function.ResultPending || candidate.function.Generic {
			continue
		}
		canonical := canonicalOverloadSelectors(candidate.function)
		if canonical == nil {
			continue
		}
		written := userWrittenOverloadSelectorCount(candidate.parsed.LHS)
		key := overloadFamilyKeyFor(candidate.declaration)
		addMember(key, overloadFamilyMember{
			candidate: candidate,
			rest:      functionSelectorRest(candidate.function),
			canonical: canonical,
			written:   written,
			generated: candidate.function.GeneratedConstructor,
			origin:    parsedFunctionOriginNode(candidate.parsed.LHS.Name, files),
			name:      candidate.declaration.Name,
		})
	}
	for i := range existing {
		fn := &existing[i]
		if pendingDecls[fn.Declaration] || fn.Generic || fn.ResultPending {
			continue
		}
		declaration, ok := reader.findDeclaration(fn.Declaration)
		if !ok {
			continue
		}
		canonical := canonicalOverloadSelectors(*fn)
		if canonical == nil {
			continue
		}
		key := overloadFamilyKeyFor(declaration)
		addMember(key, overloadFamilyMember{
			functionIdx: i,
			rest:        functionSelectorRest(*fn),
			canonical:   canonical,
			written:     -1,
			generated:   fn.GeneratedConstructor,
			origin:      fn.Origin,
			name:        declaration.Name,
		})
	}
	assignSelectors := func(member *overloadFamilyMember, selectors []TypeID) {
		if member.candidate != nil {
			member.candidate.function.OverloadSelectors = selectors
			return
		}
		if member.functionIdx >= 0 && member.functionIdx < len(existing) {
			existing[member.functionIdx].OverloadSelectors = selectors
		}
	}
	// Separate signature occurrences of []T can carry different IDs. Compare
	// their element identities for prefix uniqueness, not for publication.
	var arrays map[TypeID]TypeID
	for _, group := range groups {
		if len(group) > 1 && arrays == nil {
			arrays = make(map[TypeID]TypeID)
			for _, table := range []TypeTable{reader.Types, staged} {
				for _, t := range table {
					if t.Kind == TypeArray && !t.FixedLength && !t.Declaration.Valid() {
						arrays[t.ID] = t.Element
					}
				}
			}
		}
		for i := range group {
			item := &group[i]
			if len(group) == 1 {
				assignSelectors(item, slices.Clone(item.canonical))
				continue
			}
			required := requiredOverloadSelectorPrefix(group, i, arrays)
			if required > len(item.canonical) {
				diagnostics = append(diagnostics, Diagnostic{
					Severity: SeverityError, Code: "DUPLICATE_OVERLOAD_SELECTORS",
					Message: fmt.Sprintf("overload %q has the same selector signature as another overload in this scope", item.name),
					Origin:  item.origin,
				})
				continue
			}
			if item.generated || item.written < 0 {
				assignSelectors(item, slices.Clone(item.canonical))
				continue
			}
			if len(group) > 1 && item.written == 0 {
				diagnostics = append(diagnostics, Diagnostic{
					Severity: SeverityError, Code: "OVERLOAD_SELECTORS_REQUIRED",
					Message: fmt.Sprintf("overload %q requires explicit selector types to distinguish it from other overloads", item.name),
					Origin:  item.origin,
				})
				continue
			}
			if item.written < required {
				diagnostics = append(diagnostics, Diagnostic{
					Severity: SeverityError, Code: "OVERLOAD_SELECTORS_INSUFFICIENT",
					Message: fmt.Sprintf("overload %q must include at least %d selector type(s) to disambiguate it from other overloads", item.name, required),
					Origin:  item.origin,
				})
				continue
			}
			assignSelectors(item, slices.Clone(item.canonical))
		}
	}
	return diagnostics
}

func (p *IndexedProgram) assignGeneratedConstructorOverloadSelectors() {
	for i := range p.Functions {
		fn := &p.Functions[i]
		if !fn.GeneratedConstructor || len(fn.OverloadSelectors) != 0 {
			continue
		}
		if canonical := canonicalOverloadSelectors(*fn); canonical != nil {
			fn.OverloadSelectors = canonical
		}
	}
}

func overloadSelectorsMatchCanonical(fn Function) bool {
	if len(fn.OverloadSelectors) == 0 {
		return true
	}
	canonical := canonicalOverloadSelectors(fn)
	return slices.Equal(fn.OverloadSelectors, canonical)
}
