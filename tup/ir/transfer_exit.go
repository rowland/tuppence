package ir

import (
	"maps"

	"github.com/rowland/tuppence/tup/ast"
)

// Only the non-final operands of || are truth-tested. A terminal try
// narrows the final success, while its errors leave by the same return.
type terminalExit struct {
	returnValue
	rest      []returnValue
	propagate bool
}

// Use the constructor resolver's existing distinction between concrete
// shorthand and template applications. No overload is selected here.
type transferSyntax struct {
	p     *IndexedProgram
	scope ScopeID
}

func (s transferSyntax) callArguments(expr ast.Expression) (*ast.FunctionArguments, bool) {
	switch n := expr.(type) {
	case *ast.FunctionCall:
		if n == nil || n.FunctionBlock != nil {
			return nil, false
		}
		_, _, ok := parsedCallExpressionHead(n.Function)
		return n.Arguments, ok
	case *ast.TypeConstructorCall:
		if n != nil && n.FunctionBlock == nil {
			if h, ok := s.p.tupleHead(s.scope, n); ok {
				return h.args, true
			}
			_, args, ok := s.p.concreteCallHead(s.scope, n)
			return args, ok
		}
	}
	return nil, false
}

// Terminal syntax must still visit unresolved heads for diagnostics. Only
// completed calls can supply an argument, whether it is tested or not.
func (s transferSyntax) argumentCall(expr ast.Expression) (*ast.FunctionArguments, bool) {
	args, ok := s.callArguments(expr)
	if !ok || args == nil || args.PartialApplication {
		return nil, false
	}
	if n, explicit := expr.(*ast.FunctionCall); explicit {
		if head, member := n.Function.(*ast.MemberAccess); member && parsedBareName(head.Member) == "new" {
			if q, owned := parsedCallTypeOwnerQualifier(head.Object); owned {
				_, ok = s.p.constructorTarget(CallExpr{Scope: s.scope, Qualifier: q, Name: "new"})
				if !ok {
					_, ok = s.p.tupleHead(s.scope, n)
				}
			}
		}
	}
	return args, ok
}

func (s transferSyntax) simpleExitCall(node ast.Expression) bool {
	args, simple := s.callArguments(node)
	if !simple {
		return false
	}
	visitArgumentExpressions(args, func(e ast.Expression) {
		if parsedBareName(e) == "" {
			simple = false
		}
	})
	return simple
}

// A try takes a full expression. Descend only through terminal positions;
// a try inside a tested operand would have a different continuation.
func (s transferSyntax) transferOperands(tail ast.Expression) ([]ast.Expression, bool) {
	var operands []ast.Expression
	propagate := false
	for {
		switch n := tail.(type) {
		case *ast.TryExpression:
			if n == nil {
				return nil, false
			}
			propagate = true
			tail = n.Expression
		case *ast.LogicalOrExpression:
			if n == nil || len(n.Operands) < 2 {
				return nil, false
			}
			last := len(n.Operands) - 1
			operands = append(operands, n.Operands[:last]...)
			tail = n.Operands[last]
		default:
			if !propagate && len(operands) == 0 {
				return nil, false
			}
			operands = append(operands, tail)
			for _, e := range operands {
				if parsedBareName(e) == "" && !s.simpleExitCall(e) {
					return nil, false
				}
			}
			return operands, propagate
		}
	}
}

func exitExpression(expr ast.Expression) ast.Expression {
	if ret, ok := expr.(*ast.ReturnExpression); ok && ret != nil {
		return ret.Expression
	}
	return expr
}

// Discover only transfer leaves reachable through ordinary argument lists.
// The whole tree must qualify: a partial plan would enable unsupported
// children under a block or a curried application. The
// ordinary postorder walk owns call selection and producer links at every depth.
type argumentTransfer struct {
	operands  []ast.Expression
	propagate bool
}
type argumentTransfers map[ast.Expression]argumentTransfer

func (s transferSyntax) transferArguments(root ast.Expression, branches argumentTransfers) (argumentTransfers, bool) {
	if s.simpleExitCall(root) {
		return nil, true
	}
	var plan argumentTransfers
	var visit func(ast.Expression) bool
	visit = func(expr ast.Expression) bool {
		if parsedBareName(expr) != "" {
			return true
		}
		if n, ok := expr.(*ast.IfExpression); ok && expr != root && branches != nil {
			if !s.branchSyntax(n, bindingBranch, branches) {
				return false
			}
			// The AST discriminates a conditional join from a linear transfer.
			branches[n] = argumentTransfer{}
			return true
		}
		if ops, propagate := s.transferOperands(expr); len(ops) > 0 {
			if expr != root {
				for _, op := range ops {
					if parsedBareName(op) == "" {
						if _, ok := s.argumentCall(op); !ok {
							return false
						}
					}
				}
			}
			if plan == nil {
				plan = make(argumentTransfers)
			}
			plan[expr] = argumentTransfer{ops, propagate}
			return true
		}
		args, valid := s.argumentCall(expr)
		if !valid {
			return false
		}
		visitArgumentExpressions(args, func(e ast.Expression) {
			if valid {
				valid = visit(e)
			}
		})
		return valid
	}
	if !visit(root) {
		return nil, false
	}
	return plan, true
}

// Share eligibility between inference and publication. An ordinary nested
// continuation needs no transfer of its own after a prior binding narrowed it.
// A rejected tail never discards the checks on earlier valid bindings.
func (s transferSyntax) planTransfers(stmts []ast.Statement, tail ast.Expression) (plan argumentTransfers, result argumentTransfer, forward bool) {
	include := func(root ast.Expression) bool {
		args, ok := s.transferArguments(root, nil)
		if plan == nil {
			plan = args
		} else {
			maps.Copy(plan, args)
		}
		return ok
	}
	for _, stmt := range stmts {
		name, rhs := immutableBinding(stmt)
		if name == nil || !include(rhs) {
			return nil, argumentTransfer{}, false
		}
	}
	// Terminal transfers already have their own return continuation.
	if ops, propagate := s.transferOperands(tail); len(ops) > 0 {
		return plan, argumentTransfer{ops, propagate}, true
	}
	ok := include(tail)
	return plan, argumentTransfer{}, ok && (len(plan) > 0 || len(stmts) == 0 && s.simpleExitCall(tail))
}

// An inline value has no binding name: selection needs its type immediately.
// In a branch, append sibling transfers to the same ordered function exits.
func (r bodyReads) argumentValue(expr ast.Expression, plan argumentTransfer, visit func(parsedCallSite)) TypeID {
	if n, ok := expr.(*ast.IfExpression); ok {
		return r.branches.initializer(r, n, localWrite{}, !r.flow.stopped)
	}
	exit := r.bindTransfer(plan.operands, plan.propagate, visit)
	if r.branches != nil {
		return r.branches.continuation(r, exit, valueUse{expr: expr})
	}
	return r.continuingType(exit, valueUse{expr: expr})
}

// Bind syntax in source order, even for a short-circuited operand. These
// semantic call sites are not an eager executable schedule.
func (r bodyReads) bindTransfer(operands []ast.Expression, propagate bool, visit func(parsedCallSite)) terminalExit {
	return r.bindOperands(operands, propagate, true, visit)
}

// A stopped result still checks names and calls. Only a call needs
// deferred argument types to select an overload on that path.
func (r bodyReads) bindOperands(operands []ast.Expression, propagate, needed bool, visit func(parsedCallSite)) terminalExit {
	r.consumed = true
	exit := terminalExit{propagate: propagate}
	invalid := false
	for i, expr := range operands {
		// Let continuingType encounter a deferred producer only if the
		// fallback reaches this read. Its open type is never a binding.
		var value returnValue
		if !needed && r.flow != nil {
			value.typ = r.flow.deferred[parsedBareName(expr)]
		}
		if value.typ.Valid() {
			value.at = parsedFunctionOriginNode(expr, r.p.SourceFiles)
		} else {
			var id ExprID
			if r.walk(expr, func(site parsedCallSite) {
				site.locals = r.locals
				if site.expr == expr {
					site.recorded = &id
				}
				visit(site)
			}, nil) {
				invalid = true
			}
			value = r.returnOperand(expr, id)
		}
		if i == 0 {
			exit.returnValue = value
		} else {
			exit.rest = append(exit.rest, value)
		}
	}
	if invalid {
		return terminalExit{}
	}
	return exit
}

// A transfer operand contributes a value, an early return, or paths to
// both. Only a false non-final member can reach the next operand.
type transferStep struct {
	normal, escaping []TypeID
	more             bool
}

func (p IndexedProgram) transferStep(actual TypeID, tested, propagate bool) (transferStep, bool) {
	src, ok := p.findType(actual)
	if !ok || !p.typedCallValue(actual) || p.errorMarker(src) >= 0 {
		return transferStep{}, false
	}
	if !tested && !propagate {
		return transferStep{normal: []TypeID{actual}}, true
	}
	var step transferStep
	// Retain an intact declared alternative for later exact generic binding.
	// Only a partially filtered alternative needs its surviving leaf types.
	for _, member := range p.unionMembers([]TypeID{actual}, nil) {
		start := len(step.normal)
		leaves := p.valueMembers([]TypeID{member})
		for _, id := range leaves {
			v, ok := p.findType(id)
			if !ok || v.Kind == TypeAny || v.Kind == TypeOpenError {
				return transferStep{}, false
			}
			if tested {
				plan, known := p.PlanTruthTest(id)
				if !known || plan.Mode == TruthRuntime {
					return transferStep{}, false
				}
				step.more = step.more || plan.Mode != TruthTrue
				if plan.Mode == TruthFalse {
					continue
				}
			} else if v.IsError {
				step.escaping = append(step.escaping, id)
				continue
			}
			step.normal = append(step.normal, id)
		}
		if len(leaves) > 1 && len(step.normal)-start == len(leaves) {
			step.normal = append(step.normal[:start], member)
		}
	}
	return step, true
}

// A terminal continuation returns immediately. Both paths must be admitted.
func (p IndexedProgram) checkExitOperand(expected TypeID, exit terminalExit, selected map[ExprID]CallCandidateResult) ([]TypeID, bool, *Diagnostic) {
	if !exit.at.Valid() || !p.typedCallValue(expected) {
		return nil, false, nil
	}
	step, ok := p.transferStep(p.returnType(exit.returnValue, selected), len(exit.rest) > 0, exit.propagate)
	if !ok {
		return nil, false, nil
	}
	values := append(step.normal, step.escaping...)
	for _, id := range values {
		if got, d := p.admitReturn(expected, id, exit.at); !got.Valid() {
			return nil, false, d
		}
	}
	return values, step.more, nil
}

func (exit terminalExit) next() terminalExit {
	exit.returnValue = exit.rest[0]
	exit.rest = exit.rest[1:]
	return exit
}

func (p IndexedProgram) checkTerminal(expected TypeID, exit terminalExit, selected map[ExprID]CallCandidateResult) *Diagnostic {
	for {
		_, more, d := p.checkExitOperand(expected, exit, selected)
		if !more {
			return d
		}
		exit = exit.next()
	}
}
