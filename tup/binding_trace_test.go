package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestManyLiveBindingsNative(t *testing.T) {
	// Keep every binding live to the reverse sweep. Cross the 64 and 256
	// boundaries with adjacent names and distinct signed values.
	const count = 257
	var program, want strings.Builder
	for i := 0; i < count; i++ {
		fmt.Fprintf(&program, "v%d = %d\n", i, i-128)
		if i%32 == 0 {
			fmt.Fprintf(&program, "debug(v%d)\n", i/2)
			fmt.Fprintln(&want, i/2-128)
		}
	}
	for i := count - 1; i >= 0; i-- {
		fmt.Fprintf(&program, "debug(v%d)\n", i)
	}
	for value := 128; value >= -128; value-- {
		fmt.Fprintln(&want, value)
	}
	program.WriteString("debug(v0)\ndebug(v256)")
	want.WriteString("-128\n128\n")
	newBodyApp(t, program.String()).build(t, want.String())
}
