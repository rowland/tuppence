package ir

import (
	"encoding/json"
	"fmt"
)

// SSAValueID and SSABlockID are local to one function, not table positions.
type SSAValueID uint32
type SSABlockID uint32
type SSAValue struct {
	ID     SSAValueID
	Type   TypeID
	Origin Span
}
type SSAOpcode uint8

const (
	SSAConstI64 SSAOpcode = iota + 1
	SSACall
	SSAPrintI64Line
	SSAAddI64
	SSASubI64
	SSAMulI64
	SSADivI64
	SSAModI64
)

// These are unchecked storage operations, not source-level function names.
var arithmeticNames = [...]string{
	SSAAddI64: "add", SSASubI64: "sub", SSAMulI64: "mul",
	SSADivI64: "div", SSAModI64: "mod",
}

// ArithmeticSignature returns the exact intrinsic required by this opcode.
func (op SSAOpcode) ArithmeticSignature() (IntrinsicSignature, bool) {
	if int(op) >= len(arithmeticNames) || arithmeticNames[op] == "" {
		return IntrinsicSignature{}, false
	}
	return IntrinsicSignature{Name: arithmeticNames[op], Inputs: [3]StorageKind{StorageI64, StorageI64}, Result: StorageI64}, true
}

// ArithmeticOpcode returns zero for unsupported storage or checked variants.
func (s IntrinsicSignature) ArithmeticOpcode() SSAOpcode {
	for i, name := range arithmeticNames {
		if name == s.Name {
			op := SSAOpcode(i)
			if sig, ok := op.ArithmeticSignature(); ok && sig == s {
				return op
			}
		}
	}
	return 0
}

// AddI64Signature is the storage contract for SSAAddI64, not a library name.
func AddI64Signature() IntrinsicSignature {
	sig, _ := SSAAddI64.ArithmeticSignature()
	return sig
}

// Args are in formal order. The instruction sequence fixes evaluation order.
type SSAInstruction struct {
	Op      SSAOpcode
	Result  SSAValue
	Callee  FunctionID
	Args    []SSAValueID
	Integer int64
	Origin  Span
}
type SSAReturn struct {
	Value  SSAValueID
	Origin Span
}
type SSABlock struct {
	ID           SSABlockID
	Parameters   []SSAValue
	Instructions []SSAInstruction
	Return       SSAReturn
	Origin       Span
}
type SSAFunction struct {
	ID     FunctionID
	Effect EffectKind
	Result TypeID
	Blocks []SSABlock
	Origin Span
}

// I64 is the semantic identity selected by lowering, not a storage kind.
// Zero result means status only. Entry block parameters are function inputs.
type SSAProgram struct {
	Entry     FunctionID
	I64       TypeID
	Functions []SSAFunction
}

// Dump retains table order, source spans and function-local identities.
func (p SSAProgram) Dump() string {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		panic(err)
	}
	return string(data) + "\n"
}

func ssaInside(parent, child Span) bool {
	return child.Valid() && child.Start < child.End && parent.contains(child)
}

// VerifySSA checks all signatures before bodies so declaration order is immaterial.
// One straight-line block means a prior local definition dominates every use.
func VerifySSA(p SSAProgram) error {
	if p.Entry == 0 {
		return fmt.Errorf("missing SSA entry")
	}
	funcs := make(map[FunctionID]SSAFunction, len(p.Functions))
	for _, f := range p.Functions {
		if f.ID == 0 || funcs[f.ID].ID != 0 || !f.Effect.Valid() || (f.Result != 0 && f.Result != p.I64) || !ssaInside(f.Origin, f.Origin) || len(f.Blocks) != 1 {
			return fmt.Errorf("invalid SSA signature or block count for function %d", f.ID)
		}
		funcs[f.ID] = f
	}
	entry, ok := funcs[p.Entry]
	if !ok || (entry.Result == 0 && entry.Effect != Effectful) || len(entry.Blocks[0].Parameters) != 0 {
		return fmt.Errorf("invalid SSA entry %d", p.Entry)
	}
	// A lone status-only entry with no instructions needs no integer type.
	if p.I64 == 0 && (len(funcs) != 1 || len(entry.Blocks[0].Instructions) != 0) {
		return fmt.Errorf("missing SSA integer type")
	}
	for _, f := range p.Functions {
		if err := p.verifySSABlock(f, funcs); err != nil {
			return fmt.Errorf("SSA function %d: %w", f.ID, err)
		}
	}
	return nil
}

func (p SSAProgram) verifySSABlock(f SSAFunction, funcs map[FunctionID]SSAFunction) error {
	b := f.Blocks[0]
	if b.ID == 0 || !ssaInside(f.Origin, b.Origin) {
		return fmt.Errorf("invalid block")
	}
	seen := map[SSAValueID]bool{}
	define := func(v SSAValue, owner Span) bool {
		if v.ID == 0 || seen[v.ID] || v.Type != p.I64 || !ssaInside(owner, v.Origin) {
			return false
		}
		seen[v.ID] = true
		return true
	}
	for _, v := range b.Parameters {
		if !define(v, b.Origin) {
			return fmt.Errorf("invalid parameter %d", v.ID)
		}
	}
	for i, op := range b.Instructions {
		if !ssaInside(b.Origin, op.Origin) {
			return fmt.Errorf("instruction %d: invalid origin", i)
		}
		for _, arg := range op.Args {
			if !seen[arg] {
				return fmt.Errorf("instruction %d: undefined argument %d", i, arg)
			}
		}
		data := false
		switch op.Op {
		case SSAConstI64:
			if op.Callee != 0 || len(op.Args) != 0 {
				return fmt.Errorf("instruction %d: invalid constant", i)
			}
			data = true
		case SSAAddI64, SSASubI64, SSAMulI64, SSADivI64, SSAModI64:
			if op.Callee != 0 || len(op.Args) != 2 || op.Integer != 0 {
				return fmt.Errorf("instruction %d: invalid binary arithmetic", i)
			}
			data = true
		case SSACall:
			target, ok := funcs[op.Callee]
			if !ok || op.Callee == p.Entry || op.Integer != 0 || len(op.Args) != len(target.Blocks[0].Parameters) || (f.Effect == EffectPure && target.Effect == Effectful) {
				return fmt.Errorf("instruction %d: invalid call to %d", i, op.Callee)
			}
			data = target.Result != 0
		case SSAPrintI64Line:
			if op.Callee != 0 || len(op.Args) != 1 || op.Integer != 0 || f.Effect != Effectful {
				return fmt.Errorf("instruction %d: invalid print", i)
			}
		default:
			return fmt.Errorf("instruction %d: unknown opcode", i)
		}
		if data && !define(op.Result, op.Origin) || !data && op.Result != (SSAValue{}) {
			return fmt.Errorf("instruction %d: invalid result", i)
		}
	}
	r := b.Return
	if !ssaInside(b.Origin, r.Origin) || (f.Result == 0 && r.Value != 0) || (f.Result != 0 && !seen[r.Value]) {
		return fmt.Errorf("invalid return")
	}
	return nil
}
