package ir

import "slices"

// Only generated, type-owned constructors grow during call collection.
// A probe borrows published tables and has a private logical suffix. Siblings
// can use the same next IDs; only the selected suffix is ever installed.
type constructorRow struct {
	decl Declaration
	fn   Function
}

type constructorDelta struct {
	rows []constructorRow
}

func (p IndexedProgram) functionAt(i int) Function {
	if i < len(p.Functions) {
		return p.Functions[i]
	}
	return p.delta.rows[i-len(p.Functions)].fn
}

func (p IndexedProgram) ownedPositions(k memberName) []int {
	positions := p.index.owned[k]
	if p.delta != nil {
		for j, r := range p.delta.rows {
			if r.decl.OwnerType == k.owner && r.decl.Name == k.name {
				positions = append(slices.Clip(positions), len(p.Functions)+j)
			}
		}
	}
	return positions
}

func (p *IndexedProgram) publishProbe(trial IndexedProgram) {
	nested := p.delta != nil
	*p = trial
	if nested || p.delta == nil {
		return
	}
	rows := p.delta.rows
	p.delta = nil
	p.indexBodyTypes()
	for _, r := range rows {
		p.installConstructor(r, p.index.scopes[r.decl.Scope])
	}
}

// Only structural terms grow here; new lexical type declarations belong
// to the earlier declaration phase. Trials search their own short suffix.
func (p *IndexedProgram) indexBodyTypes() {
	x := p.index
	if x == nil || p.delta != nil {
		return
	}
	for x.indexedTypes < len(p.Types) {
		i := x.indexedTypes
		t := p.Types[i]
		x.types[t.ID] = i
		if t.Declaration.Valid() {
			x.declaredTypes[t.Declaration] = append(x.declaredTypes[t.Declaration], i)
		}
		x.indexedTypes++
	}
}

func (p *IndexedProgram) installConstructor(r constructorRow, scope int) {
	if p.delta != nil {
		p.delta.rows = append(p.delta.rows, r)
		return
	}
	d, f := r.decl, r.fn
	entry := ScopeEntry{Name: d.Name, Declaration: d.ID}
	if x := p.index; x != nil {
		x.declarations[d.ID] = len(p.Declarations)
		x.functions[f.ID] = len(p.Functions)
		x.byDeclaration[d.ID] = len(p.Functions)
		x.nextDecl, x.nextFn = d.ID+1, f.ID+1
		if f.Storage.Valid() {
			x.storage[f.Result] = true
		}
		member := memberName{d.OwnerType, d.Name}
		x.owned[member] = append(x.owned[member], len(p.Functions))
		key := scopedFunctionName{d.Scope, d.Name}
		x.scopedDeclarations[key] = append(x.scopedDeclarations[key], len(p.Declarations))
		x.entries[key] = append(x.entries[key], entry)
	}
	p.Declarations = append(p.Declarations, d)
	p.Functions = append(p.Functions, f)
	p.Scopes[scope].Entries = append(p.Scopes[scope].Entries, entry)
}

func (p *IndexedProgram) provideStorage(target TypeID, floor DeclID) {
	x := p.index
	if x.storage[target] {
		return
	}
	v, ok := p.findType(target)
	if !ok || !v.Representation.Valid() {
		return
	}
	d, ok := p.typeDeclaration(v)
	if !ok {
		return
	}
	i, ok := x.scopes[d.Scope]
	if !ok {
		return
	}
	decl, fn := x.nextDecl, x.nextFn
	if p.delta != nil {
		for _, r := range p.delta.rows {
			if r.fn.Result == target && r.fn.Storage.Valid() {
				return
			}
			decl, fn = r.decl.ID+1, r.fn.ID+1
		}
	}
	decl = max(decl, floor)
	if !decl.Valid() || !fn.Valid() {
		return
	}
	p.installConstructor(storageRow(v, d, decl, fn), i)
}

func storageRow(v Type, d Declaration, decl DeclID, fn FunctionID) constructorRow {
	return constructorRow{
		Declaration{ID: decl, Scope: d.Scope, Name: "new", Kind: DeclFunction, OwnerType: d.ID, Origin: v.Origin},
		Function{ID: fn, Declaration: decl, Result: v.ID, Effect: EffectPure, Parameters: []FunctionParameter{{Storage: v.Representation}}, Storage: v.Representation, Origin: v.Origin},
	}
}
