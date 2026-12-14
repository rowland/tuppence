package ir

import (
	"fmt"
	"github.com/rowland/tuppence/tup/ast"
	"slices"
)

// TupleTemplate is declaration-site metadata, not a runtime tuple layout.
type TupleTemplate struct {
	Parameters   []TypeID
	Fields       []TupleFieldTerm
	Requirements []OperationRequirement
}

type TupleFieldTerm struct {
	Name      string
	Type      TypeID
	Arguments []TupleFieldTerm
	Array     bool
	Origin    Origin
}

type pendingTupleTemplate struct {
	id          TypeID
	declaration *ast.TypeDeclaration
}

func (p *IndexedProgram) installTupleTemplates(batch CollectedTypeDeclarations, scope ScopeID) *Diagnostic {
	if len(batch.templates) == 0 {
		return nil
	}
	contracts, _ := resolveModuleContracts(batch.syntax, p.SourceFiles)
	next := TypeID(0x74000000)
	for _, pending := range batch.templates {
		typ, _ := p.Types.Find(pending.id)
		d := pending.declaration
		tmpl := &TupleTemplate{}
		for _, param := range d.LHS.TypeParameters.Parameters {
			if param == nil || param.Identifier == nil {
				return tupleError(typ.Origin, "TUPLE_PARAMETER", "expected a type parameter")
			}
			name := param.Identifier.Name
			origin := parsedFunctionOriginNode(param.Identifier, p.SourceFiles)
			if !origin.Valid() {
				origin = typ.Origin
			}
			if name == "_" || tmpl.parameter(p.Types, name).Valid() {
				return tupleError(origin, "TUPLE_PARAMETER_DUPLICATE", "invalid or duplicate parameter %q", name)
			}
			for {
				if _, ok := p.Types.Find(next); !ok {
					break
				}
				next++
			}
			p.Types = append(p.Types, Type{ID: next, Kind: TypeGenericParameter, Declaration: typ.Declaration, Name: name, Origin: origin})
			tmpl.Parameters = append(tmpl.Parameters, next)
			if param.Contract != nil {
				matches := contracts[param.Contract.Name]
				if len(matches) != 1 {
					return tupleError(parsedFunctionOriginNode(param.Contract, p.SourceFiles), "TUPLE_BOUND", "expected a local contract, got %q", param.Contract.Name)
				}
				requirements, diag := p.lowerExplicitOperations(scope, matches[0], next, p.SourceFiles)
				if diag != nil {
					return diag
				}
				tmpl.Requirements = append(tmpl.Requirements, requirements...)
			}
			next++
		}
		for i := range p.Types {
			if p.Types[i].ID == typ.ID {
				p.Types[i].Template = tmpl
				break
			}
		}
	}
	// All headers and binders exist before fields, including recursive edges.
	for _, pending := range batch.templates {
		typ, _ := p.Types.Find(pending.id)
		tuple := pending.declaration.RHS.(*ast.TypeTuple).TupleType
		if invalidTupleElementName(parsedTupleElementNames(tuple)) >= 0 {
			return tupleError(typ.Origin, "TUPLE_FIELD_NAMES_INVALID", "tuple field names must be unique")
		}
		for _, m := range tuple.Members {
			var name string
			var node ast.Node
			var def ast.Expression
			switch v := m.(type) {
			case *ast.TupleTypeMember:
				node, def = v.Type, v.Default
			case *ast.LabeledTupleTypeMember:
				node, def = v.Type, v.Default
				if v.Identifier != nil {
					name = v.Identifier.Name
				}
			}
			if def != nil || node == nil {
				return tupleError(typ.Origin, "TUPLE_FIELD_TYPE", "expected an explicit field type without a default")
			}
			field, ok := p.tupleFieldTerm(scope, typ.Template, node)
			if !ok {
				return tupleError(parsedFunctionOriginNode(node, p.SourceFiles), "TUPLE_FIELD_TYPE", "unknown or invalid field type %s", node.String())
			}
			field.Name = name
			typ.Template.Fields = append(typ.Template.Fields, field)
		}
	}
	return nil
}
func tupleError(o Origin, code, format string, args ...any) *Diagnostic {
	d := parsedCallDiagnostic(o, code, fmt.Sprintf(format, args...))
	return &d
}
func (t *TupleTemplate) parameter(types TypeTable, name string) TypeID {
	for _, id := range t.Parameters {
		v, _ := types.Find(id)
		if v.Name == name {
			return id
		}
	}
	return 0
}
func (p IndexedProgram) tupleFieldTerm(scope ScopeID, t *TupleTemplate, node ast.Node) (TupleFieldTerm, bool) {
	f := TupleFieldTerm{Origin: parsedFunctionOriginNode(node, p.SourceFiles)}
	var ref *ast.TypeReference
	switch v := node.(type) {
	case *ast.Identifier:
		f.Type = t.parameter(p.Types, v.Name)
		return f, f.Type.Valid()
	case *ast.TypeReference:
		ref = v
	case *ast.GenericType:
		ref = v.BaseType
		if v.TypeArgs == nil {
			return f, false
		}
		for _, a := range v.TypeArgs.Arguments {
			arg, ok := p.tupleFieldTerm(scope, t, a.Type)
			if !ok {
				return f, false
			}
			f.Arguments = append(f.Arguments, arg)
		}
	case *ast.DynamicArrayType:
		child, ok := p.tupleFieldTerm(scope, t, v.ElementType)
		f.Array = true
		f.Arguments = []TupleFieldTerm{child}
		return f, ok
	default:
		return f, false
	}
	id, ok := p.parsedCallArgumentTypeFromTypeReference(scope, f.Origin, ref)
	if !ok {
		return f, false
	}
	f.Type = id
	base, ok := p.Types.Find(id)
	if !ok {
		return f, false
	}
	if base.Template != nil {
		return f, len(f.Arguments) == len(base.Template.Parameters)
	}
	return f, len(f.Arguments) == 0
}

func (p IndexedProgram) validTupleTemplate(typ Type) bool {
	t := typ.Template
	if typ.Kind != TypeNominal || typ.Representation != 0 || typ.Callable != nil || typ.DefaultConstructor.Valid() || len(t.Parameters) == 0 {
		return false
	}
	for i, id := range t.Parameters {
		v, ok := p.Types.Find(id)
		if !ok || v.Kind != TypeGenericParameter || v.Declaration != typ.Declaration || slices.Contains(t.Parameters[:i], id) {
			return false
		}
	}
	var valid func(TupleFieldTerm) bool
	valid = func(f TupleFieldTerm) bool {
		for _, child := range f.Arguments {
			if !valid(child) {
				return false
			}
		}
		if f.Array {
			return f.Type == 0 && len(f.Arguments) == 1
		}
		v, ok := p.Types.Find(f.Type)
		if !ok || v.Kind == TypeProjectionTerm || v.Kind == TypeGenericParameter && !slices.Contains(t.Parameters, v.ID) {
			return false
		}
		if v.Template != nil {
			return len(f.Arguments) == len(v.Template.Parameters)
		}
		return len(f.Arguments) == 0
	}
	var names []string
	for _, f := range t.Fields {
		if !valid(f) {
			return false
		}
		names = append(names, f.Name)
	}
	for _, req := range t.Requirements {
		if !req.Valid() || !moduleOwnsOrigin(p.Modules, typ.HomeModule, req.Origin) {
			return false
		}
		for _, id := range append(slices.Clone(req.Parameters), req.Result) {
			if !p.validTypeForGenericOwner(id, typ.Declaration, map[TypeID]bool{}, false) {
				return false
			}
		}
	}
	return invalidTupleElementName(names) < 0
}
