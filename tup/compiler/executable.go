package compiler

import (
	"fmt"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/ir"
)

// LowerExecutable schedules only complete checked bodies. Call table order is
// immaterial: operations supply execution order and plans supply formal slots.
func LowerExecutable(p ir.IndexedProgram, g *Graph) (ir.SSAProgram, error) {
	if g == nil {
		return ir.SSAProgram{}, fmt.Errorf("missing source graph")
	}
	if err := validateEmission(p); err != nil {
		return ir.SSAProgram{}, err
	}
	return lowerExecutable(p, g, false)
}

// Both callers validate the snapshot. Only Compile owns a fresh graph and
// snapshot that have never been exposed to mutation by a caller.
func lowerExecutable(p ir.IndexedProgram, g *Graph, fresh bool) (ir.SSAProgram, error) {
	// Even checkedMain's diagnostics read AST positions. Don't use a caller's
	// nodes for locations until they agree with the parsed sources.
	if !fresh && !executableSourceMatches(p, g) {
		return ir.SSAProgram{}, unsupported(nil, "source graph does not match the checked semantic snapshot")
	}
	module := g.Modules[g.target.PrimaryPath]
	main, body, err := checkedMain(p, module, false)
	if err != nil {
		return ir.SSAProgram{}, err
	}
	fn, _ := p.Functions.Find(body.Owner)
	var integer ir.TypeID
	if len(body.Operations) != 0 {
		last := body.Operations[len(body.Operations)-1]
		// Work on a copy: an inferred signature remains pending in the snapshot.
		// A replacement prolog can still provide its own output-only wrapper.
		if output, ok := outputFunction(p, last); ok && main.Type.ReturnType == nil && fn.Effect == ir.Effectful {
			integer = output.Parameters[0].Type
			fn.Result = 0
		} else if statusOnly(fn) && last.Effect == ir.Effectful && !last.Result.Valid() {
			integer = prologInteger(p)
			if !integer.Valid() {
				return ir.SSAProgram{}, unsupported(main, "expected an I64-backed Int")
			}
		} else if body.BareReturn || main.Type.ReturnType == nil && (!main.Type.InferredReturn || !entryResult(p, last.Result)) {
			return ir.SSAProgram{}, unsupportedAt(main, last.Origin, "main result must be Int, Nil, a fallible form of either, or omitted")
		} else {
			integer = prologInteger(p)
			if main.Type.InferredReturn {
				fn.Result = last.Result
			}
			if !integer.Valid() {
				return ir.SSAProgram{}, unsupported(main, "expected an I64-backed Int")
			}
		}
	}
	l := executableLowerer{
		p: p, graph: g,
		active:  make(map[ir.FunctionID]bool),
		done:    make(map[ir.FunctionID]bool),
		emitted: make(map[*ast.FunctionDeclaration]bool),
		members: make(map[ir.FunctionID]ir.TypeID),
		program: ir.SSAProgram{Entry: body.Owner, I64: integer},
	}
	if err := l.function(fn, main); err != nil {
		return ir.SSAProgram{}, err
	}
	if !l.coversPrimary(module) {
		return ir.SSAProgram{}, unsupported(main, "other primary-module declarations are not emitted yet")
	}
	if err := ir.VerifySSA(l.program); err != nil {
		return ir.SSAProgram{}, err
	}
	return l.program, nil
}

// Check the closed signature, not just the alternative produced by this body.
// Only the prolog identities establish the process ABI.
func entryResult(p ir.IndexedProgram, result ir.TypeID) bool {
	_, ok := p.EntryResult(result)
	return ok
}

func prologNil(p ir.IndexedProgram) ir.TypeID {
	_, id := p.EntryTypes()
	return id
}

func prologInteger(p ir.IndexedProgram) ir.TypeID {
	integer, _ := p.EntryTypes()
	return integer
}

func statusOnly(fn ir.Function) bool {
	return fn.Effect == ir.Effectful && !fn.ResultPending && !fn.Result.Valid()
}

func outputFunction(p ir.IndexedProgram, op ir.BodyOperation) (ir.Function, bool) {
	call, ok := p.Calls.Find(op.Call)
	if !ok || call.Qualifier != "" || len(call.SelectorTypes) != 0 || len(call.Arguments) != 1 || call.Arguments[0].Name != "" || call.Arguments[0].Ordinal != nil {
		return ir.Function{}, false
	}
	// Helpers with formals can have their own function scope. The prolog
	// is attached to the caller's module, not that inner scope.
	scope, _ := p.Scopes.Find(call.Scope)
	module, _ := p.Scopes.Find(ir.ScopeID(scope.Module))
	if !isOutputOwner(p, module.Parent, call.Name, op.Plan.Function) {
		return ir.Function{}, false
	}
	return p.Functions.Find(op.Plan.Function)
}

type executableLowerer struct {
	p            ir.IndexedProgram
	query        *ir.Query
	graph        *Graph
	active, done map[ir.FunctionID]bool
	emitted      map[*ast.FunctionDeclaration]bool
	members      map[ir.FunctionID]ir.TypeID // statically known active return alternative
	program      ir.SSAProgram
}

type executableBlock struct {
	ir.SSABlock
	source      *ast.FunctionDeclaration
	integer     ir.TypeID
	next        ir.SSAValueID
	escaped     ir.TypeID
	definitions []ir.SSAValueID
	formals     []ir.SSAValue // entry parameters also dominate successor blocks
}

func (b *executableBlock) value(typ ir.TypeID, at ir.Span) ir.SSAValue {
	b.next++
	return ir.SSAValue{ID: b.next, Type: typ, Origin: at}
}

func (b *executableBlock) constant(arg ir.CallArgument, at ir.Span) (ir.SSAValueID, error) {
	n, ok := signedI64(arg)
	if !ok {
		return 0, unsupportedAt(b.source, arg.IntegerLiteral.Origin.Primary, integerRangeError)
	}
	return b.integerConstant(n, at), nil
}

func (b *executableBlock) bytesConstant(typ ir.TypeID, literal *ir.StringLiteralTemplate) ir.SSAValueID {
	at := literal.Origin.Primary
	v := b.value(typ, at)
	b.Instructions = append(b.Instructions, ir.SSAInstruction{Op: ir.SSAConstBytes, Bytes: []byte(literal.Value), Result: v, Origin: at})
	return v.ID
}

func (b *executableBlock) integerConstant(n int64, at ir.Span) ir.SSAValueID {
	v := b.value(b.integer, at)
	b.Instructions = append(b.Instructions, ir.SSAInstruction{Op: ir.SSAConstI64, Result: v, Integer: n, Origin: at})
	return v.ID
}

func (l *executableLowerer) block(fn ir.Function, node *ast.FunctionDeclaration) *executableBlock {
	b := &executableBlock{SSABlock: ir.SSABlock{ID: 1, Origin: fn.Origin.Primary}, source: node, integer: l.program.I64}
	for _, param := range fn.Parameters {
		b.Parameters = append(b.Parameters, b.value(param.Type, b.Origin))
	}
	b.formals = b.Parameters
	return b
}

// Keep the selected wrapper as a real callee. Its storage projections may
// repeat a parameter or use a different order than the function signature.
func (l *executableLowerer) binaryIntrinsic(fn ir.Function, node *ast.FunctionDeclaration) bool {
	call, ok := l.checkedIntrinsic(fn, node)
	if !ok {
		return false
	}
	var op ir.SSAOpcode
	if fn.Result == l.program.Bool && fn.Result.Valid() {
		op = call.Signature.ComparisonOpcode()
	} else if fn.Result == l.program.I64 {
		op = call.Signature.ArithmeticOpcode()
	}
	if op == 0 {
		return false
	}
	b := l.block(fn, node)
	at := call.Origin.Primary
	result := b.value(fn.Result, at)
	args := []ir.SSAValueID{b.Parameters[call.Operands[0]].ID, b.Parameters[call.Operands[1]].ID}
	b.Instructions = []ir.SSAInstruction{{Op: op, Args: args, Result: result, Origin: at}}
	b.Return = ir.SSAReturn{Value: result.ID, Origin: at}
	l.finish(fn, b.source, []ir.SSABlock{b.SSABlock})
	return true
}

// Lower the ordered definitions once in their reached block. Guard successors
// can reference these SSA values without repeating their producers.
func (l *executableLowerer) operations(b *executableBlock, ops []ir.BodyOperation, blocks *[]ir.SSABlock) error {
	if b.definitions == nil {
		b.definitions = make([]ir.SSAValueID, 1, len(ops)+1)
	}
	// Establish the nominal Bool identity before lowering the comparison
	// producer. The choice may be separated from it by other operations.
	for _, op := range ops {
		if choice := op.Choice; choice != nil {
			truth, ok := l.p.Functions.Find(choice.Truth.Predicate)
			if !ok || !truth.Result.Valid() || l.program.Bool.Valid() && l.program.Bool != truth.Result {
				return unsupportedAt(b.source, op.Origin, "incompatible truth predicate")
			}
			l.program.Bool = truth.Result
		}
	}
	for i, op := range ops {
		var value ir.SSAValueID
		var err error
		switch {
		case op.Reserve != nil:
			value, err = l.reserveBytes(b, op)
		case op.Shift != nil:
			value, err = l.updateBytes(b, op)
		case op.Index != nil:
			if blocks == nil || len(op.Uses) != 2 {
				return unsupportedAt(b.source, op.Origin, "expected a checked byte index")
			}
			var collection ir.TypeID
			u := op.Uses[0]
			if u.Parameter > 0 && u.Parameter <= len(b.formals) {
				collection = b.formals[u.Parameter-1].Type
			} else if u.Definition > 0 && u.Definition <= i {
				collection = ops[u.Definition-1].Result
			}
			if !l.indexProvider(op.Index.Function, collection, b.integer, op.Result) {
				return unsupportedAt(b.source, op.Origin, "expected a byte indexing intrinsic provider")
			}
			value, err = l.indexValue(b, blocks, op, collection)
		case op.Sizeof != 0:
			if op.Sizeof < 1 || op.Sizeof > len(b.formals) || b.formals[op.Sizeof-1].Type != b.integer || l.p.IntrinsicStorage(b.integer) != ir.StorageI64 {
				return unsupportedAt(b.source, op.Origin, "expected sizeof an I64 formal")
			}
			value = b.integerConstant(8, op.Origin)
		case op.Choice != nil:
			if blocks == nil || op.Result != b.integer || len(op.Uses) != 1 {
				return unsupportedAt(b.source, op.Origin, "expected an integer choice")
			}
			value, err = l.joinChoice(b, blocks, op)
		case op.Call.Valid():
			value, err = l.call(b, op)
		default:
			value, err = b.scalar(op)
		}
		if err != nil {
			return err
		}
		b.definitions = append(b.definitions, value)
		if op.Propagates() {
			member := l.activeMember(op)
			typ, _ := l.p.Types.Find(member)
			if typ.Kind == ir.TypeUnion || !member.Valid() {
				return unsupportedAt(b.source, op.Origin, "expected a known try result member")
			}
			if typ.IsError && !b.escaped.Valid() {
				b.escaped = member
				// Check the entire suffix and emit its callees for coverage,
				// but never attach its instructions to the returning block.
				suffix := *b
				b = &suffix
				blocks = nil
			}
		}
	}
	return nil
}

func (l *executableLowerer) switchFunction(fn ir.Function, node *ast.FunctionDeclaration, sw *ir.CheckedSwitch) error {
	l.active[fn.ID] = true
	b := l.block(fn, node)
	var blocks []ir.SSABlock
	value, err := l.selection(b, &blocks, sw)
	if err != nil {
		return err
	}
	b.Return = ir.SSAReturn{Value: value, Origin: sw.Origin}
	l.finish(fn, node, append(blocks, b.SSABlock))
	return nil
}

func (l *executableLowerer) function(fn ir.Function, node *ast.FunctionDeclaration) error {
	body := fn.StraightLine
	b := l.block(fn, node)
	l.active[fn.ID] = true
	if fn.Conditional != nil {
		return l.conditional(fn, b)
	}
	if tests := body.FallbackTests(); tests != nil {
		return l.fallback(fn, b, tests)
	}
	var blocks []ir.SSABlock
	if err := l.operations(b, body.Operations, &blocks); err != nil {
		return err
	}
	// Bare return has no operand span; use the enclosing function.
	b.Return = ir.SSAReturn{Origin: b.Origin}
	// A statement try can exit an inferred entry before its normal Int result.
	if b.escaped.Valid() || l.projected(fn.Result) {
		if err := l.projectReturn(&fn, b); err != nil {
			return err
		}
	} else if !body.BareReturn {
		b.Return = ir.SSAReturn{Value: b.definitions[body.Result], Origin: body.Operations[body.Result-1].Origin}
		if !fn.Result.Valid() && b.Return.Value != 0 {
			return unsupportedAt(node, b.Return.Origin, "a no-result function cannot return a value")
		}
	}
	l.finish(fn, b.source, append(blocks, b.SSABlock))
	return nil
}

func (l *executableLowerer) finish(fn ir.Function, source *ast.FunctionDeclaration, blocks []ir.SSABlock) {
	l.program.Functions = append(l.program.Functions, ir.SSAFunction{ID: fn.ID, Effect: fn.Effect, Result: fn.Result, Origin: blocks[0].Origin, Blocks: blocks})
	delete(l.active, fn.ID)
	l.done[fn.ID] = true
	l.emitted[source] = true
}
