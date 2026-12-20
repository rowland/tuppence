package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
)

// Exercise the embedded public overload, not a copy of its private formatter.
func TestPublicFormatIntNative(t *testing.T) {
	var src, want strings.Builder
	src.WriteString(`read = fn(text: String, i: Int) Int {
    b = text[i] || { return -1 }
    int(b)
}
digit = fn(x: Int, base: Int, i: Int) Int { read(string(x, base), i) }
decimal = fn(x: Int, i: Int) Int { read(string(x), i) }
main = fx() _ {
`)
	for _, x := range []int64{math.MinInt64, -123, -1, 0, 1, 42, math.MaxInt64} {
		for _, base := range []int{-1, 0, 1, 2, 10, 16, 17} {
			text := "invalid base"
			if base >= 2 && base <= 16 {
				text = strings.ToUpper(strconv.FormatInt(x, base))
			}
			for i := -1; i <= len(text); i++ {
				fmt.Fprintf(&src, "    debug(digit(%d, %d, %d))\n", x, base, i)
				b := -1
				if i >= 0 && i < len(text) {
					b = int(text[i])
				}
				fmt.Fprintln(&want, b)
				if base == 10 {
					fmt.Fprintf(&src, "    debug(decimal(%d, %d))\n", x, i)
					fmt.Fprintln(&want, b)
				}
			}
		}
	}
	src.WriteString("}\n")
	checkEmbedded(t, src.String(), want.String())
}
