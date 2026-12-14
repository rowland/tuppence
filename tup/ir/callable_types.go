package ir

import "github.com/rowland/tuppence/tup/ast"

// A signature describes a value, not a callable declaration or a specific closure.
type CallableSignature struct {
	Parameters []FunctionParameter
	Result     TypeID
	Effect     EffectKind
}

func namedFunctionType(item ast.Node) (*ast.FunctionTypeDeclaration, bool) {
	switch n := item.(type) {
	case *ast.FunctionTypeDeclaration:
		return n, false
	case *ast.ExportFunctionTypeDeclaration:
		return n.FunctionType, true
	}
	return nil, false
}

func (p *IndexedProgram) resolveCallableTypes(parsed map[ModuleID]*ast.Module) {
	for _, m := range p.Modules {
		syntax := parsed[m.ID]
		if syntax == nil {
			continue
		}
		for _, item := range syntax.TopLevelItems {
			fn, _ := namedFunctionType(item)
			if fn == nil || fn.Name == nil {
				continue
			}
			scope := ScopeID(m.ID)
			id, ok := p.ResolveTypeName(scope, fn.Name.Name)
			if !ok {
				continue
			}
			for i := range p.Types {
				typ := &p.Types[i]
				if typ.ID != id || typ.HomeModule != m.ID {
					continue
				}
				sig, ok := p.callableSignature(scope, fn, typ.Origin)
				if !ok {
					p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(typ.Origin, "CALLABLE_SIGNATURE_UNSUPPORTED", "function reference requires named parameter and result types"))
					break
				}
				typ.Callable = sig
				break
			}
		}
	}
}

func (p IndexedProgram) callableSignature(scope ScopeID, fn *ast.FunctionTypeDeclaration, origin Origin) (*CallableSignature, bool) {
	if fn.ParameterTypes != nil || fn.Type == nil || fn.Type.ReturnType == nil {
		return nil, false
	}
	resolve := func(node ast.Node) (TypeID, bool) {
		ref, ok := node.(*ast.TypeReference)
		if !ok {
			return 0, false
		}
		return p.parsedCallArgumentTypeFromTypeReference(scope, origin, ref)
	}
	result, ok := resolve(fn.Type.ReturnType.Type)
	if !ok {
		return nil, false
	}
	sig := &CallableSignature{Result: result, Effect: EffectPure}
	if fn.Type.HasSideEffects {
		sig.Effect = Effectful
	}
	for _, arg := range fn.Type.Parameters {
		switch arg.(type) {
		case *ast.Parameter, *ast.LabeledParameter:
		default:
			return nil, false
		}
		name, node := parsedFunctionParameter(arg)
		id, ok := resolve(node)
		if !ok {
			return nil, false
		}
		sig.Parameters = append(sig.Parameters, FunctionParameter{Name: name, Type: id})
	}
	return sig, true
}
