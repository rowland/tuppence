package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestDriver(t *testing.T) {
	d := t.TempDir()
	app := d + "/app"
	for path, text := range map[string]string{"app.tup": `p = import("/pkg")`, "pkg.tup": `Broken = type(value: Missing)`, "ok.tup": "Thing: type()", "bad.tup": "@", "core.tup": "Value: type()"} {
		if err := os.WriteFile(d+"/"+path, []byte(text+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{nil, 2, "usage:"}, {[]string{"-h"}, 0, "usage:"}, {[]string{app, app}, 2, "usage:"}, {[]string{app + ".tup"}, 2, "module"},
		{[]string{"-syntax-check-only", "-type-check-only", app}, 2, "mutually exclusive"},
		{[]string{"-syntax-check-only", "-I", d, app}, 0, ""},
		{[]string{"-type-check-only", "-I", d, app}, 1, "pkg.tup:1:"},
		{[]string{"-I", d, app}, 1, "Missing"},
		{[]string{"-syntax-check-only", d + "/bad"}, 1, "bad.tup"},
		{[]string{"-prolog", d + "/core", d + "/ok"}, 0, ""},
		{[]string{"-prolog", d + "/core", "-no-prolog", d + "/core", "-type-check-only", d + "/ok"}, 0, ""},
		{[]string{"-type-check-only", d + "/ok"}, 0, ""},
	} {
		var out bytes.Buffer
		code := run(tc.args, &out)
		if code != tc.code || !strings.Contains(out.String(), tc.want) || tc.want == "" && out.Len() != 0 {
			t.Errorf("%v got %d %q, want %d %q", tc.args, code, out.String(), tc.code, tc.want)
		}
	}
}
