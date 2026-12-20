package main

import (
	"strings"
	"testing"
)

func TestCoreArrayAppend(t *testing.T) {
	src := strings.NewReplacer("acc << b", "shl(acc, b)", "out << next", "out.shl(next)").Replace(flipSource)
	checkEmbedded(t, src+stringLoopReader+`main = fx() _ {
    text = flip(4)
    debug(read(text, 0))
    debug(read(text, 1))
    debug(read(text, 2))
    debug(read(text, 3))
    debug(read(text, 4))
    debug(read(flip(0), 0))
}`, "169\n195\n0\n65\n-1\n-1\n")
}

func TestArrayAppendNamedProvider(t *testing.T) {
	for name, provider := range map[string]string{
		"concrete": `push = fn(xs: []Byte, item: Byte) []Byte { internal.append(xs, item) }
`,
		"generic": `push[a] = fn(xs: []a, item: a) []a { internal.append(xs, item) }
`,
	} {
		t.Run(name, func(t *testing.T) { checkNamedAppend(t, provider) })
	}
}

func checkNamedAppend(t *testing.T, provider string) {
	t.Helper()
	src := strings.NewReplacer("acc << b", "push(acc, b)", "out << next", "out.push(next)").Replace(flipSource)
	checkEmbedded(t, provider+src+stringLoopReader+`main = fx() _ {
    text = flip(4)
    debug(read(text, 0))
    debug(read(text, 1))
    debug(read(text, 2))
    debug(read(text, 3))
    debug(read(text, 4))
    debug(read(flip(5), 0))
}`, "169\n195\n0\n65\n-1\n33\n")
}
