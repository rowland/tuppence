package ir

import (
	"bytes"
	"math/big"
	"testing"
)

func TestIntegerLiteralApplicabilitySeparatesPositiveAndNegatedRanges(t *testing.T) {
	for _, tc := range []struct {
		name      string
		magnitude []byte
		positive  []StorageKind
		negated   []StorageKind
	}{
		{
			name:      "zero",
			magnitude: []byte{0},
			positive:  []StorageKind{StorageI8, StorageI16, StorageI32, StorageI64, StorageU8, StorageU16, StorageU32, StorageU64, StorageF16, StorageF32, StorageF64, StorageBytes},
			negated:   []StorageKind{StorageI8, StorageI16, StorageI32, StorageI64, StorageF16, StorageF32, StorageF64, StorageBytes},
		},
		{
			name:      "positive i8 boundary",
			magnitude: []byte{127},
			positive:  []StorageKind{StorageI8, StorageI16, StorageI32, StorageI64, StorageU8, StorageU16, StorageU32, StorageU64, StorageF16, StorageF32, StorageF64, StorageBytes},
			negated:   []StorageKind{StorageI8, StorageI16, StorageI32, StorageI64, StorageF16, StorageF32, StorageF64, StorageBytes},
		},
		{
			name:      "positive i8 overflow",
			magnitude: []byte{128},
			positive:  []StorageKind{StorageI16, StorageI32, StorageI64, StorageU8, StorageU16, StorageU32, StorageU64, StorageF16, StorageF32, StorageF64, StorageBytes},
			negated:   []StorageKind{StorageI8, StorageI16, StorageI32, StorageI64, StorageF16, StorageF32, StorageF64, StorageBytes},
		},
		{
			name:      "negative i8 overflow",
			magnitude: []byte{129},
			positive:  []StorageKind{StorageI16, StorageI32, StorageI64, StorageU8, StorageU16, StorageU32, StorageU64, StorageF16, StorageF32, StorageF64, StorageBytes},
			negated:   []StorageKind{StorageI16, StorageI32, StorageI64, StorageF16, StorageF32, StorageF64, StorageBytes},
		},
		{
			name:      "huge remains arbitrary",
			magnitude: bytes.Repeat([]byte{0xff}, 129),
			positive:  []StorageKind{StorageBytes},
			negated:   []StorageKind{StorageBytes},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			facts := IntegerLiteralApplicabilityForMagnitude(tc.magnitude)
			if facts.Positive != storageSet(tc.positive) || facts.Negated != storageSet(tc.negated) {
				t.Fatalf("canonical applicability = positive %032b, negated %032b; want positive %032b, negated %032b", facts.Positive, facts.Negated, storageSet(tc.positive), storageSet(tc.negated))
			}
			for _, kind := range []StorageKind{StorageI8, StorageI16, StorageI32, StorageI64, StorageU8, StorageU16, StorageU32, StorageU64, StorageF16, StorageF32, StorageF64, StorageBytes} {
				wantPositive := containsStorage(tc.positive, kind)
				wantNegated := containsStorage(tc.negated, kind)
				if got := facts.Allows(false, kind); got != wantPositive {
					t.Errorf("positive %v = %t, want %t", kind, got, wantPositive)
				}
				if got := facts.Allows(true, kind); got != wantNegated {
					t.Errorf("negated %v = %t, want %t", kind, got, wantNegated)
				}
			}
		})
	}
}

func TestIntegerLiteralApplicabilityRejectsInvalidMagnitudeAndKeepsBytes(t *testing.T) {
	for _, magnitude := range [][]byte{nil, {}, {0}} {
		facts := IntegerLiteralApplicabilityForMagnitude(magnitude)
		if !facts.Allows(false, StorageBytes) || !facts.Allows(true, StorageBytes) {
			t.Fatalf("magnitude %x must retain arbitrary byte applicability", magnitude)
		}
	}
	if facts := IntegerLiteralApplicabilityForMagnitude([]byte{1, 0, 0, 0, 0, 0, 0, 0, 0}); facts.Allows(false, StorageI64) || facts.Allows(true, StorageI64) {
		t.Fatal("oversized magnitude must not claim a fixed signed storage kind")
	}
}

func TestIntegerLiteralTemplateApplicabilityIsDerivedWithoutTyping(t *testing.T) {
	literal := IntegerLiteralTemplate{Magnitude: []byte{128}, Sign: IntegerLiteralSignPositive}
	facts := literal.Applicability()
	if !facts.Allows(false, StorageI16) || facts.Allows(false, StorageI8) {
		t.Fatal("positive 128 applicability is not derived from its exact magnitude")
	}
	if !facts.Allows(true, StorageI8) || facts.Allows(true, StorageU8) {
		t.Fatal("negated 128 must allow signed I8 but exclude unsigned storage")
	}
	if literal.Sign != IntegerLiteralSignPositive || !bytes.Equal(literal.Magnitude, []byte{128}) {
		t.Fatal("applicability derivation must not mutate the untyped template")
	}
}

func TestIntegerLiteralApplicabilityUsesFiniteF32Boundary(t *testing.T) {
	max := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 128), new(big.Int).Lsh(big.NewInt(1), 104))
	for _, tc := range []struct {
		name  string
		want  bool
		value *big.Int
	}{
		{name: "just below", want: true, value: new(big.Int).Sub(new(big.Int).Set(max), big.NewInt(1))},
		{name: "at maximum", want: true, value: new(big.Int).Set(max)},
		{name: "just above", want: false, value: new(big.Int).Add(new(big.Int).Set(max), big.NewInt(1))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			facts := IntegerLiteralApplicabilityForMagnitude(tc.value.Bytes())
			if got := facts.Allows(false, StorageF32); got != tc.want {
				t.Fatalf("F32 applicability for %s = %t, want %t", tc.value, got, tc.want)
			}
		})
	}
}

func TestIntegerLiteralApplicabilityUsesFiniteF64Boundary(t *testing.T) {
	max := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 1024), new(big.Int).Lsh(big.NewInt(1), 971))
	for _, tc := range []struct {
		name  string
		want  bool
		value *big.Int
	}{
		{name: "just below", want: true, value: new(big.Int).Sub(new(big.Int).Set(max), big.NewInt(1))},
		{name: "at maximum", want: true, value: new(big.Int).Set(max)},
		{name: "just above", want: false, value: new(big.Int).Add(new(big.Int).Set(max), big.NewInt(1))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			facts := IntegerLiteralApplicabilityForMagnitude(tc.value.Bytes())
			if got := facts.Allows(false, StorageF64); got != tc.want {
				t.Fatalf("F64 applicability for %s = %t, want %t", tc.value, got, tc.want)
			}
		})
	}
}

func storageSet(kinds []StorageKind) StorageKindSet {
	var set StorageKindSet
	for _, kind := range kinds {
		set |= storageKindBit(kind)
	}
	return set
}

func containsStorage(kinds []StorageKind, want StorageKind) bool {
	for _, kind := range kinds {
		if kind == want {
			return true
		}
	}
	return false
}
