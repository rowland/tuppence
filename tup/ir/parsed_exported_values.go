package ir

import (
	"fmt"

	"github.com/rowland/tuppence/tup/ast"
)

// Only single, immutable exported literal values have a value representation
// here. Keep declaration identities for unsupported single-name initializers so
// selection can distinguish an incomplete export from a missing one.
func (p *IndexedProgram) collectParsedExportedValues(syntax *ast.Module, scope *Scope, names map[string]int) {
	if syntax == nil {
		return
	}
	next := nextDeclarationID(p.Declarations)
	for _, item := range syntax.TopLevelItems {
		wrapped, ok := item.(*ast.ExportAssignment)
		if !ok {
			continue
		}
		export := &wrapped.Assignment
		lhs, ok := export.Left.(*ast.OrdinalAssignmentLHS)
		if !ok || lhs.RestOperator != nil || len(lhs.Identifiers) != 1 || lhs.Identifiers[0].Name == "_" || export.Mut {
			p.Diagnostics = append(p.Diagnostics, Diagnostic{Severity: SeverityError, Code: "EXPORTED_VALUE_DECLARATION_UNSUPPORTED",
				Message: "only single-name immutable value exports are supported", Origin: parsedImportOrigin(export.Left, p.SourceFiles)})
			continue
		}
		name := lhs.Identifiers[0].Name
		origin := parsedImportOrigin(lhs.Identifiers[0], p.SourceFiles)
		if names[name] != 1 {
			p.Diagnostics = append(p.Diagnostics, Diagnostic{Severity: SeverityError, Code: "EXPORTED_VALUE_NAME_DUPLICATE",
				Message: fmt.Sprintf("exported value name %q already bound in this module", name), Origin: origin})
			continue
		}
		decl := Declaration{ID: next, Scope: scope.ID, Name: name, Kind: DeclValue, Exported: true, Origin: origin}
		rhs := parsedImportOrigin(export.Right, p.SourceFiles)
		if rhs.Primary.File == origin.Primary.File && rhs.Primary.Start >= origin.Primary.End {
			decl.Origin.Primary.End = rhs.Primary.End
		} else {
			rhs = origin // Some unsupported expression nodes have no parser span.
		}
		if literal, ok := export.Right.(*ast.IntegerLiteral); ok {
			sign, base, magnitude, factsOK := integerLiteralFacts(literal.Value)
			if factsOK {
				decl.IntegerLiteral = &IntegerLiteralTemplate{Text: literal.Value, Origin: rhs, Sign: sign, Base: base, Magnitude: magnitude}
			}
		}
		if literal, ok := export.Right.(*ast.FloatLiteral); ok {
			decl.FloatLiteral = &FloatLiteralTemplate{Text: literal.Value, Origin: rhs}
		}
		if literal, ok := export.Right.(*ast.StringLiteral); ok {
			decl.StringLiteral = &StringLiteralTemplate{Text: literal.Value, Value: literal.StringValue, Origin: rhs}
		}
		if !decl.Valid() {
			continue
		}
		if !decl.hasSupportedValueTemplate() {
			p.Diagnostics = append(p.Diagnostics, Diagnostic{Severity: SeverityError, Code: "EXPORTED_VALUE_INITIALIZER_UNSUPPORTED",
				Message: "only direct integer, float, or string literal export initializers are supported", Origin: rhs})
		}
		p.Declarations = append(p.Declarations, decl)
		scope.Entries = append(scope.Entries, ScopeEntry{Name: name, Declaration: next, Offset: origin.Primary.Start})
		next++
	}
}
