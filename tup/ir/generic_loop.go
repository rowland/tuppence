package ir

import (
	"reflect"
	"slices"
)

// loopInteger admits only one declaration-owned binder alongside fixed
// Int parameters. Substitute in a detached frame, preserving the result.
func loopFrame(f Function, integer TypeID) Function {
	f.Parameters = slices.Clone(f.Parameters)
	for i := range f.Parameters {
		f.Parameters[i].Type = integer
	}
	f.Generic = false
	f.GenericParameters = nil
	f.Requirements = nil
	f.OpenCalls = nil
	return f
}

func (p *IndexedProgram) checkIntegerLoop(body parsedCallBody) bool {
	n, projection := loopExpression(body.declaration)
	f := p.Functions[body.index]
	projected := n != nil && projection != nil || n == nil && namedLoopTerminal(body.declaration)
	if !projected || !f.Generic ||
		len(f.Requirements) == 0 || len(f.FieldRequirements) != 0 {
		return false
	}
	integer, _, eligible := p.loopInteger(f, body.callScope)
	if !eligible {
		return false
	}
	body.integerBinder = f.GenericParameters[0]
	if namedParameterIndex(f.Parameters, body.integerBinder) >= 0 {
		return false
	}

	trial := p.guardProbe()
	trial.Functions[body.index] = loopFrame(f, integer)
	if !trial.checkLoopBody(body) || len(trial.Diagnostics) != len(p.Diagnostics) || len(trial.Types) != len(p.Types) {
		return false
	}
	f.loop = trial.Functions[body.index].loop
	trial.Functions[body.index] = f
	if !trial.validLoopBody(f) {
		return false
	}
	p.publishProbe(trial)
	return true
}

// Replay open terms from the same one-based reads as the concrete regions.
// A slot initialized from a literal is fixed Int; a read of a binder stays
// open even though its specialized representation is also Int.
func (p IndexedProgram) validLoopTerms(f Function, evidence []GenericOperationEvidence) bool {
	l := f.loop
	d, ok := p.findDeclaration(f.Declaration)
	integer := l.Integer
	text := f.Result != integer
	if !ok || len(f.FieldRequirements) != 0 || evidence != nil && len(evidence) != len(f.Requirements) ||
		len(l.Initial) != len(l.Step) || len(l.names) != len(l.Initial) {
		return false
	}
	var binder TypeID
	frame := f
	frame.Parameters = slices.Clone(f.Parameters)
	// Several open signatures can select the very same Int provider.
	// Check the binding as well as the type before matching a requirement.
	read := func(u BodyUse) TypeID {
		if u.Name == "" || u.Definition != 0 || u.Parameter <= 0 || u.Parameter > len(frame.Parameters) || frame.Parameters[u.Parameter-1].Name != u.Name {
			return 0
		}
		return frame.Parameters[u.Parameter-1].Type
	}
	for _, a := range f.Parameters {
		if a.Default.Valid() || a.Name == f.GenericParameters[0] {
			return false
		}
		if a.Type != integer {
			binder = a.Type
		}
	}
	m := genericArgumentMatch{TypeArguments: []TypeID{integer}}
	providers := make([]FunctionID, len(f.Requirements))
	for i, req := range f.Requirements {
		id, _, _ := p.checkDirectOperation(f, req, d.Scope, m, 0)
		if !id.Valid() || evidence != nil && evidence[i] != (GenericOperationEvidence{Candidate: f.ID, Operation: id}) {
			return false
		}
		providers[i] = id
	}
	matches := func(needed OperationRequirement, op BodyOperation) bool {
		i := slices.IndexFunc(f.Requirements, func(req OperationRequirement) bool { return sameTupleOperation(req, needed) })
		return i >= 0 && providers[i] == op.Plan.Function
	}

	positional := func(op BodyOperation) (CallExpr, bool) {
		call, ok := p.findCall(op.Call)
		if !ok || call.Qualifier != "" || call.Shorthand || call.hasReceiver() || len(call.SelectorTypes) != 0 || len(call.Arguments) != 2 || len(op.Uses) != 2 {
			return CallExpr{}, false
		}
		for _, a := range call.Arguments {
			if a.Name != "" || a.Ordinal != nil {
				return CallExpr{}, false
			}
		}
		return call, true
	}
	binary := func(op BodyOperation, result TypeID) bool {
		call, ok := positional(op)
		provider, found := p.findFunction(op.Plan.Function)
		if !ok || !found || provider.Generic {
			return false
		}
		needed := OperationRequirement{Name: call.Name, Result: result, Effect: EffectPure}
		for i, u := range op.Uses {
			if u.Definition != 0 {
				return false
			}
			if u.Parameter == 0 {
				if call.Arguments[i].IntegerLiteral == nil {
					return false
				}
				needed.appendArgument(call.Arguments[i])
			} else {
				term := read(u)
				if !term.Valid() {
					return false
				}
				needed.appendArgument(CallArgument{Type: term})
			}
		}
		if !slices.Contains(needed.Parameters, binder) {
			return result == op.Result
		}
		return matches(needed, op)
	}
	comparison := func(r CheckedRegion) bool {
		return len(r.Operations) == 1 && binary(r.Operations[0], r.Operations[0].Result)
	}
	edges := f.OpenCalls
	// Fixed calls are not binder requirements. Match the checked operation
	// at its source site, then replay definition-site selection as well.
	fixed := func(want OpenCall, at Span) bool {
		want.TypeArgument = binder
		want.Origin.Primary = at
		if len(edges) == 0 || !reflect.DeepEqual(edges[0], want) || !p.validOpenCall(f, edges[0]) {
			return false
		}
		edges = edges[1:]
		return true
	}
	// The concrete check proved the comparison producer, truth and both
	// arms. Check that neither arm nor the left operand needed an implicit
	// substitution of the binder for a fixed Int.
	choice := func(ops []BodyOperation) bool {
		if !text || len(ops) < 2 || len(ops) > 3 {
			return false
		}
		i := len(ops) - 2
		c := ops[i].Choice
		use := ops[i+1]
		_, ok := positional(use)
		provider, found := p.findFunction(use.Plan.Function)
		if c == nil || !ok || !found || provider.Generic || use.Result != integer || use.Uses[1].Definition != i+1 {
			return false
		}
		for _, arm := range []BodyOperation{c.True, c.False} {
			if arm.Integer == nil && (len(arm.Uses) != 1 || read(arm.Uses[0]) != integer) {
				return false
			}
		}
		if i == 0 {
			return read(use.Uses[0]) == integer
		}
		// A helper result is fixed only if the open and specialized calls
		// select the same declaration with the same argument terms.
		helper := ops[0]
		call, ok := positional(helper)
		if !ok || helper.Result != integer || use.Uses[0].Definition != 1 || read(helper.Uses[0]) != binder || read(helper.Uses[1]) != integer {
			return false
		}
		return fixed(OpenCall{Name: call.Name, Callee: helper.Plan.Function, Arguments: []TypeID{binder, integer}, Result: integer}, helper.Origin)
	}
	// Replay both sides of each guard before publishing the next binding.
	guards := l.Guards
	constructed := false
	for i := 0; i <= len(l.Prefix); i++ {
		for len(guards) > 0 && guards[0].After == i {
			g := guards[0]
			if !text || !comparison(g.Condition) || g.Right != nil && !comparison(*g.Right) {
				return false
			}
			guards = guards[1:]
		}
		if i == len(l.Prefix) {
			break
		}
		local := l.Prefix[i]
		ops := local.Value.Operations
		term := integer
		if len(ops) == 0 {
			return false
		}
		op := ops[0]
		if len(ops) != 1 {
			if !choice(ops) {
				return false
			}
		} else if op.StringLiteral != nil {
			if !text || op.Result != f.Result {
				return false
			}
			term = f.Result
		} else if call, found := p.findCall(op.Call); found && call.Name == "new" {
			if namedParameterIndex(frame.Parameters, f.GenericParameters[0]) >= 0 || call.Qualifier != "Int" || p.callConstructorType(call) != integer || len(call.SelectorTypes) != 0 ||
				len(call.Arguments) != 1 || call.Arguments[0].IntegerLiteral == nil || !matches(integerConstructorRequirement(binder, call.Arguments[0], call.Origin), op) {
				return false
			}
			constructed = true
			term = binder
		} else if text && op.Result != integer {
			if !comparison(local.Value) {
				return false
			}
			term = op.Result
		} else if !binary(op, integer) {
			return false
		}
		if !bindLoopName(&frame, len(f.Parameters), local.Name, term) {
			return false
		}
	}
	if !constructed || len(guards) != 0 || text && (l.indexSource() < 0 || l.Construction == nil) {
		return false
	}
	// Each stage sees only the preceding normal exits. Consume open calls
	// in one source-ordered stream, even when providers repeat across stages.
	for ; l != nil; l = l.Next {
		outer := frame
		terms := make([]TypeID, len(l.Initial))
		for i, init := range l.Initial {
			if len(init.Operations) != 1 {
				return false
			}
			op := init.Operations[0]
			if op.Call != 0 || op.Sizeof != 0 {
				return false
			}
			term := integer
			if op.Reserve != nil {
				if !text || len(op.Uses) > 1 || len(op.Uses) == 1 && read(op.Uses[0]) != integer {
					return false
				}
				term = op.Result
			} else if op.Integer == nil {
				if len(op.Uses) != 1 {
					return false
				}
				term = read(op.Uses[0])
				if !term.Valid() {
					return false
				}
			}
			terms[i] = term
		}
		frame, ok = l.frameWithTerms(outer, terms)
		if !ok || terms[l.Result] != l.slotType(l.Result, 0) || !comparison(l.Condition) {
			return false
		}
		// Regions number definitions independently. Only their final terms
		// enter the frame seen by the next local and the loop step.
		base := len(frame.Parameters)

		for _, local := range l.Locals {
			ops := local.Value.Operations
			// The concrete validator proves the collection, fallback, index provider
			// and payload. Its Int key must also be fixed before substitution.
			if text && len(ops) == 1 && (len(edges) == 0 || !edges[0].UFCS) {
				op := ops[0]
				if op.Index != nil {
					if len(op.Uses) != 2 || read(op.Uses[0]) != f.Result || read(op.Uses[1]) != integer ||
						!fixed(OpenCall{Name: "index", IndexFallback: true, Callee: op.Index.Function, Arguments: []TypeID{f.Result, integer}, Result: op.Result}, op.Index.Access) {
						return false
					}
				} else if op.Result != integer || !binary(op, integer) {
					return false
				}
				if !bindLoopName(&frame, base, local.Name, op.Result) {
					return false
				}
				continue
			}
			if len(ops) == 0 || len(ops) > len(edges) {
				return false
			}
			for i, op := range ops {
				edge := edges[i]
				if !p.validLoopReceiver(f, binder, ops, i, edge, read) {
					return false
				}
				if i > 0 && edges[i-1].Result != edge.Arguments[0] {
					return false
				}
				// Only deferred receiver operations consume outer evidence.
				if !edge.Callee.Valid() && !matches(OperationRequirement{Name: edge.Name, UFCS: true, Parameters: edge.Arguments, Result: edge.Result, Effect: EffectPure}, op) {
					return false
				}
			}
			if !bindLoopName(&frame, base, local.Name, edges[len(ops)-1].Result) {
				return false
			}
			edges = edges[len(ops):]
		}
		for i, r := range l.Step {
			if len(r.Operations) != 1 {
				return false
			}
			op := r.Operations[0]
			if text && op.Shift != nil {
				s := op.Shift
				if len(op.Uses) != 2 || read(op.Uses[0]) != terms[i] || read(op.Uses[1]) != s.Element ||
					!fixed(OpenCall{Name: s.Operator, Callee: s.Callee, Arguments: []TypeID{s.Input, s.Element}, Result: op.Result}, op.Origin) {
					return false
				}
			} else if !op.Call.Valid() {
				// A direct carried read (e.g. the computed index), not a
				// layout query whose input need not match its result.
				if op.Sizeof != 0 || len(op.Uses) != 1 || read(op.Uses[0]) != terms[i] {
					return false
				}
			} else if !binary(op, terms[i]) {
				return false
			}
		}
		if text {
			c := l.Construction
			if c == nil || !fixed(OpenCall{Name: "new", Qualifier: c.TypeName, Callee: c.Function, Arguments: []TypeID{terms[l.Result]}, Result: f.Result}, c.Origin) {
				return false
			}
		}
		if l.continues() && !l.extendOuterWithTerms(&outer, terms) {
			return false
		}
		frame = outer
		// stageUses matched these reads to the checked terminal (including
		// the test and both arms). Its lexical plans must apply without
		// substituting Int for any open operand.
		for _, u := range l.terminalReads {
			if u.Parameter != 0 {
				if term := read(u); !term.Valid() || term == binder {
					return false
				}
			}
		}
	}
	return len(edges) == 0
}

func (p IndexedProgram) validLoopReceiver(f Function, binder TypeID, ops []BodyOperation, i int, edge OpenCall, read func(BodyUse) TypeID) bool {
	op := ops[i]
	call, ok := p.findCall(op.Call)
	if !ok || !call.hasReceiver() || call.Qualifier != "" || call.Shorthand || len(call.SelectorTypes) != 0 ||
		!edge.UFCS || edge.TypeArgument != binder || edge.Name != call.Name || edge.Origin.Primary != op.Origin ||
		call.Origin.Primary != op.Origin || len(edge.Origin.DerivedFrom) != 0 || !p.validOpenCall(f, edge) ||
		len(op.Uses) != len(edge.Arguments) || len(call.Arguments) != len(op.Uses) {
		return false
	}
	for j, u := range op.Uses {
		a := call.Arguments[j]
		if a.Name != "" || a.Ordinal != nil || a.Type != f.loop.Integer {
			return false
		}
		if j == 0 && i > 0 {
			if u.Definition != i || u.Parameter != 0 || a.FromCall != ops[i-1].Call {
				return false
			}
		} else if read(u) != edge.Arguments[j] {
			return false
		}
	}
	if !edge.Callee.Valid() {
		return true
	}
	provider, found := p.findFunction(edge.Callee)
	// The ordinary region validator replays the helper's own evidence.
	return found && provider.Valid() && provider.Conditional != nil && op.Plan.Function == edge.Callee
}
