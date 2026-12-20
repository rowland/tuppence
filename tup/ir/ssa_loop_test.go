package ir

import "testing"

func TestSSANaturalBackedge(t *testing.T) {
	sample := func() SSAProgram {
		p := predicateSSA()
		f := &p.Functions[0]
		at := f.Origin
		entry := &f.Blocks[0]
		entry.Return = SSAReturn{}
		entry.Jump = &SSAEdge{10, []SSAValueID{1}, at}
		f.Blocks = append(f.Blocks,
			SSABlock{ID: 10, Origin: at, Parameters: []SSAValue{{4, p.I64, at}},
				Branch: &SSABranch{Condition: 3, True: SSAEdge{2, nil, at}, False: SSAEdge{6, nil, at}, Origin: at}},
			SSABlock{ID: 2, Origin: at, Jump: &SSAEdge{10, []SSAValueID{1}, at}},
			SSABlock{ID: 6, Origin: at, Return: SSAReturn{Origin: at}})
		return p
	}
	if err := VerifySSA(sample()); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func([]SSABlock){
		"arity":         func(b []SSABlock) { b[2].Jump.Args = nil },
		"type":          func(b []SSABlock) { b[2].Jump.Args[0] = 3 },
		"origin":        func(b []SSABlock) { b[2].Jump.Origin = Span{} },
		"parameterless": func(b []SSABlock) { b[0].Jump.Args = nil; b[1].Parameters = nil; b[2].Jump.Args = nil },
		"bypass header": func(b []SSABlock) {
			b[0].Branch = &SSABranch{Condition: 3, True: *b[0].Jump, False: b[1].Branch.True, Origin: b[0].Origin}
			b[0].Jump = nil
		},
		"unreachable cycle": func(b []SSABlock) { *b[0].Jump = b[1].Branch.False },
		"backward branch": func(b []SSABlock) {
			b[2].Branch = &SSABranch{Condition: 3, True: *b[2].Jump, False: b[1].Branch.False, Origin: b[2].Origin}
			b[2].Jump = nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := sample()
			edit(p.Functions[0].Blocks)
			if VerifySSA(p) == nil {
				t.Fatal("accepted invalid loop")
			}
		})
	}
}

func TestSSARejectBackedgeToFunctionEntry(t *testing.T) {
	p := predicateSSA()
	helper := &p.Functions[1]
	at := helper.Origin
	helper.Blocks[0].Return = SSAReturn{}
	helper.Blocks[0].Jump = &SSAEdge{2, nil, at}
	helper.Blocks = append(helper.Blocks, SSABlock{ID: 2, Origin: at, Jump: &SSAEdge{1, []SSAValueID{1}, at}})
	if VerifySSA(p) == nil {
		t.Fatal("accepted jump to parameterized function entry")
	}
}
