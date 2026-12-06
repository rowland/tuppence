package ir

import (
	"fmt"
	"slices"
	"strings"

	"github.com/rowland/tuppence/tup/ast"
)

type parsedFunctionBodyScope struct {
	index int
	owner *ast.FunctionDeclaration
}

// stageParsedLocalAliases populates freshly created function body scopes only.
// Collect all identities first so an unresolved local alias shadows outer names
// even before its target is known.
func (p *IndexedProgram) stageParsedLocalAliases(bodies []parsedFunctionBodyScope, files SourceFileTable, nextDecl *DeclID, nextRef func() TypeReferenceID) []Diagnostic {
	type pendingAlias struct {
		declaration DeclID
		ResolvedTypeReference
		visiting, done bool
	}
	var diagnostics []Diagnostic
	var aliases []pendingAlias
	byDeclaration := make(map[DeclID]int)
	for _, body := range bodies {
		scope := &p.Scopes[body.index]
		for _, statement := range body.owner.Body.Body.Statements {
			decl, ok := statement.(*ast.TypeDeclaration)
			if !ok || decl == nil || decl.LHS == nil || decl.LHS.Name == nil {
				continue
			}
			name := decl.LHS.Name
			origin := parsedFunctionOriginNode(name, files)
			rhs, direct := decl.RHS.(*ast.TypeReference)
			imported, inline := decl.RHS.(*ast.InlineImportTypeReference)
			validDirect := direct && rhs != nil && rhs.TypeIdentifier != nil && (len(rhs.Identifiers) == 0 || (len(rhs.Identifiers) == 1 && rhs.Identifiers[0] != nil))
			validInline := inline && imported != nil && imported.Import != nil && imported.Import.Path != nil && imported.Member != nil
			if decl.LHS.TypeParameters != nil || (!validDirect && !validInline) {
				diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "LOCAL_TYPE_DECLARATION_UNSUPPORTED",
					Message: fmt.Sprintf("local type declaration %q must be a direct alias through a name, named module import, or inline module import", name.Name), Origin: origin})
				continue
			}
			if slices.ContainsFunc(scope.Entries, func(entry ScopeEntry) bool { return entry.Name == name.Name }) {
				diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "DUPLICATE_TYPE_DECLARATION",
					Message: fmt.Sprintf("local type %q is already declared in this scope", name.Name), Origin: origin})
				continue
			}
			identity, entry := parsedTypeDeclarationIdentity(decl, scope.ID, origin.Primary.File, *nextDecl)
			entry.Offset = origin.Primary.Start
			var resolved ResolvedTypeReference
			if validInline {
				refOrigin := parsedFunctionOriginNode(imported, files)
				path := imported.Import.Path.StringValue
				module, diagnostic := p.resolveInlineAliasImport(scope.Module, path, refOrigin)
				if !module.Valid() {
					diagnostics = append(diagnostics, diagnostic)
					continue
				}
				resolved = ResolvedTypeReference{Reference: TypeReference{ID: nextRef(), Scope: scope.ID, Name: imported.Member.Name, Origin: refOrigin},
					ImportPath: path, ImportModule: module}
			} else {
				resolved.Reference = NewTypeReferenceFromAST(nextRef(), scope.ID, origin.Primary.File, rhs)
				if len(rhs.Identifiers) == 1 {
					resolved.Qualifier = rhs.Identifiers[0].Name
					resolved.Reference.Name = rhs.TypeIdentifier.Name
				}
			}
			identity.Origin.Primary.End = resolved.Reference.Origin.Primary.End
			*nextDecl = identity.ID + 1
			p.Declarations = append(p.Declarations, identity)
			scope.Entries = append(scope.Entries, entry)
			byDeclaration[identity.ID] = len(aliases)
			aliases = append(aliases, pendingAlias{declaration: identity.ID, ResolvedTypeReference: resolved})
		}
	}
	if len(diagnostics) != 0 {
		return diagnostics
	}

	var resolve func(int) TypeID
	resolve = func(i int) TypeID {
		alias := &aliases[i]
		if alias.done {
			return alias.Type
		}
		alias.visiting = true
		ref := alias.Reference
		target, local := 0, false
		if !alias.moduleAliasRHS() {
			target, local = byDeclaration[p.findFunctionScopedTypeDeclaration(ref.Scope, ref.Name)]
		}
		if local {
			if aliases[target].visiting {
				diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "TYPE_ALIAS_CYCLE",
					Message: fmt.Sprintf("local type alias %q depends on itself", ref.Name), Origin: ref.Origin})
			} else {
				alias.Type = resolve(target)
			}
		} else {
			name := ref.Name
			var candidates []TypeID
			switch {
			case alias.ImportModule.Valid():
				name = fmt.Sprintf("import(%q).%s", alias.ImportPath, name)
				candidates = p.findExportedModuleTypeCandidates(alias.ImportModule, ref.Name)
			case alias.Qualifier != "":
				name = alias.Qualifier + "." + name
				candidates = p.findQualifiedSelectorTypeCandidates(ref.Scope, alias.Qualifier, ref.Name)
			default:
				candidates = p.findSelectorTypeCandidates(ref.Scope, ref.Name)
			}
			id, ok, diagnostic := resolveTypeCandidates(candidates, name, ref.Origin)
			if !ok {
				diagnostics = append(diagnostics, diagnostic)
			} else if typ, found := p.Types.Find(id); !found || typ.Kind != TypeNominal {
				// Structured alias targets lack the nominal owner that the
				// current snapshot requires for a direct alias.
				diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "LOCAL_TYPE_ALIAS_TARGET_UNSUPPORTED",
					Message: fmt.Sprintf("local type alias target %q must resolve to a nominal type", name), Origin: ref.Origin})
			} else {
				alias.Type = id
			}
		}
		alias.visiting = false
		alias.done = true
		return alias.Type
	}
	for i := range aliases {
		resolve(i)
	}
	if len(diagnostics) != 0 {
		return diagnostics
	}
	firstAlias := len(p.Aliases)
	for _, alias := range aliases {
		p.Aliases = append(p.Aliases, TypeAlias{Declaration: alias.declaration, Target: alias.Type, Origin: alias.Reference.Origin})
		p.TypeReferences = append(p.TypeReferences, alias.ResolvedTypeReference)
	}
	for _, alias := range p.Aliases[firstAlias:] {
		decl, _ := p.Declarations.Find(alias.Declaration)
		scope, _ := p.Scopes.Find(decl.Scope)
		target, _ := p.Types.Find(alias.Target)
		if _, ok := p.localAliasDependency(alias, decl, scope, target); !ok {
			diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "LOCAL_TYPE_ALIAS_TARGET_UNSUPPORTED",
				Message: fmt.Sprintf("local type alias %q has no provable RHS type binding", decl.Name), Origin: alias.Origin})
		}
	}
	return diagnostics
}

func (p IndexedProgram) resolveInlineAliasImport(from ModuleID, path string, origin Origin) (ModuleID, Diagnostic) {
	if strings.TrimSpace(path) == "" {
		return 0, Diagnostic{Severity: SeverityError, Code: "IMPORT_PATH_INVALID", Message: "module import path must not be blank", Origin: origin}
	}
	module, ok := p.Modules.ResolveImport(from, path, p.ModuleResolution)
	if !ok {
		diagnostic := NewUnresolvedImportDiagnostic(origin, path, p.Modules.ResolveImportCandidates(from, path, p.ModuleResolution))
		diagnostic.ImportSearchRoots = importSearchRoots(p.ModuleResolution)
		return 0, diagnostic
	}
	if module == from {
		return 0, Diagnostic{Severity: SeverityError, Code: "IMPORT_SELF", Message: fmt.Sprintf("module cannot import itself: %q", path), Origin: origin, ImportPath: path}
	}
	return module, Diagnostic{}
}
