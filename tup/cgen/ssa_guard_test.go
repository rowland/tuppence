package cgen

import (
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestEmitSSAUnsupportedShapes(t *testing.T) {
	for name, edit := range map[string]func(*ir.SSAProgram){

		"bool helper": func(p *ir.SSAProgram) {
			p.Bool = 44
			at := p.Functions[0].Origin
			b := ir.SSABlock{ID: 1, Origin: at, Parameters: []ir.SSAValue{{ID: 1, Type: p.Bool, Origin: at}}, Return: ir.SSAReturn{Value: 1, Origin: at}}
			p.Functions = append(p.Functions, ir.SSAFunction{ID: 55, Effect: ir.EffectPure, Result: p.Bool, Origin: at, Blocks: []ir.SSABlock{b}})
		},
		"jump": func(p *ir.SSAProgram) {
			f := &p.Functions[1]
			b := &f.Blocks[0]
			end := ir.SSABlock{ID: 2, Origin: b.Origin, Return: b.Return}
			b.Return = ir.SSAReturn{}
			b.Jump = &ir.SSAEdge{Target: 2, Origin: b.Origin}
			f.Blocks = append(f.Blocks, end)
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := ssaExample()
			edit(&p)
			if err := ir.VerifySSA(p); err != nil {
				t.Fatal(err)
			}
			if code, err := EmitSSA(p); err == nil || code != "" {
				t.Fatalf("unsupported SSA yielded %d bytes, err=%v", len(code), err)
			}
		})
	}
}
