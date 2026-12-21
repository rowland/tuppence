package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

const genericRelay = `push[a] = fn(xs: []a, item: a) []a { shl(xs, item) }
`

func TestGenericArrayForwardRanking(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "", appendTypes+genericRelay+arrayShl+`shl: fn(xs: []Byte, item: Byte) []Byte { xs }
other = fn(xs: []Other) []Other { xs }
`)
	if len(d.Diagnostics) != 0 || len(p.Functions) != 4 || len(p.Calls) != 0 {
		t.Fatal(d.Formatted, p.Dump())
	}
	relay, generic, concrete, other := p.Functions[0], p.Functions[1], p.Functions[2], p.Functions[3]
	for input, want := range map[TypeID]FunctionID{concrete.Result: concrete.ID, other.Result: generic.ID, relay.Result: 0, concrete.Parameters[1].Type: 0, 0: 0} {
		if got, ok := p.ArrayForwardAt(relay.ID, input); got != want || ok != (want != 0) {
			t.Errorf("input %d got %d,%t want %d", input, got, ok, want)
		}
	}
	if len(p.Calls) != 0 || !p.Valid() {
		t.Fatal("specialization changed snapshot")
	}
}

func TestGenericArrayForwardDefinitionSite(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", `push[a]: fn(xs: []a, x: a) []a { return xs.put(x) }
put[a] = fn(xs: []a, x: a) []a { xs }
`, appendTypes+`(push) = import("lib")
put = fn(xs: []Byte, x: Byte) []Byte { xs }
`)
	if len(d.Diagnostics) != 0 || len(p.Functions) != 3 {
		t.Fatal(d.Formatted)
	}
	if got, ok := p.ArrayForwardAt(p.Functions[0].ID, p.Functions[2].Result); !ok || got != p.Functions[1].ID {
		t.Fatalf("wrong definition scope: %d %t", got, ok)
	}
}

const genericPutRelay = arrayForwardPrelude + `push[a] = fn(xs: []a, x: a) []a { put(xs, x) }`

func TestGenericArrayForwardLabels(t *testing.T) {
	for _, body := range []string{
		"store(out, item)", "store(xs: out, x: item)", "store(x: item, xs: out)",
		"store(1: item, 0: out)", "store(x: item, 0: out)", "store(out, x: item)",
		"out.store(x: item)", "out.store(1: item)",
	} {
		t.Run(body, func(t *testing.T) {
			p, d := buildSelectiveFunctions(t, "lib", `send[a]: fn(out: []a, item: a) []a { `+body+` }
store[a] = fn(xs: []a, x: a) []a { xs }
`, appendTypes+`(send) = import("lib")
store = fn(xs: []Byte, x: Byte) []Byte { xs }
`)
			if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Functions) != 3 || len(p.Calls) != 0 {
				t.Fatal(d.Formatted, p.Valid(), len(p.Calls))
			}
			if got, ok := p.ArrayForwardAt(p.Functions[0].ID, p.Functions[2].Result); !ok || got != p.Functions[1].ID {
				t.Fatal("wrong definition-site provider", got, ok)
			}
		})
	}
}

func TestGenericArrayForwardLabelEvidence(t *testing.T) {
	// Only the generic overload has the written label. Dropping labels during
	// specialization would incorrectly prefer the concrete overload.
	const src = appendTypes + `put[a] = fn(xs: []a, x: a) []a { xs }
put = fn(xs: []Byte, y: Byte) []Byte { xs }
send[a] = fn(out: []a, item: a) []a { put(x: item, xs: out) }
`
	p, d := buildRelaySource(t, src, "")
	if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Functions) != 3 {
		t.Fatal(d.Formatted)
	}
	f := p.Functions[2]
	input := p.Functions[1].Result
	if got, ok := p.ArrayForwardAt(f.ID, input); !ok || got != p.Functions[0].ID {
		t.Fatal("lost label", got, ok)
	}
	if f.arrayRelay.shift.leftName != "item" || f.arrayRelay.shift.Parameter != "out" || !strings.Contains(p.Dump(), "labels=[x xs]") {
		t.Fatal("lost source order or labels")
	}
	other, d := buildRelaySource(t, strings.Replace(src, "put(x: item", "put(y: item", 1), "")
	if len(d.Diagnostics) != 0 || other.Functions[2].arrayRelay == nil {
		t.Fatal(d.Formatted)
	}
	p.Functions[2].arrayRelay = other.Functions[2].arrayRelay
	if got, ok := p.ArrayForwardAt(f.ID, input); ok || got != 0 || p.Valid() {
		t.Fatal("accepted equal-span label transplant")
	}
	stale, _ := buildRelaySource(t, src, "put(y: item, xs: out)")
	if stale.Functions[2].arrayRelay != nil {
		t.Fatal("accepted stale label token")
	}
}

func TestGenericArrayForwardConcreteLabels(t *testing.T) {
	const provider = "shl = fn(xs: []Byte, x: Byte) []Byte { xs }\n"
	for _, body := range []string{"shl(x: item, x: xs)", "shl(1: item, 1: xs)", "shl(x: item, xs: xs)"} {
		src := appendTypes + provider + strings.Replace(genericRelay, "shl(xs, item)", body, 1)
		p, d := buildRelaySource(t, src, "")
		if !p.Valid() || len(p.Calls) != 0 || len(p.Functions) != 2 {
			t.Fatal(body, d.Formatted)
		}
		fn := p.Functions[1]
		if body == "shl(x: item, xs: xs)" {
			if id, ok := p.ArrayForwardAt(fn.ID, p.Functions[0].Result); !ok || id != p.Functions[0].ID || len(d.Diagnostics) != 0 {
				t.Error(body, id, d.Formatted)
			}
			continue
		}
		if fn.arrayRelay != nil || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "PARSED_CALL_ARGS_UNSUPPORTED" {
			t.Error(body, d.Formatted)
			continue
		}
		at := d.Diagnostics[0].Origin.Primary
		if src[at.Start:at.End] != body {
			t.Error(body, at)
		}
	}
}

func TestGenericArrayForwardInvalidLabels(t *testing.T) {
	for _, body := range []string{
		"shl(x: item, x: xs)", "shl(1: item, 1: xs)", "shl(xs, 0: item)", "shl(x: item, 1: xs)",
		"shl(2: item, 0: xs)", "shl(y: item, xs: xs)", "shl(x: xs, xs: item)", "xs.shl(0: item)",
	} {
		t.Run(body, func(t *testing.T) {
			p, d := buildRelaySource(t, appendTypes+arrayShl+strings.Replace(genericRelay, "shl(xs, item)", body, 1), "")
			want := "GENERIC_ARRAY_MISMATCH"
			if strings.HasPrefix(body, "xs.") {
				want = "PARSED_CALL_ARGS_UNSUPPORTED"
			}
			if !p.Valid() || len(p.Calls) != 0 || p.Functions[1].arrayRelay != nil || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != want {
				t.Fatal(d.Formatted, p.Valid(), len(p.Calls))
			}
		})
	}
}

func TestGenericArrayForwardMutation(t *testing.T) {
	for label, mutate := range map[string]func(*Function){
		"formal":   func(f *Function) { f.Parameters[0].Name = "ys" },
		"binder":   func(f *Function) { f.GenericParameters[0] = "b" },
		"result":   func(f *Function) { f.Result = f.Parameters[0].Type },
		"operator": func(f *Function) { f.arrayRelay.shift.Operator = "alt" },
		"site":     func(f *Function) { f.arrayRelay.site.End-- },
		"origin":   func(f *Function) { f.Origin.Primary.Start++ },
		"owner":    func(f *Function) { f.arrayRelay.shift.Owner++ },
		"receiver": func(f *Function) { f.arrayRelay.shift.receiver = true },
	} {
		t.Run(label, func(t *testing.T) {
			p, d := buildSelectiveFunctions(t, "lib", "", genericPutRelay)
			fn := &p.Functions[2]
			input := p.Functions[0].Result
			if _, ok := p.ArrayForwardAt(fn.ID, input); !ok || len(d.Diagnostics) != 0 {
				t.Fatal(d.Formatted)
			}
			mutate(fn)
			if got, ok := p.ArrayForwardAt(fn.ID, input); got != 0 || ok || p.Valid() {
				t.Errorf("accepted mutation %d %t valid=%t", got, ok, p.Valid())
			}
		})
	}
}

func buildRelaySource(t *testing.T, text, change string) (IndexedProgram, DiagnosticReport) {
	src := source.NewSource([]byte(text), "main.tup")
	m, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	if change != "" {
		copy(src.Contents[strings.LastIndex(text, "put("):], change)
	}
	p, d, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{}, map[ModuleID]*ast.Module{1: m}, map[FileID]*source.Source{1: src})
	if len(invalid) != 0 {
		t.Fatal(invalid)
	}
	return p, d
}

func TestGenericArrayForwardOwnerEvidence(t *testing.T) {
	build := func(t *testing.T, body string) IndexedProgram {
		p, d := buildRelaySource(t, strings.Replace(genericPutRelay, "put(xs, x)", body, 1)+"\n"+arrayShl, "")
		if !p.Valid() || len(d.Diagnostics) != 0 {
			t.Fatal(d.Formatted)
		}
		return p
	}
	const original = "put(xs,  x)"
	for _, change := range []string{"identity", "deleted", "operator", "left span", "right span", "left name", "right name", "intrinsic", "call"} {
		t.Run(change, func(t *testing.T) {
			p := build(t, original)
			f := &p.Functions[2]
			input := p.Functions[0].Result
			if id, ok := p.ArrayForwardAt(f.ID, input); !ok || id != p.Functions[0].ID {
				t.Fatal("missing relay")
			}
			r := f.arrayRelay
			switch change {
			case "identity":
				p = build(t, "xs         ")
				f = &p.Functions[2]
				if f.arrayRelay != nil || f.Origin.Primary != r.definition {
					t.Fatal("expected same-span identity")
				}
				f.arrayRelay = r
			case "deleted":
				f.arrayRelay = nil
			case "operator":
				r.shift = build(t, "alt(xs,  x)").Functions[2].arrayRelay.shift
			case "left span":
				r.shift = build(t, "put( xs, x)").Functions[2].arrayRelay.shift
			case "right span":
				r.shift = build(t, "put(xs, x )").Functions[2].arrayRelay.shift
			case "left name":
				f.Parameters[0].Name, r.shift.leftName = "ys", "ys"
			case "right name":
				f.Parameters[1].Name, r.shift.Parameter, r.shift.parameter = "y", "y", "y"
			case "intrinsic":
				p.Intrinsics[0].Owner, p.Intrinsics[0].Origin.Primary = f.ID, r.site
			case "call":
				p.Calls = append(p.Calls, CallExpr{ID: 100, Name: "put", Scope: r.shift.Scope, Origin: Origin{Primary: r.site}, Arguments: []CallArgument{{Type: input}, {Type: p.Functions[0].Parameters[1].Type}}})
			}
			if p.Valid() {
				t.Error("accepted stale snapshot")
			}
			if id, ok := p.ArrayForwardAt(f.ID, input); ok || id != 0 {
				t.Errorf("stale edge %d", id)
			}
		})
	}
}

func TestGenericArrayForwardTypeIdentity(t *testing.T) {
	for _, change := range []string{"input", "element", "formal", "binder", "result", "provider binder", "invalid binder"} {
		t.Run(change, func(t *testing.T) {
			p, d := buildRelaySource(t, appendTypes+arrayShl+genericRelay+`wrapper = fn(xs: []Byte, x: Byte) []Byte { push(xs, x) }`, "")
			provider, relay, wrapper := p.Functions[0], p.Functions[1], p.Functions[2]
			input := wrapper.Result
			if id, ok := p.ArrayForwardAt(relay.ID, input); !ok || id != provider.ID || !p.Valid() {
				t.Fatal(d.Formatted)
			}
			if id, ok := p.ArrayForwardAt(wrapper.ID, input); !ok || id != relay.ID {
				t.Fatal("missing concrete edge")
			}
			id := relay.Parameters[1].Type
			switch change {
			case "input":
				id = input
			case "element":
				id = wrapper.Parameters[1].Type
			case "formal":
				id = relay.Parameters[0].Type
			case "result":
				id = relay.Result
			case "provider binder":
				id = provider.Parameters[1].Type
			}
			for i, typ := range p.Types {
				if typ.ID == id {
					if change == "invalid binder" {
						p.Types[i].Element = input
					} else {
						p.Types = append(p.Types, typ)
					}
					break
				}
			}
			if got, ok := p.ArrayForwardAt(relay.ID, input); ok || got != 0 {
				t.Errorf("accepted invalid type %d: edge %d", id, got)
			}
			// The concrete edge ends at the relay, not its downstream provider.
			want := FunctionID(0)
			if change == "provider binder" {
				want = relay.ID
			}
			if got, ok := p.ArrayForwardAt(wrapper.ID, input); got != want || ok != want.Valid() {
				t.Errorf("concrete edge %d,%t want %d", got, ok, want)
			}
		})
	}
}

func TestGenericArrayForwardReplay(t *testing.T) {
	for _, change := range []string{"put(xs, x)", "alt(xs, x)", "put(ys, x)"} {
		p, d := buildRelaySource(t, genericPutRelay, change)
		if len(p.Functions) != 3 || (change == "put(xs, x)") != (len(d.Diagnostics) == 0) {
			t.Fatal(d.Formatted)
		}
		if _, ok := p.ArrayForwardAt(p.Functions[2].ID, p.Functions[0].Result); ok != (change == "put(xs, x)") {
			t.Error(change, ok)
		}
	}
}

func TestGenericArrayForwardRejected(t *testing.T) {
	for _, body := range []string{"xs", "missing(xs, x)", "put(x, xs)", "put(xs, xs)", "y = mut x\n put(xs, y)", "x(xs, x)"} {
		p, _ := buildRelaySource(t, arrayForwardPrelude+"push[a] = fn(xs: []a, x: a) []a { "+body+" }\n", "")
		fn, found := functionByName(p, "push")
		if got, ok := p.ArrayForwardAt(fn.ID, p.Functions[0].Result); !found || fn.arrayRelay != nil || got != 0 || ok {
			t.Error(body)
		}
	}
	p, d := buildRelaySource(t, appendTypes+arrayShl+`bad[a] = fn(xs: []a, x: a) []a { shl(xs, xs) }`, "")
	if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "GENERIC_ARRAY_MISMATCH" || p.Functions[1].arrayRelay != nil {
		t.Fatal(d.Formatted)
	}
}

func TestGenericArrayForward(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "", appendTypes+arrayShl+genericRelay+`relay[b] = fn(out: []b, x: b) []b { out.push(x) }
front[a] = fn(out: []a, b: a) []a { out >> b }
wrapper = fn(xs: []Byte, item: Byte) []Byte { xs.front(item) }
put = fn(out: []Byte, b: Byte) []Byte { shr(out, b) }
mixed[a] = fn(xs: []a, item: a) []a { xs.put(item) }
shr[a]: fn(xs: []a, x: a) []a { internal.prepend(xs, x) }
`)
	if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 2 {
		t.Fatal(d.Formatted, p.Valid(), p.Dump())
	}
	wrapper, _ := functionByName(p, "wrapper")
	front, _ := functionByName(p, "front")
	if got, ok := p.ArrayForward(wrapper.ID); !ok || got != front.ID {
		t.Fatal("concrete to generic", got)
	}

	for name, target := range map[string]string{"push": "shl", "front": "shr", "relay": "push", "mixed": "put"} {
		fn, _ := functionByName(p, name)
		want, _ := functionByName(p, target)
		if got, ok := p.ArrayForwardAt(fn.ID, wrapper.Result); !ok || got != want.ID {
			t.Errorf("%s: got %d,%t want %d", name, got, ok, want.ID)
		}
	}
}
