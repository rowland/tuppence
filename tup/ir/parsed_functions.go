package ir

import (
	"strconv"

	"github.com/rowland/tuppence/tup/ast"
)

type pendingFunction struct {
	declaration Declaration
	entry       ScopeEntry
	function    Function
	parameters  []pendingFunctionParameter
	result      *TypeReference
}

type pendingFunctionParameter struct {
	name string
	ref  TypeReference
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
		candidate := pendingFunction{
			declaration: Declaration{ID: nextDecl, Scope: scope, Name: declaration.LHS.Name.Name, Kind: DeclFunction, Origin: origin},
			entry:       ScopeEntry{Name: declaration.LHS.Name.Name, Declaration: nextDecl, Offset: origin.Primary.Start},
			function:    Function{ID: nextFunction, Declaration: nextDecl, Effect: EffectPure, Origin: origin},
		}
		if declaration.Type != nil {
			candidate.function.Effect = EffectPure
			if declaration.Type.HasSideEffects {
				candidate.function.Effect = Effectful
			}
			for index, parameter := range declaration.Type.Parameters {
				name, node := parsedFunctionParameter(parameter, index)
				ref, ok := parsedFunctionTypeReference(node, TypeReferenceID(0x60000000)|TypeReferenceID(nextDecl)<<8|TypeReferenceID(index+1), scope, files)
				if !ok {
					diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "FUNCTION_TYPE_UNSUPPORTED", Message: "function parameters require type references", Origin: parsedFunctionOriginNode(node, files)})
					continue
				}
				candidate.parameters = append(candidate.parameters, pendingFunctionParameter{name: name, ref: ref})
			}
			if declaration.Type.ReturnType != nil {
				ref, ok := parsedFunctionTypeReference(declaration.Type.ReturnType, TypeReferenceID(0x61000000)|TypeReferenceID(nextDecl), scope, files)
				if !ok && !declaration.Type.InferredReturn {
					diagnostics = append(diagnostics, Diagnostic{Severity: SeverityError, Code: "FUNCTION_TYPE_UNSUPPORTED", Message: "function results require type references", Origin: parsedFunctionOriginNode(declaration.Type.ReturnType, files)})
				}
				if ok {
					candidate.result = &ref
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
			references = append(references, parameter.ref)
		}
		if candidate.result != nil {
			references = append(references, *candidate.result)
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
			pending[i].function.Parameters = append(pending[i].function.Parameters, FunctionParameter{Name: parameter.name, Type: resolvedByID[parameter.ref.ID]})
		}
		if pending[i].result != nil {
			pending[i].function.Result = resolvedByID[pending[i].result.ID]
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
	for _, candidate := range files {
		if candidate.Path == node.Pos().Filename {
			file = candidate.ID
			break
		}
	}
	return Origin{Primary: Span{File: file, Start: uint32(node.Pos().Offset), End: uint32(node.End().Offset)}}
}
