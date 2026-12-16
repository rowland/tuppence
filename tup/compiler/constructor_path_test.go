package compiler

import (
	"os"
	"testing"
)

func TestConcreteConstructorPath(t *testing.T) {
	for _, name := range []string{"zero", "typed", "literal", "named", "field", "alias", "defaults", "scalar", "only_literal", "unrelated"} {
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile("../ir/testdata/input/success/ctor_path_" + name + ".tup")
			if err != nil {
				t.Fatal(err)
			}
			graph, err := Load(fixture(t, map[string]string{"app.tup": string(src)}))
			if err != nil {
				t.Fatal(err)
			}
			p, d, err := graph.Check()
			if err != nil {
				t.Fatal(err)
			}
			if len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) < 2 {
				t.Fatal(d.Formatted, p.Calls)
			}
			// The paired expressions follow any calls inside the constructors.
			a, b := &p.Calls[len(p.Calls)-2], &p.Calls[len(p.Calls)-1]
			if !a.Shorthand || b.Shorthand || a.Qualifier == "" || a.Qualifier != b.Qualifier || a.Name != "new" || b.Name != "new" {
				t.Fatal(a, b)
			}
			left, right := p.FindCallCandidates(*a), p.FindCallCandidates(*b)
			if len(left) != 1 || len(right) != 1 || left[0] != right[0] {
				t.Fatal(left, right)
			}
			fn, _ := p.Functions.Find(left[0])
			decl, _ := p.Declarations.Find(fn.Declaration)
			if decl.Name != "new" || !decl.OwnerType.Valid() || fn.GeneratedConstructor != (name == "field") || fn.Storage.Valid() != (name == "scalar") {
				t.Fatal(decl, fn)
			}
			a.Shorthand = false
			if ids := p.FindCallCandidates(*a); len(ids) != 1 || ids[0] != left[0] {
				t.Fatal("spelling affected resolution")
			}
			a.Shorthand = true
			a.Name = "empty"
			if p.Valid() {
				t.Fatal("accepted shorthand for another factory")
			}
			a.Name = "new"
			if !p.Valid() {
				t.Fatal("failed to restore constructor")
			}
		})
	}
}
