package ir

import "math/big"

// LiteralKind identifies the source-level literal category.
type LiteralKind uint8

const (
	LiteralInteger LiteralKind = iota + 1
	LiteralFloat
	LiteralString
	LiteralBoolean
)

// Valid reports whether the literal category is recognized.
func (k LiteralKind) Valid() bool {
	return k >= LiteralInteger && k <= LiteralBoolean
}

// LiteralStoragePriority returns storage kinds in the order used when resolving
// an otherwise untyped literal or immutable literal template.
func LiteralStoragePriority(kind LiteralKind) []StorageKind {
	if !kind.Valid() {
		return nil
	}
	if kind == LiteralBoolean {
		return []StorageKind{StorageBOOL}
	}
	if kind == LiteralString {
		return []StorageKind{StorageBytes}
	}
	if kind == LiteralFloat {
		return []StorageKind{StorageF16, StorageF32, StorageF64, StorageBytes}
	}
	return []StorageKind{
		StorageI8, StorageI16, StorageI32, StorageI64,
		StorageU8, StorageU16, StorageU32, StorageU64,
		StorageF16, StorageF32, StorageF64, StorageBytes,
	}
}

// SelectLiteralStorage chooses the first admissible storage kind in the
// language-defined priority order. The caller filters candidates by range and
// representation before calling this function.
func SelectLiteralStorage(kind LiteralKind, admissible []StorageKind) (StorageKind, bool) {
	if !kind.Valid() {
		return 0, false
	}
	allowed := make(map[StorageKind]struct{}, len(admissible))
	for _, storage := range admissible {
		allowed[storage] = struct{}{}
	}
	for _, storage := range LiteralStoragePriority(kind) {
		if _, ok := allowed[storage]; ok {
			return storage, true
		}
	}
	return 0, false
}

// StorageKindSet is a bitset of storage kinds that can represent a literal.
// It describes applicability only; it does not select a semantic type or
// allocate a runtime representation.
type StorageKindSet uint32

// IntegerLiteralApplicability keeps positive and negated possibilities
// separate. Negation is an expression-level operation, so unsigned storage is
// never applicable to the negated form.
type IntegerLiteralApplicability struct {
	Positive StorageKindSet
	Negated  StorageKindSet
}

// Has reports whether the set contains a storage kind.
func (s StorageKindSet) Has(kind StorageKind) bool {
	return kind.Valid() && kind < 32 && s&(StorageKindSet(1)<<kind) != 0
}

// Allows reports whether storage is applicable to a positive or negated form.
func (a IntegerLiteralApplicability) Allows(negated bool, kind StorageKind) bool {
	if negated {
		return a.Negated.Has(kind)
	}
	return a.Positive.Has(kind)
}

// IntegerLiteralApplicabilityForMagnitude derives exact machine-storage facts
// from a minimal big-endian unsigned magnitude. Nil and empty magnitudes are
// treated as zero, while StorageBytes remains the arbitrary-size fallback for
// every magnitude.
func IntegerLiteralApplicabilityForMagnitude(magnitude []byte) IntegerLiteralApplicability {
	value := new(big.Int).SetBytes(magnitude)
	applicability := IntegerLiteralApplicability{
		Positive: storageKindBit(StorageBytes),
		Negated:  storageKindBit(StorageBytes),
	}
	for _, width := range []struct {
		signedBits   int
		unsignedBits int
		signed       StorageKind
		unsigned     StorageKind
	}{
		{7, 8, StorageI8, StorageU8},
		{15, 16, StorageI16, StorageU16},
		{31, 32, StorageI32, StorageU32},
		{63, 64, StorageI64, StorageU64},
	} {
		if value.Cmp(maxUnsigned(width.unsignedBits)) <= 0 {
			applicability.Positive |= storageKindBit(width.unsigned)
		}
		if value.Cmp(maxUnsigned(width.signedBits)) <= 0 {
			applicability.Positive |= storageKindBit(width.signed)
		}
		if value.Cmp(maxNegativeMagnitude(width.signedBits)) <= 0 {
			applicability.Negated |= storageKindBit(width.signed)
		}
	}
	for _, floating := range []struct {
		kind StorageKind
		max  *big.Int
	}{
		{StorageF16, big.NewInt(65504)},
		{StorageF32, maxBinaryFloatInteger(128, 104)},
		{StorageF64, maxBinaryFloatInteger(1024, 971)},
	} {
		if value.Cmp(floating.max) <= 0 {
			applicability.Positive |= storageKindBit(floating.kind)
			applicability.Negated |= storageKindBit(floating.kind)
		}
	}
	return applicability
}

func storageKindBit(kind StorageKind) StorageKindSet {
	return StorageKindSet(1) << kind
}

func maxUnsigned(bits int) *big.Int {
	return new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(bits)), big.NewInt(1))
}

func maxNegativeMagnitude(bits int) *big.Int {
	return new(big.Int).Lsh(big.NewInt(1), uint(bits))
}

func maxBinaryFloatInteger(exponentBits, ulpExponent int) *big.Int {
	return new(big.Int).Sub(
		new(big.Int).Lsh(big.NewInt(1), uint(exponentBits)),
		new(big.Int).Lsh(big.NewInt(1), uint(ulpExponent)),
	)
}

// LiteralDefaultKind identifies the semantic default selected when a literal
// remains ambiguous after candidate discovery.
type LiteralDefaultKind uint8

const (
	LiteralDefaultInt LiteralDefaultKind = iota + 1
	LiteralDefaultFloat
	LiteralDefaultString
	LiteralDefaultBool
)

// DefaultLiteralKind returns the configured default for an ambiguous literal.
func DefaultLiteralKind(kind LiteralKind, outOfIntegerRange bool) (LiteralDefaultKind, bool) {
	if !kind.Valid() {
		return 0, false
	}
	if kind == LiteralString {
		return LiteralDefaultString, true
	}
	if kind == LiteralBoolean {
		return LiteralDefaultBool, true
	}
	if kind == LiteralFloat || outOfIntegerRange {
		return LiteralDefaultFloat, true
	}
	return LiteralDefaultInt, true
}
