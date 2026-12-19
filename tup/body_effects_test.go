package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBodyEffectsAndUse(t *testing.T) {
	const prolog = `Word: type(internal.I64)
Byte: type(internal.U8)
Done: type()
done: Done()
say: fx(n: Word) Done { internal.print_i64_line(n.0) }
keep: fn(n: Word) Word { n }
pick[Done, Byte]: fn(n: Byte) Done { done }
pick[Done, Word]: fx(n: Word) Done { done }
`
	for _, tc := range []struct {
		name, source, diagnostic string
	}{
		{"fn selects pure", `work = fn(n: Byte) Done {
    pick(n)
}`, ""},
		{"fn selects effectful stub", `work = fn(n: Word) Done {
    pick(n)
}`, "2:5: error[BODY_EFFECT]"},
		{"fx selects effectful stub", `work = fx(n: Word) Done {
    pick(n)
}`, ""},
		{"pure main", `main = fn() _ {
    say(42)
}`, "2:5: error[BODY_EFFECT]"},
		{"invalid assigned effect", `work = fn(n: Byte) Done {
    x = say(42)
    pick(n)
}`, "2:9: error[BODY_EFFECT]"},
		{"renamed output", `work = fn() Done {
    say(-17)
}`, "2:5: error[BODY_EFFECT]"},
		{"invalid effect consumer", `work = fn() Done {
    x = 42
    say(x)
}`, "3:5: error[BODY_EFFECT]"},
		{"returned pure result", `work = fx() Word {
    keep(42)
}`, ""},
		{"pure argument", `work = fx() Done {
    say(keep(42))
}`, ""},
		{"repeated effects", `work = fx() Done {
    x = 42
    say(x)
    say(x)
    say(x)
}`, ""},
		{"effectful infix in fn", `mul = fx(a: Word, b: Word) Word { a }
work = fn(x: Word, y: Word) Word {
    x * y
    x
}`, "3:5: error[BODY_EFFECT]"},
		{"discarded pure infix", `add = fn(a: Word, b: Word) Word { a }
work = fx(x: Word, y: Word) Word {
    x + y
    x
}`, "3:5: error[BODY_UNUSED_PURE_CALL]"},
		{"discarded pure call", `work = fx() Done {
    keep(42)
    say(42)
}`, "2:5: error[BODY_UNUSED_PURE_CALL]"},
		{"discarded pure overload", `work = fx(n: Byte) Done {
    pick(n)
    say(42)
}`, "2:5: error[BODY_UNUSED_PURE_CALL]"},
		{"unused first", `work = fx() Done {
    x = 1
    y = 2
    z = 3
    say(y)
    say(z)
}`, "2:5: error[BODY_UNUSED_BINDING]"},
		{"unused middle", `work = fx() Done {
    x = 1
    y = 2
    z = 3
    say(x)
    say(z)
}`, "3:5: error[BODY_UNUSED_BINDING]"},
		{"unused last", `work = fx() Done {
    x = 1
    y = 2
    z = 3
    say(x)
    say(y)
}`, "4:5: error[BODY_UNUSED_BINDING]"},
		{"unused effect result", `work = fx() Done {
    result = say(42)
    say(42)
}`, "2:5: error[BODY_UNUSED_BINDING]"},
		{"duplicate without use", `work = fx() Done {
    x = 1
    x = 2
    say(42)
}`, "3:5: error[BODY_DUPLICATE_BINDING]"},
		{"duplicate with use", `work = fx() Done {
    x = 1
    x = 2
    say(x)
}`, "3:5: error[BODY_DUPLICATE_BINDING]"},
		{"unknown", `work = fx() Done {
    say(missing)
}`, "2:5: error[PARSED_CALL_ARGS_UNSUPPORTED]"},
		{"premature", `work = fx() Done {
    say(x)
    x = 42
    say(x)
}`, "2:5: error[PARSED_CALL_ARGS_UNSUPPORTED]"},
		{"invalid argument suppresses unused", `work = fx() Done {
    x = 42
    say(x, missing)
}`, "3:5: error[PARSED_CALL_ARGS_UNSUPPORTED]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := t.TempDir()
			app, provider := filepath.Join(d, "app"), filepath.Join(d, "provider")
			for path, src := range map[string]string{app: tc.source + "\n", provider: prolog} {
				if err := os.WriteFile(path+".tup", []byte(src), 0600); err != nil {
					t.Fatal(err)
				}
			}
			for _, stage := range []string{"-s", "-t"} {
				t.Run(stage, func(t *testing.T) {
					var out bytes.Buffer
					code := run([]string{stage, "-prolog", provider, app}, &out)
					if stage == "-s" || tc.diagnostic == "" {
						if code != 0 || out.Len() != 0 {
							t.Fatalf("want clean success, got %d: %s", code, out.String())
						}
						return
					}
					want := app + ".tup:" + tc.diagnostic + ": "
					line := strings.TrimSuffix(out.String(), "\n")
					if code != 1 || !strings.HasPrefix(line, want) || strings.Contains(line, "\n") {
						t.Fatalf("want exit 1 and only %q, got %d: %q", want, code, line)
					}
				})
			}
		})
	}
}
