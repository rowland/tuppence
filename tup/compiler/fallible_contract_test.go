package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFallibleContractResult(t *testing.T) {
	const src = `Try[a] = contract(
 attempt[a] = fn(a,a) !a
)
Add[a] = Try[a] | contract(
 add[a] = fn(a,a) a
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
		{"unchecked use", "add[a] = fn(a,a) a", "add[a] = fn(a,a) !a", "GENERIC_CONTRACT_UNCOVERED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, d := checkSource(t, strings.Replace(src, tc.old, tc.new, 1))
			if tc.code == "" {
				if len(d.Diagnostics) != 0 || !p.Valid() || !strings.Contains(p.Dump(), "fallible=true") {
					t.Fatal(d.Formatted)
				}
				return
			}
			if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code {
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
		// Isolate provider resolution from the still-unchecked formatter tail.
		if filepath.Base(path) == "core-numeric.tup" {
			prefix, _, ok := strings.Cut(src, "        (acc << b,")
			if !ok {
				t.Fatal("missing formatter boundary")
			}
			// Retain the actual initializer, condition and destructuring. The
			// simplified step exercises the carried types, not byte extraction.
			src = prefix + "        (acc, n / base)\n    }\n    digits\n}\n"
		}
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
		if len(fn.OpenCalls) != 5 {
			t.Fatal(fn.OpenCalls)
		}
		for i, name := range []string{"max_digits", "mod", "abs", "int", "index"} {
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
		if !ok || !result.ErrorPlaceholder || len(result.Elements) != 1 || result.Elements[0] != idx.Result {
			t.Fatal(provider)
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
				if !result.ErrorPlaceholder || len(result.Elements) != 1 || result.Elements[0] != call.Arguments[0].Type {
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
