package ir

import (
	"bytes"
	"reflect"
	"testing"
)

func integerLiteralFactField(t *testing.T, literal *IntegerLiteralTemplate, name string) reflect.Value {
	t.Helper()
	field := reflect.ValueOf(literal).Elem().FieldByName(name)
	if !field.IsValid() {
		t.Fatalf("IntegerLiteralTemplate is missing %s fact", name)
	}
	return field
}

func TestParsedIntegerLiteralCarriesRepresentationIndependentFacts(t *testing.T) {
	for _, tc := range []struct {
		name, source, text string
		base               int
		magnitude          []byte
	}{
		{"decimal", "answer: 1_000\n", "1_000", 10, []byte{0x03, 0xe8}},
		{"binary", "answer: 0b1_0000\n", "0b1_0000", 2, []byte{0x10}},
		{"octal", "answer: 0o755\n", "0o755", 8, []byte{0x01, 0xed}},
		{"hexadecimal", "answer: 0xDE_AD\n", "0xDE_AD", 16, []byte{0xde, 0xad}},
		{"zero", "answer: 0\n", "0", 10, []byte{0}},
		{"oversized", "answer: 0x1_0000_0000_0000_0000\n", "0x1_0000_0000_0000_0000", 16, []byte{0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, report := buildSelectiveFunctions(t, "lib", tc.source, "(pick: answer) = import(\"lib\")\n")
			if len(report.Diagnostics) != 0 || len(p.Declarations) != 1 || !p.Valid() {
				t.Fatalf("literal facts source was rejected: diagnostics=%v dump=%s", report.Diagnostics, p.Dump())
			}
			literal := p.Declarations[0].IntegerLiteral
			if literal == nil || literal.Text != tc.text {
				t.Fatalf("literal spelling was not preserved: %#v", literal)
			}
			if got := int(integerLiteralFactField(t, literal, "Base").Int()); got != tc.base {
				t.Errorf("base = %d, want %d", got, tc.base)
			}
			if got := integerLiteralFactField(t, literal, "Sign").Int(); got != 1 {
				t.Errorf("sign = %d, want positive sign 1", got)
			}
			got := integerLiteralFactField(t, literal, "Magnitude").Bytes()
			if !bytes.Equal(got, tc.magnitude) {
				t.Errorf("magnitude = %x, want big-endian %x", got, tc.magnitude)
			}
		})
	}
}

func TestIntegerLiteralFactsRejectForgedMutation(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "answer: 0x2_a\n", "(pick: answer) = import(\"lib\")\n")
	if len(report.Diagnostics) != 0 || len(p.Declarations) != 1 || !p.Valid() {
		t.Fatal(p.Dump())
	}
	literal := p.Declarations[0].IntegerLiteral
	magnitude := integerLiteralFactField(t, literal, "Magnitude")
	magnitude.SetBytes([]byte{0x2b})
	if p.Valid() {
		t.Fatal("snapshot accepted forged integer literal magnitude")
	}
}

func TestIntegerLiteralFactsDoNotAssignTypeOrStorage(t *testing.T) {
	typ := reflect.TypeOf(IntegerLiteralTemplate{})
	for _, name := range []string{"Type", "Storage", "StorageKind", "RuntimeType"} {
		if _, ok := typ.FieldByName(name); ok {
			t.Fatalf("integer literal facts assigned early %s", name)
		}
	}
}
