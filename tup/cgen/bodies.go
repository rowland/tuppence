package cgen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/rowland/tuppence/tup/ir"
)

// EmitIntrinsicBodies produces only the direct intrinsic wrappers in a snapshot.
// Inputs/outputs use a provisional unboxed ABI, not a Tuppence runtime ABI.
func EmitIntrinsicBodies(p ir.IndexedProgram) (string, error) {
	if !p.Valid() {
		return "", fmt.Errorf("invalid semantic snapshot")
	}
	for _, d := range p.Diagnostics {
		if d.Severity == ir.SeverityError {
			return "", fmt.Errorf("cannot emit: %s", d.Message)
		}
	}
	var out strings.Builder
	out.WriteString(Preamble)
	emitted := make(map[ir.IntrinsicSignature]bool)
	for _, call := range p.Intrinsics {
		helper, err := TemplateFor(call.Signature)
		if err != nil {
			return "", err
		}
		if !emitted[call.Signature] {
			out.WriteString(helper.Code)
			emitted[call.Signature] = true
		}
		fn, _ := p.Functions.Find(call.Owner)
		var params, args []string
		for i, param := range fn.Parameters {
			storage := p.IntrinsicStorage(param.Type)
			if storage == 0 {
				return "", fmt.Errorf("unsupported parameter %d in function %d", i, fn.ID)
			}
			params = append(params, fmt.Sprintf("%s p%d", ctype(storage), i))
		}
		for i, k := range call.Signature.Inputs {
			if k != 0 {
				args = append(args, fmt.Sprintf("p%d", call.Operands[i]))
			}
		}
		if call.Signature.Name == "format_float" {
			params = append(params, "tu_float_buffer *buffer")
			args = append(args, "buffer")
		}
		if call.Signature.Result.Valid() {
			params = append(params, ctype(call.Signature.Result)+" *out")
			args = append(args, "out")
		}
		fmt.Fprintf(&out, "static inline tu_status tu_body_%d(%s) {\n", fn.ID, strings.Join(params, ", "))
		for i := range fn.Parameters {
			if !slices.Contains(args, fmt.Sprintf("p%d", i)) {
				fmt.Fprintf(&out, "    (void)p%d;\n", i)
			}
		}
		fmt.Fprintf(&out, "    return %s(%s);\n}\n", helper.Symbol, strings.Join(args, ", "))
	}
	return out.String(), nil
}
