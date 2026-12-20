package ir

import (
	"maps"

	"github.com/rowland/tuppence/tup/ast"
)

type localTemplate struct {
	owner        FunctionID
	producer     ExprID // initializer of an immutable computed binding
	producerSpan Span   // parsed RHS, independent of the call ID
	computed     TypeID // fixed call result, never a literal template or capture
	Name         *ast.Identifier
	Initializer  ast.Expression
	folded       *CallArgument
	diagnosed    bool
}

func (l localTemplate) stringTemplate(owner FunctionID) bool {
	text, _ := l.Initializer.(*ast.StringLiteral)
	return text != nil && l.Name != nil && l.owner == owner
}

func immutableBinding(stmt ast.Statement) (*ast.Identifier, ast.Expression) {
	bind, _ := singleAssignment(stmt)
	if bind == nil || bind.Mut {
		return nil, nil
	}
	return bind.Left.(*ast.OrdinalAssignmentLHS).Identifiers[0], bind.Right
}

func signedInteger(value ast.Expression) bool {
	if sign, ok := value.(*ast.UnaryExpression); ok && sign != nil && (sign.Operator == ast.OpNegSign || sign.Operator == ast.OpPosSign) {
		value = sign.Expression
	}
	lit, ok := value.(*ast.IntegerLiteral)
	return ok && lit != nil
}

type templateEnvironment map[string]localTemplate

type templatePrefix struct {
	bindings templateEnvironment
	partial  bool // an opaque outer prefix may hide module values
}

func (outer templatePrefix) child(env templateEnvironment, locals localBindings) templatePrefix {
	if env != nil {
		return templatePrefix{bindings: maps.Clone(env), partial: outer.partial}
	}
	// Beyond an unsupported statement, keep known blockers but don't pass
	// through any literal or array facts from the incomplete prefix.
	blocked := templateEnvironment{}
	for name := range outer.bindings {
		blocked[name] = localTemplate{}
	}
	for name := range locals {
		blocked[name] = localTemplate{}
	}
	return templatePrefix{bindings: blocked, partial: true}
}

// A leaf function can share its declaration scope with its siblings. Use
// the innermost source function to distinguish their calls and initializers.
func (p IndexedProgram) templateFunction(at Span) FunctionID {
	// Empty ranges may lie on both sides of a shared boundary.
	if p.index != nil && at.Start < at.End {
		if spans, ok := p.index.functionSpans[at.File]; !ok || spans != nil {
			return spansOwner(p.Functions, spans, at)
		}
	}
	var id FunctionID
	var span Span
	for i := range p.Functions {
		fn := &p.Functions[i]
		if !fn.GeneratedConstructor && fn.Origin.Primary.contains(at) && (!id.Valid() || span.contains(fn.Origin.Primary)) {
			id, span = fn.ID, fn.Origin.Primary
		}
	}
	return id
}

func (p IndexedProgram) validTemplateOwner(caller Function, u LocalTemplateUse) bool {
	if p.templateFunction(u.Definition) != u.Owner || p.templateFunction(u.Initializer) != u.Owner {
		return false
	}
	for steps := 0; steps < len(p.Functions); steps++ {
		if caller.ID == u.Owner {
			return true
		}
		if namedParameterIndex(caller.Parameters, u.Name) >= 0 || u.Initializer.End > caller.Origin.Primary.Start {
			return false
		}
		d, _ := p.findDeclaration(caller.Declaration)
		scope, _ := p.findScope(d.Scope)
		parent, ok := p.bodyScopeFunction(scope)
		if !ok || !parent.Origin.Primary.contains(caller.Origin.Primary) {
			return false
		}
		caller = parent
	}
	return false
}

func templateValues(bind *ast.Assignment, lhs *ast.OrdinalAssignmentLHS) ([]ast.Expression, bool) {
	return ordinalValues(bind, lhs, false)
}

func ordinalValues(bind *ast.Assignment, lhs *ast.OrdinalAssignmentLHS, allowDiscard bool) ([]ast.Expression, bool) {
	if bind.Mut || lhs.RestOperator != nil {
		return nil, false
	}
	for _, id := range lhs.Identifiers {
		if id == nil || id.Name == "" || !allowDiscard && id.Name == "_" {
			return nil, false
		}
	}
	values := []ast.Expression{bind.Right}
	if len(lhs.Identifiers) > 1 {
		tuple, _ := bind.Right.(*ast.TupleLiteral)
		if tuple == nil || tuple.Labeled {
			return nil, false
		}
		values = nil
		for _, m := range tuple.Members {
			if m == nil || m.Label != nil || m.NumericLabel != "" {
				return nil, false
			}
			values = append(values, m.Value)
		}
	}
	return values, true
}

// Observe the RHS before binding any names. An empty entry masks an outer
// value even when this pass cannot represent the initializer.
func (env templateEnvironment) after(p *IndexedProgram, stmt ast.Statement, owner Function, write localWrite) templateEnvironment {
	if env == nil {
		return nil
	}
	// Branch declarations cannot escape into the surrounding scope.
	switch stmt.(type) {
	case *ast.FunctionCall, *ast.IfExpression:
		return env
	}
	bind, ok := stmt.(*ast.Assignment)
	if !ok || bind == nil {
		return nil
	}
	lhs, _ := bind.Left.(*ast.OrdinalAssignmentLHS)
	if lhs == nil || len(lhs.Identifiers) == 0 {
		return nil
	}
	ids := lhs.Identifiers
	breakout := len(ids) > 1
	values, supported := templateValues(bind, lhs)
	diagnosed := false
	var folds map[int]*CallArgument
	for i, v := range values {
		// Even after an unsupported sibling, check every initializer against
		// the original environment before masking the entire binding.
		// Ordinary single writes were checked before installing the value.
		if write.name == "" && p.diagnoseFold(v, env) {
			diagnosed = true
			supported = false
		}
		if !supported || signedInteger(v) {
			continue
		}
		if a, ok := p.foldInteger(v, env); ok {
			if folds == nil {
				folds = make(map[int]*CallArgument)
			}
			folds[i] = &a
		} else if _, _, ok := fieldDefaultLiteral(v); !ok {
			supported = false
		}
	}
	var failure Diagnostic
	// A same-scope parameter cannot be rebound, even when its replacement
	// is not representable as a literal template. Check the RHS first.
	if !breakout && write.bind != nil && write.name == "" && !diagnosed {
		failure = parsedCallDiagnostic(parsedFunctionOriginNode(ids[0], p.SourceFiles), "BODY_BINDING_UNSUPPORTED", "local binding overlaps parameter "+ids[0].Name)
	}
	if supported && len(ids) != len(values) {
		failure = parsedCallDiagnostic(bindingSite(bind, p.SourceFiles), "BODY_BINDING_ARITY", "positional binding count does not match tuple length")
	}
	for j, id := range ids {
		if !supported || failure.Code != "" {
			break
		}
		old, seen := env[id.Name]
		seen = seen && old.owner == owner.ID && (breakout || write.seen)
		at := parsedFunctionOriginNode(id, p.SourceFiles)
		// A planned local already excludes same-scope parameters. An arm
		// may shadow an enclosing parameter just like any other outer name.
		parameter := write.name == "" && namedParameterIndex(owner.Parameters, id.Name) >= 0
		switch {
		case seen && old.Name == nil:
			// An unmodeled initializer (including mutable state) stays opaque.
			supported = false
		case parameter:
			failure = parsedCallDiagnostic(at, "BODY_BINDING_UNSUPPORTED", "local binding overlaps parameter "+id.Name)
		case breakout && seen:
			failure = parsedCallDiagnostic(at, "BODY_DUPLICATE_BINDING", "duplicate local binding "+id.Name)
		default:
			env[id.Name] = localTemplate{owner: owner.ID, Name: id, Initializer: values[j], folded: folds[j]}
		}
	}
	if failure.Code != "" {
		p.Diagnostics = append(p.Diagnostics, failure)
	}
	if !supported || failure.Code != "" {
		for _, id := range ids {
			if id != nil {
				env[id.Name] = localTemplate{owner: owner.ID, diagnosed: diagnosed || failure.Code != ""}
			}
		}
	}
	return env
}
