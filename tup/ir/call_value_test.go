package ir

import (
	"strings"
	"testing"
)

func TestConcreteCallValueWithoutSchedule(t *testing.T) {
	for _, body := range []string{"take(makeword(x))", "a = makeword(x)\n take(a)"} {
		src := `Word = type(internal.U8)
Other = type(internal.U8)
makeword = fx(x: Word) Word { x }
take = fn(x: Other) Other { x }
run = fn(x: Word, args: ...Word) Other {
 ` + body + `
}`
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		f, found := functionByName(p, "run")
		var got []string
		for _, e := range d.Diagnostics {
			s := e.Origin.Primary
			got = append(got, e.Code+":"+src[s.Start:s.End])
		}
		consumer := body[strings.Index(body, "take("):]
		want := "BODY_EFFECT:makeword(x) BODY_CALL_UNRESOLVED:" + consumer
		if !found || !p.Valid() || f.StraightLine != nil || len(p.Calls) != 2 || strings.Join(got, " ") != want {
			t.Errorf("%s: %v", body, got)
		}
	}
}

func TestConcreteCallValue(t *testing.T) {
	checkCallValues(t, "makeword = fn(x: Word) Word { x }")
}

func TestGenericCallValue(t *testing.T) {
	checkCallValues(t, "makeword[a] = fn(x: a) a { x }")
}

func checkCallValues(t *testing.T, declaration string) {
	for _, storage := range []string{"I64", "U8"} {
		for _, want := range []string{"Word", "Other"} {
			for _, form := range []string{"inline", "bound", "alias"} {
				t.Run(storage+"/"+want+"/"+form, func(t *testing.T) {
					body := "take(makeword(x))"
					if form == "bound" {
						body = "a = makeword(x)\n take(a)"
					} else if form == "alias" {
						body = "a = makeword(x)\n b = a\n c = b\n take(c)"
					}
					src := strings.NewReplacer("STORAGE", storage, "TARGET", want, "BODY", body).Replace(`Word = type(internal.STORAGE)
Other = type(internal.STORAGE)
run = fn(x: Word) TARGET {
 BODY
}
take = fn(x: TARGET) TARGET { x }
` + declaration)
					p, d := buildSelectiveFunctions(t, "lib", "", src)
					if !p.Valid() || len(p.Calls) != 2 {
						t.Fatalf("calls=%d diagnostics=%v", len(p.Calls), d.Formatted)
					}
					child, parent := p.Calls[0], p.Calls[1]
					a := parent.Arguments[0]
					producer, _ := functionByName(p, "makeword")
					consumer, _ := functionByName(p, "take")
					if producer.Generic {
						result := p.FindCallCandidatesWithResolution(child)
						if len(result.GenericBindings) != 1 {
							t.Fatal(result.GenericBindings)
						}
						bound := result.GenericBindings[0]
						if bound.Candidate != producer.ID || bound.Deferred || len(bound.TypeArguments) != 1 ||
							bound.TypeArguments[0] != a.Type || producer.Result == a.Type {
							t.Fatalf("substitution %+v for operand %+v", result.GenericBindings, a)
						}
					} else if a.Type != producer.Result {
						t.Fatal("lost concrete result")
					}
					var link ExprID
					if form == "inline" {
						link = child.ID
					}
					if child.Name != "makeword" || parent.Name != "take" || a.Type != child.Arguments[0].Type || !a.Type.Valid() || a.FromCall != link {
						t.Fatalf("operand %+v, want type %d link %d", a, child.Arguments[0].Type, link)
					}
					ids := p.FindCallCandidates(parent)
					if want == "Other" {
						if len(ids) != 0 || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" || d.Diagnostics[0].Origin.Primary != parent.Origin.Primary {
							t.Fatalf("candidates=%v diagnostics=%v", ids, d.Formatted)
						}
					} else if len(ids) != 1 || ids[0] != consumer.ID || len(d.Diagnostics) != 0 {
						t.Fatalf("candidates=%v diagnostics=%v", ids, d.Formatted)
					}
				})
			}
		}
	}
}
