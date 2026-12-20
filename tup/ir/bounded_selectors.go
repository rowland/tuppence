package ir

import (
	"fmt"

	"github.com/rowland/tuppence/tup/ast"
)

func checkBoundedSelectors(program IndexedProgram, candidate *pendingFunction, selectors []ast.FunctionParameterType, files SourceFileTable, pending TypeTable) *Diagnostic {
	f := candidate.function
	// The parser stores the binder separately, so the selectors index the
	// result followed by the formals, regardless of the binder's position.
	scope := candidate.declaration.Scope
	for i, selector := range selectors {
		selector, isRest, origin := overloadSelectorElement(selector, files)
		diagnose := func(code, message string) *Diagnostic {
			return &Diagnostic{Severity: SeverityError, Code: code, Message: message, Origin: origin}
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
		if isRest != (i > 0 && f.Parameters[i-1].Rest) {
			return diagnose("BOUNDED_SELECTOR_MISMATCH", "overload selector does not match "+slot+" (fixed versus rest)")
		}
		// Compare concrete array selectors against the signature's existing
		// shape. Resolve only the element name; never allocate a selector type.
		if array, ok := selector.(*ast.DynamicArrayType); ok && array != nil && !f.Generic {
			term, found := pending.Find(expected)
			if !found {
				term, found = program.findType(expected)
			}
			inner, named := array.ElementType.(*ast.TypeReference)
			if !named || inner == nil {
				return diagnose("BOUNDED_SELECTOR_UNSUPPORTED", "expected a named array element selector")
			}
			if !found || term.Kind != TypeArray || term.FixedLength {
				return diagnose("BOUNDED_SELECTOR_MISMATCH", "expected a dynamic array for "+slot)
			}
			selector, expected = inner, term.Element
		} else if fallible, ok := selector.(*ast.FallibleType); ok && !f.Generic {
			term, found := pending.Find(expected)
			if !found {
				term, found = program.findType(expected)
			}
			inner, named := fallible.InnerType.(*ast.TypeReference)
			if !found || term.Kind != TypeUnion || !term.ErrorPlaceholder || len(term.Elements) != 1 || !named {
				return diagnose("BOUNDED_SELECTOR_MISMATCH", "expected a fallible named type for "+slot)
			}
			selector = inner
			expected = term.Elements[0]
		}
		selected, diagnostic := program.resolveOverloadSelectorTypeReference(scope, selector, origin)
		if diagnostic != nil {
			if diagnostic.Code == "CALL_SELECTOR_UNSUPPORTED" {
				diagnostic.Code = "BOUNDED_SELECTOR_UNSUPPORTED"
				diagnostic.Message = "expected a named overload selector with at most one module qualifier"
			}
			return diagnostic
		}
		if selected != expected {
			name := overloadSelectorDisplayName(selector)
			return diagnose("BOUNDED_SELECTOR_MISMATCH", fmt.Sprintf("overload selector %q does not match %s", name, slot))
		}
	}
	return nil
}

// resolveOverloadSelectorTypeReference resolves one declaration or call-site
// overload selector AST node to a semantic TypeID at the given scope.
func (p IndexedProgram) resolveOverloadSelectorTypeReference(scope ScopeID, selector ast.FunctionParameterType, origin Origin) (TypeID, *Diagnostic) {
	nodeOrigin := origin
	if selector != nil {
		if o := parsedFunctionOriginNode(selector, nil); o.Valid() {
			nodeOrigin = o
		}
	}
	diagnose := func(code, message string) *Diagnostic {
		d := Diagnostic{Severity: SeverityError, Code: code, Message: message, Origin: nodeOrigin}
		return &d
	}
	ref, ok := selector.(*ast.TypeReference)
	if !ok || ref == nil || ref.TypeIdentifier == nil || len(ref.Identifiers) > 1 || (len(ref.Identifiers) == 1 && ref.Identifiers[0] == nil) {
		return 0, diagnose("CALL_SELECTOR_UNSUPPORTED", "expected a named call-site selector with at most one module qualifier")
	}
	name := ref.TypeIdentifier.Name
	var matches []TypeID
	if len(ref.Identifiers) == 1 {
		qualifier := ref.Identifiers[0].Name
		matches = p.findQualifiedSelectorTypeCandidates(scope, qualifier, name)
		name = qualifier + "." + name
	} else {
		matches = p.findSelectorTypeCandidates(scope, name)
	}
	selected, ok, diagnostic := resolveTypeCandidates(matches, name, nodeOrigin)
	if !ok {
		return 0, &diagnostic
	}
	return selected, nil
}

func overloadSelectorDisplayName(selector ast.FunctionParameterType) string {
	ref, ok := selector.(*ast.TypeReference)
	if !ok || ref == nil || ref.TypeIdentifier == nil {
		return ""
	}
	if len(ref.Identifiers) == 1 && ref.Identifiers[0] != nil {
		return ref.Identifiers[0].Name + "." + ref.TypeIdentifier.Name
	}
	return ref.TypeIdentifier.Name
}

// Declaration selectors resolve type names at their lexical binding site.
// An imported declaration contributes only under the name and scope of its alias.
func (p IndexedProgram) findSelectorTypeCandidates(scope ScopeID, name string) []TypeID {
	var matches []TypeID
	for _, binding := range p.findSelectorTypeBindings(scope, name) {
		matches = append(matches, binding.typ)
	}
	return matches
}

type selectorTypeBinding struct {
	typ         TypeID
	declaration DeclID
	imported    *ImportAlias
}

func (p IndexedProgram) findSelectorTypeBindings(scope ScopeID, name string) []selectorTypeBinding {
	var matches []selectorTypeBinding
	for current := range p.lexicalScopes(scope) {
		for declaration := range p.scopedDecls(current.ID, name) {
			if declaration.Scope == current.ID && declaration.Kind == DeclType && declaration.Name == name {
				for _, typ := range p.appendSelectorTypes(nil, declaration.ID) {
					matches = append(matches, selectorTypeBinding{typ: typ, declaration: declaration.ID})
				}
			}
		}
		aliases := p.namedAliases(current.ID, name)
		for i := range aliases {
			alias := &aliases[i]
			if alias.Scope == current.ID && alias.LocalName == name {
				if alias.Source == ImportAliasSourceSelective {
					if typ, ok := p.selectiveTypeAliasTarget(current, *alias); ok {
						matches = append(matches, selectorTypeBinding{typ: typ, imported: alias})
					}
					continue
				}
				for _, typ := range p.appendSelectorTypes(nil, alias.Declaration) {
					matches = append(matches, selectorTypeBinding{typ: typ, imported: alias})
				}
			}
		}
		if len(matches) != 0 {
			return matches
		}
	}
	return nil
}

func (p IndexedProgram) findQualifiedSelectorTypeCandidates(scope ScopeID, qualifier, name string) []TypeID {
	return p.findExportedModuleTypeCandidates(p.qualifiedImportTarget(scope, qualifier), name)
}

func (p IndexedProgram) findExportedModuleTypeCandidates(module ModuleID, name string) []TypeID {
	var matches []TypeID
	for _, declaration := range p.findExportedModuleTypeDeclarations(module, name) {
		matches = p.appendSelectorTypes(matches, declaration)
	}
	return matches
}

func (p IndexedProgram) findExportedModuleTypeDeclarations(module ModuleID, name string) []DeclID {
	if !module.Valid() {
		return nil
	}
	var matches []DeclID
	for declaration := range p.exportDecls(module, name) {
		if declaration.Kind != DeclType || declaration.Name != name || !declaration.Exported {
			continue
		}
		owner, ok := p.findScope(declaration.Scope)
		if ok && owner.Kind == ScopeModule && owner.Module == module {
			matches = append(matches, declaration.ID)
		}
	}
	return matches
}

func (p IndexedProgram) appendSelectorTypes(matches []TypeID, id DeclID) []TypeID {
	if alias, ok := p.findTypeAlias(id); ok {
		if alias.importRHS().Valid() {
			decl, _ := p.findDeclaration(id)
			if _, ok := p.moduleImportAliasRHS(alias, decl); !ok {
				return matches
			}
		}
		return append(matches, alias.Target)
	}
	for typ := range p.typesForDeclaration(id) {
		if typ.Kind == TypeNominal && typ.Declaration == id {
			matches = append(matches, typ.ID)
		}
	}
	return matches
}
