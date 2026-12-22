package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestFallibleContractResult(t *testing.T) {
	const src = `Try[a] = contract(
 attempt = fn(a,a) !a
)
Add[a] = Try[a] | contract(
 add = fn(a,a) a
)
twice[t: Add] = fn(x: t) t { x + x }
add = fn(x: Word,y: Word) Word { x }
attempt = fn(x: Word,y: Word) !Word { internal.checked_add(x.0,y.0) }
use = fn(x: Word) Word { twice(x) }`
	for _, tc := range []struct{ name, old, new, code string }{
		{"matching", "", "", ""},
		{"plain provider", "!Word { internal.checked_add(x.0,y.0) }", "Word { x }", "GENERIC_OPERATION_MISSING"},
		{"wrong payload", "!Word { internal.checked_add(x.0,y.0) }", "!Half { x }", "GENERIC_OPERATION_MISSING"},
		{"plain requirement", "fn(a,a) !a", "fn(a,a) a", "GENERIC_OPERATION_MISSING"},
		{"unchecked use", "add = fn(a,a) a", "add = fn(a,a) !a", "GENERIC_CONTRACT_UNCOVERED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, d := checkSource(t, strings.Replace(src, tc.old, tc.new, 1))
			if tc.code == "" {
				if len(d.Diagnostics) != 0 || !p.Valid() || !strings.Contains(p.Dump(), "fallible=true") {
					t.Fatal(d.Formatted)
				}
				return
			}
			want := 1
			if tc.name == "wrong payload" {
				// The provider also returns a Word where it declared !Half.
				want = 2
				if len(d.Diagnostics) != 2 || d.Diagnostics[1].Code != "BODY_RESULT_MISMATCH" {
					t.Fatal(d.Formatted)
				}
			}
			if len(d.Diagnostics) != want || d.Diagnostics[0].Code != tc.code {
				t.Fatal(d.Formatted)
			}
			if tc.name == "plain provider" && !strings.Contains(d.Formatted[0], "-> !Word") {
				t.Fatal(d.Formatted)
			}
		})
	}
}

func TestCoreIntegerFormatProviders(t *testing.T) {
	paths, err := filepath.Glob("../../lib/core*.tup")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	callers := 0
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		src := string(data)
		callers += strings.Count(src, "format_int(x, base)")
		files[filepath.Base(path)] = src
	}
	if callers != 8 {
		t.Fatal(callers)
	}
	target := fixture(t, files)
	target.PrimaryPath = filepath.Join(filepath.Dir(target.PrimaryPath), "core")
	g, err := Load(target)
	if err != nil {
		t.Fatal(err)
	}
	p, d, err := g.Check()
	if err != nil || len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(err, d.Formatted)
	}
	helperChecked := false
	for _, fn := range p.Functions {
		decl, _ := p.Declarations.Find(fn.Declaration)
		if decl.Name != "format_int" {
			continue
		}
		if len(fn.OpenCalls) != 10 {
			t.Fatal(fn.OpenCalls)
		}
		for i, name := range []string{"max_digits", "mod", "abs", "int", "index", "shl", "new", "index", "shl", "new"} {
			if fn.OpenCalls[i].Name != name {
				t.Fatal(fn.OpenCalls)
			}
		}
		term, word := fn.Parameters[0].Type, fn.Parameters[1].Type
		max, abs, conv, idx := fn.OpenCalls[0], fn.OpenCalls[2], fn.OpenCalls[3], fn.OpenCalls[4]
		if max.Result != word || max.TypeArgument != term || abs.Result != term || conv.Result != word || len(idx.Arguments) != 2 || idx.Arguments[0] != fn.Result || idx.Arguments[1] != word || !idx.Callee.Valid() {
			t.Fatal(fn.OpenCalls)
		}
		provider, ok := p.Functions.Find(idx.Callee)
		result, _ := p.Types.Find(provider.Result)
		if !ok || p.FalliblePayload(result) != idx.Result {
			t.Fatal(provider)
		}
		for _, i := range []int{4, 7} {
			read, appendByte, wrap := fn.OpenCalls[i], fn.OpenCalls[i+1], fn.OpenCalls[i+2]
			a, found := p.Types.Find(appendByte.Result)
			if !found || a.Kind != ir.TypeArray || a.FixedLength || a.Element != idx.Result || read.Callee != idx.Callee || !read.IndexFallback || read.Result != a.Element || len(appendByte.Arguments) != 2 || appendByte.Arguments[1] != a.Element {
				t.Fatal(read, appendByte)
			}
			// The append result belongs to the provider; String packs the
			// carried slot, which retains the reservation's array identity.
			input, exists := p.Types.Find(appendByte.Arguments[0])
			selected, resolved := p.Functions.Find(appendByte.Callee)
			impl, checked := p.IntrinsicImplementation(appendByte.Callee)
			if !resolved || selected.Generic || selected.Result != a.ID || !checked || !impl.Signature.IsAppend() ||
				!exists || input.Kind != ir.TypeArray || input.FixedLength || input.Element != a.Element ||
				wrap.Qualifier != "String" || !wrap.Callee.Valid() || wrap.Result != fn.Result || len(wrap.Arguments) != 1 || wrap.Arguments[0] != input.ID {
				t.Fatal(read, appendByte, wrap)
			}
		}
		shift, wrap := &fn.OpenCalls[5], &fn.OpenCalls[6]
		element := shift.Arguments[1]
		shift.Arguments[1] = word
		if p.Valid() {
			t.Fatal("accepted an unrelated array element")
		}
		shift.Arguments[1] = element
		wrap.Qualifier = ""
		if p.Valid() {
			t.Fatal("lost constructor owner")
		}
		wrap.Qualifier = "String"
		if !p.Valid() {
			t.Fatal("failed to restore formatter")
		}
		helperChecked = true
	}
	if !helperChecked {
		t.Fatal("missing format_int")
	}
	checked := 0
	for _, call := range p.Calls {
		if call.Name == "format_int" {
			r := p.FindCallCandidatesWithResolution(call)
			if len(r.Functions) != 1 || len(r.RequirementFailures) != 0 {
				t.Fatal(call, r)
			}
			helper, _ := p.Functions.Find(r.Functions[0])
			if len(r.OperationEvidence) != len(helper.Requirements) {
				t.Fatalf("incomplete provider evidence: %d of %d", len(r.OperationEvidence), len(helper.Requirements))
			}
			converted := false
			fallible := map[string]bool{}
			for _, e := range r.OperationEvidence {
				provider, _ := p.Functions.Find(e.Operation)
				decl, _ := p.Declarations.Find(provider.Declaration)
				if decl.Name == "int" {
					converted = len(provider.Parameters) == 1 && provider.Parameters[0].Type == call.Arguments[0].Type && provider.Result == helper.Parameters[1].Type
				}
				if !strings.HasPrefix(decl.Name, "checked_") {
					continue
				}
				result, _ := p.Types.Find(provider.Result)
				if p.FalliblePayload(result) != call.Arguments[0].Type {
					t.Fatal(decl.Name, result)
				}
				fallible[decl.Name] = true
			}
			if !converted {
				t.Fatal("missing int provider", call)
			}
			if len(fallible) != 6 {
				t.Fatal(fallible)
			}
			checked++
		}
	}
	if checked != callers {
		t.Fatal(checked, callers)
	}
}
