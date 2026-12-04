package ir

import "strings"

// EffectKind identifies whether a function may perform effects.
type EffectKind uint8

const (
	EffectPure EffectKind = iota + 1
	Effectful
)

// Valid reports whether the effect kind is recognized.
func (e EffectKind) Valid() bool {
	return e >= EffectPure && e <= Effectful
}

// FunctionParameter describes one named parameter in declaration order.
type FunctionParameter struct {
	Name string
	Type TypeID
}

// Valid reports whether the parameter has a name and type.
func (p FunctionParameter) Valid() bool {
	return strings.TrimSpace(p.Name) != "" && p.Type.Valid()
}

// OperationRequirement is a compile-time function signature a generic
// declaration depends on. Name does not identify a resolved function; Origin
// points to the contract member or body operation that introduced it.
type OperationRequirement struct {
	Name       string
	Parameters []TypeID
	Result     TypeID
	Effect     EffectKind
	Origin     Origin
}

// Valid reports whether the required signature and source origin are present.
func (r OperationRequirement) Valid() bool {
	if strings.TrimSpace(r.Name) == "" || !r.Result.Valid() || !r.Effect.Valid() || !r.Origin.Valid() {
		return false
	}
	for _, parameter := range r.Parameters {
		if !parameter.Valid() {
			return false
		}
	}
	return true
}

// Function records source-level callable metadata. Parameter schemas and
// specialization keys are added separately.
type Function struct {
	ID                FunctionID
	Declaration       DeclID
	Parameters        []FunctionParameter
	Result            TypeID
	Effect            EffectKind
	Generic           bool // Set by generic analysis; parsed ordinary parameters do not imply genericity.
	GenericParameters []string
	Requirements      []OperationRequirement
	Any               bool // Set when a parsed formal parameter has the open any type.
	Cast              bool
	Origin            Origin
}

// Valid reports whether the function and its requirements are locally valid.
func (f Function) Valid() bool {
	if !f.ID.Valid() || !f.Declaration.Valid() || !f.Effect.Valid() || !f.Origin.Valid() ||
		f.Generic && f.Any || !f.Generic && len(f.Requirements) != 0 {
		return false
	}
	for _, requirement := range f.Requirements {
		if !requirement.Valid() {
			return false
		}
	}
	return true
}
