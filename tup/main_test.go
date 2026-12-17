package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/cgen"
	"github.com/rowland/tuppence/tup/compiler"
	"github.com/rowland/tuppence/tup/ir"
)

func TestDriver(t *testing.T) {
	d := t.TempDir()
	app := d + "/app"
	for path, text := range map[string]string{"app.tup": `p = import("/pkg")`, "pkg.tup": `Broken = type(value: Missing)`, "ok.tup": "Thing: type()", "bad.tup": "@", "core.tup": "Value: type()"} {
		if err := os.WriteFile(d+"/"+path, []byte(text+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{nil, 2, "usage:"}, {[]string{"-h"}, 0, "usage:"}, {[]string{app, app}, 2, "usage:"}, {[]string{app + ".tup"}, 2, "module"},
		{[]string{"-syntax-check-only", "-type-check-only", app}, 2, "mutually exclusive"},
		{[]string{"-c", "-type-check-only", app}, 2, "mutually exclusive"},
		{[]string{"-s", "-I", d, app}, 0, ""},
		{[]string{"-t", d + "/ok"}, 0, ""},
		{[]string{"-s", "-t", app}, 2, "mutually exclusive"},
		{[]string{"-s", "-c", app}, 2, "mutually exclusive"},
		{[]string{"-syntax-check-only", "-I", d, app}, 0, ""},
		{[]string{"-type-check-only", "-I", d, app}, 1, "pkg.tup:1:"},
		{[]string{"-I", d, app}, 1, "Missing"},
		{[]string{"-syntax-check-only", d + "/bad"}, 1, "bad.tup"},
		{[]string{"-t", "-prolog", d + "/core", d + "/ok"}, 0, ""},
		{[]string{"-prolog", d + "/core", "-no-prolog", d + "/core", "-type-check-only", d + "/ok"}, 0, ""},
		{[]string{"-type-check-only", d + "/ok"}, 0, ""},
	} {
		var out bytes.Buffer
		code := run(tc.args, &out)
		if code != tc.code || !strings.Contains(out.String(), tc.want) || tc.want == "" && out.Len() != 0 {
			t.Errorf("%v got %d %q, want %d %q", tc.args, code, out.String(), tc.code, tc.want)
		}
	}
}

func loadCheckedCodegenFixture(t *testing.T) (ir.IndexedProgram, *ast.Module) {
	t.Helper()
	d := t.TempDir()
	app := filepath.Join(d, "app")
	core := filepath.Join(d, "coremin")
	for path, text := range map[string]string{
		app + ".tup":  "main = fx() _ { debug(42) }",
		core + ".tup": "Int: type(internal.I64)\nNil: type()\nnil: Nil()\ndebug: fx(value: Int) Nil { nil }",
	} {
		if err := os.WriteFile(path, []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	primary, err := filepath.Abs(app)
	if err != nil {
		t.Fatal(err)
	}
	corePath, err := filepath.Abs(core)
	if err != nil {
		t.Fatal(err)
	}
	target := ir.CompilationTarget{
		OS: runtime.GOOS, Architecture: runtime.GOARCH,
		PrimaryPath: primary,
		ModuleRoots: ir.ModuleResolutionConfig{ProgramRoot: filepath.Dir(primary)},
		PrologPaths: []string{corePath},
	}
	graph, err := compiler.Load(target)
	if err != nil {
		t.Fatalf("load codegen fixture: %v", err)
	}
	program, report, err := graph.Check()
	if err != nil {
		t.Fatalf("check codegen fixture: %v", err)
	}
	for i, diagnostic := range report.Diagnostics {
		if diagnostic.Severity == ir.SeverityError {
			t.Fatalf("check codegen fixture: %s", report.Formatted[i])
		}
	}
	module := graph.Modules[primary]
	if module == nil {
		t.Fatalf("primary module %q was not loaded", primary)
	}
	return program, module
}

func TestCodeGenerationRejectsMismatchedMainAST(t *testing.T) {
	program, module := loadCheckedCodegenFixture(t)
	mainAST, ok := module.TopLevelItems[0].(*ast.FunctionDeclaration)
	if !ok {
		t.Fatalf("primary AST item is %T, want function declaration", module.TopLevelItems[0])
	}
	staleMain := *mainAST
	staleMain.StartOffset++
	staleModule := *module
	staleModule.TopLevelItems = append([]ast.TopLevelItem(nil), module.TopLevelItems...)
	staleModule.TopLevelItems[0] = &staleMain
	if _, err := cgen.EmitPrimaryMain(program, &staleModule); err == nil || !strings.Contains(err.Error(), "CGEN_UNSUPPORTED") {
		t.Fatalf("mismatched AST main was not rejected: err=%v", err)
	}
}

func TestCodeGenerationRejectsMismatchedIntegerLiteralAST(t *testing.T) {
	program, module := loadCheckedCodegenFixture(t)
	mainAST := module.TopLevelItems[0].(*ast.FunctionDeclaration)
	callAST := mainAST.Body.Body.Expression.(*ast.FunctionCall)
	literal := callAST.Arguments.Args.Args[0].Expr.(*ast.IntegerLiteral)
	literal.Value = "43" // Keep the parsed span, but change both AST and source text.
	start := int(literal.StartOffset)
	end := start + int(literal.Length)
	copy(callAST.Source.Contents[start:end], literal.Value)
	if _, err := cgen.EmitPrimaryMain(program, module); err == nil || !strings.Contains(err.Error(), "CGEN_UNSUPPORTED") {
		t.Fatalf("mismatched integer literal AST was not rejected: err=%v", err)
	}
}

func TestCodeGenerationRejectsMissingCallNodes(t *testing.T) {
	for _, missing := range []string{"callee", "argument"} {
		t.Run(missing, func(t *testing.T) {
			program, module := loadCheckedCodegenFixture(t)
			call := module.TopLevelItems[0].(*ast.FunctionDeclaration).Body.Body.Expression.(*ast.FunctionCall)
			if missing == "callee" {
				call.Function = (*ast.FunctionIdentifier)(nil)
			} else {
				call.Arguments.Args.Args[0] = nil
			}
			if _, err := cgen.EmitPrimaryMain(program, module); err == nil || !strings.Contains(err.Error(), "CGEN_UNSUPPORTED") {
				t.Fatalf("missing %s: %v", missing, err)
			}
		})
	}
}

func TestCodeGenerationMatchesRelativeASTSourcePath(t *testing.T) {
	program, module := loadCheckedCodegenFixture(t)
	mainAST, ok := module.TopLevelItems[0].(*ast.FunctionDeclaration)
	if !ok {
		t.Fatalf("primary AST item is %T, want function declaration", module.TopLevelItems[0])
	}
	workingDirectory, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	relativePath, err := filepath.Rel(workingDirectory, mainAST.Source.Filename)
	if err != nil {
		t.Fatal(err)
	}
	mainAST.Source.Filename = relativePath
	if _, err := cgen.EmitPrimaryMain(program, module); err != nil {
		t.Fatalf("relative AST source path did not match indexed source: %v", err)
	}
}

func TestCodeGenerationOnlyRunsPrimaryMainAndPrintsInteger(t *testing.T) {
	d := t.TempDir()
	app := filepath.Join(d, "app")
	core := filepath.Join(d, "coremin")
	for name, text := range map[string]string{
		app + ".tup":  "main = fx() _ { debug(42) }",
		core + ".tup": "Int: type(internal.I64)\nNil: type()\nnil: Nil()\ndebug: fx(value: Int) Nil { nil }",
	} {
		if err := os.WriteFile(name, []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var stderr bytes.Buffer
	if code := run([]string{"-c", "-prolog", core, app}, &stderr); code != 0 {
		t.Fatalf("code generation failed: code=%d stderr=%s", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected compiler output: %s", stderr.String())
	}

	cPath := app + ".c"
	cSource, err := os.ReadFile(cPath)
	if err != nil {
		t.Fatalf("read generated C: %v", err)
	}
	if !strings.Contains(string(cSource), "tu_user_main();") || !strings.Contains(string(cSource), "tu_debug_i64(INT64_C(42));") {
		t.Fatalf("generated C does not call Tuppence main and debug: %s", cSource)
	}
	for _, tc := range []struct{ literal, want string }{
		{"42", "42"}, {"+42", "42"}, {"-42", "-42"}, {"-0", "0"}, {"08", "8"},
		{"0x2a", "42"}, {"0o52", "42"}, {"0b101010", "42"},
		{"-9223372036854775808", "-9223372036854775808"},
		{"9223372036854775807", "9223372036854775807"},
	} {
		t.Run(tc.literal, func(t *testing.T) {
			if err := os.WriteFile(app+".tup", []byte("main = fx() _ { debug("+tc.literal+") }\n"), 0600); err != nil {
				t.Fatal(err)
			}
			stderr.Reset()
			if code := run([]string{"-c", "-prolog", core, app}, &stderr); code != 0 {
				t.Fatalf("generate C: %d: %s", code, stderr.String())
			}
			if _, err := exec.LookPath("cc"); err != nil {
				t.Skip("C compiler unavailable after C generation passed")
			}
			binary := filepath.Join(d, "app-bin")
			if output, err := exec.Command("cc", "-std=c11", cPath, "-o", binary).CombinedOutput(); err != nil {
				t.Fatalf("compile generated C: %v\n%s", err, output)
			}
			output, err := exec.Command(binary).CombinedOutput()
			if err != nil {
				t.Fatalf("run generated program: %v\n%s", err, output)
			}
			if got, want := string(output), tc.want+"\n"; got != want {
				t.Fatalf("program output = %q, want %q", got, want)
			}
			if tc.literal == "42" && runtime.GOOS == "linux" {
				full, err := os.OpenFile("/dev/full", os.O_WRONLY, 0)
				if err != nil {
					t.Skip(err)
				}
				defer full.Close()
				cmd := exec.Command(binary)
				cmd.Stdout = full
				if err := cmd.Run(); err == nil {
					t.Fatal("program succeeded despite failed stdout flush")
				} else if _, ok := err.(*exec.ExitError); !ok {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestCOutputProtectsExistingFiles(t *testing.T) {
	for _, kind := range []string{"handwritten", "symlink", "regenerate"} {
		t.Run(kind, func(t *testing.T) {
			app := filepath.Join(t.TempDir(), "app")
			write := func(path, data string) {
				if err := os.WriteFile(path, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write(app+".tup", "main = fx() _ { debug(42) }\n")
			var stderr bytes.Buffer
			compile := func() int { return run([]string{"-prolog", "../lib/coremin", app}, &stderr) }
			out := app + ".c"
			if kind == "regenerate" {
				if compile() != 0 {
					t.Fatal(stderr.String())
				}
				write(app+".tup", "main = fx() _ { debug(43) }\n")
				if compile() != 0 {
					t.Fatal(stderr.String())
				}
				data, err := os.ReadFile(out)
				if err != nil || !bytes.Contains(data, []byte("INT64_C(43)")) {
					t.Fatalf("regenerate: %s %v", data, err)
				}
				return
			}
			if kind == "symlink" {
				target := app + ".other"
				if err := os.Symlink(target, out); err != nil {
					t.Skip(err)
				}
				out = target
			}
			write(out, "/* handwritten */\n")
			code := compile()
			data, err := os.ReadFile(out)
			if code != 1 || !strings.Contains(stderr.String(), "refusing") || err != nil || string(data) != "/* handwritten */\n" {
				t.Fatalf("code=%d stderr=%s preserved=%v err=%v", code, stderr.String(), string(data) == "/* handwritten */\n", err)
			}
		})
	}
}

func TestDefaultPipelineGeneratesC(t *testing.T) {
	d := t.TempDir()
	app := filepath.Join(d, "app")
	core := filepath.Join(d, "coremin")
	for name, text := range map[string]string{
		app + ".tup":  "main = fx() _ { debug(7) }",
		core + ".tup": "Int: type(internal.I64)\nNil: type()\nnil: Nil()\ndebug: fx(value: Int) Nil { nil }",
	} {
		if err := os.WriteFile(name, []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var stderr bytes.Buffer
	if code := run([]string{"-prolog", core, app}, &stderr); code != 0 {
		t.Fatalf("default pipeline failed: code=%d stderr=%s", code, stderr.String())
	}
	if _, err := os.Stat(app + ".c"); err != nil {
		t.Fatalf("default pipeline did not generate C: %v", err)
	}
}

func TestCodeGenerationRejectsIncompatibleMainResults(t *testing.T) {
	for _, result := range []string{"((), ())", "error"} {
		t.Run(result, func(t *testing.T) {
			app := filepath.Join(t.TempDir(), "app")
			if err := os.WriteFile(app+".tup", []byte("main = fx() "+result+" { debug(42) }\n"), 0600); err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			if code := run([]string{"-c", "-prolog", "../lib/coremin", app}, &stderr); code != 1 || !strings.Contains(stderr.String(), "CGEN_UNSUPPORTED: main result") {
				t.Fatalf("incompatible main result: exit=%d stderr=%s", code, stderr.String())
			}
			if _, err := os.Stat(app + ".c"); !os.IsNotExist(err) {
				t.Fatalf("unexpected C output: %v", err)
			}
		})
	}
}

func TestCodeGenerationRejectsUnsupportedDebugArgument(t *testing.T) {
	d := t.TempDir()
	app := filepath.Join(d, "app")
	core := filepath.Join(d, "coremin")
	for name, text := range map[string]string{
		app + ".tup":  `main = fx() _ { debug("not an integer") }`,
		core + ".tup": "Int: type(internal.I64)\nNil: type()\nnil: Nil()\ndebug: fx(value: Int) Nil { nil }",
	} {
		if err := os.WriteFile(name, []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var stderr bytes.Buffer
	if code := run([]string{"-c", "-prolog", core, app}, &stderr); code != 1 {
		t.Fatalf("code generation returned %d, want 1 (stderr: %s)", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), app+".tup:1:") || !strings.Contains(stderr.String(), "CGEN_UNSUPPORTED") {
		t.Fatalf("unsupported input lacks a source-located diagnostic: %s", stderr.String())
	}
	if _, err := os.Stat(app + ".c"); !os.IsNotExist(err) {
		t.Fatalf("failed code generation left output file; stat error = %v", err)
	}
}

func TestCodeGenerationRequiresI64BackedInt(t *testing.T) {
	d := t.TempDir()
	app := filepath.Join(d, "app")
	core := filepath.Join(d, "coremin")
	for name, text := range map[string]string{
		app + ".tup":  "main = fx() _ { debug(42) }",
		core + ".tup": "Int: type(internal.I32)\nNil: type()\nnil: Nil()\ndebug: fx(value: Int) Nil { nil }",
	} {
		if err := os.WriteFile(name, []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var stderr bytes.Buffer
	if code := run([]string{"-c", "-prolog", core, app}, &stderr); code != 1 {
		t.Fatalf("code generation returned %d, want 1 (stderr: %s)", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "CGEN_UNSUPPORTED") || !strings.Contains(stderr.String(), "I64") {
		t.Fatalf("non-I64 Int did not receive a useful diagnostic: %s", stderr.String())
	}
	if _, err := os.Stat(app + ".c"); !os.IsNotExist(err) {
		t.Fatalf("failed code generation left output file; stat error = %v", err)
	}
}

func TestCodeGenerationRejectsUnemittedPrimaryDeclarations(t *testing.T) {
	d := t.TempDir()
	app := filepath.Join(d, "app")
	core := filepath.Join(d, "coremin")
	for name, text := range map[string]string{
		app + ".tup":  "helper = fn() _ { nil }\nmain = fx() _ { debug(42) }",
		core + ".tup": "Int: type(internal.I64)\nNil: type()\nnil: Nil()\ndebug: fx(value: Int) Nil { nil }",
	} {
		if err := os.WriteFile(name, []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var stderr bytes.Buffer
	if code := run([]string{"-c", "-prolog", core, app}, &stderr); code != 1 {
		t.Fatalf("code generation returned %d, want 1 (stderr: %s)", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), app+".tup:2:") || !strings.Contains(stderr.String(), "CGEN_UNSUPPORTED") {
		t.Fatalf("unemitted declaration lacks a source-located diagnostic: %s", stderr.String())
	}
	if _, err := os.Stat(app + ".c"); !os.IsNotExist(err) {
		t.Fatalf("failed code generation left output file; stat error = %v", err)
	}
}

func TestCodeGenerationRejectsDebugWithNonNilResult(t *testing.T) {
	d := t.TempDir()
	app := filepath.Join(d, "app")
	core := filepath.Join(d, "coremin")
	for name, text := range map[string]string{
		app + ".tup":  "main = fx() _ { debug(42) }",
		core + ".tup": "Int: type(internal.I64)\nNil: type()\nnil: Nil()\ndebug: fx(value: Int) Int { value }",
	} {
		if err := os.WriteFile(name, []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var stderr bytes.Buffer
	if code := run([]string{"-c", "-prolog", core, app}, &stderr); code != 1 {
		t.Fatalf("code generation returned %d, want 1 (stderr: %s)", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "CGEN_UNSUPPORTED") || !strings.Contains(stderr.String(), "Nil") {
		t.Fatalf("debug with a non-Nil result did not receive a useful diagnostic: %s", stderr.String())
	}
	if _, err := os.Stat(app + ".c"); !os.IsNotExist(err) {
		t.Fatalf("failed code generation left output file; stat error = %v", err)
	}
}

func TestCodeGenerationRejectsIntegerOutsideI64(t *testing.T) {
	d := t.TempDir()
	app := filepath.Join(d, "app")
	core := filepath.Join(d, "coremin")
	for name, text := range map[string]string{
		app + ".tup":  "main = fx() _ { debug(9223372036854775808) }",
		core + ".tup": "Int: type(internal.I64)\nNil: type()\nnil: Nil()\ndebug: fx(value: Int) Nil { nil }",
	} {
		if err := os.WriteFile(name, []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var stderr bytes.Buffer
	if code := run([]string{"-c", "-prolog", core, app}, &stderr); code != 1 {
		t.Fatalf("code generation returned %d, want 1 (stderr: %s)", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "CGEN_UNSUPPORTED") || !strings.Contains(stderr.String(), "does not fit Int") {
		t.Fatalf("out-of-range integer did not receive a useful diagnostic: %s", stderr.String())
	}
	if _, err := os.Stat(app + ".c"); !os.IsNotExist(err) {
		t.Fatalf("failed code generation left output file; stat error = %v", err)
	}

	if err := os.WriteFile(app+".tup", []byte("main = fx() _ { debug(-9223372036854775809) }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	if code := run([]string{"-c", "-prolog", core, app}, &stderr); code != 1 {
		t.Fatalf("code generation returned %d for I64 underflow, want 1 (stderr: %s)", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "CGEN_UNSUPPORTED") || !strings.Contains(stderr.String(), "does not fit Int") {
		t.Fatalf("I64 underflow did not receive a useful diagnostic: %s", stderr.String())
	}
	if _, err := os.Stat(app + ".c"); !os.IsNotExist(err) {
		t.Fatalf("failed code generation left output file; stat error = %v", err)
	}
}
