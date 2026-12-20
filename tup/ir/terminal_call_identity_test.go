package ir

import "testing"

func TestArrayReturnHead(t *testing.T) {
	for _, tc := range []struct{ prefix, expr, code string }{
		{"", "missing(xs,b)", ""},
		{"", "xs.missing(b)", ""},
		{"pick = keep\n", "pick(xs,b)", "PARSED_CALL_LOCAL_UNSUPPORTED"},
		{"shl = absent\n", "xs.shl(b)", "BODY_UNDEFINED_IDENTIFIER"},
		{"shl = absent\n", "return xs.shl(1)", "BODY_UNDEFINED_IDENTIFIER"},
		{"shl = absent\n", "xs.shl()", "BODY_UNDEFINED_IDENTIFIER"},
		{"shl = absent\n", "xs.shl(b, 1)", "BODY_UNDEFINED_IDENTIFIER"},
		{"local = array(Byte,1)\nshl = absent\n", "local.shl(1)", "BODY_UNDEFINED_IDENTIFIER"},
		{"shl = absent\n", "shl(xs,b)", "BODY_UNDEFINED_IDENTIFIER"},
		{"shl = absent\n", "xs << b", "BODY_UNDEFINED_IDENTIFIER"},
	} {
		src := loopIndexTypes + "keep = fn(xs: []Byte,b: Byte) []Byte { xs }\nrelay = fn(xs: []Byte,b: Byte) []Byte { " + tc.prefix + tc.expr + " }"
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		if !p.Valid() || tc.code == "" && len(d.Diagnostics) != 0 || tc.code != "" && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code || len(p.Calls) != 0) {
			t.Errorf("%v %v calls=%d", tc, d.Formatted, len(p.Calls))
		}
	}
}

func TestFailedArrayHeadKeepsSibling(t *testing.T) {
	for _, expr := range []string{"xs.shl(missing)", "shl(xs, missing)"} {
		src := loopIndexTypes + "relay = fn(xs: []Byte) []Byte { shl = absent\nreturn " + expr + " }"
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		if !p.Valid() || len(p.Calls) != 0 || len(d.Diagnostics) != 2 {
			t.Fatal(expr, d.Formatted, p.Calls)
		}
		for i, name := range []string{"absent", "missing"} {
			at := d.Diagnostics[i].Origin.Primary
			if d.Diagnostics[i].Code != "BODY_UNDEFINED_IDENTIFIER" || src[at.Start:at.End] != name {
				t.Fatal(d.Formatted)
			}
		}
	}
}

func TestArrayReturnOperationIdentity(t *testing.T) {
	for _, expr := range []string{"xs.shl(b)", "shl(xs,b)"} {
		src := loopIndexTypes + arrayShl + arrayShr + "relay = fn(xs: []Byte,b: Byte) []Byte { " + expr + " }"
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 1 {
			t.Fatal(d.Formatted)
		}
		p.Calls[0].Name = "shr"
		if p.Valid() {
			t.Errorf("retargeted %s", expr)
		}
	}
}
