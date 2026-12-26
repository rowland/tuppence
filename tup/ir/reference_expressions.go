package ir

import "strings"

// Literal metadata is populated only after contextual lowering of a literal.
// The source template remains untyped until ResolvedType and Constructor are set.

// ReferenceExpr represents a direct semantic reference to an existing
// declaration. Resolution may additionally identify the function or value
// identity; neither implies a copy or allocation.
type ReferenceExpr struct {
	constant             *constantUse
	Enum                 EnumReference
	ID                   ExprID
	Scope                ScopeID
	Declaration          DeclID
	Function             FunctionID
	Value                ValueID
	Name                 string // Source spelling for a plain function body's value reference.
	Qualifier            string // Local module binding for a qualified value reference.
	ImportPath           string // Decoded inline module path for an inline value reference.
	ImportPathLiteral    string // Parser-decoded value for the inline module path.
	QualifierOrigin      Origin
	ImportBinding        BindingID
	ImportModule         ModuleID
	ImportOrigin         Origin // Origin of the local module import binding.
	Literal              LiteralKind
	LiteralText          string
	LiteralValue         string // Decoded bytes for basic string literals.
	LiteralTemplate      bool
	InsertedDefault      bool // Implicit Int/Float construction, not an explicit call.
	LiteralAmbiguous     bool
	LiteralOutOfRange    bool
	LiteralApplicability IntegerLiteralApplicability
	LiteralNegated       bool
	ResolvedType         TypeID
	Constructor          FunctionID
	Adaptation           ArgumentAdaptation
	Origin               Origin
}

// Valid reports whether the reference has an expression identity, scope, declaration,
// provenance, and at most one resolved runtime-facing identity.
func (r ReferenceExpr) Valid() bool {
	if !r.ID.Valid() || !r.Scope.Valid() || !r.Origin.Valid() {
		return false
	}
	if c := r.constant; c != nil && (!r.InsertedDefault || !r.Literal.Valid() || c.use != r.Origin.Primary ||
		c.text != r.LiteralText || !c.definition.Valid() || c.negative != r.LiteralNegated ||
		c.definition.End <= c.definition.Start || c.spelling == "" || (c.computed && r.Literal != LiteralInteger) ||
		(!c.computed && c.definition.End-c.definition.Start != uint32(len(c.text)))) {
		return false
	}
	if r.Enum != (EnumReference{}) {
		return r.ResolvedType.Valid() && r.Enum.valid() &&
			r.Declaration == 0 && r.Function == 0 && r.Value == 0 && r.Name == "" && r.Qualifier == "" &&
			r.ImportPath == "" && r.ImportPathLiteral == "" && !r.QualifierOrigin.Valid() &&
			r.ImportBinding == 0 && r.ImportModule == 0 && !r.ImportOrigin.Valid() &&
			r.Literal == 0 && r.LiteralText == "" && r.LiteralValue == "" && !r.LiteralTemplate &&
			!r.InsertedDefault && !r.LiteralAmbiguous && !r.LiteralOutOfRange &&
			r.LiteralApplicability == (IntegerLiteralApplicability{}) && !r.LiteralNegated && r.Constructor == 0 && r.Adaptation == 0
	}
	if r.InsertedDefault && !r.Literal.Valid() {
		return false
	}
	if r.Literal.Valid() {
		if r.Literal == LiteralBoolean && ((r.LiteralText != "true" && r.LiteralText != "false") || r.LiteralNegated || r.LiteralOutOfRange || r.LiteralApplicability != (IntegerLiteralApplicability{})) {
			return false
		}
		if r.Literal == LiteralString {
			decoded, ok := decodeStringLiteral(r.LiteralText)
			if !ok || decoded != r.LiteralValue || r.LiteralNegated || r.LiteralOutOfRange ||
				(r.InsertedDefault && r.LiteralAmbiguous) || r.LiteralApplicability != (IntegerLiteralApplicability{}) {
				return false
			}
		} else if r.LiteralValue != "" {
			return false
		}
		return r.Declaration == 0 && !r.Function.Valid() && !r.Value.Valid() && r.Name == "" && r.Qualifier == "" &&
			r.ImportPath == "" && !r.ImportBinding.Valid() && !r.ImportModule.Valid() && !r.ImportOrigin.Valid() &&
			r.LiteralTemplate && strings.TrimSpace(r.LiteralText) == r.LiteralText && r.LiteralText != "" &&
			r.ResolvedType.Valid() && r.Constructor.Valid() && r.Adaptation == AdaptLiteral
	}
	if r.LiteralValue != "" || !r.Declaration.Valid() {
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
