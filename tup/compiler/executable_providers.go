package compiler

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/ir"
)

// Prove the read separately from its consumer: they may be in different regions.
func (l *executableLowerer) indexProvider(index ir.FunctionID, collection, integer, payload ir.TypeID) bool {
	p := l.p
	wrapper, ok := p.Types.Find(collection)
	if !ok || l.graph == nil || p.IntrinsicStorage(collection) != ir.StorageBytes || len(wrapper.Elements) != 1 ||
		p.IntrinsicStorage(integer) != ir.StorageI64 || p.IntrinsicStorage(payload) != ir.StorageU8 {
		return false
	}
	array, _ := p.Types.Find(wrapper.Elements[0])
	ix, _ := p.Functions.Find(index)
	result, ok := p.Types.Find(ix.Result)
	if array.Element != payload || !ok || result.Kind != ir.TypeUnion || !result.ErrorPlaceholder || len(result.Elements) != 1 || result.Elements[0] != payload {
		return false
	}
	read := ir.IntrinsicSignature{Name: "index", Inputs: [3]ir.StorageKind{ir.StorageBytes, ir.StorageI64}, Result: ir.StorageU8, Checked: true}
	return l.inlineProvider(ix, read, [3]int{0, 1}, collection, integer) != nil
}

func (l *executableLowerer) wideningProvider(conversion ir.FunctionID, integer, payload ir.TypeID) bool {
	p := l.p
	cv, _ := p.Functions.Find(conversion)
	if !providerSignature(cv, payload) || cv.Result != integer {
		return false
	}
	ctor, ok := l.forwardedConstructor(cv)
	if !ok || ctor.Result != integer {
		return false
	}
	decl, _ := p.Declarations.Find(ctor.Declaration)
	dst, _ := p.Types.Find(integer)
	widen := ir.IntrinsicSignature{Name: "widen", Inputs: [3]ir.StorageKind{ir.StorageU8}, Result: ir.StorageI64}
	return decl.OwnerType == dst.Declaration && l.inlineProvider(ctor, widen, [3]int{}, payload) != nil
}

// Follow the single checked T(x) operation into the selected type-owned
// constructor. Neither a literal nor a call on some other value is forwarding.
func (l *executableLowerer) forwardedConstructor(cv ir.Function) (ir.Function, bool) {
	b := cv.StraightLine
	if b == nil || b.Owner != cv.ID || b.Unsupported != (ir.Span{}) || b.UnsupportedCall != 0 || b.BareReturn || b.Result != 1 || len(b.Operations) != 1 {
		return ir.Function{}, false
	}
	op := b.Operations[0]
	if op.Result != cv.Result || op.Effect != ir.EffectPure || op.Name != "" || len(op.Uses) != 1 || op.Integer != nil || op.Choice != nil ||
		op.StringLiteral != nil || op.Index != nil || op.Sizeof != 0 || op.InvertsEquality() {
		return ir.Function{}, false
	}
	param, use := cv.Parameters[0], op.Uses[0]
	call, ok := l.p.Calls.Find(op.Call)
	if !ok || !call.Valid() || call.Qualifier == "" || call.Name != "new" || call.Scope != b.Scope || call.Origin.Primary != op.Origin || op.Origin.File != cv.Origin.Primary.File ||
		len(call.Arguments) != 1 || call.Arguments[0] != (ir.CallArgument{Type: param.Type}) || use.Parameter != 1 || use.Definition != 0 || use.Name != param.Name {
		return ir.Function{}, false
	}
	plan := op.Plan
	if plan.Rest != nil || len(plan.Defaults) != 0 || len(plan.Arguments) != 1 || plan.Arguments[0] != (ir.ResolvedCallArgument{Source: call.Arguments[0], Adaptation: ir.AdaptExact}) {
		return ir.Function{}, false
	}
	node := l.declaration(cv)
	if node == nil || node.Body == nil || node.Body.Body == nil || len(node.Body.Body.Statements) != 0 {
		return ir.Function{}, false
	}
	var at ast.BaseNode
	var args *ast.FunctionArguments
	switch expr := node.Body.Body.Expression.(type) {
	case *ast.TypeConstructorCall:
		if expr == nil || !call.Shorthand || expr.FunctionBlock != nil || expr.TypeReference == nil || expr.TypeReference.String() != call.Qualifier {
			return ir.Function{}, false
		}
		at, args = expr.BaseNode, expr.Arguments
	case *ast.FunctionCall:
		if expr == nil || call.Shorthand || expr.FunctionBlock != nil || expr.Function == nil || expr.Function.String() != call.Qualifier+"."+call.Name {
			return ir.Function{}, false
		}
		at, args = expr.BaseNode, expr.Arguments
	default:
		return ir.Function{}, false
	}
	if !matchesSpan(node.Source, at, op.Origin) ||
		use.Origin.File != op.Origin.File || use.Origin.Start <= op.Origin.Start || use.Origin.End >= op.Origin.End || use.Origin.Start >= use.Origin.End ||
		string(node.Source.Contents[use.Origin.Start:use.Origin.End]) != use.Name {
		return ir.Function{}, false
	}
	if args == nil || args.Args == nil || len(args.Args.Args) != 1 || args.Args.Args[0] == nil || args.Args.Args[0].Expr == nil || args.Args.Args[0].Expr.String() != param.Name {
		return ir.Function{}, false
	}
	if l.query == nil {
		q := l.p.Query()
		l.query = &q
	}
	ids := l.query.FindCallCandidates(call)
	if len(ids) != 1 || ids[0] != plan.Function {
		return ir.Function{}, false
	}
	return l.p.Functions.Find(plan.Function)
}

func providerSignature(fn ir.Function, params ...ir.TypeID) bool {
	if !fn.Valid() || fn.Effect != ir.EffectPure || fn.Generic || fn.Any || fn.Cast || fn.GeneratedConstructor || fn.Storage != 0 || fn.ResultPending || len(fn.Parameters) != len(params) {
		return false
	}
	for i, t := range params {
		a := fn.Parameters[i]
		if a.Name == "" || a != (ir.FunctionParameter{Name: a.Name, Type: t}) {
			return false
		}
	}
	return true
}

// Inline providers require an exact pure wrapper, unlike an ordinary callee
// whose body may use just one formal twice or project them in reverse order.
func (l *executableLowerer) inlineProvider(fn ir.Function, sig ir.IntrinsicSignature, operands [3]int, params ...ir.TypeID) *ast.FunctionDeclaration {
	if !providerSignature(fn, params...) {
		return nil
	}
	node := l.providerDeclaration(fn)
	call, ok := l.checkedIntrinsic(fn, node)
	if !ok || call.Signature != sig || call.Operands != operands {
		return nil
	}
	if _, direct := node.Body.Body.Expression.(*ast.FunctionCall); !direct {
		return nil
	}
	return node
}

// Match the checked implementation to its source before choosing how to emit it.
func (l *executableLowerer) checkedIntrinsic(fn ir.Function, node *ast.FunctionDeclaration) (ir.IntrinsicCall, bool) {
	call, ok := l.p.IntrinsicImplementation(fn.ID)
	if !ok || fn.StraightLine != nil || node == nil || node.Body == nil || node.Body.Body == nil || len(node.Body.Body.Statements) != 0 {
		return ir.IntrinsicCall{}, false
	}
	body := node.Body.Body.Expression
	if ret, ok := body.(*ast.ReturnExpression); ok && ret != nil {
		body = ret.Expression
	}
	expr, _ := body.(*ast.FunctionCall)
	if expr == nil || !matchesSpan(node.Source, expr.BaseNode, call.Origin.Primary) || expr.Function == nil || expr.Function.String() != "internal."+call.Signature.Name {
		return ir.IntrinsicCall{}, false
	}
	args := expr.Arguments
	if args == nil || args.Args == nil || args.LabeledArgs != nil || args.PartialApplication || expr.FunctionBlock != nil {
		return ir.IntrinsicCall{}, false
	}
	arity, projection := 0, ".0"
	if call.Signature.IsAppend() || call.Signature.IsPrepend() {
		arity, projection = 2, ""
	} else {
		for _, kind := range call.Signature.Inputs {
			if kind == 0 {
				break
			}
			arity++
		}
	}
	if len(args.Args.Args) != arity {
		return ir.IntrinsicCall{}, false
	}
	for i, arg := range args.Args.Args {
		if arg == nil || arg.Spread || arg.Expr == nil || arg.Expr.String() != fn.Parameters[call.Operands[i]].Name+projection {
			return ir.IntrinsicCall{}, false
		}
	}
	return call, true
}

// declaration deliberately excludes type-owned functions. Only look through
// qualified wrappers for provider evidence, not ordinary execution.
func (l *executableLowerer) providerDeclaration(fn ir.Function) *ast.FunctionDeclaration {
	d, _ := l.p.Declarations.Find(fn.Declaration)
	if d.OwnerType == 0 {
		return l.declaration(fn)
	}
	scope, _ := l.p.Scopes.Find(d.Scope)
	m, _ := l.p.Modules.Find(scope.Module)
	mod := l.graph.Modules[m.Path]
	if !scope.Initial || mod == nil {
		return nil
	}
	for _, item := range mod.TopLevelItems {
		qualified, _ := item.(*ast.TypeQualifiedFunctionDeclaration)
		if e, ok := item.(*ast.ExportTypeQualifiedFunctionDeclaration); ok && e != nil {
			qualified = e.Declaration
		}
		if qualified != nil && qualified.Function != nil && qualified.Function.Source != nil && nodeOriginMatches(l.p, qualified.Function, fn.Origin) {
			return qualified.Function
		}
	}
	return nil
}
