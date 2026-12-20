package compiler

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/ir"
)

// indexProviders proves that replacing the two selected calls preserves their
// behavior. Equal storage alone doesn't establish the nominal payload or the
// meaning of either provider.
func (l *executableLowerer) indexProviders(index, conversion ir.FunctionID, collection, integer, payload ir.TypeID) bool {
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
	if !l.indexIntrinsic(ix, read, [3]int{0, 1}, collection, integer) {
		return false
	}

	cv, _ := p.Functions.Find(conversion)
	if !indexSignature(cv, payload) || cv.Result != integer {
		return false
	}
	ctor, ok := l.indexConstructor(cv)
	if !ok || ctor.Result != integer {
		return false
	}
	decl, _ := p.Declarations.Find(ctor.Declaration)
	dst, _ := p.Types.Find(integer)
	widen := ir.IntrinsicSignature{Name: "widen", Inputs: [3]ir.StorageKind{ir.StorageU8}, Result: ir.StorageI64}
	return decl.OwnerType == dst.Declaration && l.indexIntrinsic(ctor, widen, [3]int{}, payload)
}

// Follow the single checked T(x) operation into the selected type-owned
// constructor. Neither a literal nor a call on some other value is forwarding.
func (l *executableLowerer) indexConstructor(cv ir.Function) (ir.Function, bool) {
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

func indexSignature(fn ir.Function, params ...ir.TypeID) bool {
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

// IntrinsicCall records a complete, direct body, including projected formal
// positions. Require exactly one such record at the selected expression.
func (l *executableLowerer) indexIntrinsic(fn ir.Function, sig ir.IntrinsicSignature, operands [3]int, params ...ir.TypeID) bool {
	if !indexSignature(fn, params...) || fn.StraightLine != nil {
		return false
	}
	var at ir.Span
	for _, c := range l.p.Intrinsics {
		if c.Owner != fn.ID {
			continue
		}
		if at.Valid() || c.Signature != sig || c.Operands != operands || !c.Origin.Valid() || len(c.Origin.DerivedFrom) != 0 {
			return false
		}
		at = c.Origin.Primary
	}
	if !at.Valid() || at.File != fn.Origin.Primary.File {
		return false
	}
	node := l.indexDeclaration(fn)
	if node == nil || node.Body == nil || node.Body.Body == nil || len(node.Body.Body.Statements) != 0 {
		return false
	}
	expr, _ := node.Body.Body.Expression.(*ast.FunctionCall)
	if expr == nil || !matchesSpan(node.Source, expr.BaseNode, at) || expr.Function == nil || expr.Function.String() != "internal."+sig.Name {
		return false
	}
	args := expr.Arguments
	if args == nil || args.Args == nil || len(args.Args.Args) != len(params) {
		return false
	}
	for i, arg := range args.Args.Args {
		if arg == nil || arg.Expr == nil || arg.Expr.String() != fn.Parameters[i].Name+".0" {
			return false
		}
	}
	return true
}

// declaration deliberately excludes type-owned functions. Only look through
// the qualified declaration wrapper for the constructor, never for execution.
func (l *executableLowerer) indexDeclaration(fn ir.Function) *ast.FunctionDeclaration {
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
