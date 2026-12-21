package ir

import (
	"strings"
	"testing"
)

func TestTupleProviderIdentity(t *testing.T) {
	const pair = "(left: Word, right: Word)"
	const swapped = "(right: Word, left: Word)"
	for _, tc := range []struct {
		name, provider, requirement string
		bad                         bool
	}{
		{"inferred", `add = fn(x: PAIR, y: PAIR) PAIR { x }`, `double[t]: fn(x: t) t { x + x }`, false},
		{"bound", `add = fn(x: PAIR, y: PAIR) PAIR { x }`, `Addable[a] = contract(
 add[a] = fn(a,a) a
)
double[t: Addable]: fn(x: t) t { x + x }`, false},
		{"wrong input", `add = fn(x: PAIR, y: SWAP) PAIR { x }`, `double[t]: fn(x: t) t { x + x }`, true},
		{"wrong result", `add = fn(x: PAIR, y: PAIR) SWAP { (0,0) }`, `double[t]: fn(x: t) t { x + x }`, true},
		{"named", `add = fn(x: Named, y: Named) Named { x }`, `double[t]: fn(x: t) t { x + x }`, true},
		{"wrong effect", `add = fx(x: PAIR, y: PAIR) PAIR { x }`, `double[t]: fn(x: t) t { x + x }`, true},
		{"caller only", "", `double[t]: fn(x: t) t { x + x }`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			replace := strings.NewReplacer("PAIR", pair, "SWAP", swapped)
			lib := replace.Replace(`Word: type(internal.I64)
Named = type(left: Word, right: Word)
` + tc.provider + "\n" + tc.requirement)
			src := replace.Replace(`(Word) = import("lib")
(double) = import("lib")
add = fn(x: PAIR,y: PAIR) PAIR { x }
run = fn(v: PAIR) PAIR { double(v) }`)
			p, d := buildSelectiveFunctions(t, "lib", lib, src)
			if !p.Valid() || len(p.Calls) == 0 {
				t.Fatal(d.Formatted)
			}
			call := p.Calls[len(p.Calls)-1]
			if call.Name != "double" {
				t.Fatal(p.Calls)
			}
			r := p.FindCallCandidatesWithResolution(call)
			if tc.bad {
				if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "GENERIC_OPERATION_MISSING" || len(r.Functions) != 0 || len(r.OperationEvidence) != 0 {
					t.Fatalf("%v %v", d.Formatted, r.OperationEvidence)
				}
				return
			}
			if len(d.Diagnostics) != 0 || len(r.Functions) != 1 || len(r.OperationEvidence) != 1 || len(r.GenericBindings) != 1 {
				t.Fatalf("%v %v", d.Formatted, r.OperationEvidence)
			}
			provider, ok := p.findFunction(r.OperationEvidence[0].Operation)
			actual := call.Arguments[0].Type
			if !ok || len(r.GenericBindings[0].TypeArguments) != 1 || r.OperationEvidence[0].Candidate != r.Functions[0] || provider.Origin.Primary.File != 1 || provider.Result == actual || provider.Parameters[0].Type == actual || r.GenericBindings[0].TypeArguments[0] != actual {
				t.Fatal("lost definition-site provider or original binding")
			}
		})
	}
}

// Check the literal requirement at the signature boundary, independently
// of executable generic body support.
func TestTupleProviderLiteral(t *testing.T) {
	sig := buildParsedSignatureTestProgram(t, `Bound[a] = contract(
 step[a] = fn(a, 1) a
)
keep[a: Bound] = fn(x: a, y: a) a { x }
`)
	req := sig.Functions[0].Requirements[0]
	const lib = `Word: type(internal.I64)
step = fn(x: (left: Word, right: Word), n: Word) (left: Word, right: Word) { x }
`
	const src = `(Word) = import("lib")
run = fn(v: (left: Word, right: Word)) (left: Word, right: Word) { v }`
	p, d := buildSelectiveFunctions(t, "lib", lib, src)
	if !p.Valid() || len(d.Diagnostics) != 0 {
		t.Fatal(d.Formatted)
	}
	step, _ := functionByName(p, "step")
	run, _ := functionByName(p, "run")
	p.ensureStorageConstructor(step.Parameters[1].Type)
	owner, _ := p.findDeclaration(step.Declaration)
	result, _ := p.findType(run.Result)
	call := CallExpr{Scope: owner.Scope, Name: req.Name, Origin: step.Origin, Arguments: []CallArgument{{Type: run.Result}, req.argument(1)}}
	for _, view := range []IndexedProgram{p, p.Query().program} {
		sel := view.FindCallCandidatesWithResolution(call)
		plan, ok := view.ResolveCallPlan(sel.Call, step.ID)
		if len(sel.Functions) != 1 || sel.Functions[0] != step.ID || !ok || len(plan.Arguments) != 2 || plan.Arguments[0].Adaptation != AdaptExact || plan.Arguments[1].Adaptation != AdaptLiteral {
			t.Fatal("expected exact tuple and adapted literal before provider validation")
		}
		id, ambiguous, deferred := view.resolveRequiredCall(run.ID, req, call, result)
		if step.Result == run.Result || id != step.ID || ambiguous || deferred {
			t.Errorf("wanted provider %d, got %d ambiguous=%v deferred=%v", step.ID, id, ambiguous, deferred)
		}
	}
}
