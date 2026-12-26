package ir

import (
	"slices"
	"testing"
)

func TestApplyInferredErrorTypes(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "", `Word = type(internal.I64)
Problem = error(code: Word)
Chain = error(next: Chain)
read = fn(x: Word) !Word { read(x) }
maybe[t] = fn(x: t) ?t { x }
pair = fn(x: (Word, Word)) Word { x.0 }`)
	d = expectResultCycle(t, d, "read")
	if !p.Valid() || len(d.Diagnostics) != 0 {
		t.Fatal(d.Formatted)
	}
	read, _ := functionByName(p, "read")
	maybe, _ := functionByName(p, "maybe")
	pair, _ := functionByName(p, "pair")
	u, _ := p.Types.Find(read.Result)
	word, open := u.Elements[0], u.Elements[1]
	var problem, chain TypeID
	for _, typ := range p.Types {
		if typ.IsError {
			if typ.Elements[0] == typ.ID {
				chain = typ.ID
			} else {
				problem = typ.ID
			}
		}
	}
	if !problem.Valid() || !chain.Valid() || !p.Types.HasOpenError(u) {
		t.Fatal("missing parsed error types")
	}
	t.Run("deduplicate and preserve nominal recursion", func(t *testing.T) {
		q := p
		q.Types = slices.Clone(p.Types)
		if !q.ApplyInferredErrorTypes(u.ID, []TypeID{problem, problem, chain}) || !q.Valid() {
			t.Fatal("rejected declared errors")
		}
		after, _ := q.Types.Find(u.ID)
		if !slices.Equal(after.Elements, []TypeID{word, open, problem, chain}) {
			t.Fatal(after.Elements)
		}
	})
	for _, tc := range []struct {
		name      string
		candidate TypeID
		corrupt   TypeID
		field     TypeID
	}{
		{"unknown", ^TypeID(0), 0, 0},
		{"direct generic", maybe.Parameters[0].Type, 0, 0},
		{"nested generic", problem, problem, maybe.Result},
		{"undeclared error", pair.Parameters[0].Type, pair.Parameters[0].Type, 0},
		{"missing success origin", problem, word, 0},
		{"missing open origin", problem, open, 0},
		{"open field", problem, problem, open},
		{"destination field", problem, problem, u.ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := p
			q.Types = slices.Clone(p.Types)
			for i := range q.Types {
				typ := &q.Types[i]
				if typ.ID != tc.corrupt {
					continue
				}
				switch typ.ID {
				case problem:
					typ.Elements = []TypeID{tc.field}
				case word, open:
					typ.Origin = Origin{}
				default:
					typ.IsError, typ.Truth = true, TruthFalse
				}
			}
			if tc.field == u.ID {
				// Keep the constructor consistent so only inference creates a cycle.
				q.Functions = slices.Clone(p.Functions)
				for i := range q.Functions {
					f := &q.Functions[i]
					if f.GeneratedConstructor && f.Result == problem {
						f.Parameters = slices.Clone(f.Parameters)
						f.Parameters[0].Type = u.ID
						f.OverloadSelectors = []TypeID{problem, u.ID}
					}
				}
				if !q.Valid() {
					t.Fatal("invalid pre-inference program")
				}
			} else if tc.corrupt.Valid() && q.Valid() {
				t.Error("accepted malformed program")
			}
			if q.ApplyInferredErrorTypes(u.ID, []TypeID{chain, tc.candidate}) {
				t.Error("accepted invalid inference")
			}
			after, _ := q.Types.Find(u.ID)
			if !slices.Equal(after.Elements, []TypeID{word, open}) {
				t.Fatal("published partial inference", after.Elements)
			}
		})
	}
}
