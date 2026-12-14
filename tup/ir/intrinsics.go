package ir

import (
	"fmt"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// IntrinsicSignature is backend-independent. A zero second input means unary.
// Checked operations produce either the indicated payload or an error.
type IntrinsicSignature struct {
	Name    string
	Inputs  [2]StorageKind
	Result  StorageKind
	Checked bool
}

// IntrinsicCall is a direct function body. Operands are zero-based formal
// indices; each projects ordinal field zero. The owner's result supplies the
// nominal wrapper (or fallible wrapper) for the storage result.
type IntrinsicCall struct {
	Owner     FunctionID
	Signature IntrinsicSignature
	Operands  [2]int
	Origin    Origin
}

var signatures = scalarIntrinsics()

// IntrinsicSignatures returns a copy in stable inventory order.
func IntrinsicSignatures() []IntrinsicSignature { return slices.Clone(signatures) }

func scalarIntrinsics() []IntrinsicSignature {
	var out []IntrinsicSignature
	for k := StorageI8; k <= StorageF64; k++ {
		add := func(name string, right, result StorageKind, checked bool) {
			out = append(out, IntrinsicSignature{name, [2]StorageKind{k, right}, result, checked})
		}
		for _, name := range []string{"eq?", "lt?", "gt?", "lte?", "gte?"} {
			add(name, k, StorageBOOL, false)
		}
		// The current core Int alias points to the I64 wrapper.
		add("compare_to", k, StorageI64, false)
		for _, name := range []string{"add", "sub", "mul", "div", "mod"} {
			add(name, k, k, false)
			add("checked_"+name, k, k, true)
		}
		add("pow", k, k, false)
		if k <= StorageI64 || k >= StorageF16 {
			add("neg", 0, k, false)
		}
		if k <= StorageU64 {
			for _, name := range []string{"and", "or", "xor"} {
				add(name, k, k, false)
			}
			add("not", 0, k, false)
			add("shl", StorageI64, k, false)
			add("shr", StorageI64, k, false)
		}
	}
	for i, f := range []StorageKind{StorageF16, StorageF32, StorageF64} {
		signed := StorageI16 + StorageKind(i)
		out = append(out, IntrinsicSignature{"bit_cast", [2]StorageKind{f}, signed, false}, IntrinsicSignature{"bit_cast", [2]StorageKind{f}, StorageU16 + StorageKind(i), false}, IntrinsicSignature{"bit_cast", [2]StorageKind{signed}, f, false})
	}
	return out
}

func (p IndexedProgram) intrinsicResult(fn Function) (StorageKind, bool) {
	result, _ := p.Types.Find(fn.Result)
	if result.Kind == TypeUnion && result.ErrorPlaceholder && len(result.Elements) == 1 {
		payload, _ := p.Types.Find(result.Elements[0])
		return payload.Representation, true
	}
	return result.Representation, false
}

func (p IndexedProgram) validIntrinsic(call IntrinsicCall) bool {
	fn, ok := p.Functions.Find(call.Owner)
	if !ok || fn.BodyCall.Valid() || fn.BodyReference.Valid() || fn.BodyTuple != nil || !call.Origin.Valid() || !fn.Origin.Primary.contains(call.Origin.Primary) || !slices.Contains(signatures, call.Signature) {
		return false
	}
	result, checked := p.intrinsicResult(fn)
	if result != call.Signature.Result || checked != call.Signature.Checked {
		return false
	}
	for i, k := range call.Signature.Inputs {
		index := call.Operands[i]
		if k == 0 {
			return index == 0
		}
		if index < 0 || index >= len(fn.Parameters) {
			return false
		}
		typ, ok := p.Types.Find(fn.Parameters[index].Type)
		if !ok || typ.Representation != k {
			return false
		}
	}
	return true
}

func (p *IndexedProgram) lowerIntrinsic(fn Function, node *ast.FunctionCall, name string, origin Origin) {
	fail := func(why string) {
		p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(origin, "INVALID_INTRINSIC", fmt.Sprintf("internal.%s: %s", name, why)))
	}
	args := node.Arguments
	if args == nil || args.Args == nil || args.LabeledArgs != nil || args.PartialApplication || node.FunctionBlock != nil || len(args.Args.Args) < 1 || len(args.Args.Args) > 2 {
		fail("expected one or two positional storage operands")
		return
	}
	call := IntrinsicCall{Owner: fn.ID, Origin: origin}
	sig := IntrinsicSignature{Name: name}
	sig.Result, sig.Checked = p.intrinsicResult(fn)
	for i, arg := range args.Args.Args {
		if arg == nil || arg.Spread {
			fail("unsupported argument")
			return
		}
		access, ok := arg.Expr.(*ast.MemberAccess)
		if !ok {
			fail("expected parameter.0")
			return
		}
		field, ok := access.Member.(*ast.IntegerLiteral)
		if !ok || field.Value != "0" {
			fail("expected storage field .0")
			return
		}
		index := namedParameterIndex(fn.Parameters, parsedBareName(access.Object))
		if index < 0 {
			fail("expected a function parameter")
			return
		}
		typ, ok := p.Types.Find(fn.Parameters[index].Type)
		if !ok || typ.Representation == 0 {
			fail("operand is not a scalar wrapper")
			return
		}
		call.Operands[i] = index
		sig.Inputs[i] = typ.Representation
	}
	if node.ParameterTypes != nil {
		selectors := node.ParameterTypes.Parameters
		want := [3]StorageKind{sig.Result, sig.Inputs[0], sig.Inputs[1]}
		if len(selectors) != len(args.Args.Args)+1 {
			fail("expected result then input selectors")
			return
		}
		for i, s := range selectors {
			if scalarReference(s) != want[i] {
				fail("storage selector mismatch")
				return
			}
		}
	}
	call.Signature = sig
	if !p.validIntrinsic(call) {
		fail("no matching storage signature for operands and declared result")
		return
	}
	p.Intrinsics = append(p.Intrinsics, call)
}
