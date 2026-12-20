// Package cgen prepares C fragments from checked Tuppence IR. This is not a
// complete backend. No template aborts or installs an exception handler.
package cgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/rowland/tuppence/tup/ir"
)

// TU_POLICY marks an unsettled core-library case, never a language value.
// An eventual emitter must handle every non-OK result before reading *out.
const Preamble = `#include <stdint.h>
#include <string.h>
#include <math.h>
#include <stdio.h>
typedef struct { char data[48]; } tu_float_buffer;
` + bytesType + statusType + `
_Static_assert(sizeof(_Float16)==2 && sizeof(float)==4 && sizeof(double)==8, "unsupported scalar layout");
`

const bytesType = `typedef struct { const uint8_t *data; size_t len; } tu_bytes;
`
const statusType = `typedef enum { TU_OK, TU_ERROR, TU_POLICY } tu_status;`

const printI64Line = `#include <inttypes.h>
static inline tu_status tu_print_i64_line(int64_t value) {
    return printf("%" PRId64 "\n", value) < 0 ? TU_ERROR : TU_OK;
}
`

type Template struct{ Symbol, Code string }

func ctype(k ir.StorageKind) string {
	switch k {
	case ir.StorageBytes:
		return "tu_bytes"
	case ir.StorageBOOL:
		return "uint8_t"
	case ir.StorageF16:
		return "_Float16"
	case ir.StorageF32:
		return "float"
	case ir.StorageF64:
		return "double"
	}
	name := k.ScalarName()
	if strings.HasPrefix(name, "U") {
		return "uint" + name[1:] + "_t"
	}
	return "int" + name[1:] + "_t"
}

// TemplateFor emits a typed helper, not an expression macro: each argument
// is evaluated once, and output storage is written only on success.
func TemplateFor(s ir.IntrinsicSignature) (Template, error) {
	if s.IsPrintI64Line() {
		return Template{Symbol: "tu_print_i64_line", Code: printI64Line}, nil
	}
	if !slices.Contains(ir.IntrinsicSignatures(), s) {
		return Template{}, fmt.Errorf("unknown intrinsic: %v", s)
	}
	symbol := "tu_" + strings.TrimSuffix(s.Name, "?")
	var params []string
	for i, k := range s.Inputs {
		if k == 0 {
			break
		}
		symbol += "_" + k.StorageName()
		params = append(params, ctype(k)+" "+[]string{"a", "b", "c"}[i])
	}
	symbol += "_" + s.Result.StorageName()
	if s.Name == "format_float" {
		params = append(params, "tu_float_buffer *buffer")
	}
	params = append(params, ctype(s.Result)+" *out")
	var body string
	if s.Inputs[0] == ir.StorageBytes {
		body = byteBody(s.Name)
	} else {
		body = scalarBody(s)
	}
	if body == "" {
		return Template{}, fmt.Errorf("no C template for %v", s)
	}
	return Template{symbol, fmt.Sprintf("static inline tu_status %s(%s) {\n    %s\n    return TU_OK;\n}\n", symbol, strings.Join(params, ", "), strings.ReplaceAll(body, "\n", "\n    "))}, nil
}

func scalarBody(s ir.IntrinsicSignature) string {
	k := s.Inputs[0]
	floating := k >= ir.StorageF16 && k <= ir.StorageF64
	op := strings.TrimPrefix(s.Name, "checked_")
	if !floating && s.Inputs[1] != 0 && k != s.Inputs[1] && (strings.HasSuffix(op, "?") || op == "compare_to") {
		// Only UInt64 cannot be represented in int64_t. Test the signed operand
		// before comparing the two nonnegative magnitudes.
		cmp := "((int64_t)a > (int64_t)b) - ((int64_t)a < (int64_t)b)"
		if k == ir.StorageU64 {
			cmp = "b < 0 ? 1 : (a > (uint64_t)b) - (a < (uint64_t)b)"
		} else if s.Inputs[1] == ir.StorageU64 {
			cmp = "a < 0 ? -1 : ((uint64_t)a > b) - ((uint64_t)a < b)"
		}
		suffix := map[string]string{"eq?": " == 0", "lt?": " < 0", "gt?": " > 0", "lte?": " <= 0", "gte?": " >= 0"}[op]
		return "*out = (" + cmp + ")" + suffix + ";"
	}
	if sym := map[string]string{"eq?": "==", "lt?": "<", "gt?": ">", "lte?": "<=", "gte?": ">=", "and": "&", "or": "|", "xor": "^"}[op]; sym != "" {
		return "*out = a " + sym + " b;"
	}
	switch op {
	case "not":
		return "*out = ~a;"
	case "compare_to":
		guard := ""
		if floating {
			guard = "if (isnan(a) || isnan(b)) return TU_POLICY;\n"
		}
		return guard + "*out = (a > b) - (a < b);"
	case "to_int":
		if s.Inputs[0] == ir.StorageU64 {
			return "*out = a > INT64_MAX ? INT64_MAX : (int64_t)a;"
		}
		// Guard before casting: INT64_MAX rounds up to 2^63 in double.
		return `double value = (double)a;
if (isnan(value)) *out = 0;
else if (value >= 0x1p63) *out = INT64_MAX;
else if (value <= -0x1p63) *out = INT64_MIN;
else *out = (int64_t)value;`
	case "widen":
		return "*out = a;"
	case "bit_cast":
		return `_Static_assert(sizeof(a)==sizeof(*out), "bit width");
memcpy(out, &a, sizeof(a));`
	}
	if floating {
		return floatingBody(s, op)
	}
	return integerBody(s, op)
}

func integerBody(s ir.IntrinsicSignature, op string) string {
	k := s.Inputs[0]
	width := k.ScalarName()[1:]
	t := ctype(k)
	switch op {
	case "index":
		// The unsigned comparison rejects negative keys before any shift.
		return "*out = (uint64_t)b < " + width + " && (((uint64_t)a >> b) & 1);"
	case "neg", "add", "sub", "mul":
		inputs := "a, b"
		if op == "neg" {
			op = "sub"
			inputs = "0, a"
		}
		// GNU overflow builtins store the wrapped result even on overflow.
		expr := "__builtin_" + op + "_overflow(" + inputs + ", &v)"
		if s.Checked {
			return t + " v; if (" + expr + ") return TU_ERROR; *out = v;"
		}
		return t + " v; (void)" + expr + "; *out = v;"
	case "div", "mod":
		return integerDivision(s, op)
	case "shl", "shr":
		guard := "if ((uint64_t)b >= " + width + ") { *out = 0; return TU_OK; }\n"
		if op == "shr" {
			return guard + "*out = a >> b;"
		}
		return guard + "*out = (uint64_t)a << b;"
	case "pow":
		guard := ""
		if s.Inputs[1] <= ir.StorageI64 {
			guard = "if (b < 0) " + integerInvalid(s) + "\n"
		}
		multiply := func(dst string) string {
			expr := "__builtin_mul_overflow(" + dst + ", a, &" + dst + ")"
			if s.Checked {
				return "if (" + expr + ") return TU_ERROR;"
			}
			return "(void)" + expr + ";"
		}
		return guard + t + ` v = 1;
while (b) {
    if (b & 1) { ` + multiply("v") + ` }
    b >>= 1;
    if (b) { ` + multiply("a") + ` }
}
*out = v;`
	}
	return ""
}

func integerInvalid(s ir.IntrinsicSignature) string {
	if s.Checked {
		return "return TU_ERROR;"
	}
	return "{ *out = 0; return TU_OK; }"
}

// Divide without first narrowing either operand or converting a negative
// dividend to unsigned. No signed division is performed on MIN / -1.
func integerDivision(s ir.IntrinsicSignature, op string) string {
	a, b := s.Inputs[0], s.Inputs[1]
	body := "if (b == 0) " + integerInvalid(s) + "\n"
	symbol := "/"
	if op == "mod" {
		symbol = "%"
	}
	if a >= ir.StorageU8 && b >= ir.StorageU8 {
		return body + "*out = a " + symbol + " b;"
	}
	if a == ir.StorageU64 || b == ir.StorageU64 {
		// Exactly one operand is I64. Unsigned subtraction also handles INT64_MIN.
		signed := "a"
		lhs, rhs := "magnitude", "b"
		if a == ir.StorageU64 {
			signed = "b"
			lhs, rhs = "a", "magnitude"
		}
		body += fmt.Sprintf("uint64_t magnitude = %[1]s < 0 ? 0 - (uint64_t)%[1]s : (uint64_t)%[1]s;\nuint64_t v = %s %s %s;\n", signed, lhs, symbol, rhs)
		if a == ir.StorageU64 && op == "mod" {
			return body + "*out = v;"
		}
		if a == ir.StorageU64 && s.Checked {
			body += "if (b < 0 && v != 0) return TU_ERROR;\n"
		}
		return body + "*out = " + signed + " < 0 ? 0 - v : v;"
	}
	if a <= ir.StorageI64 && b <= ir.StorageI64 {
		special := "{ *out = a; return TU_OK; }"
		if op == "mod" {
			special = "{ *out = 0; return TU_OK; }"
		} else if s.Checked {
			special = "return TU_ERROR;"
		}
		body += "if (a == INT" + a.ScalarName()[1:] + "_MIN && b == -1) " + special + "\n"
	}
	if a == b {
		return body + "*out = a " + symbol + " b;"
	}
	if a >= ir.StorageU8 && op == "div" && s.Checked {
		body += "if (b < 0 && (int64_t)a / b != 0) return TU_ERROR;\n"
	}
	return body + "*out = (int64_t)a " + symbol + " (int64_t)b;"
}

func floatingBody(s ir.IntrinsicSignature, op string) string {
	if op == "format_float" {
		// The caller owns the backing buffer. A future runtime must copy or
		// retain these bytes before the buffer is reused. No shared scratch.
		return `char *p = buffer->data;
size_t cap = sizeof(buffer->data);
if (isnan(a)) strcpy(p, "NaN");
else if (isinf(a)) strcpy(p, signbit(a) ? "-Inf" : "Inf");
else {
    int n = snprintf(p, cap, "%.17g", (double)a);
    if (n < 0 || (size_t)n >= cap) return TU_POLICY;
    // Only accept decimal text from a C-compatible numeric locale.
    if (strspn(p, "0123456789+-.e") != (size_t)n) return TU_POLICY;
    if (!strpbrk(p, ".e")) {
        if ((size_t)n + 3 > cap) return TU_POLICY;
        strcpy(p+n, ".0");
    }
}
*out = (tu_bytes){(const uint8_t *)p, strlen(p)};`
	}
	expr := map[string]string{"neg": "-a", "add": "a + b", "sub": "a - b", "mul": "a * b", "div": "a / b", "mod": "fmod(a,b)", "pow": "pow(a,b)"}[op]
	if expr == "" {
		return ""
	}
	guard := ""
	if op == "div" || op == "mod" {
		zero := "return TU_POLICY;"
		if s.Checked {
			zero = "return TU_ERROR;"
		} else if op == "div" {
			zero = "{ *out = 0; return TU_OK; }"
		}
		guard = "if (b == 0) " + zero + "\n"
	}
	if s.Checked {
		return guard + ctype(s.Result) + " v = " + expr + ";\nif (!isfinite(v)) return TU_POLICY;\n*out = v;"
	}
	return guard + "*out = " + expr + ";"
}
