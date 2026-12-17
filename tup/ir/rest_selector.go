package ir

import "github.com/rowland/tuppence/tup/ast"

// Only a callable selector may follow rest. The result occupies slot 1.
func (c CallExpr) validSelectorRest() bool {
	return c.SelectorRest == 0 || c.SelectorRest > 1 && c.SelectorRest <= len(c.SelectorTypes) && c.SelectorRest >= len(c.SelectorTypes)-1 && c.SelectorTypes[c.SelectorRest-1].Valid()
}

func functionSelectorRest(fn Function) int {
	if i := restSlot(fn.Parameters); i >= 0 {
		return i + 2
	}
	return 0
}

// A spanless rest wrapper inherits the element's location, not the first byte of the file.
func overloadSelectorElement(selector ast.FunctionParameterType, files SourceFileTable) (ast.FunctionParameterType, bool, Origin) {
	rest, ok := selector.(*ast.RestParameter)
	if !ok {
		return selector, false, parsedFunctionOriginNode(selector, files)
	}
	if rest == nil {
		return nil, true, Origin{}
	}
	element, _ := rest.Type.(ast.FunctionParameterType)
	if rest.Pos().Filename == "" {
		return element, true, parsedFunctionOriginNode(rest.Type, files)
	}
	return element, true, parsedFunctionOriginNode(rest, files)
}
