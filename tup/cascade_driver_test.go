package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Check the public diagnostic stream with real core overloads. No later stage
// should add another explanation for the same invalid value.
func TestInvalidBindingDriver(t *testing.T) {
	const root = "2:6: error[BODY_UNDEFINED_IDENTIFIER]"
	var chain strings.Builder
	last := "b"
	for i := 0; i < 256; i++ {
		name := fmt.Sprintf("step%d", i)
		fmt.Fprintf(&chain, "%s = sub(%s, %s)\n ", name, last, last)
		last = name
	}
	chain.WriteString(last)
	for _, tc := range []struct{ name, tail, extra string }{
		{"repeated", "sub(b * b, b)", ""},
		{"missing sibling", "sub(b * b, c)", "3:13: error[BODY_UNDEFINED_IDENTIFIER]"},
		{"zero sibling", "sub(b * b, 10 / 0)", "3:18: error[INTEGER_DIVISION_BY_ZERO]"},
		{"immutable", "b = 42\n b", "3:2: error[BODY_DUPLICATE_BINDING]"},
		{"transitive", "c = b * b\n d = sub(c, b)\n e = d + 1\n e", ""},
		{"long chain", chain.String(), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			app := filepath.Join(dir, "app")
			src := "main = fn() Int {\n b = a\n " + tc.tail + "\n}\n"
			if err := os.WriteFile(app+".tup", []byte(src), 0600); err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			if code := run([]string{"-s", app}, &stderr); code != 0 || stderr.Len() != 0 {
				t.Fatalf("syntax %d: %s", code, stderr.String())
			}
			for _, stage := range []string{"-t", "-c"} {
				stderr.Reset()
				code := run([]string{stage, app}, &stderr)
				want := []string{root}
				if tc.extra != "" {
					want = append(want, tc.extra)
				}
				lines := strings.Split(strings.TrimSuffix(stderr.String(), "\n"), "\n")
				if code != 1 || len(lines) != len(want) {
					t.Fatalf("%s: want %v; got exit %d and %d lines, first: %s", stage, want, code, len(lines), lines[0])
				}
				for i, at := range want {
					if !strings.HasPrefix(lines[i], app+".tup:"+at+": ") {
						t.Fatalf("%s: want %s, got %s", stage, at, lines[i])
					}
				}
			}
			noBodyFile(t, stagedC(app))
		})
	}
}
