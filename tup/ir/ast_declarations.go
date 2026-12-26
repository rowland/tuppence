package ir

import (
	"fmt"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// CollectedTypeDeclarations contains IR declarations and scope entries derived
// from parsed type declarations. Type bodies are resolved separately.
type CollectedTypeDeclarations struct {
	constants        constantIndex
	constructorFloor DeclID // First ID beyond all pre-collected module declarations.
	templates        []pendingTupleTemplate
	boundRejected    *bool // installation-local signal for diagnostic recovery
	syntax           *ast.Module
	Declarations     DeclarationTable
	Entries          []ScopeEntry
	Types            TypeTable
	References       []TypeReference
	Structured       []CollectedStructuredType
	PendingDefaults  []CollectedPendingDefault
	Diagnostics      []Diagnostic
	importRHS        map[TypeReferenceID]collectedTypeImport // Non-nil for an atomic module-import batch.
}

type CollectedPendingDefault struct {
	Declaration    DeclID
	StructuredType TypeID
	Element        int
	Name           string
	Expression     ast.Expression
	Scope          ScopeID
	Origin         Origin
}

func (d CollectedPendingDefault) Valid() bool {
	return d.Declaration.Valid() && d.StructuredType.Valid() && d.Element >= 0 && d.Expression != nil && d.Scope.Valid() && d.Origin.Valid()
}

type collectedTypeImport struct {
	qualifier string
	path      string
}

func (i collectedTypeImport) memberName(name string) string {
	if i.qualifier != "" {
		return i.qualifier + "." + name
	}
	return fmt.Sprintf("import(%q).%s", i.path, name)
}

func (i collectedTypeImport) resolve(p IndexedProgram, from ModuleID, ref TypeReference) (ModuleID, Diagnostic) {
	if i.qualifier != "" {
		return p.qualifiedImportTarget(ref.Scope, i.qualifier), Diagnostic{}
	}
	return p.resolveInlineAliasImport(from, i.path, ref.Origin)
}

// CollectedStructuredType is a structured type whose element references are
// resolved before its semantic Type record is installed.
type CollectedStructuredType struct {
	Truth             TruthMode
	IsError           bool
	ID                TypeID
	Declaration       DeclID
	Kind              TypeKind
	ElementReferences []TypeReferenceID
	ElementTypes      []TypeID
	ElementOrder      []CollectedStructuredElement
	ElementNames      []string
	FixedLength       bool
	Length            uint64
	Origin            Origin
}

// CollectedStructuredElement preserves the source order of a structured type's members.
type CollectedStructuredElement struct {
	Reference TypeReferenceID
	Type      TypeID
}

// stagedInstallationValid requires a complete semantic snapshot for normal
// programs. The direct installer is also used by legacy table-level fixtures
// that intentionally omit module metadata; those fixtures still validate every
// table and generated record, but cannot satisfy IndexedProgram.Valid's
// cross-table module ownership checks until the surrounding builder runs.
func stagedInstallationValid(preexisting, staged IndexedProgram) bool {
	if staged.Valid() {
		return true
	}
	if len(preexisting.Modules) != 0 || len(preexisting.SourceFiles) != 0 {
		return false
	}
	if !staged.Types.Valid() || !staged.Constructors.Valid() || !staged.Scopes.Valid() || !staged.Declarations.Valid() || !staged.Bindings.Valid() || !staged.Functions.Valid() || !staged.Aliases.Valid() || !staged.Expressions.Valid() || !staged.Defaults.Valid() || !staged.Calls.Valid() || !staged.ImportAliases.Valid() {
		return false
	}
	for _, reference := range staged.TypeReferences {
		if !reference.Valid() {
			return false
		}
	}
	return true
}

func fieldDefaultLiteral(expression ast.Expression) (CallArgument, string, bool) {
	switch literal := expression.(type) {
	case *ast.IntegerLiteral:
		if literal != nil {
			sign, _, magnitude, ok := integerLiteralFacts(literal.Value)
			if ok && sign == IntegerLiteralSignPositive {
				return CallArgument{Literal: LiteralInteger, LiteralTemplate: true, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude(magnitude)}, literal.Value, true
			}
		}
	case *ast.FloatLiteral:
		if literal != nil && isFloatLiteralSpelling(literal.Value) {
			return CallArgument{Literal: LiteralFloat, LiteralTemplate: true}, literal.Value, true
		}
	case *ast.StringLiteral:
		if literal != nil {
			decoded, ok := decodeStringLiteral(literal.Value)
			if ok && decoded == literal.StringValue {
				return CallArgument{Literal: LiteralString, LiteralTemplate: true}, literal.Value, true
			}
		}
	}
	return CallArgument{}, "", false
}

func (p *IndexedProgram) InstallCollectedTypeDeclarations(module ModuleID, collected CollectedTypeDeclarations) bool {
	return p.installCollectedTypeDeclarations(module, collected, nil)
}

func (p *IndexedProgram) installCollectedTypeDeclarations(module ModuleID, collected CollectedTypeDeclarations, dependencyErrors map[TypeReferenceID]Diagnostic) bool {
	if p == nil || !module.Valid() {
		return false
	}
	if len(collected.Diagnostics) != 0 {
		p.Diagnostics = append(p.Diagnostics, collected.Diagnostics...)
		return false
	}
	for _, pending := range collected.PendingDefaults {
		if !pending.Valid() {
			return false
		}
	}
	seenPendingDefaults := make(map[struct {
		structuredType TypeID
		element        int
	}]struct{}, len(collected.PendingDefaults))
	for _, pending := range collected.PendingDefaults {
		key := struct {
			structuredType TypeID
			element        int
		}{pending.StructuredType, pending.Element}
		if _, exists := seenPendingDefaults[key]; exists {
			return false
		}
		seenPendingDefaults[key] = struct{}{}
	}
	scopeIndex := -1
	for i := range p.Scopes {
		candidate := &p.Scopes[i]
		if candidate.Module == module && candidate.Kind == ScopeModule && candidate.Initial {
			scopeIndex = i
			break
		}
	}
	if scopeIndex < 0 || len(collected.Declarations) != len(collected.Entries) {
		return false
	}
	scope := &p.Scopes[scopeIndex]
	seenNames := make(map[string]struct{}, len(scope.Entries)+len(collected.Entries))
	for _, entry := range scope.Entries {
		seenNames[entry.Name] = struct{}{}
	}
	for i, declaration := range collected.Declarations {
		entry := collected.Entries[i]
		if declaration.Scope != scope.ID || entry.Declaration != declaration.ID || entry.Name != declaration.Name || declaration.ID == 0 {
			return false
		}
		if _, exists := seenNames[entry.Name]; exists {
			return false
		}
		if _, exists := p.Declarations.Find(declaration.ID); exists {
			return false
		}
		if typ, exists := p.Types.Find(TypeID(declaration.ID)); exists || typ.ID.Valid() {
			return false
		}
		seenNames[entry.Name] = struct{}{}
	}
	resolved, diagnostics := p.resolveCollectedModuleTypes(module, collected, dependencyErrors)
	// Independent unresolved references retain the legacy best-effort policy.
	// A failed same-batch dependency must not publish a broken chain.
	failedDependency := slices.ContainsFunc(diagnostics, func(d Diagnostic) bool {
		return d.Code == "MODULE_TYPE_ALIAS_DEPENDENCY_UNSUPPORTED"
	})
	if len(diagnostics) != 0 && (collected.importRHS != nil || len(collected.Structured) != 0 || failedDependency) {
		p.Diagnostics = append(p.Diagnostics, diagnostics...)
		return false
	}
	resolvedByID := make(map[TypeReferenceID]TypeID, len(resolved))
	for _, reference := range resolved {
		resolvedByID[reference.Reference.ID] = reference.Type
	}
	aliases := make([]TypeAlias, 0, len(resolved)+len(collected.Structured))
	for _, reference := range resolved {
		declaration := DeclID(reference.Reference.ID)
		for _, collectedDeclaration := range collected.Declarations {
			if collectedDeclaration.ID == declaration {
				alias := TypeAlias{Declaration: declaration, Target: reference.Type, Origin: reference.Reference.Origin}
				if reference.Qualifier != "" {
					alias.NamedImportRHS = reference.Reference.ID
				} else if reference.ImportModule.Valid() {
					alias.InlineImportRHS = reference.Reference.ID
				}
				aliases = append(aliases, alias)
				break
			}
		}
	}
	// Resolve defaults against an isolated view of the entire declaration batch.
	// Copy the scope table and its entries so failed installation cannot publish
	// names through shared slice backing arrays.
	defaultView := p.constructorProbe()
	defaultView.Scopes[scopeIndex].Entries = append(slices.Clone(scope.Entries), collected.Entries...)
	defaultView.Declarations = append(slices.Clone(p.Declarations), collected.Declarations...)
	defaultView.Types = append(slices.Clone(p.Types), collected.Types...)
	defaultView.Aliases = append(slices.Clone(p.Aliases), aliases...)
	defaultView.TypeReferences = append(slices.Clone(p.TypeReferences), resolved...)
	structuredTypes := make(TypeTable, 0, len(collected.Structured))
	generatedDeclarations := make(DeclarationTable, 0, len(collected.Structured))
	generatedFunctions := make(FunctionTable, 0, len(collected.Structured))
	generatedEntries := make([]ScopeEntry, 0, len(collected.Structured))
	generatedExpressions := make(ExpressionTable, 0, len(collected.PendingDefaults))
	generatedDefaults := make(DefaultTable, 0, len(collected.PendingDefaults))
	inputs := make(map[ast.Expression]defaultInput)

	seenStructuredIDs := make(map[TypeID]struct{}, len(collected.Structured))
	for _, structured := range collected.Structured {
		if structured.ID == 0 {
			return false
		}
		if _, exists := seenStructuredIDs[structured.ID]; exists {
			return false
		}
		seenStructuredIDs[structured.ID] = struct{}{}
		elements := make([]TypeID, 0, len(structured.ElementOrder))
		if len(structured.ElementOrder) > 0 {
			for memberIndex, member := range structured.ElementOrder {
				if member.Reference != 0 {
					element, ok := resolvedByID[member.Reference]
					if !ok {
						elements = nil
						break
					}
					elements = append(elements, element)
					continue
				}
				if !member.Type.Valid() {
					for _, pending := range collected.PendingDefaults {
						if pending.StructuredType == structured.ID && pending.Element == memberIndex {
							input, issue := collected.constants.resolve(defaultView, pending.Scope, pending.Expression, pending.Origin)
							if issue.Code != "" {
								p.Diagnostics = append(p.Diagnostics, issue)
								return false
							}
							inputs[pending.Expression] = input
							if input.member.ResolvedType.Valid() {
								elements = append(elements, input.member.ResolvedType)
								break
							}
							argument, _, literalOK := input.literal()
							if !literalOK {
								p.Diagnostics = append(p.Diagnostics, Diagnostic{Severity: SeverityError, Code: "TYPE_DEFAULT_PENDING", Message: "field default expression lowering is not yet supported", Origin: pending.Origin})
								return false
							}
							if element, typeOK := defaultView.defaultLiteralType(pending.Scope, argument); typeOK {
								elements = append(elements, element)
								break
							} else {
								message := "integer field default requires a visible Int type"
								if argument.Literal == LiteralFloat {
									message = "float field default requires a visible Float type"
								} else if argument.Literal == LiteralString {
									message = "string field default requires a visible String type"
								}
								p.Diagnostics = append(p.Diagnostics, Diagnostic{Severity: SeverityError, Code: "TYPE_DEFAULT_TYPE_NOT_FOUND", Message: message, Origin: pending.Origin})
								return false
							}
						}
					}
					if len(elements) != memberIndex+1 {
						elements = nil
						break
					}
					continue
				}
				_, ok := p.Types.Find(member.Type)
				if !ok {
					for _, local := range structuredTypes {
						if local.ID == member.Type {
							ok = true
							break
						}
					}
				}
				if !ok {
					elements = nil
					break
				}
				elements = append(elements, member.Type)
			}
		} else {
			for _, referenceID := range structured.ElementReferences {
				element, ok := resolvedByID[referenceID]
				if !ok {
					elements = nil
					break
				}
				elements = append(elements, element)
			}
			for _, element := range structured.ElementTypes {
				_, exists := p.Types.Find(element)
				if !exists {
					for _, local := range structuredTypes {
						if local.ID == element {
							exists = true
							break
						}
					}
				}
				if !exists {
					elements = nil
					break
				}
				elements = append(elements, element)
			}
		}
		expected := len(structured.ElementOrder)
		if expected == 0 {
			expected = len(structured.ElementReferences) + len(structured.ElementTypes)
		}
		if len(elements) != expected || (expected == 0 && structured.Kind != TypeTuple) {
			return false
		}
		typ := Type{Truth: structured.Truth, IsError: structured.IsError, ID: structured.ID, Kind: structured.Kind, FixedLength: structured.FixedLength, Length: structured.Length, Origin: structured.Origin}
		if structured.ElementNames != nil {
			if structured.Kind != TypeTuple || !validTupleElementNames(structured.ElementNames, len(elements)) {
				return false
			}
			typ.ElementNames = append([]string(nil), structured.ElementNames...)
		}
		if structured.Kind == TypeArray {
			typ.Element = elements[0]
		} else {
			typ.Elements = elements
		}
		structuredTypes = append(structuredTypes, typ)
		if structured.ID == TypeID(structured.Declaration) {
			aliases = append(aliases, TypeAlias{Declaration: structured.Declaration, Target: structured.ID, Origin: structured.Origin})
		}
	}
	for _, pending := range collected.PendingDefaults {
		if pending.StructuredType == 0 {
			return false
		}
		structuredIndex := slices.IndexFunc(structuredTypes, func(typ Type) bool { return typ.ID == pending.StructuredType })
		if structuredIndex < 0 {
			return false
		}
		structured := structuredTypes[structuredIndex]
		collectedIndex := slices.IndexFunc(collected.Structured, func(candidate CollectedStructuredType) bool { return candidate.ID == pending.StructuredType })
		if collectedIndex < 0 || pending.Declaration != collected.Structured[collectedIndex].Declaration || pending.Element < 0 || pending.Element >= len(structured.Elements) {
			return false
		}
		if structured.ElementNames == nil {
			if pending.Name != "" {
				return false
			}
		} else if pending.Element >= len(structured.ElementNames) || pending.Name != structured.ElementNames[pending.Element] {
			return false
		}
		if structuredIndex < 0 || structuredTypes[structuredIndex].Kind != TypeTuple || pending.Element >= len(structuredTypes[structuredIndex].Elements) {
			return false
		}
		if structuredTypes[structuredIndex].ElementDefaults == nil {
			structuredTypes[structuredIndex].ElementDefaults = make([]DefaultID, len(structuredTypes[structuredIndex].Elements))
		}
		nextExpr := nextExpressionID(append(slices.Clone(p.Expressions), generatedExpressions...))
		nextDefault := nextDefaultID(append(slices.Clone(p.Defaults), generatedDefaults...))
		var expression ReferenceExpr
		input, resolved := inputs[pending.Expression]
		if !resolved {
			return false
		}
		if input.member.ResolvedType.Valid() {
			expression = input.member
			if expression.ResolvedType != structured.Elements[pending.Element] || expression.Scope != pending.Scope || expression.Origin.Primary != pending.Origin.Primary {
				return false
			}
			expression.ID = nextExpr
		} else {
			argument, literalText, ok := input.literal()
			if !ok {
				p.Diagnostics = append(p.Diagnostics, Diagnostic{Severity: SeverityError, Code: "TYPE_DEFAULT_PENDING", Message: "field default expression lowering is not yet supported", Origin: pending.Origin})
				return false
			}
			call := CallExpr{ID: ExprID(1), Scope: pending.Scope, Name: "new", Arguments: []CallArgument{argument}, Origin: pending.Origin}
			defaultType, ok := defaultView.defaultLiteralType(pending.Scope, argument)
			if !ok {
				message := "integer field default requires a visible Int type"
				if argument.Literal == LiteralFloat {
					message = "float field default requires a visible Float type"
				} else if argument.Literal == LiteralString {
					message = "string field default requires a visible String type"
				}
				p.Diagnostics = append(p.Diagnostics, Diagnostic{Severity: SeverityError, Code: "TYPE_DEFAULT_TYPE_NOT_FOUND", Message: message, Origin: pending.Origin})
				return false
			}
			if structured.Elements[pending.Element] != defaultType {
				return false
			}
			defaultView.ensureStorageConstructorFrom(defaultType, collected.constructorFloor)
			constructor, ok := defaultView.defaultLiteralConstructor(call, argument, defaultType)
			if !ok {
				if argument.Literal == LiteralInteger {
					typ, _ := defaultView.Types.Find(defaultType)
					storage := typ.Representation
					if _, numeric := SelectLiteralStorage(LiteralInteger, []StorageKind{storage}); numeric && !argument.LiteralApplicability.Allows(argument.LiteralNegated, storage) {
						p.Diagnostics = append(p.Diagnostics, Diagnostic{Severity: SeverityError, Code: "TYPE_DEFAULT_OUT_OF_RANGE", Message: fmt.Sprintf("field default %s does not fit %s (%s)", literalText, typ.Name, storage.ScalarName()), Origin: pending.Origin})
						return false
					}
				}
				message := "configured integer field default constructor is unavailable"
				if argument.Literal == LiteralFloat {
					message = "configured float field default constructor is unavailable"
				} else if argument.Literal == LiteralString {
					message = "string field default constructor is unavailable"
				}
				p.Diagnostics = append(p.Diagnostics, Diagnostic{Severity: SeverityError, Code: "TYPE_DEFAULT_CONSTRUCTOR_UNAVAILABLE", Message: message, Origin: pending.Origin})
				return false
			}
			expression = ReferenceExpr{constant: input.source, ID: nextExpr, Scope: pending.Scope, Literal: argument.Literal, LiteralText: literalText, LiteralNegated: argument.LiteralNegated, LiteralTemplate: true, InsertedDefault: true, LiteralApplicability: argument.LiteralApplicability, ResolvedType: defaultType, Constructor: constructor, Adaptation: AdaptLiteral, Origin: pending.Origin}
			if argument.Literal == LiteralString {
				expression.LiteralValue, _ = decodeStringLiteral(literalText)
			}
		}
		generatedExpressions = append(generatedExpressions, expression)
		generatedDefaults = append(generatedDefaults, defaultRecord(nextDefault, expression))
		structuredTypes[structuredIndex].ElementDefaults[pending.Element] = nextDefault
	}
	// Reserve IDs after the whole collected batch. The batch's declarations are
	// not installed yet, but generated constructors must not take identities
	// that the batch already owns.
	nextConstructorDeclaration := max(collected.constructorFloor, nextDeclarationID(defaultView.Declarations))
	nextConstructorFunction := nextFunctionID(defaultView.Functions)
	for i := range structuredTypes {
		isDeclaredTuple := slices.ContainsFunc(collected.Structured, func(structured CollectedStructuredType) bool {
			return structured.ID == structuredTypes[i].ID && structured.Kind == TypeTuple && structured.ID == TypeID(structured.Declaration)
		})
		if !isDeclaredTuple || structuredTypes[i].Kind != TypeTuple {
			continue
		}
		if structuredTypes[i].ElementDefaults == nil {
			structuredTypes[i].ElementDefaults = make([]DefaultID, len(structuredTypes[i].Elements))
		}
		constructorDeclaration := nextConstructorDeclaration
		for constructorDeclaration == structuredTypes[i].Declaration || slices.ContainsFunc(collected.Declarations, func(declaration Declaration) bool { return declaration.ID == constructorDeclaration }) || slices.ContainsFunc(generatedDeclarations, func(declaration Declaration) bool { return declaration.ID == constructorDeclaration }) {
			constructorDeclaration++
		}
		constructorFunction := nextConstructorFunction
		nextConstructorDeclaration = constructorDeclaration + 1
		nextConstructorFunction = constructorFunction + 1
		parameters := make([]FunctionParameter, len(structuredTypes[i].Elements))
		var defaultSpans []Span
		for element, elementType := range structuredTypes[i].Elements {
			name := ""
			if structuredTypes[i].ElementNames != nil {
				name = structuredTypes[i].ElementNames[element]
			}
			parameters[element] = FunctionParameter{Name: name, Type: elementType, Default: structuredTypes[i].ElementDefaults[element]}
			if id := parameters[element].Default; id.Valid() {
				if defaultSpans == nil {
					defaultSpans = make([]Span, len(parameters))
				}
				value, ok := generatedDefaults.Find(id)
				if !ok {
					return false
				}
				defaultSpans[element] = value.Origin.Primary
			}
		}
		structuredTypes[i].DefaultConstructor = constructorDeclaration
		generatedDeclarations = append(generatedDeclarations, Declaration{ID: constructorDeclaration, Scope: scope.ID, Name: "new", Kind: DeclFunction, OwnerType: DeclID(structuredTypes[i].ID), Origin: structuredTypes[i].Origin})
		generatedFunctions = append(generatedFunctions, Function{ID: constructorFunction, Declaration: constructorDeclaration, Parameters: parameters, defaultSpans: defaultSpans, Result: structuredTypes[i].ID, Effect: EffectPure, GeneratedConstructor: true, Origin: structuredTypes[i].Origin})
		generatedEntries = append(generatedEntries, ScopeEntry{Name: "new", Declaration: constructorDeclaration})
	}
	for _, typ := range collected.Types {
		if typ.Declaration == 0 || typ.HomeModule != module || !typ.Valid() {
			return false
		}
	}
	for _, typ := range structuredTypes {
		if _, exists := p.Types.Find(typ.ID); exists {
			return false
		}
	}
	for _, typ := range structuredTypes {
		if !typ.Valid() {
			return false
		}
	}

	// Validate the complete resulting snapshot before exposing any part of the
	// batch. This applies equally to ordinary and import-RHS declarations.
	staged := defaultView
	staged.Aliases = append(slices.Clone(p.Aliases), aliases...)
	staged.Scopes[scopeIndex].Entries = append(staged.Scopes[scopeIndex].Entries, generatedEntries...)
	staged.Declarations = append(staged.Declarations, generatedDeclarations...)
	staged.Functions = append(staged.Functions, generatedFunctions...)
	staged.Expressions = append(slices.Clone(p.Expressions), generatedExpressions...)
	staged.Defaults = append(slices.Clone(p.Defaults), generatedDefaults...)
	staged.Types = append(staged.Types, structuredTypes...)
	if ds := staged.installTupleTemplates(collected, scope); len(ds) != 0 {
		p.Diagnostics = append(p.Diagnostics, ds...)
		return false
	}
	staged.Diagnostics = append(slices.Clone(p.Diagnostics), diagnostics...)
	if !stagedInstallationValid(*p, staged) {
		return false
	}
	if len(diagnostics) != 0 && collected.importRHS != nil {
		p.Diagnostics = append(p.Diagnostics, diagnostics...)
		return false
	}
	*p = staged
	return true
}

func (p IndexedProgram) resolveCollectedModuleTypes(module ModuleID, collected CollectedTypeDeclarations, dependencyErrors map[TypeReferenceID]Diagnostic) ([]ResolvedTypeReference, []Diagnostic) {
	if collected.importRHS == nil && len(dependencyErrors) == 0 {
		return p.resolveUnqualifiedModuleBatch(collected, nil, nil, nil)
	}
	var resolved []ResolvedTypeReference
	diagnosticsByReference := make(map[TypeReferenceID][]Diagnostic)
	for _, ref := range collected.References {
		if diagnostic, blocked := dependencyErrors[ref.ID]; blocked {
			diagnosticsByReference[ref.ID] = append(diagnosticsByReference[ref.ID], diagnostic)
			continue
		}
		imported, ok := collected.importRHS[ref.ID]
		if !ok {
			continue
		}
		provider, diagnostic := imported.resolve(p, module, ref)
		if diagnostic.Code != "" {
			diagnosticsByReference[ref.ID] = append(diagnosticsByReference[ref.ID], diagnostic)
			continue
		}
		name := imported.memberName(ref.Name)
		id, ok, diagnostic := resolveTypeCandidates(p.findExportedModuleTypeCandidates(provider, ref.Name), name, ref.Origin)
		rhs := ResolvedTypeReference{Reference: ref, Type: id, Qualifier: imported.qualifier}
		if imported.qualifier == "" {
			rhs.ImportPath, rhs.ImportModule = imported.path, provider
		}
		if !ok {
			diagnostic.ImportPath = rhs.ImportPath
			diagnosticsByReference[ref.ID] = append(diagnosticsByReference[ref.ID], diagnostic)
		} else if typ, found := p.Types.Find(id); !found || !p.moduleAliasTargetSupported(rhs, typ) {
			kind := "a nominal type"
			if rhs.ImportModule.Valid() {
				kind = "a nominal type or a declared tuple"
			}
			diagnosticsByReference[ref.ID] = append(diagnosticsByReference[ref.ID], Diagnostic{Severity: SeverityError, Code: "MODULE_TYPE_ALIAS_TARGET_UNSUPPORTED",
				Message: fmt.Sprintf("module type alias target %q must resolve to %s", name, kind), Origin: ref.Origin, ImportPath: rhs.ImportPath})
		} else {
			resolved = append(resolved, rhs)
		}
	}
	seed := make(map[TypeReferenceID]ResolvedTypeReference, len(resolved))
	for _, ref := range resolved {
		seed[ref.Reference.ID] = ref
	}
	more, _ := p.resolveUnqualifiedModuleBatch(collected, seed, dependencyErrors, diagnosticsByReference)
	var diagnostics []Diagnostic
	for _, ref := range collected.References {
		diagnostics = append(diagnostics, diagnosticsByReference[ref.ID]...)
	}
	return append(resolved, more...), diagnostics
}

// resolveUnqualifiedModuleBatch follows only direct aliases in this batch. A
// collected name shadows outer scopes even when its body cannot be resolved.
func (p IndexedProgram) resolveUnqualifiedModuleBatch(collected CollectedTypeDeclarations, seed map[TypeReferenceID]ResolvedTypeReference, blocked map[TypeReferenceID]Diagnostic, byReference map[TypeReferenceID][]Diagnostic) ([]ResolvedTypeReference, []Diagnostic) {
	byName := make(map[string]DeclID)
	refs := make(map[TypeReferenceID]TypeReference)
	for _, decl := range collected.Declarations {
		byName[decl.Name] = decl.ID
	}
	for _, ref := range collected.References {
		refs[ref.ID] = ref
	}
	state := make(map[TypeReferenceID]uint8)
	results := make(map[TypeReferenceID]ResolvedTypeReference)
	var resolve func(TypeReference) (ResolvedTypeReference, bool)
	resolve = func(ref TypeReference) (ResolvedTypeReference, bool) {
		if result, ok := seed[ref.ID]; ok {
			return result, true
		}
		if _, ok := collected.importRHS[ref.ID]; ok {
			return ResolvedTypeReference{}, false
		}
		if _, ok := blocked[ref.ID]; ok {
			return ResolvedTypeReference{}, false
		}
		if state[ref.ID] == 1 {
			return ResolvedTypeReference{}, false
		}
		if state[ref.ID] == 2 {
			result, ok := results[ref.ID]
			return result, ok
		}
		state[ref.ID] = 1
		var result ResolvedTypeReference
		var ok bool
		if decl, exists := byName[ref.Name]; exists {
			if typ, found := collected.Types.Find(TypeID(decl)); found && typ.Declaration == decl {
				result, ok = ResolvedTypeReference{Reference: ref, Type: typ.ID}, true
			} else if dependency, found := refs[TypeReferenceID(decl)]; found {
				if target, found := resolve(dependency); found {
					result, ok = ResolvedTypeReference{Reference: ref, Type: target.Type}, true
				}
			} else {
				for _, structured := range collected.Structured {
					if structured.Declaration == decl && structured.ID == TypeID(decl) {
						result, ok = ResolvedTypeReference{Reference: ref, Type: structured.ID}, true
						break
					}
				}
			}
		} else {
			resolved, _ := p.ResolveTypeReferences([]TypeReference{ref})
			if len(resolved) == 1 {
				result, ok = resolved[0], true
			}
		}
		state[ref.ID] = 2
		if ok {
			results[ref.ID] = result
		}
		return result, ok
	}
	var resolved []ResolvedTypeReference
	var diagnostics []Diagnostic
	for _, ref := range collected.References {
		if _, ok := collected.importRHS[ref.ID]; ok {
			continue
		}
		if _, ok := blocked[ref.ID]; ok {
			continue
		}
		if result, ok := resolve(ref); ok {
			resolved = append(resolved, result)
			continue
		}
		before := len(diagnostics)
		if _, shadowed := byName[ref.Name]; shadowed {
			diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "MODULE_TYPE_ALIAS_DEPENDENCY_UNSUPPORTED", Message: fmt.Sprintf("reference to %q within the same module type batch is cyclic or unsupported", ref.Name), Origin: ref.Origin})
		} else {
			_, errors := p.ResolveTypeReferences([]TypeReference{ref})
			diagnostics = append(diagnostics, errors...)
		}
		if byReference != nil {
			byReference[ref.ID] = append(byReference[ref.ID], diagnostics[before:]...)
		}
	}
	return resolved, diagnostics
}

func parsedTupleElementNames(tuple *ast.TupleType) []string {
	var names []string
	for i, member := range tuple.Members {
		if labeled, ok := member.(*ast.LabeledTupleTypeMember); ok && labeled != nil && labeled.Identifier != nil {
			if names == nil {
				names = make([]string, len(tuple.Members))
			}
			names[i] = labeled.Identifier.Name
		}
	}
	return names
}

// CollectTypeDeclarations converts parsed type declaration names into semantic
// declarations without interpreting their right-hand-side type bodies.
func CollectTypeDeclarations(module ModuleID, scope ScopeID, file FileID, first DeclID, declarations []*ast.TypeDeclaration) CollectedTypeDeclarations {
	return collectTypeDeclarations(module, scope, file, first, declarations, nil, true)
}

func collectTypeDeclarations(module ModuleID, scope ScopeID, file FileID, first DeclID, declarations []*ast.TypeDeclaration, exported map[*ast.TypeDeclaration]bool, internalVisible bool) CollectedTypeDeclarations {
	result := CollectedTypeDeclarations{}
	contracts := contractNames(declarations)
	next := uint32(first)
	nextType := TypeID(0x71000000)
	nextReference := TypeReferenceID(0x72000000)
	addReference := func(id TypeReferenceID, reference *ast.TypeReference) {
		result.References = append(result.References, NewTypeReferenceFromAST(id, scope, file, reference))
	}
	structuredFields := func(elements []CollectedStructuredElement) ([]TypeReferenceID, []TypeID) {
		references := make([]TypeReferenceID, 0, len(elements))
		types := make([]TypeID, 0, len(elements))
		for _, element := range elements {
			if element.Reference != 0 {
				references = append(references, element.Reference)
			} else {
				types = append(types, element.Type)
			}
		}
		return references, types
	}
	refID := func(kind TypeKind, depth, index int, declaration DeclID) TypeReferenceID {
		if depth == 0 {
			if kind == TypeArray {
				return TypeReferenceID(0x80000000) | TypeReferenceID(declaration)
			}
			if kind == TypeUnion {
				return TypeReferenceID(0x20000000) | TypeReferenceID(declaration)<<8 | TypeReferenceID(index+1)
			}
			if kind == TypeTuple {
				return TypeReferenceID(0x40000000) | TypeReferenceID(declaration)<<8 | TypeReferenceID(index+1)
			}
		}
		if depth == 1 {
			if kind == TypeTuple {
				return TypeReferenceID(0x53000000) | TypeReferenceID(declaration)<<8 | TypeReferenceID(index+1)
			}
			if kind == TypeUnion || kind == TypeArray {
				return TypeReferenceID(0x51000000) | TypeReferenceID(declaration)<<8 | TypeReferenceID(index+1)
			}
		}
		id := nextReference
		nextReference++
		return id
	}
	typeID := func(kind TypeKind, depth, index int, declaration DeclID) TypeID {
		if depth == 0 {
			if kind == TypeArray {
				return TypeID(0x50000000) | TypeID(declaration)<<8 | TypeID(index+1)
			}
			if kind == TypeTuple {
				return TypeID(0x60000000) | TypeID(declaration)<<8 | TypeID(index+1)
			}
		}
		if depth == 1 {
			if kind == TypeTuple {
				return TypeID(0x52000000) | TypeID(declaration)<<8 | TypeID(index+1)
			}
			if kind == TypeUnion {
				return TypeID(0x54000000) | TypeID(declaration)<<8 | TypeID(index+1)
			}
			if kind == TypeArray {
				return TypeID(0x60000000) | TypeID(declaration)<<8 | TypeID(index+1)
			}
		}
		id := nextType
		nextType++
		return id
	}
	var collect func(interface{}, TypeKind, int, int, DeclID, Origin) (CollectedStructuredElement, bool)
	collect = func(node interface{}, parent TypeKind, depth, index int, declaration DeclID, origin Origin) (CollectedStructuredElement, bool) {
		if astNode, ok := node.(ast.Node); ok && astNode != nil {
			pos, end := astNode.Pos(), astNode.End()
			origin = Origin{Primary: Span{File: file, Start: uint32(pos.Offset), End: uint32(end.Offset)}}
		}
		if reference, ok := node.(*ast.TypeReference); ok && reference != nil {
			id := refID(parent, depth, index, declaration)
			addReference(id, reference)
			return CollectedStructuredElement{Reference: id}, true
		}
		if tuple, ok := node.(*ast.TupleType); ok && tuple != nil {
			names := parsedTupleElementNames(tuple)
			if invalid := invalidTupleElementName(names); invalid >= 0 {
				label := tuple.Members[invalid].(*ast.LabeledTupleTypeMember).Identifier
				labelOrigin := Origin{Primary: Span{File: file, Start: uint32(label.StartOffset), End: uint32(label.StartOffset + label.Length)}}
				result.Diagnostics = append(result.Diagnostics, Diagnostic{Severity: SeverityError, Code: "TUPLE_FIELD_NAMES_INVALID", Message: "tuple field names must be valid and unique", Origin: labelOrigin})
				return CollectedStructuredElement{}, false
			}
			id := typeID(parent, depth, index, declaration)
			elements := make([]CollectedStructuredElement, 0, len(tuple.Members))
			for i, member := range tuple.Members {
				var memberType ast.FunctionTypeParameterType
				var memberDefault ast.Expression
				var memberName string
				switch member := member.(type) {
				case *ast.TupleTypeMember:
					memberType = member.Type
					memberDefault = member.Default
					if name, ok := memberType.(*ast.ScopedIdentifier); ok && memberDefault == nil {
						memberDefault = name
					}
				case *ast.LabeledTupleTypeMember:
					memberType = member.Type
					memberDefault = member.Default
					if member.Identifier != nil {
						memberName = member.Identifier.Name
					}
				}
				if id, ok := memberType.(*ast.Identifier); ok && memberDefault == nil {
					memberDefault = id
				}
				if memberDefault != nil {
					memberOrigin := origin
					if memberDefault.Pos().Filename != "" {
						memberOrigin = Origin{Primary: Span{File: file, Start: uint32(memberDefault.Pos().Offset), End: uint32(memberDefault.End().Offset)}}
					}
					result.PendingDefaults = append(result.PendingDefaults, CollectedPendingDefault{Declaration: declaration, StructuredType: id, Element: i, Name: memberName, Expression: memberDefault, Scope: scope, Origin: memberOrigin})
					elements = append(elements, CollectedStructuredElement{})
					continue
				}
				element, ok := collect(memberType, TypeTuple, depth+1, i, declaration, origin)
				if !ok {
					return CollectedStructuredElement{}, false
				}
				elements = append(elements, element)
			}
			references, types := structuredFields(elements)
			result.Structured = append(result.Structured, CollectedStructuredType{ID: id, Declaration: declaration, Kind: TypeTuple, ElementReferences: references, ElementTypes: types, ElementOrder: elements, ElementNames: names, Origin: origin})
			return CollectedStructuredElement{Type: id}, true
		}
		if union, ok := node.(*ast.UnionType); ok && union != nil {
			if len(union.Members) == 0 {
				result.Diagnostics = append(result.Diagnostics, Diagnostic{Severity: SeverityError, Code: "TYPE_BODY_INVALID", Message: "union declarations require at least one member", Origin: origin})
				return CollectedStructuredElement{}, false
			}
			id := typeID(parent, depth, index, declaration)
			elements := make([]CollectedStructuredElement, 0, len(union.Members))
			for i, member := range union.Members {
				element, ok := collect(member, TypeUnion, depth+1, i, declaration, origin)
				if !ok {
					return CollectedStructuredElement{}, false
				}
				elements = append(elements, element)
			}
			references, types := structuredFields(elements)
			result.Structured = append(result.Structured, CollectedStructuredType{ID: id, Declaration: declaration, Kind: TypeUnion, ElementReferences: references, ElementTypes: types, ElementOrder: elements, Origin: origin})
			return CollectedStructuredElement{Type: id}, true
		}
		var arrayElement ast.ArrayElementType
		fixed := false
		length := uint64(0)
		if array, ok := node.(*ast.DynamicArrayType); ok && array != nil {
			arrayElement = array.ElementType
		} else if array, ok := node.(*ast.FixedSizeArrayType); ok && array != nil {
			arrayElement = array.ElementType
			size, ok := array.Size.(*ast.IntegerLiteral)
			if !ok || size == nil || size.IntegerValue < 0 {
				result.Diagnostics = append(result.Diagnostics, Diagnostic{Severity: SeverityError, Code: "TYPE_BODY_INVALID", Message: "fixed array requires a non-negative integer size", Origin: origin})
				return CollectedStructuredElement{}, false
			}
			fixed = true
			length = uint64(size.IntegerValue)
		} else {
			result.Diagnostics = append(result.Diagnostics, Diagnostic{Severity: SeverityError, Code: "TYPE_BODY_UNSUPPORTED", Message: "structured type members must be type references, tuples, unions, or arrays", Origin: origin})
			return CollectedStructuredElement{}, false
		}
		id := typeID(parent, depth, index, declaration)
		element, ok := collect(arrayElement, TypeArray, depth+1, 0, declaration, origin)
		if !ok {
			return CollectedStructuredElement{}, false
		}
		references, types := structuredFields([]CollectedStructuredElement{element})
		result.Structured = append(result.Structured, CollectedStructuredType{ID: id, Declaration: declaration, Kind: TypeArray, ElementReferences: references, ElementTypes: types, ElementOrder: []CollectedStructuredElement{element}, FixedLength: fixed, Length: length, Origin: origin})
		return CollectedStructuredElement{Type: id}, true
	}
	for _, declaration := range declarations {
		if declaration == nil || declaration.LHS == nil || declaration.LHS.Name == nil {
			continue
		}
		if contracts[declaration.LHS.Name.Name] {
			continue // Contract selectors are handled separately from ordinary types.
		}
		next++
		irDeclaration, entry := parsedTypeDeclarationIdentity(declaration, scope, file, DeclID(next))
		origin := irDeclaration.Origin
		truth, err := declaredTruth(declaration)
		if err != nil {
			result.Diagnostics = append(result.Diagnostics, Diagnostic{Severity: SeverityError, Code: "INVALID_TRUTH_ANNOTATION", Message: err.Error(), Origin: origin})
			continue
		}
		result.Declarations = append(result.Declarations, irDeclaration)
		result.Entries = append(result.Entries, entry)
		if reference, ok := declaration.RHS.(*ast.TypeReference); ok && reference != nil {
			id := TypeReferenceID(irDeclaration.ID)
			if len(reference.Identifiers) == 0 {
				addReference(id, reference)
				if end := uint32(reference.StartOffset + reference.Length); end > result.Declarations[len(result.Declarations)-1].Origin.Primary.End {
					result.Declarations[len(result.Declarations)-1].Origin.Primary.End = end
				}
				continue
			}
			if result.importRHS == nil {
				result.importRHS = make(map[TypeReferenceID]collectedTypeImport)
			}
			if len(reference.Identifiers) != 1 || reference.Identifiers[0] == nil || reference.Identifiers[0].Name == "" || reference.TypeIdentifier == nil || declaration.LHS.TypeParameters != nil {
				origin = Origin{Primary: Span{File: file, Start: uint32(reference.StartOffset), End: uint32(reference.StartOffset + reference.Length)}}
				result.Diagnostics = append(result.Diagnostics, Diagnostic{Severity: SeverityError, Code: "TYPE_BODY_UNSUPPORTED",
					Message: "a qualified module type alias requires a single named import and no type parameters", Origin: origin})
				continue
			}
			ref := NewTypeReferenceFromAST(id, scope, file, reference)
			ref.Name = reference.TypeIdentifier.Name
			result.importRHS[id] = collectedTypeImport{qualifier: reference.Identifiers[0].Name}
			result.References = append(result.References, ref)
			result.Declarations[len(result.Declarations)-1].Origin.Primary.End = ref.Origin.Primary.End
			continue
		}
		var root interface{}
		var kind TypeKind
		switch rhs := declaration.RHS.(type) {
		case *ast.EnumDeclaration:
			if declaration.LHS.TypeParameters != nil {
				result.Diagnostics = append(result.Diagnostics, Diagnostic{Severity: SeverityError, Code: "TYPE_BODY_UNSUPPORTED", Message: "parameterized enums are not supported", Origin: origin})
				continue
			}
			members, issue := collectEnum(rhs, file, origin)
			if issue.Code != "" {
				result.Diagnostics = append(result.Diagnostics, issue)
				continue
			}
			result.Types = append(result.Types, Type{ID: TypeID(irDeclaration.ID), Kind: TypeNominal, Name: irDeclaration.Name, Declaration: irDeclaration.ID, HomeModule: module, Truth: truth, Origin: origin, Members: members})
			continue
		case *ast.InlineImportTypeReference:
			if rhs != nil {
				origin.Primary.Start = uint32(rhs.Pos().Offset)
				origin.Primary.End = uint32(rhs.End().Offset)
			}
			if exported[declaration] || declaration.LHS.TypeParameters != nil || rhs == nil || rhs.Import == nil || rhs.Import.Path == nil || rhs.Member == nil {
				result.Diagnostics = append(result.Diagnostics, Diagnostic{Severity: SeverityError, Code: "INLINE_IMPORT_TYPE_ALIAS_UNSUPPORTED",
					Message: "a module inline import type alias requires a plain, unparameterized type assignment", Origin: origin})
				continue
			}
			if result.importRHS == nil {
				result.importRHS = make(map[TypeReferenceID]collectedTypeImport)
			}
			id := TypeReferenceID(irDeclaration.ID)
			result.importRHS[id] = collectedTypeImport{path: rhs.Import.Path.StringValue}
			result.References = append(result.References, TypeReference{ID: id, Scope: scope, Name: rhs.Member.Name, Origin: origin})
			result.Declarations[len(result.Declarations)-1].Origin.Primary.End = origin.Primary.End
			continue
		case *ast.DynamicArrayType:
			root, kind = rhs, TypeArray
		case *ast.FixedSizeArrayType:
			root, kind = rhs, TypeArray
		case *ast.UnionType:
			root, kind = rhs, TypeUnion
		case *ast.ErrorTuple:
			if rhs != nil && rhs.TupleType != nil {
				root, kind = rhs.TupleType, TypeTuple
			}
		case *ast.TypeTuple:
			if rhs != nil && rhs.TupleType != nil {
				if declaration.LHS.TypeParameters != nil {
					result.Types = append(result.Types, Type{ID: TypeID(irDeclaration.ID), Kind: TypeNominal, Name: irDeclaration.Name, Declaration: irDeclaration.ID, HomeModule: module, Truth: truth, Origin: origin})
					result.templates = append(result.templates, pendingTupleTemplate{TypeID(irDeclaration.ID), declaration})
					continue
				}
				if storage := scalarWrapper(rhs.TupleType); internalVisible && storage != 0 && declaration.LHS.TypeParameters == nil {
					result.Types = append(result.Types, Type{ID: TypeID(irDeclaration.ID), Kind: TypeNominal, Name: irDeclaration.Name, Declaration: irDeclaration.ID, HomeModule: module, Representation: storage, Truth: truth, Origin: origin})
					continue
				}
				root, kind = rhs.TupleType, TypeTuple
			}
		}
		if root == nil {
			result.Diagnostics = append(result.Diagnostics, Diagnostic{Severity: SeverityError, Code: "TYPE_BODY_UNSUPPORTED", Message: "structured type declaration bodies are not yet supported", Origin: origin})
			continue
		}
		_, ok := collect(root, kind, -1, 0, irDeclaration.ID, origin)
		if !ok {
			continue
		}
		rootType := &result.Structured[len(result.Structured)-1]
		if rootType.Declaration == irDeclaration.ID && rootType.Kind == kind {
			rootType.Truth = truth
			_, rootType.IsError = declaration.RHS.(*ast.ErrorTuple)
			oldID := rootType.ID
			rootType.ID = TypeID(irDeclaration.ID)
			for i := range result.PendingDefaults {
				if result.PendingDefaults[i].Declaration == irDeclaration.ID && result.PendingDefaults[i].StructuredType == oldID {
					result.PendingDefaults[i].StructuredType = rootType.ID
				}
			}
			if rootType.Origin.Primary.End > origin.Primary.End {
				result.Declarations[len(result.Declarations)-1].Origin.Primary.End = rootType.Origin.Primary.End
			}
		}
	}
	return result
}

func parsedTypeDeclarationIdentity(declaration *ast.TypeDeclaration, scope ScopeID, file FileID, id DeclID) (Declaration, ScopeEntry) {
	name := declaration.LHS.Name
	origin := Origin{Primary: Span{File: file, Start: uint32(name.StartOffset), End: uint32(name.StartOffset + name.Length)}}
	switch declaration.RHS.(type) {
	case *ast.TypeTuple, *ast.ErrorTuple, *ast.TypeReference, *ast.EnumDeclaration:
		if declaration.Source != nil {
			origin.Primary.End = uint32(declaration.End().Offset)
		}
	}
	return Declaration{ID: id, Scope: scope, Name: name.String(), Kind: DeclType, Origin: origin}, ScopeEntry{Name: name.String(), Declaration: id}
}
