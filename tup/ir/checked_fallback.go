package ir

import "github.com/rowland/tuppence/tup/ast"

// FallbackTests describes the final len(tests)+1 operations. Only the
// preceding definitions are unconditional. The last operand supplies its
// value without a truth test. As with Operations, treat the slice as frozen.
func (b *CheckedBody) FallbackTests() []TruthPlan { return b.fallback }

func (b *CheckedBody) resultOperand(i int) bool {
	return i+1 == b.Result || b.fallbackStart > 0 && i+1 >= b.fallbackStart && i+1 < b.Result
}

// Reuse the same bound sites and operation builder as ordinary returns.
// Eligibility is checked after calls acquire their selected signatures.
func (r bodyReads) observeFallback(operands []ast.Expression, exit terminalExit) *CheckedBody {
	b := r.prefix
	if len(operands) < 2 || b.Unsupported.Valid() {
		return nil
	}
	plan, ok := r.p.PlanTruthTest(r.fn.Result)
	if !ok || plan.Mode == TruthRuntime {
		return nil
	}
	b.fallbackStart = len(b.Operations) + 1
	for i, expr := range operands {
		if i > 0 {
			exit = exit.next()
			b.fallback = append(b.fallback, plan)
		}
		if !exit.call.Valid() && exit.typ != r.fn.Result {
			return nil
		}
		before := len(b.Operations)
		b.observe(r.p, *r.fn, expr, exit.call, true, r.env)
		if b.Unsupported.Valid() || len(b.Operations) != before+1 {
			return nil
		}
	}
	return b
}

// No conversions or dynamic tags in this executable subset. In particular
// the semantic result of a skipped arm need not match the declared type:
// withhold execution rather than diagnosing it as a reachable return.
func (p IndexedProgram) validFallback(fn Function, b *CheckedBody) bool {
	if b.fallbackStart <= 0 || b.fallbackStart >= len(b.Operations) || len(b.fallback) != len(b.Operations)-b.fallbackStart {
		return false
	}
	if b.isEntry() || b.Unsupported.Valid() || b.BareReturn || fn.Generic || fn.ResultPending || b.Result != len(b.Operations) || len(b.fallback) >= b.Result || !p.checkedScalar(fn.Result) {
		return false
	}
	plan, ok := p.PlanTruthTest(fn.Result)
	if !ok || plan.Mode == TruthRuntime {
		return false
	}
	for _, test := range b.fallback {
		if test != plan {
			return false
		}
	}
	for i, op := range b.Operations {
		if !b.resultOperand(i) {
			if op.Name == "" {
				return false
			}
			continue
		}
		if op.Name != "" || op.Result != fn.Result || op.Choice != nil || op.Index != nil || op.Integer != nil || op.StringLiteral != nil || op.Sizeof != 0 {
			return false
		}
		for _, u := range op.Uses {
			if u.Name == "" {
				return false
			}
		}
	}
	return true
}
