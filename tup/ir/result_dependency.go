package ir

type argumentDomain uint8

const (
	invalidTerms argumentDomain = iota
	pendingErrors
	boundTerms
)

func (p IndexedProgram) argumentDomain(args []CallArgument) argumentDomain {
	c := typeCheck{seen: make(map[TypeID]bool), allowOpaque: true}
	for _, arg := range args {
		if arg.Type.Valid() && !c.accepts(p, arg.Type) {
			return invalidTerms
		}
	}
	if c.openError {
		return pendingErrors
	}
	return boundTerms
}

// Suspend the entire overload set rather than promoting a fallback when
// specialization must wait. Fixed-only calls keep their coverage diagnostics.
func (p IndexedProgram) callDomain(call CallExpr) argumentDomain {
	for _, arg := range call.Arguments {
		if !p.validEnumArgument(call.Scope, arg) {
			return invalidTerms
		}
	}
	domain := p.argumentDomain(call.Arguments)
	if domain != pendingErrors {
		return domain
	}
	for pos := range p.visibleFunctions(call) {
		if p.functionAt(pos).Generic {
			return pendingErrors
		}
	}
	return boundTerms
}

// Signal the existing postorder walk so that an enclosing consumer cannot
// reconstruct this expression. The signal never enters a published call.
func (s parsedCallSite) suspend() {
	if s.blocked != nil {
		*s.blocked = true
	}
}

// Selection needs the completed argument even for a fixed constructor.
// A private probe also registers the producer that can resume this body.
func (p IndexedProgram) suspendOpenArgument(site parsedCallSite, args []CallArgument) bool {
	for _, arg := range args {
		if v, ok := p.findType(arg.Type); ok && p.errorMarker(v) >= 0 {
			if site.await != nil && !site.await.Valid() {
				*site.await = arg.Type
			}
			site.suspend()
			return true
		}
	}
	return false
}
