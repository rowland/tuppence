package ir

import "github.com/rowland/tuppence/tup/ast"

// Plain typed arguments do not identify their bindings. Witness the two
// whole-formal reads before discarding syntax, independently of the call row.
type arrayForwardSource struct {
	owner, provider  FunctionID
	definition, site Span
	call             ExprID
	scope            ScopeID
	operands         [2]string
	labels           [2]relayLabel
	receiver         Span
}

func (p IndexedProgram) recordArrayForwards(parsed map[ModuleID]*ast.Module, selected map[ExprID]CallCandidateResult) {
	owners := make(map[Span]*Function)
	for i := range p.Functions {
		fn := &p.Functions[i]
		if fn.ArrayReturn != nil && !fn.Generic && len(fn.Parameters) == 2 {
			owners[fn.Origin.Primary] = fn
		}
	}
	if len(owners) == 0 {
		return
	}
	// Only module declarations: a local function may close over its caller.
	for _, m := range parsed {
		if m == nil {
			continue
		}
		for _, item := range m.TopLevelItems {
			top, ok := parseModuleTopLevelFunction(item)
			if !ok || top.ownerType != "" {
				continue
			}
			at := parsedFunctionOriginNode(top.declaration, p.SourceFiles).Primary
			if fn := owners[at]; fn != nil {
				ret := fn.ArrayReturn
				ret.forward = p.arrayForwardSource(*fn, top, selected[ret.Call])
			}
		}
	}
}

func (p IndexedProgram) arrayForwardSource(fn Function, top moduleTopLevelFunction, selected CallCandidateResult) *arrayForwardSource {
	ret := fn.ArrayReturn
	if a := fn.relayAliases; a != nil {
		if len(selected.Functions) != 1 || a.source.site != ret.Site {
			return nil
		}
		call, ok := p.findCall(ret.Call)
		if !ok {
			return nil
		}
		return &arrayForwardSource{owner: fn.ID, provider: selected.Functions[0], definition: fn.Origin.Primary,
			site: ret.Site, call: ret.Call, scope: call.Scope, operands: [2]string{a.source.first, a.source.second}, receiver: call.receiverSpan, labels: a.source.labels}
	}
	expr, _, _ := statementFreeBodyExpression(top.declaration)
	e, ok := expr.(ast.Expression)
	if !ok || nilBodyNode(e) || len(selected.Functions) != 1 || parsedFunctionOriginNode(e, p.SourceFiles).Primary != ret.Site {
		return nil
	}
	n, ok := arrayFrameSyntax(e)
	if !ok || n.name != ret.name || n.receiver != (ret.receiver != "") || nilBodyNode(n.left) || nilBodyNode(n.right) {
		return nil
	}
	operands := [2]string{parsedBareName(n.left), parsedBareName(n.right)}
	if operands[0] == operands[1] || namedParameterIndex(fn.Parameters, operands[0]) < 0 || namedParameterIndex(fn.Parameters, operands[1]) < 0 || !functionDeclarationMatches(top) {
		return nil
	}
	call, ok := p.findCall(ret.Call)
	if !ok {
		return nil
	}
	var receiver Span
	if n.receiver {
		receiver = parsedFunctionOriginNode(n.left, p.SourceFiles).Primary
	}
	return &arrayForwardSource{
		owner: fn.ID, provider: selected.Functions[0], definition: fn.Origin.Primary,
		site: ret.Site, call: ret.Call, scope: call.Scope, operands: operands, receiver: receiver, labels: n.labels,
	}
}

// ArrayForward returns the immediate declared provider of a concrete array
// forwarder. It does not follow chains or infer the provider's implementation.
func (p IndexedProgram) ArrayForward(id FunctionID) (FunctionID, bool) {
	fn, ok := p.findFunction(id)
	if !ok {
		return 0, false
	}
	return p.concreteArrayForward(fn, fn.Result)
}

func (p IndexedProgram) concreteArrayForward(fn Function, input TypeID) (FunctionID, bool) {
	if fn.ArrayReturn == nil || !fn.Valid() || fn.Generic || fn.Any || fn.Cast || fn.GeneratedConstructor ||
		!p.arrayInsertionSignature(fn) || fn.StraightLine != nil || fn.DeclaredArrayUnion || fn.ArrayTail != 0 ||
		fn.ArrayTailParameter != "" || len(fn.ArrayLocals)+len(fn.ArrayGuards)+len(fn.ArrayTransfers) != 0 {
		return 0, false
	}
	ret := fn.ArrayReturn
	src := ret.forward
	if src == nil || src.owner != fn.ID || src.definition != fn.Origin.Primary || src.call != ret.Call || src.site != ret.Site {
		return 0, false
	}
	decl, ok := p.forwardDeclaration(fn)
	if !ok {
		return 0, false
	}
	call, ok := p.arrayReturnSite(fn, decl.Scope, 0)
	if !ok || !call.Valid() || call.Scope != src.scope || call.receiverSpan != src.receiver || !p.validReturnShift(fn, call) {
		return 0, false
	}
	s := call.arrayShift
	if s.Callee != src.provider || src.labels == ([2]relayLabel{}) && s.Slot != 1 {
		return 0, false
	}
	if !p.onlyForwardCall(fn, call.ID) {
		return 0, false
	}
	return p.forwardProvider(fn, input, fn.Parameters[1].Type, s.Callee)
}

func (p IndexedProgram) forwardProvider(fn Function, input, element TypeID, callee FunctionID) (FunctionID, bool) {
	provider, ok := p.findFunction(callee)
	if !ok || !provider.Valid() || !p.arrayInsertionSignature(provider) {
		return 0, false
	}
	if _, ok := p.forwardDeclaration(provider); !ok {
		return 0, false
	}
	// First-match lookups cannot prove uniqueness on an unvalidated snapshot.
	// Check just this specialization and both signatures in one table pass.
	seen := map[TypeID]bool{input: false, element: false}
	for _, f := range []*Function{&fn, &provider} {
		seen[f.Parameters[0].Type], seen[f.Parameters[1].Type], seen[f.Result] = false, false, false
	}
	remaining := len(seen)
	for i := range p.Types {
		typ := &p.Types[i]
		if found, needed := seen[typ.ID]; needed {
			if found || !typ.Valid() {
				return 0, false
			}
			seen[typ.ID] = true
			remaining--
		}
	}
	if remaining != 0 {
		return 0, false
	}
	return callee, true
}

// A concrete forward has exactly one recorded call; an open relay has none.
func (p IndexedProgram) onlyForwardCall(fn Function, call ExprID) bool {
	seen := call == 0
	for _, other := range p.Calls {
		if other.ID == call && !seen {
			seen = true
			continue
		}
		if other.ID == call || fn.Origin.Primary.contains(other.Origin.Primary) {
			return false
		}
	}
	for _, intrinsic := range p.Intrinsics {
		if intrinsic.Owner == fn.ID || fn.Origin.Primary.contains(intrinsic.Origin.Primary) {
			return false
		}
	}
	return seen
}

// A lowering query may be run separately from snapshot validation. Require
// the declaration and function to still identify one another uniquely.
func (p IndexedProgram) forwardDeclaration(fn Function) (Declaration, bool) {
	var decl Declaration
	for i := range p.Declarations {
		if p.Declarations[i].ID != fn.Declaration {
			continue
		}
		if decl.ID.Valid() {
			return Declaration{}, false
		}
		decl = p.Declarations[i]
	}
	if !decl.Valid() || decl.Kind != DeclFunction || decl.Origin.Primary != fn.Origin.Primary {
		return Declaration{}, false
	}
	seen := false
	for i := range p.Functions {
		other := &p.Functions[i]
		if other.ID == fn.ID || other.Declaration == fn.Declaration {
			if seen || other.ID != fn.ID || other.Declaration != fn.Declaration {
				return Declaration{}, false
			}
			seen = true
		}
	}
	return decl, seen
}
