package ir

// ReferenceExpr represents a direct semantic reference to an existing
// declaration. Resolution may additionally identify the function or value
// identity; neither implies a copy or allocation.
type ReferenceExpr struct {
	ID          ExprID
	Scope       ScopeID
	Declaration DeclID
	Function    FunctionID
	Value       ValueID
	Name        string // Source spelling for a plain function body's selective value reference.
	Origin      Origin
}

// Valid reports whether the reference has an expression identity, scope, declaration,
// provenance, and at most one resolved runtime-facing identity.
func (r ReferenceExpr) Valid() bool {
	if !r.ID.Valid() || !r.Scope.Valid() || !r.Declaration.Valid() || !r.Origin.Valid() {
		return false
	}
	if r.Name != "" {
		span := r.Origin.Primary
		return !r.Function.Valid() && !r.Value.Valid() && span.End > span.Start && uint32(len(r.Name)) == span.End-span.Start
	}
	return !(r.Function.Valid() && r.Value.Valid())
}
