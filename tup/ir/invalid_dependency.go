package ir

import "github.com/rowland/tuppence/tup/ast"

// A failed read depends on an already diagnosed expression. An opaque local
// or an incomplete lexical path is not evidence of an undefined name.
type bodyReads struct {
	branches      *branchCollector
	transfers     argumentTransfers // approved transfer leaves of this body
	flow          *initializerFlow
	comparisons   loopComparisons // prior concrete prefix slots only
	integerBinder string          // private Int specialization of a loop binding

	bindingRHS  ast.Expression // explicit construction at the root of a fixed region binding
	prefix      *CheckedBody
	operands    operandResults
	computed    map[ExprID]bool
	moduleNames map[string]int
	p           *IndexedProgram
	fn          *Function
	scope       ScopeID
	locals      localBindings
	env         templateEnvironment
	complete    bool
	consumed    bool  // a parent expression or binding needs this result
	regionOK    *bool // shared by the operand walk of a single switch region
	failedRead  *bool // a dependency already diagnosed by an earlier binding
	binding     *bindingProbe
	resolution  *[]Diagnostic // function-wide deferred call diagnostics in loop probes

	independentOperand bool // operator rewrite introduced only for region recovery
}

func (r bodyReads) failedName(name string) bool {
	failed := r.locals[name].failed || r.env[name].diagnosed
	if failed && r.flow != nil && !r.flow.await.Valid() {
		r.flow.await = r.flow.deferred[name]
	}
	if failed && r.failedRead != nil {
		*r.failedRead = true
	}
	return failed
}

// Arrays have no home provider. A failed lexical member blocks the call
// regardless of its arguments. Don't apply this rule to module qualifiers.
func (r bodyReads) failedArrayMember(receiver, member string) bool {
	if r.p == nil || r.fn == nil || !(r.locals[member].failed || r.env[member].diagnosed) {
		return false
	}
	id := r.env[receiver].computed
	if local, bound := r.locals[receiver]; bound {
		builder := arrayBuilder{p: r.p, owner: *r.fn}
		if array := builder.arrayBinding(local); array != nil {
			id = array.Type
		} else if _, reserved := local.source.(*ast.ArrayFunctionCall); reserved {
			return r.failedName(member)
		}
	} else if !id.Valid() {
		if i := namedParameterIndex(r.fn.Parameters, receiver); i >= 0 {
			id = r.fn.Parameters[i].Type
		}
	}
	typ, found := r.p.findType(id)
	return found && typ.Kind == TypeArray && r.failedName(member)
}

// Keep the first definition as a blocker, but never replace a previous
// value with a failed update.
func (r bodyReads) failedWrite(w localWrite, invalid bool) bool {
	if w.name == "" || r.fn.Generic {
		return false
	}
	// Check arithmetic siblings even if a read already failed.
	if !r.p.diagnoseFold(w.bind.Right, r.env) && !invalid {
		return false
	}
	if w.seen {
		return true
	}
	r.locals[w.name] = localBinding{failed: true, mutable: w.bind.Mut}
	if r.env != nil {
		r.env[w.name] = localTemplate{owner: r.fn.ID, diagnosed: true}
	}
	return true
}

// A stored call failure is reported by the final call pass. Observe
// its resolution now so a consumer cannot rebuild the rejected expression.
func (r bodyReads) call(site parsedCallSite, visit func(parsedCallSite)) bool {
	if r.p == nil {
		visit(site)
		return false
	}
	first, before := len(r.p.Calls), len(r.p.Diagnostics)
	var blocked bool
	site.blocked = &blocked
	visit(site)
	if blocked {
		return true
	}
	for _, d := range r.p.Diagnostics[before:] {
		if d.Severity == SeverityError {
			return true
		}
	}
	if r.consumed && len(r.p.Calls) > first {
		call := r.p.Calls[len(r.p.Calls)-1]
		if call.Valid() && call.Indirect == nil && call.Indexed == nil && !call.DeferredOwner.Valid() {
			result := r.p.FindCallCandidatesWithResolution(call)
			if result.OverloadAmbiguity != nil {
				return true
			}
			if len(result.Functions) == 0 {
				ds, _ := r.p.unresolvedCallDiagnostics(call, result, r.computed[call.ID])
				return len(ds) > 0
			}
		}
	}
	return false
}

func (r bodyReads) invalid(e ast.Expression, deferred *[]ast.Expression) bool {
	name := parsedBareName(e)
	if name == "" {
		return false
	}
	if _, ok := r.locals[name]; ok {
		return r.failedName(name)
	}
	if _, ok := r.env[name]; ok {
		return r.failedName(name)
	}
	if deferred != nil {
		*deferred = append(*deferred, e)
		return false
	}
	if r.moduleNames[name] != 0 || !r.complete || name == "it" || namedParameterIndex(r.fn.Parameters, name) >= 0 || r.fn.guardName(name) {
		return false
	}
	for s := range r.p.lexicalScopes(r.scope) {
		if n, _, _ := r.p.lexicalNameBindings(s, name); n != 0 {
			return false
		}
		if s.Function.Valid() {
			f, ok := r.p.bodyScopeFunction(s)
			if !ok || namedParameterIndex(f.Parameters, name) >= 0 {
				return false
			}
		}
		if !s.Parent.Valid() && (s.Kind == ScopeProlog || s.Initial) {
			at := parsedFunctionOriginNode(e, r.p.SourceFiles)
			if !at.Valid() {
				return false
			}
			r.p.Diagnostics = append(r.p.Diagnostics, parsedCallDiagnostic(at, "BODY_UNDEFINED_IDENTIFIER", "undefined identifier "+name))
			return true
		}
	}
	return false
}
