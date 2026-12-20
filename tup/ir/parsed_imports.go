package ir

import (
	"fmt"
	"slices"
	"strings"

	"github.com/rowland/tuppence/tup/ast"
)

// ImportPaths finds dependencies even in syntax not lowered into the IR.
func ImportPaths(module *ast.Module) []*ast.StringLiteral {
	var paths []*ast.StringLiteral
	for _, item := range module.TopLevelItems {
		walkParsedSyntax(item, func(n ast.Node) {
			if imp, ok := n.(*ast.ImportExpression); ok && imp.Path != nil {
				paths = append(paths, imp.Path)
			}
		})
	}
	return paths
}

// CollectModuleImports extracts import bindings from parsed top-level assignments
// and resolves them against the indexed module table.
func CollectModuleImports(module *ast.Module, moduleID ModuleID, modules ModuleTable, config ModuleResolutionConfig, files SourceFileTable) ([]ImportBinding, []Diagnostic) {
	if module == nil {
		return nil, nil
	}
	var bindings []ImportBinding
	var diagnostics []Diagnostic
	nameCounts := make(map[string]int)
	privateNames := privateModuleNames(module)
	exportedFunctions := make(map[string]bool)
	for _, item := range module.TopLevelItems {
		if fn, exported := parsedModuleFunction(item); exported && fn != nil && fn.LHS != nil && fn.LHS.Name != nil {
			exportedFunctions[fn.LHS.Name.Name] = true
		}
	}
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
		name := lhs.Identifiers[0].Name
		requested := importExpression.Path.StringValue
		origin := parsedImportOrigin(item, files)
		if !origin.Valid() {
			// The parser does not stamp the assignment wrapper. The binding
			// identifier still identifies the exact source file and site.
			origin = parsedImportOrigin(lhs.Identifiers[0], files)
		}
		nameCounts[name]++
		if nameCounts[name] > 1 {
			diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "IMPORT_NAME_DUPLICATE", Message: fmt.Sprintf("duplicate module import name %q", name), Origin: origin})
		} else if exportedFunctions[name] {
			diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "IMPORT_NAME_DUPLICATE", Message: fmt.Sprintf("module import name %q conflicts with an exported function", name), Origin: origin})
		} else if privateNames[name] {
			diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "IMPORT_NAME_DUPLICATE", Message: fmt.Sprintf("module import name %q conflicts with a private value", name), Origin: origin})
		}
		if strings.TrimSpace(requested) == "" {
			pathOrigin := parsedImportOrigin(importExpression.Path, files)
			if !pathOrigin.Valid() {
				pathOrigin = origin
			}
			diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "IMPORT_PATH_INVALID", Message: "module import path must not be blank", Origin: pathOrigin})
			continue
		}
		target, resolved := modules.ResolveImport(moduleID, requested, config)
		if !resolved {
			diagnostic := NewUnresolvedImportDiagnostic(origin, requested, modules.ResolveImportCandidates(moduleID, requested, config))
			diagnostic.ImportSearchRoots = importSearchRoots(config)
			diagnostics = append(diagnostics, diagnostic)
		} else if target == moduleID {
			diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "IMPORT_SELF", Message: fmt.Sprintf("module cannot import itself: %q", requested), Origin: origin, ImportPath: requested})
			continue
		}
		bindings = append(bindings, ImportBinding{
			ID:        BindingID(len(bindings) + 1),
			LocalName: name,
			Path:      requested,
			Target:    target,
			Origin:    origin,
		})
	}
	// A repeated name has no binding, even if only one path resolved. Keep
	// local declarations rather than installing a conflicting qualifier.
	return slices.DeleteFunc(bindings, func(binding ImportBinding) bool {
		return nameCounts[binding.LocalName] > 1 || exportedFunctions[binding.LocalName] || privateNames[binding.LocalName]
	}), diagnostics
}

func parsedImportOrigin(item ast.Node, files SourceFileTable) Origin {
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
