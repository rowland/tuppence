#!/bin/sh
# Count IR work without production hooks or machine-dependent timing limits.
# Compare two embedded-core checks (including snapshot verification) to
# subtract provider startup. Each additional binding contributes two uses.
set -eu
cd "$(dirname "$0")/../tup"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
go test -c -covermode=count -coverpkg=./ir -o "$tmp/check" ./compiler
for n in 2 32; do
    "$tmp/check" -test.run '^$' -test.bench "^BenchmarkCheckedBodyScale$/^core=true$/^$n$/^Check$" \
        -test.benchtime=1x -test.coverprofile="$tmp/$n"
done
# The entry block starts on the method signature line. Fail closed if a
# method moves, coverage changes format, or the benchmark stops running.
awk '
NR == FNR {
    if (/^func .* callConstructorType\(/) ctor = FNR
    if (/^func .* callVisibilityForOwner\(/) vis = FNR
    next
}
/\/ir\/function_lookup.go:/ {
    split($1, loc, /:/)
    line = int(loc[2])
    if (line == ctor || line == vis) count[FILENAME,line] = $3
}
END {
    uses = 2 * (32 - 2)
    c = count[ARGV[3],ctor] - count[ARGV[2],ctor]
    v = count[ARGV[3],vis] - count[ARGV[2],vis]
    print "extra uses:", uses, "constructor lookups:", c, "visibility checks:", v
    # Allow multiple passes and overloads, not a full core scan per use.
    if (!count[ARGV[2],ctor] || !count[ARGV[2],vis] || c <= 0 || v <= 0 || c > 64*uses || v > 128*uses) exit 1
}' ir/function_lookup.go "$tmp/2" "$tmp/32"
