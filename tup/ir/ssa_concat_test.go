package ir

import "testing"

func TestSSAConcatBytes(t *testing.T) {
	p := localArrayProgram()
	b := &p.Functions[1].Blocks[0]
	v := func(id SSAValueID) SSAValue { return SSAValue{ID: id, Type: p.Bytes, Origin: b.Origin} }
	b.Parameters = append(b.Parameters, v(5))
	concat := SSAInstruction{Op: SSAConcatBytes, Args: []SSAValueID{5, 5}, Result: v(6), Origin: b.Origin}
	b.Instructions = append(b.Instructions, concat)
	if err := VerifySSA(p); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*SSAInstruction){
		"missing": func(i *SSAInstruction) { i.Args = []SSAValueID{5} },
		"extra":   func(i *SSAInstruction) { i.Args = []SSAValueID{5, 5, 5} },
		"array":   func(i *SSAInstruction) { i.Args = []SSAValueID{4, 5} },
		"scalar":  func(i *SSAInstruction) { i.Args = []SSAValueID{5, 1} },
		"self":    func(i *SSAInstruction) { i.Args = []SSAValueID{6, 5} },
		"unknown": func(i *SSAInstruction) { i.Args = []SSAValueID{5, 99} },
		"literal": func(i *SSAInstruction) { i.Bytes = []byte{} },
		"payload": func(i *SSAInstruction) { i.Payload = v(7) },
		"callee":  func(i *SSAInstruction) { i.Callee = 2 },
		"integer": func(i *SSAInstruction) { i.Integer = 1 },
		"result":  func(i *SSAInstruction) { i.Result.Type = p.ByteArray },
	} {
		bad := concat
		mutate(&bad)
		b.Instructions[2] = bad
		if VerifySSA(p) == nil {
			t.Errorf("accepted %s", name)
		}
	}
	p.Bytes = 0
	b.Parameters = b.Parameters[:2]
	b.Instructions[2] = SSAInstruction{Op: SSAConcatBytes, Args: []SSAValueID{5, 5}, Origin: b.Origin}
	if VerifySSA(p) == nil {
		t.Fatal("accepted missing Bytes")
	}
}
