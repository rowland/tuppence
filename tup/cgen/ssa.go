package cgen

import (
	"fmt"
	"strings"

	"github.com/rowland/tuppence/tup/ir"
)

// EmitSSA translates verified functions in block order.
func EmitSSA(p ir.SSAProgram) (string, error) {
	if err := ir.VerifySSA(p); err != nil {
		return "", err
	}
	var code strings.Builder
	var helpers strings.Builder
	if p.Bytes != 0 {
		helpers.WriteString(bytesType)
	}
	symbols := make(map[ir.SSAOpcode]string)
	prints, returnsInt := false, false
	for _, f := range p.Functions {
		if f.ID == p.Entry {
			returnsInt = f.Result != 0
		} else {
			fmt.Fprintf(&code, "%s;\n", ssaSignature(f, p))
		}
	}
	for _, f := range p.Functions {
		fmt.Fprintf(&code, "%s {\n", ssaSignature(f, p))
		values := make(map[ir.SSAValueID]string)
		params := make(map[ir.SSABlockID][]ir.SSAValue)
		for _, block := range f.Blocks[1:] {
			params[block.ID] = block.Parameters
			for _, param := range block.Parameters {
				fmt.Fprintf(&code, "    %s v%d;\n", ssaType(p, param.Type), param.ID)
			}
		}
		edge := func(e ir.SSAEdge, indent string) {
			dst := params[e.Target]
			// Only a backedge targets already emitted parameters. Snapshot all
			// sources before overwriting any of them, including cyclic swaps.
			if len(dst) != 0 && values[dst[0].ID] != "" {
				fmt.Fprintf(&code, "%s{\n", indent)
				for i, param := range dst {
					fmt.Fprintf(&code, "%s    %s next%d = %s;\n", indent, ssaType(p, param.Type), i, values[e.Args[i]])
				}
				for i, param := range dst {
					fmt.Fprintf(&code, "%s    v%d = next%d;\n", indent, param.ID, i)
				}
				fmt.Fprintf(&code, "%s}\n", indent)
			} else {
				for i, param := range dst {
					fmt.Fprintf(&code, "%sv%d = %s;\n", indent, param.ID, values[e.Args[i]])
				}
			}
			fmt.Fprintf(&code, "%sgoto b%d;\n", indent, e.Target)
		}
		status := "tu_status status"
		for i, block := range f.Blocks {
			if i != 0 {
				fmt.Fprintf(&code, "b%d: ;\n", block.ID)
			}
			for _, param := range block.Parameters {
				values[param.ID] = fmt.Sprintf("v%d", param.ID)
				fmt.Fprintf(&code, "    (void)v%d;\n", param.ID)
			}
			for _, op := range block.Instructions {
				args := make([]string, 0, len(op.Args)+1)
				for _, id := range op.Args {
					args = append(args, values[id])
				}
				var callee string
				switch op.Op {
				case ir.SSAConstBytes:
					id := op.Result.ID
					// Static backing survives returns. Empty spans need no array.
					data := "NULL"
					if len(op.Bytes) != 0 {
						data = fmt.Sprintf("data%d", id)
						fmt.Fprintf(&code, "    static const uint8_t %s[] = {", data)
						for _, b := range op.Bytes {
							fmt.Fprintf(&code, "%d,", b)
						}
						code.WriteString("};\n")
					}
					values[id] = fmt.Sprintf("v%d", id)
					fmt.Fprintf(&code, "    const tu_bytes v%d = {%s, %d};\n    (void)v%d;\n", id, data, len(op.Bytes), id)
					continue
				case ir.SSAIndexBytesI64:
					if symbols[op.Op] == "" {
						helpers.WriteString(checkedByteIndex)
						symbols[op.Op] = "tu_index_bytes_i64"
					}
					ok, payload := fmt.Sprintf("v%d", op.Result.ID), fmt.Sprintf("v%d", op.Payload.ID)
					values[op.Result.ID], values[op.Payload.ID] = ok, payload
					fmt.Fprintf(&code, "    uint8_t %s;\n    const uint8_t %s = %s(%s, %s, &%s);\n", payload, ok, symbols[op.Op], args[0], args[1], payload)
					continue
				case ir.SSAWidenU8I64:
					values[op.Result.ID] = "(int64_t)(" + args[0] + ")"
					continue
				case ir.SSAConstI64:
					values[op.Result.ID] = cInteger(op.Integer)
					continue
				case ir.SSANotBool:
					values[op.Result.ID] = "!(" + args[0] + ")"
					continue
				case ir.SSAPrintI64Line:
					prints = true
					callee = "tu_print_i64_line"
				case ir.SSACall:
					callee = fmt.Sprintf("tu_fn_%d", op.Callee)
				default:
					callee = symbols[op.Op]
					if callee == "" {
						helper, err := ssaTemplate(op.Op)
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
					fmt.Fprintf(&code, "    %s %s;\n", ssaType(p, op.Result.Type), name)
					args = append(args, "&"+name)
				}
				fmt.Fprintf(&code, "    %s = %s(%s);\n    if (status != TU_OK) return status;\n", status, callee, strings.Join(args, ", "))
				status = "status"
			}
			switch br := block.Branch; {
			case br != nil:
				fmt.Fprintf(&code, "    if (%s) {\n", values[br.Condition])
				edge(br.True, "        ")
				code.WriteString("    } else {\n")
				edge(br.False, "        ")
				code.WriteString("    }\n")
			case block.Jump != nil:
				edge(*block.Jump, "    ")
			default:
				if block.Return.Value != 0 {
					fmt.Fprintf(&code, "    *out = %s;\n", values[block.Return.Value])
				}
				code.WriteString("    return TU_OK;\n")
			}
		}
		code.WriteString("}\n")
	}
	return executableC(helpers.String()+code.String(), prints, returnsInt), nil
}

// Bounds failure is a false result, not a runtime status failure.
const checkedByteIndex = `static uint8_t tu_index_bytes_i64(tu_bytes a, int64_t i, uint8_t *out) {
    if (i < 0 || (uint64_t)i >= a.len) return 0;
    *out = a.data[i];
    return 1;
}
`

func ssaTemplate(op ir.SSAOpcode) (Template, error) {
	if sig, ok := op.ComparisonSignature(); ok {
		return TemplateFor(sig)
	}
	sig, ok := op.ArithmeticSignature()
	if !ok {
		return Template{}, fmt.Errorf("unsupported SSA opcode %d", op)
	}
	return TemplateFor(sig)
}

func ssaType(p ir.SSAProgram, t ir.TypeID) string {
	switch t {
	case p.Bytes:
		return ctype(ir.StorageBytes)
	case p.U8:
		return ctype(ir.StorageU8)
	case p.Bool:
		return ctype(ir.StorageBOOL)
	}
	return ctype(ir.StorageI64)
}

// Data results are distinct from status and are written only on success.
func ssaSignature(f ir.SSAFunction, p ir.SSAProgram) string {
	var args []string
	for _, param := range f.Blocks[0].Parameters {
		args = append(args, fmt.Sprintf("%s v%d", ssaType(p, param.Type), param.ID))
	}
	if f.Result != 0 {
		args = append(args, ssaType(p, f.Result)+" *out")
	}
	if len(args) == 0 {
		args = append(args, "void")
	}
	if f.ID == p.Entry {
		return fmt.Sprintf("static tu_status tu_user_main(%s)", strings.Join(args, ", "))
	}
	return fmt.Sprintf("tu_status tu_fn_%d(%s)", f.ID, strings.Join(args, ", "))
}
