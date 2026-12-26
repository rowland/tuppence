package ir

import (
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
	spelling           string
	definition         Span
	use                Span
	text               string
	computed, negative bool
}

type defaultInput struct {
	member ReferenceExpr
	value  ast.Expression
	source *constantUse
}

func (input defaultInput) literal() (CallArgument, string, bool) {
	if c := input.source; c != nil && c.computed {
		_, _, m, ok := integerLiteralFacts(c.text)
		return CallArgument{Literal: LiteralInteger, LiteralTemplate: true, LiteralNegated: c.negative, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude(m)}, c.text, ok
	}
	return fieldDefaultLiteral(input.value)
}

func (input defaultInput) description() string {
	if input.source != nil {
		return "named parameter default"
	}
	return "integer parameter default"
}
