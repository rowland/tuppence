package ir

import "github.com/rowland/tuppence/tup/ast"

// Share extra inference roots and terminal transfers with body collection.
func (s transferSyntax) sequentialExit(stmts []ast.Statement, tail ast.Expression) (argumentTransfer, bool) {
	// Only a direct read of the one immutable call binding forwards it.
	if len(stmts) == 1 {
		if name, rhs := immutableBinding(stmts[0]); name != nil {
			_, ok := s.argumentCall(rhs)
			return argumentTransfer{}, ok && name.Name == parsedBareName(tail)
		}
	}
	for _, stmt := range stmts {
		e, ok := stmt.(ast.Expression)
		if !ok {
			return argumentTransfer{}, false
		}
		if tr, ok := e.(*ast.TryExpression); ok {
			if tr == nil {
				return argumentTransfer{}, false
			}
			e = tr.Expression
		}
		if _, ok := s.argumentCall(e); !ok {
			return argumentTransfer{}, false
		}
	}
	// A call prefix can precede a single terminal try, not a fallback.
	if ops, propagate := s.transferOperands(tail); propagate && len(ops) == 1 {
		if _, ok := s.argumentCall(ops[0]); ok {
			return argumentTransfer{ops, propagate}, true
		}
	}
	if _, ok := s.argumentCall(tail); ok {
		return argumentTransfer{}, true
	}
	return argumentTransfer{}, signedInteger(tail) || parsedBareName(tail) != ""
}

func (p IndexedProgram) hasSuccess(id TypeID) bool {
	u, _ := p.findType(id)
	return p.FalliblePayload(u).Valid()
}

func (p IndexedProgram) unionResult(id TypeID) bool {
	u, _ := p.findType(id)
	return u.Kind == TypeUnion && !p.isArrayUnion(id)
}

// Non-scalar call reads can carry a fallible result or its concrete tag.
func (p IndexedProgram) forwardableResult(id TypeID) bool {
	if p.unionResult(id) {
		return p.hasSuccess(id)
	}
	t, ok := p.findType(id)
	if !ok || t.Kind != TypeTuple {
		return false
	}
	_, nilType := p.EntryTypes()
	return id == nilType || t.IsError
}

func (p IndexedProgram) acceptsResult(expected, actual TypeID) bool {
	if expected == actual {
		return true
	}
	if !p.unionResult(expected) || !actual.Valid() {
		return false
	}
	got, _ := p.admitReturn(expected, actual, Origin{})
	return got.Valid()
}

// A reference to a canonical empty construction has no runtime operands.
func (op BodyOperation) emptyRead() bool {
	return op.Call == 0 && len(op.Uses) == 1 && op.Uses[0].Parameter == 0 && op.Uses[0].Definition == 0 && op.Uses[0].Name != ""
}

func (p IndexedProgram) emptyValue(scope ScopeID, name string) TypeID {
	if name == "" {
		return 0
	}
	id, ok := p.ResolveValueReference(scope, name)
	if !ok {
		return 0
	}
	d, _ := p.findDeclaration(id)
	if e := d.EmptyConstructor; e != nil {
		return e.Result
	}
	return 0
}

func (p IndexedProgram) emptyReadType(scope ScopeID, fn Function, env templateEnvironment, name string) TypeID {
	if _, local := env[name]; local || name == "" || namedParameterIndex(fn.Parameters, name) >= 0 {
		return 0
	}
	return p.emptyValue(scope, name)
}

func (r bodyReads) sequentialValue(expr ast.Expression) TypeID {
	if name := parsedBareName(expr); name != "" {
		return r.p.emptyReadType(r.scope, *r.fn, r.env, name)
	}
	if signedInteger(expr) {
		if arg, ok := r.p.parsedCallArgumentFromExpression(r.scope, r.fn.Origin, expr, r.fn.ID); ok {
			t, ok := r.p.defaultLiteralType(r.scope, arg)
			if !ok {
				return 0
			}
			// Do not close an error set from an unrepresentable literal.
			trial := r.p.constructorProbe()
			trial.ensureStorageConstructor(t)
			if _, _, ok := trial.literalConstructor(r.scope, t, arg); ok {
				return t
			}
		}
	}
	return 0
}
