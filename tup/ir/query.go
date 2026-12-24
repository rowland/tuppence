package ir

// Query borrows an immutable snapshot. Rebuild after any edit, including
// reorderings. Readers may share the handle; no query stores its answers.
type Query struct{ program IndexedProgram }

// Query constructs a phase-local view. Only the private copy carries positions.
func (p IndexedProgram) Query() Query {
	x := &queryIndex{
		indexedTypes: len(p.Types),
		nextDecl:     nextDeclarationID(p.Declarations), nextFn: nextFunctionID(p.Functions), storage: make(map[TypeID]bool),
		declarations:  positions(p.Declarations, func(d Declaration) DeclID { return d.ID }),
		functions:     positions(p.Functions, func(f Function) FunctionID { return f.ID }),
		byDeclaration: positions(p.Functions, func(f Function) DeclID { return f.Declaration }),
		types:         positions(p.Types, func(v Type) TypeID { return v.ID }),
		scopes:        positions(p.Scopes, func(s Scope) ScopeID { return s.ID }),
		modules:       positions(p.Modules, func(m Module) ModuleID { return m.ID }),
		callPositions: indexCalls(p),
		bodyScopes:    indexBodyScopes(p.Scopes),
		functionSpans: indexFunctionSpans(p.Functions),
	}
	p.index = x
	for _, f := range p.Functions {
		if f.Generic && !x.hasStructuredResults {
			result, _ := p.findType(f.Result)
			x.hasStructuredResults = result.structuredCallResult()
			for _, arg := range f.Parameters {
				if t, _ := p.findType(arg.Type); t.Kind == TypeUnion {
					x.hasStructuredResults = true
					break
				}
			}
		}
		if f.Storage.Valid() {
			x.storage[f.Result] = true
		}
	}
	p.index.buildTypeNames(p)
	x.buildFunctions(p)
	x.buildAliasNames(p)
	return Query{p}
}

func (q Query) IntegerCallee(op BodyOperation, integer TypeID) (Function, bool) {
	return q.program.IntegerCallee(op, integer)
}
func (q Query) FindCallCandidates(c CallExpr) []FunctionID { return q.program.FindCallCandidates(c) }
func (q Query) FindCallCandidatesWithResolution(c CallExpr) CallCandidateResult {
	return q.program.FindCallCandidatesWithResolution(c)
}
func (q Query) ResolveCallPlan(c CallExpr, id FunctionID) (ResolvedCallPlan, bool) {
	return q.program.ResolveCallPlan(c, id)
}

// Builder readers borrow identity positions only, not lexical routes or
// resolution state. Keep them on private copies for one construction phase.
type builderPositions struct {
	types        map[TypeID]int
	indexedTypes int
	declarations map[DeclID]int
	functions    map[FunctionID]int
	scopes       map[ScopeID]int
}

type queryIndex struct {
	hasStructuredResults bool
	indexedTypes         int
	nextDecl             DeclID
	nextFn               FunctionID
	storage              map[TypeID]bool
	aliasNames
	functionNames
	typeNames
	declarations  map[DeclID]int
	functions     map[FunctionID]int
	byDeclaration map[DeclID]int
	types         map[TypeID]int
	scopes        map[ScopeID]int
	modules       map[ModuleID]int
	callPositions
	bodyScopes    map[FunctionID]bodyScopeMatch
	functionSpans map[FileID][]functionSpan
}

// First match, like raw Find. Table.Valid rejects duplicate identities before
// validating references; queries also support partial, unvalidated snapshots.
func positions[T any, K comparable](rows []T, key func(T) K) map[K]int {
	m := make(map[K]int, len(rows))
	for i, v := range rows {
		k := key(v)
		if _, ok := m[k]; !ok {
			m[k] = i
		}
	}
	return m
}
func row[T any, K comparable](rows []T, m map[K]int, k K) (T, bool) {
	if i, ok := m[k]; ok {
		return rows[i], true
	}
	var zero T
	return zero, false
}
func (p IndexedProgram) findDeclaration(id DeclID) (Declaration, bool) {
	if p.delta != nil {
		for _, r := range p.delta.rows {
			if r.decl.ID == id {
				return r.decl, true
			}
		}
	}
	if p.index == nil {
		if p.builderRows != nil {
			return row(p.Declarations, p.builderRows.declarations, id)
		}
		return p.Declarations.Find(id)
	}
	return row(p.Declarations, p.index.declarations, id)
}
func (p IndexedProgram) findFunction(id FunctionID) (Function, bool) {
	if p.delta != nil {
		for _, r := range p.delta.rows {
			if r.fn.ID == id {
				return r.fn, true
			}
		}
	}
	if p.index == nil {
		if p.builderRows != nil {
			return row(p.Functions, p.builderRows.functions, id)
		}
		return p.Functions.Find(id)
	}
	return row(p.Functions, p.index.functions, id)
}
func (p IndexedProgram) findType(id TypeID) (Type, bool) {
	if p.delta != nil && len(p.delta.types) > 0 {
		if v, ok := p.delta.types.Find(id); ok {
			return v, true
		}
	}
	if p.index == nil {
		if b := p.builderRows; b != nil && b.types != nil {
			if v, ok := row(p.Types, b.types, id); ok {
				return v, true
			}
			// Only the unpublished, trial-local suffix can be absent from b.
			return p.Types[b.indexedTypes:].Find(id)
		}
		return p.Types.Find(id)
	}
	if t, ok := row(p.Types, p.index.types, id); ok {
		return t, true
	}
	return p.Types[p.index.indexedTypes:].Find(id)
}
func (p IndexedProgram) findScope(id ScopeID) (Scope, bool) {
	if p.index == nil {
		if p.builderRows != nil {
			return row(p.Scopes, p.builderRows.scopes, id)
		}
		return p.Scopes.Find(id)
	}
	return row(p.Scopes, p.index.scopes, id)
}
func (p IndexedProgram) findModule(id ModuleID) (Module, bool) {
	if p.index == nil {
		return p.Modules.Find(id)
	}
	return row(p.Modules, p.index.modules, id)
}
func (p IndexedProgram) findCall(id ExprID) (CallExpr, bool) {
	if p.index == nil {
		return p.Calls.Find(id)
	}
	x := p.index
	if i, ok := x.calls[id]; ok {
		return p.Calls[i], true
	}
	if id >= x.next && uint64(id-x.next) < uint64(len(p.Calls)-x.baseCalls) {
		return p.Calls[x.baseCalls+int(id-x.next)], true
	}
	return CallExpr{}, false
}
