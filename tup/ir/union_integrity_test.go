package ir

import (
	"slices"
	"testing"
)

func TestUnionContractOrder(t *testing.T) {
	const src = `(Thing) = import("lib")
Number = type(internal.I64)
HasID = contract(
 id: Number
)
get[HasID] = fn(v: HasID) !Number { return v.id }`
	for _, prev := range []string{"", "prev: fn(x: Thing) !Thing { x }"} {
		p, d := buildSelectiveFunctions(t, "lib", "Thing: type(internal.I64)\n"+prev, src)
		f, ok := functionByName(p, "get")
		u, _ := p.Types.Find(f.Result)
		if !ok || !p.Valid() || len(d.Diagnostics) != 0 || len(f.FieldRequirements) != 1 || p.FalliblePayload(u) != f.FieldRequirements[0].Result {
			t.Errorf("%s: %v", prev, d.Formatted)
		}
	}
}

func TestFalliblePayloadUnionIdentity(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "", `Word = type(internal.I64)
Other = type(internal.I32)
Choice = Word | Other
named = fn(x: Choice) !Choice { x }
maybe = fn(x: Word) ?Word { x }
read = fn(x: Word) !Word { read(x) }`)
	d = expectResultCycle(t, d, "read")
	if !p.Valid() || len(d.Diagnostics) != 0 {
		t.Fatal(d.Formatted)
	}
	named, _ := functionByName(p, "named")
	maybe, _ := functionByName(p, "maybe")
	read, _ := functionByName(p, "read")
	good, _ := p.Types.Find(named.Result)
	bad, _ := p.Types.Find(read.Result)
	bad.Elements = []TypeID{maybe.Result, bad.Elements[1]}
	for i := range p.Types {
		if p.Types[i].ID == bad.ID {
			p.Types[i] = bad
		}
	}
	if p.Valid() {
		t.Fatal("accepted unflattened anonymous union")
	}
	if p.FalliblePayload(good) != named.Parameters[0].Type || p.FalliblePayload(bad).Valid() {
		t.Error("published payload must preserve named but reject anonymous union")
	}
	var pending, published TypeTable
	for _, typ := range p.Types {
		if typ.ID == maybe.Result || typ.ID == good.ID || typ.ID == bad.ID {
			pending = append(pending, typ)
		} else {
			published = append(published, typ)
		}
	}
	p.Types = published
	if p.falliblePayload(good, pending) != named.Parameters[0].Type || p.falliblePayload(bad, pending).Valid() {
		t.Error("pending payload must preserve named but reject anonymous union")
	}
}

func TestUnionLeafIntegrity(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "", `Word = type(internal.I64)
a = fn(x: Word) !Word {a(x)}
b = fn(x: Word) ?Word {x}
bare = fn(x: Word) error {bare(x)}
Problem = error ()`)
	d = expectResultCycle(t, d, "a")
	d = expectResultCycle(t, d, "bare")
	if !p.Valid() || len(d.Diagnostics) != 0 {
		t.Fatal(d.Formatted)
	}
	a, _ := functionByName(p, "a")
	b, _ := functionByName(p, "b")
	u, _ := p.Types.Find(a.Result)
	v, _ := p.Types.Find(b.Result)
	open, _ := p.Types.Find(u.Elements[1])
	nilLeaf, _ := p.Types.Find(v.Elements[1])
	if open.Kind != TypeOpenError || nilLeaf.Kind != TypeImplicitNil {
		t.Fatal(open, nilLeaf)
	}
	bare, _ := functionByName(p, "bare")
	var problem TypeID
	for _, typ := range p.Types {
		if typ.IsError {
			problem = typ.ID
		}
	}
	if !problem.Valid() {
		t.Fatal("missing error declaration")
	}
	for _, id := range u.Elements {
		q := p
		q.Types = slices.Clone(p.Types)
		for i := range q.Types {
			if q.Types[i].ID == id {
				q.Types[i].Origin = Origin{}
			}
		}
		if q.FalliblePayload(u).Valid() {
			t.Errorf("invalid alternative %d treated as a payload", id)
		}
	}
	for _, id := range []TypeID{u.ID, v.ID, bare.Result, u.Elements[0]} {
		q := p
		q.Types = slices.Clone(p.Types)
		before, _ := q.Types.Find(bare.Result)
		if q.ApplyInferredErrorTypes(bare.Result, []TypeID{problem, id}) {
			t.Errorf("accepted union %d as a concrete error", id)
		}
		after, _ := q.Types.Find(bare.Result)
		if !slices.Equal(before.Elements, after.Elements) {
			t.Error("published partial errors")
		}
	}
	q := p
	q.Types = slices.Clone(p.Types)
	if !q.ApplyInferredErrorTypes(bare.Result, []TypeID{problem}) || !q.Valid() {
		t.Fatal("rejected declared error")
	}
	inferred, _ := q.Types.Find(bare.Result)
	if q.FalliblePayload(inferred).Valid() {
		t.Fatal("inferred error used as success")
	}
	for i := range q.Types {
		if q.Types[i].ID == bare.Result {
			q.Types[i].Elements = []TypeID{open.ID, bare.Result}
		}
	}
	cyclic, _ := q.Types.Find(bare.Result)
	if q.Valid() || q.FalliblePayload(cyclic).Valid() {
		t.Error("self-referential error payload accepted")
	}
	for _, id := range []TypeID{nilLeaf.ID, open.ID} {
		q := p
		q.Types = slices.Clone(p.Types)
		if q.ApplyInferredErrorTypes(u.ID, []TypeID{id}) {
			t.Errorf("inferred synthetic leaf %d", id)
		}
		after, _ := q.Types.Find(u.ID)
		if !slices.Equal(after.Elements, u.Elements) {
			t.Error("modified failed inference")
		}
	}
	for _, duplicate := range []bool{true, false} {
		q := p
		q.Types = slices.Clone(p.Types)
		other := open
		if !duplicate {
			other.ID = 9999
			q.Types = append(q.Types, other)
		}
		bad := u
		bad.Elements = []TypeID{open.ID, other.ID}
		for i, x := range q.Types {
			if x.ID == u.ID {
				q.Types[i] = bad
			}
		}
		if q.Valid() || q.FalliblePayload(bad).Valid() {
			t.Errorf("malformed union %v: valid=%t payload=%d", bad.Elements, q.Valid(), q.FalliblePayload(bad))
		}
	}
}
