package ir

import (
	"reflect"

	"github.com/rowland/tuppence/tup/ast"
)

// CheckedChoice consumes an earlier comparison definition. Neither arm is
// evaluated as an unconditional operation of the surrounding expression.
type CheckedChoice struct {
	producer    ExprID // exact comparison call across region boundaries
	Truth       TruthPlan
	True, False BodyOperation
}

// A region starts its own definition space. Only previously checked prefix
// comparisons can supply a condition through the enclosing frame.
type loopComparisons map[int]BodyOperation

func (slots loopComparisons) comparison(fn Function, b *CheckedBody, before int, u BodyUse) (BodyOperation, bool) {
	if slots == nil {
		if u.Parameter != 0 || u.Definition <= 0 || u.Definition > before {
			return BodyOperation{}, false
		}
		def := b.Operations[u.Definition-1]
		return def, def.Name == u.Name
	}
	def, ok := slots[u.Parameter]
	return def, ok && u.Definition == 0 && u.Parameter > 0 && namedParameterIndex(fn.Parameters, u.Name)+1 == u.Parameter && fn.Parameters[u.Parameter-1].Type == def.Result
}

func choiceCondition(n *ast.IfExpression) ast.Expression {
	if n == nil || len(n.Conditions) != 1 || nilBodyNode(n.Conditions[0]) {
		return nil
	}
	expr, _ := n.Conditions[0].(ast.Expression)
	if parsedCallArgumentValueName(expr) == "" {
		return nil
	}
	return expr
}

// Per-body postorder results, shared by argument and operation lowering.
type operandResults map[ast.Node]BodyOperation

// Return diagnosed failure, not merely lack of an executable choice.
func (r bodyReads) checkChoice(n *ast.IfExpression, expr ast.Expression) bool {
	p, fn, b := r.p, *r.fn, r.prefix
	invalid := r.invalid(expr, nil)
	c := CheckedConditional{Scope: r.scope, Origin: parsedFunctionOriginNode(n, p.SourceFiles).Primary}
	var use BodyUse
	var producer ExprID
	var ready bool
	if b != nil && !b.Unsupported.Valid() {
		c.Prefix = b.Operations
		use, _ = b.reference(fn, parsedCallArgumentValueName(expr), parsedFunctionOriginNode(expr, p.SourceFiles).Primary)
		c.Condition.Origin = use.Origin
		if def, found := r.comparisons.comparison(fn, b, len(b.Operations), use); found {
			if r.comparisons != nil {
				producer = def.Call
			}
			c.Truth, ready = p.comparisonTruth(b.Scope, def, b)
			if !ready && !invalid && p.unsupportedChoiceLiteral(def) {
				invalid = true
			}
		}
	}
	// The join defaults independently of its consumer. Even a failed test
	// leaves both arms available for diagnostics, in written order.
	integer, ok := p.ResolveTypeName(r.scope, "Int")
	context := b != nil && (ready || invalid) && ok && p.checkedScalar(integer)
	fn.Result, fn.ResultPending = integer, false
	for j, arm := range []*BodyOperation{&c.True, &c.False} {
		block := n.Blocks[j]
		if block == nil || block.Body == nil {
			ready = false
			continue
		}
		body := block.Body
		e := body.Expression
		if len(body.Statements) != 0 || !signedInteger(e) && parsedCallArgumentValueName(e) == "" {
			before := len(p.Diagnostics)
			r.checkArm(body)
			invalid = invalid || len(p.Diagnostics) > before
			ready = false
			continue
		}
		if r.invalid(e, nil) {
			invalid = true
			continue
		}
		if context {
			value, d, valid := p.conditionalArm(fn, &c, e)
			if d != nil {
				p.Diagnostics = append(p.Diagnostics, *d)
				invalid = true
			}
			*arm = value
			ready = ready && valid
		}
	}
	if invalid || !context || !ready || !p.validConditionalArms(fn, &c) {
		return invalid
	}
	r.operands[n] = BodyOperation{
		Origin: c.Origin, Result: integer, Effect: EffectPure, Uses: []BodyUse{use},
		Choice: &CheckedChoice{producer: producer, Truth: c.Truth, True: c.True, False: c.False},
	}
	return false
}

// A mixed overload can legitimately accept a literal outside Int. Keep its
// call and diagnose only the checked choice's representation limitation.
func (p *IndexedProgram) unsupportedChoiceLiteral(def BodyOperation) bool {
	if len(def.Uses) != 2 || def.Uses[0].Origin.Start != def.Origin.Start || len(def.Plan.Arguments) != 2 {
		return false
	}
	call, ok := p.findCall(def.Call)
	if !ok || (call.Name != "lt?" && call.Name != "gt?" && call.Name != "eq?") {
		return false
	}
	for i, a := range def.Plan.Arguments {
		if a.Adaptation != AdaptLiteral || a.Storage == StorageI64 || a.Source.IntegerLiteral == nil || a.Source.LiteralApplicability.Allows(a.Source.LiteralNegated, StorageI64) {
			continue
		}
		at := def.Uses[i].Origin
		for _, d := range p.Diagnostics {
			if d.Code == "BODY_COMPARISON_UNSUPPORTED" && d.Origin.Primary == at {
				return true
			}
		}
		p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(Origin{Primary: at}, "BODY_COMPARISON_UNSUPPORTED", "checked choice requires an Int comparison; the selected overload uses a different literal representation"))
		return true
	}
	return false
}

func (p IndexedProgram) validChoice(fn Function, b *CheckedBody, i int, slots loopComparisons) bool {
	op := b.Operations[i]
	if op.Call != 0 || op.Integer != nil || op.Name != "" || op.Effect != EffectPure || len(op.Uses) != 1 ||
		!reflect.DeepEqual(op.Plan, ResolvedCallPlan{}) || i+1 == b.Result && (fn.ResultPending || fn.Result != op.Result) {
		return false
	}
	u := op.Uses[0]
	def, found := slots.comparison(fn, b, i, u)
	if !found || u.Name == "" || slots != nil && op.Choice.producer != def.Call || slots == nil && op.Choice.producer != 0 ||
		!op.Origin.contains(u.Origin) || uint64(op.Origin.Start)+3 > uint64(u.Origin.Start) ||
		u.Origin.End <= u.Origin.Start || u.Origin.End-u.Origin.Start != uint32(len(u.Name)) {
		return false
	}
	integer, ok := p.ResolveTypeName(b.Scope, "Int")
	c := CheckedConditional{
		Scope: b.Scope, Prefix: b.Operations[:i], Origin: op.Origin,
		Condition: BodyOperation{Origin: u.Origin}, True: op.Choice.True, False: op.Choice.False,
	}
	truth, valid := p.comparisonTruth(b.Scope, def, b)
	if !ok || integer != op.Result || !p.checkedScalar(integer) || !valid || truth != op.Choice.Truth {
		return false
	}
	fn.Result, fn.ResultPending = integer, false
	return p.validConditionalArms(fn, &c)
}
