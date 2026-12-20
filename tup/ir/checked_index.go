package ir

import (
	"reflect"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
	"github.com/rowland/tuppence/tup/tok"
)

// CheckedIndex calls Function with the collection and key in Uses order.
// Failure returns Fallback from the enclosing function. Only success defines
// the operation's name, with Result equal to the selected payload type.
type CheckedIndex struct {
	Function FunctionID
	Access   Span
	Fallback BodyOperation
	// Keep the source-selected slots independent of mutable Uses. A
	// same-typed sibling can otherwise replace both the name and slot.
	parameters [2]int
	// Operand spans alone cannot recover the closing bracket after trivia.
	sourceAccess Span
}

func (p IndexedProgram) indexBodySignature(fn Function) bool {
	return p.indexResult(fn) && len(fn.Parameters) == 1 && fn.Parameters[0].Type == fn.Result
}

func (p IndexedProgram) indexResult(fn Function) bool {
	return fn.Effect == EffectPure && !fn.ResultPending && p.checkedScalar(fn.Result)
}

// Retain original file offsets so replay checks source links as well as syntax.
func replayTokens(src *source.Source, start, length int32) []tok.Token {
	end := start + length
	if src == nil || start < 0 || end <= start || int(end) > len(src.Contents) {
		return nil
	}
	tokens, err := tok.Tokenize(src.Contents[start:end], src.Filename)
	if err != nil {
		return nil
	}
	for i := range tokens {
		if tokens[i].Invalid {
			return nil
		}
		tokens[i].File = src
		tokens[i].Offset += start
	}
	return tokens
}

func functionDeclarationMatches(top moduleTopLevelFunction) bool {
	decl := top.declaration
	tokens := replayTokens(decl.Source, decl.StartOffset, decl.Length)
	if len(tokens) == 0 {
		return false
	}
	item, rest, err := parse.TopLevelItem(tokens)
	if err != nil || len(rest) != 1 || rest[0].Type != tok.TokEOF {
		return false
	}
	replayed, ok := parseModuleTopLevelFunction(item)
	return ok && reflect.DeepEqual(replayed, top)
}

// The guard has no parser span, and the consumer can be nested in a loop step.
func indexBlockMatches(decl *ast.FunctionDeclaration) bool {
	b := decl.Body
	tokens := replayTokens(decl.Source, b.StartOffset, b.Length)
	if len(tokens) == 0 {
		return false
	}
	replayed, rest, err := parse.Block(tokens)
	return err == nil && len(rest) == 1 && rest[0].Type == tok.TokEOF && reflect.DeepEqual(replayed, b)
}

func loopIndexSourceMatches(decl *ast.FunctionDeclaration, hasText bool) bool {
	if hasText {
		return indexBlockMatches(decl)
	}
	for _, stmt := range decl.Body.Body.Statements {
		_, rhs := immutableBinding(stmt)
		if _, literal := rhs.(*ast.StringLiteral); literal {
			return indexBlockMatches(decl)
		}
	}
	return true
}

// The guarded read may follow an immutable literal binding.
func indexConsumer(block *ast.BlockBody) bool {
	stmts := block.Statements
	if len(stmts) == 2 {
		_, literal := immutableBinding(stmts[0])
		if _, ok := literal.(*ast.StringLiteral); !ok {
			return false
		}
	} else if len(stmts) != 1 {
		return false
	}
	name, rhs := immutableBinding(stmts[len(stmts)-1])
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
	if b.Unsupported.Valid() || !r.complete || !p.indexResult(fn) {
		return false
	}
	if len(fn.Parameters) > 1 {
		return r.appendIndexBinding(stmt, 0, 0, fn.Result)
	}
	return p.indexBodySignature(fn) && r.appendIndexBinding(stmt, 0, 1, fn.Result)
}

// Resolve unspecified slots from the written names. A loop always fixes
// the key, even when its collection comes from a formal parameter.
func (r bodyReads) appendIndexBinding(stmt ast.Statement, sourceSlot, keySlot int, result TypeID) bool {
	b, p, fn := r.prefix, r.p, *r.fn
	name, rhs := immutableBinding(stmt)
	if name == nil || nilBodyNode(rhs) || namedParameterIndex(fn.Parameters, name.Name) >= 0 || b.definition(name.Name) != 0 {
		return false
	}
	at := func(n ast.Node) Span { return parsedFunctionOriginNode(n, p.SourceFiles).Primary }
	op := BodyOperation{Name: name.Name, Definition: at(name), Origin: at(rhs), Effect: EffectPure}
	spelled := func(s Span, text string) bool {
		return name.Source != nil && fn.Origin.Primary.contains(s) && s.Start < s.End &&
			int(s.End) <= len(name.Source.Contents) && string(name.Source.Contents[s.Start:s.End]) == text
	}
	if !spelled(op.Definition, op.Name) {
		return false
	}
	switch expr := rhs.(type) {
	case *ast.StringLiteral:
		if keySlot == 0 || len(b.Operations) != 0 || !p.bindStringLiteral(b.Scope, fn, expr, &op) {
			return false
		}
	case *ast.LogicalOrExpression:
		if len(expr.Operands) != 2 {
			return false
		}
		access, _ := expr.Operands[0].(*ast.IndexedAccess)
		block, _ := expr.Operands[1].(*ast.Block)
		if access == nil || nilBodyNode(access.Object) || nilBodyNode(access.Index) || block == nil || block.Body == nil || len(block.Body.Statements) != 0 {
			return false
		}
		ret, _ := block.Body.Expression.(*ast.ReturnExpression)
		if ret == nil || nilBodyNode(ret.Expression) {
			return false
		}
		object, ok := b.reference(fn, parsedCallArgumentValueName(access.Object), at(access.Object))
		key, found := b.reference(fn, parsedCallArgumentValueName(access.Index), at(access.Index))
		if sourceSlot == 0 && len(b.Operations) == 0 {
			if object.Parameter == 0 {
				return false
			}
			sourceSlot = object.Parameter
			if keySlot == 0 {
				keySlot = key.Parameter
			}
		}
		if !ok || object.Parameter != sourceSlot || keySlot < 1 || keySlot > len(fn.Parameters) || fn.Parameters[keySlot-1].Type != fn.Result {
			return false
		}
		var collection TypeID
		if sourceSlot == 0 {
			local := r.env[object.Name]
			if len(b.Operations) != 1 || b.Operations[0].StringLiteral == nil || object.Definition != 1 || local.owner != fn.ID || local.Name == nil ||
				at(local.Name) != b.Operations[0].Definition || nilBodyNode(local.Initializer) || at(local.Initializer) != b.Operations[0].Origin {
				return false
			}
			collection = b.Operations[0].Result
		} else {
			collection = fn.Parameters[sourceSlot-1].Type
		}
		if _, hidden := r.env["index"]; hidden || !found || key.Parameter != keySlot ||
			!spelled(object.Origin, object.Name) || !spelled(key.Origin, key.Name) {
			return false
		}
		fallback := BodyOperation{Origin: at(ret.Expression), Result: result, Effect: EffectPure}
		var text string
		if s, literal := ret.Expression.(*ast.StringLiteral); literal {
			text = s.Value
			fallback = p.stringReturn(s, result)
		} else {
			if !signedInteger(ret.Expression) {
				return false
			}
			arg, ok := p.parsedCallArgumentFromExpression(b.Scope, fn.Origin, ret.Expression, fn.ID)
			if !ok || arg.IntegerLiteral == nil {
				return false
			}
			fallback.Integer = &arg
			text = arg.IntegerLiteral.Text
			if arg.LiteralNegated {
				text = "-" + text
			}
		}
		if !p.validIndexFallback(b.Scope, result, fallback) || !spelled(fallback.Origin, text) {
			return false
		}
		op.Uses = []BodyUse{object, key}
		span := at(access)
		callee, payload := p.indexTarget(fn, b, len(b.Operations), collection, span)
		if !callee.Valid() {
			return false
		}
		op.Result = payload
		op.Index = &CheckedIndex{Function: callee, Access: span, sourceAccess: span, Fallback: fallback, parameters: [2]int{sourceSlot, keySlot}}
		// LogicalOrExpression itself has no parser span.
		op.Origin = span
		op.Origin.End = at(block).End
	default:
		return false
	}
	b.Operations = append(b.Operations, op)
	return true
}

// StringOperand checks a call result against the lexical string default.
func (p IndexedProgram) StringOperand(call ExprID, id TypeID) bool {
	c, ok := p.Calls.Find(call)
	return ok && p.checkedString(c.Scope, id)
}

func (p IndexedProgram) bindStringLiteral(scope ScopeID, fn Function, expr *ast.StringLiteral, op *BodyOperation) bool {
	if expr.Source == nil || !fn.Origin.Primary.contains(op.Origin) ||
		op.Origin.Start >= op.Origin.End || int(op.Origin.End) > len(expr.Source.Contents) ||
		string(expr.Source.Contents[op.Origin.Start:op.Origin.End]) != expr.Value {
		return false
	}
	arg, text, ok := fieldDefaultLiteral(expr)
	if !ok {
		return false
	}
	op.Result, ok = p.defaultLiteralType(scope, arg)
	if !ok || p.IntrinsicStorage(op.Result) != StorageBytes {
		return false
	}
	op.StringLiteral = &StringLiteralTemplate{Text: text, Value: expr.StringValue, Origin: Origin{Primary: op.Origin}}
	return true
}

func (p IndexedProgram) stringReturn(s *ast.StringLiteral, result TypeID) BodyOperation {
	at := parsedFunctionOriginNode(s, p.SourceFiles).Primary
	return BodyOperation{Origin: at, Result: result, Effect: EffectPure, StringLiteral: &StringLiteralTemplate{Text: s.Value, Value: s.StringValue, Origin: Origin{Primary: at}}}
}

func (p IndexedProgram) checkedString(scope ScopeID, id TypeID) bool {
	text, ok := p.defaultLiteralType(scope, CallArgument{Literal: LiteralString})
	return ok && id == text && p.IntrinsicStorage(id) == StorageBytes
}

func (p IndexedProgram) indexTarget(fn Function, b *CheckedBody, before int, collection TypeID, access Span) (FunctionID, TypeID) {
	if !p.checkedString(b.Scope, collection) || b.shadowsHead(fn, before, "", "index") {
		return 0, 0
	}
	key := fn.Result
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

func (p IndexedProgram) validIndexFallback(scope ScopeID, result TypeID, op BodyOperation) bool {
	if op.StringLiteral != nil {
		return op.Result == result && op.indexValueOnly() && p.validIndexSource(scope, op)
	}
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
	if lit.Sign != IntegerLiteralSignPositive || len(lit.Origin.DerivedFrom) != 0 || lit.Origin.Primary.Start != start || lit.Origin.Primary.End != op.Origin.End {
		return false
	}
	id, ok := p.defaultLiteralType(scope, *a)
	return ok && id == result && reflect.DeepEqual(op, BodyOperation{Origin: op.Origin, Integer: a, Result: id, Effect: EffectPure})
}

func (p IndexedProgram) validIndexBinding(fn Function, b *CheckedBody, i int) bool {
	if b.Result != len(b.Operations) || !p.indexResult(fn) {
		return false
	}
	op := b.Operations[i]
	if op.Name == "" || op.Effect != EffectPure || op.Integer != nil || op.Call != 0 || op.Choice != nil || op.Sizeof != 0 || !reflect.DeepEqual(op.Plan, ResolvedCallPlan{}) {
		return false
	}
	var collection TypeID
	switch b.Result {
	case 3:
		if !p.indexBodySignature(fn) {
			return false
		}
		source := b.Operations[0]
		if i != 1 || source.StringLiteral == nil || len(op.Uses) != 2 || op.Uses[0].Definition != 1 || op.Uses[1].Parameter != 1 {
			return false
		}
		collection = source.Result
	case 2:
		if i != 0 || len(op.Uses) != 2 || op.Uses[0].Parameter < 1 || op.Uses[0].Parameter > len(fn.Parameters) {
			return false
		}
		collection = fn.Parameters[op.Uses[0].Parameter-1].Type
	default:
		return false
	}
	if !p.validIndexRead(fn, b, i, op, collection, fn.Result) {
		return false
	}
	consumer := b.Operations[i+1]
	plan := consumer.Plan
	f, ok := p.findFunction(plan.Function)
	return ok && indexConsumerPlan(f, plan, op.Result) && f.Effect == EffectPure && f.Result == fn.Result &&
		consumer.Call.Valid() && consumer.Effect == EffectPure && len(consumer.Uses) == 1 && consumer.Uses[0].Definition == i+1
}

func (op BodyOperation) indexValueOnly() bool {
	return reflect.DeepEqual(op, BodyOperation{Origin: op.Origin, Result: op.Result, Effect: EffectPure, StringLiteral: op.StringLiteral, Index: op.Index, Uses: op.Uses})
}

func (p IndexedProgram) validIndexSource(scope ScopeID, source BodyOperation) bool {
	s := source.StringLiteral
	if s == nil || source.Index != nil || len(source.Uses) != 0 || source.Origin.End-source.Origin.Start != uint32(len(s.Text)) {
		return false
	}
	decoded, valid := decodeStringLiteral(s.Text)
	typ, ok := p.defaultLiteralType(scope, CallArgument{Literal: LiteralString, LiteralTemplate: true})
	return valid && decoded == s.Value && s.Origin.Primary == source.Origin && len(s.Origin.DerivedFrom) == 0 && ok && typ == source.Result && p.IntrinsicStorage(typ) == StorageBytes
}

func (p IndexedProgram) validIndexRead(fn Function, b *CheckedBody, i int, index BodyOperation, collection, result TypeID) bool {
	x := index.Index
	if x == nil || x.Access != x.sourceAccess || index.StringLiteral != nil || len(index.Uses) != 2 ||
		!index.Origin.contains(x.Access) || x.Access.Start != index.Origin.Start || !index.Origin.contains(x.Fallback.Origin) ||
		x.Access.End >= x.Fallback.Origin.Start || !p.validIndexFallback(b.Scope, result, x.Fallback) {
		return false
	}
	for j, typ := range []TypeID{collection, fn.Result} {
		u := index.Uses[j]
		if u.Parameter != x.parameters[j] || u.Name == "" || !x.Access.contains(u.Origin) || u.Origin.End-u.Origin.Start != uint32(len(u.Name)) || !b.validBodyReference(fn, i, u, CallArgument{Type: typ}) {
			return false
		}
	}
	if index.Uses[0].Origin.Start != x.Access.Start || index.Uses[0].Origin.End >= index.Uses[1].Origin.Start || index.Uses[1].Origin.End >= x.Access.End {
		return false
	}
	callee, payload := p.indexTarget(fn, b, i, collection, x.Access)
	return callee.Valid() && callee == x.Function && payload == index.Result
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
