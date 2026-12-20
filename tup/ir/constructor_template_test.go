package ir

import "testing"

func TestConstructorTemplateEvidence(t *testing.T) {
	for _, kind := range []string{"I8", "I64"} {
		for _, head := range []string{"Small", "Small.new"} {
			for _, init := range []string{"m = 40", "m = -40", "m = - 40", "n = 40; m = n", "m = 39 + 1"} {
				src := "Small = type(internal." + kind + ")\nproduce = fn() Small { " + init + "; " + head + "(m) }"
				p := buildParsedSignatureTestProgram(t, src)
				if !p.Valid() || len(p.Calls) != 1 || len(p.Calls[0].LocalTemplates) != 1 {
					t.Fatal(src, p.Dump())
				}
				c := &p.Calls[0]
				links := c.LocalTemplates
				c.LocalTemplates = nil
				if p.Valid() {
					t.Error("missing link accepted:", src)
				}
				c.LocalTemplates = links
				c.LocalTemplates[0].Name = "z"
				if p.Valid() {
					t.Error("forged name accepted:", src)
				}
				c.LocalTemplates[0].Name = "m"
				span := &c.Arguments[0].IntegerLiteral.Origin.Primary
				original := *span
				span.Start--
				span.End--
				if p.Valid() {
					t.Error("shifted token accepted:", src)
				}
				*span = original
				if !p.Valid() {
					t.Fatal("restored link invalid:", src)
				}
			}
		}
	}
}
