package ir

import (
	"strings"

	"github.com/rowland/tuppence/tup/tok"
)

// TypeKind identifies semantic type categories. Storage characteristics are
// represented separately by StorageKind.
type TypeKind uint8

const (
	TypeNominal TypeKind = iota + 1
	TypeArray
	TypeTuple
	TypeUnion
	TypeImplicitNil // Nil leaf for signatures built without the core library.
	TypeAny
	TypeGenericParameter // A compile-time term owned by a function or type declaration.
	TypeProjectionTerm   // Anonymous intermediate result of a field requirement.
	TypeCallable         // Inline function signature; named callable types remain nominal.
	TypeOpenError        // The inferred error set, not a concrete error declaration.
)

// Valid reports whether the type kind is recognized.
func (k TypeKind) Valid() bool {
	return k >= TypeNominal && k <= TypeOpenError
}

// StorageKind identifies backend-relevant representation characteristics, not
// language-level behavior or standard-library operations.
type StorageKind uint8

const (
	StorageI8 StorageKind = iota + 1
	StorageI16
	StorageI32
	StorageI64
	StorageU8
	StorageU16
	StorageU32
	StorageU64
	StorageF16
	StorageF32
	StorageF64
	StorageV128
	StoragePTR
	StorageBytes
	StorageBOOL // internal.BOOL, not the library type Bool
)

// Valid reports whether the storage kind is recognized.
func (k StorageKind) Valid() bool {
	return k >= StorageI8 && k <= StorageBOOL
}

// StorageType describes representation only. Arithmetic, comparison, and
// other behavior belong to Tuppence declarations and library functions.
type StorageType struct {
	Kind StorageKind
}

// Valid reports whether the storage descriptor has a recognized kind.
func (s StorageType) Valid() bool {
	return s.Kind.Valid()
}

// Type describes a semantic type or a compile-time type term. For generic
// parameters, Declaration owns the binder; projection terms belong to functions.
type Type struct {
	Members        []EnumMember // Only for nominal enums.
	Application    *TupleApplication
	Template       *TupleTemplate
	Callable       *CallableSignature // named function reference, including its effect
	Truth          TruthMode
	IsError        bool // declared with error(...), distinct from a fallible union
	ID             TypeID
	Name           string
	Kind           TypeKind
	Declaration    DeclID
	HomeModule     ModuleID
	Representation StorageKind // sole ordinal field of a declared scalar wrapper
	// DefaultConstructor identifies the generated field-matching constructor.
	// It is a declaration identity; callable shape is checked at the snapshot boundary.
	DefaultConstructor DeclID
	Element            TypeID
	Elements           []TypeID
	ElementNames       []string    // Tuple only; nil for ordinal tuples, otherwise indexed like Elements.
	ElementDefaults    []DefaultID // Tuple only; indexed like Elements, zero for required fields.
	FixedLength        bool
	Length             uint64
	Origin             Origin
}

// Valid reports whether the type has the required identity and source data.
func (t Type) Valid() bool {
	if t.Members != nil && (t.Kind != TypeNominal || t.Representation != 0 || t.Template != nil || t.Callable != nil || t.DefaultConstructor != 0 || !validEnumMembers(t.Members)) {
		return false
	}
	if t.Truth > TruthPredicate || t.IsError && (t.Kind != TypeTuple || t.Truth != TruthFalse) {
		return false
	}
	if t.Representation != 0 && (t.Kind != TypeNominal || t.Representation.ScalarName() == "") {
		return false
	}
	if !t.ID.Valid() || !t.Kind.Valid() || !t.Origin.Valid() {
		return false
	}
	if t.ElementNames != nil && (t.Kind != TypeTuple || !validTupleElementNames(t.ElementNames, len(t.Elements))) {
		return false
	}
	if t.ElementDefaults != nil && (t.Kind != TypeTuple || len(t.ElementDefaults) != len(t.Elements)) {
		return false
	}
	if t.Kind == TypeArray {
		return strings.TrimSpace(t.Name) == "" && t.Element.Valid() && t.Elements == nil && (!t.FixedLength && t.Length == 0 || t.FixedLength) && !t.Declaration.Valid() && !t.HomeModule.Valid()
	}
	if t.Application != nil && t.Kind != TypeTuple || t.Template != nil && t.Kind != TypeNominal {
		return false
	}
	if t.Kind == TypeTuple {
		return strings.TrimSpace(t.Name) == "" && t.Elements != nil && !t.Element.Valid() && !t.FixedLength && t.Length == 0 && t.Declaration.Valid() == (t.Application != nil) && t.HomeModule.Valid() == (t.Application != nil)
	}
	if t.Kind == TypeUnion {
		return strings.TrimSpace(t.Name) == "" && len(t.Elements) > 0 && !t.Element.Valid() && !t.FixedLength && t.Length == 0 && !t.Declaration.Valid() && !t.HomeModule.Valid()
	}
	if t.Kind == TypeImplicitNil || t.Kind == TypeOpenError {
		return t.Name == "" && !t.Element.Valid() && t.Elements == nil && !t.FixedLength && t.Length == 0 && !t.Declaration.Valid() && !t.HomeModule.Valid() && t.Callable == nil && !t.DefaultConstructor.Valid() && t.Truth == TruthDefault
	}
	if t.Kind == TypeCallable && (t.Callable == nil || t.DefaultConstructor != 0) {
		return false
	}
	if t.Kind == TypeAny || t.Kind == TypeCallable {
		return strings.TrimSpace(t.Name) == "" && !t.Element.Valid() && t.Elements == nil && !t.FixedLength && t.Length == 0 && !t.Declaration.Valid() && !t.HomeModule.Valid()
	}
	if t.Kind == TypeGenericParameter {
		return strings.TrimSpace(t.Name) != "" && t.Declaration.Valid() && !t.HomeModule.Valid() && !t.Element.Valid() && t.Elements == nil && !t.FixedLength && t.Length == 0
	}
	if t.Kind == TypeProjectionTerm {
		return t.Name == "" && t.Declaration.Valid() && !t.HomeModule.Valid() && !t.Element.Valid() && t.Elements == nil && !t.FixedLength && t.Length == 0
	}
	return strings.TrimSpace(t.Name) != "" && t.Element == 0 && t.Elements == nil && !t.FixedLength && t.Length == 0 && t.Declaration.Valid() && t.HomeModule.Valid()
}

func validTupleElementNames(names []string, count int) bool {
	return names == nil || len(names) == count && invalidTupleElementName(names) < 0
}

// Returns the first invalid or repeated selectable field name.
func invalidTupleElementName(names []string) int {
	seen := make(map[string]bool)
	for i, name := range names {
		if name == "" || name == "_" {
			continue
		}
		if _, reserved := tok.GetReserved(name); reserved || seen[name] {
			return i
		}
		for j := 0; j < len(name); j++ {
			c := name[j]
			if c == '_' || 'a' <= c && c <= 'z' || j > 0 && ('A' <= c && c <= 'Z' || '0' <= c && c <= '9') {
				continue
			}
			return i
		}
		seen[name] = true
	}
	return -1
}
