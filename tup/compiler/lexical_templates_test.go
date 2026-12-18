package compiler

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestLexicalTemplates(t *testing.T) {
	const src = `take = fx(a: Int, b: Float, c: String) Nil { nil }
outer = fx() Nil {
    i, f, s = (123, 456.789, "x")
    take(i, f, s) # outer outer outer
    middle = fx() Nil {
        f = 456.789
        take(i, f, s) # outer middle outer
        leaf = fx() Nil {
            s = "x"
            take(i, f, s) # outer middle leaf
            inner = fx() Nil {
                i, f, s = (123, 456.789, "x")
                take(i, f, s) # inner inner inner
            }
            take(i, f, s) # outer middle leaf
        }
        take(i, f, s) # outer middle outer
    }
    sibling = fx() Nil {
        i = 123
        take(i, f, s) # sibling outer outer
    }
    take(i, f, s) # outer outer outer
}`
	p := checkPrologBody(t, src, false)
	calls := primaryCalls(p)
	if len(calls) != strings.Count(src, "take(") {
		t.Fatal(calls)
	}
	seen := map[ir.Span]bool{}
	var mixed, sibling *ir.LocalTemplateUse
	for _, c := range calls {
		at := c.Origin.Primary
		if seen[at] || src[at.Start:at.End] != "take(i, f, s)" {
			t.Fatal(at)
		}
		seen[at] = true
		checkTemplatePlan(t, p, src, c, []string{"Int", "Float", "String"})
		line, _, _ := strings.Cut(src[at.End:], "\n")
		owners := strings.Fields(strings.TrimPrefix(line, " # "))
		if len(owners) != 3 {
			t.Fatal(line)
		}
		for j, u := range c.LocalTemplates {
			fn, _ := p.Functions.Find(u.Owner)
			d, _ := p.Declarations.Find(fn.Declaration)
			if d.Name != owners[j] {
				t.Fatalf("%v: %s owner %s, want %s", at, u.Name, d.Name, owners[j])
			}
			if j == 1 && owners[0] == "sibling" {
				sibling = &c.LocalTemplates[j]
			}
			if j == 1 && owners[2] == "leaf" {
				mixed = &c.LocalTemplates[j]
			}
		}
	}
	if mixed == nil || sibling == nil {
		t.Fatal("missing template uses")
	}
	saved := *mixed
	mixed.Owner = sibling.Owner
	if p.Valid() {
		t.Error("accepted ancestor as owner of middle-local definition")
	}
	*mixed = saved
	// A same-spelled value in an earlier sibling is not an ancestor.
	outer := sibling.Owner
	sibling.Definition, sibling.Initializer, sibling.Owner = mixed.Definition, mixed.Initializer, mixed.Owner
	if p.Valid() {
		t.Error("accepted definition from sibling")
	}
	sibling.Owner = outer
	if p.Valid() {
		t.Error("accepted sibling spans relabeled as outer")
	}
}

const templateShow = `Word = type(internal.I8)
show = fn(n: Word) Word { n }
`

func TestLexicalTemplateModuleRange(t *testing.T) {
	for _, body := range []string{"show(x)", "\nleaf = fn() Word { show(x) }\n0\n"} {
		src := templateShow + "x = 128\nouter = fn() Word { " + body + " }"
		p, d := checkTemplateSource(t, src)
		if len(p.Calls) != 1 || len(p.Calls[0].LocalTemplates) != 0 || len(p.FindCallCandidates(p.Calls[0])) != 0 {
			t.Fatal(src, p.Calls)
		}
		at := p.Calls[0].Origin.Primary
		if src[at.Start:at.End] != "show(x)" || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" || d.Diagnostics[0].Origin.Primary != at {
			t.Error(src, d.Formatted)
		}
	}
}

func TestLexicalTemplateHeadShadow(t *testing.T) {
	for _, tc := range []struct{ name, source string }{
		{"module", "x = 12\nouter = fn(show: Word) Word { show(x) }"},
		{"local", "outer = fn(show: Word) Word {\nx = 12\nshow(x) }"},
		{"nested module", "x = 12\nouter = fn(show: Word) Word {\nleaf = fn() Word { show(x) }\n0\n}"},
		{"nested local", "outer = fn(show: Word) Word {\nx = 12\nleaf = fn() Word { show(x) }\n0\n}"},
		{"deep", "outer = fn(show: Word) Word {\nmid = fn() Word {\nleaf = fn() Word {\nx = 12\nshow(x) }\n0\n}\n0\n}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := templateShow + tc.source
			p, d := checkTemplateSource(t, src)
			if len(p.Calls) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "PARSED_CALL_LOCAL_UNSUPPORTED" {
				t.Fatal(d.Formatted, p.Calls)
			}
			at := d.Diagnostics[0].Origin.Primary
			if at.File != 1 || src[at.Start:at.End] != "show(x)" {
				t.Fatal(at)
			}
		})
	}
}

func TestLexicalTemplateNearerHead(t *testing.T) {
	const pre = templateShow + `x = 12
outer = fn(show: Word) Word {
    mid = fn() Word {
        show = fn(n: Word) Word { n }
        leaf = fn() Word { show(x) }
        0
    }
    0
}`
	p, d := checkTemplateSource(t, pre)
	if len(d.Diagnostics) != 0 || len(p.Calls) != 1 {
		t.Fatal(d.Formatted, p.Calls)
	}
	ids := p.FindCallCandidates(p.Calls[0])
	if len(ids) != 1 {
		t.Fatal(ids)
	}
	fn, _ := p.Functions.Find(ids[0])
	if int(fn.Origin.Primary.Start) != strings.LastIndex(pre, "show =") {
		t.Fatal(fn.Origin)
	}
	// An inapplicable nearer function cannot expose the hidden module peer.
	src := strings.Replace(pre, "        show = fn(n: Word) Word { n }", "        show = fn() Word { 0 }", 1)
	p, d = checkTemplateSource(t, src)
	if len(p.Calls) != 1 || len(p.FindCallCandidates(p.Calls[0])) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" {
		t.Error(d.Formatted, p.Calls)
	}
	p, d = checkTemplateSource(t, templateShow+`outer = fn(show: Word) Word {
    leaf = fn(show: fn(Word) Word) Word { show(12) }
    0
}`)
	if len(d.Diagnostics) != 0 || len(p.Calls) != 1 || p.Calls[0].Indirect == nil || len(p.FindCallCandidates(p.Calls[0])) != 0 {
		t.Fatal(d.Formatted, p.Calls)
	}
}

func TestLexicalTemplateEntryRange(t *testing.T) {
	const src = `Word = type(internal.I8)
show = fn(n: Word) Word { n }
main = fx() Word {
    x = 9223372036854775808
    leaf = fn() Word { show(x) }
    0
}`
	p, d := checkTemplateSource(t, src)
	if len(p.Calls) != 1 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" || d.Diagnostics[0].Origin.Primary != p.Calls[0].Origin.Primary {
		t.Fatal(d.Formatted, p.Calls)
	}
	for _, fn := range p.Functions {
		if b := fn.StraightLine; b != nil && len(b.Operations) != 0 {
			t.Fatal("published partial operations", b)
		}
	}
}

func TestLexicalTemplateParameter(t *testing.T) {
	const src = `Word = type(internal.I8)
show = fn(n: Word) Word { n }
outer = fn() Word {
    x = "wrong"
    middle = fn(x: Word) Word {
        leaf = fn() Word { show(x) }
        show(x)
    }
    0
}`
	p, d := checkTemplateSource(t, src)
	if len(d.Diagnostics) != 0 || len(p.Calls) != 2 {
		t.Fatal(d.Formatted, p.Calls)
	}
	for _, c := range p.Calls {
		word, ok := p.ResolveTypeName(c.Scope, "Word")
		if !ok || len(c.Arguments) != 1 || c.Arguments[0].Type != word || len(c.LocalTemplates) != 0 || len(p.FindCallCandidatesWithResolution(c).Functions) != 1 {
			t.Fatal(c)
		}
	}
}

func TestLexicalTemplateBlockers(t *testing.T) {
	const pre = `Word = type(internal.I8)
show = fn(n: Word) Word { n }
outer = fn() Word {
    x = 42
    middle = fn() Word {
        `
	for _, tc := range []struct{ stmt, code string }{
		{`x = mut 1`, "PARSED_CALL_ARGS_UNSUPPORTED"},
		{`x = (1, 2)`, "PARSED_CALL_ARGS_UNSUPPORTED"},
		{`x = fn() Word { 1 }`, "PARSED_CALL_ARGS_UNSUPPORTED"},
		{`x = "wrong"`, "BODY_CALL_UNRESOLVED"},
		{`show = 1`, "PARSED_CALL_LOCAL_UNSUPPORTED"},
	} {
		t.Run(tc.stmt, func(t *testing.T) {
			src := pre + tc.stmt + `
        leaf = fn() Word { show(x) }
        0
    }
    show(x)
}`
			p, d := checkTemplateSource(t, src)
			if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code || int(d.Diagnostics[0].Origin.Primary.Start) != strings.Index(src, "show(x)") {
				t.Fatal(d.Formatted)
			}
			if len(p.Calls) == 0 || len(p.Calls[0].LocalTemplates) != 1 || p.Calls[0].LocalTemplates[0].Text != "42" || len(p.FindCallCandidatesWithResolution(p.Calls[0]).Functions) != 1 {
				t.Fatal(p.Calls)
			}
			if tc.code == "BODY_CALL_UNRESOLVED" {
				if len(p.Calls) != 2 || p.Calls[1].LocalTemplates[0].Text != `"wrong"` || len(p.FindCallCandidatesWithResolution(p.Calls[1]).Functions) != 0 {
					t.Fatal(p.Calls)
				}
			} else if len(p.Calls) != 1 {
				t.Fatal(p.Calls)
			}
		})
	}
}
