package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// ArrayShift records the operands and selection of an array-element call
// (operator, direct or receiver). A matching signature alone establishes
// neither insertion nor even that the provider changes its input.
type ArrayShift struct {
	Owner                  FunctionID
	Scope                  ScopeID
	Operator               string
	Callee                 FunctionID
	Input, Element, Result TypeID
	Left, Right            Span
	Source                 ArrayOperand
	Parameter              string
	Slot                   int
	// The three gaps pin both operand extents even when grouping is erased.
	// A written alias resolves to its producer, not to a new evaluation.
	prefix, middle, suffix Span
	producer               uint32
	operator, parameter    string
	written, receiver      bool   // Source syntax, independent of overload selection.
	leftName               string // A loop frame read has no ArrayLocal producer key.
	aliases                *relayBindings
}

func (s *ArrayShift) validSpans(at Span) bool {
	// A reordered label may put the preceding loop operation on the right.
	// The loop validator checks its entire span against the definition.
	nestedRight := s.written && s.Slot == -1 && s.Parameter == ""
	if !at.contains(s.Left) || !at.contains(s.Right) || s.Left.End <= s.Left.Start || s.Right.Start <= s.Left.End || s.Right.End <= s.Right.Start || !nestedRight && int(s.Right.End-s.Right.Start) != len(s.Parameter) {
		return false
	}
	var prefix, suffix Span
	if at.Start != s.Left.Start {
		prefix = Span{File: at.File, Start: at.Start, End: s.Left.Start}
	}
	if at.End != s.Right.End {
		suffix = Span{File: at.File, Start: s.Right.End, End: at.End}
	}
	return s.prefix == prefix && s.suffix == suffix && s.middle == (Span{File: at.File, Start: s.Left.End, End: s.Right.Start}) &&
		s.Source.Local == s.producer && s.Operator == s.operator && s.Parameter == s.parameter
}

// The binary node includes parentheses, while its operands do not. Check
// the omitted tokens against the source before discarding the buffer.
func (s *ArrayShift) captureGrouping(n *ast.MulDivExpression, at Span) bool {
	return s.captureShiftGrouping(n, at, false)
}

func (s *ArrayShift) captureShiftGrouping(n *ast.MulDivExpression, at Span, nestedLeft bool) bool {
	if !at.contains(s.Left) || !at.contains(s.Right) || s.Left.Start >= s.Left.End || s.Left.End >= s.Right.Start || s.Right.Start >= s.Right.End || n.Source == nil || int(at.End) > len(n.Source.Contents) {
		return false
	}
	// Tokenize once, so comments cannot hide a delimiter or the operator.
	tokens, err := tok.Tokenize(n.Source.Contents[at.Start:at.End], n.Source.Filename)
	if err != nil {
		return false
	}
	tokens = slices.DeleteFunc(tokens, func(t tok.Token) bool {
		return t.Type == tok.TokComment || t.Type == tok.TokEOL || t.Type == tok.TokEOF
	})
	span := func(t tok.Token) Span {
		return Span{File: at.File, Start: at.Start + uint32(t.Offset), End: at.Start + uint32(t.Offset+t.Length)}
	}
	if len(tokens) < 3 || span(tokens[0]).Start != at.Start || span(tokens[len(tokens)-1]).End != at.End {
		return false
	}
	// Match only the grouping outside the parser's operand extents.
	parens := func(kind tok.TokenType) int {
		count := 0
		for len(tokens) > 0 && tokens[0].Type == kind {
			tokens = tokens[1:]
			count++
		}
		return count
	}
	opens := parens(tok.TokOpenParen)
	if len(tokens) == 0 || span(tokens[0]).Start != s.Left.Start {
		return false
	}
	if nestedLeft {
		// The preceding operation checked its own operands. Match its exact
		// boundaries and check only the enclosing grouping and operator.
		for len(tokens) > 0 && span(tokens[0]).End < s.Left.End {
			tokens = tokens[1:]
		}
	} else if left, inline := n.Left.(*ast.ArrayFunctionCall); inline {
		if left == nil || tokens[0].Type != tok.TokKwArray {
			return false
		}
		for len(tokens) > 0 && span(tokens[0]).End < s.Left.End {
			tokens = tokens[1:]
		}
		end := tok.TokCloseParen
		if left.Initializer != nil {
			end = tok.TokCloseBrace
		}
		if len(tokens) == 0 || tokens[0].Type != end {
			return false
		}
	} else if tokens[0].Type != tok.TokID || tokens[0].Value() != parsedBareName(n.Left) {
		return false
	} else {
		s.leftName = tokens[0].Value()
	}
	if len(tokens) == 0 || span(tokens[0]).End != s.Left.End {
		return false
	}
	tokens = tokens[1:]
	if parens(tok.TokCloseParen) != opens || len(tokens) < 2 {
		return false
	}
	op := tokens[0]
	tokens = tokens[1:]
	opens = parens(tok.TokOpenParen)
	if len(tokens) == 0 || span(tokens[0]) != s.Right || tokens[0].Type != tok.TokID {
		return false
	}
	right := tokens[0]
	tokens = tokens[1:]
	if parens(tok.TokCloseParen) != opens || len(tokens) != 0 {
		return false
	}
	switch op.Type {
	case tok.TokOpSHL:
		s.operator = "shl"
	case tok.TokOpSHR:
		s.operator = "shr"
	default:
		return false
	}
	s.parameter = right.Value()
	return s.pinOperands(at)
}

func (s *ArrayShift) pinOperands(at Span) bool {
	s.producer = s.Source.Local
	if at.Start != s.Left.Start {
		s.prefix = Span{at.File, at.Start, s.Left.Start}
	}
	if at.End != s.Right.End {
		s.suffix = Span{at.File, s.Right.End, at.End}
	}
	s.middle = Span{at.File, s.Left.End, s.Right.Start}
	return s.validSpans(at)
}

func shiftName(op ast.MulDivOp) string {
	switch op {
	case ast.OpShiftLeft:
		return "shl"
	case ast.OpShiftRight:
		return "shr"
	}
	return ""
}

// A missing result alone cannot distinguish an inapplicable shift from
// a selected overload that this lowering does not support.
func (p IndexedProgram) resolveArrayShift(call CallExpr, array Type) (callee FunctionID, result TypeID, mismatch bool) {
	plan, result, mismatch := p.resolveArrayShiftAt(call, array, 0)
	return plan.Function, result, mismatch
}

func (p IndexedProgram) resolveArrayShiftAt(call CallExpr, array Type, arrayIndex int) (ResolvedCallPlan, TypeID, bool) {
	if array.Kind != TypeArray || len(call.Arguments) != 2 || arrayIndex < 0 || arrayIndex > 1 || call.Arguments[arrayIndex].Type != array.ID {
		return ResolvedCallPlan{}, 0, false
	}
	// Ordinary lookup skips open arguments; that is not a proven mismatch.
	for _, arg := range call.Arguments {
		if !p.concreteProjectionType(arg.Type, make(map[TypeID]bool)) {
			return ResolvedCallPlan{}, 0, false
		}
	}
	candidates := p.FindCallCandidatesWithResolution(call)
	ids := candidates.Functions
	if len(ids) == 0 {
		return ResolvedCallPlan{}, 0, true
	}
	if len(ids) != 1 {
		return ResolvedCallPlan{}, 0, false
	}
	fn, ok := p.findFunction(ids[0])
	if !ok || fn.Effect != EffectPure || fn.ResultPending {
		return ResolvedCallPlan{}, 0, false
	}
	result := fn.Result
	if fn.Generic {
		result, ok = p.genericArrayResult(call, fn, candidates)
	}
	if !ok || !p.concreteProjectionType(result, make(map[TypeID]bool)) {
		return ResolvedCallPlan{}, 0, false
	}
	// The binary update record carries no defaults, packs or conversions.
	plan, ok := p.ResolveCallPlan(call, fn.ID)
	if !ok || len(fn.Parameters) != 2 || len(plan.Arguments) != 2 || plan.Rest != nil || len(plan.Defaults) != 0 {
		return ResolvedCallPlan{}, 0, true
	}
	for i, arg := range plan.Arguments {
		slot := 0
		if i != arrayIndex {
			slot = 1
		}
		if fn.Parameters[slot].Rest || arg.Parameter != slot || arg.Adaptation != AdaptExact || arg.Cast.Valid() {
			return ResolvedCallPlan{}, 0, true
		}
	}
	return plan, result, false
}

func (p IndexedProgram) arrayShift(owner FunctionID, l localBindings, names arrayNames, e ast.Expression) *ast.MulDivExpression {
	n, ok := e.(*ast.MulDivExpression)
	if !ok || n == nil || shiftName(n.Operator) == "" {
		return nil
	}
	if _, inline := n.Left.(*ast.ArrayFunctionCall); !inline && l[parsedBareName(n.Left)].source == nil {
		return nil
	}
	// Leave ordinary values (including aliases and masked formals) to the
	// normal expression walk. Check applicability only after recognition:
	// a wrong element type or shadowed operator is still a shift error.
	name := parsedBareName(n.Right)
	if _, masked := l[name]; name == "" || masked || names.masked[name] {
		return nil
	}
	fn, ok := p.findFunction(owner)
	slot := namedParameterIndex(fn.Parameters, name)
	if !ok || slot < 0 || fn.Parameters[slot].Rest || !p.concreteProjectionType(fn.Parameters[slot].Type, make(map[TypeID]bool)) {
		return nil
	}
	return n
}

// Unindexed values can block operator lookup but cannot supply candidates.
// The current block is checked separately, at each RHS rather than at use.
type arrayNames struct {
	masked map[string]bool
	outer  templateEnvironment
	module map[string]int
}

func (b arrayBuilder) blockedOperator(name string, names arrayNames) bool {
	_, outer := names.outer[name]
	if !outer && names.module[name] == 0 {
		return false
	}
	scope, ok := b.p.findScope(b.scope)
	for steps := 0; ok && steps < len(b.p.Scopes); steps++ {
		if scope.Initial && outer {
			return true
		}
		if count, entry, alias := b.p.lexicalNameBindings(scope, name); count != 0 {
			id := entry.Declaration
			if alias.Declaration.Valid() {
				id = alias.Declaration
			}
			decl, _ := b.p.findDeclaration(id)
			return decl.Kind != DeclFunction
		}
		if scope.Initial {
			break
		}
		scope, ok = b.p.findScope(scope.Parent)
	}
	return true
}

func arrayShiftMismatch(at Origin) Diagnostic {
	return parsedCallDiagnostic(at, "ARRAY_SHIFT_MISMATCH", "expected an applicable array shift with a typed parameter")
}

// A region-local definition consumes the preceding shift's semantic result.
func (b arrayBuilder) frameShift(expr ast.Expression, n shiftSyntax, at Span, left, right BodyUse, previous TypeID) *ArrayShift {
	typ := func(u BodyUse) TypeID {
		if u.Definition != 0 {
			return previous
		}
		return b.owner.Parameters[u.Parameter-1].Type
	}
	s := &ArrayShift{Owner: b.owner.ID, Scope: b.scope, Operator: n.name, Left: left.Origin, Right: right.Origin,
		Input: typ(left), Element: typ(right),
		Slot: right.Parameter - 1, Parameter: right.Name}
	if binary, ok := expr.(*ast.MulDivExpression); ok {
		if !s.captureShiftGrouping(binary, at, left.Definition != 0) {
			return nil
		}
	} else {
		s.written, s.receiver = true, n.receiver
		s.operator, s.leftName, s.parameter = n.name, left.Name, right.Name
		if !s.pinOperands(at) {
			return nil
		}
	}
	return s
}

// An array result bypasses scalar operator lowering. Check the terminal
// update in the current frame, without publishing a speculative generator.
// Written calls still use ordinary recording (including UFCS provenance).
func (b arrayBuilder) checkReturnShift(expr ast.Expression, locals localBindings, names arrayNames) (*ArrayShift, *Diagnostic) {
	if b.owner.Generic || nilBodyNode(expr) {
		return nil, nil
	}
	if result, ok := b.p.findType(b.owner.Result); !ok || result.Kind != TypeArray {
		return nil, nil
	}
	n, ok := arrayFrameSyntax(expr)
	if !ok || nilBodyNode(n.left) || nilBodyNode(n.right) {
		return nil, nil
	}
	frame := CheckedBody{}
	parameter := func(e ast.Expression) (TypeID, BodyUse) {
		name := parsedBareName(e)
		if _, local := locals[name]; local || names.masked[name] || name == "" {
			return 0, BodyUse{}
		}
		use, ok := frame.reference(b.owner, name, parsedFunctionOriginNode(e, b.p.SourceFiles).Primary)
		if !ok || b.owner.Parameters[use.Parameter-1].Rest {
			return 0, BodyUse{}
		}
		return b.owner.Parameters[use.Parameter-1].Type, use
	}
	right, r := parameter(n.right)
	if !right.Valid() {
		return nil, nil
	}
	left, l := parameter(n.left)
	// A labeled call is not a binary operator. Leave it to ordinary checking
	// unless it passes both formals to their exact provider slots.
	if n.labels != ([2]relayLabel{}) {
		_, bound := locals[n.name]
		if l.Parameter == 0 || l.Parameter == r.Parameter || !b.p.arrayInsertionSignature(b.owner) || bound || b.shiftHeadBlocked(n.name, names) {
			return nil, nil
		}
		site := parsedFunctionOriginNode(expr, b.p.SourceFiles).Primary
		if s := b.frameShift(expr, n, site, l, r, 0); s != nil {
			array, _ := b.p.findType(b.owner.Parameters[0].Type)
			s.Callee, s.Result = b.p.resolveRelayFrame(s, site, n.labels, array)
			if s.Callee.Valid() {
				return s, nil
			}
		}
		return nil, nil
	}
	if _, inline := n.left.(*ast.ArrayFunctionCall); inline {
		trial := b.p.arrayProbe()
		b.p, b.add, b.cache = &trial, trial.callBodyAllocator(), arrayConstructors{}
		var d *Diagnostic
		left, _, d = b.generator(n.left, 0)
		if d != nil {
			return nil, nil
		}
	} else if local := b.shiftLocal(locals, n.left); local != nil {
		left = local.Type
	}
	array, ok := b.p.findType(left)
	if !ok || array.Kind != TypeArray {
		return nil, nil
	}
	_, binary := expr.(*ast.MulDivExpression)
	// Only the operator names warrant shift diagnostics. A differently
	// named call can still resolve to an ordinary array provider.
	shift := n.name == "shl" || n.name == "shr"
	if !shift && (l.Parameter == 0 || array.Element != right) {
		return nil, nil
	}
	at := parsedFunctionOriginNode(expr, b.p.SourceFiles)
	call := CallExpr{Name: n.name, Scope: b.scope, Origin: at, Arguments: []CallArgument{{Type: left}, {Type: right}}}
	if n.receiver {
		call.Receiver = parsedBareName(n.left)
	}
	local, bound := locals[n.name]
	if bound || b.shiftHeadBlocked(n.name, names) {
		if !shift || local.failed || names.outer[n.name].diagnosed || !b.p.concreteShiftOperands(left, right) {
			return nil, nil
		}
		d := arrayShiftMismatch(at)
		return nil, &d
	}
	callee, result, mismatch := b.p.resolveArrayShift(call, array)
	// A written call can carry defaults or conversions a binary update cannot.
	if shift && mismatch && (binary || len(b.p.FindCallCandidates(call)) == 0) {
		d := arrayShiftMismatch(at)
		return nil, &d
	}
	if l.Parameter != 0 && b.p.sameArrayShape(result, b.owner.Result) {
		if s := b.frameShift(expr, n, at.Primary, l, r, 0); s != nil {
			s.Callee, s.Result = callee, result
			return s, nil
		}
	}
	return nil, nil
}

func (b arrayBuilder) shiftHeadBlocked(name string, names arrayNames) bool {
	return b.blockedOperator(name, names) || namedParameterIndex(b.owner.Parameters, name) >= 0 || b.p.parameterShadowsHead(b.scope, b.owner.ID, name)
}

func (p IndexedProgram) concreteShiftOperands(left, right TypeID) bool {
	input, ok := p.findType(left)
	return ok && input.Kind == TypeArray && p.concreteProjectionType(left, make(map[TypeID]bool)) && p.concreteProjectionType(right, make(map[TypeID]bool))
}

func (b arrayBuilder) shiftLocal(locals localBindings, left ast.Expression) *ArrayLocal {
	return b.arrayBinding(locals[parsedBareName(left)])
}

func (b arrayBuilder) arrayBinding(local localBinding) *ArrayLocal {
	source := local.source
	if source == nil {
		return nil
	}
	owner, _ := b.p.findFunction(b.owner.ID)
	return owner.arrayLocal(parsedFunctionOriginNode(source, b.p.SourceFiles).Primary.Start)
}

func (b arrayBuilder) buildShift(n *ast.MulDivExpression, locals localBindings, names arrayNames) (TypeID, *ArrayInit, *Diagnostic) {
	p := b.p
	at := parsedFunctionOriginNode(n, p.SourceFiles)
	fail := func() (TypeID, *ArrayInit, *Diagnostic) {
		d := arrayShiftMismatch(at)
		return 0, nil, &d
	}
	s := &ArrayShift{
		Owner: b.owner.ID, Scope: b.scope, Operator: shiftName(n.Operator),
		Parameter: parsedBareName(n.Right), Source: ArrayOperand{Owner: b.owner.ID},
		Left:  parsedFunctionOriginNode(n.Left, p.SourceFiles).Primary,
		Right: parsedFunctionOriginNode(n.Right, p.SourceFiles).Primary,
	}
	s.Slot = namedParameterIndex(b.owner.Parameters, s.Parameter)
	_, shadow := locals[s.Operator]
	_, masked := locals[s.Parameter]
	if shadow || masked || s.Slot < 0 || b.blockedOperator(s.Operator, names) {
		return fail()
	}
	s.Element = b.owner.Parameters[s.Slot].Type
	if left, inline := n.Left.(*ast.ArrayFunctionCall); inline {
		var d *Diagnostic
		s.Input, s.Source.Init, d = b.generator(left, 0)
		if d != nil {
			return 0, nil, d
		}
	} else {
		local := b.shiftLocal(locals, n.Left)
		if local == nil {
			return fail()
		}
		s.Input, s.Source = local.operand(b.owner.ID)
	}
	if !s.captureGrouping(n, at.Primary) {
		return fail()
	}
	s.Callee, s.Result, _ = p.shiftResult(b.owner, s, at)
	if t, ok := p.findType(s.Result); !ok || t.Kind != TypeArray || p.relayMismatch(s.Callee, s.Input) {
		return fail()
	}
	return s.Result, &ArrayInit{Origin: at, Shift: s}, nil
}

func (p IndexedProgram) shiftResult(fn Function, s *ArrayShift, at Origin) (callee FunctionID, result TypeID, mismatch bool) {
	if !s.written && (s.receiver || s.Operator != "shl" && s.Operator != "shr") ||
		p.parameterShadowsHead(s.Scope, fn.ID, s.Operator) || s.Slot < 0 || namedParameterIndex(fn.Parameters, s.Parameter) != s.Slot {
		return 0, 0, false
	}
	if param := fn.Parameters[s.Slot]; param.Rest || param.Type != s.Element {
		return 0, 0, false
	}
	input, ok := p.findType(s.Input)
	if !ok {
		return 0, 0, false
	}
	return p.resolveArrayShift(s.frameCall(at, s.Input, s.Element), input)
}

func (s *ArrayShift) frameCall(at Origin, input, element TypeID) CallExpr {
	call := CallExpr{Name: s.Operator, Scope: s.Scope, Origin: at, Arguments: []CallArgument{{Type: input}, {Type: element}}}
	if s.receiver {
		call.Receiver = s.leftName
	}
	return call
}

func (p IndexedProgram) validArrayShift(fn Function, a *ArrayInit, t Type, scope ScopeID) bool {
	s := a.Shift
	if body, ok := p.functionBodyScope(fn.ID); ok {
		scope = body
	}
	at := a.Origin.Primary
	if s.Owner != fn.ID || s.Source.Owner != fn.ID || s.Scope != scope || s.Result != t.ID || a.Generator != nil || a.Elements != nil || a.Length != 0 || a.Fill {
		return false
	}
	if !s.validSpans(at) {
		return false
	}
	if init := s.Source.Init; init != nil {
		input, ok := p.findType(s.Input)
		if !ok || input.FixedLength || init.Generator == nil || init.Shift != nil || init.Origin.Primary != s.Left {
			return false
		}
	} else if local := fn.arrayLocal(s.Source.Local); local == nil || local.Type != s.Input {
		return false
	}
	if !p.validArrayOperand(CallExpr{Scope: scope, Origin: a.Origin}, CallArgument{Type: s.Input, Array: &s.Source}) {
		return false
	}
	callee, result, _ := p.shiftResult(fn, s, a.Origin)
	return callee == s.Callee && result == s.Result
}
