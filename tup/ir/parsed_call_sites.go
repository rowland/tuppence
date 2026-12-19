package ir

import (
	"crypto/sha256"
	"fmt"

	"github.com/rowland/tuppence/tup/ast"
)

// Call collection appends constructor functions but never reorders the
// installed declarations. Both passes use the same owner and lexical scope.
type parsedCallBody struct {
	definitions          map[FunctionID]*ast.BlockBody
	index                int
	declScope, callScope ScopeID
	declaration          *ast.FunctionDeclaration
}

// Retain the exact owner's call range even when no executable body was
// observed. Do not infer ownership from scope (which may be shared).
type pendingCallBody struct {
	body       *CheckedBody
	first, end int
}

func (p *IndexedProgram) collectParsedOverloadBracketCallSites(parsed map[ModuleID]*ast.Module) ([]pendingCallBody, map[ExprID]bool) {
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
	var nextScope ScopeID = 1
	prologScopes := make(map[ScopeID]bool)
	for _, alias := range p.ImportAliases {
		if alias.Source == ImportAliasSourceProlog {
			prologScopes[alias.Scope] = true
		}
	}
	definitions := make(map[FunctionID]*ast.BlockBody)
	var collect func(ScopeID, *ast.FunctionDeclaration)
	collect = func(scope ScopeID, decl *ast.FunctionDeclaration) {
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
		bodies = append(bodies, parsedCallBody{definitions, index, scope, inner, decl})
		for _, stmt := range decl.Body.Body.Statements {
			if local, ok := stmt.(*ast.FunctionDeclaration); ok {
				collect(inner, local)
			}
		}
	}
	for _, module := range p.Modules {
		syntax := parsed[module.ID]
		if syntax == nil {
			continue
		}
		for _, item := range syntax.TopLevelItems {
			if top, ok := parseModuleTopLevelFunction(item); ok {
				collect(ScopeID(module.ID), top.declaration)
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
	for _, body := range bodies {
		first := len(p.Calls)
		checked := p.collectBodyCalls(body, &returns, prefixes, computedReads)
		pending[body.index] = pendingCallBody{checked, first, len(p.Calls)}
	}
	p.resolveArrayReturns(returns)
	return pending, computedReads
}

func (p *IndexedProgram) collectBodyCalls(body parsedCallBody, returns *[]pendingArrayReturn, prefixes map[*ast.FunctionDeclaration]templatePrefix, computedReads map[ExprID]bool) *CheckedBody {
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
			owner, _ := p.findScope(declScope)
			bindings, _, _ := p.lexicalNameBindings(owner, "internal")
			if recognized && qualifier == "internal" && bindings == 0 && namedParameterIndex(irFn.Parameters, "internal") < 0 {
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
	if returns != nil && p.straightLineSignature(irFn) {
		pending = &CheckedBody{Owner: enclosing, Scope: callScope}
		// Only the primary entry crosses the AST/checked-body boundary.
		// Bind the whole file (including gaps between operations), not its path.
		if declScope == ScopeID(p.PrimaryModule) && declaration.Source != nil &&
			declaration.LHS != nil && declaration.LHS.Name != nil && declaration.LHS.Name.Name == "main" {
			pending.EntrySourceSHA256 = sha256.Sum256(declaration.Source.Contents)
		}
	}
	block := declaration.Body.Body

	var recorded ExprID
	visit := func(site parsedCallSite) {
		site.prefix = prefix
		site.shadows = outer.bindings
		if call, ok := site.expr.(*ast.FunctionCall); ok {
			if call == current {
				site.recorded = &recorded
				if call.FunctionBlock == nil {
					site.templates = templates
					site.moduleValues = prefixes != nil && templates != nil && !outer.partial
				}
			} else if root, ok := current.(*ast.FunctionCall); ok && root.FunctionBlock == nil && call.FunctionBlock == nil && pending != nil && !pending.Unsupported.Valid() {
				site.templates = templates
			}
			site.computedReads = computedReads
		}
		if site.locals == nil {
			site.locals = locals
		}
		site.infer = infer
		site.definitions = body.definitions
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
		site.direct = site.expr == direct
		p.recordParsedCallSiteExpression(callScope, site, ownerOrigin, enclosing, genericBody)
	}
	for index, stmt := range block.Statements {
		if pending != nil && !pending.Unsupported.Valid() {
			if guard, ok := stmt.(*ast.IfExpression); ok && !outer.partial &&
				!nilBodyNode(block.Expression) && declaration.Type.ReturnType != nil && !declaration.Type.InferredReturn {
				if c, handled := p.checkConditional(irFn, pending, guard, block.Expression, block.Statements[index+1:], templates, locals, returns); handled {
					p.Functions[body.index].Conditional = c
					return nil
				}
			}
			ops := runtimeOperators{p, &irFn, templates}
			if _, rhs := immutableBinding(stmt); rhs != nil {
				if e := ops.expression(rhs); e != rhs {
					bind := *stmt.(*ast.Assignment)
					bind.Right = e
					stmt = &bind
				}
			} else if expr, ok := stmt.(ast.Expression); ok {
				if call, ok := ops.expression(expr).(*ast.FunctionCall); ok {
					stmt = call
				}
			}
		}
		write := locals.planWrite(stmt, irFn)
		current = stmt
		if write.bind != nil {
			current = write.bind.Right
		}
		recorded = 0
		prefix = declaration.Body.Body.Statements[:index]
		before := len(p.Diagnostics)
		if !genericBody && p.collectArrayGuard(body, stmt, locals, visit) {
			pending.observe(p, irFn, stmt, 0, false, templates)
			templates = nil
			continue
		}
		walkParsedCallSites(stmt, visit)
		if p.rejectWrite(write, templates) {
			continue
		}
		pending.observe(p, irFn, stmt, recorded, false, templates)
		if child, ok := stmt.(*ast.FunctionDeclaration); ok {
			if prefixes != nil {
				prefixes[child] = outer.child(templates, locals)
			}
		} else {
			templates = templates.after(p, stmt, irFn)
		}
		if write.name != "" {
			var computed templateEnvironment
			if recorded.Valid() && pending != nil && !write.bind.Mut && !write.seen {
				computed = templates
			}
			p.installLocal(write, block, index, irFn, callScope, locals, p.Diagnostics[before:], computed)
		} else {
			locals.maskBreakout(stmt)
		}
	}
	prefix = declaration.Body.Body.Statements
	tail := declaration.Body.Body.Expression
	if branch, ok := tail.(*ast.IfExpression); ok && pending != nil && len(prefix) == 0 && !outer.partial {
		if c, handled := p.checkConditional(irFn, pending, branch, nil, nil, nil, locals, nil); handled {
			p.Functions[body.index].Conditional = c
			return nil
		}
	}
	current = tail
	recorded = 0
	if ret, ok := tail.(*ast.ReturnExpression); ok && ret != nil {
		tail = ret.Expression
		if tail == nil && pending.allowsBareReturn(irFn) {
			pending.BareReturn = true
		}
		// Only main observes a terminal return's operand as its result.
		if pending.isEntry() {
			current = tail
		}
	}
	if current == tail && tail != nil && pending != nil && !pending.Unsupported.Valid() {
		tail = (runtimeOperators{p, &irFn, templates}).expression(tail)
		if direct == current {
			direct = tail
		}
		current = tail
	}
	first := len(p.Calls)
	beforeTail := len(p.Diagnostics)
	walkParsedCallExpression(tail, func(site parsedCallSite) {
		site.result = site.expr == tail
		visit(site)
	})
	p.diagnoseFold(tail, templates)
	if pending != nil && !pending.BareReturn {
		pending.observe(p, irFn, current, recorded, true, templates)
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
		return matches[0], true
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
	computedReads   map[ExprID]bool // transient provenance for overload diagnostics
	recorded        *ExprID         // only the ordinary direct call for this operation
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
func (p IndexedProgram) unindexedPrologLocal(scope ScopeID, site parsedCallSite, qualifier, name string, args *ast.FunctionArguments) string {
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
	if qualifier == "" && hidden(name) {
		return name
	}
	var shadow string
	lowerArguments(args, func(e ast.Expression) (CallArgument, bool) {
		if n := parsedBareName(e); hidden(n) && site.locals.source(e) == nil {
			shadow = n
			return CallArgument{}, false
		}
		return CallArgument{}, true
	})
	return shadow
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

func (p *IndexedProgram) recordParsedCallSiteExpression(scope ScopeID, site parsedCallSite, fallbackOrigin Origin, enclosing FunctionID, genericBody bool) {
	if p.recordConcreteConstructor(scope, site, enclosing, genericBody) {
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
		headCode, argsCode := "PARSED_CALL_HEAD_UNSUPPORTED", "PARSED_CALL_ARGS_UNSUPPORTED"
		if site.bracketOverload {
			headCode, argsCode = "OVERLOAD_CALL_HEAD_UNSUPPORTED", "OVERLOAD_CALL_ARGS_UNSUPPORTED"
		}
		if !ok {
			if !site.bracketOverload {
				return
			}
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(origin, headCode,
				"overload-bracket call has unsupported callee expression"))
			return
		}
		if (len(site.locals) > 0 || len(site.shadows) > 0) && p.Prolog.Enabled {
			// Nested calls are visited first. Do not reconstruct a rejected
			// child through module lookup when lowering its parent.
			for _, d := range p.Diagnostics {
				if d.Code == "PARSED_CALL_LOCAL_UNSUPPORTED" && origin.Primary.contains(d.Origin.Primary) {
					return
				}
			}
			if local := p.unindexedPrologLocal(scope, site, qualifier, name, node.Arguments); local != "" {
				p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(origin, "PARSED_CALL_LOCAL_UNSUPPORTED", fmt.Sprintf("local %q shadows a prolog binding; local call lowering is unsupported", local)))
				return
			}
		}
		head := CallExpr{Scope: scope, Origin: origin, Name: name, Qualifier: qualifier}
		if !genericBody && p.recordCallableArguments(head, node, enclosing, site) {
			return
		}
		if !genericBody && p.recordArrayCall(head, site, enclosing) {
			return
		}
		localHead := name
		if qualifier != "" {
			localHead = qualifier
		}
		if _, shadowed := site.templates[localHead]; shadowed {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(origin, "PARSED_CALL_LOCAL_UNSUPPORTED", "local binding shadows call head "+localHead))
			return
		}
		// Determine lexical shadowing before argument adaptation. The body
		// checker still owns diagnostics outside the local-read path.
		shadowedHead := p.parameterShadowsHead(scope, enclosing, localHead)
		var diagnosedLocal, readsComputed bool
		var uses []LocalTemplateUse
		index := -1
		arguments, curry, argsOK := lowerArguments(node.Arguments, func(expr ast.Expression) (CallArgument, bool) {
			index++
			// Instantiate at the use scope, retaining the initializer span.
			if local, seen := site.templates[parsedCallArgumentValueName(expr)]; seen {
				if local.Name == nil {
					if local.owner == enclosing && local.computed.Valid() {
						readsComputed = true
						return CallArgument{Type: local.computed}, true
					}
					// Still visit other arguments for independent errors.
					diagnosedLocal = local.diagnosed
					return CallArgument{}, local.diagnosed
				}
				// A malformed legacy definition can still yield a diagnostic
				// integer call, but never a checked body or a fabricated link.
				def := parsedFunctionOriginNode(local.Name, p.SourceFiles).Primary
				if def.End-def.Start == uint32(len(local.Name.Name)) {
					uses = append(uses, LocalTemplateUse{
						Owner: local.owner, Argument: index, Name: local.Name.Name, Text: local.Initializer.String(), Definition: def,
						Initializer: parsedFunctionOriginNode(local.Initializer, p.SourceFiles).Primary,
						Use:         parsedFunctionOriginNode(expr, p.SourceFiles).Primary,
					})
				}
				if local.folded != nil {
					if len(uses) == 0 || uses[len(uses)-1].Argument != index {
						return CallArgument{}, false
					}
					uses[len(uses)-1].Text = local.folded.FoldedSource
					return local.folded.cloneFold(), true
				}
				expr = local.Initializer
			}
			// Reuse a recorded scalar child: re-lowering its arguments here
			// would lose lexical locals. Keep array provenance on its own path.
			if child, nested := expr.(*ast.FunctionCall); nested && child != nil && site.templates != nil {
				if linked, ok := p.nestedArrayArgument(scope, child); ok {
					readsComputed = readsComputed || site.computedReads[linked.FromCall]
					return linked, true
				}
				if a, ok := p.nestedCallArgument(scope, child, true); ok && a.FromCall.Valid() && p.checkedScalar(a.Type) {
					readsComputed = readsComputed || site.computedReads[a.FromCall]
					return a, true
				}
			}
			if arg, ok := p.foldInteger(expr, site.templates); ok {
				return arg, true
			}
			arg, ok := p.parsedCallArgumentFromExpression(scope, origin, expr, enclosing)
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

		if diagnosedLocal && argsOK {
			return
		}
		if !argsOK {
			// Lowering stops at the first unsupported operand. Check every
			// argument for independent fold errors before reporting the parent.
			before := len(p.Diagnostics)
			visitArgumentExpressions(node.Arguments, func(e ast.Expression) {
				p.diagnoseFold(e, site.templates)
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
			if site.locals.failedCallArgument(node.Arguments) {
				return
			}
			// Do not report an unsupported parent for an already diagnosed argument.
			if p.diagnosedChild(origin) {
				return
			}
			if !site.bracketOverload && genericBody {
				return
			}
			msg := fmt.Sprintf("call to %q has unsupported call arguments", parsedCallLabel(qualifier, name))
			if site.bracketOverload {
				msg = fmt.Sprintf("overload-bracket call to %q has unsupported call arguments", parsedCallLabel(qualifier, name))
			}
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(origin, argsCode, msg))
			return
		}
		id := p.nextCallExprID()
		call := CallExpr{
			ID: id, Scope: scope, Qualifier: qualifier, Name: name, Origin: origin,
			Arguments: arguments, Curry: curry, LocalTemplates: uses,
		}
		readsComputed = readsComputed || call.readsTemplate()
		if shadowedHead && readsComputed {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(origin, "PARSED_CALL_LOCAL_UNSUPPORTED", "parameter shadows call head "+localHead))
			return
		}
		if p.recordCallExpr(call, node, nil) {
			// A nested result is computed even when its only local input
			// was a literal template. Keep the use link on this call alone.
			if readsComputed && site.computedReads != nil {
				site.computedReads[id] = true
			}
			if site.recorded != nil {
				*site.recorded = id
			}
			p.prepareCallLiterals(p.Calls[len(p.Calls)-1])
		}
	case *ast.TypeConstructorCall:
		if p.recordTupleConstructor(scope, node, enclosing, site.direct) {
			return
		}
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

func parsedCallDiagnostic(origin Origin, code, message string) Diagnostic {
	return Diagnostic{Severity: SeverityError, Code: code, Message: message, Origin: origin}
}

func parsedCallLabel(qualifier, name string) string {
	if qualifier != "" {
		return qualifier + "." + name
	}
	return name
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

func walkParsedArguments(args *ast.FunctionArguments, visit func(parsedCallSite)) {
	visitArgumentExpressions(args, func(e ast.Expression) { walkParsedCallExpression(e, visit) })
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
	if expr == nil {
		return
	}
	switch node := expr.(type) {
	case *ast.FunctionCall:
		walkParsedCallExpression(node.Function, visit)
		walkParsedArguments(node.Arguments, visit)
		bracketed := node.ParameterTypes != nil && len(node.ParameterTypes.Parameters) != 0
		visit(parsedCallSite{expr: node, bracketOverload: bracketed})
	case *ast.TypeConstructorCall:
		walkParsedArguments(node.Arguments, visit)
		visit(parsedCallSite{expr: node, bracketOverload: node.ParameterTypes != nil && len(node.ParameterTypes.Parameters) > 0})
	case *ast.IndexedAccess:
		walkParsedCallExpression(node.Object, visit)
		walkParsedCallExpression(node.Index, visit)
	case *ast.MemberAccess:
		if object, ok := node.Object.(ast.Expression); ok {
			walkParsedCallExpression(object, visit)
		}
	case *ast.TupleLiteral:
		for _, member := range node.Members {
			if member != nil && member.Value != nil {
				walkParsedCallExpression(member.Value, visit)
			}
		}
	case *ast.AddSubExpression:
		walkParsedCallExpression(node.Left, visit)
		walkParsedCallExpression(node.Right, visit)
	case *ast.MulDivExpression:
		walkParsedCallExpression(node.Left, visit)
		walkParsedCallExpression(node.Right, visit)
	case *ast.UnaryExpression:
		walkParsedCallExpression(node.Expression, visit)
	case *ast.ReturnExpression:
		if node.Expression != nil {
			walkParsedCallExpression(node.Expression, visit)
		}
	}
}
