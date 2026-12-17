package ir

import (
	"crypto/sha256"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/rowland/tuppence/tup/ast"
)

// CheckedBody is local to one function. Positions and links are one-based;
// zero means absent. Unsupported identifies a failed attempt, never a prefix
// that a consumer could execute. Result is the final operation's position.
type CheckedBody struct {
	Owner             FunctionID
	Scope             ScopeID
	Unsupported       Span
	UnsupportedCall   ExprID            // diagnostic only: failed selection, never executable
	EntrySourceSHA256 [sha256.Size]byte // primary main only; no source buffers in IR
	Operations        []BodyOperation
	Result            int
}

type BodyOperation struct {
	Origin     Span
	Name       string
	Definition Span
	Integer    *CallArgument
	Call       ExprID
	Uses       []BodyUse
	Plan       ResolvedCallPlan
	Result     TypeID
	Effect     EffectKind
}

// Neither link is set for an inline integer.
type BodyUse struct {
	Origin                Span
	Name                  string
	Definition, Parameter int
}

func (b *CheckedBody) definition(name string) int {
	if name != "" {
		for i, op := range b.Operations {
			if op.Name == name {
				return i + 1
			}
		}
	}
	return 0
}

// Only bindings before the call are visible, including on an assignment RHS.
func (b *CheckedBody) shadowsHead(fn Function, before int, qualifier, name string) bool {
	if qualifier != "" {
		name = qualifier
	}
	def := b.definition(name)
	return def != 0 && def <= before || namedParameterIndex(fn.Parameters, name) >= 0
}

func nilBodyNode(node ast.Node) bool {
	v := reflect.ValueOf(node)
	return node == nil || v.Kind() == reflect.Pointer && v.IsNil()
}

func (b *CheckedBody) observe(p *IndexedProgram, fn Function, node ast.Node, id ExprID, terminal bool) {
	if b == nil || b.Unsupported.Valid() {
		return
	}
	op := BodyOperation{}
	if n, ok := node.(*ast.Assignment); ok {
		// Assignment wrappers carry no span. Keep the identifier and RHS separately.
		if n == nil {
			b.Unsupported = fn.Origin.Primary
			return
		}
		if lhs, ok := n.Left.(*ast.OrdinalAssignmentLHS); ok && lhs != nil && len(lhs.Identifiers) > 0 && lhs.Identifiers[0] != nil {
			op.Definition = bindingSite(n, p.SourceFiles).Primary
		}
		name, expr := immutableBinding(n)
		if name == nil || namedParameterIndex(fn.Parameters, name.Name) >= 0 {
			b.Unsupported = op.Definition
			if !b.Unsupported.Valid() {
				b.Unsupported = fn.Origin.Primary
			}
			return
		}
		op.Name = name.Name
		node = expr
	}
	if nilBodyNode(node) {
		b.Unsupported = fn.Origin.Primary
		return
	}
	span := parsedFunctionOriginNode(node, p.SourceFiles).Primary
	if !fn.Origin.Primary.contains(span) || span.Start >= span.End {
		b.Unsupported = fn.Origin.Primary
		return
	}
	op.Origin = span
	if n, call := node.(*ast.FunctionCall); !call {
		expr, _ := node.(ast.Expression)
		if op.Name == "" || !signedInteger(expr) {
			b.Unsupported = span
			return
		}
		arg, ok := p.parsedCallArgumentFromExpression(b.Scope, fn.Origin, expr, fn.ID)
		if !ok || arg.IntegerLiteral == nil {
			b.Unsupported = span
			return
		}
		op.Integer = &arg
	} else {
		qualifier, head, valid := parsedCallExpressionHead(n.Function)
		op.Call = id
		if !valid || n.FunctionBlock != nil || b.shadowsHead(fn, len(b.Operations), qualifier, head) {
			b.Unsupported = span
			b.Operations = append(b.Operations, op)
			return
		}
		_, curry, ok := lowerArguments(n.Arguments, func(e ast.Expression) (CallArgument, bool) {
			if nilBodyNode(e) {
				return CallArgument{}, false
			}
			use := BodyUse{Origin: parsedFunctionOriginNode(e, p.SourceFiles).Primary, Name: parsedCallArgumentValueName(e)}
			if use.Name != "" {
				use.Definition = b.definition(use.Name)
				if use.Definition != 0 && b.Operations[use.Definition-1].Integer == nil && !b.duplicated(use) {
					// A computed result is not a reusable integer template.
					return CallArgument{}, false
				}
				if use.Definition == 0 {
					use.Parameter = namedParameterIndex(fn.Parameters, use.Name) + 1
					if use.Parameter == 0 {
						return CallArgument{}, false
					}
				}
			} else if !signedInteger(e) {
				return CallArgument{}, false
			}
			op.Uses = append(op.Uses, use)
			return CallArgument{}, true
		})
		// Keep an unrecorded duplicate consumer pending only if every
		// other operand is supported. Never publish it as a call.
		if !ok || curry || !id.Valid() && !slices.ContainsFunc(op.Uses, b.duplicated) {
			b.Unsupported = span
			// Keep the direct site pending for eligibility, never execution.
			b.Operations = append(b.Operations, op)
			return
		}
	}
	b.Operations = append(b.Operations, op)
	if terminal {
		b.Result = len(b.Operations)
	}
}

func (b *CheckedBody) duplicated(use BodyUse) bool {
	return use.Definition != 0 && slices.ContainsFunc(b.Operations[use.Definition:], func(op BodyOperation) bool {
		return op.Name == use.Name
	})
}

// Require a one-to-one match between unrecorded duplicate consumers and
// argument errors. An independent error leaves every diagnostic intact.
func (p *IndexedProgram) diagnoseDuplicate(fn Function, b *CheckedBody, duplicate *BodyOperation) {
	consumers := make(map[Span]bool)
	for _, op := range b.Operations {
		if !op.Call.Valid() && op.Integer == nil {
			consumers[op.Origin] = false
		}
	}
	matched := 0
	for _, d := range p.Diagnostics {
		span := d.Origin.Primary
		if seen, ok := consumers[span]; ok && !seen && d.Code == "PARSED_CALL_ARGS_UNSUPPORTED" {
			consumers[span] = true
			matched++
		} else if d.Severity == SeverityError && fn.Origin.Primary.contains(span) {
			return
		}
	}
	if matched != len(consumers) {
		return
	}
	p.Diagnostics = slices.DeleteFunc(p.Diagnostics, func(d Diagnostic) bool {
		return consumers[d.Origin.Primary] && d.Code == "PARSED_CALL_ARGS_UNSUPPORTED"
	})
	at := Origin{Primary: duplicate.Definition}
	p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(at, "BODY_DUPLICATE_BINDING", fmt.Sprintf("duplicate local binding %q", duplicate.Name)))
}

func (p IndexedProgram) straightLineSignature(f Function) bool {
	t, _ := p.Types.Find(f.Result)
	if f.Generic || f.Any || t.Kind == TypeArray || f.DeclaredArrayUnion {
		return false
	}
	for _, param := range f.Parameters {
		t, _ := p.Types.Find(param.Type)
		if param.Rest || t.Kind == TypeArray {
			return false
		}
	}
	return true
}

func (p IndexedProgram) checkedTarget(r CallCandidateResult) (Function, bool) {
	if len(r.Functions) != 1 || r.OverloadAmbiguity != nil {
		return Function{}, false
	}
	f, ok := p.Functions.Find(r.Functions[0])
	return f, ok && p.straightLineSignature(f) && !f.ResultPending
}

func (p *IndexedProgram) publishCheckedBodies(pending []*CheckedBody, selected map[ExprID]CallCandidateResult) {
	for i, b := range pending {
		fn := &p.Functions[i]
		if b == nil || !p.straightLineSignature(*fn) {
			continue
		}
		var duplicate *BodyOperation
		attempted := b.EntrySourceSHA256 != [sha256.Size]byte{}
		for j := range b.Operations {
			op := &b.Operations[j]
			if duplicate == nil && op.Name != "" && b.definition(op.Name) != j+1 {
				duplicate = op
			}
			if !op.Call.Valid() {
				continue
			}
			r, found := selected[op.Call]
			f, eligible := p.checkedTarget(r)
			// An unresolved direct call is a failed attempt. A selected
			// array, rest or generic target belongs to another analysis.
			attempted = attempted || !found || eligible
			if op.Origin == b.Unsupported {
				break
			}
			var plan ResolvedCallPlan
			ok := false
			if eligible {
				plan, ok = p.ResolveCallPlan(r.Call, f.ID)
			}
			if !ok || j+1 == b.Result && fn.Result.Valid() && fn.Result != f.Result {
				b.Unsupported = op.Origin
				b.UnsupportedCall = op.Call
				break
			}
			// Keep plan evidence independent of mutable CallTable payloads.
			for k := range plan.Arguments {
				src := &plan.Arguments[k].Source
				if src.IntegerLiteral != nil {
					literal := *src.IntegerLiteral
					literal.Magnitude = slices.Clone(literal.Magnitude)
					src.IntegerLiteral = &literal
				}
				if src.Ordinal != nil {
					ordinal := *src.Ordinal
					src.Ordinal = &ordinal
				}
			}
			op.Plan, op.Result, op.Effect = plan, f.Result, f.Effect
		}
		if !b.Unsupported.Valid() && duplicate != nil {
			p.diagnoseDuplicate(*fn, b, duplicate)
			continue
		}
		if b.Unsupported.Valid() {
			if !attempted {
				continue
			}
			b.Operations = nil
			b.Result = 0
		}
		// Plans already came from the selected candidates above.
		if !p.validCheckedBodyStructure(*fn, b) || p.diagnosedChild(fn.Origin) {
			continue
		}
		if d := b.effectOrUseError(fn.Effect); d != nil {
			p.Diagnostics = append(p.Diagnostics, *d)
			continue
		}
		fn.StraightLine = b
	}
}

// Only a complete, structurally checked body can establish absence of a use.
// Diagnose an invalid consumer before considering any unused definitions.
func (b *CheckedBody) effectOrUseError(caller EffectKind) *Diagnostic {
	used := make([]bool, len(b.Operations)+1)
	for _, op := range b.Operations {
		if caller == EffectPure && op.Effect == Effectful {
			d := parsedCallDiagnostic(Origin{Primary: op.Origin}, "BODY_EFFECT", "a pure function cannot call an effectful function")
			return &d
		}
		for _, use := range op.Uses {
			used[use.Definition] = true
		}
	}
	for i, op := range b.Operations {
		if op.Name != "" && !used[i+1] {
			d := parsedCallDiagnostic(Origin{Primary: op.Definition}, "BODY_UNUSED_BINDING", fmt.Sprintf("unused local binding %q", op.Name))
			return &d
		}
		if op.Name == "" && i+1 != b.Result && op.Effect == EffectPure {
			d := parsedCallDiagnostic(Origin{Primary: op.Origin}, "BODY_UNUSED_PURE_CALL", "unused result of a pure call")
			return &d
		}
	}
	return nil
}

func (b CheckedBody) dump(out *strings.Builder) {
	fmt.Fprintf(out, "  checked_body owner=%d scope=%d result=%d unsupported=%v\n", b.Owner, b.Scope, b.Result, b.Unsupported)
	if b.EntrySourceSHA256 != [sha256.Size]byte{} {
		fmt.Fprintf(out, "    entry_source_sha256=%x\n", b.EntrySourceSHA256)
	}
	if b.UnsupportedCall.Valid() {
		fmt.Fprintf(out, "    unsupported_call=%d\n", b.UnsupportedCall)
	}
	for i, op := range b.Operations {
		fmt.Fprintf(out, "    %d at=%v", i+1, op.Origin)
		if op.Name != "" {
			fmt.Fprintf(out, " define=%s@%v", op.Name, op.Definition)
		}
		if op.Integer != nil {
			l := op.Integer.IntegerLiteral
			fmt.Fprintf(out, " integer=%q sign=%d negated=%t base=%d magnitude=%x at=%v\n", l.Text, l.Sign, op.Integer.LiteralNegated, l.Base, l.Magnitude, l.Origin.Primary)
			continue
		}
		fmt.Fprintf(out, " call=%d function=%d result=%d effect=%d defaults=%v rest=%v\n", op.Call, op.Plan.Function, op.Result, op.Effect, op.Plan.Defaults, op.Plan.Rest)
		for j, u := range op.Uses {
			a := op.Plan.Arguments[j]
			fmt.Fprintf(out, "      use=%q@%v definition=%d parameter=%d slot=%d adaptation=%d cast=%d constructor=%d storage=%d type=%d negated=%t\n", u.Name, u.Origin, u.Definition, u.Parameter, a.Parameter, a.Adaptation, a.Cast, a.Constructor, a.Storage, a.ResolvedType, a.Source.LiteralNegated)
		}
	}
}
