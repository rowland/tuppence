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

// Bindings and arguments share the normal join and the enclosing exit.
// An argument has no local name and is needed immediately for selection.
func (p *IndexedProgram) continuingType(expected TypeID, exit terminalExit, flow *initializerFlow, name string) TypeID {
	var normal []TypeID
	at := exit.at
	for {
		if !exit.at.Valid() {
			return 0
		}
		id := exit.typ
		if exit.call.Valid() {
			call, ok := p.findCall(exit.call)
			if !ok || call.Indirect != nil {
				return 0
			}
			id, _ = p.resolvedCallResult(call, true)
		}
		if src, ok := p.findType(id); ok && p.errorMarker(src) >= 0 {
			if flow.stopped && name != "" {
				flow.deferBinding(name, id)
			} else if !flow.await.Valid() {
				flow.await = id
			}
			return 0
		}
		step, ok := p.transferStep(id, len(exit.rest) > 0, exit.propagate)
		if !ok {
			return 0
		}
		// Continue typing independent bindings after an unconditional exit,
		// but none of their transfers can leave this function.
		if !flow.stopped {
			for _, id := range step.escaping {
				got, d := p.admitReturn(expected, id, exit.at)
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
		flow.stopped = true
		return 0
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
