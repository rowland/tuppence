package ir

import (
	"fmt"

	"github.com/rowland/tuppence/tup/ast"
)

func checkBoundedSelectors(program IndexedProgram, candidate *pendingFunction, selectors []ast.FunctionParameterType, files SourceFileTable) *Diagnostic {
	f := candidate.function
	// The parser stores the binder separately, so the selectors index the
	// result followed by the formals, regardless of the binder's position.
	for i, selector := range selectors {
		origin := parsedFunctionOriginNode(selector, files)
		diagnose := func(code, message string) *Diagnostic {
			return &Diagnostic{Severity: SeverityError, Code: code, Message: message, Origin: origin}
		}
		ref, ok := selector.(*ast.TypeReference)
		if !ok || ref.TypeIdentifier == nil || len(ref.Identifiers) != 0 {
			return diagnose("BOUNDED_SELECTOR_UNSUPPORTED", "expected an unqualified named overload selector")
		}
		var expected TypeID
		var slot string
		switch {
		case i == 0:
			expected, slot = f.Result, "the explicit result type"
			if !expected.Valid() || f.ResultPending {
				return diagnose("BOUNDED_SELECTOR_UNSUPPORTED", "a return selector requires an explicit result type")
			}
		case i <= len(f.Parameters):
			expected, slot = f.Parameters[i-1].Type, fmt.Sprintf("formal parameter %d", i)
		default:
			return diagnose("BOUNDED_SELECTOR_EXCESS", "overload selector has no corresponding formal parameter")
		}
		name := ref.TypeIdentifier.Name
		selected, ok, diagnostic := resolveTypeCandidates(program.findSelectorTypeCandidates(candidate.declaration.Scope, name), name, origin)
		if !ok {
			return &diagnostic
		}
		if selected != expected {
			return diagnose("BOUNDED_SELECTOR_MISMATCH", fmt.Sprintf("overload selector %q does not match %s", ref.TypeIdentifier.Name, slot))
		}
	}
	return nil
}

// Declaration selectors resolve type names at their lexical binding site.
// An imported declaration contributes only under the name and scope of its alias.
func (p IndexedProgram) findSelectorTypeCandidates(scope ScopeID, name string) []TypeID {
	var matches []TypeID
	add := func(id DeclID) {
		if alias, ok := p.Aliases.Find(id); ok {
			matches = append(matches, alias.Target)
			return
		}
		for _, typ := range p.Types {
			if typ.Kind == TypeNominal && typ.Declaration == id {
				matches = append(matches, typ.ID)
			}
		}
	}
	for current, ok := p.Scopes.Find(scope); ok; current, ok = p.Scopes.Find(current.Parent) {
		for _, declaration := range p.Declarations {
			if declaration.Scope == current.ID && declaration.Kind == DeclType && declaration.Name == name {
				add(declaration.ID)
			}
		}
		for _, alias := range p.ImportAliases {
			if alias.Scope == current.ID && alias.LocalName == name {
				add(alias.Declaration)
			}
		}
		if len(matches) != 0 {
			return matches
		}
	}
	return nil
}
