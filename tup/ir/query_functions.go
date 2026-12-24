package ir

import (
	"iter"
	"slices"
)

// A route identifies a table position, not a selected overload. Keep outer
// routes until applicability has run, even when an inner bucket is nonempty.
type functionRoute struct{ position, distance int }

type memberName struct {
	owner DeclID
	name  string
}

type castPair struct{ source, target TypeID }

type functionNames struct {
	casts            map[castPair][]int
	aliasesByDecl    map[DeclID][]int
	selectiveByScope map[ScopeID][]ImportAlias
	owned            map[memberName][]int
	exports          map[moduleSpelling][]int
	direct           map[scopedFunctionName][]int
	canonical        map[scopedFunctionName][]ImportAlias
}

func (x *functionNames) buildFunctions(p IndexedProgram) {
	x.direct = make(map[scopedFunctionName][]int)
	x.owned = make(map[memberName][]int)
	x.exports = make(map[moduleSpelling][]int)
	x.canonical = make(map[scopedFunctionName][]ImportAlias)
	x.casts = make(map[castPair][]int)
	x.aliasesByDecl = make(map[DeclID][]int)
	x.selectiveByScope = make(map[ScopeID][]ImportAlias)
	for i, a := range p.ImportAliases {
		if a.Declaration.Valid() {
			x.aliasesByDecl[a.Declaration] = append(x.aliasesByDecl[a.Declaration], i)
		}
		for _, id := range a.Overloads {
			x.aliasesByDecl[id] = append(x.aliasesByDecl[id], i)
		}
		if a.Source == ImportAliasSourceSelective {
			if a.Declaration.Valid() {
				x.selectiveByScope[a.Scope] = append(x.selectiveByScope[a.Scope], a)
			}
			continue
		}
		d, ok := p.findDeclaration(a.Declaration)
		if !ok || d.Name == a.LocalName || (a.Source == ImportAliasSourceProlog && d.Kind == DeclFunction) {
			continue
		}
		k := scopedFunctionName{a.Scope, d.Name}
		x.canonical[k] = append(x.canonical[k], a)
	}
	for i, f := range p.Functions {
		if f.Cast && f.Effect == EffectPure && len(f.Parameters) == 1 {
			key := castPair{f.Parameters[0].Type, f.Result}
			x.casts[key] = append(x.casts[key], i)
		}
		d, ok := p.findDeclaration(f.Declaration)
		if !ok {
			continue
		}
		if d.OwnerType.Valid() {
			k := memberName{d.OwnerType, d.Name}
			x.owned[k] = append(x.owned[k], i)
			continue
		}
		k := scopedFunctionName{d.Scope, d.Name}
		x.direct[k] = append(x.direct[k], i)
		if s, ok := p.findScope(d.Scope); ok && d.Exported {
			key := moduleSpelling{s.Module, d.Name}
			x.exports[key] = append(x.exports[key], i)
		}
	}
}

// A nil bucket on an indexed snapshot means no candidates, not a raw scan.
func (p IndexedProgram) functionPositions(bucket []int) iter.Seq[int] {
	if p.index != nil {
		return slices.Values(bucket)
	}
	return func(yield func(int) bool) {
		n := len(p.Functions)
		if p.delta != nil {
			n += len(p.delta.rows)
		}
		for i := range n {
			if !yield(i) {
				return
			}
		}
	}
}

func (p IndexedProgram) declarationAliases(id DeclID) iter.Seq[ImportAlias] {
	if p.index == nil || !id.Valid() {
		return slices.Values(p.ImportAliases)
	}
	return func(yield func(ImportAlias) bool) {
		for _, i := range p.index.aliasesByDecl[id] {
			if !yield(p.ImportAliases[i]) {
				return
			}
		}
	}
}

// visibleFunctions yields positions and lexical distances in table order.
func (p IndexedProgram) visibleFunctions(c CallExpr) iter.Seq2[int, int] {
	return func(yield func(int, int) bool) {
		if p.index == nil {
			p.scanVisible(c, yield)
			return
		}
		owner := p.callConstructorType(c)
		if c.Constructed.Valid() {
			v, ok := p.findType(c.Constructed)
			if !ok || v.Application == nil || v.Application.Base != owner {
				return
			}
			id := v.DefaultConstructor
			if p.delta != nil {
				for j, r := range p.delta.rows {
					if r.decl.ID == id {
						yield(len(p.Functions)+j, 0)
						return
					}
				}
			}
			if _, exists := p.findDeclaration(id); !exists {
				return
			}
			if i, found := p.index.byDeclaration[id]; found && !yield(i, 0) {
				return
			}
			for _, i := range p.index.extraSignatures[id] {
				if !yield(i, 0) {
					return
				}
			}
			return
		}
		if owner.Valid() {
			name := c.Name
			if c.Qualifier == "" {
				name = "new"
			}
			for _, i := range p.ownedPositions(memberName{p.memberOwner(owner), name}) {
				if !yield(i, 0) {
					return
				}
			}
			return
		}
		if c.Qualifier != "" {
			if m := p.qualifiedImportTarget(c.Scope, c.Qualifier); m.Valid() {
				for _, i := range p.index.exports[moduleSpelling{m, c.Name}] {
					if !yield(i, 0) {
						return
					}
				}
			}
			return
		}
		if c.hasReceiver() {
			if len(c.Arguments) == 0 {
				return
			}
			typ, ok := p.findType(p.receiverTypeID(c))
			caller, known := p.findScope(c.Scope)
			// Same-module providers may also be private.
			if !ok || !known || caller.Module == p.receiverHome(typ) {
				p.scanVisible(c, yield)
				return
			}
		}
		for _, r := range p.lexicalRoutes(c) {
			if !yield(r.position, r.distance) {
				return
			}
		}
	}
}

func (p IndexedProgram) scanVisible(c CallExpr, yield func(int, int) bool) {
	scan := p.callScan(c)
	for i, fn := range p.Functions {
		d, ok := p.findDeclaration(fn.Declaration)
		if !ok || !scan.possible(d) {
			continue
		}
		if distance, visible := p.callVisibilityForOwner(c, d, scan.owner); visible && !yield(i, distance) {
			return
		}
	}
}

// A callback is a lexical name, not a constructor head.
func (p IndexedProgram) callbackRoutes(scope ScopeID, name string) iter.Seq2[int, int] {
	return func(yield func(int, int) bool) {
		if p.index != nil {
			for _, r := range p.lexicalRoutes(CallExpr{Scope: scope, Name: name}) {
				if !yield(r.position, r.distance) {
					return
				}
			}
			return
		}
		for i, f := range p.Functions {
			d, ok := p.findDeclaration(f.Declaration)
			if !ok {
				continue
			}
			if distance, visible := p.functionVisibilityDistance(scope, name, d); visible && !yield(i, distance) {
				return
			}
		}
	}
}

func (p IndexedProgram) lexicalRoutes(c CallExpr) []functionRoute {
	var routes []functionRoute
	current, ok := p.findScope(c.Scope)
	if !ok {
		current.ID = c.Scope
	} // partial snapshots allow a direct match
	module := current.Module
	blocked, shadow := false, false
	visited := make(map[ScopeID]bool)
	for depth := 0; ; depth++ {
		if visited[current.ID] {
			break
		}
		visited[current.ID] = true
		if !blocked && current.Module == module {
			for _, i := range p.index.direct[scopedFunctionName{current.ID, c.Name}] {
				routes = append(routes, functionRoute{i, depth})
			}
		}
		if ok && len(p.ImportAliases) > 0 {
			routes = p.aliasRoutes(routes, current, c.Name, depth, module, blocked, shadow)
		}
		if !current.Parent.Valid() {
			break
		}
		if !shadow && len(p.ImportAliases) > 0 {
			shadow = p.nonCallableShadow(current, c.Name)
		}
		if current.Function.Valid() && p.index.typeBlockers[parameterSpelling{current.Function, c.Name}] {
			if _, found := p.bodyScopeFunction(current); found {
				blocked, shadow = true, true
			}
		}
		current, ok = p.findScope(current.Parent)
		if !ok {
			break
		}
	}
	// A home export may also have a lexical route. Keep its best distance.
	if c.hasReceiver() && len(c.Arguments) > 0 {
		typ, _ := p.findType(p.receiverTypeID(c))
		home := p.receiverHome(typ)
		for _, i := range p.index.exports[moduleSpelling{home, c.Name}] {
			d, ok := p.findDeclaration(p.Functions[i].Declaration)
			if ok && p.receiverModuleProviderVisible(c, home, d) {
				routes = append(routes, functionRoute{i, -1})
			}
		}
	}
	// Restore function table order, never declaration or alias order.
	slices.SortFunc(routes, func(a, b functionRoute) int {
		if a.position == b.position {
			return a.distance - b.distance
		}
		return a.position - b.position
	})
	return slices.CompactFunc(routes, func(a, b functionRoute) bool { return a.position == b.position })
}

func (p IndexedProgram) aliasRoutes(routes []functionRoute, s Scope, name string, depth int, module ModuleID, blocked, shadow bool) []functionRoute {
	add := func(id DeclID, a ImportAlias, valid bool, overload bool) {
		d, found := p.findDeclaration(id)
		if !found || d.OwnerType.Valid() {
			return
		}
		owner, found := p.findScope(d.Scope)
		if !found || (blocked && owner.Module == module && d.Name == name) {
			return
		}
		if d.Kind == DeclFunction && a.Source == ImportAliasSourceProlog && shadow {
			return
		}
		if !overload && d.Kind != DeclFunction {
			if d.Name != name {
				return
			}
		} else if !valid {
			return
		}
		if i, ok := p.index.byDeclaration[id]; ok {
			routes = append(routes, functionRoute{i, depth})
		}
		for _, i := range p.index.extraSignatures[id] {
			routes = append(routes, functionRoute{i, depth})
		}
	}
	key := scopedFunctionName{s.ID, name}
	for _, a := range p.index.canonical[key] {
		add(a.Declaration, a, p.validImportAliasBinding(a), false)
	}
	for _, a := range p.index.aliases[key] {
		valid := p.validImportAliasBinding(a)
		if a.Source != ImportAliasSourceSelective {
			add(a.Declaration, a, valid, false)
		}
		for _, id := range a.Overloads {
			add(id, a, valid, true)
		}
	}
	return routes
}

func (p IndexedProgram) nonCallableShadow(s Scope, name string) bool {
	count, _, alias := p.lexicalNameBindings(s, name)
	for _, entry := range p.namedEntries(s, name) {
		if entry.Name != name { // Unindexed snapshots return all scope entries.
			continue
		}
		if d, ok := p.findDeclaration(entry.Declaration); ok && d.Kind == DeclFunction {
			count--
		}
	}
	if len(alias.Overloads) > 0 && p.validImportAliasBinding(alias) {
		count--
	}
	return count != 0
}
