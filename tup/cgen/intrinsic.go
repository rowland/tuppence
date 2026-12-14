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
typedef struct { const uint8_t *data; size_t len; } tu_bytes;
typedef enum { TU_OK, TU_ERROR, TU_POLICY } tu_status;
_Static_assert(sizeof(_Float16)==2 && sizeof(float)==4 && sizeof(double)==8, "unsupported scalar layout");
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
	signed := k <= ir.StorageI64
	fail := "TU_POLICY"
	if s.Checked {
		fail = "TU_ERROR"
	}
	t := ctype(k)
	switch op {
	case "neg", "add", "sub", "mul":
		inputs := "a, b"
		if op == "neg" {
			op = "sub"
			inputs = "0, a"
		}
		return fmt.Sprintf("%s v;\nif (__builtin_%s_overflow(%s, &v)) return %s;\n*out = v;", t, op, inputs, fail)
	case "div", "mod":
		zero := "return " + fail + ";"
		if op == "div" && !s.Checked {
			zero = "{ *out = 0; return TU_OK; }"
		}
		body := "if (b == 0) " + zero + "\n"
		if signed {
			overflow := "return " + fail + ";"
			if op == "mod" {
				overflow = "{ *out = 0; return TU_OK; }"
			}
			body += "if (a == INT" + width + "_MIN && b == -1) " + overflow + "\n"
		}
		if op == "div" {
			return body + "*out = a / b;"
		}
		return body + "*out = a % b;"
	case "shl", "shr":
		body := "if (b < 0 || b >= " + width + ") return TU_POLICY;\n"
		if signed {
			body += "if (a < 0) return TU_POLICY;\n"
		}
		if op == "shr" {
			return body + "*out = a >> b;"
		}
		limit := "INT" + width + "_MAX"
		if !signed {
			limit = "U" + limit
		}
		return body + "if ((uint64_t)a > ((uint64_t)" + limit + " >> b)) return TU_POLICY;\n*out = (uint64_t)a << b;"
	case "pow":
		guard := ""
		if signed {
			guard = "if (b < 0) return TU_POLICY;\n"
		}
		return guard + t + ` v = 1;
while (b) {
    if ((b & 1) && __builtin_mul_overflow(v, a, &v)) return TU_POLICY;
    b >>= 1;
    if (b && __builtin_mul_overflow(a, a, &a)) return TU_POLICY;
}
*out = v;`
	}
	return ""
}

func floatingBody(s ir.IntrinsicSignature, op string) string {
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
