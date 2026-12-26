package compiler

import (
	"reflect"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/ir"
	"github.com/rowland/tuppence/tup/parse"
)

// Only LowerExecutable accepts caller-owned inputs. Compile never needs this
// replay. Valid checks internal consistency, not agreement with the mutable
// graph. Only main has a source digest. Until helpers and imports carry their
// own provenance, replay the frontend on the in-memory sources as a check,
// never as a replacement for any supplied operation, plan or diagnostic.
func executableSourceMatches(p ir.IndexedProgram, g *Graph) bool {
	if len(g.Order) != len(p.Modules) || len(g.Modules) != len(g.Order) {
		return false
	}
	fresh := Graph{target: g.target, Order: g.Order, Modules: make(map[string]*ast.Module)}
	for _, path := range g.Order {
		m := g.Modules[path]
		if m == nil || fresh.Modules[path] != nil {
			return false
		}
		parsed := ast.NewModule(m.Name)
		for _, src := range m.Sources {
			if src == nil {
				return false
			}
			parsed.AddSource(src)
			if _, err := parse.Module(src, parsed); err != nil {
				return false
			}
		}
		if !reflect.DeepEqual(parsed, m) {
			return false
		}
		fresh.Modules[path] = parsed
	}
	checked, _, err := fresh.Check()
	if err != nil || len(p.Calls) != len(checked.Calls) {
		return false
	}
	// Compare calls by identity, not by collection order. Do not reorder the
	// caller's tables (or use either ordering to schedule instructions).
	calls := make(map[ir.ExprID]ir.CallExpr, len(p.Calls))
	for _, call := range p.Calls {
		calls[call.ID] = call
	}
	for _, call := range checked.Calls {
		if !reflect.DeepEqual(calls[call.ID], call) {
			return false
		}
	}
	p.Calls, checked.Calls = nil, nil
	return reflect.DeepEqual(p, checked)
}

func (l *executableLowerer) coversPrimary(module *ast.Module) bool {
	contracts := ir.ModuleContractNames(module)
	for _, item := range module.TopLevelItems {
		if bind, ok := item.(*ast.Assignment); ok && !bind.Mut {
			if _, ok := bind.Right.(*ast.ImportExpression); ok {
				continue
			}
		}
		// These type declarations have no initialization to emit.
		alias, _ := item.(*ast.TypeDeclaration)
		if exp, ok := item.(*ast.ExportTypeDeclaration); ok {
			alias = &exp.Type
		}
		if alias != nil {
			if alias.LHS != nil && alias.LHS.Name != nil && contracts[alias.LHS.Name.Name] {
				continue
			}
			switch alias.RHS.(type) {
			case *ast.ErrorTuple, *ast.TypeReference, *ast.UnionType:
				continue
			}
		}
		node, _ := moduleFunction(item)
		if !l.emitted[node] && !l.uninstantiatedTemplate(node) {
			return false
		}
	}
	return true
}

// A generic declaration has no runtime definition of its own. Every
// reachable specialization must still lower successfully before coverage.
func (l *executableLowerer) uninstantiatedTemplate(node *ast.FunctionDeclaration) bool {
	if node == nil {
		return false
	}
	for i := range l.p.Functions {
		fn := &l.p.Functions[i]
		if fn.Generic && nodeOriginMatches(l.p, node, fn.Origin) && l.providerDeclaration(*fn) == node {
			return true
		}
	}
	return false
}
