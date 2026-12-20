package ir

import (
	"strings"
	"testing"
)

func TestCheckedLoopDiagnosticPhases(t *testing.T) {
	const loop = "\n for n = x; n > z { n - 1 }"
	const projection = "\n total, _ = for n,k = (x,z); n > z { (n - 1,k) }\n "
	const failed = "a = x > z\n b = a > z"
	for _, tc := range []struct{ body, want string }{
		{"a = missing\n c = (sub[Missing](a,other) - more,x)\n d = last" + loop, "BODY_UNDEFINED_IDENTIFIER:missing;BODY_UNDEFINED_IDENTIFIER:other;TYPE_NOT_FOUND:Missing;BODY_UNDEFINED_IDENTIFIER:more;BODY_UNDEFINED_IDENTIFIER:last"},
		{"a = missing" + projection + "(sub[Missing](a,other) - more,x)", "BODY_UNDEFINED_IDENTIFIER:missing;BODY_UNDEFINED_IDENTIFIER:other;TYPE_NOT_FOUND:Missing;BODY_UNDEFINED_IDENTIFIER:more"},
		{"a = x - z\n c = (sub[Missing](a,1 / 0) - more,x)" + loop, "INTEGER_DIVISION_BY_ZERO:0;TYPE_NOT_FOUND:Missing;BODY_UNDEFINED_IDENTIFIER:more"},
		{"a = missing\n c = sub[Missing](a,other) - more" + loop, "BODY_UNDEFINED_IDENTIFIER:missing;TYPE_NOT_FOUND:Missing;BODY_UNDEFINED_IDENTIFIER:other;BODY_UNDEFINED_IDENTIFIER:more"},
		{"a = x - z\n c = sub[Bool](x,z) - other\n d = last" + loop, "BODY_UNDEFINED_IDENTIFIER:other;BODY_UNDEFINED_IDENTIFIER:last;OVERLOAD_CALL_UNRESOLVED:sub[Bool](x,z)"},
		{"a = x - z" + projection + "sub[Bool](x,z) - other", "BODY_UNDEFINED_IDENTIFIER:other;OVERLOAD_CALL_UNRESOLVED:sub[Bool](x,z)"},
		{"a = missing\n c = (sub[Missing](a,other),x)\n d = last" + loop, "BODY_UNDEFINED_IDENTIFIER:missing;BODY_UNDEFINED_IDENTIFIER:other;TYPE_NOT_FOUND:Missing;BODY_UNDEFINED_IDENTIFIER:last"},
		{"a = missing\n c = sub(sub[Missing](a,other),x)\n d = last" + loop, "BODY_UNDEFINED_IDENTIFIER:missing;TYPE_NOT_FOUND:Missing;BODY_UNDEFINED_IDENTIFIER:other;BODY_UNDEFINED_IDENTIFIER:last"},
		{"a = (sub[Bool](x,z),other)" + loop, "BODY_UNDEFINED_IDENTIFIER:other;OVERLOAD_CALL_UNRESOLVED:sub[Bool](x,z)"},
		{"a = (sub[Bool](x,*),other)" + loop, "BODY_UNDEFINED_IDENTIFIER:other;OVERLOAD_CALL_UNRESOLVED:sub[Bool](x,*)"},
		{"a = x - z\n b = sub(sub[Bool](x,z),x)\n c = other" + loop, "BODY_UNDEFINED_IDENTIFIER:other;OVERLOAD_CALL_UNRESOLVED:sub[Bool](x,z)"},
		{failed + "\n c = sub[Missing](b,other)" + loop, "BODY_UNDEFINED_IDENTIFIER:other;TYPE_NOT_FOUND:Missing;BODY_CALL_UNRESOLVED:a > z"},
		{failed + projection + "sub[Missing](x,z)", "TYPE_NOT_FOUND:Missing;BODY_CALL_UNRESOLVED:a > z"},
		{failed + projection + "sub[Missing](b,other)", "BODY_UNDEFINED_IDENTIFIER:other;TYPE_NOT_FOUND:Missing;BODY_CALL_UNRESOLVED:a > z"},
		{failed + projection + "sub[Bool](x,z)", "BODY_CALL_UNRESOLVED:a > z;OVERLOAD_CALL_UNRESOLVED:sub[Bool](x,z)"},
	} {
		src := loopTypes + "\ndown = fn(x: Int) Int {\n z = x - 1\n " + tc.body + "\n}"
		p, r := buildSelectiveFunctions(t, "lib", "", src)
		var got []string
		for _, d := range r.Diagnostics {
			s := d.Origin.Primary
			got = append(got, d.Code+":"+src[s.Start:s.End])
			if int(s.Start) != strings.LastIndex(src, src[s.Start:s.End]) {
				t.Errorf("unexpected span %v", s)
			}
		}
		f, ok := functionByName(p, "down")
		if !ok || !p.Valid() || f.loop != nil || len(p.Calls) != 0 || strings.Join(got, ";") != tc.want {
			t.Errorf("%q: got %v, calls=%d", tc.body, got, len(p.Calls))
		}
	}
}
