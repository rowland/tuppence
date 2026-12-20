package main

import (
	"os"
	"testing"
)

func TestStringLoopChoiceNative(t *testing.T) {
	src, err := os.ReadFile("testdata/loop_choice.tup")
	if err != nil {
		t.Fatal(err)
	}
	checkEmbedded(t, string(src), "49\n50\n51\n-1\n51\n")
}

// Capacity alone is not observable in the final bytes. Use the same prefix
// as the initial carried value to distinguish the two arms at runtime.
func TestCheckedLoopChoiceNative(t *testing.T) {
	checkEmbedded(t, `width = fn(x: Int, base: Int) Int {
    zero = Int(0)
    neg = x < zero
    size = max_digits(x, base) + if neg { 1 } else { 0 }
    for n = size; n < zero { n + 1 }
}
main = fx() _ {
    debug(width(-1, 10))
    debug(width(1, 10))
}`, "21\n20\n")
}
