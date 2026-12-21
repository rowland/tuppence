package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestArrayForward(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "", appendTypes+`shl[a]: fn(xs: []a, x: a) []a { internal.append(xs, x) }
push = fn(xs: []Byte, item: Byte) []Byte { shl(xs, item) }
relay = fn(ys: []Byte, b: Byte) []Byte { return ys.push(b) }
direct: fn(ys: []Byte, b: Byte) []Byte { ys.shl(b) }
cycle = fn(ys: []Byte, b: Byte) []Byte { cycle(ys, b) }
`)
	if !p.Valid() || len(report.Diagnostics) != 0 {
		t.Fatal(report.Formatted, p.Dump())
	}
	for name, want := range map[string]string{"push": "shl", "relay": "push", "direct": "shl", "cycle": "cycle"} {
		fn, _ := functionByName(p, name)
		provider, _ := functionByName(p, want)
		got, ok := p.ArrayForward(fn.ID)
		if !ok || got != provider.ID {
			t.Errorf("%s: got %d,%t want %d; %+v", name, got, ok, provider.ID, fn.ArrayReturn)
		}
	}
}

const arrayForwardPrelude = appendTypes + `put = fn(xs: []Byte, x: Byte) []Byte { xs }
alt = fn(xs: []Byte, x: Byte) []Byte { xs }
`

func TestArrayForwardRejectedPrefix(t *testing.T) {
	for _, expr := range []string{"xs << x", "shl(xs,x)", "xs.shl(x)"} {
		src := appendTypes + arrayShl + "push = fn(xs: []Byte, x: Byte) []Byte { z = absent\n" + expr + " }"
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		fn, found := functionByName(p, "push")
		// Independent terminal reads survive for diagnostics, not execution.
		if !found || !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_UNDEFINED_IDENTIFIER" || fn.ArrayReturn == nil || len(p.Calls) != 1 {
			t.Fatal(expr, d.Formatted)
		}
		if _, ok := p.ArrayForward(fn.ID); ok {
			t.Fatal("forwarded rejected body", expr)
		}
	}
}

func TestArrayForwardRequiresWholeBody(t *testing.T) {
	for _, body := range []string{
		"push = fn(xs: []Byte, x: Byte) []Byte { unused = x\n put(xs, x) }",
		"push = fn(xs: []Byte, x: Byte) []Byte { put(xs, x)\n put(xs, x) }",
		"push = fn(xs: []Byte, x: Byte) []Byte { put(put(xs, x), x) }",
		"push = fn(xs: []Byte, x: Byte, y: Byte) []Byte { put(xs, y) }",
		"push = fn(x: Byte, xs: []Byte) []Byte { put(xs, x) }",
		"push = fx(xs: []Byte, x: Byte) []Byte { put(xs, x) }",
		"push = fn(xs: []Byte, x: Byte) []Byte { unused = x\n put(xs, x: x) }",
	} {
		t.Run(body, func(t *testing.T) {
			p, d := buildSelectiveFunctions(t, "lib", "", arrayForwardPrelude+body+"\n")
			fn, found := functionByName(p, "push")
			if !found || len(d.Diagnostics) != 0 || fn.ArrayReturn == nil {
				t.Fatal(d.Formatted, p.Dump())
			}
			if got, ok := p.ArrayForward(fn.ID); ok || got != 0 {
				t.Fatal(got)
			}
		})
	}
}

const arrayForwardText = arrayForwardPrelude + `push = fn(xs: []Byte, x: Byte) []Byte { put(xs, x) }`

func TestArrayForwardShiftEvidence(t *testing.T) {
	for _, body := range []string{"xs << x", "shl(xs,x)", "xs.shl(x)"} {
		for _, change := range []string{"erase", "syntax", "slot"} {
			src := appendTypes + arrayShl + "push = fn(xs: []Byte, x: Byte) []Byte { " + body + " }"
			p, d := buildSelectiveFunctions(t, "lib", "", src)
			fn, _ := functionByName(p, "push")
			if _, ok := p.ArrayForward(fn.ID); !ok || !p.Valid() || len(p.Calls) != 1 || p.Calls[0].arrayShift == nil {
				t.Fatal(body, d.Formatted)
			}
			c := &p.Calls[0]
			switch change {
			case "erase":
				c.arrayShift = nil
			case "syntax":
				c.arrayShift.written = !c.arrayShift.written
			case "slot":
				c.arrayShift.Slot = 0
			}
			_, ok := p.ArrayForward(fn.ID)
			if ok || p.Valid() {
				t.Errorf("%s %s: forward=%t valid=%t", body, change, ok, p.Valid())
			}
		}
	}
}

func TestArrayForwardCrossReplay(t *testing.T) {
	for _, pair := range [][2]string{
		{"put(xs, x)", "put( xs,x)"}, {"xs << (x)", "(xs) << x"}, {"xs.put( x)", "xs.put(x )"},
		{"put(xs, x: x)", "put(xs, 1: x)"}, {"xs.put(x: x)", "xs.put(1: x)"},
		{"put(x: x, xs: xs)", "put(1: x, 0:  xs)"},
	} {
		build := func(expr string) IndexedProgram {
			p, d := buildSelectiveFunctions(t, "lib", "", arrayShl+strings.Replace(arrayForwardText, "put(xs, x)", expr, 1))
			fn, _ := functionByName(p, "push")
			if _, ok := p.ArrayForward(fn.ID); !ok || !p.Valid() || len(p.Calls) != 1 {
				t.Fatal(expr, d.Formatted)
			}
			return p
		}
		p, q := build(pair[0]), build(pair[1])
		fn, _ := functionByName(p, "push")
		p.Calls[0] = q.Calls[0]
		if _, ok := p.ArrayForward(fn.ID); ok || p.Valid() {
			t.Errorf("accepted replay %v", pair)
		}
	}
}

func TestArrayForwardLabelEvidence(t *testing.T) {
	const src = appendTypes + `put[a] = fn(xs: []a, x: a) []a { xs }
put = fn(xs: []Byte, y: Byte) []Byte { xs }
send = fn(out: []Byte, item: Byte) []Byte { put(x: item, xs: out) }
`
	p, d := buildRelaySource(t, src, "")
	if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Functions) != 3 || len(p.Calls) != 1 {
		t.Fatal(d.Formatted)
	}
	f := p.Functions[2]
	if got, ok := p.ArrayForward(f.ID); !ok || got != p.Functions[0].ID {
		t.Fatal("lost label during overload selection", got, ok)
	}
	if f.ArrayReturn.operands != [2]string{"item", "out"} || p.Calls[0].arrayShift.Slot != 0 {
		t.Fatal("lost written order")
	}
	// Refresh the call and its return summary with an equivalent ordinal.
	// Only the parsed owner still knows the label was written as xs.
	zero := 0
	p.Calls[0].Arguments[1].Name, p.Calls[0].Arguments[1].Ordinal = "", &zero
	f.ArrayReturn.labels = relayLabels(p.Calls[0].Arguments)
	if got, ok := p.ArrayForwardAt(f.ID, f.Result); ok || got != 0 || p.Valid() {
		t.Fatal("accepted rewritten label", got, ok, p.Valid())
	}
	stale, _ := buildRelaySource(t, src, "put(y: item, xs: out)")
	if _, ok := stale.ArrayForward(f.ID); ok {
		t.Fatal("accepted stale label token")
	}
}

func TestArrayForwardDuplicateDeclaration(t *testing.T) {
	for _, name := range []string{"push", "put"} {
		for _, conflict := range []bool{false, true} {
			p, d := buildSelectiveFunctions(t, "lib", "", arrayForwardText)
			owner, _ := functionByName(p, "push")
			fn, _ := functionByName(p, name)
			decl, found := p.Declarations.Find(fn.Declaration)
			if _, ok := p.ArrayForward(owner.ID); !ok || !found || !p.Valid() {
				t.Fatal(d.Formatted)
			}
			if conflict {
				decl.Name = "forged"
			}
			p.Declarations = append(p.Declarations, decl)
			if id, ok := p.ArrayForward(owner.ID); ok || id != 0 || p.Valid() {
				t.Errorf("%s conflict=%t: provider=%d ok=%t valid=%t", name, conflict, id, ok, p.Valid())
			}
		}
	}
}

func TestArrayForwardOwnerSwap(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "", arrayForwardText)
	fn, _ := functionByName(p, "push")
	if _, ok := p.ArrayForward(fn.ID); !ok || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	a, b := &p.Functions[1], &p.Functions[2]
	a.Declaration, b.Declaration = b.Declaration, a.Declaration
	if _, ok := p.ArrayForward(fn.ID); ok || p.Valid() {
		t.Fatalf("swapped declaration: forward=%t valid=%t", ok, p.Valid())
	}
}

func TestArrayForwardRetarget(t *testing.T) {
	for _, change := range []string{"head", "formal", "call", "argument", "provider effect", "extra call", "replayed call", "receiver", "owner declaration", "duplicate owner", "duplicate provider", "provider origin"} {
		t.Run(change, func(t *testing.T) {
			p, d := buildSelectiveFunctions(t, "lib", "", arrayForwardText)
			fn, _ := functionByName(p, "push")
			if _, ok := p.ArrayForward(fn.ID); !ok || len(p.Calls) != 1 {
				t.Fatal(d.Formatted, p.Dump())
			}
			call := &p.Calls[0]
			switch change {
			case "duplicate owner":
				p.Functions = append(p.Functions, fn)
			case "duplicate provider":
				p.Functions = append(p.Functions, p.Functions[0])
			case "owner declaration":
				p.Functions[2].Declaration = p.Functions[1].Declaration
			case "provider origin":
				p.Functions[0].Origin = p.Functions[1].Origin
			case "head":
				call.Name, fn.ArrayReturn.name = "alt", "alt"
			case "formal":
				fn.Parameters[1].Name = "y"
			case "call":
				call.ID++
				fn.ArrayReturn.Call = call.ID
			case "argument":
				call.Arguments[1].FromCall = call.ID
			case "provider effect":
				p.Functions[0].Effect = Effectful
			case "extra call":
				extra := *call
				extra.ID++
				p.Calls = append(p.Calls, extra)
			case "replayed call":
				p.Calls = append(p.Calls, *call)
			case "receiver":
				call.Receiver, fn.ArrayReturn.receiver = "xs", "xs"
				call.receiverSpan = call.Origin.Primary
				call.receiverSpan.End = call.receiverSpan.Start + 2
				call.receiverToken = &receiverToken{name: "xs", span: call.receiverSpan}
			}
			if got, ok := p.ArrayForward(fn.ID); ok || got != 0 {
				t.Fatal("accepted", got)
			}
		})
	}
}

func TestArrayForwardReplay(t *testing.T) {
	for _, text := range []string{"put(xs, x)", "put(ys, x)", "put(xs, y)", "alt(xs, x)"} {
		src := source.NewSource([]byte(arrayForwardText), "main.tup")
		m, err := parse.Module(src, ast.NewModule("main"))
		if err != nil {
			t.Fatal(err)
		}
		copy(src.Contents[strings.LastIndex(arrayForwardText, "put("):], text)
		p, d, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{}, map[ModuleID]*ast.Module{1: m}, map[FileID]*source.Source{1: src})
		fn, _ := functionByName(p, "push")
		if len(invalid) != 0 || len(d.Diagnostics) != 0 || fn.ArrayReturn == nil {
			t.Fatal(d.Formatted, p.Dump())
		}
		if _, ok := p.ArrayForward(fn.ID); ok != (text == "put(xs, x)") {
			t.Errorf("%s: %v", text, ok)
		}
	}
}
