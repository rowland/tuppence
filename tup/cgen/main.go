package cgen

import (
	"fmt"
	"math"
	"strconv"

	"github.com/rowland/tuppence/tup/ir"
)

// EmitPrimaryMain translates a lowered entry point without language lookup.
func EmitPrimaryMain(main ir.PrimaryMain) (string, error) {
	if main.Operation != ir.PrintI64Line {
		return "", fmt.Errorf("unsupported entry operation %d", main.Operation)
	}
	return fmt.Sprintf(`#include <inttypes.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>

static void tu_print_i64_line(int64_t value) {
    if (printf("%%" PRId64 "\n", value) < 0) exit(EXIT_FAILURE);
}

static void tu_user_main(void) {
    tu_print_i64_line(%s);
}

int main(void) {
    tu_user_main();
    return fflush(stdout) == EOF ? EXIT_FAILURE : EXIT_SUCCESS;
}
`, cInteger(main.Value)), nil
}

func cInteger(value int64) string {
	if value == math.MinInt64 {
		return "INT64_MIN"
	}
	if value < 0 {
		return "-INT64_C(" + strconv.FormatInt(-value, 10) + ")"
	}
	return "INT64_C(" + strconv.FormatInt(value, 10) + ")"
}
