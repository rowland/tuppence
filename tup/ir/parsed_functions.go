package ir

import (
	"strconv"
	"unicode"
	"unicode/utf8"

	"github.com/rowland/tuppence/tup/ast"
)

type pendingFunction struct {
	declaration Declaration
	entry       ScopeEntry
	function    Function
	parameters  []pendingFunctionParameter
	result      *pendingFunctionType
}

type pendingFunctionParameter struct {
	name string
	spec pendingFunctionType
}

type pendingFunctionType struct {
	ref        *TypeReference
	structured *pendingFunctionStructured
}

type pendingFunctionStructured struct {
	id               TypeID
	element          TypeReference
	elements         []TypeReference
	kind             TypeKind
	fixed            bool
	length           uint64
	errorPlaceholder bool
	origin           Origin
}

func parsedFunctionGenericParameters(lhs *ast.FunctionDeclarationLHS) []string {
	if lhs == nil || lhs.ParameterTypes == nil {
		return nil
	}
	var parameters []string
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
		parameters = append(parameters, identifier.Name)
	}
	return parameters
}

// CompileParsedModuleFunctionDeclarations installs parsed functions with
// simple type-reference parameter and result signatures.
func CompileParsedModuleFunctionDeclarations(program *IndexedProgram, module *ast.Module, moduleID ModuleID, scope ScopeID, files SourceFileTable, first DeclID) (bool, []Diagnostic) {
	if program == nil || module == nil {
		return false, nil
	}
	var pending []pendingFunction
	var diagnostics []Diagnostic
	nextDecl := first
	nextFunction := nextFunctionID(program.Functions)
	for _, item := range module.TopLevelItems {
		declaration, ok := item.(*ast.FunctionDeclaration)
		if !ok || declaration.LHS == nil || declaration.LHS.Name == nil {
			continue
		}
		origin := parsedFunctionOrigin(item, files)
		genericParameters := parsedFunctionGenericParameters(declaration.LHS)
		candidate := pendingFunction{
			declaration: Declaration{ID: nextDecl, Scope: scope, Name: declaration.LHS.Name.Name, Kind: DeclFunction, Origin: origin},
			entry:       ScopeEntry{Name: declaration.LHS.Name.Name, Declaration: nextDecl, Offset: origin.Primary.Start},
			function:    Function{ID: nextFunction, Declaration: nextDecl, Effect: EffectPure, Origin: origin, Generic: len(genericParameters) != 0, GenericParameters: genericParameters},
		}
		if declaration.Type != nil {
			candidate.function.Effect = EffectPure
			if declaration.Type.HasSideEffects {
				candidate.function.Effect = Effectful
			}
			for index, parameter := range declaration.Type.Parameters {
				name, node := parsedFunctionParameter(parameter, index)
				spec, ok := parsedFunctionTypeSpec(node, TypeID(0x73000000)|TypeID(nextFunction)<<8|TypeID(index+1), TypeReferenceID(0x60000000)|TypeReferenceID(nextDecl)<<8|TypeReferenceID(index+1), scope, files)
				if !ok {
					diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "FUNCTION_TYPE_UNSUPPORTED", Message: "function parameter type is not representable", Origin: parsedFunctionOriginNode(node, files)})
					continue
				}
				candidate.parameters = append(candidate.parameters, pendingFunctionParameter{name: name, spec: spec})
				if spec.structured != nil && spec.structured.kind == TypeAny {
					candidate.function.Any = true
				}
			}
			if declaration.Type.ReturnType != nil {
				spec, ok := parsedFunctionTypeSpec(declaration.Type.ReturnType, TypeID(0x74000000)|TypeID(nextFunction), TypeReferenceID(0x61000000)|TypeReferenceID(nextDecl), scope, files)
				if _, fallible := declaration.Type.ReturnType.(*ast.FallibleType); fallible {
					ok = false
				}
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
		program.Diagnostics = append(program.Diagnostics, diagnostics...)
		return false, diagnostics
	}
	if len(pending) == 0 {
		return true, nil
	}
	var references []TypeReference
	for _, candidate := range pending {
		for _, parameter := range candidate.parameters {
			if parameter.spec.ref != nil {
				references = append(references, *parameter.spec.ref)
			}
			if parameter.spec.structured != nil {
				if len(parameter.spec.structured.elements) > 0 {
					references = append(references, parameter.spec.structured.elements...)
				} else if parameter.spec.structured.element.Valid() {
					references = append(references, parameter.spec.structured.element)
				}
			}
		}
		if candidate.result != nil {
			if candidate.result.ref != nil {
				references = append(references, *candidate.result.ref)
			}
			if candidate.result.structured != nil {
				if len(candidate.result.structured.elements) > 0 {
					references = append(references, candidate.result.structured.elements...)
				} else if candidate.result.structured.element.Valid() {
					references = append(references, candidate.result.structured.element)
				}
			}
		}
	}
	resolved, resolutionDiagnostics := program.ResolveTypeReferences(references)
	if len(resolutionDiagnostics) != 0 {
		program.Diagnostics = append(program.Diagnostics, resolutionDiagnostics...)
		return false, resolutionDiagnostics
	}
	resolvedByID := make(map[TypeReferenceID]TypeID, len(resolved))
	for _, reference := range resolved {
		resolvedByID[reference.Reference.ID] = reference.Type
	}
	for i := range pending {
		for _, parameter := range pending[i].parameters {
			typeID := functionPendingTypeID(parameter.spec, resolvedByID)
			pending[i].function.Parameters = append(pending[i].function.Parameters, FunctionParameter{Name: parameter.name, Type: typeID})
			if parameter.spec.structured != nil {
				program.Types = append(program.Types, materializeFunctionStructured(parameter.spec.structured, resolvedByID))
			}
		}
		if pending[i].result != nil {
			pending[i].function.Result = functionPendingTypeID(*pending[i].result, resolvedByID)
			if pending[i].result.structured != nil {
				program.Types = append(program.Types, materializeFunctionStructured(pending[i].result.structured, resolvedByID))
			}
		}
	}
	for _, candidate := range pending {
		for _, existing := range program.Declarations {
			if existing.ID == candidate.declaration.ID {
				return false, nil
			}
		}
		if _, exists := program.Functions.Find(candidate.function.ID); exists {
			return false, nil
		}
	}
	for i := range program.Scopes {
		if program.Scopes[i].ID != scope {
			continue
		}
		for _, candidate := range pending {
			program.Declarations = append(program.Declarations, candidate.declaration)
			program.Scopes[i].Entries = append(program.Scopes[i].Entries, candidate.entry)
			program.Functions = append(program.Functions, candidate.function)
		}
		program.TypeReferences = append(program.TypeReferences, resolved...)
		return true, nil
	}
	return false, nil
}

func materializeFunctionStructured(structured *pendingFunctionStructured, resolved map[TypeReferenceID]TypeID) Type {
	typ := Type{ID: structured.id, Kind: structured.kind, FixedLength: structured.fixed, Length: structured.length, ErrorPlaceholder: structured.errorPlaceholder, Origin: structured.origin}
	if len(structured.elements) > 0 {
		for _, element := range structured.elements {
			typ.Elements = append(typ.Elements, resolved[element.ID])
		}
	} else {
		typ.Element = resolved[structured.element.ID]
	}
	return typ
}
func functionPendingTypeID(spec pendingFunctionType, resolved map[TypeReferenceID]TypeID) TypeID {
	if spec.ref != nil {
		return resolved[spec.ref.ID]
	}
	if spec.structured != nil {
		return spec.structured.id
	}
	return 0
}

func parsedFunctionTypeSpec(node ast.Node, typeID TypeID, refID TypeReferenceID, scope ScopeID, files SourceFileTable) (pendingFunctionType, bool) {
	if returnType, ok := node.(*ast.ReturnType); ok {
		node = returnType.Type
	}
	if _, ok := node.(*ast.InferredErrorType); ok {
		return pendingFunctionType{structured: &pendingFunctionStructured{id: typeID, kind: TypeUnion, errorPlaceholder: true, origin: parsedFunctionOriginNode(node, files)}}, true
	}

	if ref, ok := parsedFunctionTypeReference(node, refID, scope, files); ok {
		return pendingFunctionType{ref: &ref}, true
	}
	if withError, ok := node.(*ast.UnionWithError); ok {
		return parsedFunctionErrorUnion(withError.Members, withError, typeID, refID, scope, files, true)
	}
	if withError, ok := node.(*ast.UnionDeclarationWithError); ok {
		return parsedFunctionErrorUnion(withError.Members, withError, typeID, refID, scope, files, true)
	}
	if tuple, ok := node.(*ast.TupleType); ok {
		var elements []TypeReference
		for index, member := range tuple.Members {
			var memberNode ast.Node
			switch member := member.(type) {
			case *ast.TupleTypeMember:
				memberNode = member.Type
			case *ast.LabeledTupleTypeMember:
				memberNode = member.Type
			}
			ref, ok := parsedFunctionTypeReference(memberNode, refID+TypeReferenceID(index+1), scope, files)
			if !ok {
				return pendingFunctionType{}, false
			}
			elements = append(elements, ref)
		}
		return pendingFunctionType{structured: &pendingFunctionStructured{id: typeID, elements: elements, kind: TypeTuple, origin: parsedFunctionOriginNode(node, files)}}, true
	}
	if union, ok := node.(*ast.UnionType); ok {
		if len(union.Members) == 0 {
			return pendingFunctionType{structured: &pendingFunctionStructured{id: typeID, kind: TypeAny, origin: parsedFunctionOriginNode(node, files)}}, true
		}
		var elements []TypeReference
		for index, member := range union.Members {
			ref, ok := parsedFunctionTypeReference(member, refID+TypeReferenceID(index+1), scope, files)
			if !ok {
				return pendingFunctionType{}, false
			}
			elements = append(elements, ref)
		}
		return pendingFunctionType{structured: &pendingFunctionStructured{id: typeID, elements: elements, kind: TypeUnion, origin: parsedFunctionOriginNode(node, files)}}, true
	}
	if optional, ok := node.(*ast.NilableType); ok {
		inner, ok := parsedFunctionTypeReference(optional.InnerType, refID^TypeReferenceID(0x01000000), scope, files)
		if !ok {
			return pendingFunctionType{}, false
		}
		return pendingFunctionType{structured: &pendingFunctionStructured{id: typeID, element: inner, kind: TypeNilable, origin: parsedFunctionOriginNode(node, files)}}, true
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
	elementRef, ok := parsedFunctionTypeReference(elementNode, refID^TypeReferenceID(0x01000000), scope, files)
	if !ok {
		return pendingFunctionType{}, false
	}
	return pendingFunctionType{structured: &pendingFunctionStructured{id: typeID, element: elementRef, kind: TypeArray, fixed: fixed, length: length, origin: parsedFunctionOriginNode(node, files)}}, true
}
func parsedFunctionErrorUnion(members interface{}, node ast.Node, typeID TypeID, refID TypeReferenceID, scope ScopeID, files SourceFileTable, errorPlaceholder bool) (pendingFunctionType, bool) {
	var elements []TypeReference
	appendMember := func(member ast.Node, index int) bool {
		ref, ok := parsedFunctionTypeReference(member, refID+TypeReferenceID(index+1), scope, files)
		if !ok {
			return false
		}
		elements = append(elements, ref)
		return true
	}
	switch members := members.(type) {
	case []ast.UnionMemberType:
		for index, member := range members {
			if !appendMember(member, index) {
				return pendingFunctionType{}, false
			}
		}
	case ast.UnionMembers:
		for index, member := range members {
			if member == nil || !appendMember(member.Member, index) {
				return pendingFunctionType{}, false
			}
		}
	default:
		return pendingFunctionType{}, false
	}
	return pendingFunctionType{structured: &pendingFunctionStructured{id: typeID, elements: elements, kind: TypeUnion, errorPlaceholder: errorPlaceholder, origin: parsedFunctionOriginNode(node, files)}}, true
}

func parsedFunctionParameter(parameter ast.FunctionTypeParameter, index int) (string, ast.Node) {
	switch parameter := parameter.(type) {
	case *ast.Parameter:
		return "arg" + strconv.Itoa(index), parameter.Type
	case *ast.LabeledParameter:
		if parameter.Identifier != nil {
			return parameter.Identifier.Name, parameter.Type
		}
		return "arg" + strconv.Itoa(index), parameter.Type
	case *ast.RestParameter:
		return "arg" + strconv.Itoa(index), parameter.Type
	case *ast.LabeledRestParameter:
		if parameter.Identifier != nil && parameter.RestType != nil {
			return parameter.Identifier.Name, parameter.RestType.Type
		}
	}
	return "arg" + strconv.Itoa(index), nil
}

func parsedFunctionTypeReference(node ast.Node, id TypeReferenceID, scope ScopeID, files SourceFileTable) (TypeReference, bool) {
	if node == nil {
		return TypeReference{}, false
	}
	name := node.String()
	switch node.(type) {
	case *ast.TypeReference, *ast.Identifier:
		return TypeReference{ID: id, Scope: scope, Name: name, Origin: parsedFunctionOriginNode(node, files)}, true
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

func parsedFunctionOrigin(item ast.TopLevelItem, files SourceFileTable) Origin {
	if item == nil {
		return Origin{}
	}
	return parsedFunctionOriginNode(item, files)
}

func parsedFunctionOriginNode(node ast.Node, files SourceFileTable) Origin {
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
