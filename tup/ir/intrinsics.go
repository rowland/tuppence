package ir

import (
	"fmt"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// IntrinsicSignature is backend-independent. Unused input slots are zero.
// Checked operations produce either the indicated payload or an error.
type IntrinsicSignature struct {
	Name    string
	Inputs  [3]StorageKind
	Result  StorageKind
	Checked bool
}

// IntrinsicCall is a direct function body. Operands are zero-based formal
// indices. Append and prepend take whole parameters; storage operations project .0.
type IntrinsicCall struct {
	Owner     FunctionID
	Signature IntrinsicSignature
	Operands  [3]int
	Origin    Origin
}

var signatures = coreIntrinsics()

const printI64LineName = "print_i64_line"

// IsAppend identifies insertion at the end of the array.
func (s IntrinsicSignature) IsAppend() bool {
	return s == (IntrinsicSignature{Name: "append"})
}

// IsPrepend identifies insertion at the start of the array.
func (s IntrinsicSignature) IsPrepend() bool {
	return s == (IntrinsicSignature{Name: "prepend"})
}

// The owner supplies the array and element types, not storage descriptors.
func (s IntrinsicSignature) isArrayInsertion() bool {
	return s.IsAppend() || s.IsPrepend()
}

// IsPrintI64Line identifies the effect-only signature. Unlike scalar
// operations it has no storage result or output pointer.
func (s IntrinsicSignature) IsPrintI64Line() bool {
	return s == (IntrinsicSignature{Name: printI64LineName, Inputs: [3]StorageKind{StorageI64}})
}

// IntrinsicSignatures returns the value-producing storage inventory in stable order.
func IntrinsicSignatures() []IntrinsicSignature { return slices.Clone(signatures) }

func coreIntrinsics() []IntrinsicSignature {
	var out []IntrinsicSignature
	// Only whole-domain exact conversions. Float significands have 11, 24, 53 bits.
	for _, src := range []StorageKind{StorageU64, StorageF16, StorageF32, StorageF64} {
		out = append(out, IntrinsicSignature{"to_int", [3]StorageKind{src}, StorageI64, false})
	}
	widen := func(dst StorageKind, sources ...StorageKind) {
		for _, src := range sources {
			out = append(out, IntrinsicSignature{"widen", [3]StorageKind{src}, dst, false})
		}
	}
	widen(StorageI16, StorageI8, StorageU8)
	widen(StorageI32, StorageI8, StorageI16, StorageU8, StorageU16)
	widen(StorageI64, StorageI8, StorageI16, StorageI32, StorageU8, StorageU16, StorageU32)
	widen(StorageU16, StorageU8)
	widen(StorageU32, StorageU8, StorageU16)
	widen(StorageU64, StorageU8, StorageU16, StorageU32)
	widen(StorageF16, StorageI8, StorageU8)
	widen(StorageF32, StorageI8, StorageI16, StorageU8, StorageU16, StorageF16)
	widen(StorageF64, StorageI8, StorageI16, StorageI32, StorageU8, StorageU16, StorageU32, StorageF16, StorageF32)
	for k := StorageI8; k <= StorageF64; k++ {
		add := func(name string, right, result StorageKind, checked bool) {
			out = append(out, IntrinsicSignature{name, [3]StorageKind{k, right}, result, checked})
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
			add("checked_pow", k, k, true)
			// Preserve the existing bit-index result of each wrapper.
			fallible := k == StorageI16 || k == StorageU16 || k == StorageU32 || k == StorageU64
			for key := StorageI8; key <= StorageU64; key++ {
				add("index", key, StorageBOOL, fallible)
			}
			out = append(out, IntrinsicSignature{"index", [3]StorageKind{StorageBytes, k}, StorageU8, true})
			if k != StorageI64 {
				// Int aliases Int64. Its same-width signatures already exist.
				for _, inputs := range [][3]StorageKind{{k, StorageI64}, {StorageI64, k}} {
					mixed := func(name string, result StorageKind, checked bool) {
						out = append(out, IntrinsicSignature{name, inputs, result, checked})
					}
					for _, name := range []string{"eq?", "lt?", "gt?", "lte?", "gte?"} {
						mixed(name, StorageBOOL, false)
					}
					mixed("compare_to", StorageI64, false)
					for _, name := range []string{"add", "sub", "mul", "div", "mod", "pow"} {
						result := inputs[0]
						mixed(name, result, false)
						mixed("checked_"+name, result, true)
					}
					for _, name := range []string{"and", "or", "xor"} {
						mixed(name, inputs[0], false)
					}
					// T shifted by Int already exists below.
					if inputs[0] == StorageI64 {
						mixed("shl", StorageI64, false)
						mixed("shr", StorageI64, false)
					}
				}
			}
			add("not", 0, k, false)
			add("shl", StorageI64, k, false)
			add("shr", StorageI64, k, false)
		}
	}
	for i, f := range []StorageKind{StorageF16, StorageF32, StorageF64} {
		if f == StorageF64 {
			out = append(out, IntrinsicSignature{"format_float", [3]StorageKind{f}, StorageBytes, false})
		}
		signed := StorageI16 + StorageKind(i)
		out = append(out, IntrinsicSignature{"bit_cast", [3]StorageKind{f}, signed, false}, IntrinsicSignature{"bit_cast", [3]StorageKind{f}, StorageU16 + StorageKind(i), false}, IntrinsicSignature{"bit_cast", [3]StorageKind{signed}, f, false})
	}
	return append(out,
		IntrinsicSignature{"eq?", [3]StorageKind{StorageBytes, StorageBytes}, StorageBOOL, false},
		IntrinsicSignature{"compare_to", [3]StorageKind{StorageBytes, StorageBytes}, StorageI64, false},
		IntrinsicSignature{"contains", [3]StorageKind{StorageBytes, StorageBytes}, StorageBOOL, false},
		IntrinsicSignature{"matches?", [3]StorageKind{StorageBytes, StorageBytes}, StorageBOOL, false},
		IntrinsicSignature{"concat", [3]StorageKind{StorageBytes, StorageBytes}, StorageBytes, false},
		IntrinsicSignature{"repeat", [3]StorageKind{StorageBytes, StorageI64}, StorageBytes, false},
		IntrinsicSignature{"slice", [3]StorageKind{StorageBytes, StorageI64, StorageI64}, StorageBytes, false},
		IntrinsicSignature{"len", [3]StorageKind{StorageBytes}, StorageI64, false},
	)
}

// IntrinsicStorage recognizes a one-field wrapper over a scalar or a dynamic
// array of U8 wrappers. No library spelling grants access to byte operations.
func (p IndexedProgram) IntrinsicStorage(id TypeID) StorageKind {
	t, ok := p.Types.Find(id)
	if !ok {
		return 0
	}
	if t.Kind == TypeNominal {
		return t.Representation
	}
	if t.Kind != TypeTuple || len(t.Elements) != 1 || len(t.ElementNames) != 0 {
		return 0
	}
	array, ok := p.Types.Find(t.Elements[0])
	if !ok || array.Kind != TypeArray || array.FixedLength {
		return 0
	}
	elem, ok := p.Types.Find(array.Element)
	if ok && elem.Representation == StorageU8 {
		return StorageBytes
	}
	return 0
}

func (p IndexedProgram) intrinsicResult(fn Function) (StorageKind, bool) {
	result, _ := p.Types.Find(fn.Result)
	if result.Kind == TypeUnion && result.ErrorPlaceholder && len(result.Elements) == 1 {
		return p.IntrinsicStorage(result.Elements[0]), true
	}
	return p.IntrinsicStorage(fn.Result), false
}

// IntrinsicImplementation returns the unique checked body of the selected
// declaration. It says nothing about the target's calling convention or opcodes.
func (p IndexedProgram) IntrinsicImplementation(owner FunctionID) (IntrinsicCall, bool) {
	var body IntrinsicCall
	for _, call := range p.Intrinsics {
		if call.Owner != owner {
			continue
		}
		if body.Owner.Valid() || !p.validIntrinsic(call) || len(call.Origin.DerivedFrom) != 0 {
			return IntrinsicCall{}, false
		}
		body = call
	}
	return body, body.Owner.Valid()
}

func (p IndexedProgram) arrayInsertionSignature(fn Function) bool {
	if fn.Effect != EffectPure || fn.ResultPending || len(fn.Parameters) != 2 {
		return false
	}
	for _, param := range fn.Parameters {
		if param.Rest || param.Default != 0 || param.Name == "" {
			return false
		}
	}
	// Signature arrays may have different IDs even for identical []T.
	xs, ok := p.Types.Find(fn.Parameters[0].Type)
	result, found := p.Types.Find(fn.Result)
	if !ok || !found || xs.Kind != TypeArray || xs.FixedLength || result.Kind != TypeArray || result.FixedLength ||
		xs.Element != fn.Parameters[1].Type || result.Element != xs.Element {
		return false
	}
	if fn.Generic {
		binder, ok := p.arrayBinder(xs, fn)
		return ok && len(fn.GenericParameters) == 1 && fn.GenericParameters[0] == binder.Name
	}
	return p.concreteProjectionType(xs.Element, make(map[TypeID]bool))
}

func (p IndexedProgram) validIntrinsic(call IntrinsicCall) bool {
	fn, ok := p.Functions.Find(call.Owner)
	if !ok || fn.BodyCall.Valid() || fn.BodyReference.Valid() || fn.BodyTuple != nil || !call.Origin.Valid() || !fn.Origin.Primary.contains(call.Origin.Primary) {
		return false
	}
	if call.Signature.isArrayInsertion() {
		return call.Operands == [3]int{0, 1} && p.arrayInsertionSignature(fn)
	}
	if call.Signature.IsPrintI64Line() {
		result, found := p.Types.Find(fn.Result)
		return found && result.Kind == TypeTuple && len(result.Elements) == 0 && !result.IsError && result.DefaultConstructor.Valid() &&
			fn.Effect == Effectful && !fn.Generic && !fn.ResultPending && len(fn.Parameters) == 1 && fn.Parameters[0].Default == 0 &&
			p.IntrinsicStorage(fn.Parameters[0].Type) == StorageI64 && call.Operands == [3]int{}
	}
	if !slices.Contains(signatures, call.Signature) {
		return false
	}
	result, checked := p.intrinsicResult(fn)
	if result != call.Signature.Result || checked != call.Signature.Checked {
		return false
	}
	for i, k := range call.Signature.Inputs {
		index := call.Operands[i]
		if k == 0 {
			if index != 0 {
				return false
			}
			continue
		}
		if index < 0 || index >= len(fn.Parameters) {
			return false
		}
		if p.IntrinsicStorage(fn.Parameters[index].Type) != k {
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
	if args == nil || args.Args == nil || args.LabeledArgs != nil || args.PartialApplication || node.FunctionBlock != nil || len(args.Args.Args) < 1 || len(args.Args.Args) > 3 {
		fail("expected one to three positional storage operands")
		return
	}
	call := IntrinsicCall{Owner: fn.ID, Origin: origin}
	sig := IntrinsicSignature{Name: name}
	if sig.isArrayInsertion() {
		if node.ParameterTypes != nil || len(args.Args.Args) != 2 {
			fail("expected two whole parameters and no selectors")
			return
		}
		for i, arg := range args.Args.Args {
			if arg == nil || arg.Spread || namedParameterIndex(fn.Parameters, parsedBareName(arg.Expr)) != i {
				fail("expected whole parameters in declaration order")
				return
			}
			call.Operands[i] = i
		}
		call.Signature = sig
		if !p.validIntrinsic(call) {
			fail("expected fn([]T, T) []T")
			return
		}
		p.Intrinsics = append(p.Intrinsics, call)
		return
	}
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
		storage := p.IntrinsicStorage(fn.Parameters[index].Type)
		if storage == 0 {
			fail("operand is not a storage wrapper")
			return
		}
		call.Operands[i] = index
		sig.Inputs[i] = storage
	}
	if sig.Name == printI64LineName && (node.ParameterTypes != nil || len(args.Args.Args) != 1) {
		fail("expected one I64 operand and no selectors")
		return
	}
	if node.ParameterTypes != nil {
		selectors := node.ParameterTypes.Parameters
		want := [4]StorageKind{sig.Result, sig.Inputs[0], sig.Inputs[1], sig.Inputs[2]}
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
		if name == printI64LineName {
			fail("expected an effectful I64 wrapper with an empty tuple result")
			return
		}
		fail("no matching storage signature for operands and declared result")
		return
	}
	p.Intrinsics = append(p.Intrinsics, call)
}
