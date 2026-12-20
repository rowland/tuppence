package ir

import "testing"

func TestSSAPackBytes(t *testing.T) {
	p := localArrayProgram()
	f := &p.Functions[1]
	b := &f.Blocks[0]
	f.Result = p.Bytes
	b.Return.Value = 5
	pack := SSAInstruction{Op: SSAPackBytes, Args: []SSAValueID{4}, Result: SSAValue{ID: 5, Type: p.Bytes, Origin: b.Origin}, Origin: b.Origin}
	b.Instructions = append(b.Instructions, pack)
	if err := VerifySSA(p); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*SSAInstruction){
		"missing":    func(i *SSAInstruction) { i.Args = nil },
		"extra":      func(i *SSAInstruction) { i.Args = []SSAValueID{3, 4} },
		"scalar":     func(i *SSAInstruction) { i.Args = []SSAValueID{1} },
		"self":       func(i *SSAInstruction) { i.Args = []SSAValueID{5} },
		"unknown":    func(i *SSAInstruction) { i.Args = []SSAValueID{99} },
		"literal":    func(i *SSAInstruction) { i.Bytes = []byte{} },
		"payload":    func(i *SSAInstruction) { i.Payload = b.Parameters[1] },
		"callee":     func(i *SSAInstruction) { i.Callee = 2 },
		"integer":    func(i *SSAInstruction) { i.Integer = 1 },
		"raw result": func(i *SSAInstruction) { i.Result.Type = p.ByteArray },
	} {
		bad := pack
		mutate(&bad)
		b.Instructions[2] = bad
		f.Result, b.Return.Value = 0, 0
		if VerifySSA(p) == nil {
			t.Errorf("accepted %s", name)
		}
	}
	b.Instructions[2] = pack
	p.Bytes = 0
	b.Instructions[2].Result = SSAValue{}
	if VerifySSA(p) == nil {
		t.Fatal("accepted missing Bytes")
	}
}
