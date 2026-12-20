package ir

import "testing"

func TestConcreteFallibleIndex(t *testing.T) {
	for _, tc := range []struct {
		name, annotation, provider string
		want                       bool
	}{
		{"byte", "", "fn(s: String, n: Int) !Byte { internal.index(s.0, n.0) }", true},
		{"false payload", "@false\n", "fn(s: String, n: Int) !Byte { internal.index(s.0, n.0) }", false},
		{"impure", "", "fx(s: String, n: Int) !Byte { internal.index(s.0, n.0) }", false},
		{"infallible", "", "fn(s: String, n: Int) Byte { Byte(0) }", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := buildParsedSignatureTestProgram(t, `Int = type(internal.I64)
`+tc.annotation+`Byte = type(internal.U8)
String = type([]Byte)
index = `+tc.provider+`
use = fn(s: String, n: Int, fallback: Byte) Byte { fallback }
`)
			use, ok := functionByName(p, "use")
			index, found := functionByName(p, "index")
			decl, scoped := p.findDeclaration(use.Declaration)
			scope := decl.Scope
			if !ok || !found || !scoped || !p.Valid() {
				t.Fatal(p.Dump())
			}
			s, n := use.Parameters[0].Type, use.Parameters[1].Type
			callee, payload := p.resolveConcreteFallibleIndex(scope, s, n, use.Origin)
			if !tc.want {
				if callee != 0 || payload != 0 {
					t.Fatalf("unexpected index resolution (%d, %d)", callee, payload)
				}
				return
			}
			if callee != index.ID || payload != use.Result {
				t.Fatalf("index = (%d, %d), want (%d, %d)", callee, payload, index.ID, use.Result)
			}
			for _, args := range [][2]TypeID{{0, n}, {s, 0}, {n, s}} {
				if f, result := p.resolveConcreteFallibleIndex(scope, args[0], args[1], use.Origin); f != 0 || result != 0 {
					t.Errorf("index%v = (%d, %d)", args, f, result)
				}
			}
		})
	}
}

func TestGuardedConcreteIndexShadow(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "answer: 1\n", `Int = type(internal.I64)
Byte = type(internal.U8)
String = type([]Byte)
index = fn(s: String, n: Int) !Byte { internal.index(s.0, n.0) }
Convertible[a] = contract(
    int = fn(a) Int
)
read[t: Convertible] = fn(s: String, i: t, index: Byte) Byte {
    key = i.int()
    b = s[key] || { return index }
    b
}
`)
	if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "GENERIC_CONTRACT_BODY_UNSUPPORTED" {
		t.Fatalf("shadowed index diagnostics: %v", report.Formatted)
	}
	if read, ok := functionByName(p, "read"); ok && len(read.OpenCalls) != 0 {
		t.Fatalf("shadowed index published calls: %+v", read.OpenCalls)
	}
}
