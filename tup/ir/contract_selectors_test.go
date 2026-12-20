package ir

import (
	"strings"
	"testing"
)

func TestContractMemberSelectors(t *testing.T) {
	const header = `Bool = type(internal.BOOL)
Flag = Bool
Word = type(internal.I64)
C[a] = contract(
`
	for _, tc := range []struct{ name, members, code, at string }{
		{"omitted", "eq? = fn(a, a) Bool", "", ""},
		{"prefix", "eq?[Flag, a] = fn(a, a) Bool", "", ""},
		{"wrong result", "eq?[a] = fn(a, a) Bool", "CONTRACT_SELECTOR_MISMATCH", "a"},
		{"wrong parameter", "eq?[Bool, Word] = fn(a, a) Bool", "CONTRACT_SELECTOR_MISMATCH", "Word"},
		{"excess", "neg[a, a, Word] = fn(a) a", "CONTRACT_SELECTOR_EXCESS", "Word"},
		{"wrong binder", "neg[b] = fn(a) a", "CONTRACT_SELECTOR_MISMATCH", "b"},
		{"integer mismatch", "new[a, -42] = fn(42) a", "CONTRACT_SELECTOR_MISMATCH", "-42"},
		{"integer equivalence", "new[a, -0x80] = fn(-128) a", "", ""},
		{"fallible result", "neg[a] = fn(a) !a", "CONTRACT_SELECTOR_MISMATCH", "a"},
		{"unknown result", "op = fn(a) Missing", "GENERIC_CONTRACT_MEMBER_UNSUPPORTED", "op"},
		{"unknown parameter", "op = fn(a, Missing) a", "GENERIC_CONTRACT_MEMBER_UNSUPPORTED", "op"},
		{"unknown", "neg[Missing] = fn(a) a", "TYPE_NOT_FOUND", "Missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, r := buildSelectiveFunctions(t, "alib", "", header+tc.members+"\n)\n")
			if tc.code == "" && len(r.Diagnostics) == 0 {
				return
			}
			start := uint32(len(header) + strings.Index(tc.members, tc.at))
			if len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != tc.code || r.Diagnostics[0].Origin.Primary != (Span{File: 2, Start: start, End: start + uint32(len(tc.at))}) {
				t.Fatalf("want %s on %q; got %+v", tc.code, tc.at, r.Diagnostics)
			}
		})
	}
}

func TestContractMemberSelectorFamilies(t *testing.T) {
	for _, tc := range []struct{ name, members, code string }{
		{"return first", "op[Flag] = fn(a) Bool\nop[a] = fn(a) a", ""},
		{"parameter prefix", "op[a, a] = fn(a, a) a\nop[a, Flag] = fn(Bool, a) a", ""},
		{"distinct values", "new[a, 0] = fn(0) a\nnew[a, 100_000] = fn(0x186a0) a", ""},
		{"duplicate zero", "new[a, -0] = fn(0) a\nnew[a, 0] = fn(-0) a", "CONTRACT_MEMBER_DUPLICATE"},
		{"arity", "op[a, a] = fn(a) a\nop[a, a, a] = fn(a, a) a", ""},
		{"duplicate alias", "op[Flag] = fn(x: a) Bool\nop[Bool, a] = fn(y: a) Flag", "CONTRACT_MEMBER_DUPLICATE"},
		{"duplicate omitted", "op = fn(a) a\nop = fn(a) a", "CONTRACT_MEMBER_DUPLICATE"},
		{"omitted", "op = fn(a) Bool\nop[a] = fn(a) a", "CONTRACT_SELECTORS_REQUIRED"},
		{"short alias", "op[Flag, a] = fn(a, Bool) Bool\nop[Bool, a, a] = fn(a, a) Flag", "CONTRACT_SELECTORS_INSUFFICIENT"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, r := buildSelectiveFunctions(t, "alib", "", `C[a] = contract(
`+tc.members+`
)
Flag = Bool
Bool = type(internal.BOOL)`)
			if tc.code == "" && len(r.Diagnostics) == 0 {
				return
			}
			if len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != tc.code {
				t.Fatalf("want %s, got %v", tc.code, r.Formatted)
			}
		})
	}
}

func TestContractMemberSelectorTuple(t *testing.T) {
	for _, tc := range []struct{ selector, code string }{
		{"a", "CONTRACT_SELECTOR_MISMATCH"},
		{"Missing", "TYPE_NOT_FOUND"},
	} {
		p, r := buildSelectiveFunctions(t, "alib", "", `Pair[t: C] = type(x: t, y: t)
C[a] = contract(
 eq?[`+tc.selector+`] = fn(a, a) Bool
)
Bool = type(internal.BOOL)`)
		if len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != tc.code || len(p.Types) != 0 {
			t.Fatal(r.Formatted)
		}
	}
}

func TestContractMemberSelectorTupleDiagnostics(t *testing.T) {
	const src = `Pair[v: C] = type(x: v, y: v)
C[a] = contract(
 op[b] = fn(a) a
 neg[b] = fn(a) a
)
D[d] = contract(
 add[z] = fn(d,d) d
)`
	for _, suffix := range []string{"", `
Word = type(internal.I64)
E[e] = contract(
 scale[Word, e] = fn(e) Word
)`} {
		p, r := buildSelectiveFunctions(t, "alib", "", src+suffix)
		if len(p.Types) != 0 || len(r.Diagnostics) != 3 {
			t.Fatalf("expected atomic rollback and three selector diagnostics, got %v", r.Formatted)
		}
		for i, prefix := range []string{"op[", "neg[", "add["} {
			start := uint32(strings.Index(src, prefix) + len(prefix))
			d := r.Diagnostics[i]
			if d.Code != "CONTRACT_SELECTOR_MISMATCH" || d.Origin.Primary != (Span{File: 2, Start: start, End: start + 1}) {
				t.Fatalf("expected mismatch at %s, got %+v", prefix, d)
			}
		}
	}
}

func TestContractMemberSelectorOrderedDiagnostics(t *testing.T) {
	_, r := buildSelectiveFunctions(t, "alib", "", `C[a] = contract(
 op = fn(a) a
 op = fn(a) a
 neg[b] = fn(a) a
)`)
	if len(r.Diagnostics) != 2 || r.Diagnostics[0].Code != "CONTRACT_MEMBER_DUPLICATE" || r.Diagnostics[1].Code != "CONTRACT_SELECTOR_MISMATCH" {
		t.Fatal(r.Formatted)
	}
}

func TestTupleContractLoweringKeepsSelectorErrors(t *testing.T) {
	_, r := buildSelectiveFunctions(t, "alib", "", `Word = type(internal.I64)
Pair[v: C] = type(x: v, y: v)
C[a] = contract(
 op = fn(Word) Word
)
D[d] = contract(
 add[z] = fn(d,d) d
)`)
	if len(r.Diagnostics) != 2 || r.Diagnostics[0].Code != "GENERIC_CONTRACT_MEMBER_UNSUPPORTED" || r.Diagnostics[1].Code != "CONTRACT_SELECTOR_MISMATCH" {
		t.Fatal(r.Formatted)
	}
}

func TestContractMemberSelectorTupleImportedAlias(t *testing.T) {
	for _, provider := range []string{"alib", "zlib"} {
		for _, member := range []string{"scale[Local, a] = fn(a) lib.Word", "scale[lib.Word, a] = fn(a) Local", "scale[Local, a] = fn(a) Local"} {
			p, r := buildSelectiveFunctions(t, provider, `Word: type(internal.I64)`, strings.ReplaceAll(`lib = import("alib")
(Local: Word) = import("alib")
Sum[a] = contract(
 add = fn(a, a) a
 `+member+`
)
Pair[v: Sum] = type(x: v, y: v)`, "alib", provider))
			var word TypeID
			var pair *TupleTemplate
			for _, typ := range p.Types {
				switch typ.Name {
				case "Word":
					word = typ.ID
				case "Pair":
					pair = typ.Template
				}
			}
			if len(r.Diagnostics) != 0 || !p.Valid() || !word.Valid() || pair == nil || len(pair.Requirements) != 2 || pair.Requirements[1].Result != word {
				t.Errorf("%s %s: %v\n%s", provider, member, r.Formatted, p.Dump())
			}
		}
	}
}

func TestTupleContractRollbackImports(t *testing.T) {
	for _, provider := range []string{"alib", "zlib"} {
		for _, ref := range []string{"lib.Word", "Local"} {
			_, r := buildSelectiveFunctions(t, provider, `Word: type(internal.I64)`, `lib = import("`+provider+`")
(Local: Word) = import("`+provider+`")
Base[b] = contract(
 op[z] = fn(b) b
)
Ext[a] = Base[a]
Pair[v: Ext] = type(x: v, y: v)
Other[c] = contract(
 scale[`+ref+`, c] = fn(c) `+ref+`
)`)
			if len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "CONTRACT_SELECTOR_MISMATCH" {
				t.Errorf("%s %s: %v", provider, ref, r.Formatted)
			}
		}
	}
}

func TestContractMemberSelectorTupleInheritedImport(t *testing.T) {
	for _, provider := range []string{"alib", "zlib"} {
		for _, ref := range []string{"lib.Word", "Local"} {
			p, r := buildSelectiveFunctions(t, provider, `Word: type(internal.I64)`, `lib = import("`+provider+`")
(Local: Word) = import("`+provider+`")
Base[b] = contract(
 scale = fn(b, `+ref+`) b
)
Ext[a] = Base[a]
Pair[v: Ext] = type(x: v, y: v)`)
			var word TypeID
			var pair *TupleTemplate
			for _, typ := range p.Types {
				switch typ.Name {
				case "Word":
					word = typ.ID
				case "Pair":
					pair = typ.Template
				}
			}
			if len(r.Diagnostics) != 0 || !word.Valid() || pair == nil || len(pair.Requirements) != 1 || len(pair.Requirements[0].Parameters) != 2 || pair.Requirements[0].Parameters[1] != word {
				t.Errorf("%s %s: %v\n%s", provider, ref, r.Formatted, p.Dump())
			}
		}
	}
}

func TestContractMemberSelectorImportedAlias(t *testing.T) {
	p, r := buildSelectiveFunctions(t, "alib", `Word: type(internal.I64)`, `lib = import("alib")
(Local: Word) = import("alib")
Pair[v] = type(x: v, y: v)
Sum[a] = contract(
 add = fn(a, a) a
 scale[Local, a] = fn(a) lib.Word
)
twice[t: Sum] = fn(x: t) t { x + x }`)
	if len(r.Diagnostics) != 0 || len(p.Functions) != 1 || len(p.Functions[0].Requirements) != 2 {
		t.Fatal(r.Formatted, p.Dump())
	}
}

func TestContractMemberSelectorComposition(t *testing.T) {
	p, r := buildSelectiveFunctions(t, "alib", "", `Word = type(internal.I64)
Base[b] = contract(
 add = fn(b, b) b
)
Ext[a] = Base[a] | contract(
 add = fn(a, Word) a
)
twice[t: Ext] = fn(x: t) t { x + x }`)
	if len(r.Diagnostics) != 0 || len(p.Functions) != 1 || len(p.Functions[0].Requirements) != 2 {
		t.Fatal(r.Formatted, p.Dump())
	}
}
