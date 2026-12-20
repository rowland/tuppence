package ir

import (
	"fmt"

	"github.com/rowland/tuppence/tup/ast"
)

type parsedIntegerTupleExport struct {
	tuple    *ast.TupleLiteral
	template *IntegerTupleTemplate
}

// classifyParsedIntegerTupleExport builds the one reusable artifact consumed by
// both preflight and publication. A non-nil result is complete and valid for the
// supplied module scope; collection does not reinterpret the caller's AST.
func classifyParsedIntegerTupleExport(item ast.Node, scope ScopeID, names map[string]int, files SourceFileTable) *parsedIntegerTupleExport {
	wrapped, ok := item.(*ast.ExportAssignment)
	if !ok || wrapped == nil {
		return nil
	}
	export := &wrapped.Assignment
	lhs, ok := export.Left.(*ast.OrdinalAssignmentLHS)
	if !ok || lhs.RestOperator != nil || len(lhs.Identifiers) != 1 || lhs.Identifiers[0] == nil || lhs.Identifiers[0].Name == "_" || export.Mut || names[lhs.Identifiers[0].Name] != 1 {
		return nil
	}
	tuple, ok := export.Right.(*ast.TupleLiteral)
	if !ok || tuple == nil || len(tuple.Members) == 0 {
		return nil
	}
	var tupleOrigin Origin
	template := &IntegerTupleTemplate{Origin: tupleOrigin, SourceMembers: make([]IntegerTupleMemberTemplate, 0, len(tuple.Members)), LogicalSlots: make([]uint32, len(tuple.Members))}
	seen := make([]bool, len(tuple.Members))
	for i, member := range tuple.Members {
		if member == nil || member.Label != nil {
			return nil
		}
		slot, slotOK := parsedIntegerTupleSlot(member.NumericLabel, i, len(tuple.Members))
		literal, ok := member.Value.(*ast.IntegerLiteral)
		if !slotOK || !ok || literal == nil || seen[slot] {
			return nil
		}
		sign, base, magnitude, ok := integerLiteralFacts(literal.Value)
		if !ok {
			return nil
		}
		memberOrigin := parsedImportOrigin(member, files)
		literalOrigin := parsedImportOrigin(literal, files)
		if !memberOrigin.Valid() {
			memberOrigin = literalOrigin
		}
		if !tupleOrigin.Valid() || memberOrigin.Valid() && memberOrigin.Primary.Start < tupleOrigin.Primary.Start {
			tupleOrigin = memberOrigin
		}
		if !tupleOrigin.Valid() || literalOrigin.Valid() && literalOrigin.Primary.Start < tupleOrigin.Primary.Start {
			tupleOrigin = literalOrigin
		}
		if literalOrigin.Valid() && literalOrigin.Primary.End > tupleOrigin.Primary.End {
			tupleOrigin.Primary.End = literalOrigin.Primary.End
		}
		template.SourceMembers = append(template.SourceMembers, IntegerTupleMemberTemplate{Label: member.NumericLabel, Slot: uint32(slot), Origin: memberOrigin, Literal: IntegerLiteralTemplate{Text: literal.Value, Origin: literalOrigin, Sign: sign, Base: base, Magnitude: magnitude}})
		template.LogicalSlots[slot] = uint32(i)
		seen[slot] = true
	}
	template.Origin = tupleOrigin
	name := lhs.Identifiers[0].Name
	origin := parsedImportOrigin(lhs.Identifiers[0], files)
	declarationOrigin := origin
	if tupleOrigin.Primary.File == origin.Primary.File && tupleOrigin.Primary.Start >= origin.Primary.End {
		declarationOrigin.Primary.End = tupleOrigin.Primary.End
	}
	probe := Declaration{ID: 1, Scope: scope, Name: name, Kind: DeclValue, Exported: true, Origin: declarationOrigin, IntegerTuple: template}
	if !probe.Valid() {
		return nil
	}
	return &parsedIntegerTupleExport{tuple: tuple, template: template}
}

func (p IndexedProgram) emptyConstructor(scope ScopeID, name string, origin Origin) *EmptyConstructorTemplate {
	id, ok := p.ResolveTypeName(scope, name)
	if !ok {
		return nil
	}
	typ, ok := p.Types.Find(id)
	if !ok || typ.Kind != TypeTuple || len(typ.Elements) != 0 || !typ.DefaultConstructor.Valid() {
		return nil
	}
	owner, ok := p.typeDeclaration(typ)
	if !ok || owner.Scope != scope {
		return nil
	}
	return &EmptyConstructorTemplate{Name: name, Result: id, Constructor: typ.DefaultConstructor, Origin: origin}
}

// Only compare proven scalar defaults here. Destructured RHSs are not
// individual operands and function results require the later signature phase.
func (p IndexedProgram) moduleLiteralMismatch(scope ScopeID, original, replacement *ast.Assignment) bool {
	defaultType := func(a *ast.Assignment) TypeID {
		if _, name := singleAssignment(a); name == "" {
			return 0
		}
		arg, _, ok := fieldDefaultLiteral(a.Right)
		if !ok {
			return 0
		}
		id, _ := p.defaultLiteralType(scope, arg)
		return id
	}
	before, after := defaultType(original), defaultType(replacement)
	return before.Valid() && after.Valid() && before != after
}

// A private value hides outer bindings even when its initializer has no
// supported representation. Keep the declaration separate from its template.
func (p *IndexedProgram) collectParsedModuleValues(syntax *ast.Module, scope *Scope, names map[string]int, tuples map[ast.Node]*parsedIntegerTupleExport) {
	if syntax == nil {
		return
	}
	next := nextDeclarationID(p.Declarations)
	install := func(decl Declaration) {
		p.Declarations = append(p.Declarations, decl)
		scope.Entries = append(scope.Entries, ScopeEntry{Name: decl.Name, Declaration: next, Offset: decl.Origin.Primary.Start})
		next++
	}
	// A conflict never erases the first private binding. Check writes against
	// that declaration, and repeated targets against the current statement.
	first := make(map[string]*ast.Assignment)
	last := make(map[string]*ast.Assignment)
	for _, item := range syntax.TopLevelItems {
		wrapped, exported := item.(*ast.ExportAssignment)
		var assignment *ast.Assignment
		if exported {
			assignment = &wrapped.Assignment
		} else {
			private, ok := item.(*ast.Assignment)
			if !ok {
				continue
			}
			if _, imported := private.Right.(*ast.ImportExpression); imported {
				continue
			}
			_, single := singleAssignment(private)
			_, literal := private.Right.(*ast.IntegerLiteral)
			template := false
			unsupported := moduleAssignmentNames(private, func(name string, node ast.Node) {
				if name == "_" {
					return
				}
				origin := parsedImportOrigin(node, p.SourceFiles)
				repeated := last[name] == private
				last[name] = private
				if original := first[name]; original != nil {
					if repeated || !canReassign(original.Mut, private) {
						p.Diagnostics = append(p.Diagnostics, Diagnostic{Severity: SeverityError, Code: "MODULE_VALUE_NAME_DUPLICATE", Message: fmt.Sprintf("value name %q already bound in this module", name), Origin: origin})
					} else if p.moduleLiteralMismatch(scope.ID, original, private) {
						p.Diagnostics = append(p.Diagnostics, Diagnostic{Severity: SeverityError, Code: "MODULE_VALUE_TYPE_MISMATCH", Message: fmt.Sprintf("replacement for %q must have its original type", name), Origin: origin})
					}
					return
				}
				first[name] = private
				if literal && !private.Mut && single != "" {
					template = true
					return
				}
				d := Declaration{ID: next, Scope: scope.ID, Name: name, Kind: DeclValue, Origin: origin}
				if d.Valid() {
					install(d)
				}
			})
			if unsupported != nil {
				p.Diagnostics = append(p.Diagnostics, Diagnostic{Severity: SeverityError, Code: "MODULE_TYPE_BINDING_UNSUPPORTED",
					Message: "type bindings in module destructuring require a selective import", Origin: parsedImportOrigin(unsupported, p.SourceFiles)})
			}
			if !template {
				continue
			}
			assignment = private
		}
		lhs, ok := assignment.Left.(*ast.OrdinalAssignmentLHS)
		if !ok || lhs.RestOperator != nil || len(lhs.Identifiers) != 1 || lhs.Identifiers[0] == nil || lhs.Identifiers[0].Name == "_" || assignment.Mut {
			if !exported {
				continue
			}
			p.Diagnostics = append(p.Diagnostics, Diagnostic{Severity: SeverityError, Code: "EXPORTED_VALUE_DECLARATION_UNSUPPORTED",
				Message: "only single-name immutable value exports are supported", Origin: parsedImportOrigin(assignment.Left, p.SourceFiles)})
			continue
		}
		name := lhs.Identifiers[0].Name
		origin := parsedImportOrigin(lhs.Identifiers[0], p.SourceFiles)
		if exported && names[name] != 1 {
			p.Diagnostics = append(p.Diagnostics, Diagnostic{Severity: SeverityError, Code: "EXPORTED_VALUE_NAME_DUPLICATE",
				Message: fmt.Sprintf("exported value name %q already bound in this module", name), Origin: origin})
			continue
		}
		decl := Declaration{ID: next, Scope: scope.ID, Name: name, Kind: DeclValue, Exported: exported, Origin: origin}
		rhs := parsedImportOrigin(assignment.Right, p.SourceFiles)
		if call, ok := assignment.Right.(*ast.TypeConstructorCall); ok && call != nil && (call.Arguments == nil || call.Arguments.Args == nil && call.Arguments.LabeledArgs == nil && !call.Arguments.PartialApplication) && call.ParameterTypes == nil && call.FunctionBlock == nil {
			if ref := call.TypeReference; ref != nil && len(ref.Identifiers) == 0 && ref.TypeIdentifier != nil {
				rhs = parsedImportOrigin(ref, p.SourceFiles)
				if rhs.Valid() {
					decl.EmptyConstructor = p.emptyConstructor(scope.ID, ref.TypeIdentifier.Name, rhs)
				}
			}
		}
		if classified := tuples[item]; classified != nil {
			rhs = classified.template.Origin
		}
		if rhs.Primary.File == origin.Primary.File && rhs.Primary.Start >= origin.Primary.End {
			decl.Origin.Primary.End = rhs.Primary.End
		} else {
			rhs = origin // Some unsupported expression nodes have no parser span.
		}
		if literal, ok := assignment.Right.(*ast.IntegerLiteral); ok {
			sign, base, magnitude, factsOK := integerLiteralFacts(literal.Value)
			if factsOK {
				decl.IntegerLiteral = &IntegerLiteralTemplate{Text: literal.Value, Origin: rhs, Sign: sign, Base: base, Magnitude: magnitude}
			}
		}
		if literal, ok := assignment.Right.(*ast.FloatLiteral); ok {
			decl.FloatLiteral = &FloatLiteralTemplate{Text: literal.Value, Origin: rhs}
		}
		if literal, ok := assignment.Right.(*ast.StringLiteral); ok {
			decl.StringLiteral = &StringLiteralTemplate{Text: literal.Value, Value: literal.StringValue, Origin: rhs}
		}
		if classified := tuples[item]; classified != nil {
			decl.IntegerTuple = classified.template
		}
		if !decl.Valid() || !exported && decl.IntegerLiteral == nil {
			continue
		}
		if !decl.hasSupportedValueTemplate() {
			p.Diagnostics = append(p.Diagnostics, Diagnostic{Severity: SeverityError, Code: "EXPORTED_VALUE_INITIALIZER_UNSUPPORTED",
				Message: "expected an integer, float, string, integer tuple literal or local zero-field default constructor", Origin: rhs})
		}
		// Install declaration and scope entry together only after the complete
		// artifact has validated; malformed caller ASTs cannot leave partial state.
		install(decl)
	}
}
