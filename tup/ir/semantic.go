package ir

import (
	"maps"
	"slices"
)

// IndexedProgram is the first semantic snapshot: source identities have been
// collected into validated lexical tables, with limited direct reference lowering.
type IndexedProgram struct {
	operationStack   []FunctionID      // query-local cycle guard for required calls
	loopStack        []FunctionID      // query-local cycle guard for loop validation
	builderRows      *builderPositions // private signature and value readers only
	delta            *constructorDelta // speculative suffix, never published
	index            *queryIndex       // private phase copies only; never published
	Modules          ModuleTable
	SourceFiles      SourceFileTable
	PrimaryModule    ModuleID
	Types            TypeTable
	TypeReferences   []ResolvedTypeReference
	Constructors     TypeConstructorTable
	Scopes           ScopeTable
	Declarations     DeclarationTable
	Bindings         BindingTable
	Functions        FunctionTable
	Aliases          TypeAliasTable
	Expressions      ExpressionTable
	Defaults         DefaultTable
	Calls            CallTable
	Intrinsics       []IntrinsicCall
	ImportAliases    ImportAliasTable
	LiteralDefaults  LiteralDefaults
	Prolog           PrologConfig
	ModuleResolution ModuleResolutionConfig
	Diagnostics      []Diagnostic
}

// Valid reports whether every indexed table, cross-reference, and diagnostic is valid.
func (p IndexedProgram) Valid() bool {
	if !p.Modules.Valid() || !p.SourceFiles.Valid() || !p.Prolog.Valid() || !p.ModuleResolution.Valid() || !p.Types.Valid() || !p.Constructors.Valid() || !p.Scopes.Valid() || !p.Declarations.Valid() || !p.Bindings.Valid() || !p.Functions.Valid() || !p.Aliases.Valid() || !p.Expressions.Valid() || !p.Defaults.Valid() || !p.Calls.Valid() || !p.ImportAliases.Valid() {
		return false
	}
	p = p.Query().program
	owners := make(map[FunctionID]bool)
	for _, call := range p.Intrinsics {
		if owners[call.Owner] || !p.validIntrinsic(call) {
			return false
		}
		owners[call.Owner] = true
	}
	fileOwners := make(map[FileID]ModuleID, len(p.SourceFiles))
	for _, module := range p.Modules {
		for _, file := range module.Files {
			if owner, exists := fileOwners[file]; exists && owner != module.ID {
				return false
			}
			fileOwners[file] = module.ID
		}
	}
	owns := func(module ModuleID, origin Origin) bool {
		owner, found := fileOwners[origin.Primary.File]
		return found && owner == module
	}
	if p.PrimaryModule.Valid() {
		if _, ok := p.findModule(p.PrimaryModule); !ok {
			return false
		}
	}
	if len(p.SourceFiles) > 0 {
		files := positions(p.SourceFiles, func(f SourceFile) FileID { return f.ID })
		for _, module := range p.Modules {
			for _, fileID := range module.Files {
				file, ok := row(p.SourceFiles, files, fileID)
				if !ok || file.Module.ModuleName != module.Name {
					return false
				}
			}
		}
	}
	if p.Prolog.Enabled {
		for _, moduleID := range p.Prolog.Modules {
			if _, ok := p.findModule(moduleID); !ok {
				return false
			}
		}
	}
	type moduleName struct {
		module ModuleID
		name   string
	}
	entries := make(map[moduleName]bool)
	for _, scope := range p.Scopes {
		if _, ok := p.findModule(scope.Module); !ok {
			return false
		}
		if scope.Origin.Primary.File.Valid() && !owns(scope.Module, scope.Origin) {
			return false
		}
		if scope.Initial {
			if scope.Kind == ScopeModule {
				for _, entry := range scope.Entries {
					entries[moduleName{scope.Module, entry.Name}] = true
				}
			}
			parent, ok := p.findScope(scope.Parent)
			if !ok || parent.Kind != ScopeProlog || parent.Module != scope.Module {
				return false
			}
		}
		if scope.Parent.Valid() {
			parent, ok := p.findScope(scope.Parent)
			if !ok || parent.Module != scope.Module {
				return false
			}
		}
		if scope.Function.Valid() {
			if _, ok := p.bodyScopeFunction(scope); !ok {
				return false
			}
		}
	}
	for _, module := range p.Modules {
		for _, importBinding := range module.Imports {
			if importBinding.Target == module.ID {
				return false
			}
			if !owns(module.ID, importBinding.Origin) {
				return false
			}
			if _, ok := p.findModule(importBinding.Target); !ok {
				return false
			}
			if importBinding.Path != "" {
				resolved, ok := p.resolveAliasImport(module.ID, importBinding.Path)
				if !ok || resolved != importBinding.Target {
					return false
				}
			}
			if entries[moduleName{module.ID, importBinding.LocalName}] {
				return false
			}
		}
	}
	if !p.scopeParentsAcyclic() {
		return false
	}
	for _, reference := range p.TypeReferences {
		if !reference.Valid() {
			return false
		}
		ref := reference.Reference
		scope, scopeOK := p.findScope(ref.Scope)
		typ, typeOK := p.findType(reference.Type)
		if !scopeOK || !typeOK || !owns(scope.Module, ref.Origin) {
			return false
		}
		if reference.moduleAliasRHS() {
			var owned bool
			switch scope.Kind {
			case ScopeFunction:
				owned = p.ownsLocalAliasRHS(reference)
			case ScopeModule:
				if decl, ok := p.findDeclaration(DeclID(ref.ID)); ok {
					if alias, ok := p.Aliases.Find(decl.ID); ok {
						_, owned = p.moduleImportAliasRHS(alias, decl)
					}
				}
			}
			if !owned || !p.validModuleAliasTarget(reference, typ) {
				return false
			}
		} else if typ.Kind == TypeGenericParameter {
			owner, ok := p.findDeclaration(reference.GenericDeclaration)
			if !ok || typ.Declaration != owner.ID || owner.Scope != scope.ID || typ.Name != ref.Name ||
				!owner.Origin.Primary.contains(ref.Origin.Primary) {
				return false
			}
		} else if reference.GenericDeclaration.Valid() {
			return false
		} else {
			// The alias loop validates a local RHS with localAliasDependency,
			// which uses the same lexical binding rules as alias lowering.
			localAliasRHS := scope.Kind == ScopeFunction && p.ownsLocalAliasRHS(reference)
			moduleAliasRHS := false
			if scope.Kind == ScopeModule {
				if alias, ok := p.Aliases.Find(DeclID(ref.ID)); ok && alias.Origin.Primary == ref.Origin.Primary {
					decl, found := p.findDeclaration(alias.Declaration)
					moduleAliasRHS = found && p.validModuleLiteralAlias(alias, decl, scope, typ)
				}
			}
			if !localAliasRHS && !moduleAliasRHS && !p.validReferencedTypeName(scope, ref.Name, typ) {
				return false
			}
		}
	}
	for _, defaultValue := range p.Defaults {
		expression, expressionOK := p.Expressions.Find(defaultValue.Expression)
		scope, scopeOK := p.findScope(defaultValue.Scope)
		if !expressionOK || !scopeOK || !defaultValue.matchesSource(expression) || expression.Scope != defaultValue.Scope || expression.InsertedDefault != defaultValue.InsertedDefault ||
			!owns(scope.Module, defaultValue.Origin) ||
			!owns(scope.Module, expression.Origin) ||
			!defaultValue.Origin.Primary.contains(expression.Origin.Primary) {
			return false
		}
	}
	// Only inline results can own open signatures. The per-function walk
	// below independently checks every use, including shared result IDs.
	callableOwners := make(map[TypeID]DeclID)
	for _, function := range p.Functions {
		if function.Generic {
			callableOwners[function.Result] = function.Declaration
		}
		if !p.validDeclaredDefaults(function) {
			return false
		}
		for _, parameter := range function.Parameters {
			if parameter.Default.Valid() {
				value, ok := p.Defaults.Find(parameter.Default)
				expression, found := p.Expressions.Find(value.Expression)
				if !ok || !found || (expression.Literal.Valid() || expression.Enum.Member != "") && expression.ResolvedType != parameter.Type {
					return false
				}
			}
		}
	}
	genericNames := make(map[DeclID]map[string]bool)
	projectionTerms := make(map[TypeID]Type)
	for _, typ := range p.Types {
		if typ.Kind == TypeProjectionTerm {
			projectionTerms[typ.ID] = typ
			continue
		}
		if typ.Kind == TypeGenericParameter {
			owner, ok := p.findDeclaration(typ.Declaration)
			if !ok || owner.Kind != DeclFunction && owner.Kind != DeclType {
				return false
			}
			scope, ok := p.findScope(owner.Scope)
			if !ok || !owns(scope.Module, typ.Origin) {
				return false
			}
			if genericNames[owner.ID] == nil {
				genericNames[owner.ID] = make(map[string]bool)
			}
			if genericNames[owner.ID][typ.Name] {
				return false
			}
			genericNames[owner.ID][typ.Name] = true
			continue
		}
		if typ.Application != nil && !p.validTupleApplication(typ) {
			return false
		}
		if sig := typ.Callable; sig != nil {
			var owner DeclID
			if typ.Kind == TypeCallable {
				owner = callableOwners[typ.ID]
			}
			if (typ.Kind != TypeNominal && typ.Kind != TypeCallable) || typ.Representation != 0 || !sig.Effect.Valid() || !p.validTypeForGenericOwner(sig.Result, owner, map[TypeID]bool{}, false) {
				return false
			}
			for _, arg := range sig.Parameters {
				if !arg.Valid() || arg.Default.Valid() || !p.validTypeForGenericOwner(arg.Type, owner, map[TypeID]bool{}, false) {
					return false
				}
			}
		}
		if typ.Kind == TypeArray {
			if element, ok := p.findType(typ.Element); !ok || element.Kind == TypeProjectionTerm {
				return false
			}
			continue
		}
		if typ.Kind == TypeTuple || typ.Kind == TypeUnion {
			if typ.IsError {
				owner, declared := p.typeDeclaration(typ)
				alias, named := p.findTypeAlias(owner.ID)
				if !declared || !named || !alias.validStructuredOrigin(owner, typ) {
					return false
				}
			}
			if typ.Kind == TypeTuple && typ.ElementDefaults != nil {
				for i, defaultID := range typ.ElementDefaults {
					if defaultID.Valid() {
						value, ok := p.Defaults.Find(defaultID)
						expression, found := p.Expressions.Find(value.Expression)
						// Tuple literal defaults are currently lowered as implicit constructions.
						// Their owner context must enforce provenance even if both flags were cleared.
						if !ok || !found || expression.Enum.Member != "" && expression.ResolvedType != typ.Elements[i] || expression.Literal.Valid() &&
							(expression.ResolvedType != typ.Elements[i] || !value.InsertedDefault || !expression.InsertedDefault) {
							return false
						}
					}
				}
			}
			hasOpenError := false
			for _, element := range typ.Elements {
				member, ok := p.findType(element)
				// Anonymous union members must already have been flattened.
				if p.unflattenedUnionMember(typ, member) {
					return false
				}
				if member.Kind == TypeOpenError {
					if typ.Kind != TypeUnion || hasOpenError {
						return false
					}
					hasOpenError = true
				}
				if !ok || member.Kind == TypeProjectionTerm {
					return false
				}
			}
			continue
		}
		if typ.Kind == TypeAny || typ.Kind == TypeCallable || typ.Kind == TypeImplicitNil || typ.Kind == TypeOpenError {
			continue // Structural types without a declaration.
		}
		declaration, ok := p.findDeclaration(typ.Declaration)
		if !ok || declaration.Kind != DeclType {
			return false
		}
		scope, ok := p.findScope(declaration.Scope)
		if typ.Members != nil {
			if typ.Name != declaration.Name || typ.Origin.Primary != declaration.Origin.Primary {
				return false
			}
			last := typ.Origin.Primary.Start
			for _, member := range typ.Members {
				span := member.Origin.Primary
				if !typ.Origin.Primary.contains(span) || span.Start <= last || span.End-span.Start != uint32(len(member.Name)) {
					return false
				}
				last = span.End
				if !owns(typ.HomeModule, member.Origin) {
					return false
				}
			}
		}
		if !ok || scope.Module != typ.HomeModule || !owns(typ.HomeModule, typ.Origin) {
			return false
		}
	}
	for _, constructor := range p.Constructors {
		typ, ok := p.findType(constructor.Type)
		if !ok || typ.Kind != TypeNominal || !owns(typ.HomeModule, constructor.Origin) {
			return false
		}
	}
	generatedAssociations := make(map[DeclID]int)
	for _, typ := range p.Types {
		if typ.DefaultConstructor.Valid() {
			generatedAssociations[typ.DefaultConstructor]++
		}
	}
	for _, function := range p.Functions {
		if function.GeneratedConstructor && generatedAssociations[function.Declaration] != 1 {
			return false
		}
	}
	for _, typ := range p.Types {
		if !typ.DefaultConstructor.Valid() {
			continue
		}
		if !p.validGeneratedConstructor(typ) {
			return false
		}
	}
	seenDefaults := make(map[TypeID]bool)
	for _, defaultType := range []TypeID{p.LiteralDefaults.Int, p.LiteralDefaults.Float} {
		if defaultType.Valid() && !p.validTypeForGenericOwner(defaultType, 0, seenDefaults, false) {
			return false
		}
	}
	for _, defaultConstructor := range []struct {
		typeID     TypeID
		functionID FunctionID
	}{
		{p.LiteralDefaults.Int, p.LiteralDefaults.IntConstructor},
		{p.LiteralDefaults.Float, p.LiteralDefaults.FloatConstructor},
	} {
		if defaultConstructor.functionID.Valid() {
			if !defaultConstructor.typeID.Valid() {
				return false
			}
			if _, ok := p.ordinaryLiteralConstructor(defaultConstructor.functionID, defaultConstructor.typeID); !ok {
				return false
			}
		}
	}
	for _, alias := range p.ImportAliases {
		if !p.validImportAliasBinding(alias) {
			return false
		}
	}
	aliasDependencies := make(map[DeclID]DeclID)
	for _, alias := range p.Aliases {
		declaration, ok := p.findDeclaration(alias.Declaration)
		if !ok || declaration.Kind != DeclType {
			return false
		}
		declarationScope, ok := p.findScope(declaration.Scope)
		if !ok || !owns(declarationScope.Module, declaration.Origin) || !owns(declarationScope.Module, alias.Origin) {
			return false
		}
		for _, typ := range p.Types {
			if typ.Declaration == alias.Declaration {
				return false
			}
		}
		target, ok := p.findType(alias.Target)
		if !ok || target.Kind == TypeProjectionTerm {
			return false
		}
		if alias.importRHS().Valid() {
			rhs, ok := p.moduleImportAliasRHS(alias, declaration)
			if !ok {
				return false
			}
			// The reference check proved a unique exported candidate. If it
			// is itself an alias, it cannot rely on this alias for its type.
			provider := rhs.ImportModule
			if !provider.Valid() {
				provider = p.qualifiedImportTarget(declaration.Scope, rhs.Qualifier)
			}
			for _, member := range p.findExportedModuleTypeDeclarations(provider, rhs.Reference.Name) {
				if _, ok := p.Aliases.Find(member); ok {
					aliasDependencies[declaration.ID] = member
				}
			}
			continue
		}
		if declarationScope.Kind == ScopeFunction {
			dependency, ok := p.localAliasDependency(alias, declaration, declarationScope, target)
			if !ok {
				return false
			}
			aliasDependencies[declaration.ID] = dependency
			continue
		}

		// Structured declarations name their root with a declaration-derived
		// TypeID, rather than storing a nominal owner on the shape itself.
		if target.ID == TypeID(declaration.ID) && (target.Kind == TypeTuple || target.Kind == TypeArray || target.Kind == TypeUnion) {
			if !alias.validStructuredOrigin(declaration, target) {
				return false
			}
			continue
		}
		targetDeclaration, ok := p.findDeclaration(target.Declaration)
		if (!ok || (declarationScope.Module != target.HomeModule && (!targetDeclaration.Exported || !p.moduleImports(declarationScope.Module, target.HomeModule)))) && !p.validModuleLiteralAlias(alias, declaration, declarationScope, target) {
			return false
		}
	}
	if !typeAliasDependenciesAcyclic(aliasDependencies) {
		return false
	}
	type overloadGroup struct {
		scopedFunctionName
		owner DeclID
	}
	groups := make(map[overloadGroup][]int)
	bodyReferences := make(map[ExprID]bool)
	for i, function := range p.Functions {
		declaration, ok := p.findDeclaration(function.Declaration)
		if !ok || declaration.Kind != DeclFunction {
			return false
		}
		declarationScope, ok := p.findScope(declaration.Scope)
		if !ok || !owns(declarationScope.Module, function.Origin) {
			return false
		}
		defaultScope := declarationScope.ID
		if function.GeneratedConstructor {
			typ, typeOK := p.findType(function.Result)
			owner, ownerOK := p.typeDeclaration(typ)
			if !typeOK || !ownerOK {
				return false
			}
			defaultScope = owner.Scope
		}
		for _, parameter := range function.Parameters {
			if parameter.Default.Valid() {
				defaultValue, defaultOK := p.Defaults.Find(parameter.Default)
				if !defaultOK || defaultValue.Scope != defaultScope {
					return false
				}
			}
		}
		if id := function.BodyReference; id.Valid() {
			expr, found := p.Expressions.Find(id)
			scope, scoped := p.findScope(expr.Scope)
			owner, span := declaration.Origin.Primary, expr.Origin.Primary
			if bodyReferences[id] || !found || expr.Name == "" || !scoped || function.Generic || !declarationScope.Initial ||
				scope.Function != function.ID || len(scope.Entries) != 0 ||
				!owner.contains(span) || span.Start <= owner.Start || span.End >= owner.End {
				return false
			}
			bodyReferences[id] = true
		}
		if function.BodyTuple != nil {
			if function.BodyReference.Valid() || function.Generic || !declarationScope.Initial {
				return false
			}
			result, resultOK := p.findType(function.Result)
			if !resultOK || result.Kind != TypeTuple || len(result.Elements) != len(function.BodyTuple.Members) {
				return false
			}
			var memberScope ScopeID
			if !p.validateTupleBody(function, declaration.Origin.Primary, function.BodyTuple, result.Elements, function.BodyCall.Valid(), bodyReferences, &memberScope) {
				return false
			}
			scopes := 0
			for _, scope := range p.Scopes {
				if scope.Function == function.ID && scope.Kind == ScopeFunction {
					scopes++
					if len(scope.Entries) != 0 || len(function.BodyTuple.Members) > 0 && scope.ID != memberScope {
						return false
					}
				}
			}
			if scopes != 1 {
				return false
			}
			if function.BodyCall.Valid() {
				if function.BodyReference.Valid() {
					return false
				}
				bodyScope, bodyScopeOK := p.functionBodyScope(function.ID)
				call, callOK := p.findCall(function.BodyCall)
				if !bodyScopeOK || !callOK || call.Scope != bodyScope || bodyReferences[function.BodyCall] {
					return false
				}
				candidates := p.FindCallCandidates(call)
				if len(candidates) != 1 || !function.BodyConstructor.Valid() || candidates[0] != function.BodyConstructor {
					return false
				}
				if !p.constructorCallMatchesResultType(call, result) {
					return false
				}
				bodyReferences[function.BodyCall] = true
			}
		} else if function.BodyCall.Valid() {
			return false
		}
		bindings := genericNames[function.Declaration]
		if len(bindings) != len(function.GenericParameters) {
			return false
		}
		for name := range bindings {
			if !function.Generic || !slices.Contains(function.GenericParameters, name) {
				return false
			}
		}
		delete(genericNames, function.Declaration)
		seenTypes := make(map[TypeID]bool)
		if !validRestTail(function.Parameters, p.Types, nil) {
			return false
		}
		seenParameterNames := make(map[string]struct{}, len(function.Parameters))
		for _, parameter := range function.Parameters {
			if !parameter.Valid() {
				return false
			}
			if parameter.Name != "" {
				if _, exists := seenParameterNames[parameter.Name]; exists {
					return false
				}
				seenParameterNames[parameter.Name] = struct{}{}
			}
			if parameter.Rest {
				pack, ok := p.findType(parameter.RestArray)
				if !ok || pack.Kind != TypeArray || pack.FixedLength || pack.Element != parameter.Type {
					return false
				}
			}
			if parameter.Storage == 0 && !p.validTypeForGenericOwner(parameter.Type, function.Declaration, seenTypes, false) {
				return false
			}
		}

		// An anonymous term is usable only after a field requirement owned
		// by this function produced it. Each term has exactly one producer.
		produced := make(map[TypeID]bool)
		for _, requirement := range function.FieldRequirements {
			if !fileOwners[requirement.Origin.Primary.File].Valid() {
				return false
			}
			if !produced[requirement.Receiver] && !p.validTypeForGenericOwner(requirement.Receiver, function.Declaration, seenTypes, false) {
				return false
			}
			if term, ok := projectionTerms[requirement.Result]; ok {
				if term.Declaration != function.Declaration || (term.ID != function.Result && term.Origin.Primary != requirement.Origin.Primary) ||
					!function.Origin.Primary.contains(term.Origin.Primary) {
					return false
				}
				produced[term.ID] = true
				delete(projectionTerms, term.ID)
			} else if !p.validTypeForGenericOwner(requirement.Result, function.Declaration, seenTypes, false) {
				return false
			}
		}
		// The inferred result may name a projection produced by this body.
		// It is still not a legal parameter or concrete type.
		if function.Result.Valid() && !produced[function.Result] && !p.validTypeForGenericOwner(function.Result, function.Declaration, seenTypes, false) {
			return false
		}
		validOperationTerm := func(id TypeID) bool {
			return id == function.Result && produced[id] || p.validTypeForGenericOwner(id, function.Declaration, seenTypes, false)
		}
		if !p.validArrayLocals(function, declaration.Scope) || !p.validArrayGuards(function, declaration.Scope) {
			return false
		}
		if function.BodyArray != nil && !p.validArrayReturn(function, declaration.Scope) {
			return false
		}
		if function.arrayRelay != nil && !p.validArrayRelay(function, declaration) {
			return false
		}
		if len(function.openSyntax) != len(function.OpenCalls) {
			return false
		}
		for i, edge := range function.OpenCalls {
			if function.openSyntax[i] != edge.syntax() || !p.validOpenCall(function, edge) {
				return false
			}
		}
		for _, requirement := range function.Requirements {
			// A named contract can contribute an origin from another file.
			if !fileOwners[requirement.Origin.Primary.File].Valid() ||
				!validOperationTerm(requirement.Result) {
				return false
			}
			for _, parameter := range requirement.Parameters {
				if parameter.Valid() && !validOperationTerm(parameter) {
					return false
				}
			}
		}
		// Compare each pair once, only within its lexical overload group.
		key := overloadGroup{scopedFunctionName{declaration.Scope, declaration.Name}, declaration.OwnerType}
		for _, j := range groups[key] {
			other := p.Functions[j]
			if (function.Generic && other.Generic) || sameParameterTypes(function.Parameters, other.Parameters) {
				// Distinct concrete result selectors can disambiguate identical
				// inputs (e.g. signed and unsigned bit casts from one float).
				if !function.Generic && !other.Generic && len(function.OverloadSelectors) > 0 && len(other.OverloadSelectors) > 0 && function.Result != other.Result && overloadSelectorsMatchCanonical(function) && overloadSelectorsMatchCanonical(other) {
					continue
				}
				return false
			}
		}
		groups[key] = append(groups[key], i)
	}
	for _, typ := range p.Types {
		if typ.Template != nil {
			if !p.validTupleTemplate(typ) || len(genericNames[typ.Declaration]) != len(typ.Template.Parameters) {
				return false
			}
			delete(genericNames, typ.Declaration)
		}
	}
	if len(genericNames) != 0 || len(projectionTerms) != 0 {
		return false
	}
	for _, expression := range p.Expressions {
		if expression.Enum.Member != "" {
			scope, exists := p.findScope(expression.Scope)
			if !exists || !owns(scope.Module, expression.Origin) || !p.validEnumReference(expression.Scope, expression.ResolvedType, expression.Enum) {
				return false
			}
			continue
		}
		if expression.Literal.Valid() {
			if expression.Literal != LiteralInteger && expression.LiteralApplicability != (IntegerLiteralApplicability{}) {
				return false
			}
			argument := CallArgument{
				Literal:                  expression.Literal,
				LiteralTemplate:          expression.LiteralTemplate,
				LiteralApplicability:     expression.LiteralApplicability,
				LiteralNegated:           expression.LiteralNegated,
				LiteralOutOfIntegerRange: expression.LiteralOutOfRange,
			}
			if !expression.Valid() || !p.literalResolvedTypeVisible(expression.Scope, expression.ResolvedType, argument) {
				return false
			}
			if expression.InsertedDefault {
				argument := CallArgument{Literal: expression.Literal, LiteralApplicability: expression.LiteralApplicability, LiteralNegated: expression.LiteralNegated, LiteralOutOfIntegerRange: expression.LiteralOutOfRange}
				selected, ok := p.defaultLiteralConstructor(CallExpr{Scope: expression.Scope}, argument, expression.ResolvedType)
				if !ok || selected != expression.Constructor {
					return false
				}
			}
			constructor, ok := p.ordinaryLiteralConstructor(expression.Constructor, expression.ResolvedType)
			if !ok {
				return false
			}
			declaration, ok := p.findDeclaration(constructor.Declaration)
			if !ok {
				return false
			}
			typ, ok := p.findType(expression.ResolvedType)
			if !ok || declaration.Name != "new" || !p.literalConstructorOwnsResolvedType(declaration, typ) {
				return false
			}
			if constructor.Parameters[0].Storage != 0 {
				if expression.Literal == LiteralInteger {
					_, _, magnitude, valid := integerLiteralFacts(expression.LiteralText)
					if !valid || expression.LiteralApplicability != IntegerLiteralApplicabilityForMagnitude(magnitude) {
						return false
					}
				} else if expression.Literal == LiteralFloat && !isFloatLiteralSpelling(expression.LiteralText) {
					return false
				}
				argument := CallArgument{Literal: expression.Literal, LiteralApplicability: expression.LiteralApplicability, LiteralNegated: expression.LiteralNegated}
				if _, applicable := SelectLiteralStorage(expression.Literal, []StorageKind{constructor.Storage}); !applicable || !literalStorageAllowed(argument, constructor.Storage) {
					return false
				}
			}
			continue
		}
		if expression.Name != "" {
			scope, _ := p.findScope(expression.Scope)
			if expression.ImportPath != "" {
				declaration, declarationOK := p.findDeclaration(expression.Declaration)
				owner, ownerOK := p.findScope(declaration.Scope)
				resolved, resolvedOK := p.resolveAliasImport(scope.Module, expression.ImportPath)
				pathSpan := expression.ImportOrigin.Primary
				memberSpan := expression.Origin.Primary
				if expression.Qualifier != "" || expression.ImportBinding.Valid() || scope.Module == expression.ImportModule || !declarationOK || !ownerOK || !declaration.Exported || !declaration.hasSupportedValueTemplate() ||
					resolved != expression.ImportModule || !resolvedOK || !expression.ImportOrigin.Valid() || !owns(scope.Module, expression.ImportOrigin) ||
					pathSpan.File != memberSpan.File || pathSpan.Start >= pathSpan.End || pathSpan.End >= memberSpan.Start || owner.Module != expression.ImportModule {
					return false
				}
			} else if expression.Qualifier != "" {
				qualifierSpan := expression.QualifierOrigin.Primary
				memberSpan := expression.Origin.Primary
				binding, bindingOK := p.qualifiedImportBindingByID(expression.Scope, expression.ImportBinding)
				if !expression.QualifierOrigin.Valid() || !expression.ImportModule.Valid() || !expression.ImportOrigin.Valid() ||
					!owns(scope.Module, expression.QualifierOrigin) || !owns(scope.Module, expression.ImportOrigin) ||
					!scope.Origin.Primary.contains(qualifierSpan) || qualifierSpan.File != memberSpan.File ||
					qualifierSpan.Start >= qualifierSpan.End || qualifierSpan.End+1 != memberSpan.Start ||
					uint32(len(expression.Qualifier)) != qualifierSpan.End-qualifierSpan.Start ||
					!bindingOK || binding.LocalName != expression.Qualifier || binding.Target != expression.ImportModule || binding.Origin.Primary != expression.ImportOrigin.Primary ||
					p.qualifiedImportTarget(scope.ID, expression.Qualifier) != expression.ImportModule {
					return false
				}
			}
			id, ok := p.resolveBodyValue(scope, expression.Qualifier, expression.ImportPath, expression.Name)
			if !bodyReferences[expression.ID] || !ok || id != expression.Declaration {
				return false
			}
			continue
		}
		declaration, ok := p.findDeclaration(expression.Declaration)
		if !ok || declaration.Kind == DeclType {
			return false
		}
		referenceScope, ok := p.findScope(expression.Scope)
		if !ok {
			return false
		}
		declarationScope, ok := p.findScope(declaration.Scope)
		// A foreign literal template needs the selective body-reference path,
		// even if a named import would authorize a legacy reference.
		if !ok || !owns(declarationScope.Module, declaration.Origin) ||
			(referenceScope.Module != declarationScope.Module && (declaration.hasSupportedValueTemplate() ||
				!declaration.Exported || !p.moduleImports(referenceScope.Module, declarationScope.Module))) {
			return false
		}
		if !owns(referenceScope.Module, expression.Origin) {
			return false
		}
		if expression.Function.Valid() {
			function, ok := p.findFunction(expression.Function)
			if !ok || function.Declaration != expression.Declaration || declaration.Kind != DeclFunction {
				return false
			}
		}
	}
	// Table order is not evaluation order. Strict source containment in
	// validNestedResult rules out cycles; consume each result at most once
	// without removing producers from the query's lookup index.
	availableResults := maps.Clone(p.index.calls)
	// Only the owning loop's checked region can prove a receiver's binding
	// and type. Require that proof below, including for dependent stages.
	pendingReceivers := make(map[ExprID]FunctionID)
	literals := make(map[Span]literalDefinition)
	for _, call := range p.Calls {
		if len(call.LocalTemplates) > 0 || call.hasReceiver() || call.arrayShift != nil {
			fn, found := p.findFunction(p.templateFunction(call.Origin.Primary))
			if !found || !fn.Origin.Primary.contains(call.Origin.Primary) {
				return false
			}
			scope, ok := p.functionBodyScope(fn.ID)
			if !ok {
				d, _ := p.findDeclaration(fn.Declaration)
				scope = d.Scope
			}
			if scope != call.Scope {
				return false
			}
			if call.arrayShift != nil && (fn.ArrayReturn == nil || fn.ArrayReturn.Call != call.ID || call.arrayShift.Owner != fn.ID) {
				return false
			}
			if call.hasReceiver() && fn.Generic && fn.loop == nil {
				return false
			}
			if fn.loop != nil && (call.Receiver != "" || fn.Generic && call.CallReceiver) {
				pendingReceivers[call.ID] = fn.ID
			}
			if call.CallReceiver && !p.typedReceiver(scope, call.Arguments[0].Type) {
				return false
			}
			if call.Receiver != "" {
				id := p.receiverTypeID(call)
				formal := fn.loop == nil && !call.receiverToken.producer.Valid() && !call.stringReceiver()
				if call.Curry && (!formal || !p.arrayFormal(fn.ID, call.Receiver)) {
					return false
				}
				if !p.namedReceiverType(scope, id, formal) && call.arrayShift == nil {
					return false
				}
				if call.stringReceiver() {
					if fn.loop != nil || call.Arguments[0].localSource.Owner != fn.ID || !p.checkedString(scope, id) {
						return false
					}
				} else if producer := call.receiverToken.producer; producer.Valid() {
					init, found := p.findCall(producer)
					if !found || fn.loop != nil || init.Scope != scope || init.Origin.Primary != call.receiverToken.producerSpan ||
						p.templateFunction(init.Origin.Primary) != fn.ID || init.Origin.Primary.End > call.receiverSpan.Start {
						return false
					}
					if result, _ := p.resolvedCallResult(init, true); result != id {
						return false
					}
				} else if fn.loop == nil && (call.arrayShift == nil || call.arrayShift.aliases == nil) {
					if formal, ok := p.parameterTypeOfEnclosingFunction(fn.ID, call.Receiver); !ok || formal != id {
						return false
					}
				}
			}
			for _, u := range call.LocalTemplates {
				if !p.validTemplateOwner(fn, u) {
					return false
				}
				if a := call.Arguments[u.Argument]; a.Literal != LiteralInteger && !p.validLiteralBinding(u, a.localSource, literals) {
					return false
				}
			}
		}
		if call.SelectorRest > 0 && call.SelectorRest < len(call.SelectorTypes) {
			tail, ok := p.findType(call.SelectorTypes[call.SelectorRest])
			if !ok || tail.Callable == nil {
				return false
			}
		}
		scope, ok := p.findScope(call.Scope)
		if !ok || !owns(scope.Module, call.Origin) {
			return false
		}

		if call.Shorthand {
			if _, ok := p.constructorTarget(call); !ok {
				return false
			}
		}
		var genericOwner DeclID
		if call.Constructed.Valid() {
			v, ok := p.findType(call.Constructed)
			if !ok || v.Application == nil || call.Indexed != nil || call.DeferredOwner.Valid() || len(call.SelectorTypes) > 0 || call.Callee.Valid() || call.Curry || call.Qualifier != "" || v.Application.Base != p.callConstructorType(call) || !v.DefaultConstructor.Valid() {
				return false
			}
			fn, ok := p.functionByDeclaration(v.DefaultConstructor)
			if !ok || !p.tupleArgumentsMatch(call, fn) {
				return false
			}
		}
		if call.Indirect != nil {
			if _, ok := p.ResolveParameterCall(call); !ok {
				return false
			}
		}
		if c := call.Indexed; c != nil {
			if call.Callee.Valid() || call.DeferredOwner.Valid() && c.Owner != call.DeferredOwner || !call.DeferredOwner.Valid() && len(call.SelectorTypes) != 0 || call.Qualifier != "" || p.checkIndexedCall(call) != nil {
				return false
			}
		}
		if call.DeferredOwner.Valid() {
			fn, found := p.findFunction(call.DeferredOwner)
			if !found || !fn.Generic || len(call.SelectorTypes) != 1 {
				return false
			}
			genericOwner = fn.Declaration
			term, found := p.findType(call.SelectorTypes[0])
			if !found || term.Kind != TypeGenericParameter || term.Declaration != genericOwner {
				return false
			}
		}
		if call.Callee.Valid() {
			if _, ok := p.findCall(call.Callee); !ok {
				return false
			}
		}
		seenTypes := make(map[TypeID]bool)
		var childEnd uint32
		for _, argument := range call.Arguments {
			if !p.validEnumArgument(call.Scope, argument) {
				return false
			}
			if argument.Callback != nil && !p.validCallback(call, argument) {
				return false
			}
			if id := argument.FromCall; id.Valid() {
				childIndex, ok := availableResults[id]
				if !ok {
					return false
				}
				child := p.Calls[childIndex]
				if !p.validNestedResult(call, child, argument, childEnd) {
					return false
				}
				delete(availableResults, id)
				childEnd = child.Origin.Primary.End
			}
			if argument.Array != nil && !p.validArrayOperand(call, argument) {
				return false
			}
			if !argument.Type.Valid() {
				continue
			}
			if !p.validTypeForGenericOwner(argument.Type, genericOwner, seenTypes, false) {
				return false
			}
		}
	}
	// Nested arguments already consumed their child results.
	for _, fn := range p.Functions {
		for _, guard := range fn.ArrayGuards {
			if guard.Call.Valid() {
				if _, ok := availableResults[guard.Call]; !ok {
					return false
				}
				delete(availableResults, guard.Call)
			}
		}
		if ret := fn.ArrayReturn; ret != nil {
			if _, ok := availableResults[ret.Call]; !ok {
				return false
			}
			delete(availableResults, ret.Call)
		}
	}
	for _, declaration := range p.Declarations {
		scope, ok := p.findScope(declaration.Scope)
		if !ok || !owns(scope.Module, declaration.Origin) {
			return false
		}
		if c := declaration.EmptyConstructor; c != nil {
			expected := p.emptyConstructor(declaration.Scope, c.Name, c.Origin)
			if expected == nil || expected.Result != c.Result || expected.Constructor != c.Constructor {
				return false
			}
		}
		if declaration.hasSupportedValueTemplate() {
			value, ok := p.findModuleValue(scope.Module, declaration.Name)
			if !ok || value.ID != declaration.ID {
				return false
			}
		}
		if declaration.OwnerType.Valid() {
			owner, ok := p.findDeclaration(declaration.OwnerType)
			if !ok || owner.Kind != DeclType || owner.Scope != declaration.Scope {
				return false
			}
		}
	}
	for _, scope := range p.Scopes {
		seenNames := make(map[string]DeclKind, len(scope.Entries))
		for _, entry := range scope.Entries {
			declaration, ok := p.findDeclaration(entry.Declaration)
			if !ok || declaration.Scope != scope.ID || declaration.Name != entry.Name {
				return false
			}
			if previousKind, exists := seenNames[entry.Name]; exists && (previousKind != DeclFunction || declaration.Kind != DeclFunction) {
				return false
			}
			seenNames[entry.Name] = declaration.Kind
		}
	}
	for _, binding := range p.Bindings {
		scope, ok := p.findScope(binding.Scope)
		if !ok || !owns(scope.Module, binding.Origin) {
			return false
		}
		if _, ok := p.Expressions.Find(binding.Value); !ok {
			return false
		}
		if binding.Previous.Valid() {
			previous, ok := p.Bindings.Find(binding.Previous)
			if !ok || previous.Scope != binding.Scope || previous.Name != binding.Name {
				return false
			}
		}
	}
	for _, fn := range p.Functions {
		if fn.StraightLine != nil && !p.validCheckedBody(fn) {
			return false
		}
		if fn.loop != nil && !p.validateLoop(fn, nil, pendingReceivers) {
			return false
		}
		if fn.selection != nil && !p.validSwitchBody(fn) {
			return false
		}
		if fn.Conditional != nil && !p.validConditional(fn) {
			return false
		}
	}
	if len(pendingReceivers) != 0 {
		return false
	}
	for _, diagnostic := range p.Diagnostics {
		if !diagnostic.Valid() {
			return false
		}
		if diagnostic.CanonicalModule.Valid() {
			module, ok := p.findModule(diagnostic.CanonicalModule)
			declaration, declarationOK := p.findDeclaration(diagnostic.CanonicalDeclaration)
			declarationScope, scopeOK := p.findScope(declaration.Scope)
			if !ok || !declarationOK || !scopeOK || declarationScope.Module != module.ID {
				return false
			}
		}
	}
	return true
}

// Check generic ownership through structural members without revisiting
// recursive edges. A zero owner disallows generic terms. Queries over partial
// snapshots may treat unknown IDs as opaque types.
func (p IndexedProgram) validTypeForGenericOwner(id TypeID, owner DeclID, seen map[TypeID]bool, allowOpaque bool) bool {
	check := typeCheck{owner: owner, seen: seen, allowOpaque: allowOpaque}
	return check.accepts(p, id)
}

// The same structural walk that checks generic ownership also detects
// provisional errors, including in phantom arguments and callable results.
// These are valid signature terms, but cannot identify a specialization.
type typeCheck struct {
	owner       DeclID
	seen        map[TypeID]bool
	allowOpaque bool
	openError   bool
}

func (c *typeCheck) accepts(p IndexedProgram, id TypeID) bool {
	if c.seen[id] {
		return true
	}
	c.seen[id] = true
	typ, ok := p.findType(id)
	if !ok {
		return c.allowOpaque
	}
	if typ.Kind == TypeOpenError {
		c.openError = true
	}
	if typ.Template != nil {
		return false
	}
	if typ.Application != nil {
		for _, arg := range typ.Application.Arguments {
			if !c.accepts(p, arg) {
				return false
			}
		}
	}
	if typ.Kind == TypeProjectionTerm || typ.Kind == TypeGenericParameter && (!c.owner.Valid() || typ.Declaration != c.owner) {
		return false
	}
	if typ.Kind == TypeCallable {
		if typ.Callable == nil || !c.accepts(p, typ.Callable.Result) {
			return false
		}
		for _, arg := range typ.Callable.Parameters {
			if !c.accepts(p, arg.Type) {
				return false
			}
		}
	}
	if typ.Element.Valid() && !c.accepts(p, typ.Element) {
		return false
	}
	for _, element := range typ.Elements {
		if !c.accepts(p, element) {
			return false
		}
	}
	return true
}

func sameParameterTypes(left, right []FunctionParameter) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i].Type != right[i].Type || left[i].Storage != right[i].Storage || left[i].Rest != right[i].Rest {
			return false
		}
	}
	return true
}

func (p IndexedProgram) functionByDeclaration(id DeclID) (Function, bool) {
	if p.delta != nil {
		for _, r := range p.delta.rows {
			if r.fn.Declaration == id {
				return r.fn, true
			}
		}
	}
	if p.index != nil {
		return row(p.Functions, p.index.byDeclaration, id)
	}
	for _, function := range p.Functions {
		if function.Declaration == id {
			return function, true
		}
	}
	return Function{}, false
}

func (a TypeAlias) validStructuredOrigin(owner Declaration, target Type) bool {
	span := target.Origin.Primary
	return a.Target == target.ID && a.Origin.Primary == span && owner.Origin.Primary.contains(span) &&
		owner.Origin.Primary.Start < span.Start && span.Start < span.End
}

func (p IndexedProgram) typeDeclaration(typ Type) (Declaration, bool) {
	declarationID := typ.Declaration
	if !declarationID.Valid() && (typ.Kind == TypeTuple || typ.Kind == TypeArray || typ.Kind == TypeUnion) {
		declarationID = DeclID(typ.ID)
	}
	declaration, ok := p.findDeclaration(declarationID)
	return declaration, ok && declaration.Kind == DeclType
}

func sameTypeIDs(left, right []TypeID) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func moduleOwnsOrigin(modules ModuleTable, moduleID ModuleID, origin Origin) bool {
	module, ok := modules.Find(moduleID)
	return ok && moduleHasFile(module.Files, origin.Primary.File)
}

func moduleImports(modules ModuleTable, source, target ModuleID) bool {
	module, ok := modules.Find(source)
	if !ok {
		return false
	}
	for _, binding := range module.Imports {
		if binding.Target == target {
			return true
		}
	}
	return false
}

func (p IndexedProgram) scopeParentsAcyclic() bool {
	// A repeated ID in this walk is a cycle. Earlier walks already reached
	// a root, so their suffixes don't need to be checked again.
	seen := make(map[ScopeID]ScopeID, len(p.Scopes))
	for _, start := range p.Scopes {
		current := start
		for current.Parent.Valid() {
			if walk, exists := seen[current.ID]; exists {
				if walk == start.ID {
					return false
				}
				break
			}
			seen[current.ID] = start.ID
			next, ok := p.findScope(current.Parent)
			if !ok {
				return false
			}
			current = next
		}
	}
	return true
}

func (p IndexedProgram) validateTupleBodyNestedCall(function Function, slotType Type, body *TupleBody, source int, bodyReferences map[ExprID]bool) bool {
	if body.NestedCall == nil || source >= len(body.NestedCall) || !body.NestedCall[source].Valid() {
		return !p.resultTypeSupportsConstructorLowering(slotType)
	}
	if !p.resultTypeSupportsConstructorLowering(slotType) {
		return false
	}
	bodyScope, bodyScopeOK := p.functionBodyScope(function.ID)
	call, callOK := p.findCall(body.NestedCall[source])
	if !bodyScopeOK || !callOK || call.Scope != bodyScope || bodyReferences[body.NestedCall[source]] {
		return false
	}
	candidates := p.FindCallCandidates(call)
	if len(candidates) != 1 || !p.constructorCallMatchesResultType(call, slotType) {
		return false
	}
	bodyReferences[body.NestedCall[source]] = true
	return true
}

func (p IndexedProgram) constructorCallMatchesResultType(call CallExpr, result Type) bool {
	if call.Name != "new" {
		return false
	}
	ownerType := p.callConstructorType(call)
	return ownerType.Valid() && ownerType == result.ID
}

func (p IndexedProgram) validateTupleBody(function Function, owner Span, body *TupleBody, slotTypes []TypeID, allowLiteralMismatch bool, bodyReferences map[ExprID]bool, memberScope *ScopeID) bool {
	if body == nil || len(body.Members) != len(slotTypes) {
		return false
	}
	if body.Nested != nil && len(body.Nested) != len(body.Members) {
		return false
	}
	var previousEnd uint32
	first := true
	for i, slot := range slotTypes {
		source := i
		if body.LogicalSlots != nil {
			source = int(body.LogicalSlots[i])
		}
		if source < 0 || source >= len(body.Members) || body.Nested != nil && source >= len(body.Nested) {
			return false
		}
		if body.Nested != nil && body.Nested[source] != nil {
			slotType, ok := p.findType(slot)
			if !ok || slotType.Kind != TypeTuple {
				return false
			}
			nestedLiteralMismatch := false
			if body.NestedCall != nil && source < len(body.NestedCall) && body.NestedCall[source].Valid() {
				nestedLiteralMismatch = true
			}
			if !p.validateTupleBody(function, owner, body.Nested[source], slotType.Elements, nestedLiteralMismatch, bodyReferences, memberScope) {
				return false
			}
			if !p.validateTupleBodyNestedCall(function, slotType, body, source, bodyReferences) {
				return false
			}
			for _, id := range body.Nested[source].Members {
				if id.Valid() {
					expr, found := p.Expressions.Find(id)
					if found && expr.Origin.Primary.End > previousEnd {
						previousEnd = expr.Origin.Primary.End
					}
				}
			}
			first = false
			continue
		}
		id := body.Members[source]
		if !id.Valid() || bodyReferences[id] {
			return false
		}
		expr, found := p.Expressions.Find(id)
		scope, scoped := p.findScope(expr.Scope)
		span := expr.Origin.Primary
		if !found || !scoped || scope.Function != function.ID || len(scope.Entries) != 0 ||
			!owner.contains(span) || span.Start <= owner.Start || span.End >= owner.End ||
			body.LogicalSlots == nil && !first && (span.Start <= previousEnd || scope.ID != *memberScope) {
			return false
		}
		if expr.Literal.Valid() {
			if !expr.Valid() {
				return false
			}
			if expr.ResolvedType != slot && !allowLiteralMismatch {
				return false
			}
		} else if expr.Name == "" {
			return false
		}
		*memberScope = scope.ID
		previousEnd = span.End
		first = false
		bodyReferences[id] = true
	}
	if slots := body.LogicalSlots; slots != nil {
		if len(slots) != len(body.Members) {
			return false
		}
		seen := make([]bool, len(slots))
		for _, source := range slots {
			if int(source) >= len(seen) || seen[source] {
				return false
			}
			seen[source] = true
		}
	}
	return true
}
