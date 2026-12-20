package ir

import "testing"

func TestParsedCallOpenArguments(t *testing.T) {
	const put = "put[b] = fn(xs: []b, x: b) []b { xs }\n"
	const prefix = "f[a] = fn(xs: []a, x: a) []a { "
	for _, tc := range []struct{ name, src, code string }{
		{"array", "f[a] = fn(x: []a) []a { g(x) }", "PARSED_CALL_ARGS_UNSUPPORTED"},
		{"scalar", "f[a] = fn(x: a) a { g(x) }", "PARSED_CALL_ARGS_UNSUPPORTED"},
		{"arity", put + prefix + "put(xs) }", "GENERIC_ARRAY_MISMATCH"},
		{"shadow", arrayForwardPrelude + "f[a] = fn(xs: []a, put: a) []a { put(xs, put) }", "ARRAY_TYPE_MISMATCH"},
		{"receiver", put + prefix + "xs.put(xs) }", "PARSED_CALL_ARGS_UNSUPPORTED"},
		{"mismatch", put + prefix + "put(xs, xs) }", "GENERIC_ARRAY_MISMATCH"},
		{"literal", put + prefix + "put(xs, [x]) }", "PARSED_CALL_ARGS_UNSUPPORTED"},
		{"missing", put + prefix + "put(xs, missing) }", "PARSED_CALL_ARGS_UNSUPPORTED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, d := buildRelaySource(t, tc.src+"\n", "")
			if !p.Valid() || len(p.Calls) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code {
				t.Fatalf("valid=%v calls=%d diagnostics=%v", p.Valid(), len(p.Calls), d.Formatted)
			}
		})
	}
}

func TestParsedCallOpenArgumentSiblings(t *testing.T) {
	p, d := buildRelaySource(t, "g[a] = fn(x: a) a { missing(x) }\n"+genericPutRelay+"\nbad[a] = fn(xs: []a, x: a) []a { absent(xs, x) }\n", "")
	fn, ok := functionByName(p, "push")
	if !ok || fn.arrayRelay == nil || !p.Valid() || len(p.Calls) != 0 {
		t.Fatal(p.Dump())
	}
	if len(d.Diagnostics) != 2 || d.Diagnostics[0].Code != "PARSED_CALL_ARGS_UNSUPPORTED" ||
		d.Diagnostics[1].Code != "PARSED_CALL_ARGS_UNSUPPORTED" ||
		d.Diagnostics[0].Origin.Primary.Start >= d.Diagnostics[1].Origin.Primary.Start {
		t.Fatal(d.Formatted)
	}
}
