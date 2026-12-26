package ir

import (
	"fmt"
	"reflect"
	"slices"
	"unicode"
	"unicode/utf8"

	"github.com/rowland/tuppence/tup/ast"
)

type pendingFunction struct {
	defaults      *defaultLexical
	integerSwitch *ast.SwitchExpression
	guardedTerm   TypeID
	declaration   Declaration
	entry         ScopeEntry
	function      Function
	parsed        *ast.FunctionDeclaration
	bound         *localContract
	generics      []*ast.Identifier
	parameters    []pendingFunctionParameter
	result        *pendingFunctionType
	invalidBody   bool
}

type pendingFunctionParameter struct {
	rest         bool
	defaultValue ast.Expression
	name         string
	spec         pendingFunctionType
}

type pendingFunctionType struct {
	arguments  []pendingFunctionType
	ref        *TypeReference
	structured *pendingFunctionStructured
}

type pendingFunctionStructured struct {
	effect       EffectKind
	member       *pendingFunctionType
	members      []pendingFunctionType
	elementNames []string
	kind         TypeKind
	fixed        bool
	length       uint64
	scope        ScopeID
	origin       Origin
}

func parsedFunctionGenericParameters(lhs *ast.FunctionDeclarationLHS) []*ast.Identifier {
	if lhs == nil || lhs.ParameterTypes == nil {
		return nil
	}
	var parameters []*ast.Identifier
	seen := make(map[string]struct{})
	for _, parameter := range lhs.ParameterTypes.Parameters {
		identifier, ok := parameter.(*ast.Identifier)
		if !ok || identifier.Name == "" {
			continue
		}
		first, _ := utf8.DecodeRuneInString(identifier.Name)
		if !unicode.IsLower(first) {
			continue
		}
		if _, ok := seen[identifier.Name]; ok {
			continue
		}
		seen[identifier.Name] = struct{}{}
		parameters = append(parameters, identifier)
	}
	return parameters
}

// Detach mutable scope headers and deny writes to inherited spare capacity.
// Within compileParsedModules no intermediate snapshot escapes: later batches
// may reuse the private tails allocated by earlier appends, never their rows.
func beginSignaturePhase(program *IndexedProgram) *signaturePhase {
	*program = signatureBase(program)
	return newSignaturePhase(*program)
}

func signatureBase(program *IndexedProgram) IndexedProgram {
	staged := *program
	staged.Types = slices.Clip(program.Types)
	staged.Functions = slices.Clip(program.Functions)
	staged.Defaults = slices.Clip(program.Defaults)
	staged.Expressions = slices.Clip(program.Expressions)
	staged.Scopes = slices.Clone(program.Scopes)
	staged.Declarations = slices.Clip(program.Declarations)
	staged.Aliases = slices.Clip(program.Aliases)
	staged.TypeReferences = slices.Clip(program.TypeReferences)
	return staged
}

// Defaults and complex bodies can install constructors even in other roots.
// Only statement-free name and call returns need no such speculative edits.
func singleRootBatch(pending []pendingFunction) bool {
	for _, c := range pending {
		for _, param := range c.parameters {
			if param.defaultValue != nil {
				return false
			}
		}
		if c.integerSwitch != nil || c.guardedTerm.Valid() {
			return false
		}
		node, _, _ := statementFreeBodyExpression(c.parsed)
		switch node.(type) {
		case *ast.Identifier, *ast.FunctionIdentifier, *ast.FunctionCall:
		default:
			return false
		}
	}
	return true
}

// CompileParsedModuleFunctionDeclarations installs parsed function signatures,
// including direct declarations and type aliases in modeled plain function
// bodies, but not private declarations in exported bodies. It binds generic
// type references and collects supported body requirements, not body IR.
func CompileParsedModuleFunctionDeclarations(program *IndexedProgram, module *ast.Module, moduleID ModuleID, rootScope ScopeID, files SourceFileTable, first DeclID) (installed bool, reported []Diagnostic) {
	return compileParsedModuleFunctionDeclarations(program, module, moduleID, rootScope, files, first, nil, nil, numericTuplePreflight(module, files), nil, nil)
}

// numericTuplePreflight walks each top-level item exactly once, independently of
// type installation. Results are grouped by item for function publication.
func numericTuplePreflight(module *ast.Module, files SourceFileTable) [][]Diagnostic {
	return numericTuplePreflightWithExports(module, files, nil)
}

func numericTuplePreflightWithExports(module *ast.Module, files SourceFileTable, exports map[ast.Node]*parsedIntegerTupleExport) [][]Diagnostic {
	if module == nil {
		return nil
	}
	result := make([][]Diagnostic, len(module.TopLevelItems))
	for i, item := range module.TopLevelItems {
		var supported *ast.TupleLiteral
		if classified := exports[item]; classified != nil {
			supported = classified.tuple
		}
		walkParsedSyntax(item, func(node ast.Node) {
			if tuple, ok := node.(*ast.TupleLiteral); ok {
				if tuple == supported {
					return
				}
				for _, member := range tuple.Members {
					if member != nil && member.NumericLabel != "" {
						result[i] = append(result[i], Diagnostic{Severity: SeverityError, Code: "NUMERIC_TUPLE_UNSUPPORTED", Message: "numeric tuple literal lowering is not supported", Origin: numericTupleMemberOrigin(tuple, member, item, files)})
						break
					}
				}
			}
		})
		slices.SortStableFunc(result[i], compareNumericTupleDiagnostics)
	}
	return result
}

func numericTupleMemberOrigin(tuple *ast.TupleLiteral, member *ast.TupleMember, item ast.Node, files SourceFileTable) Origin {
	switch {
	case member != nil && member.Source != nil:
		return parsedFunctionOriginNode(member, files)
	case tuple != nil && tuple.Source != nil:
		return parsedFunctionOriginNode(tuple, files)
	case member != nil && member.Value != nil && !(reflect.ValueOf(member.Value).Kind() == reflect.Pointer && reflect.ValueOf(member.Value).IsNil()) && member.Value.Pos().Filename != "":
		return parsedFunctionOriginNode(member.Value, files)
	default:
		return parsedFunctionOriginNode(item, files)
	}
}

func compareNumericTupleDiagnostics(a, b Diagnostic) int {
	if a.Origin.Primary.File != b.Origin.Primary.File {
		return int(a.Origin.Primary.File) - int(b.Origin.Primary.File)
	}
	return int(a.Origin.Primary.Start) - int(b.Origin.Primary.Start)
}

// Keep other diagnostics in their existing positions while ordering all numeric
// tuple reports, including those from exported and non-function items.
func orderNumericTupleDiagnostics(diagnostics []Diagnostic) {
	var numeric []Diagnostic
	for _, diagnostic := range diagnostics {
		if diagnostic.Code == "NUMERIC_TUPLE_UNSUPPORTED" {
			numeric = append(numeric, diagnostic)
		}
	}
	slices.SortStableFunc(numeric, compareNumericTupleDiagnostics)
	index := 0
	for i := range diagnostics {
		if diagnostics[i].Code == "NUMERIC_TUPLE_UNSUPPORTED" {
			diagnostics[i] = numeric[index]
			index++
		}
	}
}

type withheldNumericTuple struct {
	parsed   *ast.FunctionDeclaration
	body     parsedPositionalTupleBody
	exported bool
	queued   bool
}

func withoutNumericOrigin(diagnostics []Diagnostic, origin Origin) []Diagnostic {
	filtered := make([]Diagnostic, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		if diagnostic.Code == "NUMERIC_TUPLE_UNSUPPORTED" && diagnostic.Origin.Primary == origin.Primary {
			continue
		}
		filtered = append(filtered, diagnostic)
	}
	return filtered
}

func structuredNumericTuplePreflightExempt(body *parsedStructuredTupleBody) bool {
	if body == nil {
		return false
	}
	hasLiteral := false
	for _, member := range body.members {
		if member.nested != nil {
			return true
		}
		if member.literal != nil {
			hasLiteral = true
		}
	}
	// Flat multi-member numeric literals lower on named tuple results; single-slot
	// bodies remain diagnosed as unsupported numeric tuple spellings.
	return hasLiteral && len(body.members) > 1
}

func withoutNumericTupleLiteralsInFunction(diagnostics []Diagnostic, declaration *ast.FunctionDeclaration, files SourceFileTable) []Diagnostic {
	if declaration == nil {
		return diagnostics
	}
	origins := make(map[Span]struct{})
	walkParsedSyntax(declaration, func(node ast.Node) {
		tuple, ok := node.(*ast.TupleLiteral)
		if !ok || tuple == nil {
			return
		}
		for _, member := range tuple.Members {
			if member != nil && member.NumericLabel != "" {
				origins[numericTupleMemberOrigin(tuple, member, declaration, files).Primary] = struct{}{}
				break
			}
		}
	})
	filtered := make([]Diagnostic, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		if diagnostic.Code == "NUMERIC_TUPLE_UNSUPPORTED" {
			if _, skip := origins[diagnostic.Origin.Primary]; skip {
				continue
			}
		}
		filtered = append(filtered, diagnostic)
	}
	return filtered
}

func pendingFunctionByParsed(pending []pendingFunction, parsed *ast.FunctionDeclaration) (pendingFunction, bool) {
	for _, candidate := range pending {
		if candidate.parsed == parsed {
			return candidate, true
		}
	}
	return pendingFunction{}, false
}

func tupleBodyMatchesResult(program *IndexedProgram, staged TypeTable, id TypeID, members int) bool {
	typ, ok := program.Types.Find(id)
	if !ok {
		for _, candidate := range staged {
			if candidate.ID == id {
				typ = candidate
				ok = true
				break
			}
		}
	}
	return ok && typ.Kind == TypeTuple && len(typ.Elements) == members
}

func compileParsedModuleFunctionDeclarations(program *IndexedProgram, module *ast.Module, moduleID ModuleID, rootScope ScopeID, files SourceFileTable, first DeclID, bodiesToLower *[]parsedValueBodyReference, tupleBodies *[]parsedPositionalTupleBody, numericPreflight [][]Diagnostic, rolledBackPredicates map[TypeID]bool, phase *signaturePhase) (installed bool, reported []Diagnostic) {
	if program == nil || module == nil {
		return false, nil
	}
	var exportDiagnostics []Diagnostic
	var privateNumericDiagnostics []Diagnostic
	var numericBodies []withheldNumericTuple
	publishNumeric := false
	var skippedNumeric []withheldNumericTuple
	defer func() {
		chosen := numericBodies
		if publishNumeric {
			chosen = skippedNumeric
		}
		for _, withheld := range chosen {
			if withheld.queued {
				continue
			}
			if withheld.exported {
				exportDiagnostics = append(exportDiagnostics, withheld.body.unsupported)
			} else {
				privateNumericDiagnostics = append(privateNumericDiagnostics, withheld.body.unsupported)
			}
		}
		reported = append(privateNumericDiagnostics, reported...)
		reported = append(exportDiagnostics, reported...)
		orderNumericTupleDiagnostics(reported)
		program.Diagnostics = append(program.Diagnostics, reported...)
	}()
	var pending []pendingFunction
	var diagnostics []Diagnostic
	// Module-scope type declarations are handled by the type collector.
	knownInlineAliases := make(map[*ast.InlineImportTypeReference]bool)

	// Standalone callers may retain the input, unlike the private phase loop.
	staged := *program
	if phase == nil {
		staged = signatureBase(program)
		phase = newSignaturePhase(*program)
	}
	families := &phase.families
	scopeIndices := phase.rows.scopes
	defer func() {
		for i := len(program.Scopes); i < len(staged.Scopes); i++ {
			delete(scopeIndices, staged.Scopes[i].ID)
		}
	}()
	rootIndex, ok := scopeIndices[rootScope]
	if !ok || staged.Scopes[rootIndex].Module != moduleID {
		for _, preflight := range numericPreflight {
			reported = append(reported, preflight...)
		}
		return false, reported
	}
	// Standalone signature collection must reject an invalid root before
	// traversing declarations beyond the numeric preflight.
	// The single-module fallback belongs to this invocation, never to a
	// reusable phase (which may next see another module or a retry).
	constants := phase.constants
	if constants == nil {
		constants = indexConstants(map[ModuleID]*ast.Module{moduleID: module}, nil)
	}
	contracts, ordered, diagnostics := resolveModuleContracts(module, files)
	rejected := contractMemberAlreadyRejected(ordered, program.Diagnostics, files)
	if !rejected && len(diagnostics) == 0 {
		diagnostics = staged.checkContractBodies(rootScope, ordered, files)
	}
	if rejected || len(diagnostics) != 0 {
		for _, preflight := range numericPreflight {
			diagnostics = append(diagnostics, preflight...)
		}
		return false, diagnostics
	}
	for _, item := range module.TopLevelItems {
		var decl *ast.TypeDeclaration
		switch item := item.(type) {
		case *ast.TypeDeclaration:
			decl = item
		case *ast.ExportTypeDeclaration:
			if item != nil {
				decl = &item.Type
			}
		}
		if decl != nil && decl.LHS != nil && decl.LHS.Name != nil {
			if rhs, ok := decl.RHS.(*ast.InlineImportTypeReference); ok {
				knownInlineAliases[rhs] = true
			}
		}
	}
	nextScope := phase.nextScope
	var bodies []parsedFunctionBodyScope
	bodyScopeIndices := make(map[*ast.FunctionDeclaration]int)
	addBodyScope := func(parent ScopeID, owner *ast.FunctionDeclaration) ScopeID {
		for _, stmt := range owner.Body.Body.Statements {
			if decl, ok := stmt.(*ast.TypeDeclaration); ok && decl != nil {
				if rhs, ok := decl.RHS.(*ast.InlineImportTypeReference); ok {
					knownInlineAliases[rhs] = true
				}
			}
		}
		for {
			if _, used := scopeIndices[nextScope]; !used {
				break
			}
			nextScope++
		}
		id := nextScope
		nextScope++
		scopeIndices[id] = len(staged.Scopes)
		bodyScopeIndices[owner] = len(staged.Scopes)
		bodies = append(bodies, parsedFunctionBodyScope{index: len(staged.Scopes), owner: owner})
		// Block nodes don't carry parser spans; use the owning declaration.
		staged.Scopes = append(staged.Scopes, Scope{ID: id, Parent: parent, Module: moduleID, Kind: ScopeFunction, Origin: parsedFunctionOriginNode(owner, files)})
		return id
	}
	var declarations []scopedParsedFunction
	for itemIndex, item := range module.TopLevelItems {
		first := len(declarations)
		top, topOK := parseModuleTopLevelFunction(item)
		var declaration *ast.FunctionDeclaration
		var exported bool
		var ownerTypeName string
		if topOK {
			declaration = top.declaration
			exported = top.exported
			ownerTypeName = top.ownerType
		}
		if !exported {
			boundedTypeQualified := ownerTypeName != "" && declaration != nil && declaration.LHS != nil && len(mixedBoundedSelectors(declaration.LHS)) != 0
			if !boundedTypeQualified {
				declBefore := len(declarations)
				declarations = collectScopedParsedFunctions(declarations, declaration, rootScope, addBodyScope)
				if ownerTypeName != "" && declaration != nil {
					for i := declBefore; i < len(declarations); i++ {
						if declarations[i].declaration == declaration {
							declarations[i].ownerType = ownerTypeName
						}
					}
				}
			}
		}
		supported := make(map[*ast.FunctionDeclarationLHS]bool)
		for _, scoped := range declarations[first:] {
			supported[scoped.declaration.LHS] = true
		}
		// Preflight even syntax that isn't lowered. In particular, walking an
		// export's body here must not make its private locals part of the batch.
		preflight := append([]Diagnostic(nil), numericPreflight[itemIndex]...)
		if declaration != nil {
			owner := parsedFunctionOriginNode(declaration, files)
			if body, ok := parsedNumericTupleBodyReference(declaration, owner, files); ok {
				preflight = withoutNumericOrigin(preflight, body.unsupported.Origin)
				numericBodies = append(numericBodies, withheldNumericTuple{parsed: declaration, body: body, exported: exported})
			} else if structured, ok := parsedStructuredPositionalTupleBodyReference(declaration, owner, files); ok && structured.structured != nil && structured.structured.numericLabels && structuredNumericTuplePreflightExempt(structured.structured) {
				preflight = withoutNumericTupleLiteralsInFunction(preflight, declaration, files)
			}
		}
		invalidBody := exported && len(preflight) != 0
		if invalidBody {
			exportDiagnostics = append(exportDiagnostics, preflight...)
			preflight = nil
		}
		if declaration == nil {
			// A non-function item is outside the function publication batch.
			exportDiagnostics = append(exportDiagnostics, preflight...)
			preflight = nil
		} else if !exported {
			// Record numeric errors separately: they prevent publication, but
			// must not short-circuit unrelated signature resolution.
			privateNumericDiagnostics = append(privateNumericDiagnostics, preflight...)
			preflight = nil
		}
		walkParsedSyntax(item, func(node ast.Node) {
			switch node := node.(type) {
			case *ast.FunctionDeclarationLHS:
				if len(mixedBoundedSelectors(node)) != 0 && !supported[node] {
					preflight = append(preflight, Diagnostic{Severity: SeverityError, Code: "BOUNDED_SELECTOR_UNSUPPORTED",
						Message: "overload selectors on a constrained generic declaration are not supported in this context", Origin: parsedFunctionOriginNode(node.BoundedTypeParameter.Name, files)})
				}
			case *ast.InlineImportTypeReference:
				if !knownInlineAliases[node] {
					preflight = append(preflight, Diagnostic{Severity: SeverityError, Code: "INLINE_IMPORT_TYPE_ALIAS_UNSUPPORTED",
						Message: "inline import type aliases require a module assignment or a plain function-body scope modeled for local signatures", Origin: parsedFunctionOriginNode(node, files)})
				}
			}
		})
		if exported && declaration != nil && declaration.LHS != nil && declaration.LHS.Name != nil {
			// Keep the declaration even when preflight or signature shape makes
			// this overload uncallable. Selection must see the incomplete set.
			lhs := declaration.LHS
			generic := lhs.BoundedTypeParameter != nil || len(parsedFunctionGenericParameters(lhs)) != 0
			if !generic && lhs.ParameterTypes != nil {
				_, _, generic = localExplicitBound(lhs, contracts, func(name string) bool { return staged.findFunctionScopedTypeDeclaration(rootScope, name).Valid() })
			}
			declarations = append(declarations, scopedParsedFunction{
				declaration: declaration, scope: rootScope, exported: true, ownerType: ownerTypeName,
				declarationOnly: len(preflight) != 0 || unsupportedExportSignature(declaration.Type, rootScope, files, generic),
				invalidBody:     invalidBody,
			})
			exportDiagnostics = append(exportDiagnostics, preflight...)
		} else {
			diagnostics = append(diagnostics, preflight...)
		}
	}
	nextRef := phase.nextRef
	allocateRef := func() TypeReferenceID {
		for phase.refs[nextRef] {
			nextRef++
		}
		id := nextRef
		nextRef++
		return id
	}
	nextDecl := first
	if localTypeDiagnostics := staged.stageParsedLocalAliases(bodies, files, &nextDecl, allocateRef); len(localTypeDiagnostics) != 0 {
		diagnostics = append(diagnostics, localTypeDiagnostics...)
		return false, diagnostics
	}
	for _, aliasDecl := range staged.Declarations[len(program.Declarations):] {
		if _, exists := program.Declarations.Find(aliasDecl.ID); !aliasDecl.ID.Valid() || exists {
			return false, nil
		}
	}
	nextFunction := phase.nextFn
	type scopedName struct {
		scope ScopeID
		name  string
	}
	genericNamesInScope := make(map[scopedName]bool)
	existing := len(program.Functions)
	if families.count == existing {
		existing = 0
		for _, scoped := range declarations {
			if families.scopes[scoped.scope] {
				existing = len(program.Functions)
				break
			}
		}
	}
	for _, function := range program.Functions[:existing] {
		if function.Generic {
			if declaration, ok := program.Declarations.Find(function.Declaration); ok {
				genericNamesInScope[scopedName{declaration.Scope, declaration.Name}] = true
			}
		}
	}
	// Private values occupy the module namespace even when a provider's
	// function signatures are scheduled before its value declarations.
	privateNames := privateModuleNames(module)
	for _, scoped := range declarations {
		declaration, scope := scoped.declaration, scoped.scope
		origin := parsedFunctionOriginNode(declaration, files)
		if scope == rootScope && scoped.ownerType == "" && privateNames[declaration.LHS.Name.Name] {
			diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "MODULE_VALUE_NAME_DUPLICATE", Message: fmt.Sprintf("function name %q already bound to a private value", declaration.LHS.Name.Name), Origin: parsedFunctionOriginNode(declaration.LHS.Name, files)})
		}
		var ownerTypeDecl DeclID
		if scoped.ownerType != "" && !scoped.declarationOnly {
			moduleScope := scope
			if current, ok := staged.Scopes.Find(scope); ok && current.Kind != ScopeModule {
				moduleScope = ScopeID(current.Module)
			}
			if decl, ok := staged.moduleScopeTypeDeclaration(moduleScope, scoped.ownerType); ok {
				ownerTypeDecl = decl
			}
			if !ownerTypeDecl.Valid() {
				if resolved, ok := staged.ResolveTypeName(scope, scoped.ownerType); ok {
					if typ, ok := staged.Types.Find(resolved); ok && typ.Declaration.Valid() {
						ownerTypeDecl = typ.Declaration
					}
				}
			}
			if !ownerTypeDecl.Valid() {
				ownerTypeDecl = staged.findFunctionScopedTypeDeclaration(scope, scoped.ownerType)
			}
			if !ownerTypeDecl.Valid() {
				diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "TYPE_NOT_FOUND",
					Message: fmt.Sprintf("type %q was not found", scoped.ownerType), Origin: origin})
				continue
			}
			owner, ok := staged.Declarations.Find(ownerTypeDecl)
			if !ok || owner.Kind != DeclType {
				diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "TYPE_NOT_FOUND",
					Message: fmt.Sprintf("type %q was not found", scoped.ownerType), Origin: origin})
				continue
			}
		}
		candidate := pendingFunction{
			declaration: Declaration{ID: nextDecl, Scope: scope, Name: declaration.LHS.Name.Name, Kind: DeclFunction, OwnerType: ownerTypeDecl, Exported: scoped.exported, Origin: origin},
			entry:       ScopeEntry{Name: declaration.LHS.Name.Name, Declaration: nextDecl, Offset: origin.Primary.Start},
			parsed:      declaration,
			invalidBody: scoped.invalidBody,
			defaults:    scoped.defaults,
		}
		if scoped.declarationOnly {
			pending = append(pending, candidate)
			nextDecl++
			continue
		}
		genericParameters := parsedFunctionGenericParameters(declaration.LHS)
		shadowed := func(name string) bool { return staged.findFunctionScopedTypeDeclaration(scope, name).Valid() }
		bound, selector, explicit := localExplicitBound(declaration.LHS, contracts, shadowed)
		if binder := declaration.LHS.BoundedTypeParameter; binder != nil {
			matches := contracts[binder.Contract.Name]
			if shadowed(binder.Contract.Name) || len(matches) != 1 || matches[0].LHS.TypeParameters == nil {
				diagnostic := Diagnostic{Severity: SeverityError, Code: "GENERIC_CONTRACT_BOUND_UNSUPPORTED",
					Message: "expected one unambiguous local operation contract", Origin: parsedFunctionOriginNode(binder.Contract, files)}
				if scoped.exported {
					exportDiagnostics = append(exportDiagnostics, diagnostic)
					pending = append(pending, candidate)
					nextDecl++
				} else {
					diagnostics = append(diagnostics, diagnostic)
				}
				continue
			}
			bound = matches[0]
			genericParameters = []*ast.Identifier{binder.Name}
		} else if explicit {
			if bound == nil {
				diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "GENERIC_CONTRACT_BOUND_UNSUPPORTED", Message: "expected one unambiguous local contract selector", Origin: parsedFunctionOriginNode(selector, files)})
				continue
			}
			genericParameters = []*ast.Identifier{ast.NewIdentifier(selector.Name, selector.Source, selector.StartOffset, selector.Length)}
		}
		if duplicate := duplicateParsedFormalName(declaration.Type); duplicate != nil {
			diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "DUPLICATE_FUNCTION_PARAMETER",
				Message: fmt.Sprintf("duplicate function parameter %q", duplicate.Name), Origin: parsedFunctionOriginNode(duplicate, files)})
			continue
		}
		if len(genericParameters) != 0 {
			name := declaration.LHS.Name
			key := scopedName{scope, name.Name}
			if genericNamesInScope[key] {
				diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "DUPLICATE_GENERIC_FUNCTION",
					Message: fmt.Sprintf("generic function %q is already declared in this scope", name.Name), Origin: parsedFunctionOriginNode(name, files)})
				continue
			}
			genericNamesInScope[key] = true
		}
		candidate.function = Function{ID: nextFunction, Declaration: nextDecl, Effect: EffectPure, Origin: origin, Generic: len(genericParameters) != 0}
		candidate.bound = bound
		candidate.generics = genericParameters
		for _, parameter := range genericParameters {
			candidate.function.GenericParameters = append(candidate.function.GenericParameters, parameter.Name)
		}
		if declaration.Type != nil {
			candidate.function.Effect = EffectPure
			candidate.function.ResultPending = declaration.Type.InferredReturn
			if declaration.Type.HasSideEffects {
				candidate.function.Effect = Effectful
			}
			for _, parameter := range declaration.Type.Parameters {
				name, node := parsedFunctionParameter(parameter)
				rest := isRestFormal(parameter)
				lit := formalDefaultNode(node, name)
				if id, ok := node.(*ast.Identifier); ok && !rest && !slices.Contains(candidate.function.GenericParameters, id.Name) {
					_, _, local := scoped.defaults.lookup(id.Name)
					if _, present := constants[constantKey{module: moduleID, name: id.Name}]; local || present {
						lit = id
					}
				}
				if lit != nil {
					candidate.parameters = append(candidate.parameters, pendingFunctionParameter{name: name, defaultValue: lit})
					continue
				}
				if diagnostic, bad := invalidTupleFieldDiagnostic(node, files); bad {
					diagnostics = append(diagnostics, diagnostic)
					continue
				}
				spec, ok := parsedParameterSpec(node, scope, files, candidate.function.Generic, candidate.function.Origin)
				if !ok {
					diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "FUNCTION_TYPE_UNSUPPORTED", Message: "function parameter type is not representable", Origin: parsedFunctionOriginNode(node, files)})
					continue
				}
				candidate.parameters = append(candidate.parameters, pendingFunctionParameter{name: name, spec: spec, rest: rest})
				if !candidate.function.Generic && spec.structured != nil && spec.structured.kind == TypeAny {
					candidate.function.Any = true
				}
			}
			if declaration.Type.ReturnType != nil {
				if diagnostic, bad := invalidTupleFieldDiagnostic(declaration.Type.ReturnType, files); bad {
					diagnostics = append(diagnostics, diagnostic)
					continue
				}
				spec, ok := parsedFunctionResultSpec(declaration.Type.ReturnType, scope, files, origin)
				if !ok && !declaration.Type.InferredReturn {
					diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "FUNCTION_TYPE_UNSUPPORTED", Message: "function result type is not representable", Origin: parsedFunctionOriginNode(declaration.Type.ReturnType, files)})
				}
				if ok {
					candidate.result = &spec
				}
			}
		}
		pending = append(pending, candidate)
		nextDecl++
		nextFunction++
	}
	if len(diagnostics) != 0 {
		return false, diagnostics
	}
	if len(pending) == 0 {
		return true, nil
	}
	allocate := signatureTypeIDs(phase.rows.types)
	var stagedTypes TypeTable
	invalidBodyTypes := make(map[TypeID]bool)
	addType := func(typ Type) TypeID {
		if typ.Kind == TypeOpenError || typ.Kind == TypeImplicitNil {
			for _, table := range []TypeTable{staged.Types, stagedTypes} {
				for _, old := range table {
					if old.Kind == typ.Kind && !invalidBodyTypes[old.ID] {
						return old.ID
					}
				}
			}
		}
		// Anonymous tuple identity is the ordered member types and field names.
		// A declared tuple with the same shape stays a different type.
		if typ.Kind == TypeCallable {
			for _, existing := range stagedTypes {
				if existing.Kind == TypeCallable && !invalidBodyTypes[existing.ID] && sameCallback(existing.Callable, typ.Callable) {
					return existing.ID
				}
			}
		}
		if typ.Kind == TypeTuple && typ.Application == nil {
			for _, existing := range stagedTypes {
				if invalidBodyTypes[existing.ID] || existing.Kind != TypeTuple || existing.Declaration.Valid() || existing.DefaultConstructor.Valid() {
					continue
				}
				if slices.Equal(existing.Elements, typ.Elements) && slices.Equal(existing.ElementNames, typ.ElementNames) && slices.Equal(existing.ElementDefaults, typ.ElementDefaults) {
					return existing.ID
				}
			}
		}
		typ.ID = allocate()
		stagedTypes = append(stagedTypes, typ)
		return typ.ID
	}
	var resolved, publishedResolved []ResolvedTypeReference
	var resolutionDiagnostics []Diagnostic
	// Collection has finished appending scopes. Borrow its positions only on
	// the signature reader, never on the staged program we publish. Duplicate
	// IDs make the builder's last position differ from ScopeTable.Find's first.
	signatureReader := staged
	readerScopes := scopeIndices
	if len(scopeIndices) != len(staged.Scopes) {
		readerScopes = positions(staged.Scopes, func(s Scope) ScopeID { return s.ID })
	}
	readerRows := phase.rows
	readerRows.scopes = readerScopes
	if len(staged.Declarations) != len(program.Declarations) {
		// Local aliases are still speculative, unlike the committed prefix.
		readerRows.declarations = positions(staged.Declarations, func(d Declaration) DeclID { return d.ID })
	}
	signatureReader.builderRows = &readerRows
	privateResolutionFailed := false
	for i := range pending {
		candidate := &pending[i]
		if !candidate.function.ID.Valid() {
			continue
		}
		firstType := len(stagedTypes)
		bindings := make(map[string]Type, len(candidate.generics))
		for _, parameter := range candidate.generics {
			typ := Type{Kind: TypeGenericParameter, Name: parameter.Name, Declaration: candidate.declaration.ID, Origin: parsedFunctionOriginNode(parameter, files)}
			typ.ID = addType(typ)
			bindings[typ.Name] = typ
		}
		var references []TypeReference
		genericBindings := make(map[TypeReferenceID]Type)
		collect := func(spec *pendingFunctionType) {
			for _, ref := range spec.references() {
				ref.ID = allocateRef()
				references = append(references, *ref)
				if binding, ok := bindings[ref.Name]; ok {
					genericBindings[ref.ID] = binding
				}
			}
		}
		for i := range candidate.parameters {
			if candidate.parameters[i].defaultValue == nil {
				collect(&candidate.parameters[i].spec)
			}
		}
		if candidate.result != nil {
			collect(candidate.result)
		}
		candidateResolved, failures := signatureReader.resolveTypeReferences(references, genericBindings)
		if len(failures) != 0 {
			resolutionDiagnostics = append(resolutionDiagnostics, failures...)
			if candidate.declaration.Exported {
				// Keep only the export identity; none of this overload's signature
				// types or references may be published.
				candidate.function = Function{}
				stagedTypes = stagedTypes[:firstType]
			} else {
				privateResolutionFailed = true
			}
			continue
		}
		resolved = append(resolved, candidateResolved...)
		if candidate.invalidBody {
			for _, typ := range stagedTypes[firstType:] {
				invalidBodyTypes[typ.ID] = true
			}
		} else {
			publishedResolved = append(publishedResolved, candidateResolved...)
		}
	}
	if privateResolutionFailed {
		return false, resolutionDiagnostics
	}
	exportDiagnostics = append(exportDiagnostics, resolutionDiagnostics...)
	resolvedByID := make(map[TypeReferenceID]TypeID, len(resolved))
	for _, reference := range resolved {
		resolvedByID[reference.Reference.ID] = reference.Type
	}
	materialize := func(term Type) TypeID {
		if term.ID.Valid() {
			return term.ID
		}
		return addType(term)
	}
	builder := tupleBuilder{base: staged.Types, extra: &stagedTypes, add: addType}
	var materializeTerm func(pendingFunctionType) TypeID
	resolveTerm := func(spec pendingFunctionType) Type {
		if spec.ref != nil {
			id := resolvedByID[spec.ref.ID]
			base, _ := signatureReader.findType(id)
			if base.Template != nil || len(spec.arguments) > 0 {
				var args []TypeID
				for _, arg := range spec.arguments {
					args = append(args, materializeTerm(arg))
				}
				id = builder.apply(id, args, spec.ref.Origin, 0)
			}
			return Type{ID: id}
		}
		// Some signature-only programs omit the core library. Resolve Nil at
		// the declaration site when present, never in the consuming scope.
		if spec.structured.kind == TypeImplicitNil {
			if id, ok := signatureReader.ResolveTypeName(spec.structured.scope, "Nil"); ok {
				return Type{ID: id}
			}
		}
		term := materializeFunctionStructured(spec.structured, materializeTerm)
		if term.Kind == TypeUnion {
			term.Elements = signatureReader.unionMembers(term.Elements, stagedTypes)
		}
		return term
	}
	materializeTerm = func(spec pendingFunctionType) TypeID {
		return materialize(resolveTerm(spec))
	}
	type parsedSignature struct {
		rest           int
		selectedResult TypeID
		parameters     []Type
		exported       bool
	}
	inputs := make(map[ast.Expression]defaultInput)

	signatures := make(map[scopedName][]parsedSignature)
	for i := range pending {
		candidate := &pending[i]
		if !candidate.function.ID.Valid() {
			continue
		}
		decl := candidate.declaration
		var signature []Type
		for _, parameter := range candidate.parameters {
			if parameter.defaultValue != nil {
				var typ TypeID
				at := parsedFunctionOriginNode(parameter.defaultValue, files)
				input, problem := constants.bind(staged, constantEnv{scope: decl.Scope, local: candidate.defaults, binders: candidate.function.GenericParameters}, parameter.defaultValue, at)
				if problem.Code != "" {
					return false, []Diagnostic{problem}
				}
				inputs[parameter.defaultValue] = input
				if input.member.ResolvedType.Valid() {
					typ = input.member.ResolvedType
				} else {
					arg, _, valid := input.literal()
					var ok bool
					typ, ok = staged.defaultLiteralType(candidate.declaration.Scope, arg)
					if !valid || !ok {
						return false, []Diagnostic{{Severity: SeverityError, Code: "FUNCTION_DEFAULT_UNAVAILABLE", Message: input.description() + " requires a visible default type", Origin: parsedFunctionOriginNode(parameter.defaultValue, files)}}
					}
				}
				signature = append(signature, Type{ID: typ})
				if !candidate.invalidBody {
					candidate.function.Parameters = append(candidate.function.Parameters, FunctionParameter{Name: parameter.name, Type: typ})
				}
				continue
			}
			term := anonymousTupleTerm(resolveTerm(parameter.spec), parameter.spec)
			if !candidate.invalidBody {
				typeID := materialize(term)
				formal := FunctionParameter{Name: parameter.name, Type: typeID, Rest: parameter.rest}
				if formal.Rest {
					formal.RestArray = addType(Type{Kind: TypeArray, Element: typeID, Origin: candidate.function.Origin})
				}
				candidate.function.Parameters = append(candidate.function.Parameters, formal)
			}
			signature = append(signature, term)
		}
		if !validRestTail(candidate.function.Parameters, staged.Types, stagedTypes) {
			diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "REST_POSITION_UNSUPPORTED", Message: "a rest parameter must be last or followed by one required callable", Origin: candidate.function.Origin})
			candidate.function = Function{}
			continue
		}
		if candidate.result != nil && !candidate.invalidBody {
			candidate.function.Result = materialize(anonymousTupleTerm(resolveTerm(*candidate.result), *candidate.result))
		}
		if builder.err != nil {
			return false, []Diagnostic{*builder.err}
		}
		var selectedResult TypeID
		if decl.Scope == rootScope && !candidate.function.Generic && len(concreteOverloadSelectorAST(candidate.parsed.LHS)) > 0 {
			selectedResult = candidate.function.Result
		}
		key := scopedName{decl.Scope, decl.Name}
		// In addition to modeled local functions, check module overloads
		// involving an export before they become selectable by other modules.
		if slices.ContainsFunc(signatures[key], func(previous parsedSignature) bool {
			return (decl.Scope != rootScope || decl.Exported || previous.exported) &&
				!(previous.selectedResult.Valid() && selectedResult.Valid() && previous.selectedResult != selectedResult) &&
				previous.rest == functionSelectorRest(candidate.function) && slices.EqualFunc(previous.parameters, signature, sameLocalSignatureTerm)
		}) {
			diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "DUPLICATE_FUNCTION_SIGNATURE",
				Message: fmt.Sprintf("function %q is already declared with these parameter types in this scope", decl.Name), Origin: parsedFunctionOriginNode(candidate.parsed.LHS.Name, files)})
			candidate.function = Function{}
			continue
		}
		signatures[key] = append(signatures[key], parsedSignature{functionSelectorRest(candidate.function), selectedResult, signature, decl.Exported})
		if candidate.invalidBody {
			candidate.function = Function{}
			continue
		}
		selectors := mixedBoundedSelectors(candidate.parsed.LHS)
		if len(selectors) != 0 {
			if diagnostic := checkBoundedSelectors(staged, candidate, selectors, files, stagedTypes); diagnostic != nil {
				diagnostics = append(diagnostics, *diagnostic)
				continue
			}
		} else if concrete := concreteOverloadSelectorAST(candidate.parsed.LHS); len(concrete) != 0 && !candidate.function.Generic {
			if diagnostic := checkBoundedSelectors(staged, candidate, concrete, files, stagedTypes); diagnostic != nil {
				diagnostics = append(diagnostics, *diagnostic)
				continue
			}
		} else if candidate.bound != nil && candidate.bound.LHS.TypeParameters == nil {
			if diagnostic := applyExplicitFieldBound(staged, candidate, rootScope, stagedTypes, files, contracts, addType); diagnostic != nil {
				diagnostics = append(diagnostics, *diagnostic)
			}
			continue
		} else {
			candidate.function.FieldRequirements, candidate.function.Requirements = inferParsedGenericRequirements(candidate.parsed, candidate.function, stagedTypes, files, addType)
			if candidate.bound == nil && len(candidate.function.FieldRequirements) == 0 && len(candidate.function.Requirements) == 0 {
				candidate.function.Requirements = inferConstructorBody(candidate.parsed, candidate.function, stagedTypes, files)
			}
		}
		if candidate.function.Generic {
			staged.inheritTupleBounds(&candidate.function, stagedTypes)
		}
		if diagnostic := staged.checkTupleProjections(candidate, stagedTypes, files); diagnostic != nil {
			diagnostics = append(diagnostics, *diagnostic)
			continue
		}
		if candidate.bound != nil {
			if diagnostic := applyExplicitOperationBound(staged, rootScope, candidate, stagedTypes, files); diagnostic != nil {
				diagnostics = append(diagnostics, *diagnostic)
			}
		}
	}
	if existing != 0 {
		// Existing members can acquire selectors even if a later check rejects the batch.
		staged.Functions = slices.Clone(staged.Functions)
	}
	diagnostics = append(diagnostics, validateAndAssignPendingOverloadSelectors(staged.Functions[:existing], signatureReader, pending, files, stagedTypes)...)
	if len(diagnostics) != 0 {
		return false, diagnostics
	}
	// Body indexes refer to staged functions. Publish their queues only on commit.
	var stagedBodies []parsedValueBodyReference
	var stagedTuples []parsedPositionalTupleBody
	var ready []withheldNumericTuple
	for _, withheld := range numericBodies {
		candidate, found := pendingFunctionByParsed(pending, withheld.parsed)
		if !found || !candidate.function.ID.Valid() || candidate.invalidBody || candidate.function.Generic || candidate.declaration.Scope != rootScope || !tupleBodyMatchesResult(&staged, stagedTypes, candidate.function.Result, len(withheld.body.members)) {
			skippedNumeric = append(skippedNumeric, withheld)
			continue
		}
		ready = append(ready, withheld)
	}
	if len(privateNumericDiagnostics) != 0 {
		return false, nil
	}
	for _, candidate := range pending {
		if _, exists := signatureReader.findDeclaration(candidate.declaration.ID); !candidate.declaration.ID.Valid() || exists {
			return false, nil
		}
		if _, exists := signatureReader.findFunction(candidate.function.ID); exists {
			return false, nil
		}
	}
	if singleRootBatch(pending) {
		root := &staged.Scopes[rootIndex]
		old := root.Entries
		defer func() {
			if !installed {
				root.Entries = old
			}
		}()
	} else {
		staged.Scopes = slices.Clone(staged.Scopes)
		for i := range staged.Scopes {
			staged.Scopes[i].Entries = slices.Clip(staged.Scopes[i].Entries)
		}
	}
	staged.Scopes[rootIndex].Entries = slices.Clone(staged.Scopes[rootIndex].Entries)
	for _, candidate := range pending {
		i := scopeIndices[candidate.declaration.Scope]
		staged.Scopes[i].Entries = append(staged.Scopes[i].Entries, candidate.entry)
		staged.Declarations = append(staged.Declarations, candidate.declaration)
		if candidate.function.ID.Valid() {
			if bodiesToLower != nil && candidate.declaration.Scope == rootScope && !candidate.function.Generic {
				bodyOwner := parsedFunctionOriginNode(candidate.parsed, files)
				if body, ok := parsedDirectValueBodyReference(candidate.parsed, bodyOwner, files); ok {
					body.function = len(staged.Functions)
					stagedBodies = append(stagedBodies, body)
				} else if tuple, ok := parsedPositionalTupleBodyReference(candidate.parsed, bodyOwner, files); ok && tupleBodies != nil {
					tuple.function = len(staged.Functions)
					stagedTuples = append(stagedTuples, tuple)
				} else if tupleBodies != nil {
					for i := range ready {
						if ready[i].parsed == candidate.parsed {
							body := ready[i].body
							body.function = len(staged.Functions)
							stagedTuples = append(stagedTuples, body)
							ready[i].queued = true
						}
					}
				}
			}
			if index, ok := bodyScopeIndices[candidate.parsed]; ok {
				staged.Scopes[index].Function = candidate.function.ID
			}
			// Default provenance belongs to this declaration, not its callable type.
			for i, param := range candidate.parameters {
				if param.defaultValue != nil {
					if candidate.function.defaultSpans == nil {
						candidate.function.defaultSpans = make([]Span, len(candidate.parameters))
					}
					candidate.function.defaultSpans[i] = parsedFunctionOriginNode(param.defaultValue, files).Primary
				}
			}
			staged.Functions = append(staged.Functions, candidate.function)
		}
	}
	stagedTypes = slices.DeleteFunc(stagedTypes, func(typ Type) bool { return invalidBodyTypes[typ.ID] })
	staged.Types = append(staged.Types, stagedTypes...)
	staged.TypeReferences = append(staged.TypeReferences, publishedResolved...)
	// Allocate storage constructors after all pending function IDs are installed.
	selectedCount := len(staged.Functions)
	for _, candidate := range pending {
		if candidate.invalidBody {
			continue
		}
		for i, param := range candidate.parameters {
			if param.defaultValue == nil {
				continue
			}
			// The installed function shares the staged parameter slice.
			formal := &candidate.function.Parameters[i]
			input := inputs[param.defaultValue]
			if input.member.ResolvedType.Valid() {
				formal.Default = staged.installFormalDefault(input.member)
				continue
			}
			id, ok := staged.literalFormalDefault(candidate.declaration.Scope, input, formal.Type, parsedFunctionOriginNode(param.defaultValue, files))
			if !ok {
				return false, []Diagnostic{{Severity: SeverityError, Code: "FUNCTION_DEFAULT_UNAVAILABLE", Message: input.description() + " requires an applicable constructor", Origin: parsedFunctionOriginNode(param.defaultValue, files)}}
			}
			formal.Default = id
		}
	}
	// Body-created structural types share the signature allocator. It can
	// return an existing ID for an anonymous tuple already staged.
	bodyType := func(t Type) TypeID {
		if id := staged.Types.bodyShape(t); id.Valid() {
			return id
		}
		t.ID = addType(t)
		if _, exists := staged.Types.Find(t.ID); !exists {
			staged.Types = append(staged.Types, t)
		}
		return t.ID
	}
	// Resolve concrete operators only after all overloads, including later
	// declarations, are visible. A failed body still rolls back the batch.
	guardFailed := false
	for i := range pending {
		c := &pending[i]
		var d *Diagnostic
		if c.function.ID.Valid() && !c.invalidBody && !c.function.Generic {
			// Body checks can append structural types. Refresh only the private
			// reader's type suffix; never attach prefix positions to the writer.
			signatureReader.Types = staged.Types
			union := !c.function.ResultPending && signatureReader.isArrayUnion(c.function.Result)
			d = staged.checkArrayReturn(c, bodyType, union)
		} else if c.integerSwitch != nil {
			// Reject invalid bounded bodies atomically. Call IDs are assigned
			// only in the ordinary body phase, after all defaults and expressions.
			if staged.checkSwitchBody(c.function, c.declaration.Scope, c.integerSwitch, nil) == nil {
				d = &Diagnostic{Severity: SeverityError, Code: "GENERIC_CONTRACT_BODY_UNSUPPORTED", Message: "expected an exhaustive Int switch with checked integer operands and results", Origin: c.function.Origin}
			}
		} else if c.guardedTerm.Valid() {
			d = staged.checkGuardedBody(c, bodyType)
			guardFailed = guardFailed || d != nil
		}
		if d != nil {
			c.invalidBody = true
			diagnostics = append(diagnostics, *d)
		}
	}
	if len(diagnostics) != 0 {
		if guardFailed && rolledBackPredicates != nil {
			staged.recordRolledBackPredicates(pending, rolledBackPredicates)
		}
		return false, diagnostics
	}
	if existing == 0 && families.count == len(program.Functions) {
		for _, candidate := range pending {
			families.scopes[candidate.declaration.Scope] = true
		}
		families.count = selectedCount
	}
	phase.extend(*program, staged)
	*program = staged
	if bodiesToLower != nil {
		*bodiesToLower = append(*bodiesToLower, stagedBodies...)
	}
	if tupleBodies != nil {
		*tupleBodies = append(*tupleBodies, stagedTuples...)
	}
	for _, withheld := range ready {
		if !withheld.queued {
			skippedNumeric = append(skippedNumeric, withheld)
		}
	}
	publishNumeric = true
	return true, nil
}

// A default belongs to the declaration scope, not to the caller.
func (p *IndexedProgram) literalFormalDefault(scope ScopeID, input defaultInput, typ TypeID, origin Origin) (DefaultID, bool) {
	arg, text, ok := input.literal()
	if !ok {
		return 0, false
	}
	p.ensureStorageConstructor(typ)
	ctor, _, ok := p.literalConstructor(scope, typ, arg)
	if !ok {
		return 0, false
	}
	expr := ReferenceExpr{constant: input.source, Scope: scope, Literal: arg.Literal, LiteralText: text, LiteralNegated: arg.LiteralNegated, LiteralTemplate: true, InsertedDefault: true, LiteralApplicability: arg.LiteralApplicability, ResolvedType: typ, Constructor: ctor, Adaptation: AdaptLiteral, Origin: origin}
	if arg.Literal == LiteralString {
		expr.LiteralValue, _ = decodeStringLiteral(text)
	}
	return p.installFormalDefault(expr), true
}

func formalDefaultNode(node ast.Node, name string) ast.Expression {
	switch v := node.(type) {
	case *ast.ScopedIdentifier:
		return v
	case *ast.IntegerLiteral:
		if name != "" {
			return v
		}
	}
	return nil
}

func (p *IndexedProgram) installFormalDefault(expr ReferenceExpr) DefaultID {
	expr.ID = nextExpressionID(p.Expressions)
	id := nextDefaultID(p.Defaults)
	p.Expressions = append(p.Expressions, expr)
	p.Defaults = append(p.Defaults, defaultRecord(id, expr))
	return id
}

// Export preflight must not promise a parameter that lowering cannot represent.
func parsedParameterSpec(node ast.Node, scope ScopeID, files SourceFileTable, generic bool, origin Origin) (pendingFunctionType, bool) {
	if cb, ok := node.(*ast.FunctionType); ok && !generic {
		return inlineCallableSpec(cb, scope, files, origin)
	}
	return parsedFunctionTypeSpec(node, scope, files)
}

func unsupportedExportSignature(signature *ast.FunctionDeclarationType, scope ScopeID, files SourceFileTable, generic bool) bool {
	if signature == nil {
		return false
	}
	for _, parameter := range signature.Parameters {
		switch parameter.(type) {
		case *ast.RestParameter, *ast.LabeledRestParameter:
			if signature.InferredReturn {
				return true
			}
		}
		name, node := parsedFunctionParameter(parameter)
		if formalDefaultNode(node, name) != nil {
			continue
		}
		if _, ok := node.(*ast.FunctionType); ok && signature.InferredReturn {
			return true
		}
		if _, ok := parsedParameterSpec(node, scope, files, generic, Origin{}); !ok {
			return true
		}
	}
	if signature.ReturnType != nil && !signature.InferredReturn {
		_, ok := parsedFunctionResultSpec(signature.ReturnType, scope, files, Origin{})
		return !ok
	}
	return false
}

func parsedFunctionResultSpec(node ast.Node, scope ScopeID, files SourceFileTable, origin Origin) (pendingFunctionType, bool) {
	inner := node
	if ret, ok := node.(*ast.ReturnType); ok {
		inner = ret.Type
	}
	if cb, ok := inner.(*ast.FunctionType); ok {
		return inlineCallableSpec(cb, scope, files, origin)
	}
	if _, fallible := node.(*ast.FallibleType); fallible {
		return pendingFunctionType{}, false
	}
	return parsedFunctionTypeSpec(node, scope, files)
}

// Only inline annotations are structural. References (including generic
// parameters and members of wrappers) retain their resolved semantic IDs.
func sameLocalSignatureTerm(left, right Type) bool {
	if left.ID.Valid() || right.ID.Valid() {
		return left.ID == right.ID
	}
	if left.Kind == TypeCallable || right.Kind == TypeCallable {
		return sameCallback(left.Callable, right.Callable)
	}
	return left.Kind == right.Kind && left.Element == right.Element &&
		left.FixedLength == right.FixedLength && left.Length == right.Length &&
		slices.Equal(left.Elements, right.Elements) && slices.Equal(left.ElementNames, right.ElementNames)
}

// anonymousTupleTerm copies identifier labels onto a structural tuple.
// Positional tuples keep a nil name list. Names are part of anonymous identity.
func anonymousTupleTerm(term Type, spec pendingFunctionType) Type {
	if spec.structured == nil || spec.structured.kind != TypeTuple || spec.structured.elementNames == nil {
		return term
	}
	term.ElementNames = append([]string(nil), spec.structured.elementNames...)
	return term
}

func materializeFunctionStructured(structured *pendingFunctionStructured, memberID func(pendingFunctionType) TypeID) Type {
	typ := Type{Kind: structured.kind, FixedLength: structured.fixed, Length: structured.length, Origin: structured.origin}
	if structured.kind == TypeCallable {
		sig := &CallableSignature{Effect: structured.effect}
		for i, name := range structured.elementNames {
			sig.Parameters = append(sig.Parameters, FunctionParameter{Name: name, Type: memberID(structured.members[i])})
		}
		sig.Result = memberID(structured.members[len(structured.elementNames)])
		typ.Callable = sig
		return typ
	}
	if structured.member != nil {
		typ.Element = memberID(*structured.member)
		return typ
	}
	if structured.kind == TypeTuple && len(structured.members) == 0 {
		typ.Elements = []TypeID{}
		return typ
	}
	for _, member := range structured.members {
		typ.Elements = append(typ.Elements, memberID(member))
	}
	if structured.kind == TypeTuple && structured.elementNames != nil {
		typ.ElementNames = append([]string(nil), structured.elementNames...)
	}
	return typ
}

func (spec *pendingFunctionType) references() []*TypeReference {
	if spec.ref != nil {
		refs := []*TypeReference{spec.ref}
		for i := range spec.arguments {
			refs = append(refs, spec.arguments[i].references()...)
		}
		return refs
	}
	if spec.structured == nil {
		return nil
	}
	if spec.structured.member != nil {
		return spec.structured.member.references()
	}
	var references []*TypeReference
	for i := range spec.structured.members {
		references = append(references, spec.structured.members[i].references()...)
	}
	return references
}

func parsedFunctionTypeSpec(node ast.Node, scope ScopeID, files SourceFileTable) (pendingFunctionType, bool) {
	if returnType, ok := node.(*ast.ReturnType); ok {
		node = returnType.Type
	}
	if inline, ok := node.(*ast.InlineUnion); ok && inline != nil && inline.UnionType != nil {
		node = inline.UnionType
	}
	if _, ok := node.(*ast.InferredErrorType); ok {
		return pendingFunctionType{structured: &pendingFunctionStructured{kind: TypeUnion, members: []pendingFunctionType{unionLeaf(TypeOpenError, scope, node, files)}, origin: parsedFunctionOriginNode(node, files)}}, true
	}

	if app, ok := node.(*ast.GenericType); ok && app.TypeArgs != nil {
		base, ok := parsedFunctionTypeReference(app.BaseType, scope, files)
		if !ok {
			return pendingFunctionType{}, false
		}
		spec := pendingFunctionType{ref: &base}
		for _, a := range app.TypeArgs.Arguments {
			arg, ok := parsedFunctionTypeSpec(a.Type, scope, files)
			if !ok {
				return pendingFunctionType{}, false
			}
			spec.arguments = append(spec.arguments, arg)
		}
		return spec, true
	}
	if ref, ok := parsedFunctionTypeReference(node, scope, files); ok {
		return pendingFunctionType{ref: &ref}, true
	}
	if withError, ok := node.(*ast.UnionWithError); ok {
		return parsedFunctionErrorUnion(withError.Members, withError, scope, files)
	}
	if withError, ok := node.(*ast.UnionDeclarationWithError); ok {
		return parsedFunctionErrorUnion(withError.Members, withError, scope, files)
	}
	if tuple, ok := node.(*ast.TupleType); ok {
		var members []pendingFunctionType
		for _, member := range tuple.Members {
			var memberNode ast.Node
			switch member := member.(type) {
			case *ast.TupleTypeMember:
				memberNode = member.Type
			case *ast.LabeledTupleTypeMember:
				memberNode = member.Type
			}
			spec, ok := parsedFunctionTypeSpec(memberNode, scope, files)
			if !ok {
				return pendingFunctionType{}, false
			}
			members = append(members, spec)
		}
		return pendingFunctionType{structured: &pendingFunctionStructured{members: members, elementNames: parsedTupleElementNames(tuple), kind: TypeTuple, origin: parsedFunctionOriginNode(node, files)}}, true
	}
	if union, ok := node.(*ast.UnionType); ok {
		if len(union.Members) == 0 {
			return pendingFunctionType{structured: &pendingFunctionStructured{kind: TypeAny, origin: parsedFunctionOriginNode(node, files)}}, true
		}
		var members []pendingFunctionType
		for _, member := range union.Members {
			spec, ok := parsedFunctionTypeSpec(member, scope, files)
			if !ok {
				return pendingFunctionType{}, false
			}
			members = append(members, spec)
		}
		return pendingFunctionType{structured: &pendingFunctionStructured{members: members, kind: TypeUnion, origin: parsedFunctionOriginNode(node, files)}}, true
	}
	if optional, ok := node.(*ast.NilableType); ok {
		inner, ok := parsedFunctionTypeSpec(optional.InnerType, scope, files)
		if !ok {
			return pendingFunctionType{}, false
		}
		return pendingFunctionType{structured: &pendingFunctionStructured{members: []pendingFunctionType{inner, unionLeaf(TypeImplicitNil, scope, node, files)}, kind: TypeUnion, origin: parsedFunctionOriginNode(node, files)}}, true
	}

	var element ast.ArrayElementType
	fixed := false
	length := uint64(0)
	switch array := node.(type) {
	case *ast.DynamicArrayType:
		element = array.ElementType
	case *ast.FixedSizeArrayType:
		element = array.ElementType
		fixed = true
		literal, ok := array.Size.(*ast.IntegerLiteral)
		if !ok || literal.IntegerValue < 0 {
			return pendingFunctionType{}, false
		}
		length = uint64(literal.IntegerValue)
	default:
		return pendingFunctionType{}, false
	}
	elementNode, ok := element.(ast.Node)
	if !ok {
		return pendingFunctionType{}, false
	}
	elementSpec, ok := parsedFunctionTypeSpec(elementNode, scope, files)
	if !ok {
		return pendingFunctionType{}, false
	}
	return pendingFunctionType{structured: &pendingFunctionStructured{member: &elementSpec, kind: TypeArray, fixed: fixed, length: length, origin: parsedFunctionOriginNode(node, files)}}, true
}

func unionLeaf(kind TypeKind, scope ScopeID, node ast.Node, files SourceFileTable) pendingFunctionType {
	return pendingFunctionType{structured: &pendingFunctionStructured{kind: kind, scope: scope, origin: parsedFunctionOriginNode(node, files)}}
}

func parsedFunctionErrorUnion(members interface{}, node ast.Node, scope ScopeID, files SourceFileTable) (pendingFunctionType, bool) {
	var specs []pendingFunctionType
	appendMember := func(member ast.Node) bool {
		spec, ok := parsedFunctionTypeSpec(member, scope, files)
		if !ok {
			return false
		}
		specs = append(specs, spec)
		return true
	}
	switch members := members.(type) {
	case []ast.UnionMemberType:
		for _, member := range members {
			if !appendMember(member) {
				return pendingFunctionType{}, false
			}
		}
	case ast.UnionMembers:
		for _, member := range members {
			if member == nil || !appendMember(member.Member) {
				return pendingFunctionType{}, false
			}
		}
	default:
		return pendingFunctionType{}, false
	}
	return pendingFunctionType{structured: &pendingFunctionStructured{members: append(specs, unionLeaf(TypeOpenError, scope, node, files)), kind: TypeUnion, origin: parsedFunctionOriginNode(node, files)}}, true
}

func duplicateParsedFormalName(signature *ast.FunctionDeclarationType) *ast.Identifier {
	if signature == nil {
		return nil
	}
	seen := make(map[string]bool, len(signature.Parameters))
	for _, parameter := range signature.Parameters {
		if name := parsedFormalIdentifier(parameter); name != nil {
			if seen[name.Name] {
				return name
			}
			seen[name.Name] = true
		}
	}
	return nil
}

func parsedFormalIdentifier(parameter ast.FunctionTypeParameter) *ast.Identifier {
	switch parameter := parameter.(type) {
	case *ast.LabeledParameter:
		return parameter.Identifier
	case *ast.LabeledRestParameter:
		return parameter.Identifier
	default:
		return nil
	}
}

func parsedFunctionParameter(parameter ast.FunctionTypeParameter) (string, ast.Node) {
	var name string
	if identifier := parsedFormalIdentifier(parameter); identifier != nil && identifier.Name != "_" {
		name = identifier.Name
	}
	switch parameter := parameter.(type) {
	case *ast.Parameter:
		return name, parameter.Type
	case *ast.LabeledParameter:
		return name, parameter.Type
	case *ast.RestParameter:
		return name, parameter.Type
	case *ast.LabeledRestParameter:
		if parameter.Identifier != nil && parameter.RestType != nil {
			return name, parameter.RestType.Type
		}
	}
	return name, nil
}

// invalidTupleFieldDiagnostic rejects tuple field names that a declared tuple
// would reject. Signature lowering must not publish that shape.
func invalidTupleFieldDiagnostic(node ast.Node, files SourceFileTable) (Diagnostic, bool) {
	if node == nil {
		return Diagnostic{}, false
	}
	switch n := node.(type) {
	case *ast.ReturnType:
		child, _ := n.Type.(ast.Node)
		return invalidTupleFieldDiagnostic(child, files)
	case *ast.TupleType:
		names := parsedTupleElementNames(n)
		if invalid := invalidTupleElementName(names); invalid >= 0 {
			originNode := ast.Node(n)
			if labeled, ok := n.Members[invalid].(*ast.LabeledTupleTypeMember); ok && labeled != nil && labeled.Identifier != nil {
				originNode = labeled.Identifier
			}
			return Diagnostic{Severity: SeverityError, Code: "TUPLE_FIELD_NAMES_INVALID", Message: "tuple field names must be valid and unique", Origin: parsedFunctionOriginNode(originNode, files)}, true
		}
		for _, member := range n.Members {
			var child ast.Node
			switch member := member.(type) {
			case *ast.TupleTypeMember:
				if member != nil {
					child, _ = member.Type.(ast.Node)
				}
			case *ast.LabeledTupleTypeMember:
				if member != nil {
					child, _ = member.Type.(ast.Node)
				}
			default:
				continue
			}
			if diagnostic, found := invalidTupleFieldDiagnostic(child, files); found {
				return diagnostic, true
			}
		}
	}
	return Diagnostic{}, false
}

func parsedFunctionTypeReference(node ast.Node, scope ScopeID, files SourceFileTable) (TypeReference, bool) {
	if node == nil {
		return TypeReference{}, false
	}
	name := node.String()
	switch node.(type) {
	case *ast.TypeReference, *ast.Identifier:
		return TypeReference{Scope: scope, Name: name, Origin: parsedFunctionOriginNode(node, files)}, true
	default:
		return TypeReference{}, false
	}
}

func nextFunctionID(functions FunctionTable) FunctionID {
	var next FunctionID = 1
	for _, function := range functions {
		if function.ID >= next {
			next = function.ID + 1
		}
	}
	return next
}

func parsedFunctionOriginNode(node ast.Node, files SourceFileTable) Origin {
	// GenericType can be a spanless wrapper. Its base names the application
	// in the correct source file, even for a nested or imported declaration.
	if g, ok := node.(*ast.GenericType); ok && g != nil && g.BaseType != nil && g.Pos().Filename == "" {
		node = g.BaseType
	}
	if node == nil {
		return Origin{}
	}
	file := FileID(0)
	start := uint32(node.Pos().Offset)
	end := uint32(node.End().Offset)
	for _, candidate := range files {
		if candidate.Path == node.Pos().Filename {
			file = candidate.ID
			break
		}
	}
	if file == 0 && len(files) > 0 {
		file = files[0].ID
		if end <= start {
			end = start + 1
		}
	}
	return Origin{Primary: Span{File: file, Start: start, End: end}}
}

// Signature and call-time structural types share one collision-free ID range.
func signatureTypeAllocator(types TypeTable) func() TypeID {
	usedTypes := make(map[TypeID]bool, len(types))
	for _, typ := range types {
		usedTypes[typ.ID] = true
	}
	return signatureTypeIDs(usedTypes)
}

func signatureTypeIDs[V any](usedTypes map[TypeID]V) func() TypeID {
	var next TypeID = 0x73000000
	return func() TypeID {
		for {
			if _, used := usedTypes[next]; !used {
				break
			}
			next++
		}
		id := next
		next++
		return id
	}
}

func (types TypeTable) bodyShape(t Type) TypeID {
	for _, old := range types {
		if old.Kind != t.Kind {
			continue
		}
		if t.Kind == TypeArray && old.FixedLength == t.FixedLength && old.Length == t.Length && old.Element == t.Element {
			return old.ID
		}
		if t.Kind == TypeUnion && slices.Equal(t.Elements, old.Elements) {
			return old.ID
		}
	}
	return 0
}
