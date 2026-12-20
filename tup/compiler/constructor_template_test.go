package compiler

import "testing"

func TestConstructorTemplateSource(t *testing.T) {
	for _, head := range []string{"Small", "Small.new"} {
		src := "Small = type(internal.I8)\nproduce = fn() Small { m = 40 + 2; n = m; " + head + "(n) }"
		p, d := checkTemplateSource(t, src)
		if len(d.Diagnostics) != 0 || len(p.Calls) != 1 || len(p.Calls[0].LocalTemplates) != 1 {
			t.Fatal(d.Formatted, p.Calls)
		}
		link := &p.Calls[0].LocalTemplates[0]
		if link.Name != "n" || src[link.Use.Start:link.Use.End] != "n" || src[link.Initializer.Start:link.Initializer.End] != "m" {
			t.Fatalf("wrong source link: %+v", link)
		}
		link.Initializer = link.Use
		if p.Valid() {
			t.Fatal("accepted forged constructor template initializer")
		}
	}
}
