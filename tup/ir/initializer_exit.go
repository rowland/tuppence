package ir

import "github.com/rowland/tuppence/tup/ast"

// Private body analysis retries only while waiting on an unresolved type.
// A stopped continuation has no binding, not a fabricated success type.
type initializerFlow struct {
	await    TypeID
	escaped  []TypeID
	stopped  bool
	deferred map[string]TypeID // after an unconditional exit, wait only on a read
}

// A branch tail contributes to a join but need not produce its own value.
// A binding or argument, in contrast, must supply one at the written site.
type valueUse struct {
	expr ast.Expression
	name string // empty for an argument
}

func (r bodyReads) noContinuation(use valueUse) TypeID {
	r.flow.stopped = true
	if use.expr == nil {
		return 0
	}
	if r.branches != nil {
		r.branches.complete = false
	}
	p := r.p
	code, what := "BODY_ARGUMENT_NO_VALUE", "argument"
	if use.name != "" {
		code, what = "BODY_INITIALIZER_NO_VALUE", "initializer"
	}
	if _, ok := use.expr.(*ast.IfExpression); ok {
		what = "conditional " + what
	}
	at := parsedFunctionOriginNode(use.expr, p.SourceFiles)
	p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(at, code, what+" produces no value: every reachable path exits the function"))
	return 0
}

// Resolve only the current operand. The transfer step decides whether a
// fallback needs evidence, independently of checking its written syntax.
func (r bodyReads) transferOperandStep(exit terminalExit, name string) (transferStep, bool) {
	p, flow := r.p, r.flow
	if !exit.at.Valid() {
		return transferStep{}, false
	}
	id := exit.typ
	if exit.call.Valid() {
		call, ok := p.findCall(exit.call)
		if !ok || call.Indirect != nil {
			return transferStep{}, false
		}
		id, _ = p.resolvedCallResult(call, true)
	}
	if src, ok := p.findType(id); ok && p.errorMarker(src) >= 0 {
		if flow.stopped && name != "" {
			flow.deferBinding(name, id)
		} else if !flow.await.Valid() {
			flow.await = id
		}
		return transferStep{}, false
	}
	return p.transferStep(id, len(exit.rest) > 0, exit.propagate)
}

// Bindings and arguments share the normal join and the enclosing exit.
// An argument has no local name and is needed immediately for selection.
func (r bodyReads) continuingType(exit terminalExit, use valueUse) TypeID {
	p, flow := r.p, r.flow
	var normal []TypeID
	at := exit.at
	for {
		step, ok := r.transferOperandStep(exit, use.name)
		if !ok {
			return 0
		}
		// Continue typing independent bindings after an unconditional exit,
		// but none of their transfers can leave this function.
		if !flow.stopped {
			for _, id := range step.escaping {
				got, d := p.admitReturn(r.fn.Result, id, exit.at)
				if d != nil {
					p.Diagnostics = append(p.Diagnostics, *d)
				}
				if !got.Valid() {
					return 0
				}
				flow.escaped = append(flow.escaped, got)
			}
		}
		normal = append(normal, step.normal...)
		if !step.more {
			break
		}
		exit = exit.next()
	}
	if len(normal) == 0 {
		return r.noContinuation(use)
	}
	return p.joinContinuations(at, normal)
}

// Function exits never participate in the value of a conditional or fallback.
func (p *IndexedProgram) joinContinuations(at Origin, normal []TypeID) TypeID {
	// Equal normal paths keep their original type. Once a join is needed,
	// flattening cannot turn an untested singleton union into a concrete value.
	same := true
	for _, id := range normal[1:] {
		if !p.exactValueType(normal[0], id) {
			same = false
			break
		}
	}
	if same {
		return normal[0]
	}
	members := p.unionMembers(normal, nil)
	b := p.bodyTupleBuilder()
	id := b.shape(*p, Type{Kind: TypeUnion, Elements: members, Origin: at})
	if b.err != nil || !id.Valid() {
		return 0
	}
	p.publishBodyTuples(*b.extra)
	return id
}

// Install after the RHS has been read in the preceding lexical environment.
// Ordinary bodies and conditional arms share producer and alias evidence.
func (r bodyReads) installBinding(write localWrite, block *ast.BlockBody, index, before int, computed templateEnvironment, continuing TypeID, alias localTemplate) {
	r.p.installLocal(write, block, index, *r.fn, r.scope, r.locals, r.p.Diagnostics[before:], computed)
	if continuing.Valid() && r.env != nil {
		r.env[write.name] = localTemplate{owner: r.fn.ID, computed: continuing}
	} else if alias.computed.Valid() {
		r.env[write.name] = alias
	}
}
func (flow *initializerFlow) deferBinding(name string, id TypeID) {
	if flow.deferred == nil {
		flow.deferred = make(map[string]TypeID)
	}
	flow.deferred[name] = id
}
