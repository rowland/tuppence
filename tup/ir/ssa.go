package ir

import (
	"encoding/json"
	"fmt"
	"maps"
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
	SSALtI64
	SSAGtI64
	SSAEqI64
	SSANotBool
	SSAConstBytes
	SSAIndexBytesI64 // Final instruction: branch on Result (Bool); Payload (U8) exists only on true.
	SSAWidenU8I64
	SSAReserveBytes // I64 capacity -> empty dynamic byte array.
	SSAAppendByte   // ByteArray, U8 -> new ByteArray; the input remains valid.
	SSAPackBytes    // ByteArray -> immutable Bytes snapshot, independent of later growth.
	SSAConcatBytes  // Bytes, Bytes -> immutable Bytes in operand order.
	SSAPrependByte  // ByteArray, U8 -> new ByteArray with the byte first; input remains valid.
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

var comparisonNames = [...]string{SSALtI64: "lt?", SSAGtI64: "gt?", SSAEqI64: "eq?"}

// ComparisonSignature maps a storage operation, not a lexical wrapper name.
func (op SSAOpcode) ComparisonSignature() (IntrinsicSignature, bool) {
	if int(op) >= len(comparisonNames) || comparisonNames[op] == "" {
		return IntrinsicSignature{}, false
	}
	return IntrinsicSignature{Name: comparisonNames[op], Inputs: [3]StorageKind{StorageI64, StorageI64}, Result: StorageBOOL}, true
}

// ComparisonOpcode accepts only a complete, unchecked I64 predicate signature.
func (s IntrinsicSignature) ComparisonOpcode() SSAOpcode {
	for i, name := range comparisonNames {
		if name == s.Name {
			op := SSAOpcode(i)
			if sig, ok := op.ComparisonSignature(); ok && sig == s {
				return op
			}
		}
	}
	return 0
}

// LtI64Signature is the unchecked comparison contract for SSALtI64.
func LtI64Signature() IntrinsicSignature {
	sig, _ := SSALtI64.ComparisonSignature()
	return sig
}

// Args are in formal order. The instruction sequence fixes evaluation order.
type SSAInstruction struct {
	Op      SSAOpcode
	Result  SSAValue
	Callee  FunctionID
	Args    []SSAValueID
	Integer int64
	Bytes   []byte   `json:",omitzero"` // Immutable decoded data. Empty is non-nil.
	Payload SSAValue `json:",omitzero"`
	Origin  Span
}
type SSAReturn struct {
	Value  SSAValueID
	Origin Span
}
type SSAEdge struct {
	Target SSABlockID
	Args   []SSAValueID
	Origin Span
}
type SSABranch struct {
	Condition   SSAValueID
	True, False SSAEdge
	Origin      Span
}

// Exactly one terminator is present; Return is zero on branches and jumps.
type SSABlock struct {
	ID           SSABlockID
	Parameters   []SSAValue
	Instructions []SSAInstruction
	Return       SSAReturn
	Branch       *SSABranch
	Jump         *SSAEdge
	Origin       Span
}
type SSAFunction struct {
	ID     FunctionID
	Effect EffectKind
	Result TypeID
	Blocks []SSABlock // Entry first, topological order ignoring natural backedges.
	Origin Span
}

// Types are semantic identities selected by lowering, not storage kinds.
// Zero result means status only. Entry block parameters are function inputs.
type SSAProgram struct {
	Entry     FunctionID
	I64       TypeID
	Bool      TypeID // May be zero only when no Bool values or operations are used.
	Bytes     TypeID `json:",omitzero"`
	U8        TypeID `json:",omitzero"`
	ByteArray TypeID `json:",omitzero"` // Whole dynamic arrays of U8, local to one invocation.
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

func (p SSAProgram) signatureType(t TypeID) bool {
	return t != 0 && (t == p.I64 || t == p.Bool || t == p.Bytes || t == p.U8)
}

// VerifySSA checks all signatures before bodies so declaration order is immaterial.
func VerifySSA(p SSAProgram) error {
	if p.Entry == 0 || p.Bool != 0 && p.Bool == p.I64 ||
		p.Bytes != 0 && (p.Bytes == p.Bool || p.Bytes == p.I64) ||
		p.U8 != 0 && (p.U8 == p.Bool || p.U8 == p.I64 || p.U8 == p.Bytes) ||
		p.ByteArray != 0 && (p.U8 == 0 || p.signatureType(p.ByteArray)) {
		return fmt.Errorf("invalid SSA types or entry")
	}
	funcs := make(map[FunctionID]SSAFunction, len(p.Functions))
	for _, f := range p.Functions {
		if f.ID == 0 || funcs[f.ID].ID != 0 || !f.Effect.Valid() || (f.Result != 0 && !p.signatureType(f.Result)) || !ssaInside(f.Origin, f.Origin) || len(f.Blocks) == 0 {
			return fmt.Errorf("invalid SSA signature or block count for function %d", f.ID)
		}
		params := make(map[SSAValueID]bool)
		for _, v := range f.Blocks[0].Parameters {
			if v.ID == 0 || params[v.ID] || !p.signatureType(v.Type) || !ssaInside(f.Blocks[0].Origin, v.Origin) {
				return fmt.Errorf("invalid SSA parameter %d for function %d", v.ID, f.ID)
			}
			params[v.ID] = true
		}
		funcs[f.ID] = f
	}
	entry, ok := funcs[p.Entry]
	if !ok || entry.Result == 0 && entry.Effect != Effectful || entry.Result != 0 && entry.Result != p.I64 || len(entry.Blocks[0].Parameters) != 0 {
		return fmt.Errorf("invalid SSA entry %d", p.Entry)
	}
	// A lone status-only entry with no instructions needs no integer type.
	if p.I64 == 0 && (p.Bool != 0 || p.Bytes != 0 || p.U8 != 0 || len(funcs) != 1 || len(entry.Blocks) != 1 || len(entry.Blocks[0].Instructions) != 0) {
		return fmt.Errorf("missing SSA integer type")
	}
	for _, f := range p.Functions {
		if err := p.verifySSAFunction(f, funcs); err != nil {
			return fmt.Errorf("SSA function %d: %w", f.ID, err)
		}
	}
	return nil
}

func (p SSAProgram) verifySSAFunction(f SSAFunction, funcs map[FunctionID]SSAFunction) error {
	index := make(map[SSABlockID]int, len(f.Blocks))
	for i, b := range f.Blocks {
		if _, exists := index[b.ID]; exists || b.ID == 0 || !ssaInside(f.Origin, b.Origin) {
			return fmt.Errorf("invalid block %d", b.ID)
		}
		index[b.ID] = i
	}
	// IDs are unique function-wide, but a definition is available only if it
	// reaches this block on every incoming path. Intersect only forward paths.
	defined := make(map[SSAValueID]bool)
	incoming := make([]map[SSAValueID]TypeID, len(f.Blocks))
	incoming[0] = make(map[SSAValueID]TypeID)
	for i, b := range f.Blocks {
		seen := incoming[i]
		if seen == nil {
			return fmt.Errorf("unreachable block %d", b.ID)
		}
		incoming[i] = nil
		if err := p.verifySSABlock(f, funcs, b, seen, defined); err != nil {
			return fmt.Errorf("block %d: %w", b.ID, err)
		}
		// Transfer ownership on jumps. Only a fork needs a second set.
		send := func(edge SSAEdge, owner Span, values map[SSAValueID]TypeID) error {
			j, ok := index[edge.Target]
			if !ok || !ssaInside(owner, edge.Origin) || !ssaArgsMatch(values, edge.Args, f.Blocks[j].Parameters) {
				return fmt.Errorf("invalid edge %d -> %d", b.ID, edge.Target)
			}
			if j <= i {
				// A unique header parameter is available exactly where the
				// header dominates. Such a jump only repeats a path through
				// the header, so it cannot shrink the header's incoming set.
				params := f.Blocks[j].Parameters
				if b.Jump == nil || j == 0 || j == i || len(params) == 0 || values[params[0].ID] == 0 {
					return fmt.Errorf("invalid backedge %d -> %d", b.ID, edge.Target)
				}
				return nil
			}
			if incoming[j] == nil {
				incoming[j] = values
			} else {
				for id := range incoming[j] {
					if values[id] == 0 {
						delete(incoming[j], id)
					}
				}
			}
			return nil
		}
		switch {
		case b.Branch != nil:
			br := b.Branch
			if b.Jump != nil || b.Return != (SSAReturn{}) || !ssaInside(b.Origin, br.Origin) || p.Bool == 0 || seen[br.Condition] != p.Bool {
				return fmt.Errorf("invalid branch in block %d", b.ID)
			}
			success := maps.Clone(seen)
			if n := len(b.Instructions); n > 0 && b.Instructions[n-1].Op == SSAIndexBytesI64 {
				payload := b.Instructions[n-1].Payload
				success[payload.ID] = payload.Type
			}
			if err := send(br.True, br.Origin, success); err != nil {
				return err
			}
			if err := send(br.False, br.Origin, seen); err != nil {
				return err
			}
		case b.Jump != nil:
			if b.Return != (SSAReturn{}) {
				return fmt.Errorf("jump and return in block %d", b.ID)
			}
			if err := send(*b.Jump, b.Origin, seen); err != nil {
				return err
			}
		default:
			r := b.Return
			if !ssaInside(b.Origin, r.Origin) || (f.Result == 0 && r.Value != 0) || seen[r.Value] != f.Result {
				return fmt.Errorf("invalid return in block %d", b.ID)
			}
		}
	}
	return nil
}

func (p SSAProgram) verifySSABlock(f SSAFunction, funcs map[FunctionID]SSAFunction, b SSABlock, seen map[SSAValueID]TypeID, defined map[SSAValueID]bool) error {
	define := func(v SSAValue, owner Span) bool {
		localArray := p.ByteArray != 0 && v.Type == p.ByteArray
		if v.ID == 0 || defined[v.ID] || (!localArray && !p.signatureType(v.Type)) || !ssaInside(owner, v.Origin) {
			return false
		}
		defined[v.ID] = true
		seen[v.ID] = v.Type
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
		if op.Op != SSAConstBytes && op.Bytes != nil || op.Op != SSAIndexBytesI64 && op.Payload != (SSAValue{}) {
			return fmt.Errorf("instruction %d: unexpected byte fields", i)
		}
		var result TypeID
		switch op.Op {
		case SSAReserveBytes:
			if p.ByteArray == 0 || op.Callee != 0 || op.Integer != 0 || len(op.Args) != 1 || seen[op.Args[0]] != p.I64 {
				return fmt.Errorf("instruction %d: invalid byte array reserve", i)
			}
			result = p.ByteArray
		case SSAAppendByte, SSAPrependByte:
			if p.ByteArray == 0 || op.Callee != 0 || op.Integer != 0 || len(op.Args) != 2 || seen[op.Args[0]] != p.ByteArray || seen[op.Args[1]] != p.U8 {
				return fmt.Errorf("instruction %d: invalid byte array insertion", i)
			}
			result = p.ByteArray
		case SSAPackBytes:
			if p.ByteArray == 0 || p.Bytes == 0 || op.Callee != 0 || op.Integer != 0 || len(op.Args) != 1 || seen[op.Args[0]] != p.ByteArray {
				return fmt.Errorf("instruction %d: invalid byte array pack", i)
			}
			result = p.Bytes
		case SSAConcatBytes:
			if p.Bytes == 0 || op.Callee != 0 || op.Integer != 0 || len(op.Args) != 2 || seen[op.Args[0]] != p.Bytes || seen[op.Args[1]] != p.Bytes {
				return fmt.Errorf("instruction %d: invalid byte concatenation", i)
			}
			result = p.Bytes
		case SSAConstBytes:
			if p.Bytes == 0 || op.Bytes == nil || op.Callee != 0 || op.Integer != 0 || len(op.Args) != 0 {
				return fmt.Errorf("instruction %d: invalid byte constant", i)
			}
			result = p.Bytes
		case SSAIndexBytesI64:
			if p.Bool == 0 || p.Bytes == 0 || p.U8 == 0 || op.Callee != 0 || op.Integer != 0 || len(op.Args) != 2 || seen[op.Args[0]] != p.Bytes || seen[op.Args[1]] != p.I64 {
				return fmt.Errorf("instruction %d: invalid byte index", i)
			}
			if i != len(b.Instructions)-1 || b.Branch == nil || b.Branch.Condition != op.Result.ID || op.Payload.Type != p.U8 || !define(op.Payload, op.Origin) {
				return fmt.Errorf("instruction %d: invalid checked result", i)
			}
			// Reserve the ID function-wide but publish it only on the true edge.
			delete(seen, op.Payload.ID)
			result = p.Bool
		case SSAWidenU8I64:
			if p.U8 == 0 || op.Callee != 0 || op.Integer != 0 || len(op.Args) != 1 || seen[op.Args[0]] != p.U8 {
				return fmt.Errorf("instruction %d: invalid byte widening", i)
			}
			result = p.I64
		case SSAConstI64:
			if op.Callee != 0 || len(op.Args) != 0 {
				return fmt.Errorf("instruction %d: invalid constant", i)
			}
			result = p.I64
		case SSAAddI64, SSASubI64, SSAMulI64, SSADivI64, SSAModI64, SSALtI64, SSAGtI64, SSAEqI64:
			if op.Callee != 0 || len(op.Args) != 2 || op.Integer != 0 || seen[op.Args[0]] != p.I64 || seen[op.Args[1]] != p.I64 {
				return fmt.Errorf("instruction %d: invalid binary operation", i)
			}
			result = p.I64
			if _, comparison := op.Op.ComparisonSignature(); comparison {
				if p.Bool == 0 {
					return fmt.Errorf("instruction %d: missing Bool type", i)
				}
				result = p.Bool
			}
		case SSANotBool:
			if p.Bool == 0 || op.Callee != 0 || op.Integer != 0 || len(op.Args) != 1 || seen[op.Args[0]] != p.Bool {
				return fmt.Errorf("instruction %d: invalid Bool negation", i)
			}
			result = p.Bool
		case SSACall:
			target, ok := funcs[op.Callee]
			if !ok || op.Callee == p.Entry || op.Integer != 0 || !ssaArgsMatch(seen, op.Args, target.Blocks[0].Parameters) || (f.Effect == EffectPure && target.Effect == Effectful) {
				return fmt.Errorf("instruction %d: invalid call to %d", i, op.Callee)
			}
			result = target.Result
		case SSAPrintI64Line:
			if op.Callee != 0 || len(op.Args) != 1 || seen[op.Args[0]] != p.I64 || op.Integer != 0 || f.Effect != Effectful {
				return fmt.Errorf("instruction %d: invalid print", i)
			}
		default:
			return fmt.Errorf("instruction %d: unknown opcode", i)
		}
		if op.Result.Type != result || result != 0 && !define(op.Result, op.Origin) || result == 0 && op.Result != (SSAValue{}) {
			return fmt.Errorf("instruction %d: invalid result", i)
		}
	}
	return nil
}

func ssaArgsMatch(seen map[SSAValueID]TypeID, args []SSAValueID, params []SSAValue) bool {
	if len(args) != len(params) {
		return false
	}
	for i, id := range args {
		if seen[id] == 0 || seen[id] != params[i].Type {
			return false
		}
	}
	return true
}
