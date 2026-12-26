package ir

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// Call collection appends constructor functions but never reorders the
// installed declarations. Both passes use the same owner and lexical scope.
type parsedCallBody struct {
	moduleNames          map[string]int
	definitions          map[FunctionID]*ast.BlockBody
	index                int
	declScope, callScope ScopeID
	declaration          *ast.FunctionDeclaration
	integerBinder        string                 // private Int specialization only
	top                  moduleTopLevelFunction // zero for nested declarations
}

// Retain the exact owner's call range even when no executable body was
// observed. Do not infer ownership from scope (which may be shared).
type pendingCallBody struct {
	body       *CheckedBody
	first, end int
	exits      []terminalExit
}

func (p *IndexedProgram) collectParsedOverloadBracketCallSites(parsed map[ModuleID]*ast.Module, declared map[ModuleID]map[string]int) ([]pendingCallBody, map[ExprID]bool) {
	// Match each syntax node only against its own overloads, retaining
	// function table order for the exact-origin check.
	groups := make(map[scopedFunctionName][]int)
	declarations := positions(p.Declarations, func(d Declaration) DeclID { return d.ID })
	scopes := positions(p.Scopes, func(s Scope) ScopeID { return s.ID })
	bodyScopes := indexBodyScopes(p.Scopes)
	for i := range p.Functions {
		fn := &p.Functions[i]
		if fn.GeneratedConstructor {
			continue
		}
		if decl, ok := row(p.Declarations, declarations, fn.Declaration); ok && decl.Kind == DeclFunction {
			key := scopedFunctionName{decl.Scope, decl.Name}
			groups[key] = append(groups[key], i)
		}
	}
	var bodies []parsedCallBody
	var moduleNames map[string]int
	var nextScope ScopeID = 1
	prologScopes := make(map[ScopeID]bool)
	for _, alias := range p.ImportAliases {
		if alias.Source == ImportAliasSourceProlog {
			prologScopes[alias.Scope] = true
		}
	}
	definitions := make(map[FunctionID]*ast.BlockBody)
	var collect func(ScopeID, *ast.FunctionDeclaration, moduleTopLevelFunction)
	collect = func(scope ScopeID, decl *ast.FunctionDeclaration, top moduleTopLevelFunction) {
		if decl == nil || decl.Body == nil || decl.Body.Body == nil {
			return
		}
		index, ok := p.functionForParsedDeclaration(groups, scope, decl)
		if !ok {
			return
		}
		fn := &p.Functions[index]
		match, seen := bodyScopes[fn.ID]
		inner := match.id
		if !match.unique {
			inner = scope
			// A module scope alone loses the parameter bindings that can
			// shadow prolog names during deferred candidate lookup.
			if parent, found := row(p.Scopes, scopes, scope); found && prologScopes[parent.Parent] && len(fn.Parameters) > 0 {
				for {
					if _, used := scopes[nextScope]; !used {
						break
					}
					nextScope++
				}
				inner = nextScope
				scopes[inner] = len(p.Scopes)
				bodyScopes[fn.ID] = bodyScopeMatch{inner, !seen}
				p.appendFunctionBodyScope(fn, parent, &nextScope)
			}
		}
		definitions[p.Functions[index].ID] = decl.Body.Body
		bodies = append(bodies, parsedCallBody{moduleNames, definitions, index, scope, inner, decl, "", top})
		for _, stmt := range decl.Body.Body.Statements {
			if local, ok := stmt.(*ast.FunctionDeclaration); ok {
				collect(inner, local, moduleTopLevelFunction{})
			}
		}
	}
	for _, module := range p.Modules {
		moduleNames = declared[module.ID]
		syntax := parsed[module.ID]
		if syntax == nil {
			continue
		}
		for _, item := range syntax.TopLevelItems {
			if top, ok := parseModuleTopLevelFunction(item); ok {
				collect(ScopeID(module.ID), top.declaration, top)
			}
		}
	}
	p.inferForwardArrayResults(bodies)
	// Scopes and inferred signatures are now stable. Only this builder owns
	// the maps until recorded calls have been diagnosed.
	*p = p.Query().program
	var returns []pendingArrayReturn
	// Keep unresolved operations off the function table until selection.
	pending := make([]pendingCallBody, len(p.Functions))
	// Parents precede children. Snapshot each prefix once, at the declaration,
	// rather than replaying assignments (and their diagnostics) for each child.
	prefixes := make(map[*ast.FunctionDeclaration]templatePrefix)
	computedReads := make(map[ExprID]bool)
	// Record all open edges before checking a concrete use in any body.
	for _, body := range bodies {
		if p.Functions[body.index].Generic {
			p.captureArrayRelay(body)
		}
	}
	// Ordinary calls can use a signature alone; a specialized call also
	// needs the checked generic body. Install bounded providers before any
	// ordinary consumers, including calls inside other selections.
	for _, generic := range []bool{true, false} {
		for _, body := range bodies {
			if p.Functions[body.index].Generic != generic {
				continue
			}
			first := len(p.Calls)
			expr, _, _ := statementFreeBodyExpression(body.declaration)
			sw, ok := expr.(*ast.SwitchExpression)
			if !ok {
				if generic && p.checkIntegerBody(body, expr) {
					pending[body.index] = pendingCallBody{first: first, end: len(p.Calls)}
				}
				continue
			}
			fn := p.Functions[body.index]
			scope, _ := p.findScope(body.declScope)
			if !scope.Initial || fn.Generic && len(fn.Requirements) == 0 {
				continue
			}
			if root := p.checkSwitchBody(fn, body.callScope, sw, &body); root != nil {
				p.Functions[body.index].selection = root
				pending[body.index] = pendingCallBody{first: first, end: len(p.Calls)}
			}
		}
		// A loop local may call a generic conditional declared later.
		if generic {
			for _, body := range bodies {
				first := len(p.Calls)
				if p.Functions[body.index].Generic && p.checkIntegerLoop(body) {
					pending[body.index] = pendingCallBody{first: first, end: len(p.Calls)}
				}
			}
		}
	}
	cycles := p.resolveErrorExits(bodies)
	for _, body := range bodies {
		if d, ok := cycles[p.Functions[body.index].Result]; ok {
			p.Diagnostics = append(p.Diagnostics, d)
		}
		if p.Functions[body.index].loop != nil || p.Functions[body.index].selection != nil || p.Functions[body.index].StraightLine != nil || p.Functions[body.index].Conditional != nil {
			continue
		}
		first := len(p.Calls)
		if p.Functions[body.index].arrayRelay != nil || p.recordAliasedRelay(body) {
			continue
		}
		if p.checkLoopBody(body) {
			pending[body.index] = pendingCallBody{first: first, end: len(p.Calls)}
			continue
		}
		sites := &pending[body.index]
		sites.first = first
		sites.body = p.collectBodyCalls(body, &returns, prefixes, computedReads, &sites.exits, nil)
		sites.end = len(p.Calls)
	}
	p.resolveArrayReturns(returns)
	return pending, computedReads
}

// Control-flow prefixes need their own exit analysis, even when their
// dedicated checker declined the body.
func controlPrefix(stmt ast.Statement) bool {
	// A simple early return preserves the outer frame on fallthrough.
	if path, _ := arrayGuardReturn(stmt); len(path) == 1 && scalarGuardSyntax(path[0]) {
		return false
	}
	var node ast.Node = stmt
	switch a := stmt.(type) {
	case *ast.Assignment:
		node = a.Right
	case *ast.CompoundAssignment:
		node = a.Right
	}
	switch node.(type) {
	case *ast.IfExpression, *ast.SwitchExpression, *ast.ForExpression, *ast.Block,
		*ast.ReturnExpression, *ast.TryExpression, *ast.BreakExpression, *ast.ContinueExpression:
		return true
	}
	return false
}

func (p *IndexedProgram) collectBodyCalls(body parsedCallBody, returns *[]pendingArrayReturn, prefixes map[*ast.FunctionDeclaration]templatePrefix, computedReads map[ExprID]bool, exits *[]terminalExit, probe *initializerFlow) *CheckedBody {
	declaration, declScope, callScope := body.declaration, body.declScope, body.callScope
	irFn := p.Functions[body.index]
	ownerOrigin := parsedFunctionOriginNode(declaration, p.SourceFiles)
	if !ownerOrigin.Valid() {
		ownerOrigin = irFn.Origin
	}
	// A direct intrinsic body is not an ordinary module call or a UFCS call.
	if expr, _, ok := statementFreeBodyExpression(declaration); ok {
		if call, ok := expr.(*ast.FunctionCall); ok {
			qualifier, name, recognized := parsedCallExpressionHead(call.Function)
			_, captured := prefixes[declaration].bindings["internal"]
			if recognized && qualifier == "internal" && !captured && p.intrinsicNamespaceVisible(declScope, irFn.ID) {
				origin := parsedFunctionOriginNode(call, p.SourceFiles)
				if !origin.Valid() {
					origin = ownerOrigin
				}
				p.lowerIntrinsic(irFn, call, name, origin)
				return nil
			}
		}
	}
	enclosing := irFn.ID
	genericBody := irFn.Generic
	var templates templateEnvironment
	outer := prefixes[declaration]
	if !genericBody {
		templates = outer.bindings
		if templates == nil {
			templates = templateEnvironment{}
		}
		// Indexed names and parameters use their ordinary resolution paths.
		for _, param := range irFn.Parameters {
			delete(templates, param.Name)
		}
		if scope, ok := p.findScope(callScope); ok && scope.Function == enclosing {
			for _, e := range scope.Entries {
				delete(templates, e.Name)
			}
		}
	}
	direct, _, _ := statementFreeBodyExpression(declaration)
	locals := localBindings{}
	arrayScope := arrayNames{outer: outer.bindings, module: body.moduleNames}
	var contexts arrayContexts
	infer := func() arrayContexts {
		if contexts.shapes == nil {
			contexts = p.arrayUseContexts(irFn, callScope, declaration.Body.Body)
		}
		return contexts
	}
	// A closure in an initializer sees only earlier statements.
	var prefix []ast.Statement
	var current ast.Node
	var pending *CheckedBody
	entry := declScope == ScopeID(p.PrimaryModule) && declaration.LHS != nil &&
		declaration.LHS.Name != nil && declaration.LHS.Name.Name == "main"
	if returns != nil && p.straightLineSignature(irFn) {
		pending = &CheckedBody{Owner: enclosing, Scope: callScope}
		// Only the primary entry crosses the AST/checked-body boundary.
		// Bind the whole file (including gaps between operations), not its path.
		if entry && declaration.Source != nil {
			pending.EntrySourceSHA256 = sha256.Sum256(declaration.Source.Contents)
		}
	}
	block := declaration.Body.Body
	resultExpr := exitExpression(block.Expression)
	syntax := transferSyntax{p, callScope}
	unionResult := p.unionResult(irFn.Result)
	typedResult := exits != nil && !genericBody && (!entry || unionResult && p.hasSuccess(irFn.Result)) && !irFn.Any && !irFn.ResultPending && p.typedCallValue(irFn.Result)
	statements := block.Statements
	var branches *branchExits
	if typedResult && !outer.partial && !irFn.DeclaredArrayUnion && declaration.Type.ReturnType != nil {
		resultSyntax := declaration.Type.ReturnType
		if ret, ok := resultSyntax.(*ast.ReturnType); ok && ret != nil {
			resultSyntax = ret.Type
		}
		switch resultSyntax.(type) {
		case *ast.InferredErrorType, *ast.UnionWithError, *ast.UnionDeclarationWithError:
			branches = syntax.branchExits(statements, resultExpr)
			if branches != nil {
				statements = statements[:branches.prefix]
			}
		}
	}
	plan, result, _ := syntax.planTransfers(statements, resultExpr)
	// An inferred entry has no declared destination for its escaping errors.
	// Collect the same straight-line tries, keeping the signature pending.
	inferredEntry := pending.isEntry() && irFn.ResultPending && declaration.Type.InferredReturn
	sequential := false
	if inferredEntry || unionResult && branches == nil && len(result.operands) == 0 {
		result, sequential = syntax.sequentialExit(statements, resultExpr)
	}
	terminalTransfer := (typedResult || inferredEntry) && len(result.operands) > 0
	transfers := typedResult && (len(plan) > 0 || branches != nil)
	flow := probe
	if flow == nil {
		flow = &initializerFlow{}
	}
	var active *initializerFlow
	if transfers {
		active = flow

		// Binding a value does not make an early return or a conditional
		// operand executable as part of a straight-line prefix.
		pending = nil
	} else {
		plan = nil
	}
	operands := make(operandResults)
	reads := func() bodyReads {
		return bodyReads{
			prefix: pending, operands: operands, flow: active, transfers: plan,
			p: p, fn: &irFn, scope: callScope, locals: locals, env: templates,
			computed: computedReads, moduleNames: body.moduleNames,
			complete: prefixes != nil && templates != nil && !outer.partial,
		}
	}
	var recorded ExprID
	hasConstructor := genericBody && slices.ContainsFunc(irFn.Requirements, func(op OperationRequirement) bool { return op.Name == "new" })
	visit := func(site parsedCallSite) {
		if probe != nil {
			site.await = &probe.await
		}
		if site.result && pending != nil && len(pending.Operations) > 0 {
			if last := pending.Operations[len(pending.Operations)-1]; last.Index != nil {
				site.indexPayload = last.Result
			}
		}
		site.transferValue = transfers || terminalTransfer || unionResult && site.expr == current
		site.prefix = prefix
		site.shadows = outer.bindings
		site.arrayScope = arrayScope
		site.integerBinder = body.integerBinder
		if site.expr == current && site.recorded == nil {
			site.recorded = &recorded
		}
		if call, ok := site.expr.(*ast.FunctionCall); ok {
			if site.recorded != nil && call.FunctionBlock == nil {
				if site.templates == nil {
					site.templates = templates
				}
				site.moduleValues = prefixes != nil && templates != nil && !outer.partial
			}
			if head, ok := call.Function.(*ast.FunctionIdentifier); ok && head != nil && head.Source == nil && pending != nil && !pending.Unsupported.Valid() {
				site.operands = operands
			}
			site.computedReads = computedReads
		}
		if site.locals == nil {
			site.locals = locals
		}
		site.infer = infer
		site.definitions = body.definitions
		// A construction through a visible binder is not a free call. As
		// with open edges, defer concrete lookup until substitution.
		if call, ok := site.expr.(*ast.FunctionCall); hasConstructor && ok {
			name := parsedConstructorBinder(call.Function)
			if _, local := site.locals[name]; !local && namedParameterIndex(irFn.Parameters, name) < 0 && slices.Contains(irFn.GenericParameters, name) {
				return
			}
		}
		// Already checked and retained on the generic owner. A concrete
		// CallExpr cannot contain the caller's open type parameter.
		if len(irFn.OpenCalls) > 0 {
			origin := parsedFunctionOriginNode(site.expr, p.SourceFiles)
			for _, edge := range irFn.OpenCalls {
				if edge.Origin.Primary == origin.Primary {
					return
				}
			}
		}
		p.recordParsedCallSiteExpression(callScope, site, ownerOrigin, enclosing, genericBody)
	}
	failedPrefix := false
	indexCandidate := pending != nil && indexConsumer(block) && indexBlockMatches(declaration)
	for index, stmt := range statements {
		if pending != nil && !failedPrefix && !pending.Unsupported.Valid() {
			if guard, ok := stmt.(*ast.IfExpression); ok && !outer.partial &&
				!nilBodyNode(block.Expression) && declaration.Type.ReturnType != nil && !declaration.Type.InferredReturn {
				if c, handled := p.checkConditional(irFn, pending, guard, block.Expression, block.Statements[index+1:], reads(), returns); handled {
					p.Functions[body.index].Conditional = c
					return nil
				}
			}
		}
		// Operator lookup is semantic work even after execution is ruled out.
		if pending != nil {
			ops := runtimeOperators{p, &irFn, templates, callScope}
			if assignment, _ := singleAssignment(stmt); assignment != nil {
				if e := ops.initializer(assignment); e != assignment.Right {
					bind := *assignment
					bind.Right = e
					stmt = &bind
				}
			} else if expr, ok := stmt.(ast.Expression); ok {
				if call, ok := ops.expression(expr).(*ast.FunctionCall); ok {
					stmt = call
				}
			}
		}
		if tr, ok := stmt.(*ast.TryExpression); ok && (typedResult || inferredEntry) && sequential && !transfers {
			prefix = statements[:index]
			current = tr.Expression
			deps := reads()
			deps.flow = flow
			exit := deps.bindTransfer([]ast.Expression{tr.Expression}, true, visit)
			if inferredEntry {
				// The call operation retains both paths; only success reaches the suffix.
				if step, ok := deps.transferOperandStep(exit, ""); !ok || len(step.normal) == 0 || !exit.call.Valid() {
					return nil
				}
			} else if !deps.continuingType(exit, valueUse{}).Valid() || !exit.call.Valid() {
				return nil
			}
			if pending != nil && !pending.Unsupported.Valid() {
				pending.observe(p, irFn, tr.Expression, exit.call, false, templates)
				if !pending.Unsupported.Valid() {
					pending.Operations[len(pending.Operations)-1].propagate = true
				}
			}
			continue
		}
		write := locals.planWrite(stmt, irFn)
		write.arrayScope = arrayScope
		current = stmt
		if write.bind != nil {
			current = write.bind.Right
		}
		recorded = 0
		prefix = declaration.Body.Body.Statements[:index]
		before := len(p.Diagnostics)
		checkedReturn := false
		if branch, ok := current.(*ast.IfExpression); ok && !genericBody {
			terminal := !entry && !irFn.Any && !irFn.ResultPending && current == stmt && p.typedCallValue(irFn.Result)
			if terminal || p.checkedScalar(irFn.Result) {
				checkedReturn = reads().checkGuardArms(branch, checkedPredicates{}, terminal, false)
			}
		}
		if !genericBody && !checkedReturn && p.collectArrayGuard(body, stmt, locals, visit) {
			pending.observe(p, irFn, stmt, 0, false, templates)
			templates = nil
			continue
		}
		invalid := false
		var continuing TypeID
		_, blockStatement := stmt.(*ast.Block)
		if e, ok := current.(ast.Expression); ok && !genericBody && !blockStatement {
			deps := reads()
			deps.consumed = write.name != ""
			_, original := immutableBinding(block.Statements[index])
			comparison, _ := original.(*ast.RelationalComparison)
			if binding, ok := plan[original]; ok {
				exit := deps.bindTransfer(binding.operands, binding.propagate, visit)
				continuing = deps.continuingType(exit, valueUse{original, write.name})
				invalid = !continuing.Valid()
			} else {
				invalid = deps.walk(e, func(site parsedCallSite) {
					if site.expr == e {
						site.comparison = comparison
					}
					visit(site)
				}, nil)
			}
		} else {
			walkParsedCallSites(stmt, visit)
		}
		if p.rejectWrite(write, templates) {
			continue
		}
		if reads().failedWrite(write, invalid) {
			// A stopped path still owns written calls and diagnostics. Only
			// an incomplete reachable initializer stops private collection.
			if transfers && probe != nil && !flow.stopped {
				return nil
			}
			// The failed binding blocks reads but does not erase earlier
			// definitions needed to check independent operands. Guard publication
			// cannot rely on a diagnostic that may await overload resolution.
			failedPrefix = true
			continue
		}
		indexed := indexCandidate && !failedPrefix && len(pending.Operations) == index && reads().observeIndexBinding(stmt)
		alias := p.typedAlias(irFn, templates, write)
		if alias.computed.Valid() {
			pending.observeAlias(p, irFn, write, alias.computed)
		} else if !indexed {
			pending.observeExpression(p, irFn, stmt, recorded, false, templates, operands)
		}
		if child, ok := stmt.(*ast.FunctionDeclaration); ok {
			if prefixes != nil {
				prefixes[child] = outer.child(templates, locals)
			}
		} else {
			templates = templates.after(p, stmt, irFn, write)
		}
		if write.name != "" {
			var computed templateEnvironment
			// Even callers without an executable schedule need the selected
			// initializer's type to check subsequent uses.
			if recorded.Valid() && !write.bind.Mut && !write.seen {
				computed = templates
			}
			reads().installBinding(write, block, index, before, computed, continuing, alias)
			if indexed && pending.Operations[index].Index != nil {
				// Only the successful path reaches the next expression.
				templates[write.name] = localTemplate{owner: irFn.ID, computed: pending.Operations[index].Result}
			}
			if computed != nil && pending != nil && !pending.Unsupported.Valid() {
				// A choice checks its arms before final plan publication.
				op := &pending.Operations[len(pending.Operations)-1]
				op.Result = computed[write.name].computed
				_, rhs := immutableBinding(block.Statements[index])
				if cmp, comparison := rhs.(*ast.RelationalComparison); comparison {
					op.recordComparison(cmp)
					if p.resolveBodyCall(op) {
						computed[write.name] = localTemplate{owner: irFn.ID, computed: op.Result}
					}
				}
			}
		} else if write.bind != nil {
			// Single assignments overlapping parameters are not installed as
			// locals. Subsequent shifts can no longer assume the original value.
			_, name := singleAssignment(stmt)
			if arrayScope.masked == nil {
				arrayScope.masked = make(map[string]bool)
			}
			arrayScope.masked[name] = true
		} else {
			locals.maskBreakout(stmt)
		}
	}
	prefix = statements
	if branches != nil {
		// An incomplete condition blocks inference, not diagnostics for
		// earlier returns whose reachability was already established.
		bound, complete := reads().bindBranchExits(branches, block, visit)
		if complete || probe == nil {
			*exits = bound
		}
		return nil
	}
	tail := declaration.Body.Body.Expression
	if branch, ok := tail.(*ast.IfExpression); ok && pending != nil && len(prefix) == 0 && !outer.partial {
		if c, handled := p.checkConditional(irFn, pending, branch, nil, nil, reads(), nil); handled {
			p.Functions[body.index].Conditional = c
			return nil
		}
	}
	current = tail
	if ret, ok := tail.(*ast.ReturnExpression); ok && ret != nil {
		tail = resultExpr
		if tail == nil && pending.allowsBareReturn(irFn) {
			pending.BareReturn = true
		}
		// Observe the operand, not the return wrapper, for executable union exits.
		if pending.isEntry() || unionResult {
			current = tail
		}
	}
	first := len(p.Calls)
	beforeTail := len(p.Diagnostics)
	builder := arrayBuilder{p: p, owner: irFn, scope: callScope}

	shift, d := builder.checkReturnShift(tail, locals, arrayScope)
	if d != nil {
		p.Diagnostics = append(p.Diagnostics, *d)
		return pending
	}
	if op, ok := tail.(*ast.MulDivExpression); ok && shift != nil {
		tail = operatorCall(shift.Operator, op.Left, op.Right, op.BaseNode)
		if current == op {
			current = tail
		}
		if direct == op {
			direct = tail
		}
	}
	// The semantic return operand is the same with or without `return`.
	// Executable eligibility remains separate.
	checkTail := inferredEntry && terminalTransfer || typedResult && (transfers || sequential || !slices.ContainsFunc(prefix, controlPrefix))
	checkReturn := checkTail && !flow.stopped
	if branch, ok := tail.(*ast.IfExpression); ok && checkReturn && branch != nil && branch.HasElse {
		// With a prefix or explicit return, diagnose the result arms without
		// admitting a new executable conditional shape.
		reads().checkGuardArms(branch, checkedPredicates{}, true, true)
	}
	if checkTail {
		if terminalTransfer {
			exit := reads().bindTransfer(result.operands, result.propagate, visit)
			if checkReturn && (transfers || !failedPrefix) && len(p.Diagnostics) == beforeTail {
				if typedResult {
					*exits = []terminalExit{exit}
				}
				// A terminal try returns both alternatives to this same caller.
				if probe == nil && !failedPrefix && (unionResult || inferredEntry) && result.propagate && len(result.operands) == 1 && pending != nil && exit.call.Valid() {
					pending.observe(p, irFn, result.operands[0], exit.call, true, templates)
					return pending
				}
				if probe == nil && !failedPrefix && !result.propagate && exit.at.Valid() && pending != nil && p.checkedScalar(irFn.Result) {
					return reads().observeFallback(result.operands, exit)
				}
			}
			return nil
		}
	}
	var root ExprID

	tail, _ = reads().collectResult(tail, current, direct == tail, func(site parsedCallSite) {
		if site.result {
			site.arrayShift = shift
			if site.recorded == nil && checkReturn {
				site.recorded = &root
			}
		}
		visit(site)
		if site.result && site.recorded != nil {
			root = *site.recorded
		}
	})
	if checkReturn && !flow.stopped && tail != nil && len(p.Diagnostics) == beforeTail {
		value := reads().returnOperand(tail, root)
		if unionResult && !value.typ.Valid() && !root.Valid() {
			value.typ = reads().sequentialValue(tail)
		}
		*exits = []terminalExit{{returnValue: value}}
	}
	var parameter string
	if len(p.Functions[body.index].ArrayGuards) > 0 && !irFn.DeclaredArrayUnion {
		parameter = guardTailParameter(irFn, prefix, tail)
	}
	if !p.checkFinalArrayCall(irFn, callScope, tail, first, returns, false) {
		if name := parsedBareName(tail); name != "" && parameter == "" && locals[name].source == nil && namedParameterIndex(irFn.Parameters, name) < 0 && p.Functions[body.index].guardName(name) {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(parsedFunctionOriginNode(tail, p.SourceFiles), "ARRAY_BLOCK_SCOPE", "array binding is not visible outside its guard"))
			return pending
		}
		p.returnArrayCallLocal(irFn, locals, tail)
	}
	if len(p.Diagnostics) == beforeTail {
		if irFn.DeclaredArrayUnion {
			p.checkDeclaredArrayTail(body.index, tail)
		} else {
			p.checkGuardTail(&p.Functions[body.index], tail, callScope, parameter)
		}
		if !genericBody && declaration.Type.InferredReturn {
			p.joinArrayGuards(body.index)
		}
	}
	return pending
}

func (p *IndexedProgram) checkFinalArrayCall(fn Function, scope ScopeID, tail ast.Expression, first int, returns *[]pendingArrayReturn, private bool) bool {
	node, ok := tail.(*ast.FunctionCall)
	if !ok || fn.Generic || len(p.Calls) <= first {
		return false
	}
	last := len(p.Calls) - 1
	call := p.Calls[last]
	if call.Scope == scope && call.Origin.Primary == parsedFunctionOriginNode(node, p.SourceFiles).Primary {
		item := pendingArrayReturn{owner: fn.ID, index: last}
		if callee := p.checkArrayReturnCall(item); callee.Valid() && returns != nil {
			if private {
				// A pending result already selected one callee. Retain only
				// its identity and the site, never a discarded probe's call ID.
				item = pendingArrayReturn{guardCallee: callee, site: call.Origin.Primary}
			}
			*returns = append(*returns, item)
		}
	}
	return true
}

func (p IndexedProgram) functionForParsedDeclaration(groups map[scopedFunctionName][]int, declScope ScopeID, declaration *ast.FunctionDeclaration) (int, bool) {
	if declaration == nil || declaration.LHS == nil || declaration.LHS.Name == nil || !declScope.Valid() {
		return 0, false
	}
	name := declaration.LHS.Name.Name
	matches := groups[scopedFunctionName{declScope, name}]
	switch len(matches) {
	case 0:
		return 0, false
	case 1:
		// A rejected overload may have the same spelling as the sole survivor.
		fn := p.Functions[matches[0]]
		at := parsedFunctionOriginNode(declaration, p.SourceFiles)
		return matches[0], !at.Valid() || !fn.Origin.Valid() || fn.Origin.Primary == at.Primary
	default:
		wantOrigin := parsedFunctionOriginNode(declaration, p.SourceFiles)
		if !wantOrigin.Valid() {
			return 0, false
		}
		for _, i := range matches {
			fn := p.Functions[i]
			if fn.Origin.Valid() && fn.Origin.Primary == wantOrigin.Primary {
				return i, true
			}
		}
		return 0, false
	}
}

type parsedCallSite struct {
	await           *TypeID     // first unresolved argument in a private inference probe
	blocked         *bool       // consumer waiting on a provisional result
	arrayShift      *ArrayShift // Resolved terminal array parameter update.
	arrayScope      arrayNames
	indexPayload    TypeID    // only the direct consumer of a guarded index
	frame           *Function // Region view, including carried slots and prior step locals.
	integerBinder   string
	comparison      *ast.RelationalComparison // original saved comparison, before operator lowering
	transferValue   bool                      // semantic result only, never an executable operation
	transferred     map[ast.Expression]TypeID // continuing types for this call only
	operands        operandResults            // checked operands of synthetic operators
	computedReads   map[ExprID]bool           // transient provenance for overload diagnostics
	recorded        *ExprID                   // only the ordinary direct call for this operation
	templates       templateEnvironment
	shadows         templateEnvironment // names only, even for nested prolog calls
	moduleValues    bool
	prefix          []ast.Statement
	definitions     map[FunctionID]*ast.BlockBody
	infer           func() arrayContexts
	locals          localBindings
	direct          bool
	expr            ast.Expression
	result          bool // final expression, including after local declarations
	bracketOverload bool // overload selector brackets on any callable head (fn or type-ctor)
}

// Assignment locals without a lowered binding must not silently resolve
// to the prolog. Leave modeled array operands to array call lowering.
func (p IndexedProgram) unindexedPrologLocal(scope ScopeID, site parsedCallSite, qualifier, name string, args *ast.FunctionArguments, ufcs bool) string {
	caller, _ := p.findScope(scope)
	module, _ := p.findScope(ScopeID(caller.Module))
	hidden := func(n string) bool {
		_, inherited := site.shadows[n]
		if _, exists := site.locals[n]; !exists && !inherited {
			return false
		}
		for _, alias := range p.ImportAliases {
			if alias.Scope == module.Parent && alias.Source == ImportAliasSourceProlog && alias.LocalName == n {
				return true
			}
		}
		return false
	}
	if !ufcs && qualifier == "" && hidden(name) {
		return name
	}
	var shadow string
	lowerArguments(args, func(e ast.Expression) (CallArgument, bool) {
		if n := parsedBareName(e); hidden(n) && site.locals.source(e) == nil {
			// A modeled local operand is read through the template environment,
			// not through the prolog. Check the selector after matching arguments.
			if local := site.templates[n]; ufcs && n == name && (local.Name != nil || local.computed.Valid()) {
				return CallArgument{}, true
			}
			shadow = n
			return CallArgument{}, false
		}
		return CallArgument{}, true
	})
	return shadow
}

// The compiler namespace is available only after lexical lookup is exhausted.
func (p IndexedProgram) intrinsicNamespaceVisible(scope ScopeID, fn FunctionID) bool {
	if p.parameterShadowsHead(scope, fn, "internal") {
		return false
	}
	current, ok := p.findScope(scope)
	for steps := 0; ok && steps < len(p.Scopes); steps++ {
		if count, _, _ := p.lexicalNameBindings(current, "internal"); count != 0 {
			return false
		}
		if current.Initial {
			return true
		}
		current, ok = p.findScope(current.Parent)
	}
	return false
}

func (p IndexedProgram) parameterShadowsHead(scope ScopeID, enclosing FunctionID, name string) bool {
	// A leaf without indexed declarations may share its parent's scope.
	if fn, ok := p.findFunction(enclosing); ok && namedParameterIndex(fn.Parameters, name) >= 0 {
		return true
	}
	current, ok := p.findScope(scope)
	for steps := 0; ok && !current.Initial && steps < len(p.Scopes); steps++ {
		if count, _, _ := p.lexicalNameBindings(current, name); count != 0 {
			return false
		}
		if fn, found := p.bodyScopeFunction(current); found && namedParameterIndex(fn.Parameters, name) >= 0 {
			return true
		}
		current, ok = p.findScope(current.Parent)
	}
	return false
}

type ordinaryOperands struct {
	arguments                                   []CallArgument
	uses                                        []LocalTemplateUse
	curry, ok                                   bool
	diagnosedLocal, readsComputed, nestedResult bool
}

// Contextual array arguments do not change how scalar siblings are folded.
func (p IndexedProgram) scalarCallOperand(scope ScopeID, origin Origin, expr ast.Expression, enclosing FunctionID, env templateEnvironment) (CallArgument, bool) {
	if arg, ok := p.foldInteger(expr, env); ok {
		return arg, true
	}
	return p.parsedCallArgumentFromExpression(scope, origin, expr, enclosing)
}

// offset keeps template links in source order across application stages.
func (p IndexedProgram) ordinaryCallOperands(scope ScopeID, origin Origin, enclosing FunctionID, site parsedCallSite, args *ast.FunctionArguments, chained bool, offset int) ordinaryOperands {
	var out ordinaryOperands
	index := offset - 1
	out.arguments, out.curry, out.ok = lowerArguments(args, func(expr ast.Expression) (CallArgument, bool) {
		index++
		if id, ok := site.transferred[expr]; ok {
			out.readsComputed = true
			return CallArgument{Type: id}, true
		}
		if computed, ok := site.operands[expr]; ok {
			out.readsComputed = true
			return CallArgument{Type: computed.Result}, true
		}
		if _, branch := expr.(*ast.IfExpression); branch && site.operands != nil {
			return CallArgument{}, false
		}
		// Instantiate at the use scope, retaining the initializer span.
		if local, seen := site.templates[parsedCallArgumentValueName(expr)]; seen {
			if local.Name == nil {
				if local.computedFor(enclosing) {
					out.readsComputed = true
					return CallArgument{Type: local.computed}, true
				}
				// Still visit other arguments for independent errors.
				out.diagnosedLocal = local.diagnosed
				return CallArgument{}, local.diagnosed
			}
			return p.localTemplateArgument(scope, origin, expr, enclosing, local, index, &out.uses)
		}
		// Resolve scalar and array children together. An array-only probe
		// can return a constructor's type without its checked call edge.
		if nestedBodyCall(expr) && site.templates != nil {
			linked, ok := p.nestedCallArgument(scope, expr, true)
			if chained && index == 0 && (!ok || !linked.FromCall.Valid() || !p.typedReceiver(scope, linked.Type)) {
				return CallArgument{}, false
			}
			if ok {
				out.nestedResult = out.nestedResult || linked.FromCall.Valid() && p.checkedNestedResult(scope, linked.Type)
				out.readsComputed = out.readsComputed || site.computedReads[linked.FromCall] ||
					linked.FromCall.Valid() && p.typedCallValue(linked.Type)
				return linked, true
			}
		}
		arg, ok := p.scalarCallOperand(scope, origin, expr, enclosing, site.templates)
		if !ok && site.moduleValues {
			// Only ordinary same-module values, never a synthetic local use.
			name := parsedCallArgumentValueName(expr)
			if id, resolved := p.ResolveValueReference(scope, name); resolved {
				d, _ := p.findDeclaration(id)
				s, _ := p.findScope(scope)
				if lit := d.IntegerLiteral; lit != nil && d.Scope == ScopeID(s.Module) {
					return CallArgument{Literal: LiteralInteger, LiteralTemplate: true, IntegerLiteral: lit, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude(lit.Magnitude)}, true
				}
			}
		}
		return arg, ok
	})
	return out
}

// Publish the written expression's result only after its call has committed.
func (site parsedCallSite) recordResult(id ExprID, readsComputed bool) {
	if readsComputed && site.computedReads != nil {
		site.computedReads[id] = true
	}
	if site.recorded != nil {
		*site.recorded = id
	}
}

func (p *IndexedProgram) recordParsedCallSiteExpression(scope ScopeID, site parsedCallSite, fallbackOrigin Origin, enclosing FunctionID, genericBody bool) {
	if p.recordConcreteConstructor(scope, site, enclosing, genericBody) || p.recordTupleConstructor(scope, enclosing, site) {
		return
	}
	switch node := site.expr.(type) {
	case *ast.FunctionCall:
		qualifier, name, ok := parsedCallExpressionHead(node.Function)
		origin := parsedFunctionOriginNode(node, p.SourceFiles)
		if !origin.Valid() {
			origin = fallbackOrigin
		}
		if ok && qualifier == "" && !genericBody && p.recordParameterCall(CallExpr{Scope: scope, Name: name, Origin: origin}, enclosing, node, site.result || site.direct) {
			return
		}
		if call, diag, handled := p.contextualBracketCall(scope, origin, node, enclosing); handled {
			if diag == nil && site.direct && call.Indexed != nil && !call.DeferredOwner.Valid() && !call.Curry {
				if fn, found := p.findFunction(enclosing); found && fn.Result.Valid() && fn.Result != call.Indexed.Result {
					if result, known := p.findType(fn.Result); known && result.Kind == TypeNominal {
						d := parsedCallDiagnostic(call.Origin, "INDEXED_CALL_RESULT", "indexed function result does not match the declared return type")
						diag = &d
					}
				}
			}
			if diag != nil {
				p.Diagnostics = append(p.Diagnostics, *diag)
			} else {
				call.ID = p.nextCallExprID()
				p.recordCallExpr(call, nil, nil)
			}
			return
		}
		headCode := "PARSED_CALL_HEAD_UNSUPPORTED"
		if site.bracketOverload {
			headCode = "OVERLOAD_CALL_HEAD_UNSUPPORTED"
		}
		child, method := callResultHead(node)
		chained := child != nil && !genericBody && site.templates != nil
		if chained {
			name, ok = method, true
		}
		if !ok {
			if !site.bracketOverload {
				if prior, yes := node.Function.(*ast.FunctionCall); yes && !genericBody && node.FunctionBlock == nil {
					p.checkImmediateApplication(prior, node, scope, enclosing, origin, site)
				}
				return
			}
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(origin, headCode,
				"overload-bracket call has unsupported callee expression"))
			return
		}
		// Resolve named receivers in the active frame, not just the signature.
		args := node.Arguments
		var receiver string
		if s := site.arrayShift; s != nil && s.receiver {
			receiver = s.leftName
		}
		var producer ExprID
		if !genericBody && site.namedReceiverSite(node, qualifier) && (!args.PartialApplication || p.arrayFormal(enclosing, qualifier) && site.frame == nil) {
			if id, found := p.receiverSource(scope, enclosing, site.frame, site.templates, qualifier); found {
				producer = id
				receiver = qualifier
			}
		}
		ufcs := chained || receiver != ""
		if (len(site.locals) > 0 || len(site.shadows) > 0) && p.Prolog.Enabled {
			// Nested calls are visited first. Do not reconstruct a rejected
			// child through module lookup when lowering its parent.
			for _, d := range p.Diagnostics {
				if d.Code == "PARSED_CALL_LOCAL_UNSUPPORTED" && origin.Primary.contains(d.Origin.Primary) {
					return
				}
			}
			if local := p.unindexedPrologLocal(scope, site, qualifier, name, args, ufcs); local != "" {
				p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(origin, "PARSED_CALL_LOCAL_UNSUPPORTED", fmt.Sprintf("local %q shadows a prolog binding; local call lowering is unsupported", local)))
				return
			}
		}
		head := CallExpr{Scope: scope, Origin: origin, Name: name, Qualifier: qualifier}

		localHead := name
		if qualifier != "" {
			localHead = qualifier
		}

		// Determine lexical shadowing before argument adaptation. The body
		// checker still owns diagnostics outside the local-read path.
		shadowedHead := !ufcs && p.parameterShadowsHead(scope, enclosing, localHead)
		local, shadowed := site.templates[localHead]

		if !genericBody && !chained && !shadowed && !shadowedHead && p.recordCallableArguments(head, node, enclosing, site) {
			return
		}
		if ufcs {
			qualifier = ""
			args = p.normalizeReceiver(&head, node, receiver, producer, site.templates)
		}
		if shadowed && !chained && (receiver == "" || site.frame == nil && !producer.Valid() && !local.stringTemplate(enclosing)) {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(origin, "PARSED_CALL_LOCAL_UNSUPPORTED", "local binding shadows call head "+localHead))
			return
		}
		if !genericBody && !chained && p.recordArrayCall(head, site, enclosing, args) {
			return
		}
		operands := p.ordinaryCallOperands(scope, origin, enclosing, site, args, chained, 0)
		if operands.diagnosedLocal && operands.ok {
			return
		}
		if !operands.ok {
			// Lowering stops at the first unsupported operand. Check every
			// argument for independent fold errors before reporting the parent.
			before := len(p.Diagnostics)
			openArgument := false
			visitArgumentExpressions(node.Arguments, func(e ast.Expression) {
				p.diagnoseFold(e, site.templates)
				if genericBody && !openArgument {
					if typ, ok := p.parameterTypeOfEnclosingFunction(enclosing, parsedCallArgumentValueName(e)); ok {
						openArgument = !p.validTypeForGenericOwner(typ, 0, make(map[TypeID]bool), true)
					}
				}
			})
			if len(p.Diagnostics) > before {
				return
			}
			if fn, found := p.findFunction(enclosing); found && len(fn.ArrayGuards) > 0 {
				before := len(p.Diagnostics)
				lowerArguments(node.Arguments, func(e ast.Expression) (CallArgument, bool) {
					name := parsedBareName(e)
					if _, visible := site.locals[name]; !visible && namedParameterIndex(fn.Parameters, name) < 0 && fn.guardName(name) {
						p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(parsedFunctionOriginNode(e, p.SourceFiles), "ARRAY_BLOCK_SCOPE", "array binding is not visible outside its guard"))
						return CallArgument{}, false
					}
					return CallArgument{}, true
				})
				if len(p.Diagnostics) > before {
					return
				}
			}
			// Projected contract operations are checked on the generic owner.
			if !site.bracketOverload && genericBody && !openArgument {
				return
			}
			p.rejectUnsupportedOperands(site, node.Arguments, origin, parsedCallLabel(qualifier, name))
			return
		}
		id := p.nextCallExprID()
		arguments, uses := operands.arguments, operands.uses
		call := head
		call.ID, call.Arguments, call.Curry = id, arguments, operands.curry
		call.LocalTemplates, call.arrayShift = uses, site.arrayShift

		if call.hasReceiver() {
			if receiver != "" && !producer.Valid() && len(uses) > 0 && uses[0].Argument == 0 && arguments[0].Literal == LiteralString {
				literal := uses[0]
				call.receiverToken.literal = &literal
			}
			if p.rejectShadowedReceiver(call, site, enclosing) {
				return
			}
		}
		readsComputed := operands.readsComputed || call.readsTemplate()
		if shadowedHead && readsComputed {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(origin, "PARSED_CALL_LOCAL_UNSUPPORTED", "parameter shadows call head "+localHead))
			return
		}
		if site.comparison != nil && !shadowedHead {
			if d := p.comparisonRange(call, site.comparison); d != nil {
				p.Diagnostics = append(p.Diagnostics, *d)
				return
			}
		}
		if operands.nestedResult && !site.bracketOverload && !call.Curry && p.unsupportedNestedConsumer(call) {
			p.Diagnostics = append(p.Diagnostics, unsupportedCallArguments(origin, callLabel(call), false))
			return
		}
		var shadowedProducer string
		if shadowedHead && !genericBody && !chained && !site.result {
			shadowedProducer = localHead
		}
		if p.recordCallExprWithIndexPayload(call, node, nil, site, shadowedProducer) {
			// A nested result is computed even when its only local input
			// was a literal template. Keep the use link on this call alone.
			site.recordResult(id, readsComputed)
			p.prepareCallLiterals(p.Calls[len(p.Calls)-1])
		}
	case *ast.TypeConstructorCall:
		if !site.bracketOverload {
			return
		}
		qualifier, name, ok := parsedTypeConstructorHead(node.TypeReference)
		origin := parsedFunctionOriginNode(node, p.SourceFiles)
		if !origin.Valid() {
			origin = fallbackOrigin
		}
		if !ok {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(origin, "OVERLOAD_CALL_HEAD_UNSUPPORTED",
				"type constructor call has unsupported type reference"))
			return
		}
		id := p.nextCallExprID()
		call := CallExpr{ID: id, Scope: scope, Qualifier: qualifier, Name: name, Origin: origin}
		if !p.recordCallExpr(call, nil, node) {
			return
		}
	}
}

// A linked argument does not prove the consumer accepts it. Reject silent
// mismatches during the walk so parents see the failed dependency. Leave
// ambiguity and specific resolution errors in their usual diagnostic phase.
func (p IndexedProgram) unsupportedNestedConsumer(call CallExpr) bool {
	if !p.consumesNestedString(call) {
		return false
	}
	r := p.FindCallCandidatesWithResolution(call)
	if r.OverloadAmbiguity != nil || len(r.Functions) != 0 {
		return false
	}
	// A template read does not make an otherwise unsupported String
	// consumer recordable. Let specific resolution failures take precedence.
	ds, pending := p.callResolutionFailures(call, r, false)
	return len(ds) == 0 && !pending
}

// Follow the recorded operands, including through an intermediate integer
// result. Sibling calls outside this dependency tree do not participate.
func (p IndexedProgram) consumesNestedString(call CallExpr) bool {
	for _, arg := range call.Arguments {
		if !arg.FromCall.Valid() {
			continue
		}
		if p.checkedString(call.Scope, arg.Type) {
			return true
		}
		if child, ok := p.findCall(arg.FromCall); ok && p.consumesNestedString(child) {
			return true
		}
	}
	return false
}

// Never replace a failed dependency's diagnostic with a parent error.
func (p *IndexedProgram) rejectUnsupportedOperands(site parsedCallSite, args *ast.FunctionArguments, origin Origin, label string) {
	if !site.locals.failedCallArgument(args) && !p.diagnosedChild(origin) {
		p.Diagnostics = append(p.Diagnostics, unsupportedCallArguments(origin, label, site.bracketOverload))
	}
}

func unsupportedCallArguments(origin Origin, label string, bracket bool) Diagnostic {
	if bracket {
		return parsedCallDiagnostic(origin, "OVERLOAD_CALL_ARGS_UNSUPPORTED", fmt.Sprintf("overload-bracket call to %q has unsupported call arguments", label))
	}
	return parsedCallDiagnostic(origin, "PARSED_CALL_ARGS_UNSUPPORTED", fmt.Sprintf("call to %q has unsupported call arguments", label))
}

func parsedCallDiagnostic(origin Origin, code, message string) Diagnostic {
	return Diagnostic{Severity: SeverityError, Code: code, Message: message, Origin: origin}
}

func parsedCallLabel(qualifier, name string) string {
	if qualifier != "" {
		return qualifier + "." + name
	}
	return name
}

// Recognize only the syntax. The collector must still link a typed child.
func callResultHead(node *ast.FunctionCall) (ast.Expression, string) {
	member, ok := node.Function.(*ast.MemberAccess)
	if !ok || member == nil || node.ParameterTypes != nil || node.FunctionBlock != nil || node.Arguments == nil || node.Arguments.PartialApplication {
		return nil, ""
	}
	child, _ := member.Object.(ast.Expression)
	if name := parsedBareName(member.Member); nestedBodyCall(child) && name != "" {
		return child, name
	}
	return nil, ""
}

// A named receiver reads an existing binding. Retain the initializer ID
// separately: an immutable local may be read more than once.
func (p IndexedProgram) receiverSource(scope ScopeID, owner FunctionID, frame *Function, env templateEnvironment, name string) (ExprID, bool) {
	if name == "" {
		return 0, false
	}
	if env[name].stringTemplate(owner) {
		id, ok := p.defaultLiteralType(scope, CallArgument{Literal: LiteralString})
		return 0, ok && p.checkedString(scope, id)
	}
	if local, ok := env[name]; ok && local.owner == owner && local.producer.Valid() {
		return local.producer, p.typedReceiver(scope, local.computed)
	}
	var typ TypeID
	if frame != nil {
		if i := namedParameterIndex(frame.Parameters, name); i >= 0 {
			typ = frame.Parameters[i].bindingType()
		}
	} else {
		typ, _ = p.parameterTypeOfEnclosingFunction(owner, name)
	}
	return 0, typ.Valid() && p.namedReceiverType(scope, typ, frame == nil)
}

// A curry boundary does not remove the receiver from the captured arguments.
func (site parsedCallSite) namedReceiverSite(node *ast.FunctionCall, qualifier string) bool {
	return qualifier != "" && !site.bracketOverload && node.FunctionBlock == nil && node.Arguments != nil
}

func (p IndexedProgram) normalizeReceiver(head *CallExpr, node *ast.FunctionCall, receiver string, producer ExprID, env templateEnvironment) *ast.FunctionArguments {
	head.Qualifier, head.Receiver, head.CallReceiver = "", receiver, receiver == ""
	object := node.Function.(*ast.MemberAccess).Object.(ast.Expression)
	head.receiverSpan = parsedFunctionOriginNode(object, p.SourceFiles).Primary
	if receiver != "" {
		head.receiverToken = &receiverToken{name: parsedBareName(object), span: head.receiverSpan, producer: producer, curry: node.Arguments.PartialApplication}
		if producer.Valid() {
			head.receiverToken.producerSpan = env[receiver].producerSpan
		}
	}
	return receiverArguments(node)
}

func (p IndexedProgram) localValueVisible(scope ScopeID, site parsedCallSite, owner FunctionID, name string) bool {
	_, local := site.locals[name]
	_, inherited := site.shadows[name]
	inFrame := site.frame != nil && namedParameterIndex(site.frame.Parameters, name) >= 0
	return local || inherited || inFrame || p.parameterShadowsHead(scope, owner, name)
}

func (p *IndexedProgram) rejectShadowedReceiver(call CallExpr, site parsedCallSite, owner FunctionID) bool {
	if !p.localValueVisible(call.Scope, site, owner, call.Name) {
		return false
	}
	if len(call.Arguments) > 0 && p.hasHomeCandidate(call) {
		return false
	}
	p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(call.Origin, "PARSED_CALL_LOCAL_UNSUPPORTED", "local binding shadows lexical fallback "+call.Name))
	return true
}

// Share the original operand nodes with checked-body collection. Do not
// mutate the parsed call, reorder its labels or synthesize source spans.
func receiverArguments(node *ast.FunctionCall) *ast.FunctionArguments {
	args := *node.Arguments
	object := node.Function.(*ast.MemberAccess).Object.(ast.Expression)
	pos := []*ast.Argument{ast.NewArgument(object, false)}
	if args.Args != nil {
		pos = append(pos, args.Args.Args...)
	}
	args.Args = ast.NewArguments(pos)
	return &args
}

func parsedCallExpressionHead(expr ast.Expression) (qualifier, name string, ok bool) {
	switch node := expr.(type) {
	case *ast.Identifier:
		if node == nil || node.Name == "" {
			return "", "", false
		}
		return "", node.Name, true
	case *ast.FunctionIdentifier:
		if node == nil || node.Name == "" {
			return "", "", false
		}
		return "", node.Name, true
	case *ast.MemberAccess:
		if node == nil || node.Member == nil {
			return "", "", false
		}
		memberName := parsedBareName(node.Member)
		if memberName == "" {
			return "", "", false
		}
		// Owner-scoped calls (Type.anyName, including the conventional "new") use a
		// TypeIdentifier/TypeReference receiver; value-qualified calls use a bare-name object.
		if typeOwner, ok := parsedCallTypeOwnerQualifier(node.Object); ok {
			return typeOwner, memberName, true
		}
		qualifier = parsedBareName(node.Object)
		name = memberName
		return qualifier, name, qualifier != "" && name != ""
	}
	return "", "", false
}

// parsedCallTypeOwnerQualifier is CallExpr.Qualifier for Type.member (or
// Module.Type.member). Compiler-generated default constructors are named "new";
// call-site recording does not treat that name specially.
func parsedCallTypeOwnerQualifier(obj ast.Node) (typeOwner string, ok bool) {
	switch receiver := obj.(type) {
	case *ast.TypeIdentifier:
		if receiver != nil && receiver.Name != "" {
			return receiver.Name, true
		}
	case *ast.TypeReference:
		if receiver != nil {
			_, name, headOK := parsedTypeConstructorHead(receiver)
			if headOK && name != "" {
				return name, true
			}
		}
	}
	return "", false
}

func parsedTypeConstructorHead(ref *ast.TypeReference) (qualifier, name string, ok bool) {
	if ref == nil || ref.TypeIdentifier == nil || ref.TypeIdentifier.Name == "" {
		return "", "", false
	}
	if len(ref.Identifiers) == 0 {
		return "", ref.TypeIdentifier.Name, true
	}
	if len(ref.Identifiers) != 1 || ref.Identifiers[0] == nil {
		return "", "", false
	}
	return ref.Identifiers[0].Name, ref.TypeIdentifier.Name, true
}

func walkParsedCallSites(node ast.Node, visit func(parsedCallSite)) {
	if node == nil {
		return
	}
	// Blocks implement Expression, but calls live in statements or the trailing
	// block expression; walk the body instead of as a leaf expr.
	if block, ok := node.(*ast.Block); ok {
		walkParsedBlockCallSites(block, visit)
		return
	}
	if expr, ok := node.(ast.Expression); ok {
		walkParsedCallExpression(expr, visit)
		return
	}
	switch node := node.(type) {
	case *ast.Assignment:
		if node.Right != nil {
			walkParsedCallExpression(node.Right, visit)
		}
	case *ast.CompoundAssignment:
		if node.Right != nil {
			walkParsedCallExpression(node.Right, visit)
		}
	case *ast.ReturnExpression:
		if node.Expression != nil {
			walkParsedCallExpression(node.Expression, visit)
		}
	}
}

func walkParsedBlockCallSites(block *ast.Block, visit func(parsedCallSite)) {
	if block == nil || block.Body == nil {
		return
	}
	for _, stmt := range block.Body.Statements {
		walkParsedCallSites(stmt, visit)
	}
	if block.Body.Expression != nil {
		walkParsedCallExpression(block.Body.Expression, visit)
	}
}

func visitArgumentExpressions(args *ast.FunctionArguments, visit func(ast.Expression)) {
	if args != nil {
		if args.Args != nil {
			for _, arg := range args.Args.Args {
				if arg != nil {
					visit(arg.Expr)
				}
			}
		}
		if args.LabeledArgs != nil {
			for _, arg := range args.LabeledArgs.Args {
				if arg != nil && arg.Argument != nil {
					visit(arg.Argument.Expr)
				}
			}
		}
	}
}

func (p IndexedProgram) diagnosedChild(origin Origin) bool {
	for _, d := range p.Diagnostics {
		if d.Severity == SeverityError && origin.Primary != d.Origin.Primary && origin.Primary.contains(d.Origin.Primary) {
			return true
		}
	}
	return false
}

func walkParsedCallExpression(expr ast.Expression, visit func(parsedCallSite)) {
	bodyReads{}.walk(expr, visit, nil)
}

// Reads and constant folding can discover failures in different passes.
// Order only the diagnostics produced within this expression.
func (p *IndexedProgram) orderOperandDiagnostics(start int) {
	slices.SortStableFunc(p.Diagnostics[start:], func(a, b Diagnostic) int { return cmp.Compare(a.Origin.Primary.Start, b.Origin.Primary.Start) })
}

// Walk in postorder. Visit every operand even when a sibling failed, but
// never try to lower a consumer with invalid inputs.
func (r bodyReads) walk(expr ast.Expression, visit func(parsedCallSite), deferred *[]ast.Expression) bool {
	if expr == nil {
		return false
	}
	invalid := false
	if r.regionOK != nil && !r.regionOperand(expr) {
		*r.regionOK = false
		// Unsupported lowering is not a failed operand. Let the ordinary
		// call collector check lexical heads, selectors and curry boundaries
		// in the disposable probe. Only a failed dependency blocks the call.
		switch n := expr.(type) {
		case *ast.Identifier, *ast.FunctionIdentifier:
			// A local can hide a module name even when it has no value.
			r.failedName(parsedBareName(expr))
			return true
		case *ast.FunctionCall:
			if n == nil || n.Arguments == nil {
				return true
			}
			// Binding expressions use the ordinary operator diagnostics.
			// Other unsupported regions retain their existing fallback.
			head, _ := n.Function.(*ast.FunctionIdentifier)
			invalid = r.bindingRHS == nil && head != nil && head.Source == nil
		case *ast.TypeConstructorCall:
			if n == nil {
				return true
			}
		default:
			invalid = true
		}
	}
	operand := r
	operand.consumed = true
	child := func(e ast.Expression) {
		if operand.walk(e, visit, deferred) {
			invalid = true
		}
	}
	independent := func(e ast.Expression) {
		// These children (tuple members, indexes, comparisons) were not
		// traversed by the ordinary root operator rewrite.
		if r.regionOK == nil {
			child(e)
			return
		}
		e = (runtimeOperators{r.p, r.fn, r.env, r.scope}).expression(e)
		start := len(r.p.Diagnostics)
		member := operand
		member.independentOperand = true
		if member.walk(e, visit, deferred) {
			invalid = true
		}
		if r.p.diagnoseFold(e, r.env) {
			// Merge a delayed fold only within its arithmetic operand. Never
			// reorder an enclosing tuple across a blocked call's selector.
			r.p.orderOperandDiagnostics(start)
			invalid = true
		}
	}
	var transferred map[ast.Expression]TypeID
	args := func(a *ast.FunctionArguments, operator bool) {
		// Preserve legacy standalone argument diagnostics. If lowering is
		// blocked by an invalid operand, check the other reads ourselves.
		var names []ast.Expression
		pending := &names
		if operator || r.regionOK != nil {
			// Neither synthesized operators nor private switch regions
			// retain standalone argument diagnostics. Check reads now.
			pending = nil
		}
		start := 0
		if r.p != nil {
			start = len(r.p.Diagnostics)
		}
		visitArgumentExpressions(a, func(e ast.Expression) {
			if plan, ok := r.transfers[e]; ok {
				id := operand.argumentValue(e, plan, visit)
				if !id.Valid() {
					invalid = true
				} else {
					if transferred == nil {
						transferred = make(map[ast.Expression]TypeID)
					}
					transferred[e] = id
				}
				return
			}
			if operand.walk(e, visit, pending) {
				invalid = true
			}
			// A failed constant expression blocks its consumer just like
			// a failed binding. Still walk all siblings before returning.
			if r.p != nil && r.complete && r.p.diagnoseFold(e, r.env) {
				invalid = true
			}
		})
		if invalid && r.p != nil {
			for _, e := range names {
				r.invalid(e, nil)
			}
			if !r.complete {
				visitArgumentExpressions(a, func(e ast.Expression) { r.p.diagnoseFold(e, r.env) })
			}
			// A recovery-only operator has no deferred names. Keep its
			// children's traversal order, as in the original arithmetic AST.
			if !operator || !r.independentOperand {
				r.p.orderOperandDiagnostics(start)
			}
		}
	}
	switch node := expr.(type) {
	case *ast.FunctionCall:
		if name := parsedBareName(node.Function); name != "" {
			invalid = r.failedName(name) || invalid
		} else if receiver, _ := callResultHead(node); receiver != nil {
			child(receiver)
		} else if prior, ok := node.Function.(*ast.FunctionCall); ok && prior.Arguments != nil && prior.Arguments.PartialApplication {
			// A capture reads the same lexical bindings as its application.
			child(prior)
		} else if q, member, ok := parsedCallExpressionHead(node.Function); ok && q != "" && (r.failedName(q) || r.failedArrayMember(q, member)) {
			invalid = true
		} else {
			walkParsedCallExpression(node.Function, visit)
		}
		// runtimeOperators synthesizes a spanless head, not a written call.
		head, _ := node.Function.(*ast.FunctionIdentifier)
		args(node.Arguments, head != nil && head.Source == nil)
		if invalid {
			// Written type names do not depend on the argument values.
			// Resolve them without recording or ranking the blocked call.
			if _, d := r.p.overloadSelectorsForASTCall(r.scope, node, r.p.SourceFiles); d != nil {
				r.p.Diagnostics = append(r.p.Diagnostics, *d)
			}
			return true
		}
		bracketed := node.ParameterTypes != nil && len(node.ParameterTypes.Parameters) != 0
		// Lexical facts belong to the expression being visited, regardless
		// of the outer operation or whether it can execute.
		site := parsedCallSite{expr: node, bracketOverload: bracketed, transferred: transferred}
		if node.FunctionBlock == nil || r.regionOK != nil {
			site.templates = r.env
		}
		return r.call(site, visit)
	case *ast.TypeConstructorCall:
		args(node.Arguments, false)
		if invalid {
			if _, d := r.p.overloadSelectorsForASTTypeConstructor(r.scope, node, r.p.SourceFiles); d != nil {
				r.p.Diagnostics = append(r.p.Diagnostics, *d)
			}
			return true
		}
		return r.call(parsedCallSite{expr: node, templates: r.env, transferred: transferred, bracketOverload: node.ParameterTypes != nil && len(node.ParameterTypes.Parameters) > 0}, visit)
	case *ast.IfExpression:
		// Never publish arm calls as eager operands. A failed condition still
		// leaves both arms available for independent diagnostics.
		if test := choiceCondition(node); r.complete && test != nil && node.HasElse && len(node.Blocks) == 2 {
			return r.checkChoice(node, test) || invalid
		}
		if r.regionOK != nil {
			for _, condition := range node.Conditions {
				if e, ok := condition.(ast.Expression); ok {
					independent(e)
				}
			}
			for _, block := range node.Blocks {
				if block != nil && block.Body != nil {
					r.checkArm(block.Body)
				}
			}
		}
	case *ast.IndexedAccess:
		independent(node.Object)
		independent(node.Index)
	case *ast.MemberAccess:
		if object, ok := node.Object.(ast.Expression); ok {
			independent(object)
		}
	case *ast.TupleLiteral:
		for _, member := range node.Members {
			if member != nil && member.Value != nil {
				independent(member.Value)
			}
		}
	case *ast.RelationalComparison:
		if r.regionOK != nil {
			independent(node.Left)
			independent(node.Right)
		}
	case *ast.AddSubExpression:
		child(node.Left)
		child(node.Right)
	case *ast.MulDivExpression:
		child(node.Left)
		child(node.Right)
	case *ast.UnaryExpression:
		child(node.Expression)
	case *ast.ReturnExpression:
		if node.Expression != nil {
			child(node.Expression)
		}
	}
	return invalid || r.p != nil && r.invalid(expr, deferred)
}
