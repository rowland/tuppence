package ir

// Default preserves a field/formal default expression together with the
// declaration environment in which that expression was collected.
type Default struct {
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
