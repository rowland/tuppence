package ir

import (
	"reflect"

	"github.com/rowland/tuppence/tup/ast"
)

// CheckedIndex calls Function with the collection and key in Uses order.
// Failure returns Fallback from the enclosing function. Only success defines
// the operation's name, with Result equal to the selected payload type.
type CheckedIndex struct {
	Function FunctionID
	Access   Span
	Fallback BodyOperation
}

func (p IndexedProgram) indexBodySignature(fn Function) bool {
	return fn.Effect == EffectPure && !fn.ResultPending && p.checkedScalar(fn.Result) && len(fn.Parameters) == 1 && fn.Parameters[0].Type == fn.Result
}

// Limit the new path to an immutable literal and guarded read feeding one
// ordinary unary call. Leave all other prefixes on their existing path.
func indexConsumer(block *ast.BlockBody) bool {
	if len(block.Statements) != 2 {
		return false
	}
	_, literal := immutableBinding(block.Statements[0])
	if _, ok := literal.(*ast.StringLiteral); !ok {
		return false
	}
	name, rhs := immutableBinding(block.Statements[1])
	if _, ok := rhs.(*ast.LogicalOrExpression); !ok || name == nil {
		return false
	}
	call, ok := block.Expression.(*ast.FunctionCall)
	if !ok || call == nil || parsedBareName(call.Function) == "" || call.FunctionBlock != nil ||
		call.Arguments == nil || call.Arguments.PartialApplication || call.Arguments.Args == nil || len(call.Arguments.Args.Args) != 1 {
		return false
	}
	use := call.Arguments.Args.Args[0]
	return use != nil && !use.Spread && parsedCallArgumentValueName(use.Expr) == name.Name
}

func (r bodyReads) observeIndexBinding(stmt ast.Statement) bool {
	b, p, fn := r.prefix, r.p, *r.fn
	if b.Unsupported.Valid() || !r.complete || !p.indexBodySignature(fn) {
		return false
	}

	name, rhs := immutableBinding(stmt)
	if name == nil || nilBodyNode(rhs) || namedParameterIndex(fn.Parameters, name.Name) >= 0 || b.definition(name.Name) != 0 {
		return false
	}
	at := func(n ast.Node) Span { return parsedFunctionOriginNode(n, p.SourceFiles).Primary }
	op := BodyOperation{Name: name.Name, Definition: at(name), Origin: at(rhs), Effect: EffectPure}
	switch expr := rhs.(type) {
	case *ast.StringLiteral:
		if len(b.Operations) != 0 || expr.Source == nil || !fn.Origin.Primary.contains(op.Origin) ||
			op.Origin.Start >= op.Origin.End || int(op.Origin.End) > len(expr.Source.Contents) ||
			string(expr.Source.Contents[op.Origin.Start:op.Origin.End]) != expr.Value {
			return false
		}
		arg, text, ok := fieldDefaultLiteral(expr)
		if !ok {
			return false
		}
		op.Result, ok = p.defaultLiteralType(b.Scope, arg)
		if !ok || p.IntrinsicStorage(op.Result) != StorageBytes {
			return false
		}
		op.StringLiteral = &StringLiteralTemplate{Text: text, Value: expr.StringValue, Origin: Origin{Primary: op.Origin}}
	case *ast.LogicalOrExpression:

		if len(b.Operations) != 1 || b.Operations[0].StringLiteral == nil || len(expr.Operands) != 2 {
			return false
		}
		access, _ := expr.Operands[0].(*ast.IndexedAccess)
		block, _ := expr.Operands[1].(*ast.Block)
		if access == nil || nilBodyNode(access.Object) || nilBodyNode(access.Index) || block == nil || block.Body == nil || len(block.Body.Statements) != 0 {
			return false
		}
		ret, _ := block.Body.Expression.(*ast.ReturnExpression)
		if ret == nil || !signedInteger(ret.Expression) {
			return false
		}
		object, ok := b.reference(fn, parsedCallArgumentValueName(access.Object), at(access.Object))
		local := r.env[object.Name]
		if !ok || object.Definition != 1 || local.owner != fn.ID || local.Name == nil ||
			at(local.Name) != b.Operations[0].Definition || nilBodyNode(local.Initializer) || at(local.Initializer) != b.Operations[0].Origin {
			return false
		}
		key, ok := b.reference(fn, parsedCallArgumentValueName(access.Index), at(access.Index))
		if _, hidden := r.env["index"]; hidden || !ok || key.Parameter != 1 {
			return false
		}
		arg, ok := p.parsedCallArgumentFromExpression(b.Scope, fn.Origin, ret.Expression, fn.ID)
		if !ok {
			return false
		}
		fallback := BodyOperation{Origin: at(ret.Expression), Integer: &arg, Result: fn.Result, Effect: EffectPure}
		if !p.validIndexFallback(b.Scope, fn, fallback) || block.Source == nil || int(fallback.Origin.End) > len(block.Source.Contents) {
			return false
		}
		text := arg.IntegerLiteral.Text
		if arg.LiteralNegated {
			text = "-" + text
		}
		if string(block.Source.Contents[fallback.Origin.Start:fallback.Origin.End]) != text {
			return false
		}
		op.Uses = []BodyUse{object, key}
		callee, payload := p.indexTarget(fn, b, at(access))
		if !callee.Valid() {
			return false
		}
		op.Result = payload
		op.Index = &CheckedIndex{Function: callee, Access: at(access), Fallback: fallback}
		// LogicalOrExpression itself has no parser span.
		op.Origin = at(access)
		op.Origin.End = at(block).End
	default:
		return false
	}
	b.Operations = append(b.Operations, op)
	return true
}

func (p IndexedProgram) indexTarget(fn Function, b *CheckedBody, access Span) (FunctionID, TypeID) {
	if b.shadowsHead(fn, 1, "", "index") {
		return 0, 0
	}
	collection, key := b.Operations[0].Result, fn.Parameters[0].Type
	callee, payload := p.resolveConcreteFallibleIndex(b.Scope, collection, key, Origin{Primary: access})
	f, ok := p.findFunction(callee)
	if !ok || len(f.Parameters) != 2 || f.Parameters[0].Type != collection || f.Parameters[1].Type != key || f.Parameters[1].Rest {
		return 0, 0
	}
	wrapper, _ := p.findType(collection)
	if len(wrapper.Elements) != 1 {
		return 0, 0
	}
	array, _ := p.findType(wrapper.Elements[0])
	if array.Element != payload || p.IntrinsicStorage(payload) != StorageU8 {
		return 0, 0
	}
	return callee, payload
}

func (p IndexedProgram) validIndexFallback(scope ScopeID, fn Function, op BodyOperation) bool {
	a := op.Integer
	if a == nil || !validBodyInteger(*a, op.Origin) || a.FoldedSource != "" || !a.LiteralApplicability.Allows(a.LiteralNegated, StorageI64) {
		return false
	}
	// Only a bare integer or immediate unary minus, never a folded read.
	lit := a.IntegerLiteral
	start := op.Origin.Start
	if a.LiteralNegated {
		start++
	}
	if lit.Sign != IntegerLiteralSignPositive || lit.Origin.Primary.Start != start || lit.Origin.Primary.End != op.Origin.End {
		return false
	}
	id, ok := p.defaultLiteralType(scope, *a)
	return ok && id == fn.Result && reflect.DeepEqual(op, BodyOperation{Origin: op.Origin, Integer: a, Result: id, Effect: EffectPure})
}

func (p IndexedProgram) validIndexBinding(fn Function, b *CheckedBody, i int) bool {
	if len(b.Operations) != 3 || b.Result != 3 || !p.indexBodySignature(fn) {
		return false
	}
	op := b.Operations[i]
	if op.Name == "" || op.Effect != EffectPure || op.Integer != nil || op.Call != 0 || op.Choice != nil || op.Sizeof != 0 || !reflect.DeepEqual(op.Plan, ResolvedCallPlan{}) {
		return false
	}
	source, index, consumer := b.Operations[0], b.Operations[1], b.Operations[2]
	if i == 0 {
		s := source.StringLiteral
		if s == nil || source.Index != nil || index.Index == nil || len(source.Uses) != 0 || source.Origin.End-source.Origin.Start != uint32(len(s.Text)) {
			return false
		}
		decoded, valid := decodeStringLiteral(s.Text)
		typ, ok := p.defaultLiteralType(b.Scope, CallArgument{Literal: LiteralString, LiteralTemplate: true})
		return valid && decoded == s.Value && s.Origin.Primary == source.Origin && len(s.Origin.DerivedFrom) == 0 && ok && typ == source.Result && p.IntrinsicStorage(typ) == StorageBytes
	}
	x := index.Index
	if i != 1 || x == nil || source.StringLiteral == nil || index.StringLiteral != nil || len(index.Uses) != 2 ||
		!index.Origin.contains(x.Access) || x.Access.Start != index.Origin.Start || !index.Origin.contains(x.Fallback.Origin) ||
		x.Access.End >= x.Fallback.Origin.Start || !p.validIndexFallback(b.Scope, fn, x.Fallback) {
		return false
	}
	for j, typ := range []TypeID{source.Result, fn.Result} {
		u := index.Uses[j]
		if u.Name == "" || !x.Access.contains(u.Origin) || u.Origin.End-u.Origin.Start != uint32(len(u.Name)) || !b.validBodyReference(fn, i, u, CallArgument{Type: typ}) {
			return false
		}
	}
	if index.Uses[0].Definition != 1 || index.Uses[1].Parameter != 1 || index.Uses[0].Origin.Start != x.Access.Start || index.Uses[0].Origin.End >= index.Uses[1].Origin.Start || index.Uses[1].Origin.End >= x.Access.End {
		return false
	}
	callee, payload := p.indexTarget(fn, b, x.Access)
	if !callee.Valid() || callee != x.Function || payload != index.Result {
		return false
	}
	plan := consumer.Plan
	f, ok := p.findFunction(plan.Function)
	return ok && indexConsumerPlan(f, plan, payload) && f.Effect == EffectPure && f.Result == fn.Result &&
		consumer.Call.Valid() && consumer.Effect == EffectPure && len(consumer.Uses) == 1 && consumer.Uses[0].Definition == 2
}

func indexConsumerPlan(f Function, plan ResolvedCallPlan, payload TypeID) bool {
	return !f.Generic && len(f.Parameters) == 1 && f.Parameters[0].Type == payload &&
		len(plan.Arguments) == 1 && plan.Arguments[0].Adaptation == AdaptExact && plan.Arguments[0].Source.Type == payload
}

// Decide before publishing the call or its computed read. Leave ambiguity,
// unresolved calls, forbidden effects and result mismatches to the ordinary
// diagnostic passes; only an unsupported consumer needs the argument error.
func (p IndexedProgram) acceptsIndexConsumer(call CallExpr, payload TypeID) bool {
	r := p.FindCallCandidatesWithResolution(call)
	if r.OverloadAmbiguity != nil || len(r.Functions) == 0 {
		return true
	}
	if len(r.Functions) != 1 {
		return false
	}
	f, ok := p.findFunction(r.Functions[0])
	if ok && f.Effect == Effectful {
		return true
	}
	f, ok = p.checkedTarget(r)
	if !ok {
		return false
	}
	plan, ok := p.ResolveCallPlan(r.Call, f.ID)
	return ok && indexConsumerPlan(f, plan, payload)
}
