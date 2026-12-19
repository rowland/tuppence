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
	blockedFunctions, batches, err := program.compileParsedModuleTypes(parsed, plan)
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
	signatures := beginSignaturePhase(program)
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
			preflight := numericTuplePreflightWithExports(syntax, program.SourceFiles, classified)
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
	for i := range program.Scopes {
		scope := &program.Scopes[i]
		if scope.Initial {
			program.collectParsedModuleValues(parsed[scope.Module], scope, declaredNames[scope.Module], tupleExports[scope.Module])
		}
	}
	// Lowercase selections can refer to either values or functions. Publish
	// whole lists only after every provider's declarations are available.
	for _, module := range program.Modules {
		program.installSelectiveImports(module.ID, selections[module.ID], declaredNames[module.ID], CollectedTypeDeclarations{}, true)
	}
	// Resolve bodies only after module declarations and explicit selections
	// are in place. Prolog names live in the outer lexical scope.
	if plan != nil {
		if err := program.installPrologExports(plan.exclusions, false); err != nil {
			return err
		}
	}
	program.lowerParsedValueBodyReferences(bodies)
	program.lowerParsedPositionalTupleBodies(tupleBodies)
	program.reconcileParsedPositionalTupleBodies(parsed)
	program.installAppliedConstructors()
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
// Only a failed module-import batch prevents lowering the module's functions.
func (program *IndexedProgram) compileParsedModuleTypes(parsed map[ModuleID]*ast.Module, plan *prologPlan) (map[ModuleID]bool, map[ModuleID]CollectedTypeDeclarations, error) {
	batches := make(map[ModuleID]CollectedTypeDeclarations)
	next := nextDeclarationID(program.Declarations)
	for _, module := range program.Modules {
		if syntax := parsed[module.ID]; syntax != nil {
			batch := collectParsedModuleTypes(syntax, module.ID, ScopeID(module.ID), program.SourceFiles, next)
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
		installed[module] = program.installParsedModuleTypes(module, batch, dependencyErrors)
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
		if err := program.installPrologExports(plan.exclusions, true); err != nil {
			return nil, nil, err
		}
	}
	for _, module := range program.Modules {
		if _, ok := batches[module.ID]; ok {
			install(module.ID)
		}
	}
	blockedFunctions := make(map[ModuleID]bool)
	for module, batch := range batches {
		if batch.importRHS != nil && !installed[module] {
			blockedFunctions[module] = true
		}
	}
	return blockedFunctions, batches, nil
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
