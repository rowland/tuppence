package main

import "testing"

func TestStorageConstructorTemplate(t *testing.T) {
	for _, head := range []string{"Int", "Int.new"} {
		for _, tc := range []struct{ name, body string }{
			{"local", "m = 42; " + head + "(m)"},
			{"alias", "m = 42; n = m; " + head + "(n)"},
			{"folded", "m = 40 + 2; " + head + "(m)"},
			{"expression", "m = 40; " + head + "(m + 2)"},
		} {
			t.Run(head+"/"+tc.name, func(t *testing.T) {
				executableFixture(t, "produce = fn(x: Int) Int { "+tc.body+" }\nmain = fx() { debug(produce(7)) }", "").build(t, "42\n")
			})
		}
		t.Run(head+"/zero", func(t *testing.T) {
			newBodyApp(t, "m = 0\nn = "+head+"(42 / m)\ndebug(n)").check(t, "error[INTEGER_DIVISION_BY_ZERO]", "-t")
		})
		t.Run(head+"/range", func(t *testing.T) {
			newBodyApp(t, "m = 9223372036854775808\nn = "+head+"(m)\ndebug(n)").check(t, "no matching constructor", "-t")
		})
	}
}
