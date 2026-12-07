package ir

import "strings"

// ReferenceExpr represents a direct semantic reference to an existing
// declaration. Resolution may additionally identify the function or value
// identity; neither implies a copy or allocation.
type ReferenceExpr struct {
	ID                ExprID
	Scope             ScopeID
	Declaration       DeclID
	Function          FunctionID
	Value             ValueID
	Name              string // Source spelling for a plain function body's value reference.
	Qualifier         string // Local module binding for a qualified value reference.
	ImportPath        string // Decoded inline module path for an inline value reference.
	ImportPathLiteral string // Parser-decoded value for the inline module path.
	QualifierOrigin   Origin
	ImportBinding     BindingID
	ImportModule      ModuleID
	ImportOrigin      Origin // Origin of the local module import binding.
	Origin            Origin
}

// Valid reports whether the reference has an expression identity, scope, declaration,
// provenance, and at most one resolved runtime-facing identity.
func (r ReferenceExpr) Valid() bool {
	if !r.ID.Valid() || !r.Scope.Valid() || !r.Declaration.Valid() || !r.Origin.Valid() {
		return false
	}
	if r.Name != "" {
		span := r.Origin.Primary
		return !r.Function.Valid() && !r.Value.Valid() && r.ImportBinding.Valid() == (r.Qualifier != "") &&
			(r.ImportPath == "" || r.ImportModule.Valid() && r.ImportOrigin.Valid() && r.ImportPathLiteral != "" && r.ImportPathLiteral == r.ImportPath) && strings.TrimSpace(r.Name) == r.Name &&
			strings.TrimSpace(r.Qualifier) == r.Qualifier && !strings.Contains(r.Qualifier, ".") &&
			span.End > span.Start && uint32(len(r.Name)) == span.End-span.Start
	}
	return !(r.Function.Valid() && r.Value.Valid())
}
