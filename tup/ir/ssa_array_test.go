package ir

import (
	"strings"
	"testing"
)

func localArrayProgram() SSAProgram {
	at := Span{File: 1, End: 10}
	p := SSAProgram{Entry: 1, I64: 11, U8: 13, Bool: 14, Bytes: 15, ByteArray: 17}
	v := func(id SSAValueID, t TypeID) SSAValue { return SSAValue{ID: id, Type: t, Origin: at} }
	p.Functions = []SSAFunction{
		{ID: 1, Effect: Effectful, Origin: at, Blocks: []SSABlock{{ID: 1, Origin: at, Return: SSAReturn{Origin: at}}}},
		{ID: 2, Effect: EffectPure, Origin: at, Blocks: []SSABlock{{ID: 1, Origin: at, Parameters: []SSAValue{v(1, p.I64), v(2, p.U8)}, Instructions: []SSAInstruction{
			{Op: SSAReserveBytes, Args: []SSAValueID{1}, Result: v(3, p.ByteArray), Origin: at},
			{Op: SSAAppendByte, Args: []SSAValueID{3, 2}, Result: v(4, p.ByteArray), Origin: at},
		}, Return: SSAReturn{Origin: at}}}},
	}
	return p
}
func TestSSAArrayLocal(t *testing.T) {
	p := localArrayProgram()
	for _, op := range []SSAOpcode{SSAAppendByte, SSAPrependByte} {
		p.Functions[1].Blocks[0].Instructions[1].Op = op
		if err := VerifySSA(p); err != nil {
			t.Fatal(op, err)
		}
	}
}

func TestSSAArrayInvalid(t *testing.T) {
	for _, name := range []string{
		"integer", "bool", "bytes", "byte", "missing byte", "parameter", "result", "missing array",
		"reserve type", "reserve arity", "reserve callee", "reserve literal", "reserve payload", "reserve result",
		"append array", "append byte", "append arity", "append integer", "append callee", "append result", "append bytes", "append forward",
	} {
		t.Run(name, func(t *testing.T) {
			p := localArrayProgram()
			f := &p.Functions[1]
			b := &f.Blocks[0]
			r, a := &b.Instructions[0], &b.Instructions[1]
			switch name {
			case "integer", "bool", "bytes", "byte", "missing byte":
				p.Functions = p.Functions[:1]
				switch name {
				case "integer":
					p.ByteArray = p.I64
				case "bool":
					p.ByteArray = p.Bool
				case "bytes":
					p.ByteArray = p.Bytes
				case "byte":
					p.ByteArray = p.U8
				case "missing byte":
					p.U8 = 0
				}
			case "parameter":
				b.Parameters = append(b.Parameters, SSAValue{ID: 5, Type: p.ByteArray, Origin: b.Origin})
			case "result":
				f.Result = p.ByteArray
				b.Return.Value = 4
			case "missing array":
				p.ByteArray = 0
				b.Instructions = b.Instructions[:1]
				r.Result = SSAValue{}
			case "reserve type":
				r.Args[0] = 2
			case "reserve arity":
				r.Args = nil
			case "reserve callee":
				r.Callee = 2
			case "reserve literal":
				r.Integer = 1
			case "reserve payload":
				r.Payload = a.Result
			case "reserve result":
				r.Result.Type = p.Bytes
				b.Instructions = b.Instructions[:1]
			case "append array":
				a.Args[0] = 1
			case "append byte":
				a.Args[1] = 1
			case "append arity":
				a.Args = a.Args[:1]
			case "append integer":
				a.Integer = 1
			case "append callee":
				a.Callee = 2
			case "append result":
				a.Result.Type = p.Bytes
			case "append bytes":
				a.Bytes = []byte{}
			case "append forward":
				a.Args[0] = 4
			}
			if VerifySSA(p) == nil {
				t.Fatal("accepted invalid byte array SSA")
			}
			if strings.HasPrefix(name, "append ") {
				a.Op = SSAPrependByte
				if VerifySSA(p) == nil {
					t.Fatal("accepted invalid byte array SSA with prepend")
				}
			}
		})
	}
}
