package cgen

import (
	"fmt"
	"strings"

	"github.com/rowland/tuppence/tup/ir"
)

// EmitSSA translates single-block functions in instruction order.
func EmitSSA(p ir.SSAProgram) (string, error) {
	if err := ir.VerifySSA(p); err != nil {
		return "", err
	}
	var code strings.Builder
	var helpers strings.Builder
	symbols := make(map[ir.SSAOpcode]string)
	prints, returnsInt := false, false
	for _, f := range p.Functions {
		// Until C supports these shapes, never silently emit just the first block.
		if p.Bool != 0 || len(f.Blocks) != 1 {
			return "", fmt.Errorf("unsupported SSA shape for function %d", f.ID)
		}
		if f.ID == p.Entry {
			returnsInt = f.Result != 0
		} else {
			fmt.Fprintf(&code, "%s;\n", ssaSignature(f, p.Entry))
		}
	}
	for _, f := range p.Functions {
		fmt.Fprintf(&code, "%s {\n", ssaSignature(f, p.Entry))
		block := f.Blocks[0]
		values := make(map[ir.SSAValueID]string)
		for _, param := range block.Parameters {
			values[param.ID] = fmt.Sprintf("v%d", param.ID)
			fmt.Fprintf(&code, "    (void)v%d;\n", param.ID)
		}
		status := "tu_status status"
		for _, op := range block.Instructions {
			args := make([]string, 0, len(op.Args)+1)
			for _, id := range op.Args {
				args = append(args, values[id])
			}
			var callee string
			switch op.Op {
			case ir.SSAConstI64:
				values[op.Result.ID] = cInteger(op.Integer)
				continue
			case ir.SSAPrintI64Line:
				prints = true
				callee = "tu_print_i64_line"
			case ir.SSACall:
				callee = fmt.Sprintf("tu_fn_%d", op.Callee)
			default:
				callee = symbols[op.Op]
				if callee == "" {
					sig, ok := op.Op.ArithmeticSignature()
					if !ok {
						return "", fmt.Errorf("unsupported SSA opcode %d", op.Op)
					}
					helper, err := TemplateFor(sig)
					if err != nil {
						return "", err
					}
					// Emit once in first-use order, never map order.
					helpers.WriteString(helper.Code)
					callee = helper.Symbol
					symbols[op.Op] = callee
				}
			}
			if id := op.Result.ID; id != 0 {
				name := fmt.Sprintf("v%d", id)
				values[id] = name
				fmt.Fprintf(&code, "    int64_t %s;\n", name)
				args = append(args, "&"+name)
			}
			fmt.Fprintf(&code, "    %s = %s(%s);\n    if (status != TU_OK) return status;\n", status, callee, strings.Join(args, ", "))
			status = "status"
		}
		if block.Return.Value != 0 {
			fmt.Fprintf(&code, "    *out = %s;\n", values[block.Return.Value])
		}
		code.WriteString("    return TU_OK;\n}\n")
	}
	return executableC(helpers.String()+code.String(), prints, returnsInt), nil
}

// Data results are distinct from status and are written only on success.
func ssaSignature(f ir.SSAFunction, entry ir.FunctionID) string {
	var args []string
	for _, p := range f.Blocks[0].Parameters {
		args = append(args, fmt.Sprintf("int64_t v%d", p.ID))
	}
	if f.Result != 0 {
		args = append(args, "int64_t *out")
	}
	if len(args) == 0 {
		args = append(args, "void")
	}
	if f.ID == entry {
		return fmt.Sprintf("static tu_status tu_user_main(%s)", strings.Join(args, ", "))
	}
	return fmt.Sprintf("tu_status tu_fn_%d(%s)", f.ID, strings.Join(args, ", "))
}
