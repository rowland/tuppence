package ir

// Keep the written link independent of the replaceable operation. The
// lexical environment carries the original producer for receiver lookup.
type bodyAlias struct {
	name       string
	definition Span
	source     BodyUse
}

// Read before installing the new name. A literal, failed definition or
// captured name is not a typed value of this straight-line frame.
func (p IndexedProgram) typedAlias(fn Function, env templateEnvironment, w localWrite) localTemplate {
	if env == nil || w.name == "" || w.seen || w.bind.Mut {
		return localTemplate{}
	}
	return p.typedRead(fn, env, parsedBareName(w.bind.Right))
}

func (src localTemplate) computedFor(owner FunctionID) bool {
	return src.owner == owner && src.computed.Valid() && !src.diagnosed && src.Name == nil
}

func (p IndexedProgram) typedRead(fn Function, env templateEnvironment, name string) localTemplate {
	if name == "" {
		return localTemplate{}
	}
	if src, seen := env[name]; seen {
		if src.computedFor(fn.ID) {
			return src
		}
		return localTemplate{}
	}
	if i := namedParameterIndex(fn.Parameters, name); i >= 0 {
		param := fn.Parameters[i]
		if !param.Rest && p.typedCallValue(param.Type) {
			return localTemplate{owner: fn.ID, computed: param.Type}
		}
	}
	return localTemplate{}
}

func (b *CheckedBody) observeAlias(p *IndexedProgram, fn Function, w localWrite, typ TypeID) {
	if b == nil || b.Unsupported.Valid() {
		return
	}
	at := parsedFunctionOriginNode(w.bind.Right, p.SourceFiles).Primary
	use, ok := b.reference(fn, parsedBareName(w.bind.Right), at)
	if !ok {
		b.Unsupported = at
		return
	}
	def := bindingSite(w.bind, p.SourceFiles).Primary
	b.aliases = append(b.aliases, bodyAlias{w.name, def, use})
	b.Operations = append(b.Operations, BodyOperation{Name: w.name, Definition: def, Origin: at, Result: typ, Effect: EffectPure, Uses: []BodyUse{use}})
}

// Receiver evidence names the original invocation. Each alias must refer
// strictly backwards, even when validating an untrusted operation table.
func (b *CheckedBody) sourceCall(use BodyUse, before int) ExprID {
	for use.Definition > 0 && use.Definition <= before {
		before = use.Definition - 1
		op := b.Operations[before]
		if op.Call.Valid() {
			return op.Call
		}
		if op.Name == "" || len(op.Uses) != 1 || op.Index != nil || op.Choice != nil {
			return 0
		}
		use = op.Uses[0]
	}
	return 0
}
