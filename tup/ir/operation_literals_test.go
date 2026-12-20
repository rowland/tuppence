package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
	"github.com/rowland/tuppence/tup/tok"
)

func TestLiteralRequirementLowering(t *testing.T) {
	const src = `Bound[a] = contract(
 new[a] = fn(0x1_00) a
 step[a] = fn(a, 100_000) a
)
keep[a: Bound] = fn(x: a, y: a) a { x }
`
	p := buildParsedSignatureTestProgram(t, src)
	if !p.Valid() || len(p.Functions) != 1 || len(p.Functions[0].Requirements) != 2 || !strings.Contains(p.Dump(), `integer="0x1_00":sign=1:base=16:magnitude=0100`) {
		t.Fatalf("want exact literal requirements:\n%s", p.Dump())
	}
	review := fixtureReview(p, map[FileID]*source.Source{1: source.NewSource([]byte(src), "main.tup")}, DiagnosticReport{})
	if !strings.Contains(review, "requires new(0x1_00) a") || !strings.Contains(review, "requires step(a, 100_000) a") {
		t.Errorf("literal missing from review:\n%s", review)
	}
	views := p.EffectiveGenericContracts(p.Functions[0].ID)
	if len(views) != 1 || len(views[0].Terms) != 1 || len(views[0].Terms[0].Operations) != 2 {
		t.Fatalf("lost result-only binder: %+v", views)
	}
	req := &p.Functions[0].Requirements[0]
	l := req.Literals[0].IntegerLiteral
	if s := l.Origin.Primary; s.File != 1 || src[s.Start:s.End] != "0x1_00" {
		t.Fatalf("literal span: %+v", s)
	}
	for name, corrupt := range map[string]func(){
		"type and literal": func() { req.Parameters[0] = req.Result },
		"missing literal":  func() { req.Literals = nil },
		"extra slot":       func() { req.Literals = append(req.Literals, CallArgument{}) },
		"wrong radix":      func() { l.Base = 10 },
		"wrong file":       func() { l.Origin.Primary.File = 99 },
		"wrong length":     func() { l.Origin.Primary.End++ },
		"named argument":   func() { req.Literals[0].Name = "x" },
		"stale facts":      func() { req.Literals[0].LiteralApplicability = IntegerLiteralApplicability{} },
	} {
		saved, typ, arg, lit := *req, req.Parameters[0], req.Literals[0], *l
		corrupt()
		if p.Valid() {
			t.Errorf("accepted %s", name)
		}
		*req = saved
		req.Parameters[0], req.Literals[0], *l = typ, arg, lit
	}
}

func TestLiteralRequirementTupleTemplate(t *testing.T) {
	const src = `Bound[a] = contract(
 new[a] = fn(0x80) a
)
Box[a: Bound] = type(value: a)
`
	p := buildParsedSignatureTestProgram(t, src)
	if !p.Valid() || !strings.Contains(p.Dump(), `integer="0x80":sign=1:base=16:magnitude=80`) {
		t.Fatalf("invalid template or lost literal:\n%s", p.Dump())
	}
}

func TestLiteralRequirementSigned(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, "Small = type(internal.I8)\n")
	small, _ := p.ResolveTypeName(1, "Small")
	p.ensureStorageConstructor(small)
	requirement := func(text string) OperationRequirement {
		t.Helper()
		tokens, err := tok.Tokenize([]byte(text), "main.tup")
		if err != nil {
			t.Fatal(err)
		}
		expr, _, err := parse.Expression(tokens)
		if err != nil {
			t.Fatal(err)
		}
		arg, ok := p.operationInteger(1, testOrigin(), expr)
		req := OperationRequirement{Name: "new", Result: small, Effect: EffectPure, Origin: testOrigin()}
		req.appendArgument(arg)
		if !ok || !req.Valid() {
			t.Fatalf("invalid argument: %s", text)
		}
		return req
	}
	if sameTupleOperation(requirement("1"), requirement("2")) {
		t.Fatal("tuple requirements lost literal identity")
	}
	if !sameOperationArguments(requirement("-0x80"), requirement("-128")) || sameOperationArguments(requirement("128"), requirement("-128")) || !sameOperationArguments(requirement("0"), requirement("-0")) {
		t.Fatal("expected integer value equality")
	}
	for _, text := range []string{"-128", "-129", "128"} {
		id, code, msg := p.checkDirectOperation(Function{}, requirement(text), 1, genericArgumentMatch{}, 0)
		if text == "-128" {
			if !id.Valid() || code != "" {
				t.Errorf("expected I8 provider: %s", msg)
			}
		} else if id.Valid() || code != "GENERIC_OPERATION_MISSING" || !strings.Contains(msg, "new("+text+")") {
			t.Errorf("expected overflow: %s: %s", text, msg)
		}
	}
}

func TestTupleLiteralProviderOrder(t *testing.T) {
	const src = `Small = type(internal.I8)
Bound[a] = contract(
 new = fn(0) a
)
Box[a: Bound] = type(value: a)
get = fn(b: Box[Small]) Small { b.value }
`
	for _, extra := range []string{"", "zero = fn() Small { Small(0) }\n"} {
		p := buildParsedSignatureTestProgram(t, src+extra)
		if !p.Valid() {
			t.Fatal(p.Dump())
		}
	}
}

func TestLiteralRequirementResolution(t *testing.T) {
	for _, tc := range []struct{ name, member, provider, code string }{
		{"owner", "new[a] = fn(127) a", "", ""},
		{"user constructor", "new[a] = fn(128) a", "Small.new = fn(v: Wide) Small { 0 }", ""},
		{"recursive", "keep[a] = fn(a, 0) a", "", "GENERIC_OPERATION_MISSING"},
		{"generic wrong result", "step[a] = fn(a, 0) a", "step[t] = fn(x: t, y: Wide) Wide { y }", "GENERIC_OPERATION_MISSING"},
		{"overflow", "new[a] = fn(128) a", "new = fn(v: Wide) Small { Small(0) }", "GENERIC_OPERATION_MISSING"},
		{"ordinary", "step[a] = fn(a, 100_000) a", "step = fn(x: Small, y: Wide) Small { x }", ""},
		{"too large", "step[a] = fn(a, 100_000) a", "step = fn(x: Small, y: Small) Small { x }", "GENERIC_OPERATION_MISSING"},
		{"ambiguous", "step[a] = fn(a, 0) a", `step[Small, Small, Small] = fn(x: Small, y: Small) Small { x }
step[Small, Small, Wide] = fn(x: Small, y: Wide) Small { x }`, "GENERIC_OPERATION_AMBIGUOUS"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := buildParsedSignatureTestProgram(t, `Small = type(internal.I8)
Wide = type(internal.I64)
Bound[a] = contract(
 `+tc.member+`
)
keep[a: Bound] = fn(x: a, y: a) a { x }
`+tc.provider+"\n")
			small, _ := p.ResolveTypeName(1, "Small")
			wide, _ := p.ResolveTypeName(1, "Wide")
			// No unrelated construction should be needed to select a provider.
			if !p.Valid() || small == 0 || wide == 0 {
				t.Fatal(p.Dump())
			}
			call := CallExpr{Scope: 1, Name: "keep", Origin: testOrigin(), Arguments: []CallArgument{{Type: small}, {Type: small}}}
			for _, view := range []IndexedProgram{p, p.Query().program} {
				got := view.FindCallCandidatesWithResolution(call)
				if tc.code != "" {
					if len(got.Functions) != 0 || len(got.RequirementFailures) != 1 || got.RequirementFailures[0].Diagnostic.Code != tc.code {
						t.Fatalf("want %s, got %+v", tc.code, got)
					}
					continue
				}
				if len(got.Functions) != 1 || len(got.OperationEvidence) != 1 {
					t.Fatalf("missing provider: %+v", got)
				}
				fn, _ := p.findFunction(got.OperationEvidence[0].Operation)
				decl, _ := p.findDeclaration(fn.Declaration)
				if tc.name == "user constructor" && (len(fn.Parameters) != 1 || fn.Parameters[0].Type != wide) {
					t.Fatalf("expected wide input: %+v", fn)
				}
				if tc.name == "owner" && fn.Storage != StorageI8 {
					t.Fatalf("expected I8 storage: %+v", fn)
				}
				if decl.Name == "new" && decl.OwnerType != p.memberOwner(small) || !strings.HasPrefix(tc.member, decl.Name+"[") {
					t.Fatalf("wrong provider: %+v", fn)
				}
			}
		})
	}
}
