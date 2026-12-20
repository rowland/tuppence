package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestLoopIndexRejectConversionStub(t *testing.T) {
	t.Parallel()
	a := embeddedFixture(t, `expand = fn(x: Byte) Int { 42 }
total = fn(n: Int) Int {
 text = "A"
 _, sum = for i, acc = (n, 0); i > 0 {
  pos = i - 1
  b = text[pos] || { return -1 }
  (pos, acc + expand(b))
 }
 sum
}
main = fx() _ { debug(total(1)) }`)
	var stderr bytes.Buffer
	if status := run([]string{"-t", a.app}, &stderr); status != 0 || stderr.Len() != 0 {
		t.Fatalf("check: %d %s", status, stderr.String())
	}
	if status := run([]string{"-o", a.exe, a.app}, &stderr); status != 1 || !strings.Contains(stderr.String(), "app.tup:7:15: CGEN_UNSUPPORTED: expected a byte widening intrinsic provider") {
		t.Fatalf("build: %d %s", status, stderr.String())
	}
	noBodyFile(t, stagedC(a.app))
	noBodyFile(t, a.exe)
}

func TestLoopIndexLateFailureNative(t *testing.T) {
	checkEmbedded(t, `total = fn(n: Int) Int {
 text = "A\0é"
 _, sum = for i, acc = (0, 0); i < n {
  pos = i + 0
  b = text[pos] || { return -7 }
  (i + 1, int(b) + acc)
 }
 sum
}
main = fx() _ {
 debug(total(-1))
 debug(total(2))
 debug(total(4))
 debug(total(5))
}`, "0\n65\n429\n-7\n")
}

func TestLoopIndexEarlyReturnNative(t *testing.T) {
	checkEmbedded(t, `total = fn(n: Int) Int {
 digits = "0123456789ABCDEF"
 _, sum = for i, acc = (n, 0); i > 0 {
  pos = i - 1
  b = digits[pos] || { return -1 }
  (pos, acc + int(b))
 }
 sum
}
main = fx() _ {
 debug(total(0))
 debug(total(2))
 debug(total(16))
 debug(total(17))
}`, "0\n97\n930\n-1\n")
}
