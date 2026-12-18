package cgen

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/rowland/tuppence/tup/ir"
)

// EmitPrimaryMain translates a lowered entry point without language lookup.
func EmitPrimaryMain(main ir.PrimaryMain) (string, error) {
	if len(main.Steps) == 0 {
		return "", fmt.Errorf("empty entry point")
	}
	var body strings.Builder
	for i, step := range main.Steps {
		if step.Operation != ir.PrintI64Line {
			return "", fmt.Errorf("unsupported entry operation %d", step.Operation)
		}
		if i == len(main.Steps)-1 {
			fmt.Fprintf(&body, "    return tu_print_i64_line(%s);", cInteger(step.Value))
		} else {
			fmt.Fprintf(&body, "    if (tu_print_i64_line(%s) != TU_OK) return TU_ERROR;\n", cInteger(step.Value))
		}
	}
	return executableC("static tu_status tu_user_main(void) {\n"+body.String()+"\n}\n", true, false), nil
}

func executableC(functions string, prints, returnsInt bool) string {
	call, success := "tu_status status = tu_user_main();", "EXIT_SUCCESS"
	if returnsInt {
		call = "int64_t result;\n    tu_status status = tu_user_main(&result);"
		success = "(int)result"
	}
	var printer string
	if prints {
		printer = printI64Line
	}
	return fmt.Sprintf(`#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
%s
%s
%s
int main(void) {
    %s
    return status != TU_OK || fflush(stdout) == EOF ? EXIT_FAILURE : %s;
}
`, statusType, printer, functions, call, success)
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
