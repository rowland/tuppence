package ir

// signaturePhase belongs to one append-only signature pass. Only scope
// positions grow before a batch commits; the caller undoes speculative
// insertions even on successful no-op returns. All other facts come exclusively
// from published suffixes (including storage constructors, excluding holes).
type signaturePhase struct {
	constants constantIndex
	families  selectorPrefix
	rows      builderPositions
	refs      map[TypeReferenceID]bool

	nextDecl  DeclID
	nextFn    FunctionID
	nextRef   TypeReferenceID
	nextScope ScopeID
}

func newSignaturePhase(p IndexedProgram) *signaturePhase {
	s := &signaturePhase{
		families: selectorPrefix{scopes: make(map[ScopeID]bool)},
		rows: builderPositions{
			declarations: make(map[DeclID]int), functions: make(map[FunctionID]int),
			scopes: make(map[ScopeID]int), types: make(map[TypeID]int, len(p.Types)),
		},
		refs:     make(map[TypeReferenceID]bool),
		nextDecl: 1, nextFn: 1, nextRef: 0x60000000, nextScope: 1,
	}
	s.extend(IndexedProgram{}, p)
	return s
}

func (s *signaturePhase) extend(old, p IndexedProgram) {
	for i := len(old.Scopes); i < len(p.Scopes); i++ {
		s.rows.scopes[p.Scopes[i].ID] = i
	}
	for i := len(old.Declarations); i < len(p.Declarations); i++ {
		id := p.Declarations[i].ID
		if _, found := s.rows.declarations[id]; !found {
			s.rows.declarations[id] = i
		}
		if id >= s.nextDecl {
			s.nextDecl = id + 1
		}
	}
	for i := len(old.Functions); i < len(p.Functions); i++ {
		id := p.Functions[i].ID
		if _, found := s.rows.functions[id]; !found {
			s.rows.functions[id] = i
		}
		if id >= s.nextFn {
			s.nextFn = id + 1
		}
	}
	for _, ref := range p.TypeReferences[len(old.TypeReferences):] {
		s.refs[ref.Reference.ID] = true
	}
	for _, typ := range p.Types[len(old.Types):] {
		if _, found := s.rows.types[typ.ID]; !found {
			s.rows.types[typ.ID] = s.rows.indexedTypes
		}
		s.rows.indexedTypes++
	}
	for s.refs[s.nextRef] {
		s.nextRef++
	}
	for {
		if _, used := s.rows.scopes[s.nextScope]; !used {
			break
		}
		s.nextScope++
	}
}
