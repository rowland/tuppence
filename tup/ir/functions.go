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

// FunctionParameter describes one parameter in declaration order.
type FunctionParameter struct {
	RestArray TypeID // Body-visible []T for a packed formal only.
	Rest      bool   // Type is the element accepted per positional argument.
	Name      string // Source label; empty for a positional-only formal.
	Type      TypeID
	Storage   StorageKind // Internal representation input, mutually exclusive with Type.
	Default   DefaultID   // Optional field/formal default; zero means required.
}

// Valid reports whether the parameter has exactly one input representation and a usable label.
func (p FunctionParameter) Valid() bool {
	if p.Rest != p.RestArray.Valid() || p.Rest && (p.Default != 0 || p.Storage != 0) {
		return false
	}
	return (p.Type.Valid() && p.Storage == 0 || !p.Type.Valid() && p.Storage.Valid() && p.Default == 0) && (p.Name == "" || p.Name != "_" && strings.TrimSpace(p.Name) != "")
}

// namedParameterIndex never treats a positional-only formal as named.
func namedParameterIndex(parameters []FunctionParameter, name string) int {
	if name != "" && name != "_" {
		for i, parameter := range parameters {
			if parameter.Name == name {
				return i
			}
		}
	}
	return -1
}

// OperationRequirement is a compile-time function signature a generic
// declaration depends on. Name does not identify a resolved function; Origin
// points to the contract member or body operation that introduced it.
type OperationRequirement struct {
	// For !T, Result is the success term T. Substitute it before matching
	// the provider's error union; never treat !T as an implicit T.
	Fallible   bool
	Name       string
	Parameters []TypeID
	// Literals is absent for type-only signatures. Otherwise it parallels
	// Parameters: each zero type denotes an exact, untyped integer argument.
	Literals []CallArgument
	Result   TypeID
	Effect   EffectKind
	Origin   Origin
	UFCS     bool // Prefer providers in the home module of parameter zero.
}

// Valid reports whether the required signature and source origin are present.
func (r OperationRequirement) Valid() bool {
	if strings.TrimSpace(r.Name) == "" || !r.Result.Valid() || !r.Effect.Valid() || !r.Origin.Valid() || (r.UFCS && len(r.Parameters) == 0) {
		return false
	}
	if len(r.Literals) != 0 && len(r.Literals) != len(r.Parameters) {
		return false
	}
	hasLiteral := false
	for i, parameter := range r.Parameters {
		if parameter.Valid() {
			if len(r.Literals) != 0 && r.Literals[i] != (CallArgument{}) {
				return false
			}
			continue
		}
		if len(r.Literals) == 0 || i == 0 && r.UFCS {
			return false
		}
		a := r.Literals[i]
		l := a.IntegerLiteral
		if l == nil || l.Origin.Primary.File != r.Origin.Primary.File || !a.Valid() {
			return false
		}
		// No labels, defaulting state or other call-site metadata in a signature.
		want := CallArgument{
			Literal: LiteralInteger, LiteralTemplate: true, IntegerLiteral: l,
			LiteralApplicability: l.Applicability(), LiteralNegated: a.LiteralNegated,
		}
		if a != want {
			return false
		}
		s := l.Origin.Primary
		if s.End-s.Start != uint32(len(l.Text)) || a.LiteralNegated && s.Start == 0 {
			return false
		}
		hasLiteral = true
	}
	return hasLiteral == (len(r.Literals) != 0)
}

// FieldProjectionRequirement is a compile-time constraint that Receiver have
// a named tuple field of type Result. Origin points to the field access or
// contract member. Ordinal selectors are not represented yet.
type FieldProjectionRequirement struct {
	Receiver TypeID
	Name     string
	Result   TypeID
	Origin   Origin
}

// Valid reports whether the projection has both type terms, a name and an origin.
func (r FieldProjectionRequirement) Valid() bool {
	return r.Receiver.Valid() && strings.TrimSpace(r.Name) != "" && r.Result.Valid() && r.Origin.Valid()
}

// Function records source-level callable metadata. Parameter schemas and
// specialization keys are added separately.
type Function struct {
	arrayRelay           *genericArrayRelay
	relaySource          *arrayRelaySource
	relayAliases         *relayBindings
	loop                 *CheckedLoop
	selection            *CheckedSwitch
	Conditional          *CheckedConditional
	StraightLine         *CheckedBody     // nil outside the checked straight-line subset
	OpenCalls            []OpenCall       // Definition-site calls with symbolic arguments, not concrete call sites.
	openSyntax           []openCallSyntax // Independent of executable loop eligibility.
	ID                   FunctionID
	Declaration          DeclID
	Parameters           []FunctionParameter
	defaultSpans         []Span // Declaration-only literal positions, indexed by formal when present.
	Result               TypeID
	ResultPending        bool // The source requests result inference and no result type is known yet.
	Effect               EffectKind
	Generic              bool // Set by generic analysis; parsed ordinary parameters do not imply genericity.
	GeneratedConstructor bool // Compiler-generated field-mirroring constructor provenance.
	// OverloadSelectors is the canonical return-first selector identity for this
	// overload: result type followed by formal parameter types in order.
	OverloadSelectors []TypeID
	GenericParameters []string
	Requirements      []OperationRequirement
	FieldRequirements []FieldProjectionRequirement
	Any               bool // Set when a parsed formal parameter has the open any type.
	Cast              bool
	Storage           StorageKind // Internal storage descriptor for an ordinary literal constructor.
	BodyReference     ExprID      // Direct imported value use; not a lowered return or result type.
	// BodyTuple is a positional tuple of direct references, in source order.
	// A non-nil value with no members is the empty tuple. It is not a result type.
	BodyTuple          *TupleBody
	ArrayLocals        []ArrayLocal
	ArrayTransfers     []ArrayTransfer
	ArrayGuards        []ArrayGuard
	DeclaredArrayUnion bool             // The signature permits a subset of its alternatives.
	ArrayTailParameter string           // Formal returned directly or through an immutable alias.
	ArrayTail          TypeID           // Concrete normal exit when its type ID differs from the result.
	ArrayReturn        *ArrayCallReturn // Direct call, not a named local or a constructor.
	ReturnedArray      uint32           // Initializer offset within this function, zero for non-local results.
	BodyArray          *ArrayInit       // Direct array construction, not a sequence of appends.
	// BodyConstructor is the generated or default constructor that semantically
	// wraps BodyTuple members into the declared result type.
	BodyConstructor FunctionID
	// BodyCall is the unresolved constructor call that builds the result value.
	BodyCall ExprID
	Origin   Origin
}

// TupleBody retains the source order of a tuple body. LogicalSlots is nil
// for a positional tuple, where slot i is source index i. For a numeric-labeled
// tuple it maps each logical slot to a source index.
type TupleBody struct {
	Members      []ExprID
	LogicalSlots []uint32
	// Nested is parallel to Members. When Nested[i] is non-nil, that slot is a
	// nested tuple body and Members[i] is not used.
	Nested []*TupleBody
	// NestedCall is parallel to Members. When Nested[i] is non-nil, NestedCall[i]
	// is the constructor CallExpr that builds that nested slot.
	NestedCall []ExprID
}

// Valid reports whether the function and its requirements are locally valid.
func (f Function) Valid() bool {
	if f.relayAliases != nil && f.arrayRelay == nil && f.ArrayReturn == nil {
		return false
	}
	if (f.arrayRelay == nil) != (f.relaySource == nil) {
		return false
	}
	if b := f.selection; b != nil && (b.owner != f.ID || f.Effect != EffectPure || f.Result != b.Result ||
		f.Generic && (len(f.GenericParameters) != 1 || len(f.Requirements) == 0) || len(f.FieldRequirements)+len(f.OpenCalls) != 0 || f.Cast || f.Conditional != nil) {
		return false
	}
	if f.Conditional != nil && (f.Conditional.Owner != f.ID || f.Generic && (len(f.GenericParameters) != 1 || len(f.Requirements) == 0 || f.Effect != EffectPure || f.Cast)) {
		return false
	}
	if b := f.loop; b != nil && (b.owner != f.ID || f.Effect != EffectPure || f.Cast || f.Conditional != nil || f.selection != nil ||
		f.Generic && (len(f.GenericParameters) != 1 || len(f.Requirements) == 0 || len(f.FieldRequirements) != 0) ||
		len(b.Initial) == 0 || len(b.Initial) != len(b.Step) || len(b.names) != len(b.Initial) ||
		b.Result < 0 || b.Result >= len(b.Initial)) {
		return false
	}
	if f.arrayRelay != nil && (!f.Generic || f.Effect != EffectPure || f.Cast || f.loop != nil || f.selection != nil || f.Conditional != nil || len(f.Requirements)+len(f.FieldRequirements)+len(f.OpenCalls) != 0) {
		return false
	}
	if (f.Conditional != nil || f.selection != nil || f.loop != nil || f.arrayRelay != nil) && (!f.Result.Valid() || f.Any ||
		f.GeneratedConstructor || f.Storage != 0 || f.StraightLine != nil || f.BodyReference != 0 ||
		f.BodyCall != 0 || f.BodyConstructor != 0 || f.BodyTuple != nil || f.BodyArray != nil ||
		f.ArrayReturn != nil || f.ArrayTail != 0 || f.ArrayTailParameter != "" || f.ReturnedArray != 0 ||
		f.DeclaredArrayUnion || len(f.ArrayLocals)+len(f.ArrayTransfers)+len(f.ArrayGuards) != 0) {
		return false
	}
	if !f.ID.Valid() || !f.Declaration.Valid() || !f.Effect.Valid() || !f.Origin.Valid() ||
		f.ResultPending && f.Result.Valid() || f.Generic && f.Any || !f.Generic && (len(f.OpenCalls) != 0 || len(f.Requirements) != 0 || len(f.FieldRequirements) != 0) {
		return false
	}
	if f.Storage != 0 && (!f.Storage.Valid() || f.ResultPending || f.Generic || f.Cast || f.Effect != EffectPure || len(f.Parameters) != 1 || !f.Result.Valid() || !(f.Parameters[0].Type == f.Result && f.Parameters[0].Storage == 0 || f.Parameters[0].Storage == f.Storage && f.Parameters[0].Valid())) {
		return false
	}
	for i, parameter := range f.Parameters {
		if parameter.Rest && (i < len(f.Parameters)-2 || i+1 < len(f.Parameters) && f.Parameters[i+1].Rest || !parameter.Valid() || f.Cast || f.GeneratedConstructor || f.Storage != 0) {
			return false
		}
		if parameter.Storage != 0 && (f.Storage == 0 || f.Any || !parameter.Valid()) {
			return false
		}
	}
	for _, requirement := range f.Requirements {
		if !requirement.Valid() {
			return false
		}
	}
	for _, requirement := range f.FieldRequirements {
		if !requirement.Valid() {
			return false
		}
	}
	return true
}
