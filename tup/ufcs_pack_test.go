package main

import (
	"strings"
	"testing"
)

func TestDependentLoopUFCSNative(t *testing.T) {
	const src = `convert = fn(x: Int, base: Int) String {
    digits = "0123456789ABCDEF"
    max_chars = base + 0
    reversed, _, count = for acc, n, size = (array(Byte, max_chars), x, 0); n != 0 {
        digit = n.mod(base).abs().int()
        b = digits[digit] || { return "invalid digit access" }
        (acc << b, n / base, size + 1)
    }
    source = String(reversed)
    ordered, _ = for out, remaining = (array(Byte, max_chars), count); remaining > 0 {
        i = remaining - 1
        next = source[i] || { return "invalid digit access" }
        (out << next, i)
    }
    String(ordered)
}
` + stringLoopReader + `main = fx() _ {
    debug(read(convert(Int(-123), 10), 0))
    debug(read(convert(Int(-123), 10), 1))
    debug(read(convert(Int(-123), 10), 2))
    debug(read(convert(Int(-123), 10), 3))
}`
	const want = "49\n50\n51\n-1\n"
	checkEmbedded(t, src, want)
	for _, tc := range []struct{ expr, want string }{
		{"magnitude", want},
		{`"-" + magnitude`, "45\n49\n50\n51\n"},
		{`add("-", magnitude)`, "45\n49\n50\n51\n"},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			checkEmbedded(t, strings.Replace(src, "String(ordered)", "magnitude = String(ordered)\n    "+tc.expr, 1), tc.want)
		})
	}
	doubled := strings.TrimSuffix(src, "}") + `    debug(read(convert(Int(-123), 10), 4))
    debug(read(convert(Int(-123), 10), 5))
    debug(read(convert(Int(-123), 10), 6))
}`
	for _, expr := range []string{"magnitude + magnitude", "add(magnitude, magnitude)"} {
		t.Run(expr, func(t *testing.T) {
			program := strings.Replace(doubled, "String(ordered)", "magnitude = String(ordered)\n    "+expr, 1)
			checkEmbedded(t, program, "49\n50\n51\n49\n50\n51\n-1\n")
		})
	}
	for _, rhs := range []string{"Int(0)", "Int.new(0)", "base - base"} {
		t.Run(rhs, func(t *testing.T) {
			program := strings.NewReplacer("digits =", "zero = "+rhs+"\n    digits =", "n != 0", "n != zero").Replace(src)
			checkEmbedded(t, program, want)
		})
	}
}

func TestStringLoopReceiverNative(t *testing.T) {
	checkEmbedded(t, `collect = fn(n: Int) String {
    text = "\0é"
    _, result = for j, out = (0, array(Byte, 0)); j < n {
        pos = j + 0
        b = text[pos] || { return "!" }
        (j + 1, out << b)
    }
    String(result)
}
`+stringLoopReader+`main = fx() _ {
    debug(collect(0).read(0))
    debug(collect(3).read(0))
    debug(collect(3).read(1))
    debug(collect(3).read(2))
    debug(collect(4).read(0))
}`, "-1\n0\n195\n169\n33\n")
}
