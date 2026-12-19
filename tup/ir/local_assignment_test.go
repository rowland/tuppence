package ir

import (
	"strings"
	"testing"
)

const assignmentTypes = guardSequenceTypes + `arr = fn() []Int { [1,2] }
choose = fn(x: Int) Int {
 `

func TestLocalReassignment(t *testing.T) {
	for _, path := range []struct{ name, before, after string }{
		{"ordinary", "", ""},
		{"partial", "if x < 1 { return 0 }\n ", ""},
		{"guards", "if x < 1 { return 0 }\n ", "if x < 2 { return 1 }\n "},
	} {
		for _, first := range []string{"1", "sub(x,x)", "[1,2]", "arr()"} {
			for _, rhs := range []string{"2", "sub(x,x)", "[3,4]", "arr()", "a"} {
				t.Run(path.name+"/"+first+"/"+rhs, func(t *testing.T) {
					src := assignmentTypes + path.before + "a = " + first + "\n a = " + rhs + "\n " + path.after + "7\n}"
					p, r := buildSelectiveFunctions(t, "lib", "", src)
					f, _ := functionByName(p, "choose")
					code, site := "BODY_DUPLICATE_BINDING", "a"
					start := strings.LastIndex(src, "a = ")
					if first == "[1,2]" || first == "arr()" {
						code, site = "ARRAY_IMMUTABLE", rhs
						start += len("a = ")
					}
					if !p.Valid() || f.Conditional != nil || f.StraightLine != nil && !f.StraightLine.Unsupported.Valid() || len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != code || r.Diagnostics[0].Origin.Primary != (Span{File: 2, Start: uint32(start), End: uint32(start + len(site))}) {
						t.Fatalf("%v", r.Formatted)
					}
					if path.name == "guards" && (first == "sub(x,x)" || first == "arr()") && (rhs == "sub(x,x)" || rhs == "arr()") && (len(p.Calls) != 0 || len(f.ArrayLocals) != 0) {
						t.Fatal("published speculative guard state")
					}
				})
			}
		}
	}
}

func TestGenericLocalReassignment(t *testing.T) {
	for _, first := range []string{"x", "1", "[1,2]", "one()"} {
		for _, mutable := range []bool{false, true} {
			marker := ""
			if mutable {
				marker = "mut "
			}
			src := `Word = type(internal.I64)
one = fn() Word { 1 }
check[t] = fn(x: t) t {
 a = ` + marker + first + `
 a = ` + first + `
 x
}`
			p, r := buildSelectiveFunctions(t, "lib", "", src)
			if !p.Valid() || mutable && len(r.Diagnostics) != 0 || !mutable && (len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "BODY_DUPLICATE_BINDING" || int(r.Diagnostics[0].Origin.Primary.Start) != strings.LastIndex(src, "a =")) {
				t.Errorf("%s: %v", src, r.Formatted)
			}
		}
	}
}

func TestRejectedWriteEffects(t *testing.T) {
	for _, tc := range []struct {
		name, rhs, tail string
		effects         []string
	}{
		{"nested", "sub(touch(x,x),x)", "42.5", []string{"touch(x,x)"}},
		{"direct", "touch(a,x)", "42.5", []string{"touch(a,x)"}},
		{"missing outer", "missing(touch(a,x))", "42.5", []string{"touch(a,x)"}},
		{"invalid terminal", "sub(touch(a,x),x)", "sub[Bool](a,x)", []string{"touch(a,x)"}},
		{"both", "touch(touch(x,a),x)", "a", []string{"touch(x,a)", "touch(touch(x,a),x)"}},
	} {
		for _, guard := range []bool{false, true} {
			name, before, after := tc.name, "", ""
			if guard {
				name = "guard/" + name
				before, after = "if x < 1 { return 0 }\n ", "if x < 2 { return 1 }\n "
			}
			t.Run(name, func(t *testing.T) {
				prefix := "touch = fx(a: Int, b: Int) Int { a }\n" + assignmentTypes + before + "a = sub(x,x)\n "
				src := prefix + "a = " + tc.rhs + "\n " + after + tc.tail + "\n}"
				p, r := buildSelectiveFunctions(t, "lib", "", src)
				f, _ := functionByName(p, "choose")
				if !p.Valid() || f.Conditional != nil || f.StraightLine != nil || guard && len(p.Calls) != 0 {
					t.Fatalf("unexpected publication: calls=%d diagnostics=%v", len(p.Calls), r.Formatted)
				}
				i := 0
				check := func(code string, start int, text string) {
					t.Helper()
					want := Span{File: 2, Start: uint32(start), End: uint32(start + len(text))}
					if i >= len(r.Diagnostics) || r.Diagnostics[i].Code != code || r.Diagnostics[i].Origin.Primary != want {
						t.Fatalf("want %s at %v; got %v", code, want, r.Formatted)
					}
					i++
				}
				check("BODY_DUPLICATE_BINDING", len(prefix), "a")
				for _, effect := range tc.effects {
					check("BODY_EFFECT", len(prefix)+len("a = ")+strings.Index(tc.rhs, effect), effect)
				}
				if strings.HasPrefix(tc.rhs, "missing(") {
					check("BODY_CALL_UNRESOLVED", len(prefix)+len("a = "), tc.rhs)
				}
				if tc.tail == "sub[Bool](a,x)" {
					check("OVERLOAD_CALL_UNRESOLVED", strings.LastIndex(src, tc.tail), tc.tail)
				}
				if len(r.Diagnostics) != i {
					t.Fatalf("extra diagnostics: %v", r.Formatted)
				}
			})
		}
	}
}

func TestGuardTemplateRejection(t *testing.T) {
	for _, init := range []string{"3", "1 + 2"} {
		for _, tc := range []struct{ name, write, tail, want string }{
			{"effect", "a = touch(a,x)", "sub(a,x)", "BODY_DUPLICATE_BINDING:a;BODY_EFFECT:touch(a,x)"},
			{"nested", "a = sub(touch(a,x),x)", "sub[Bool](a,x)", "BODY_DUPLICATE_BINDING:a;BODY_EFFECT:touch(a,x);OVERLOAD_CALL_UNRESOLVED:sub[Bool](a,x)"},
			{"zero", "a = 1 / (a - 3)", "sub(a,x)", "INTEGER_DIVISION_BY_ZERO:a - 3;BODY_DUPLICATE_BINDING:a"},
			{"later read", "a = sub(x,x)\n b = 1 % (a - 3)", "sub(missing,x)", "BODY_DUPLICATE_BINDING:a;INTEGER_DIVISION_BY_ZERO:a - 3;PARSED_CALL_ARGS_UNSUPPORTED:sub(missing,x)"},
			{"distinct", "b = sub(a,x)", "sub(a,x)", ""},
			{"fresh effect", "b = touch(a,x)", "sub(a,x)", "BODY_EFFECT:touch(a,x)"},
			{"dependent effects", "b = touch(a,x)\n c = touch(b,x)", "sub[Bool](b,x)", "BODY_EFFECT:touch(a,x);BODY_EFFECT:touch(b,x);OVERLOAD_CALL_UNRESOLVED:sub[Bool](b,x)"},
			{"after rejection", "a = sub(x,x)\n b = touch(a,x)", "sub(a,x)", "BODY_DUPLICATE_BINDING:a;BODY_EFFECT:touch(a,x)"},
			{"fresh nested", "b = sub(touch(a,x),x)", "sub[Bool](a,x)", "BODY_EFFECT:touch(a,x);OVERLOAD_CALL_UNRESOLVED:sub[Bool](a,x)"},
			{"result", "b = sub(a,x)", "touch(a,x)", "BODY_EFFECT:touch(a,x)"},
			{"nested result", "a = sub(a,x)", "sub(touch(a,x),x)", "BODY_DUPLICATE_BINDING:a;BODY_EFFECT:touch(a,x)"},
			{"distinct selector", "b = sub[Bool](a,x)", "sub(a,x)", "OVERLOAD_CALL_UNRESOLVED:sub[Bool](a,x)"},
			{"distinct zero", "b = 1 / (a - 3)", "sub(a,x)", "INTEGER_DIVISION_BY_ZERO:a - 3"},
		} {
			t.Run(init+"/"+tc.name, func(t *testing.T) {
				src := "touch = fx(a: Int, b: Int) Int { a }\n" + assignmentTypes + `if x < 1 { return 0 }
 a = ` + init + `
 ` + tc.write + `
 if x < 2 { return x }
 ` + tc.tail + `
}`
				p, r := buildSelectiveFunctions(t, "lib", "", src)
				f, ok := functionByName(p, "choose")
				var got []string
				for _, d := range r.Diagnostics {
					at := d.Origin.Primary
					got = append(got, d.Code+":"+src[at.Start:at.End])
				}
				if !ok || !p.Valid() || f.Conditional != nil || f.StraightLine != nil || len(p.Calls) != 0 || strings.Join(got, ";") != tc.want {
					t.Fatalf("calls=%d diagnostics=%v; want %s", len(p.Calls), got, tc.want)
				}
			})
		}
	}
}

func TestEffectsWithoutExecutableOwner(t *testing.T) {
	const src = guardSequenceTypes + `pick = fx(v: Int) Int { v }
choose = fn(x: Int, rest: ...Int) Int {
 pick(x)
}`
	p, r := buildSelectiveFunctions(t, "lib", "", src)
	fn, ok := functionByName(p, "choose")
	if !ok || !p.Valid() || fn.StraightLine != nil || len(p.Calls) != 1 || len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "BODY_EFFECT" || r.Diagnostics[0].Origin.Primary != p.Calls[0].Origin.Primary {
		t.Fatalf("calls=%d diagnostics=%v", len(p.Calls), r.Formatted)
	}
}

func TestSelectedBodyEffects(t *testing.T) {
	for _, tc := range []struct{ name, decl, body, want string }{
		{"generic", "pick[t] = fx(v: t) t { v }", "pick(x)", "BODY_EFFECT:pick(x)"},
		{"concrete wins", "pick[t] = fx(v: t) t { v }\npick[Int] = fn(v: Int) Int { v }", "pick(x)", ""},
		{"curry", "pick = fx(v: Int, w: Int) Int { v }", "pick(x,*)", ""},
		{"multi", "pick = fx(v: Int) Int { v }", "pick(x)\n sub(missing,x)\n pick(1)", "BODY_EFFECT:pick(x);PARSED_CALL_ARGS_UNSUPPORTED:sub(missing,x);BODY_EFFECT:pick(1)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := tc.decl + "\n" + assignmentTypes + tc.body + "\n}"
			p, r := buildSelectiveFunctions(t, "lib", "", src)
			var got []string
			for _, d := range r.Diagnostics {
				at := d.Origin.Primary
				got = append(got, d.Code+":"+src[at.Start:at.End])
			}
			if !p.Valid() || len(p.Calls) == 0 || strings.Join(got, ";") != tc.want {
				t.Fatalf("calls=%d diagnostics=%v; want %s", len(p.Calls), got, tc.want)
			}
		})
	}
}

func TestRejectedWriteDiagnostics(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"guard array", `if x < 1 { return 0 }
 a = arr()
 a = sub(x,x)
 if x < 2 { return 1 }
 a`, "ARRAY_IMMUTABLE:sub(x,x);ARRAY_TYPE_MISMATCH:arr()"},
		{"guard effect", `if x < 1 { return 0 }
 a = sub(x,x)
 a = touch(a,x)
 if x < 2 { return 1 }
 sub[Bool](a,x)`, "BODY_DUPLICATE_BINDING:a;BODY_EFFECT:touch(a,x);OVERLOAD_CALL_UNRESOLVED:sub[Bool](a,x)"},
		{"ordinary partial", `if x < 1 { return 0 }
 a = sub(x,x)
 b = touch(a,x)
 sub[Bool](a,x)`, "BODY_EFFECT:touch(a,x);OVERLOAD_CALL_UNRESOLVED:sub[Bool](a,x)"},
		{"ordinary nested result", `a = 1 + 2
 a = sub(x,x)
 sub(touch(a,x),x)`, "BODY_DUPLICATE_BINDING:a;BODY_EFFECT:touch(a,x)"},
		{"ordinary effect", `a = sub(x,x)
 a = touch(a,x)
 a`, "BODY_DUPLICATE_BINDING:a;BODY_EFFECT:touch(a,x)"},
		{"mut marker", `a = 1
 a = mut sub(a,x)
 sub(a,x)`, "BODY_DUPLICATE_BINDING:a"},
		{"partial call", `if x < 1 { return 0 }
 a = sub(x,x)
 a = sub(a,x)
 sub(a,x)`, "BODY_DUPLICATE_BINDING:a"},
		{"partial", `a = 1
 if x < 1 { return 0 }
 a = sub(a,x)
 sub(a,x)`, "BODY_DUPLICATE_BINDING:a"},
		{"literal array", `a = [1,2]
 a = sub(missing,x)
 sub(missing,x)`, "PARSED_CALL_ARGS_UNSUPPORTED:sub(missing,x);ARRAY_IMMUTABLE:sub(missing,x);PARSED_CALL_ARGS_UNSUPPORTED:sub(missing,x)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "touch = fx(a: Int, b: Int) Int { a }\n" + assignmentTypes + tc.body + "\n}"
			p, r := buildSelectiveFunctions(t, "lib", "", src)
			var got []string
			for _, d := range r.Diagnostics {
				at := d.Origin.Primary
				got = append(got, d.Code+":"+src[at.Start:at.End])
			}
			f, _ := functionByName(p, "choose")
			if !p.Valid() || f.Conditional != nil || f.StraightLine != nil || strings.Join(got, ";") != tc.want || strings.HasPrefix(tc.name, "guard") && (len(p.Calls) != 0 || len(f.ArrayLocals) != 0 || f.ReturnedArray != 0 || f.ArrayReturn != nil) {
				t.Fatalf("calls=%d, got %v; want %s", len(p.Calls), got, tc.want)
			}
		})
	}
}
