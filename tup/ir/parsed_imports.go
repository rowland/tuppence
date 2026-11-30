package ir

import "github.com/rowland/tuppence/tup/ast"

// CollectModuleImports extracts import bindings from parsed top-level assignments
// and resolves them against the indexed module table.
func CollectModuleImports(module *ast.Module, moduleID ModuleID, modules ModuleTable, config ModuleResolutionConfig, files SourceFileTable) ([]ImportBinding, []Diagnostic) {
	if module == nil {
		return nil, nil
	}
	var bindings []ImportBinding
	var diagnostics []Diagnostic
	for _, item := range module.TopLevelItems {
		assignment, ok := item.(*ast.Assignment)
		if !ok {
			continue
		}
		lhs, ok := assignment.Left.(*ast.OrdinalAssignmentLHS)
		if !ok || len(lhs.Identifiers) != 1 || lhs.Identifiers[0] == nil {
			continue
		}
		importExpression, ok := assignment.Right.(*ast.ImportExpression)
		if !ok || importExpression.Path == nil {
			continue
		}
		requested := importExpression.Path.Value
		origin := parsedImportOrigin(item, files)
		target, resolved := modules.ResolveImport(moduleID, requested, config)
		if !resolved {
			diagnostic := NewUnresolvedImportDiagnostic(origin, requested, modules.ResolveImportCandidates(moduleID, requested, config))
			diagnostic.ImportSearchRoots = importSearchRoots(config)
			diagnostics = append(diagnostics, diagnostic)
		}
		bindings = append(bindings, ImportBinding{
			LocalName: lhs.Identifiers[0].Name,
			Path:      requested,
			Target:    target,
			Origin:    origin,
		})
	}
	return bindings, diagnostics
}

func parsedImportOrigin(item ast.TopLevelItem, files SourceFileTable) Origin {
	file := FileID(0)
	if item != nil {
		filename := item.Pos().Filename
		for _, candidate := range files {
			if candidate.Path == filename {
				file = candidate.ID
				break
			}
		}
	}
	start := item.Pos().Offset
	end := item.End().Offset
	return Origin{Primary: Span{File: file, Start: uint32(start), End: uint32(end)}}
}

func importSearchRoots(config ModuleResolutionConfig) []string {
	roots := append([]string(nil), config.SearchPaths...)
	if config.ProgramRoot != "" {
		roots = append([]string{config.ProgramRoot}, roots...)
	}
	return roots
}
