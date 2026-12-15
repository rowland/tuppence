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
		if len(fn.OpenCalls) != 4 || fn.OpenCalls[3].Name != "index" || fn.OpenCalls[1].Name != "mod" || fn.OpenCalls[2].Name != "abs" || fn.OpenCalls[2].Result != fn.Parameters[0].Type || fn.OpenCalls[0].Name != "max_digits" || fn.OpenCalls[0].Result != fn.Parameters[1].Type || fn.OpenCalls[0].TypeArgument != fn.Parameters[0].Type {
			t.Fatal(fn.OpenCalls)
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
			indexed := false
			fallible := map[string]bool{}
			for _, e := range r.OperationEvidence {
				provider, _ := p.Functions.Find(e.Operation)
				decl, _ := p.Declarations.Find(provider.Declaration)
				if decl.Name == "index" {
					result, _ := p.Types.Find(provider.Result)
					indexed = len(provider.Parameters) == 2 && provider.Parameters[0].Type == helper.Result && provider.Parameters[1].Type == call.Arguments[0].Type && result.ErrorPlaceholder && len(result.Elements) == 1 && result.Elements[0] == helper.OpenCalls[3].Result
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
			if !indexed {
				t.Fatal("missing fallible index provider", call)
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
