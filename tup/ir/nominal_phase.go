package ir

import "slices"

// installIndependentNominals is a speculative fast path for an entire fresh
// inventory. The base must validate without any declarations. Each extension
// can only add closed nominal/decl/entry triples to a distinct empty root.
// No prior row can depend on a new identity; the only old constraint affected
// by new names is import collision. Check that at each boundary, plus local
// validity, ownership and uniqueness. Revalidate the union before publication.
// Any uncertainty replays the original transactions on the untouched base,
// preserving diagnostics, dependent scheduling and independent successes.
func (p *IndexedProgram) installIndependentNominals(batches map[ModuleID]CollectedTypeDeclarations) bool {
	if p.Prolog.Enabled || p.index != nil || p.builderRows != nil || p.delta != nil || len(p.SourceFiles) == 0 || len(batches) == 0 ||
		len(p.Declarations)+len(p.Types)+len(p.TypeReferences)+len(p.Constructors)+len(p.Functions)+len(p.Bindings)+len(p.Expressions)+len(p.Defaults)+len(p.Calls)+len(p.Aliases)+len(p.ImportAliases)+len(p.Intrinsics)+len(p.Diagnostics) != 0 || p.LiteralDefaults != (LiteralDefaults{}) {
		return false
	}
	for _, b := range batches {
		if len(b.Diagnostics)+len(b.References)+len(b.templates)+len(b.Structured)+len(b.PendingDefaults) != 0 || b.importRHS != nil || len(b.Declarations) != len(b.Types) || len(b.Declarations) != len(b.Entries) {
			return false
		}
	}
	if !p.Valid() {
		return false
	}
	roots := make(map[ModuleID]int)
	for i, s := range p.Scopes {
		if s.Initial {
			if _, seen := roots[s.Module]; seen {
				return false
			}
			roots[s.Module] = i
		}
	}
	staged := *p
	staged.Scopes = slices.Clone(p.Scopes)
	staged.Declarations = slices.Clip(p.Declarations)
	staged.Types = slices.Clip(p.Types)
	seen := make(map[DeclID]bool)
	remaining := len(batches)
	for _, m := range p.Modules {
		b, ok := batches[m.ID]
		if !ok {
			continue
		}
		remaining--
		i, ok := roots[m.ID]
		if !ok {
			return false
		}
		scope := &staged.Scopes[i]
		files := make(map[FileID]bool, len(m.Files))
		for _, f := range m.Files {
			files[f] = true
		}
		names := make(map[string]bool, len(m.Imports)+len(b.Entries))
		for _, imp := range m.Imports {
			names[imp.LocalName] = true
		}
		for j, d := range b.Declarations {
			typ, e := b.Types[j], b.Entries[j]
			if !d.Valid() || d.Kind != DeclType || d.OwnerType.Valid() || d.Scope != scope.ID || seen[d.ID] || !files[d.Origin.Primary.File] ||
				!typ.Valid() || typ.Kind != TypeNominal || typ.Template != nil || typ.DefaultConstructor.Valid() || typ.Declaration != d.ID || typ.ID != TypeID(d.ID) || typ.HomeModule != m.ID || !files[typ.Origin.Primary.File] ||
				!e.Valid() || e.Declaration != d.ID || e.Name != d.Name || names[e.Name] {
				return false
			}
			seen[d.ID] = true
			names[e.Name] = true
		}
		scope.Entries = append(slices.Clone(scope.Entries), b.Entries...)
		staged.Declarations = append(staged.Declarations, b.Declarations...)
		staged.Types = append(staged.Types, b.Types...)
	}
	if remaining != 0 || !staged.Valid() {
		return false
	}
	*p = staged
	return true
}
