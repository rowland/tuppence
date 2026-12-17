package ir

import (
	"crypto/sha256"
	"reflect"
)

// Recheck the stored links against the completed snapshot. Syntax and the
// original bytes are not available here; those belong to the source boundary.
func (p IndexedProgram) validCheckedBody(fn Function) bool {
	b := fn.StraightLine
	if !p.validCheckedBodyStructure(fn, b) {
		return false
	}
	for _, op := range b.Operations {
		if op.Integer != nil {
			continue
		}
		call, _ := p.Calls.Find(op.Call)
		r := p.FindCallCandidatesWithResolution(call)
		f, ok := p.checkedTarget(r)
		if !ok {
			return false
		}
		plan, ok := p.ResolveCallPlan(r.Call, f.ID)
		if !ok || !reflect.DeepEqual(plan, op.Plan) || f.Result != op.Result || f.Effect != op.Effect {
			return false
		}
	}
	return b.effectOrUseError(fn.Effect) == nil
}

func (p IndexedProgram) validCheckedBodyStructure(fn Function, b *CheckedBody) bool {
	decl, ok := p.Declarations.Find(fn.Declaration)
	if !ok || b.Owner != fn.ID || fn.GeneratedConstructor || !p.straightLineSignature(fn) {
		return false
	}
	entry := decl.Scope == ScopeID(p.PrimaryModule) && decl.Name == "main"
	if entry != (b.EntrySourceSHA256 != [sha256.Size]byte{}) {
		return false
	}
	scope, found := p.functionBodyScope(fn.ID)
	if !found {
		scope = decl.Scope
	}
	if b.Scope != scope {
		return false
	}
	owner := fn.Origin.Primary
	if b.UnsupportedCall.Valid() {
		call, ok := p.Calls.Find(b.UnsupportedCall)
		if !ok || call.Scope != b.Scope || call.Origin.Primary != b.Unsupported {
			return false
		}
	}
	if b.Unsupported != (Span{}) {
		return b.Unsupported.Valid() && owner.contains(b.Unsupported) && b.Unsupported.Start < b.Unsupported.End && b.Result == 0 && len(b.Operations) == 0
	}
	if b.Result == 0 || b.Result != len(b.Operations) {
		return false
	}
	end := owner.Start
	for i, op := range b.Operations {
		if op.Name != "" {
			d := op.Definition
			if op.Name == "_" || b.definition(op.Name) != i+1 || namedParameterIndex(fn.Parameters, op.Name) >= 0 || !owner.contains(d) || d.Start < end || d.End <= d.Start || d.End-d.Start != uint32(len(op.Name)) || i+1 == b.Result {
				return false
			}
			end = d.End
		} else if op.Definition != (Span{}) {
			return false
		}
		if !owner.contains(op.Origin) || op.Origin.Start < end || op.Origin.Start >= op.Origin.End {
			return false
		}
		end = op.Origin.End
		if arg := op.Integer; arg != nil {
			if op.Name == "" || !validBodyInteger(*arg, op.Origin) || op.Call != 0 || len(op.Uses) != 0 || op.Result != 0 || op.Effect != 0 || !reflect.DeepEqual(op.Plan, ResolvedCallPlan{}) {
				return false
			}
			continue
		}
		call, ok := p.Calls.Find(op.Call)
		if !ok || call.Scope != b.Scope || call.Origin.Primary != op.Origin || call.Curry || call.Indirect != nil || call.Indexed != nil || call.DeferredOwner.Valid() || len(call.Arguments) != len(op.Uses) {
			return false
		}
		if b.shadowsHead(fn, i, call.Qualifier, call.Name) || i+1 == b.Result && fn.Result.Valid() && fn.Result != op.Result {
			return false
		}
		prev := op.Origin.Start
		for j, use := range op.Uses {
			if !op.Origin.contains(use.Origin) || use.Origin.Start < prev || use.Origin.End <= use.Origin.Start || use.Name != "" && use.Origin.End-use.Origin.Start != uint32(len(use.Name)) {
				return false
			}
			prev = use.Origin.End
			arg := call.Arguments[j]
			arg.Name, arg.Ordinal = "", nil // formal labels are checked by the plan
			switch {
			case use.Definition != 0:
				if use.Parameter != 0 || use.Definition < 1 || use.Definition > i {
					return false
				}
				def := b.Operations[use.Definition-1]
				if def.Name != use.Name || def.Integer == nil || !reflect.DeepEqual(*def.Integer, arg) {
					return false
				}
			case use.Parameter != 0:
				if use.Parameter < 1 || namedParameterIndex(fn.Parameters, use.Name)+1 != use.Parameter || arg != (CallArgument{Type: fn.Parameters[use.Parameter-1].Type}) {
					return false
				}
			default:
				if use.Name != "" || !validBodyInteger(arg, use.Origin) {
					return false
				}
			}
		}
	}
	return true
}

func validBodyInteger(a CallArgument, span Span) bool {
	l := a.IntegerLiteral
	if l == nil || !a.Valid() || !span.contains(l.Origin.Primary) {
		return false
	}
	s := l.Origin.Primary
	return s.End-s.Start == uint32(len(l.Text)) && (!a.LiteralNegated || s.Start > span.Start || l.Sign == IntegerLiteralSignNegative) && a == (CallArgument{IntegerLiteral: l, LiteralTemplate: true, Literal: LiteralInteger, LiteralApplicability: l.Applicability(), LiteralNegated: a.LiteralNegated})
}
