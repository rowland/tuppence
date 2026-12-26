package ir

import (
	"fmt"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// The index belongs to source collection, not the published IR. Value rows
// are installed after types and signatures, too late for forward defaults.
type constantKey struct {
	module      ModuleID
	owner, name string
}

type constantSource struct {
	rhs      ast.Expression
	exported bool
}

type constantIndex map[constantKey]constantSource

func indexConstants(parsed map[ModuleID]*ast.Module, declared map[ModuleID]map[string]int) constantIndex {
	idx := make(constantIndex)
	for id, mod := range parsed {
		if mod == nil {
			continue
		}
		names := declared[id]
		if names == nil {
			names = parsedModuleDeclaredNames(mod)
		}
		for _, item := range mod.TopLevelItems {
			var a *ast.Assignment
			var qualified *ast.TypeQualifiedDeclaration
			var public bool
			switch v := item.(type) {
			case *ast.Assignment:
				a = v
			case *ast.ExportAssignment:
				a = &v.Assignment
				public = true
			case *ast.TypeQualifiedDeclaration:
				qualified = v
			case *ast.ExportTypeQualifiedDeclaration:
				qualified = v.Declaration
				public = true
			default:
				continue
			}
			k := constantKey{module: id}
			if qualified != nil && qualified.TypeName != nil {
				k.owner = qualified.TypeName.Name
				a, _ = qualified.Declaration.(*ast.Assignment)
			}
			_, k.name = singleAssignment(a)
			if k.name == "" {
				continue
			}
			_, duplicate := idx[k]
			if duplicate || a.Mut || k.owner == "" && names[k.name] != 1 {
				idx[k] = constantSource{}
				continue
			}
			idx[k] = constantSource{a.Right, public}
		}
	}
	return idx
}

// Keep the source of the template separate from the place it is defaulted.
// In particular, neither spelling nor file need be the same.
type constantUse struct {
	spelling   string
	definition Span
	use        Span
	text       string
}

type defaultInput struct {
	member ReferenceExpr
	value  ast.Expression
	source *constantUse
}

// A module-only index cannot establish lexical visibility in nested or
// generic signatures. Keep direct literals and existing enum defaults,
// but never follow an import hidden by a type parameter.
func (idx constantIndex) resolveFormal(p IndexedProgram, scope, root ScopeID, fn Function, node ast.Expression, at Origin) (defaultInput, Diagnostic) {
	if scope == root && !fn.Generic {
		return idx.resolve(p, scope, node, at)
	}
	switch n := node.(type) {
	case *ast.ScopedIdentifier:
		if ref, ok := enumName(n); ok && !slices.Contains(fn.GenericParameters, ref.Qualifier) {
			if e, issue := p.enumDefault(scope, n, at); issue.Code == "" {
				return defaultInput{member: e}, Diagnostic{}
			}
		}
	case *ast.Identifier:
	default:
		return defaultInput{value: node}, Diagnostic{}
	}
	return defaultInput{}, Diagnostic{Severity: SeverityError, Code: "CONSTANT_DEFAULT_SCOPE_UNSUPPORTED", Message: "named literal defaults require a non-generic module-level function", Origin: at}
}

func (idx constantIndex) resolve(p IndexedProgram, scope ScopeID, node ast.Expression, at Origin) (defaultInput, Diagnostic) {
	original := defaultInput{value: node}
	var qualifier, owner, name string
	switch n := node.(type) {
	case *ast.Identifier:
		name = n.Name
	case *ast.ScopedIdentifier:
		if ref, ok := enumName(n); ok {
			qualifier, owner, name = ref.Qualifier, ref.Owner, ref.Member
		} else if len(n.Path) == 2 {
			qualifier, name = n.Path[0].String(), n.Path[1].String()
		}
	default:
		return original, Diagnostic{}
	}
	from := p.scopeModule(scope)
	target := from
	if qualifier != "" {
		target = p.qualifiedImportTarget(scope, qualifier)
	}
	src, found := idx[constantKey{target, owner, name}]
	if owner != "" {
		scoped := node.(*ast.ScopedIdentifier)
		e, issue := p.enumDefault(scope, scoped, at)
		if issue.Code == "" || !found {
			return defaultInput{member: e}, issue
		}
		if qualifier == "" {
			if _, ok := p.moduleScopeTypeDeclaration(ScopeID(from), owner); !ok {
				return defaultInput{}, issue
			}
		} else if len(p.findExportedModuleTypeDeclarations(target, owner)) != 1 {
			return defaultInput{}, issue
		}
	}
	if found && target.Valid() && (from == target || src.exported) {
		if _, text, ok := fieldDefaultLiteral(src.rhs); ok {
			def := parsedFunctionOriginNode(src.rhs, p.SourceFiles).Primary
			module, exists := p.findModule(target)
			if exists && slices.Contains(module.Files, def.File) && def.Valid() && def.End-def.Start == uint32(len(text)) {
				return defaultInput{value: src.rhs, source: &constantUse{node.String(), def, at.Primary, text}}, Diagnostic{}
			}
		}
	}
	return defaultInput{}, Diagnostic{Severity: SeverityError, Code: "CONSTANT_DEFAULT_UNRESOLVED", Message: fmt.Sprintf("%s does not resolve to a visible compile-time constant", node), Origin: at}
}

func (input defaultInput) description() string {
	if input.source != nil {
		return "named parameter default"
	}
	return "integer parameter default"
}
