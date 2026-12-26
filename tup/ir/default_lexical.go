package ir

import "github.com/rowland/tuppence/tup/ast"

// Each node extends an immutable declaration-site prefix. Module names
// belong to the constant index, never to this chain.
type defaultLexical struct {
	name   string
	rhs    ast.Expression
	before *defaultLexical
}

// A nil RHS on a hit masks outer bindings. Resolve a non-nil initializer
// against before, not the environment of the function using the default.
func (env *defaultLexical) lookup(name string) (rhs ast.Expression, before *defaultLexical, found bool) {
	for ; env != nil; env = env.before {
		if env.name == name {
			return env.rhs, env.before, true
		}
	}
	return nil, nil, false
}

// Only the cursor changes as we scan a body. Children retain their prefix,
// and a write to an existing local cannot turn it into a new constant.
type defaultBody struct {
	env      *defaultLexical
	declared map[string]bool
}

func (b *defaultBody) bind(name string, rhs ast.Expression) {
	if name == "" || name == "_" || b.declared[name] {
		return
	}
	b.declared[name] = true
	b.env = &defaultLexical{name: name, rhs: rhs, before: b.env}
}

func newDefaultBody(outer *defaultLexical, decl *ast.FunctionDeclaration) defaultBody {
	b := defaultBody{env: outer, declared: make(map[string]bool)}
	b.bind("it", nil)
	for _, id := range parsedFunctionGenericParameters(decl.LHS) {
		b.bind(id.Name, nil)
	}
	if bound := decl.LHS.BoundedTypeParameter; bound != nil && bound.Name != nil {
		b.bind(bound.Name.Name, nil)
	}
	if decl.Type != nil {
		for _, param := range decl.Type.Parameters {
			if id := parsedFormalIdentifier(param); id != nil {
				b.bind(id.Name, nil)
			}
		}
	}
	// Local functions form a scope-wide batch, unlike value initializers.
	for _, stmt := range decl.Body.Body.Statements {
		if fn, ok := stmt.(*ast.FunctionDeclaration); ok && fn != nil && fn.LHS != nil && fn.LHS.Name != nil {
			b.bind(fn.LHS.Name.Name, nil)
		}
	}
	return b
}

func (b *defaultBody) observe(stmt ast.Statement) {
	a, _ := stmt.(*ast.Assignment)
	if a == nil {
		return
	}
	if _, name := singleAssignment(a); name != "" && !a.Mut {
		b.bind(name, a.Right)
		return
	}
	// Mask destinations even for unsupported breakouts and local imports.
	mask := func(id *ast.Identifier) {
		if id != nil {
			b.bind(id.Name, nil)
		}
	}
	switch lhs := a.Left.(type) {
	case *ast.OrdinalAssignmentLHS:
		if lhs == nil {
			return
		}
		for _, id := range lhs.Identifiers {
			mask(id)
		}
		if lhs.RestOperator != nil {
			mask(lhs.RestOperator.Identifier)
		}
	case *ast.LabeledAssignmentLHS:
		if lhs == nil {
			return
		}
		for _, field := range lhs.Renames {
			if rename, ok := field.(*ast.RenameIdentifier); ok && rename != nil {
				mask(rename.Identifier)
			}
		}
	}
}
