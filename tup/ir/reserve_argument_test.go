package ir

import "testing"

func TestReservationArgument(t *testing.T) {
	for _, text := range []string{"0", "2", "0x10"} {
		at := testOrigin()
		at.Primary.End = uint32(len(text))
		a := CheckedReservation{Capacity: ArrayElement{Literal: LiteralInteger, Text: text, Origin: at}, literal: text, capacity: at.Primary}
		arg, ok := a.Argument()
		if !ok || arg.IntegerLiteral.Text != text || arg.IntegerLiteral.Origin.Primary != a.Capacity.Origin.Primary || !arg.IntegerLiteral.Valid() {
			t.Fatal(text, arg)
		}
		a.Capacity.Text = "4"
		if _, ok := a.Argument(); ok {
			t.Fatal("accepted replaced capacity")
		}
	}
}
