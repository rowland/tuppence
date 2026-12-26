package ir

import (
	"fmt"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/source"
)

// BuildIndexedProgramReport builds a snapshot and returns its diagnostic report.
func BuildIndexedProgramReport(filenames []string, target CompilationTarget, prolog PrologConfig, sources map[FileID]*source.Source) (IndexedProgram, DiagnosticReport, []string) {
	program, invalid := BuildIndexedProgram(filenames, target, prolog)
	return program, program.DiagnosticReport(sources), invalid
}

// BuildIndexedProgramWithParsedModulesReport builds a snapshot, materializes
// parsed imports and declarations, and returns one source-aware diagnostic report.
func BuildIndexedProgramWithParsedModulesReport(filenames []string, target CompilationTarget, prolog PrologConfig, parsed map[ModuleID]*ast.Module, sources map[FileID]*source.Source) (IndexedProgram, DiagnosticReport, []string) {
	program, invalid := BuildIndexedProgram(filenames, target, prolog)
	report := program.CompileParsedModulesReport(parsed, sources)
	return program, report, invalid
}

// CompileParsedModulesReport runs semantic collection once on a freshly indexed
// program. Callers can use the program's actual module and file IDs for inputs.
func (program *IndexedProgram) CompileParsedModulesReport(parsed map[ModuleID]*ast.Module, sources map[FileID]*source.Source) DiagnosticReport {
	program.compileParsedModules(parsed)
	return program.DiagnosticReport(sources)
}

// CompileParsedModulesWithProlog collects declarations for a fresh driver
// snapshot. Low-level callers may instead supply their own lexical aliases.
func (program *IndexedProgram) CompileParsedModulesWithProlog(parsed map[ModuleID]*ast.Module, exclusions []string) error {
	return program.collectParsedModules(parsed, &prologPlan{exclusions: exclusions})
}

type prologPlan struct{ exclusions []string }

func (program *IndexedProgram) compileParsedModules(parsed map[ModuleID]*ast.Module) {
	_ = program.collectParsedModules(parsed, nil)
}

func (program *IndexedProgram) collectParsedModules(parsed map[ModuleID]*ast.Module, plan *prologPlan) error {
	program.collectParsedImports(parsed)
	selections := make(map[ModuleID][]parsedSelectiveImport)
	declaredNames := make(map[ModuleID]map[string]int)
	for _, module := range program.Modules {
		syntax := parsed[module.ID]
		lists, diagnostics := collectSelectiveImports(syntax, ScopeID(module.ID), program.SourceFiles)
		program.Diagnostics = append(program.Diagnostics, diagnostics...)
		if len(lists) != 0 {
			selections[module.ID] = lists
		}
		if syntax != nil {
			declaredNames[module.ID] = parsedModuleDeclaredNames(syntax)
		}
	}
	constants := indexConstants(parsed, declaredNames)
	blockedFunctions, batches, err := program.installModuleBatches(parsed, plan, constants)
	if err != nil {
		return err
	}
	// Check whole lists against the installed exports before considering
	// their RHS uses. A rejected list must not affect type-batch resolution.
	for _, module := range program.Modules {
		program.installSelectiveImports(module.ID, selections[module.ID], declaredNames[module.ID], batches[module.ID], false)
	}
	program.resolveCallableTypes(parsed)
	var bodies []parsedValueBodyReference
	var tupleBodies []parsedPositionalTupleBody
	rolledBackPredicates := make(map[TypeID]bool)
	tupleExports := make(map[ModuleID]map[ast.Node]*parsedIntegerTupleExport)
	for _, module := range program.Modules {
		if syntax := parsed[module.ID]; syntax != nil {
			classified := make(map[ast.Node]*parsedIntegerTupleExport)
			for _, item := range syntax.TopLevelItems {
				if tuple := classifyParsedIntegerTupleExport(item, ScopeID(module.ID), declaredNames[module.ID], program.SourceFiles); tuple != nil {
					classified[item] = tuple
				}
			}
			tupleExports[module.ID] = classified
		}
	}
	signatures := beginSignaturePhase(program)
	signatures.constants = constants

	compileFunctions := func(module Module) {
		if syntax := parsed[module.ID]; syntax != nil {
			preflight := numericTuplePreflightWithExports(syntax, program.SourceFiles, tupleExports[module.ID])
			if blockedFunctions[module.ID] {
				var numeric []Diagnostic
				for _, diagnostics := range preflight {
					numeric = append(numeric, diagnostics...)
				}
				orderNumericTupleDiagnostics(numeric)
				program.Diagnostics = append(program.Diagnostics, numeric...)
			} else {
				compileParsedModuleFunctionDeclarations(program, syntax, module.ID, ScopeID(module.ID), program.SourceFiles, signatures.nextDecl, &bodies, &tupleBodies, preflight, rolledBackPredicates, signatures)
			}
		}
	}
	// Guarded generic bodies check concrete operators inside the signature
	// transaction. Publish complete provider overload sets before consumers.
	providers := make(map[ModuleID]bool)
	if plan != nil && program.Prolog.Enabled {
		for _, id := range program.Prolog.Modules {
			providers[id] = true
		}
	}
	// Without a prolog retain the original declaration and alias order.
	consumers := make(map[ModuleID]Module)
	for _, module := range program.Modules {
		if len(providers) == 0 || providers[module.ID] {
			compileFunctions(module)
		} else {
			consumers[module.ID] = module
		}
	}
	if len(providers) != 0 {
		if err := program.installPrologExports(plan.exclusions, DeclFunction); err != nil {
			return err
		}
	}
	beforeValues := *program
	for i := range program.Scopes {
		scope := &program.Scopes[i]
		if scope.Initial {
			program.collectParsedModuleValues(parsed[scope.Module], scope, declaredNames[scope.Module], tupleExports[scope.Module])
		}
	}
	// A consumer's signature transaction must see the same nearer bindings
	// as ordinary body lookup. Values are independent of function signatures;
	// visit explicit providers first so whole overload lists are available too.
	installSelections := func(id ModuleID) {
		program.installSelectiveImports(id, selections[id], declaredNames[id], CollectedTypeDeclarations{}, true)
	}
	if len(consumers) != 0 {
		signatures.extend(beforeValues, *program)
		var visit func(ModuleID)
		visit = func(id ModuleID) {
			module, pending := consumers[id]
			if !pending {
				return
			}
			delete(consumers, id)
			for _, list := range selections[id] {
				if !list.identifiers {
					continue
				}
				if target, ok := program.Modules.ResolveImport(id, list.path, program.ModuleResolution); ok {
					visit(target)
				}
			}
			installSelections(id)
			compileFunctions(module)
		}
		for _, module := range program.Modules {
			visit(module.ID)
		}
	}
	for _, module := range program.Modules {
		if len(providers) == 0 || providers[module.ID] {
			installSelections(module.ID)
		}
	}
	// Resolve bodies only after module declarations and explicit selections
	// are in place. Prolog names live in the outer lexical scope.
	if plan != nil {
		if err := program.installPrologExports(plan.exclusions, DeclValue); err != nil {
			return err
		}
	}
	program.prepareRequirementConstructors()
	program.lowerParsedValueBodyReferences(bodies)
	program.lowerParsedPositionalTupleBodies(tupleBodies)
	program.reconcileParsedPositionalTupleBodies(parsed)
	program.installAppliedConstructors(program.Types)
	program.installAnonymousResultConstructorsAndAttachBodies()
	program.assignGeneratedConstructorOverloadSelectors()
	program.lowerTupleReturnsToConstructorCalls()
	// Include source names even when their values or imports could not be
	// installed. An absent IR row alone does not prove an undefined read.
	for id, lists := range selections {
		for _, list := range lists {
			for _, m := range list.members {
				declaredNames[id][m.LocalName]++
			}
		}
	}
	pending, computedReads := program.collectParsedOverloadBracketCallSites(parsed, declaredNames)
	selected, pendingRange := program.appendRecordedCallOverloadDiagnostics(computedReads)
	program.publishCheckedBodies(pending, selected)
	program.recordArrayForwards(parsed, selected)
	program.index = nil
	for _, call := range pendingRange {
		if !program.entryReportsRange(parsed[program.PrimaryModule], call) {
			program.Diagnostics = append(program.Diagnostics, unresolvedTemplateCall(call))
		}
	}
	program.checkTruthPredicates(rolledBackPredicates)
	program.checkTupleBounds()
	return nil
}

// Collect in inventory order to allocate stable identities, then install each
// module's batch only after the parsed exports it actually references.
func (program *IndexedProgram) compileParsedModuleTypes(parsed map[ModuleID]*ast.Module, plan *prologPlan) (map[ModuleID]bool, map[ModuleID]CollectedTypeDeclarations, error) {
	return program.installModuleBatches(parsed, plan, indexConstants(parsed, nil))
}

func (program *IndexedProgram) installModuleBatches(parsed map[ModuleID]*ast.Module, plan *prologPlan, constants constantIndex) (map[ModuleID]bool, map[ModuleID]CollectedTypeDeclarations, error) {
	batches := make(map[ModuleID]CollectedTypeDeclarations)
	blockedFunctions := make(map[ModuleID]bool)
	next := nextDeclarationID(program.Declarations)
	for _, module := range program.Modules {
		if syntax := parsed[module.ID]; syntax != nil {
			batch := collectParsedModuleTypes(syntax, module.ID, ScopeID(module.ID), program.SourceFiles, next)
			batch.constants = constants
			batches[module.ID] = batch
			for _, decl := range batch.Declarations {
				next = max(next, decl.ID+1)
			}
		}
	}
	if program.installIndependentNominals(batches) {
		return nil, batches, nil
	}
	installed := make(map[ModuleID]bool)
	var recoverBounds []func()
	visiting := make(map[ModuleID]bool)
	var install func(ModuleID) bool
	install = func(module ModuleID) bool {
		if success, done := installed[module]; done {
			return success
		}
		batch := batches[module]
		batch.constructorFloor = next
		dependencyErrors := make(map[TypeReferenceID]Diagnostic)
		visiting[module] = true
		if len(batch.Diagnostics) == 0 {
			// Tuple bounds resolve signatures during type installation, before
			// the normal import-alias pass. Their contract members are not
			// ordinary type RHS references. Stage their providers too.
			if names := earlyTypeImports(batch, program.SourceFiles); len(names) != 0 {
				stage := func(id ModuleID) {
					if _, present := batches[id]; present && !visiting[id] {
						install(id)
					}
				}
				owner, _ := program.Modules.Find(module)
				for _, binding := range owner.Imports {
					if names[binding.LocalName] {
						stage(binding.Target)
					}
				}
				lists, _ := collectSelectiveImports(batch.syntax, ScopeID(module), program.SourceFiles)
				for _, list := range lists {
					if !list.identifiers && slices.ContainsFunc(list.members, func(m ImportAlias) bool { return names[m.LocalName] }) {
						if id, ok := program.Modules.ResolveImport(module, list.path, program.ModuleResolution); ok {
							stage(id)
						}
					}
				}
			}
			for _, ref := range batch.References {
				imported, ok := batch.importRHS[ref.ID]
				if !ok {
					continue
				}
				provider, _ := imported.resolve(*program, module, ref)
				if !slices.ContainsFunc(batches[provider].Declarations, func(decl Declaration) bool {
					return decl.Exported && decl.Name == ref.Name
				}) {
					continue
				}
				if visiting[provider] {
					dependencyErrors[ref.ID] = Diagnostic{Severity: SeverityError, Code: "MODULE_TYPE_ALIAS_DEPENDENCY_CYCLE",
						Message: fmt.Sprintf("module type batch has a cyclic dependency through %s", imported.memberName(ref.Name)), Origin: ref.Origin, ImportPath: imported.path}
				} else if !install(provider) {
					dependencyErrors[ref.ID] = Diagnostic{Severity: SeverityError, Code: "MODULE_TYPE_ALIAS_DEPENDENCY_FAILED",
						Message: fmt.Sprintf("provider type batch for %s was not installed", imported.memberName(ref.Name)), Origin: ref.Origin, ImportPath: imported.path}
				}
			}
		}
		delete(visiting, module)
		start := len(program.Diagnostics)
		if len(batch.templates) != 0 {
			batch.boundRejected = new(bool)
		}
		installed[module] = program.installParsedModuleTypes(module, batch, dependencyErrors)
		if !installed[module] && slices.ContainsFunc(program.Diagnostics[start:], func(d Diagnostic) bool { return d.Code == "CONSTANT_DEFAULT_UNRESOLVED" }) {
			blockedFunctions[module] = true
		}
		if batch.boundRejected != nil && *batch.boundRejected {
			// Replay only failed bounds in a private transaction. This restores
			// same-batch local types without making unrelated contract imports
			// installation dependencies or publishing any rejected declarations.
			end := len(program.Diagnostics)
			batch.boundRejected = nil
			recoverBounds = append(recoverBounds, func() {
				trial := *program
				trial.Diagnostics = nil
				if !trial.installParsedModuleTypes(module, batch, dependencyErrors) && len(trial.Diagnostics) != 0 {
					program.Diagnostics = slices.Replace(program.Diagnostics, start, end, trial.Diagnostics...)
				}
			})
		}
		return installed[module]
	}
	// Declaration IDs are already reserved in inventory order. Install the
	// core batches first, then expose their types before any consumer batch.
	if plan != nil && program.Prolog.Enabled {
		for _, provider := range program.Prolog.Modules {
			if _, ok := batches[provider]; ok {
				install(provider)
			}
		}
		if err := program.installPrologExports(plan.exclusions, DeclType); err != nil {
			return nil, nil, err
		}
	}
	for _, module := range program.Modules {
		if _, ok := batches[module.ID]; ok {
			install(module.ID)
		}
	}
	// Replace from the end so earlier diagnostic offsets remain stable.
	for i := len(recoverBounds) - 1; i >= 0; i-- {
		recoverBounds[i]()
	}

	for module, batch := range batches {
		if batch.importRHS != nil && !installed[module] {
			blockedFunctions[module] = true
		}
	}
	return blockedFunctions, batches, nil
}

// A qualified slot uses its module binding; a bare type may use a selective
// alias. Walk expanded members only for contracts actually bound by tuples.
// Field constants and tuple bounds both need providers before the
// ordinary alias pass. Only stage providers named by the batch.
func earlyTypeImports(batch CollectedTypeDeclarations, files SourceFileTable) map[string]bool {
	names := tupleBoundImportNames(batch, files)
	for _, field := range batch.PendingDefaults {
		if ref, ok := enumName(field.Expression); ok && ref.Qualifier != "" {
			if names == nil {
				names = make(map[string]bool)
			}
			names[ref.Qualifier] = true
		}
	}
	return names
}

func tupleBoundImportNames(batch CollectedTypeDeclarations, files SourceFileTable) map[string]bool {
	if len(batch.templates) == 0 || batch.syntax == nil {
		return nil
	}
	contracts, _, diagnostics := resolveModuleContracts(batch.syntax, files)
	if len(diagnostics) != 0 {
		return nil // installTupleTemplates reports these before checking members.
	}
	names := make(map[string]bool)
	add := func(node ast.Node) {
		switch t := node.(type) {
		case *ast.FallibleType:
			node = t.InnerType
		case *ast.UnionWithError:
			if len(t.Members) == 1 {
				node = t.Members[0]
			}
		}
		ref, ok := node.(*ast.TypeReference)
		if !ok || ref == nil || ref.TypeIdentifier == nil {
			return
		}
		if len(ref.Identifiers) == 0 {
			names[ref.TypeIdentifier.Name] = true
		} else if len(ref.Identifiers) == 1 && ref.Identifiers[0] != nil {
			names[ref.Identifiers[0].Name] = true
		}
	}
	seen := make(map[*ast.ContractFunction]bool)
	for _, pending := range batch.templates {
		for _, param := range pending.declaration.LHS.TypeParameters.Parameters {
			if param == nil || param.Contract == nil || len(contracts[param.Contract.Name]) != 1 {
				continue
			}
			for _, entry := range contracts[param.Contract.Name][0].members {
				m, _ := entry.node.(*ast.ContractFunction)
				if m == nil || seen[m] || m.Type == nil || m.Type.ReturnType == nil || m.LHS == nil {
					continue
				}
				seen[m] = true
				add(m.Type.ReturnType.Type)
				for _, arg := range m.Type.Parameters {
					_, node := parsedFunctionParameter(arg)
					add(node)
				}
				if selectors := m.LHS.ParameterTypes; selectors != nil {
					for _, selector := range selectors.Parameters {
						node, _, _ := overloadSelectorElement(selector, files)
						add(node)
					}
				}
			}
		}
	}
	return names
}

func (program *IndexedProgram) collectParsedImports(parsed map[ModuleID]*ast.Module) {
	for i := range program.Modules {
		module := &program.Modules[i]
		bindings, diagnostics := CollectModuleImports(parsed[module.ID], module.ID, program.Modules, program.ModuleResolution, program.SourceFiles)
		module.Imports = bindings
		program.Diagnostics = append(program.Diagnostics, diagnostics...)
	}
}

func nextDeclarationID(declarations DeclarationTable) DeclID {
	var next DeclID = 1
	for _, declaration := range declarations {
		if declaration.ID >= next {
			next = declaration.ID + 1
		}
	}
	return next
}

// BuildIndexedProgramWithParsedModules indexes modules and collects imports only;
// declaration lowering and syntax preflight belong to the report builder.
func BuildIndexedProgramWithParsedModules(filenames []string, target CompilationTarget, prolog PrologConfig, parsed map[ModuleID]*ast.Module) (IndexedProgram, []string) {
	program, invalid := BuildIndexedProgram(filenames, target, prolog)
	program.collectParsedImports(parsed)
	return program, invalid
}

func BuildIndexedProgramWithTypeReferencesReport(filenames []string, target CompilationTarget, prolog PrologConfig, references []TypeReference, sources map[FileID]*source.Source) (IndexedProgram, DiagnosticReport, []string) {
	program, invalid := BuildIndexedProgramWithTypeReferences(filenames, target, prolog, references)
	return program, program.DiagnosticReport(sources), invalid
}

// BuildInitialScopes creates a synthetic prolog scope and an initial module
// scope for each module. The module scope remains the stable module-derived ID.
func BuildInitialScopes(modules ModuleTable) ScopeTable {
	scopes := make(ScopeTable, 0, len(modules)*2)
	for _, module := range modules {
		prologID := ScopeID(0x80000000) | ScopeID(module.ID)
		scopes = append(scopes,
			Scope{ID: prologID, Module: module.ID, Kind: ScopeProlog, Origin: module.Origin},
			Scope{ID: ScopeID(module.ID), Parent: prologID, Module: module.ID, Kind: ScopeModule, Initial: true, Origin: module.Origin},
		)
	}
	return scopes
}

// BuildIndexedProgramWithTypeReferences builds a snapshot and records the
// parsed type references before returning it to later semantic passes.
func BuildIndexedProgramWithTypeReferences(filenames []string, target CompilationTarget, prolog PrologConfig, references []TypeReference) (IndexedProgram, []string) {
	program, invalid := BuildIndexedProgram(filenames, target, prolog)
	program.ResolveAndRecordTypeReferences(references)
	return program, invalid
}

// BuildIndexedProgram constructs the initial semantic snapshot from one target
// configuration, keeping source selection and import resolution consistent.
func BuildIndexedProgram(filenames []string, target CompilationTarget, prolog PrologConfig) (IndexedProgram, []string) {
	if target.PrimaryPath == "" {
		return IndexedProgram{}, []string{"primary module path is required"}
	}
	files, modules, invalid := BuildModuleIndexForTarget(filenames, target)
	program := IndexedProgram{
		Modules:          modules,
		SourceFiles:      files,
		Scopes:           BuildInitialScopes(modules),
		ModuleResolution: target.ModuleRoots,
		Prolog:           prolog,
	}
	primaryFound := false
	for _, module := range modules {
		if module.ResolutionPath() == target.PrimaryPath {
			program.PrimaryModule = module.ID
			primaryFound = true
			break
		}
	}
	if !primaryFound {
		invalid = append(invalid, target.PrimaryPath)
	}
	if prolog.Enabled && len(target.PrologPaths) > 0 {
		program.Prolog.Modules = nil
		program.Prolog.Architecture = target.Architecture
		roots := append([]string(nil), target.ModuleRoots.SearchPaths...)
		if target.ModuleRoots.ProgramRoot != "" {
			roots = append([]string{target.ModuleRoots.ProgramRoot}, roots...)
		}
		for _, path := range target.PrologPaths {
			found := false
			for _, module := range modules {
				if module.ResolutionPath() == path {
					program.Prolog.Modules = append(program.Prolog.Modules, module.ID)
					found = true
					break
				}
			}
			if !found {
				invalid = append(invalid, path)
				if len(files) > 0 {
					program.Diagnostics = append(program.Diagnostics, NewUnresolvedPrologDiagnostic(Origin{Primary: Span{File: files[0].ID}}, path, roots))
				}
			}
		}
	}
	return program, invalid
}
