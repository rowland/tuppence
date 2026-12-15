package compiler

import (
	"strings"
	"testing"
)

func TestBoundedIndexFallback(t *testing.T) {
	const src = `Byte = type(internal.U8)
String = type([]Byte)
Lookup[a] = contract(
 index[a] = fn(String,a) !Byte
)
read[t: Lookup] = fn(s: String, i: t, fallback: Byte) Byte {
 b = s[i] || { return fallback }
 b
}`
	for _, tc := range []struct{ name, old, new string }{
		{"valid", "", ""},
		{"unhandled", " || { return fallback }", ""},
		{"nonfallible", "!Byte", "Byte"},
		{"missing requirement", "index[a]", "other[a]"},
		{"wrong order", "String,a", "a,String"},
		{"wrong key", "s[i]", "s[s]"},
		{"wrong collection", "s[i]", "fallback[i]"},
		{"wrong return", "return fallback", "return s"},
		{"falls through", "return fallback", "fallback"},
		{"shadowed", "b = s[i]", "index = i\n b = s[i]"},
		{"false success", "Byte = type", "@false\nByte = type"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, d := checkSource(t, strings.Replace(src, tc.old, tc.new, 1))
			if tc.old != "" {
				if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "GENERIC_CONTRACT_BODY_UNSUPPORTED" {
					t.Fatal(d.Formatted)
				}
				return
			}
			if len(d.Diagnostics) != 0 || !p.Valid() {
				t.Fatal(d.Formatted)
			}
			for _, fn := range p.Functions {
				if !fn.Generic {
					continue
				}
				if len(fn.OpenCalls) != 1 || fn.OpenCalls[0].Result != fn.Result {
					t.Fatal(fn.OpenCalls)
				}
				fn.OpenCalls[0].Arguments[1] = fn.Result
				if p.Valid() {
					t.Fatal("invalid index accepted")
				}
				return
			}
			t.Fatal("missing function")
		})
	}
}
