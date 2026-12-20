package ir

import "github.com/rowland/tuppence/tup/ast"

func singleAssignment(stmt ast.Statement) (*ast.Assignment, string) {
	bind, ok := stmt.(*ast.Assignment)
	if !ok || bind == nil {
		return nil, ""
	}
	lhs, ok := bind.Left.(*ast.OrdinalAssignmentLHS)
	if !ok || lhs == nil || len(lhs.Identifiers) != 1 || lhs.RestOperator != nil {
		return nil, ""
	}
	if id := lhs.Identifiers[0]; id == nil || id.Name == "" || id.Name == "_" {
		return nil, ""
	}
	return bind, lhs.Identifiers[0].Name
}

// A name points at the value visible now. Aliases copy that value, never
// the right to rebind the original name.
type localBinding struct {
	mutable bool
	// Optional array provenance. Scalar facts live in the template environment.
	callDependent bool // Resolve this series in the postorder call pass.
	failed        bool // The producer already reported an error.
	source        ast.Expression
	root          ast.Expression // first initializer of a mutable series, also on snapshots
	// Only present on the transition returned by observe, never on aliases.
	assignment ast.Expression
	template   *ast.ArrayLiteral
}
type localBindings map[string]localBinding

func (l localBindings) maskBreakout(stmt ast.Statement) {
	bind, _ := stmt.(*ast.Assignment)
	if bind == nil {
		return
	}
	// Named breakouts are opaque values, but their destination names still
	// shadow outer bindings when an incomplete prefix is passed to a child.
	if named, ok := bind.Left.(*ast.LabeledAssignmentLHS); ok && named != nil {
		for _, field := range named.Renames {
			if r, ok := field.(*ast.RenameIdentifier); ok && r != nil && r.Identifier != nil && r.Identifier.Name != "_" {
				l[r.Identifier.Name] = localBinding{}
			}
		}
		return
	}
	lhs, _ := bind.Left.(*ast.OrdinalAssignmentLHS)
	if lhs != nil && (len(lhs.Identifiers) != 1 || lhs.RestOperator != nil) {
		for _, id := range lhs.Identifiers {
			if id != nil {
				l[id.Name] = localBinding{}
			}
		}
	}
}

// The keys of locals are declarations in this body, even when neither a
// template nor an array value is available. Captures live in the enclosing
// template prefix, not here. Mutability belongs to the name, not its value.
type localWrite struct {
	arrayScope arrayNames
	bind       *ast.Assignment
	name       string // empty for non-locals (including parameter overlaps)
	old        localBinding
	seen       bool
}

func (locals localBindings) planWrite(stmt ast.Statement, fn Function) localWrite {
	bind, name := singleAssignment(stmt)
	if bind == nil || namedParameterIndex(fn.Parameters, name) >= 0 {
		return localWrite{bind: bind}
	}
	old, seen := locals[name]
	return localWrite{bind: bind, name: name, old: old, seen: seen}
}

// Only the call pass knows whether a producer returns an array. Defer
// dependent aliases and mutable versions along with the direct call.
func (w localWrite) deferred(rhs localBinding) bool {
	_, call := w.bind.Right.(*ast.FunctionCall)
	return call || w.old.callDependent || rhs.callDependent
}

func (w localWrite) allowed() bool {
	return !w.seen || canReassign(w.old.mutable, w.bind)
}

func canReassign(mutable bool, bind *ast.Assignment) bool {
	return mutable && !bind.Mut
}

// Check the RHS against the preceding environment even for rejected writes.
// Only diagnostic presentation depends on the original value's category.
func (p *IndexedProgram) rejectWrite(w localWrite, env templateEnvironment) bool {
	if w.allowed() {
		return false
	}
	p.diagnoseFold(w.bind.Right, env)
	p.reportRejectedWrite(w)
	return true
}

// Checked regions already diagnose folds while walking the entire RHS.
func (p *IndexedProgram) reportRejectedWrite(w localWrite) {
	at := bindingSite(w.bind, p.SourceFiles)
	code, msg := "BODY_DUPLICATE_BINDING", "duplicate local binding "+w.name
	if w.old.source != nil {
		at = parsedFunctionOriginNode(w.bind.Right, p.SourceFiles)
		code = "ARRAY_IMMUTABLE"
		if w.old.mutable {
			code = "ARRAY_MUT_REDECLARED"
		}
		msg = arrayBindingMessage(code)
	}
	p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(at, code, msg))
}
