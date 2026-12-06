package ir

import (
	"fmt"
	"slices"
	"strings"

	"github.com/rowland/tuppence/tup/ast"
)

type parsedSelectiveImport struct {
	path    string
	members []ImportAlias
}

func parsedModuleTypeNames(syntax *ast.Module) map[string]bool {
	names := make(map[string]bool)
	for _, item := range syntax.TopLevelItems {
		var name *ast.TypeIdentifier
		switch item := item.(type) {
		case *ast.TypeDeclaration:
			name = item.LHS.Name
		case *ast.ExportTypeDeclaration:
			name = item.Type.LHS.Name
		case *ast.FunctionTypeDeclaration:
			name = item.Name
		case *ast.ExportFunctionTypeDeclaration:
			name = item.FunctionType.Name
		}
		if name != nil {
			names[name.Name] = true
		}
	}
	return names
}

func collectSelectiveImports(syntax *ast.Module, scope ScopeID, files SourceFileTable) ([]parsedSelectiveImport, []Diagnostic) {
	if syntax == nil {
		return nil, nil
	}
	var lists []parsedSelectiveImport
	var diagnostics []Diagnostic
	for _, item := range syntax.TopLevelItems {
		assignment, ok := item.(*ast.Assignment)
		if !ok {
			continue
		}
		lhs, ok := assignment.Left.(*ast.LabeledAssignmentLHS)
		if !ok {
			continue
		}
		rhs, ok := assignment.Right.(*ast.ImportExpression)
		if !ok || rhs.Path == nil {
			continue
		}
		list := parsedSelectiveImport{path: rhs.Path.StringValue}
		if !assignment.Mut {
			for _, rename := range lhs.Renames {
				member, ok := rename.(*ast.RenameType)
				if !ok || member.Identifier == nil {
					break
				}
				origin := parsedImportOrigin(member.Identifier, files)
				export := member.Identifier.Name
				if member.Original != nil {
					export = member.Original.Name
					origin.Primary.End = uint32(member.Original.End().Offset)
				}
				list.members = append(list.members, ImportAlias{Scope: scope, LocalName: member.Identifier.Name,
					Source: ImportAliasSourceSelective, ExportName: export, ImportPath: list.path, Origin: origin})
			}
		}
		if len(list.members) == 0 || len(list.members) != len(lhs.Renames) {
			diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "SELECTIVE_IMPORT_UNSUPPORTED",
				Message: "selective imports require an immutable list containing only type names; function and value imports are not supported", Origin: parsedImportOrigin(rhs.Path, files)})
			continue
		}
		lists = append(lists, list)
	}
	return lists, diagnostics
}

func (p *IndexedProgram) installSelectiveImports(module ModuleID, lists []parsedSelectiveImport, declaredNames map[string]bool, batch CollectedTypeDeclarations) {
	counts := make(map[string]int)
	for _, list := range lists {
		for _, member := range list.members {
			counts[member.LocalName]++
		}
	}
	for _, list := range lists {
		origin := list.members[0].Origin
		diagnose := func(code, message string, origin Origin) {
			p.Diagnostics = append(p.Diagnostics, Diagnostic{Severity: SeverityError, Code: code, Message: message, Origin: origin, ImportPath: list.path})
		}
		if strings.TrimSpace(list.path) == "" {
			diagnose("IMPORT_PATH_INVALID", "module import path must not be blank", origin)
			continue
		}
		target, resolved := p.Modules.ResolveImport(module, list.path, p.ModuleResolution)
		if !resolved {
			d := NewUnresolvedImportDiagnostic(origin, list.path, p.Modules.ResolveImportCandidates(module, list.path, p.ModuleResolution))
			d.ImportSearchRoots = importSearchRoots(p.ModuleResolution)
			p.Diagnostics = append(p.Diagnostics, d)
			continue
		}
		if target == module {
			diagnose("IMPORT_SELF", fmt.Sprintf("module cannot import itself: %q", list.path), origin)
			continue
		}
		var staged ImportAliasTable
		for _, member := range list.members {
			scope, _ := p.Scopes.Find(member.Scope)
			if counts[member.LocalName] > 1 || declaredNames[member.LocalName] ||
				slices.ContainsFunc(p.Declarations, func(decl Declaration) bool { return decl.Scope == member.Scope && decl.Name == member.LocalName }) ||
				slices.ContainsFunc(p.ImportAliases, func(alias ImportAlias) bool {
					return alias.Scope == member.Scope && alias.LocalName == member.LocalName
				}) {
				diagnose("IMPORT_NAME_DUPLICATE", fmt.Sprintf("selective import name %q already bound in this module", member.LocalName), member.Origin)
				continue
			}
			members := p.findExportedModuleTypeDeclarations(target, member.ExportName)
			if len(members) != 1 {
				diagnose("SELECTIVE_IMPORT_TYPE_NOT_FOUND", fmt.Sprintf("expected one exported type %q in module %q", member.ExportName, list.path), member.Origin)
				continue
			}
			if _, ok := p.selectiveExportTarget(members[0]); !ok {
				diagnose("SELECTIVE_IMPORT_TARGET_UNSUPPORTED", fmt.Sprintf("export %q must be a nominal type, an alias to one, or a declared tuple", member.ExportName), member.Origin)
				continue
			}
			member.Module, member.Declaration = target, members[0]
			if _, ok := p.selectiveTypeAliasTarget(scope, member); !ok {
				diagnose("SELECTIVE_IMPORT_INVALID", "invalid selective import provenance", member.Origin)
				continue
			}
			staged = append(staged, member)
		}
		if len(staged) == len(list.members) && p.checkSelectiveTypeRHS(batch, staged) {
			p.ImportAliases = append(p.ImportAliases, staged...)
		}
	}
}

// Selective imports are not available while lowering module type RHSs. For a
// checked list, explain unresolved uses without masking unrelated diagnostics.
// If publication would shadow a binding already used by a retained RHS, reject
// the whole list rather than changing the meaning of the installed type batch.
func (p *IndexedProgram) checkSelectiveTypeRHS(batch CollectedTypeDeclarations, aliases ImportAliasTable) bool {
	var unresolved []int
	conflict := false
	for _, ref := range batch.References {
		if _, imported := batch.importRHS[ref.ID]; imported || !slices.ContainsFunc(aliases, func(alias ImportAlias) bool { return alias.LocalName == ref.Name }) {
			continue
		}
		if slices.ContainsFunc(p.TypeReferences, func(resolved ResolvedTypeReference) bool {
			return resolved.Reference.ID == ref.ID && resolved.Reference.Scope == ref.Scope
		}) {
			p.Diagnostics = append(p.Diagnostics, Diagnostic{Severity: SeverityError, Code: "SELECTIVE_IMPORT_TYPE_RHS_UNSUPPORTED",
				Message: fmt.Sprintf("selective import %q cannot shadow a name already used in a module type RHS", ref.Name), Origin: ref.Origin})
			conflict = true
			continue
		}
		for i, diagnostic := range p.Diagnostics {
			if (diagnostic.Code == "TYPE_NOT_FOUND" || diagnostic.Code == "TYPE_AMBIGUOUS") && diagnostic.Origin.Primary == ref.Origin.Primary {
				unresolved = append(unresolved, i)
			}
		}
	}
	if conflict {
		return false
	}
	for _, i := range unresolved {
		diagnostic := &p.Diagnostics[i]
		diagnostic.Code = "SELECTIVE_IMPORT_TYPE_RHS_UNSUPPORTED"
		diagnostic.Message = "selective imports cannot yet be used in a module type RHS (" + diagnostic.Message + ")"
	}
	return true
}
