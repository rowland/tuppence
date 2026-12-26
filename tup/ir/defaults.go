package ir

// Default preserves a field/formal default expression together with the
// declaration environment in which that expression was collected.
type Default struct {
	spelling        string
	definition      Span // Literal initializer when the default names a constant.
	ID              DefaultID
	Expression      ExprID
	InsertedDefault bool
	Scope           ScopeID
	Origin          Origin
}

// Valid reports whether the default has a complete identity and provenance.
func (d Default) Valid() bool {
	return d.ID.Valid() && d.Expression.Valid() && d.Scope.Valid() && d.Origin.Valid()
}

// DefaultTable stores field/formal default metadata in deterministic order.
type DefaultTable []Default

func nextDefaultID(defaults DefaultTable) DefaultID {
	var next DefaultID = 1
	for _, defaultValue := range defaults {
		if defaultValue.ID >= next {
			next = defaultValue.ID + 1
		}
	}
	return next
}

// Find returns the default with the requested identity.
func (t DefaultTable) Find(id DefaultID) (Default, bool) {
	for _, defaultValue := range t {
		if defaultValue.ID == id {
			return defaultValue, true
		}
	}
	return Default{}, false
}

// Valid reports whether every default is valid and IDs are unique.
func (t DefaultTable) Valid() bool {
	seen := make(map[DefaultID]struct{}, len(t))
	for _, defaultValue := range t {
		if !defaultValue.Valid() {
			return false
		}
		if _, exists := seen[defaultValue.ID]; exists {
			return false
		}
		seen[defaultValue.ID] = struct{}{}
	}
	return true
}

func defaultRecord(id DefaultID, expr ReferenceExpr) Default {
	var definition Span
	var spelling string
	if expr.constant != nil {
		definition = expr.constant.definition
		spelling = expr.constant.spelling
	}
	return Default{definition: definition, spelling: spelling, ID: id, Expression: expr.ID, InsertedDefault: expr.InsertedDefault, Scope: expr.Scope, Origin: expr.Origin}
}

// Check declaration evidence before trusting a default at any call site.
// A generated constructor has the same slot provenance as a written formal.
func (p IndexedProgram) validDeclaredDefaults(fn Function) bool {
	if fn.defaultSpans == nil {
		// Legacy non-enum signatures can lack declaration spans. Check both
		// the slot and its expression so erasing one marker cannot opt in.
		for _, param := range fn.Parameters {
			if !param.Default.Valid() {
				continue
			}
			if typ, ok := p.findType(param.Type); ok && typ.Members != nil {
				return false
			}
			if d, ok := p.Defaults.Find(param.Default); ok {
				if e, found := p.Expressions.Find(d.Expression); found && (e.Enum != (EnumReference{}) || e.constant != nil || d.definition.Valid()) {
					return false
				}
			}
		}
		return true
	}
	if len(fn.defaultSpans) != len(fn.Parameters) {
		return false
	}
	for i, span := range fn.defaultSpans {
		param := fn.Parameters[i]
		if span.Valid() != param.Default.Valid() {
			return false
		}
		if !span.Valid() {
			continue
		}
		d, ok := p.Defaults.Find(param.Default)
		if !ok || d.Origin.Primary != span {
			return false
		}
		e, ok := p.Expressions.Find(d.Expression)
		if !ok || !d.Valid() || !e.Valid() || !d.matchesSource(e) || e.Origin.Primary != span || e.Scope != d.Scope ||
			e.ResolvedType != param.Type || e.InsertedDefault != d.InsertedDefault {
			return false
		}
		if e.Literal.Valid() {
			continue
		}
		owner, exists := p.findDeclaration(fn.Declaration)
		if !exists || owner.Scope != d.Scope || !fn.Origin.Primary.contains(span) ||
			!p.validEnumReference(d.Scope, param.Type, e.Enum) {
			return false
		}
	}
	return true
}

func (d Default) matchesSource(e ReferenceExpr) bool {
	if e.constant == nil {
		return d.definition == (Span{}) && d.spelling == ""
	}
	return d.definition.Valid() && d.definition == e.constant.definition && d.spelling == e.constant.spelling
}
