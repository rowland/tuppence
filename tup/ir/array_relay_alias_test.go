package ir

import (
	"strings"
	"testing"
)

var relayHeads = []string{"push[a] = fn(xs: []a, item: a) []a", "push = fn(xs: []Byte, item: Byte) []Byte"}

func TestArrayRelayAliases(t *testing.T) {
	for _, head := range relayHeads {
		for _, body := range []string{
			"source = xs\n shl(x: item, xs: source)",
			"y = item\n shl(xs, y)",
			"a1 = xs\n b1 = item\n a2 = a1\n b2 = b1\n return a2.shl(1: b2)",
			"ys = xs\n y = item\n ys << y",
		} {
			p, d := buildRelaySource(t, arrayForwardPrelude+arrayShl+head+" { "+body+" }\n", "")
			f, _ := functionByName(p, "push")
			target, _ := functionByName(p, "shl")
			got, ok := p.ArrayForwardAt(f.ID, p.Functions[0].Result)
			if !ok || got != target.ID || len(d.Diagnostics) != 0 || !p.Valid() {
				t.Errorf("%s %s: forward=%d valid=%v diagnostics=%v", head, body, got, p.Valid(), d.Formatted)
			}
		}
	}
}

func TestArrayRelayAliasEvidence(t *testing.T) {
	for _, head := range relayHeads {
		build := func(name string) (IndexedProgram, Function, *ArrayShift) {
			text := arrayForwardPrelude + head + " { " + name + " = xs\n yy = item\n zz = " + name + "\n put(1: yy, 0: zz) }\n"
			p, d := buildRelaySource(t, text, "")
			f := p.Functions[2]
			if id, ok := p.ArrayForwardAt(f.ID, p.Functions[0].Result); !ok || id != p.Functions[0].ID || !p.Valid() || len(d.Diagnostics) != 0 || len(f.ArrayLocals) != 0 || f.StraightLine != nil {
				t.Fatal(head, d.Formatted, p.Valid())
			}
			var s *ArrayShift
			if f.Generic {
				if len(p.Calls) != 0 {
					t.Fatal("open call published")
				}
				s = f.arrayRelay.shift
			} else {
				if id, ok := p.ArrayForward(f.ID); !ok || id != p.Functions[0].ID || len(p.Calls) != 1 {
					t.Fatal("concrete call missing")
				}
				s = p.Calls[0].arrayShift
			}
			a := s.aliases
			if a == nil || len(a.aliases) != 3 || a.aliases[2].rhs.Definition != 1 || a.aliases[2].rhs.Name != name ||
				a.reads[0].Definition != 2 || a.reads[1].Definition != 3 || s.leftName != "yy" || s.Parameter != "zz" ||
				s.Slot != 0 || a.source.labels[0].String() != "1" || a.source.labels[1].String() != "0" {
				t.Fatal("lost immediate read or written order", a)
			}
			return p, f, s
		}
		for _, change := range []string{"skip", "span", "remove", "transplant", "formal", "head", "source"} {
			p, f, s := build("aa")
			switch change {
			case "skip":
				s.aliases.reads[1].Definition = 1
			case "span":
				s.aliases.aliases[0].at.Start++
			case "remove":
				s.aliases = nil
			case "transplant":
				q, g, _ := build("bb")
				if f.Generic {
					p.Functions[2].arrayRelay = g.arrayRelay
				} else {
					p.Calls[0] = q.Calls[0]
					p.Functions[2].ArrayReturn = g.ArrayReturn
				}
			case "formal":
				f.Parameters[0].Name = "tt"
			case "head":
				f.Parameters[0].Name = "put"
			case "source":
				if f.Generic {
					f.relaySource.labels[0] = relayLabel{name: "x"}
					f.arrayRelay.labels = f.relaySource.labels
				} else {
					f.ArrayReturn.forward.provider = p.Functions[1].ID
				}
			}
			if id, ok := p.ArrayForwardAt(f.ID, p.Functions[0].Result); ok || id != 0 || p.Valid() {
				t.Error(head, change, id, p.Valid())
			}
		}
	}
}

func TestArrayRelayAliasRejected(t *testing.T) {
	for _, head := range relayHeads {
		stale, _ := buildRelaySource(t, arrayForwardPrelude+head+" { yy = xs\n put(yy,item) }\n", "put(xs,item)")
		if _, ok := stale.ArrayForwardAt(stale.Functions[2].ID, stale.Functions[0].Result); ok || stale.Functions[2].relayAliases != nil {
			t.Fatal("accepted stale terminal read", head)
		}
		for _, body := range []string{
			"y = mut xs\n put(y,item)", "y = xs\n y = xs\n put(y,item)",
			"put = xs\n put(put,item)", "y = xs\n xs = y\n put(xs,item)",
			"y = xs\n put(xs,item)", "y = put(xs,item)\n put(y,item)",
			"y = xs\n alt(xs,item)\n put(y,item)", "y = xs\n put(y,y)",
		} {
			p, _ := buildRelaySource(t, arrayForwardPrelude+head+" { "+body+" }\n", "")
			f := p.Functions[2]
			if _, ok := p.ArrayForwardAt(f.ID, p.Functions[0].Result); ok || f.relayAliases != nil || !p.Valid() {
				t.Error(head, body, p.Valid())
			}
		}
	}
}

func TestArrayRelayAliasRecovery(t *testing.T) {
	p, d := buildRelaySource(t, arrayForwardPrelude+`send[a] = fn(xs: []a, item: a) []a { ys = xs
 put(ys,item) }
wrong = fn(xs: []Other, item: Other) []Other { y = item
 send(xs,y) }
`, "")
	if !p.Valid() || len(p.Calls) != 0 || p.Functions[3].ArrayReturn != nil || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "ARRAY_TYPE_MISMATCH" {
		t.Error("mismatch", d.Formatted, p.Valid())
	}
	for _, head := range relayHeads {
		for _, bad := range []string{"put(x: item, x: y)", "y.put(0: item)"} {
			text := arrayForwardPrelude + head + " { y = xs\n " + bad + " }\n" + strings.Replace(head, "push", "good", 1) + " { y = xs\n put(y,item) }\n"
			p, d := buildRelaySource(t, text, "")
			_, ok := p.ArrayForwardAt(p.Functions[3].ID, p.Functions[0].Result)
			if !ok || !p.Valid() || p.Functions[2].relayAliases != nil || len(d.Diagnostics) != 1 {
				t.Error(head, bad, d.Formatted, p.Valid())
				continue
			}
			at := d.Diagnostics[0].Origin.Primary
			if text[at.Start:at.End] != bad {
				t.Error(head, bad, d.Formatted)
			}
		}
	}
}
