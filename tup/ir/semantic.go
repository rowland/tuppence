package ir

import "slices"

// IndexedProgram is the first semantic snapshot: source identities have been
// collected into validated lexical tables, but expressions are not analyzed yet.
type IndexedProgram struct {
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
	Calls            CallTable
	ImportAliases    ImportAliasTable
	LiteralDefaults  LiteralDefaults
	Prolog           PrologConfig
	ModuleResolution ModuleResolutionConfig
	Diagnostics      []Diagnostic
}

// Valid reports whether every indexed table, cross-reference, and diagnostic is valid.
func (p IndexedProgram) Valid() bool {
	if !p.Modules.Valid() || !p.SourceFiles.Valid() || !p.Prolog.Valid() || !p.ModuleResolution.Valid() || !p.Types.Valid() || !p.Constructors.Valid() || !p.Scopes.Valid() || !p.Declarations.Valid() || !p.Bindings.Valid() || !p.Functions.Valid() || !p.Aliases.Valid() || !p.Expressions.Valid() || !p.Calls.Valid() || !p.ImportAliases.Valid() {
		return false
	}
	for _, reference := range p.TypeReferences {
		if !reference.Valid() {
			return false
		}
		scope, scopeOK := p.Scopes.Find(reference.Reference.Scope)
		typ, typeOK := p.Types.Find(reference.Type)
		if !scopeOK || !typeOK || !moduleOwnsOrigin(p.Modules, scope.Module, reference.Reference.Origin) || typ.Name != reference.Reference.Name {
			return false
		}
		if typ.Kind == TypeGenericParameter {
			owner, ok := p.Declarations.Find(reference.GenericDeclaration)
			if !ok || typ.Declaration != owner.ID || owner.Scope != scope.ID ||
				!owner.Origin.Primary.contains(reference.Reference.Origin.Primary) {
				return false
			}
		} else if reference.GenericDeclaration.Valid() {
			return false
		}
	}
	fileOwners := make(map[FileID]ModuleID)
	for _, module := range p.Modules {
		for _, file := range module.Files {
			if owner, exists := fileOwners[file]; exists && owner != module.ID {
				return false
			}
			fileOwners[file] = module.ID
		}
	}
	if p.PrimaryModule.Valid() {
		if _, ok := p.Modules.Find(p.PrimaryModule); !ok {
			return false
		}
	}
	if len(p.SourceFiles) > 0 {
		for _, module := range p.Modules {
			for _, fileID := range module.Files {
				file, ok := p.SourceFiles.Find(fileID)
				if !ok || file.Module.ModuleName != module.Name {
					return false
				}
			}
		}
	}
	if p.Prolog.Enabled {
		for _, moduleID := range p.Prolog.Modules {
			if _, ok := p.Modules.Find(moduleID); !ok {
				return false
			}
		}
	}
	for _, scope := range p.Scopes {
		if _, ok := p.Modules.Find(scope.Module); !ok {
			return false
		}
		if scope.Origin.Primary.File.Valid() && !moduleOwnsOrigin(p.Modules, scope.Module, scope.Origin) {
			return false
		}
		if scope.Initial {
			parent, ok := p.Scopes.Find(scope.Parent)
			if !ok || parent.Kind != ScopeProlog || parent.Module != scope.Module {
				return false
			}
		}
		if scope.Parent.Valid() {
			parent, ok := p.Scopes.Find(scope.Parent)
			if !ok || parent.Module != scope.Module {
				return false
			}
		}
	}
	for _, module := range p.Modules {
		for _, importBinding := range module.Imports {
			if importBinding.Target == module.ID {
				return false
			}
			if !moduleOwnsOrigin(p.Modules, module.ID, importBinding.Origin) {
				return false
			}
			if _, ok := p.Modules.Find(importBinding.Target); !ok {
				return false
			}
			if importBinding.Path != "" {
				resolved, ok := p.Modules.ResolveImport(module.ID, importBinding.Path, p.ModuleResolution)
				if !ok || resolved != importBinding.Target {
					return false
				}
			}
			if moduleImportCollides(p.Scopes, module.ID, importBinding.LocalName) {
				return false
			}
		}
	}
	if !scopeParentsAcyclic(p.Scopes) {
		return false
	}
	genericNames := make(map[DeclID]map[string]bool)
	projectionTerms := make(map[TypeID]Type)
	for _, typ := range p.Types {
		if typ.Kind == TypeProjectionTerm {
			projectionTerms[typ.ID] = typ
			continue
		}
		if typ.Kind == TypeGenericParameter {
			owner, ok := p.Declarations.Find(typ.Declaration)
			if !ok || owner.Kind != DeclFunction {
				return false
			}
			scope, ok := p.Scopes.Find(owner.Scope)
			if !ok || !moduleOwnsOrigin(p.Modules, scope.Module, typ.Origin) {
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
		if typ.Kind == TypeArray || typ.Kind == TypeNilable {
			if element, ok := p.Types.Find(typ.Element); !ok || element.Kind == TypeProjectionTerm {
				return false
			}
			continue
		}
		if typ.Kind == TypeTuple || typ.Kind == TypeUnion {
			for _, element := range typ.Elements {
				if member, ok := p.Types.Find(element); !ok || member.Kind == TypeProjectionTerm {
					return false
				}
			}
			continue
		}
		if typ.Kind == TypeAny {
			continue // Open domain with no declaration or member references.
		}
		declaration, ok := p.Declarations.Find(typ.Declaration)
		if !ok || declaration.Kind != DeclType {
			return false
		}
		scope, ok := p.Scopes.Find(declaration.Scope)
		if !ok || scope.Module != typ.HomeModule || !moduleOwnsOrigin(p.Modules, typ.HomeModule, typ.Origin) {
			return false
		}
	}
	for _, constructor := range p.Constructors {
		typ, ok := p.Types.Find(constructor.Type)
		if !ok || typ.Kind != TypeNominal || !moduleOwnsOrigin(p.Modules, typ.HomeModule, constructor.Origin) {
			return false
		}
	}
	seenDefaults := make(map[TypeID]bool)
	for _, defaultType := range []TypeID{p.LiteralDefaults.Int, p.LiteralDefaults.Float} {
		if defaultType.Valid() && !p.validTypeForGenericOwner(defaultType, 0, seenDefaults, false) {
			return false
		}
	}
	for _, alias := range p.ImportAliases {
		scope, ok := p.Scopes.Find(alias.Scope)
		if !ok {
			return false
		}
		for _, entry := range scope.Entries {
			if entry.Name == alias.LocalName {
				return false
			}
		}
		if alias.Source == ImportAliasSourceProlog {
			if !p.Prolog.Enabled || !p.Prolog.Includes(alias.Module) || scope.Kind != ScopeProlog {
				return false
			}
		} else if !moduleImports(p.Modules, scope.Module, alias.Module) {
			return false
		}
		declaration, ok := p.Declarations.Find(alias.Declaration)
		if !ok || !declaration.Exported {
			return false
		}
		declarationScope, ok := p.Scopes.Find(declaration.Scope)
		if !ok || declarationScope.Module != alias.Module || !moduleOwnsOrigin(p.Modules, scope.Module, alias.Origin) {
			return false
		}
	}
	for _, alias := range p.Aliases {
		declaration, ok := p.Declarations.Find(alias.Declaration)
		if !ok || declaration.Kind != DeclType {
			return false
		}
		declarationScope, ok := p.Scopes.Find(declaration.Scope)
		if !ok || !moduleOwnsOrigin(p.Modules, declarationScope.Module, declaration.Origin) || !moduleOwnsOrigin(p.Modules, declarationScope.Module, alias.Origin) {
			return false
		}
		for _, typ := range p.Types {
			if typ.Declaration == alias.Declaration {
				return false
			}
		}
		target, ok := p.Types.Find(alias.Target)
		if !ok || target.Kind == TypeProjectionTerm {
			return false
		}
		// Structured declarations name their root with a declaration-derived
		// TypeID, rather than storing a nominal owner on the shape itself.
		if target.ID == TypeID(declaration.ID) && target.Kind == TypeTuple {
			span := target.Origin.Primary
			if span.Start <= declaration.Origin.Primary.Start || span.End <= span.Start || span != alias.Origin.Primary || !declaration.Origin.Primary.contains(span) {
				return false
			}
			continue
		}
		targetDeclaration, ok := p.Declarations.Find(target.Declaration)
		if !ok || (declarationScope.Module != target.HomeModule && (!targetDeclaration.Exported || !moduleImports(p.Modules, declarationScope.Module, target.HomeModule))) {
			return false
		}
	}
	for i, function := range p.Functions {
		declaration, ok := p.Declarations.Find(function.Declaration)
		if !ok || declaration.Kind != DeclFunction {
			return false
		}
		declarationScope, ok := p.Scopes.Find(declaration.Scope)
		if !ok || !moduleOwnsOrigin(p.Modules, declarationScope.Module, function.Origin) {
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
		seenParameterNames := make(map[string]struct{}, len(function.Parameters))
		for _, parameter := range function.Parameters {
			if !parameter.Valid() {
				return false
			}
			if _, exists := seenParameterNames[parameter.Name]; exists {
				return false
			}
			seenParameterNames[parameter.Name] = struct{}{}
			if !p.validTypeForGenericOwner(parameter.Type, function.Declaration, seenTypes, false) {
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
		for _, requirement := range function.Requirements {
			// A named contract can contribute an origin from another file.
			if !fileOwners[requirement.Origin.Primary.File].Valid() ||
				!validOperationTerm(requirement.Result) {
				return false
			}
			for _, parameter := range requirement.Parameters {
				if !validOperationTerm(parameter) {
					return false
				}
			}
		}
		for _, other := range p.Functions[i+1:] {
			otherDeclaration, ok := p.Declarations.Find(other.Declaration)
			if !ok {
				return false
			}
			if declaration.Scope == otherDeclaration.Scope && declaration.Name == otherDeclaration.Name && p.sameOverloadParameters(function, other) {
				return false
			}
		}
	}
	if len(genericNames) != 0 || len(projectionTerms) != 0 {
		return false
	}
	for _, expression := range p.Expressions {
		declaration, ok := p.Declarations.Find(expression.Declaration)
		if !ok {
			return false
		}
		referenceScope, ok := p.Scopes.Find(expression.Scope)
		if !ok {
			return false
		}
		declarationScope, ok := p.Scopes.Find(declaration.Scope)
		if !ok || !moduleOwnsOrigin(p.Modules, declarationScope.Module, declaration.Origin) || (referenceScope.Module != declarationScope.Module && (!declaration.Exported || !moduleImports(p.Modules, referenceScope.Module, declarationScope.Module))) {
			return false
		}
		if !moduleOwnsOrigin(p.Modules, referenceScope.Module, expression.Origin) {
			return false
		}
		if expression.Function.Valid() {
			function, ok := p.Functions.Find(expression.Function)
			if !ok || function.Declaration != expression.Declaration || declaration.Kind != DeclFunction {
				return false
			}
		}
	}
	for _, call := range p.Calls {
		scope, ok := p.Scopes.Find(call.Scope)
		if !ok || !moduleOwnsOrigin(p.Modules, scope.Module, call.Origin) {
			return false
		}
		if call.Callee.Valid() {
			if _, ok := p.Calls.Find(call.Callee); !ok {
				return false
			}
		}
		seenTypes := make(map[TypeID]bool)
		for _, argument := range call.Arguments {
			if !p.validTypeForGenericOwner(argument.Type, 0, seenTypes, false) {
				return false
			}
		}
	}
	for _, declaration := range p.Declarations {
		scope, ok := p.Scopes.Find(declaration.Scope)
		if !ok || !moduleOwnsOrigin(p.Modules, scope.Module, declaration.Origin) {
			return false
		}
		if declaration.OwnerType.Valid() {
			owner, ok := p.Declarations.Find(declaration.OwnerType)
			if !ok || owner.Kind != DeclType || owner.Scope != declaration.Scope {
				return false
			}
		}
	}
	for _, scope := range p.Scopes {
		seenNames := make(map[string]DeclKind, len(scope.Entries))
		for _, entry := range scope.Entries {
			declaration, ok := p.Declarations.Find(entry.Declaration)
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
		scope, ok := p.Scopes.Find(binding.Scope)
		if !ok || !moduleOwnsOrigin(p.Modules, scope.Module, binding.Origin) {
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
	for _, diagnostic := range p.Diagnostics {
		if !diagnostic.Valid() {
			return false
		}
		if diagnostic.CanonicalModule.Valid() {
			module, ok := p.Modules.Find(diagnostic.CanonicalModule)
			declaration, declarationOK := p.Declarations.Find(diagnostic.CanonicalDeclaration)
			declarationScope, scopeOK := p.Scopes.Find(declaration.Scope)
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
	if seen[id] {
		return true
	}
	seen[id] = true
	typ, ok := p.Types.Find(id)
	if !ok {
		return allowOpaque
	}
	if typ.Kind == TypeProjectionTerm || typ.Kind == TypeGenericParameter && (!owner.Valid() || typ.Declaration != owner) {
		return false
	}
	if typ.Element.Valid() && !p.validTypeForGenericOwner(typ.Element, owner, seen, allowOpaque) {
		return false
	}
	for _, element := range typ.Elements {
		if !p.validTypeForGenericOwner(element, owner, seen, allowOpaque) {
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
		if left[i].Type != right[i].Type {
			return false
		}
	}
	return true
}

// Keep the existing identity comparison, but also recognize duplicate generic
// signatures whose parameter terms differ only by declaration-local IDs.
func (p IndexedProgram) sameOverloadParameters(left, right Function) bool {
	if sameParameterTypes(left.Parameters, right.Parameters) {
		return true
	}
	if !left.Generic || !right.Generic || len(left.Parameters) != len(right.Parameters) {
		return false
	}
	seen := make(map[[2]TypeID]bool)
	matchedBinder := false
	var sameTerm func(TypeID, TypeID) bool
	sameTerm = func(a, b TypeID) bool {
		if a == b {
			return true
		}
		pair := [2]TypeID{a, b}
		if seen[pair] {
			return true
		}
		seen[pair] = true
		at, aOK := p.Types.Find(a)
		bt, bOK := p.Types.Find(b)
		if !aOK || !bOK || at.Kind != bt.Kind || at.Kind == TypeNominal {
			return false
		}
		if at.Kind == TypeGenericParameter {
			ordinal := slices.Index(left.GenericParameters, at.Name)
			if at.Declaration != left.Declaration || bt.Declaration != right.Declaration ||
				ordinal < 0 || ordinal != slices.Index(right.GenericParameters, bt.Name) {
				return false
			}
			matchedBinder = true
			return true
		}
		if at.FixedLength != bt.FixedLength || at.Length != bt.Length || at.ErrorPlaceholder != bt.ErrorPlaceholder ||
			len(at.Elements) != len(bt.Elements) || !sameTerm(at.Element, bt.Element) {
			return false
		}
		for i := range at.Elements {
			if !sameTerm(at.Elements[i], bt.Elements[i]) {
				return false
			}
		}
		return true
	}
	for i, parameter := range left.Parameters {
		if !sameTerm(parameter.Type, right.Parameters[i].Type) {
			return false
		}
	}
	return matchedBinder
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

func moduleImportCollides(scopes ScopeTable, module ModuleID, name string) bool {
	for _, scope := range scopes {
		if scope.Module != module || scope.Kind != ScopeModule || !scope.Initial {
			continue
		}
		for _, entry := range scope.Entries {
			if entry.Name == name {
				return true
			}
		}
	}
	return false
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

func scopeParentsAcyclic(scopes ScopeTable) bool {
	for _, start := range scopes {
		seen := make(map[ScopeID]struct{})
		current := start
		for current.Parent.Valid() {
			if _, exists := seen[current.ID]; exists {
				return false
			}
			seen[current.ID] = struct{}{}
			next, ok := scopes.Find(current.Parent)
			if !ok {
				return false
			}
			current = next
		}
	}
	return true
}
