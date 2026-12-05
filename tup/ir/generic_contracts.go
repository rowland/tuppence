package ir

import "slices"

// GenericContract is an unnamed, binder-rooted view of a function's recorded
// requirements. Terms are in dependency traversal order, starting at Parameter.
// This view does not resolve or check contracts.
type GenericContract struct {
	Parameter TypeID
	Terms     []GenericContractTerm
}

// GenericContractTerm groups requirements on one type term. Fields and
// Operations are indices into the owning function's FieldRequirements and
// Requirements, respectively. A field edge reaches its requirement's Result.
// Shared requirements keep the same index in every view that references them.
type GenericContractTerm struct {
	Type       TypeID
	Fields     []int
	Operations []int
	// StructuralReceivers are field receiver terms that contain this binder.
	StructuralReceivers []TypeID
}

// EffectiveGenericContracts returns at most one contract per constrained
// generic parameter, in declaration order. A binder reached only as a field
// result stays nested; an independently supplied binder can also have its own
// view. The returned slices do not alias the snapshot.
func (p IndexedProgram) EffectiveGenericContracts(id FunctionID) []GenericContract {
	f, ok := p.Functions.Find(id)
	if !ok || !f.Generic || len(f.GenericParameters) == 0 {
		return nil
	}
	binders := make(map[string]TypeID, len(f.GenericParameters))
	for _, typ := range p.Types {
		if typ.Kind == TypeGenericParameter && typ.Declaration == f.Declaration {
			binders[typ.Name] = typ.ID
		}
	}
	inputs := make(map[TypeID]bool)
	for _, formal := range f.Parameters {
		p.visitContractType(formal.Type, inputs, func(TypeID) {})
	}
	fields := make(map[TypeID][]int)
	structuralReceivers := make(map[TypeID][]TypeID)
	projected := make(map[TypeID]bool)
	for i, field := range f.FieldRequirements {
		if len(fields[field.Receiver]) == 0 {
			p.visitContractType(field.Receiver, make(map[TypeID]bool), func(term TypeID) {
				if typ, ok := p.Types.Find(term); term != field.Receiver && ok && typ.Kind == TypeGenericParameter && typ.Declaration == f.Declaration {
					structuralReceivers[term] = append(structuralReceivers[term], field.Receiver)
				}
			})
		}
		fields[field.Receiver] = append(fields[field.Receiver], i)
		projected[field.Result] = true
	}
	operations := make(map[TypeID][]int)
	for i, operation := range f.Requirements {
		seen := make(map[TypeID]bool)
		attach := func(term TypeID) { operations[term] = append(operations[term], i) }
		for _, input := range operation.Parameters {
			p.visitContractType(input, seen, attach)
		}
		p.visitContractType(operation.Result, seen, attach)
	}

	views := make(map[TypeID]GenericContract)
	reached := make(map[TypeID]bool)
	collect := func(root TypeID) {
		contract := GenericContract{Parameter: root}
		seen := make(map[TypeID]bool)
		var walk func(TypeID)
		walk = func(term TypeID) {
			if seen[term] {
				return
			}
			seen[term], reached[term] = true, true
			contract.Terms = append(contract.Terms, GenericContractTerm{
				Type: term, Fields: slices.Clone(fields[term]), Operations: slices.Clone(operations[term]),
				StructuralReceivers: slices.Clone(structuralReceivers[term]),
			})
			for _, field := range fields[term] {
				walk(f.FieldRequirements[field].Result)
			}
			for _, receiver := range structuralReceivers[term] {
				walk(receiver)
			}
		}
		if root.Valid() && (len(fields[root]) != 0 || len(operations[root]) != 0 || len(structuralReceivers[root]) != 0) {
			walk(root)
			views[root] = contract
		}
	}
	for _, name := range f.GenericParameters {
		root := binders[name]
		if inputs[root] || !projected[root] {
			collect(root)
		}
	}
	// A projected binder without a reachable generic receiver still needs a
	// view if it has requirements of its own (e.g. a result of a fixed tuple).
	var out []GenericContract
	for _, name := range f.GenericParameters {
		root := binders[name]
		if !reached[root] {
			collect(root)
		}
		if view, ok := views[root]; ok {
			out = append(out, view)
		}
	}
	return out
}

// Include terms inside structural operation signatures, once per requirement.
func (p IndexedProgram) visitContractType(id TypeID, seen map[TypeID]bool, visit func(TypeID)) {
	if !id.Valid() || seen[id] {
		return
	}
	seen[id] = true
	visit(id)
	typ, ok := p.Types.Find(id)
	if !ok {
		return
	}
	p.visitContractType(typ.Element, seen, visit)
	for _, element := range typ.Elements {
		p.visitContractType(element, seen, visit)
	}
}
