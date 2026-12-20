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
	symbols := make(map[ir.SSAOpcode]string)
	packed := usesOwnedBytes(p)
	if packed {
		helpers.WriteString(packedBytesRuntime)
	} else if p.Bytes != 0 {
		helpers.WriteString(bytesType)
	}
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
		slots := ownerSlots(p, f, packed)
		status, failure, success := "tu_status status", "return status", "return TU_OK"
		if len(slots) != 0 {
			code.WriteString("    tu_status status = TU_OK;\n")
			status, failure, success = "status", "goto cleanup", "goto cleanup"
			for _, slot := range slots {
				if slot.Type == p.ByteArray && symbols[ir.SSAReserveBytes] == "" {
					helpers.WriteString(byteArrayRuntime)
					symbols[ir.SSAReserveBytes] = "tu_reserve_bytes"
				}
				fmt.Fprintf(&code, "    %s v%d = {0};\n", ssaType(p, slot.Type), slot.ID)
			}
		}
		values := make(map[ir.SSAValueID]string)
		params := make(map[ir.SSABlockID][]ir.SSAValue)
		for _, block := range f.Blocks[1:] {
			params[block.ID] = block.Parameters
			for _, param := range block.Parameters {
				if param.Type == p.ByteArray || packed && param.Type == p.Bytes {
					continue
				}
				fmt.Fprintf(&code, "    %s v%d;\n", ssaType(p, param.Type), param.ID)
			}
		}
		edge := func(e ir.SSAEdge, indent string) {
			dst := params[e.Target]
			// Snapshot all backedge sources, retaining each owner occurrence
			// before dropping any destination, including swaps and duplicates.
			source := func(i int) string {
				s := values[e.Args[i]]
				if dst[i].Type == p.ByteArray {
					return "tu_share_bytes(" + s + ")"
				}
				if packed && dst[i].Type == p.Bytes {
					return "tu_share_string(" + s + ")"
				}
				return s
			}
			assign := func(indent string, param ir.SSAValue, src string) {
				if param.Type == p.ByteArray {
					fmt.Fprintf(&code, "%stu_take_bytes(&v%d, %s);\n", indent, param.ID, src)
				} else if packed && param.Type == p.Bytes {
					fmt.Fprintf(&code, "%stu_take_string(&v%d, %s);\n", indent, param.ID, src)
				} else {
					fmt.Fprintf(&code, "%sv%d = %s;\n", indent, param.ID, src)
				}
			}
			if len(dst) != 0 && values[dst[0].ID] != "" {
				fmt.Fprintf(&code, "%s{\n", indent)
				for i, param := range dst {
					fmt.Fprintf(&code, "%s    %s next%d = %s;\n", indent, ssaType(p, param.Type), i, source(i))
				}
				for i, param := range dst {
					assign(indent+"    ", param, fmt.Sprintf("next%d", i))
				}
				fmt.Fprintf(&code, "%s}\n", indent)
			} else {
				for i, param := range dst {
					assign(indent, param, source(i))
				}
			}
			fmt.Fprintf(&code, "%sgoto b%d;\n", indent, e.Target)
		}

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
				case ir.SSAReserveBytes:
					callee = symbols[op.Op]
				case ir.SSAAppendByte, ir.SSAPrependByte:
					if symbols[op.Op] == "" {
						helpers.WriteString(insertByteRuntime)
						symbols[ir.SSAAppendByte] = "tu_insert_byte"
						symbols[ir.SSAPrependByte] = "tu_insert_byte"
					}
					front := "0"
					if op.Op == ir.SSAPrependByte {
						front = "1"
					}
					args = append(args, front)
					callee = symbols[op.Op]
				case ir.SSAPackBytes:
					if symbols[op.Op] == "" {
						helpers.WriteString(packBytesRuntime)
						symbols[op.Op] = "tu_pack_bytes"
					}
					callee = symbols[op.Op]
				case ir.SSAConcatBytes:
					if symbols[op.Op] == "" {
						helpers.WriteString(concatBytesRuntime)
						symbols[op.Op] = "tu_concat_bytes"
					}
					callee = symbols[op.Op]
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
					owner := ""
					if packed {
						owner = ", NULL"
					}
					fmt.Fprintf(&code, "    const tu_bytes v%d = {%s, %d%s};\n    (void)v%d;\n", id, data, len(op.Bytes), owner, id)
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
					if packed && op.Result.Type == p.Bytes {
						// No instruction can read its own result slot. Clear the
						// previous iteration's owner even if this operation fails.
						fmt.Fprintf(&code, "    tu_take_string(&%s, (tu_bytes){0});\n", name)
					} else if op.Result.Type != p.ByteArray {
						fmt.Fprintf(&code, "    %s %s;\n", ssaType(p, op.Result.Type), name)
					}
					args = append(args, "&"+name)
				}
				fmt.Fprintf(&code, "    %s = %s(%s);\n    if (status != TU_OK) %s;\n", status, callee, strings.Join(args, ", "), failure)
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
					result := values[block.Return.Value]
					if packed && f.Result == p.Bytes {
						result = "tu_share_string(" + result + ")"
					}
					fmt.Fprintf(&code, "    *out = %s;\n", result)
				}
				fmt.Fprintf(&code, "    %s;\n", success)
			}
		}
		if len(slots) != 0 {
			code.WriteString("cleanup:\n")
			for _, slot := range slots {
				if slot.Type == p.Bytes {
					fmt.Fprintf(&code, "    tu_drop_string(v%d);\n", slot.ID)
				} else {
					fmt.Fprintf(&code, "    tu_drop_bytes(v%d);\n", slot.ID)
				}
			}
			code.WriteString("    return status;\n")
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
	case p.ByteArray:
		return "tu_byte_array"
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
