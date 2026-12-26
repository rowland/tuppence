package compiler

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/ir"
)

// A declaration is executable only if its checked identity belongs to a
// module-level definition. In particular, do not treat a capture as a formal.
func (l *executableLowerer) declaration(fn ir.Function) *ast.FunctionDeclaration {
	return l.moduleDeclaration(fn, false)
}

// Return the underlying definition and whether it belongs to a type.
func moduleFunction(item ast.TopLevelItem) (*ast.FunctionDeclaration, bool) {
	switch n := item.(type) {
	case *ast.FunctionDeclaration:
		return n, false
	case *ast.ExportFunctionDeclaration:
		if n != nil {
			return n.Function, false
		}
	case *ast.TypeQualifiedFunctionDeclaration:
		if n != nil {
			return n.Function, true
		}
	case *ast.ExportTypeQualifiedFunctionDeclaration:
		if n != nil && n.Declaration != nil {
			return n.Declaration.Function, true
		}
	}
	return nil, false
}

func (l *executableLowerer) moduleDeclaration(fn ir.Function, allowOwned bool) *ast.FunctionDeclaration {
	d, _ := l.p.Declarations.Find(fn.Declaration)
	scope, _ := l.p.Scopes.Find(d.Scope)
	m, _ := l.p.Modules.Find(scope.Module)
	mod := l.graph.Modules[m.Path]
	if !scope.Initial || (!allowOwned && d.OwnerType != 0) || mod == nil {
		return nil
	}
	for _, item := range mod.TopLevelItems {
		node, owned := moduleFunction(item)
		if owned == (d.OwnerType != 0) && node != nil && node.Source != nil && nodeOriginMatches(l.p, node, fn.Origin) {
			return node
		}
	}
	return nil
}

func (b *executableBlock) integerParameters(fn ir.Function) bool {
	return b.fixedParameters(fn, 0)
}

// Check the fixed ABI here. The call plan determines whether a default is used.
func (b *executableBlock) fixedParameters(fn ir.Function, bytes ir.TypeID) bool {
	for _, param := range fn.Parameters {
		if !param.Type.Valid() || param.Type != b.integer && param.Type != bytes || param.Rest {
			return false
		}
	}
	return true
}

// Establish the ABI from the selected signature before lowering any body.
// A previous callee may constrain the String identity, never establish that
// another wrapper with the same representation is eligible.
func (l *executableLowerer) signature(b *executableBlock, fn ir.Function) bool {
	scalar := l.projected(fn.Result) || fn.Result == b.integer || statusOnly(fn) || fn.Result.Valid() && fn.Result == l.program.Bool
	if scalar && b.integerParameters(fn) {
		return true
	}
	decl, ok := l.p.Declarations.Find(fn.Declaration)
	if !ok {
		return false
	}
	text, ok := l.p.ResolveTypeName(decl.Scope, "String")
	if !ok || l.p.IntrinsicStorage(text) != ir.StorageBytes || l.program.Bytes.Valid() && l.program.Bytes != text ||
		!b.fixedParameters(fn, text) || !scalar && fn.Result != text {
		return false
	}
	l.program.Bytes = text
	return true
}

func (l *executableLowerer) call(b *executableBlock, op ir.BodyOperation) (ir.SSAValueID, error) {
	target, _ := l.p.Functions.Find(op.Plan.Function)
	fail := func(message string) (ir.SSAValueID, error) { return 0, unsupportedAt(b.source, op.Origin, message) }
	if op.Plan.Rest != nil || len(op.Plan.Arguments)+len(op.Plan.Defaults) != len(target.Parameters) || len(op.Uses) != len(op.Plan.Arguments) {
		return fail("expected a complete fixed-arity call")
	}
	if payload := l.program.U8; payload.Valid() && len(target.Parameters) == 1 && len(op.Plan.Arguments) == 1 && op.Plan.Arguments[0].Source.Type == payload {
		if len(op.Uses) != 1 || op.Result != b.integer || op.Plan.Arguments[0].Adaptation != ir.AdaptExact || !l.wideningProvider(target.ID, b.integer, payload) {
			return fail("expected a byte widening intrinsic provider")
		}
		wide := b.value(op.Result, op.Origin)
		b.Instructions = append(b.Instructions, ir.SSAInstruction{Op: ir.SSAWidenU8I64, Args: []ir.SSAValueID{b.reference(op.Uses[0])}, Result: wide, Origin: op.Origin})
		return wide.ID, nil
	}
	// A representation constructor packages its raw operand without a call.
	// Never replace an ordinary user-defined conversion with its argument.
	if target.Storage == ir.StorageI64 && target.Result == b.integer && len(op.Plan.Arguments) == 1 {
		arg := op.Plan.Arguments[0]
		if target.Parameters[0].Storage == target.Storage && arg.Adaptation == ir.AdaptLiteral && arg.Storage == target.Storage && arg.Source.IntegerLiteral != nil {
			return b.constant(arg.Source, op.Origin)
		}
	}
	if target.Generic {
		var ok bool
		// Borrow positions only for this lowering. Recheck every call,
		// including later uses of an already emitted specialization.
		if l.query == nil {
			q := l.p.Query()
			l.query = &q
		}
		target, ok = l.query.IntegerCallee(op, b.integer)
		if !ok {
			return fail("expected a checked Int specialization")
		}
	}
	if typ := target.Result; typ == op.Result && len(target.Parameters) == 2 && l.p.IntrinsicStorage(typ) == ir.StorageBytes {
		sig := ir.IntrinsicSignature{Name: "concat", Inputs: [3]ir.StorageKind{ir.StorageBytes, ir.StorageBytes}, Result: ir.StorageBytes}
		if provider := l.inlineProvider(target, sig, [3]int{0, 1}, typ, typ); provider != nil {
			if !l.p.StringOperand(op.Call, typ) || l.program.Bytes.Valid() && l.program.Bytes != typ {
				return fail("incompatible string concatenation operands")
			}
			// The selected provider is emitted inline, not as a separate SSA function.
			l.emitted[provider] = true
			l.program.Bytes = typ
			args, err := l.arguments(b, target, op)
			if err != nil {
				return 0, err
			}
			result := b.value(typ, op.Origin)
			b.Instructions = append(b.Instructions, ir.SSAInstruction{Op: ir.SSAConcatBytes, Args: args, Result: result, Origin: op.Origin})
			return result.ID, nil
		}
	}
	if target.GeneratedConstructor && l.projected(target.Result) && b.integerParameters(target) {
		// The adapter observes only the member, but its arguments still execute.
		_, err := l.arguments(b, target, op)
		return 0, err
	}
	ins := ir.SSAInstruction{Origin: op.Origin}
	if _, ok := outputFunction(l.p, op); ok {
		// A forwarded Nil needs only its checked identity, not a data slot.
		if op.Name != "" && (!op.Result.Valid() || op.Result != prologNil(l.p)) {
			return fail("output has no executable data result")
		}
		ins.Op = ir.SSAPrintI64Line
	} else {
		if statusOnly(target) && op.Name != "" {
			return fail("helper has no executable data result")
		}
		if err := l.ensureCallee(b, target, op.Origin); err != nil {
			return 0, err
		}
		ins.Op, ins.Callee = ir.SSACall, target.ID
	}
	args, err := l.arguments(b, target, op)
	if err != nil {
		return 0, err
	}
	ins.Args = args
	if ins.Op == ir.SSACall && !statusOnly(target) {
		result := target.Result
		if l.projected(result) {
			if !l.members[target.ID].Valid() {
				return fail("expected a static result member")
			}
			result = b.integer
		}
		ins.Result = b.value(result, op.Origin)
	}
	b.Instructions = append(b.Instructions, ins)
	if op.InvertsEquality() {
		// ensureTruth accepts only the Bool identity. Invert once at the
		// producer so every use of a saved comparison sees the same value.
		result := b.value(l.program.Bool, op.Origin)
		b.Instructions = append(b.Instructions, ir.SSAInstruction{Op: ir.SSANotBool, Args: []ir.SSAValueID{ins.Result.ID}, Result: result, Origin: op.Origin})
		return result.ID, nil
	}
	return ins.Result.ID, nil
}

func (l *executableLowerer) ensureCallee(b *executableBlock, target ir.Function, at ir.Span) error {
	fail := func(message string) error { return unsupportedAt(b.source, at, message) }
	if target.ID == l.program.Entry || l.active[target.ID] {
		return fail("recursive calls are not supported")
	}
	if !l.signature(b, target) {
		return fail("unsupported helper signature")
	}
	if l.done[target.ID] {
		return nil
	}
	node := l.declaration(target)
	if node == nil || node.Type == nil || node.Type.InferredReturn || target.Cast || target.GeneratedConstructor {
		return fail("expected a checked helper")
	}
	if loop, ok := l.p.LoopBody(target.ID, b.integer); ok {
		return l.loopFunction(target, node, loop)
	}
	if sw, ok := l.p.SwitchBody(target.ID, b.integer); ok {
		return l.switchFunction(target, node, sw)
	}
	if target.Generic {
		return fail("expected a checked Int specialization")
	}
	if target.Result == l.program.Bool && target.Result.Valid() {
		if !l.binaryIntrinsic(target, node) {
			return fail("expected a checked I64 comparison wrapper")
		}
		return nil
	}
	if target.StraightLine == nil && target.Conditional == nil {
		if !l.binaryIntrinsic(target, node) {
			return fail("expected a checked helper")
		}
		return nil
	}
	if body := target.StraightLine; body != nil && body.Unsupported.Valid() {
		return unsupportedAt(node, body.Unsupported, "unsupported helper body")
	}
	return l.function(target, node)
}

func (b *executableBlock) reference(use ir.BodyUse) ir.SSAValueID {
	if use.Parameter != 0 {
		return b.formals[use.Parameter-1].ID
	}
	if use.Definition == 0 {
		return 0 // inline literal, including in a block without local definitions
	}
	return b.definitions[use.Definition]
}

func (l *executableLowerer) arguments(b *executableBlock, target ir.Function, op ir.BodyOperation) ([]ir.SSAValueID, error) {
	// Evaluate in source order, even when labels reverse the formal order.
	args := make([]ir.SSAValueID, len(target.Parameters))
	for i, arg := range op.Plan.Arguments {
		use := op.Uses[i]
		if arg.Source.Literal == ir.LiteralString {
			// Both spellings require the selected generated packaging. A local
			// already has a constant at its definition; do not emit it per read.
			typ := target.Parameters[arg.Parameter].Type
			ctor, ok := l.p.Functions.Find(arg.Constructor)
			if target.Generic || !typ.Valid() || typ != l.program.Bytes || !ok || !ctor.GeneratedConstructor || ctor.Result != typ ||
				arg.Adaptation != ir.AdaptLiteral || arg.Cast != 0 || use.Parameter != 0 {
				return nil, unsupportedAt(b.source, use.Origin, "unsupported byte string adaptation")
			}
			if literal := arg.Source.StringLiteral; literal != nil && use.Definition == 0 && literal.Origin.Primary == use.Origin {
				args[arg.Parameter] = b.bytesConstant(typ, literal)
			} else if literal == nil && use.Definition > 0 && l.p.StringOperand(op.Call, typ) {
				args[arg.Parameter] = b.reference(use)
			} else {
				return nil, unsupportedAt(b.source, use.Origin, "expected checked string literal or binding")
			}
			continue
		}
		// A checked producer or outer-frame slot already holds the wrapper.
		if typ := l.program.Bytes; typ.Valid() && arg.Source.Type == typ && !target.Generic &&
			target.Parameters[arg.Parameter].Type == typ && arg.Adaptation == ir.AdaptExact && arg.Cast == 0 &&
			(use.Definition != 0 && use.Parameter == 0 || use.Definition == 0 && use.Parameter > 0 && use.Parameter <= len(b.formals) && b.formals[use.Parameter-1].Type == typ) {
			args[arg.Parameter] = b.reference(use)
			continue
		}
		if !arg.IntegerOperand(b.integer) {
			return nil, unsupportedAt(b.source, use.Origin, "unsupported integer adaptation")
		}
		id := b.reference(use)
		if id == 0 {
			if arg.Source.IntegerLiteral == nil {
				return nil, unsupportedAt(b.source, use.Origin, "missing executable value")
			}
			var err error
			id, err = b.constant(arg.Source, use.Origin)
			if err != nil {
				return nil, err
			}
		}
		args[arg.Parameter] = id
	}
	if len(op.Plan.Defaults) != 0 {
		defaults, ok := l.p.IntegerDefaults(op)
		if !ok {
			return nil, unsupportedAt(b.source, op.Origin, "expected checked integer defaults")
		}
		for _, arg := range defaults {
			if arg.ResolvedType != b.integer {
				return nil, unsupportedAt(b.source, op.Origin, "incompatible integer default")
			}
			// The literal belongs to the declaration. Its materialization belongs
			// to the caller's block, including calls across module boundaries.
			id, err := b.constant(arg.Source, op.Origin)
			if err != nil {
				return nil, err
			}
			args[arg.Parameter] = id
		}
	}
	return args, nil
}
