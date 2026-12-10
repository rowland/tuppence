package ir

import (
	"maps"
	"reflect"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

type scopedParsedFunction struct {
	declaration     *ast.FunctionDeclaration
	scope           ScopeID
	exported        bool
	declarationOnly bool
	invalidBody     bool
}

func parsedModuleFunction(item ast.TopLevelItem) (*ast.FunctionDeclaration, bool) {
	switch item := item.(type) {
	case *ast.FunctionDeclaration:
		return item, false
	case *ast.ExportFunctionDeclaration:
		if item == nil {
			return nil, false
		}
		return item.Function, true
	default:
		return nil, false
	}
}

// Only plain functions reached through other plain functions' direct body
// statements have lexical scopes in this pass. Do not walk expressions here.
func collectScopedParsedFunctions(out []scopedParsedFunction, declaration *ast.FunctionDeclaration, scope ScopeID, addBodyScope func(ScopeID, *ast.FunctionDeclaration) ScopeID) []scopedParsedFunction {
	if declaration == nil || declaration.LHS == nil || declaration.LHS.Name == nil {
		return out
	}
	out = append(out, scopedParsedFunction{declaration: declaration, scope: scope})
	if declaration.Body == nil || declaration.Body.Body == nil {
		return out
	}
	var bodyScope ScopeID
	for _, statement := range declaration.Body.Body.Statements {
		local, ok := statement.(*ast.FunctionDeclaration)
		if !ok || local == nil || local.LHS == nil || local.LHS.Name == nil {
			continue
		}
		if !bodyScope.Valid() {
			bodyScope = addBodyScope(scope, declaration)
		}
		out = collectScopedParsedFunctions(out, local, bodyScope, addBodyScope)
	}
	return out
}

func mixedBoundedSelectors(lhs *ast.FunctionDeclarationLHS) []ast.FunctionParameterType {
	if lhs.BoundedTypeParameter == nil || lhs.ParameterTypes == nil {
		return nil
	}
	return lhs.ParameterTypes.Parameters
}

// walkParsedSyntax visits syntax even in declarations that IR does not lower.
func walkParsedSyntax(root ast.TopLevelItem, visit func(ast.Node)) {
	base := reflect.TypeFor[ast.BaseNode]()
	node := reflect.TypeFor[ast.Node]()
	ownedStruct := func(t reflect.Type) bool {
		return t.Kind() == reflect.Struct && t.PkgPath() == base.PkgPath() && t != base
	}

	seen := make(map[any]bool)
	var walk func(reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Interface:
			if !v.IsNil() && v.Type().Implements(node) {
				walk(v.Elem())
			}
		case reflect.Pointer:
			if v.IsNil() || !ownedStruct(v.Type().Elem()) {
				return
			}
			ptr := v.Interface()
			if seen[ptr] { // Skip shared nodes and guard against cycles in caller-built ASTs.
				return
			}
			seen[ptr] = true
			if syntax, ok := ptr.(ast.Node); ok {
				visit(syntax)
			}
			walk(v.Elem())
		case reflect.Struct:
			// Only exported syntax fields of AST-owned structs, never BaseNode
			// metadata or source storage. Value-embedded declarations count too.
			if ownedStruct(v.Type()) {
				for i := range v.NumField() {
					if v.Type().Field(i).IsExported() {
						walk(v.Field(i))
					}
				}
			}
		case reflect.Slice, reflect.Array:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Map:
			// MetaExpression stores its syntax children by label. Keep the walk
			// deterministic without descending into arbitrary maps.
			if children, ok := v.Interface().(map[string]ast.Node); ok {
				for _, key := range slices.Sorted(maps.Keys(children)) {
					walk(reflect.ValueOf(children[key]))
				}
			}
		}
	}
	walk(reflect.ValueOf(root))
}
