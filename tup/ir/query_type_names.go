package ir

import (
	"iter"
	"slices"
)

type moduleSpelling struct {
	module ModuleID
	name   string
}

type scopedAliasTarget struct {
	scope  ScopeID
	target TypeID
}

type typeNames struct {
	declaredTypes    map[DeclID][]int
	aliasEntries     map[scopedAliasTarget][]ScopeEntry
	selectiveTypes   map[ScopeID][]ImportAlias
	typeBlockers     map[parameterSpelling]bool
	typeAliases      map[DeclID]int
	synthetic        map[moduleSpelling]int
	nominals         map[scopedFunctionName][]int
	byTypeDecl       map[DeclID][]int
	canonicalAliases map[scopedFunctionName][]DeclID
	functionNominals map[string][]int
	entries          map[scopedFunctionName][]ScopeEntry
	aliases          map[scopedFunctionName][]ImportAlias
	imports          map[moduleSpelling][]ImportBinding
}

type parameterSpelling struct {
	function FunctionID
	name     string
}

func (x *typeNames) buildTypeNames(p IndexedProgram) {
	// Index each signature once, even if multiple scopes reference it.
	x.typeBlockers = make(map[parameterSpelling]bool)
	for i, fn := range p.Functions {
		if p.index.functions[fn.ID] != i {
			continue
		}
		for _, param := range fn.Parameters {
			if param.Name != "" && param.Name != "_" {
				x.typeBlockers[parameterSpelling{fn.ID, param.Name}] = true
			}
		}
	}
	x.typeAliases = positions(p.Aliases, func(a TypeAlias) DeclID { return a.Declaration })
	x.synthetic = make(map[moduleSpelling]int)
	x.nominals = make(map[scopedFunctionName][]int)
	x.byTypeDecl = make(map[DeclID][]int)
	x.declaredTypes = make(map[DeclID][]int)
	x.aliasEntries = make(map[scopedAliasTarget][]ScopeEntry)
	x.selectiveTypes = make(map[ScopeID][]ImportAlias)
	x.canonicalAliases = make(map[scopedFunctionName][]DeclID)
	for i, d := range p.Declarations {
		if d.Kind != DeclType || len(d.Name) == 0 || d.Name[0] != '$' {
			continue
		}
		if s, ok := p.findScope(d.Scope); ok && s.Initial {
			k := moduleSpelling{s.Module, d.Name}
			if _, exists := x.synthetic[k]; !exists {
				x.synthetic[k] = i
			}
		}
	}
	for i, t := range p.Types {
		// Selector and import checks need all rows, not only name-matched nominals.
		if t.Declaration.Valid() {
			x.declaredTypes[t.Declaration] = append(x.declaredTypes[t.Declaration], i)
		}
		if t.Kind != TypeNominal || !t.Declaration.Valid() {
			continue
		}
		d, ok := p.findDeclaration(t.Declaration)
		if !ok || d.OwnerType.Valid() {
			continue
		}
		// Only corrupted rows can use callable overload visibility.
		if d.Kind == DeclFunction {
			if x.functionNominals == nil {
				x.functionNominals = make(map[string][]int)
			}
			x.functionNominals[t.Name] = append(x.functionNominals[t.Name], i)
			continue
		}
		if d.Name != t.Name {
			continue
		}
		k := scopedFunctionName{d.Scope, t.Name}
		x.nominals[k] = append(x.nominals[k], i)
		x.byTypeDecl[d.ID] = append(x.byTypeDecl[d.ID], i)
	}
	x.entries = make(map[scopedFunctionName][]ScopeEntry)
	x.aliases = make(map[scopedFunctionName][]ImportAlias)
	x.imports = make(map[moduleSpelling][]ImportBinding)
	// Match findScope and findModule on duplicate identities.
	for i, s := range p.Scopes {
		if p.index.scopes[s.ID] != i {
			continue
		}
		for _, e := range s.Entries {
			if a, ok := p.findTypeAlias(e.Declaration); ok {
				key := scopedAliasTarget{s.ID, a.Target}
				x.aliasEntries[key] = append(x.aliasEntries[key], e)
			}
			k := scopedFunctionName{s.ID, e.Name}
			x.entries[k] = append(x.entries[k], e)
		}
	}
	for _, a := range p.ImportAliases {
		if a.Source == ImportAliasSourceSelective && a.Declaration.Valid() {
			x.selectiveTypes[a.Scope] = append(x.selectiveTypes[a.Scope], a)
		}
		k := scopedFunctionName{a.Scope, a.LocalName}
		x.aliases[k] = append(x.aliases[k], a)
		// Non-selective aliases expose the canonical spelling even when renamed.
		if a.Source != ImportAliasSourceSelective && len(x.byTypeDecl[a.Declaration]) != 0 {
			d, _ := p.findDeclaration(a.Declaration)
			key := scopedFunctionName{a.Scope, d.Name}
			x.canonicalAliases[key] = append(x.canonicalAliases[key], d.ID)
		}
	}
	for i, m := range p.Modules {
		if p.index.modules[m.ID] != i {
			continue
		}
		for _, b := range m.Imports {
			k := moduleSpelling{m.ID, b.LocalName}
			x.imports[k] = append(x.imports[k], b)
		}
	}
}

func (p IndexedProgram) typesForDeclaration(id DeclID) iter.Seq[Type] {
	if p.index == nil || !id.Valid() {
		return slices.Values(p.Types)
	}
	return func(yield func(Type) bool) {
		for _, i := range p.index.declaredTypes[id] {
			if !yield(p.Types[i]) {
				return
			}
		}
	}
}

// These borrowed buckets narrow scans only. Raw callers still filter all rows.
func (p IndexedProgram) namedEntries(s Scope, name string) []ScopeEntry {
	if p.index == nil {
		return s.Entries
	}
	entries := p.index.entries[scopedFunctionName{s.ID, name}]
	if p.delta != nil && name == "new" {
		entries = slices.Clip(entries)
		for _, r := range p.delta.rows {
			if r.decl.Scope == s.ID {
				entries = append(entries, ScopeEntry{Name: name, Declaration: r.decl.ID})
			}
		}
	}
	return entries
}
func (p IndexedProgram) namedAliases(id ScopeID, name string) []ImportAlias {
	if p.index == nil {
		return p.ImportAliases
	}
	return p.index.aliases[scopedFunctionName{id, name}]
}
func (p IndexedProgram) namedImports(m Module, name string) []ImportBinding {
	if p.index == nil {
		return m.Imports
	}
	return p.index.imports[moduleSpelling{m.ID, name}]
}

func (p IndexedProgram) findTypeAlias(id DeclID) (TypeAlias, bool) {
	if p.index == nil {
		return p.Aliases.Find(id)
	}
	return row(p.Aliases, p.index.typeAliases, id)
}

// indexedNominals mirrors functionVisibilityDistance for non-callable declarations.
// FindTypeCandidates has already checked the ancestry for cycles. A parameter
// blocks further same-module routes, but not imports from a different module.
func (p IndexedProgram) indexedNominals(scope ScopeID, name string, best int, matches []TypeID) []TypeID {
	x := p.index
	var rows []int
	add := func(distance int, positions []int) {
		if len(positions) == 0 || distance > best {
			return
		}
		if distance < best {
			best = distance
			matches = matches[:0]
			rows = rows[:0]
		}
		rows = append(rows, positions...)
	}
	caller, ok := p.findScope(scope)
	if !ok {
		add(0, x.nominals[scopedFunctionName{scope, name}])
	}
	module := caller.Module
	blocked := false
	for distance := 0; ok && distance <= best; distance++ {
		key := scopedFunctionName{caller.ID, name}
		if !blocked && caller.Module == module {
			add(distance, x.nominals[key])
		}
		for _, id := range x.canonicalAliases[key] {
			decl, _ := p.findDeclaration(id)
			if owner, found := p.findScope(decl.Scope); found && (!blocked || owner.Module != module) {
				add(distance, x.byTypeDecl[id])
			}
		}
		if !caller.Parent.Valid() || distance >= best {
			break
		}
		if !blocked && caller.Function.Valid() && x.typeBlockers[parameterSpelling{caller.Function, name}] {
			_, blocked = p.bodyScopeFunction(caller)
		}
		caller, ok = p.findScope(caller.Parent)
	}
	for _, i := range x.functionNominals[name] {
		decl, _ := p.findDeclaration(p.Types[i].Declaration)
		if distance, visible := p.functionVisibilityDistance(scope, name, decl); visible {
			add(distance, []int{i})
		}
	}
	// Multiple routes to a row are one match; duplicate rows remain distinct.
	slices.Sort(rows)
	for _, i := range slices.Compact(rows) {
		matches = append(matches, p.Types[i].ID)
	}
	return matches
}
