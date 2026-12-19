package ir

import "testing"

func TestFoldCallLookup(t *testing.T) {
	const prefix = `Int = type(internal.I64)
id = fn(n: Int) Int { n }
take = fn(n: Int) Int { n }
`
	for _, tc := range []struct{ head, param, want string }{
		{"missing", "", "BODY_CALL_UNRESOLVED"},
		{"take", "take: Int", "PARSED_CALL_LOCAL_UNSUPPORTED"},
	} {
		for _, arg := range []string{"x", "x * 7", "id(x * 7)", "id(id(x * 7))"} {
			t.Run(tc.head+"/"+arg, func(t *testing.T) {
				src := prefix + "run = fn(" + tc.param + ") Int {\n x = 6\n " + tc.head + "(" + arg + ")\n 1\n}"
				_, p := buildSelectiveFunctions(t, "lib", `Word: type(internal.I64)`, src)
				if len(p.Diagnostics) != 1 || p.Diagnostics[0].Code != tc.want {
					t.Fatalf("want %s, got %v", tc.want, p.Diagnostics)
				}
			})
		}
	}
}
