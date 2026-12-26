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
	return loadCheckedMain(t, "main = fx() _ { debug(42) }")
}

func loadCheckedMain(t *testing.T, src string) (ir.IndexedProgram, *ast.Module) {
	t.Helper()
	d := t.TempDir()
	app := filepath.Join(d, "app")
	core := filepath.Join(d, "core")
	for path, text := range map[string]string{
		app + ".tup":  src,
		core + ".tup": "Int: type(internal.I64)\nNil: type()\nnil: Nil()\ndebug: fx(value: Int) Nil { internal.print_i64_line(value.0) }",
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

func TestMainSequenceRejectsChangedStatements(t *testing.T) {
	p, module := loadCheckedMain(t, "main = fx() _ {\n debug(1)\n debug(2)\n debug(3)\n}")
	body := module.TopLevelItems[0].(*ast.FunctionDeclaration).Body.Body
	a, b := body.Statements[0], body.Statements[1]
	for _, bad := range [][]ast.Statement{{b, a}, {a, a}, {b}, nil} {
		body.Statements = bad
		if entry, err := compiler.LowerPrimaryMain(p, module); err == nil || len(entry.Steps) != 0 {
			t.Fatalf("accepted changed sequence: %+v %v", entry, err)
		}
	}
}

func TestMainSequenceRejectsUnsupportedMiddle(t *testing.T) {
	for _, middle := range []string{`debug("stop")`, "x = 7", "debug(9223372036854775808)"} {
		app := filepath.Join(t.TempDir(), "app")
		src := "main = fx() _ {\n debug(1)\n " + middle + "\n debug(3)\n}\n"
		if err := os.WriteFile(app+".tup", []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
		var stderr bytes.Buffer
		want := "CGEN_UNSUPPORTED"
		if middle == "x = 7" {
			want = "app.tup:3:2: error[BODY_UNUSED_BINDING]"
		}
		if code := run([]string{"-c", app}, &stderr); code != 1 || !strings.Contains(stderr.String(), "app.tup:3:") || !strings.Contains(stderr.String(), want) {
			t.Fatalf("%s: %d %s", middle, code, stderr.String())
		}
		if _, err := os.Stat(stagedC(app)); !os.IsNotExist(err) {
			t.Fatal("published partial C")
		}
	}
}

func TestLowerPrimaryMainOperation(t *testing.T) {
	program, module := loadCheckedCodegenFixture(t)
	entry, err := compiler.LowerPrimaryMain(program, module)
	if err != nil || len(entry.Steps) != 1 || entry.Steps[0].Operation != ir.PrintI64Line || entry.Steps[0].Value != 42 {
		t.Fatalf("lowered entry: %+v, %v", entry, err)
	}
	// The bootstrap adaptation must not replace the checked literal with a typed operand.
	for _, call := range program.Calls {
		if call.Name == "debug" {
			if len(call.Arguments) != 1 || call.Arguments[0].IntegerLiteral == nil || call.Arguments[0].Type.Valid() {
				t.Fatal("lowering changed checked argument")
			}
			return
		}
	}
	t.Fatal("missing checked call")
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
	if _, err := compiler.LowerPrimaryMain(program, &staleModule); err == nil || !strings.Contains(err.Error(), "CGEN_UNSUPPORTED") {
		t.Fatalf("mismatched AST main was not rejected: err=%v", err)
	}
}

func TestMainUnusedSecondBinding(t *testing.T) {
	src, err := os.ReadFile("compiler/testdata/prolog/local_unused.tup")
	if err != nil {
		t.Fatal(err)
	}
	checkUnusedMainBinding(t, src, "3:5")
}

func checkUnusedMainBinding(t *testing.T, src []byte, location string) {
	t.Helper()
	app := filepath.Join(t.TempDir(), "app")
	if err := os.WriteFile(app+".tup", src, 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	want := app + ".tup:" + location + ": error[BODY_UNUSED_BINDING]: "
	if code := run([]string{"-t", app}, &out); code != 1 || !strings.HasPrefix(out.String(), want) || strings.Count(out.String(), "\n") != 1 {
		t.Fatal(code, out.String())
	}
}

func TestMainLocalIntegerChecks(t *testing.T) {
	p, m := loadCheckedMain(t, "main = fx() _ {\n x = 42\n debug(1)\n debug(x)\n}")
	e, err := compiler.LowerPrimaryMain(p, m)
	if err != nil || len(e.Steps) != 2 || e.Steps[0].Value != 1 || e.Steps[1].Value != 42 {
		t.Fatal(e, err)
	}
	body := m.TopLevelItems[0].(*ast.FunctionDeclaration).Body.Body
	bind := body.Statements[0].(*ast.Assignment)
	bind.Mut = true
	if _, err := compiler.LowerPrimaryMain(p, m); err == nil {
		t.Fatal("accepted mutable binding")
	}
	bind.Mut = false
	lit := bind.Right.(*ast.IntegerLiteral)
	lit.Value = "43"
	copy(lit.Source.Contents[lit.StartOffset:], lit.Value)
	if _, err := compiler.LowerPrimaryMain(p, m); err == nil {
		t.Fatal("accepted changed initializer")
	}
	checkUnusedMainBinding(t, []byte("main = fx() _ {\n x = 42\n debug(1)\n}"), "2:2")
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
	if _, err := compiler.LowerPrimaryMain(program, module); err == nil || !strings.Contains(err.Error(), "CGEN_UNSUPPORTED") {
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
			if _, err := compiler.LowerPrimaryMain(program, module); err == nil || !strings.Contains(err.Error(), "CGEN_UNSUPPORTED") {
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
	if _, err := compiler.LowerPrimaryMain(program, module); err != nil {
		t.Fatalf("relative AST source path did not match indexed source: %v", err)
	}
}

func TestCodeGenerationOnlyRunsPrimaryMainAndPrintsInteger(t *testing.T) {
	d := t.TempDir()
	app := filepath.Join(d, "app")
	core := filepath.Join(d, "core")
	for name, text := range map[string]string{
		app + ".tup":  "main = fx() _ { debug(42) }",
		core + ".tup": "Int: type(internal.I64)\nNil: type()\nnil: Nil()\ndebug: fx(value: Int) Nil { internal.print_i64_line(value.0) }",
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

	cPath := stagedC(app)
	cSource, err := os.ReadFile(cPath)
	if err != nil {
		t.Fatalf("read generated C: %v", err)
	}
	if !strings.Contains(string(cSource), "tu_user_main();") || !strings.Contains(string(cSource), "tu_print_i64_line(INT64_C(42));") {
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

func TestCodeGenerationRejectsIncompatibleMainResults(t *testing.T) {
	for _, result := range []string{"((), ())", "error"} {
		t.Run(result, func(t *testing.T) {
			app := filepath.Join(t.TempDir(), "app")
			if err := os.WriteFile(app+".tup", []byte("main = fx() "+result+" { debug(42) }\n"), 0600); err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			if code := run([]string{"-c", app}, &stderr); code != 1 || !strings.Contains(stderr.String(), "CGEN_UNSUPPORTED: main result") {
				t.Fatalf("incompatible main result: exit=%d stderr=%s", code, stderr.String())
			}
			if _, err := os.Stat(stagedC(app)); !os.IsNotExist(err) {
				t.Fatalf("unexpected C output: %v", err)
			}
		})
	}
}

func TestCodeGenerationRejectsUnsupportedDebugArgument(t *testing.T) {
	d := t.TempDir()
	app := filepath.Join(d, "app")
	core := filepath.Join(d, "core")
	for name, text := range map[string]string{
		app + ".tup":  `main = fx() _ { debug("not an integer") }`,
		core + ".tup": "Int: type(internal.I64)\nNil: type()\nnil: Nil()\ndebug: fx(value: Int) Nil { internal.print_i64_line(value.0) }",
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
	if _, err := os.Stat(stagedC(app)); !os.IsNotExist(err) {
		t.Fatalf("failed code generation left output file; stat error = %v", err)
	}
}

func TestCodeGenerationRequiresI64BackedInt(t *testing.T) {
	d := t.TempDir()
	app := filepath.Join(d, "app")
	core := filepath.Join(d, "core")
	for name, text := range map[string]string{
		app + ".tup":  "main = fx() _ { debug(42) }",
		core + ".tup": "Int: type(internal.I32)\nNil: type()\nnil: Nil()\ndebug: fx(value: Int) Nil { internal.print_i64_line(value.0) }",
	} {
		if err := os.WriteFile(name, []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var stderr bytes.Buffer
	if code := run([]string{"-c", "-prolog", core, app}, &stderr); code != 1 {
		t.Fatalf("code generation returned %d, want 1 (stderr: %s)", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "INVALID_INTRINSIC") || !strings.Contains(stderr.String(), "I64") {
		t.Fatalf("non-I64 Int did not receive a useful diagnostic: %s", stderr.String())
	}
	if _, err := os.Stat(stagedC(app)); !os.IsNotExist(err) {
		t.Fatalf("failed code generation left output file; stat error = %v", err)
	}
}

func TestCodeGenerationRejectsUnemittedPrimaryDeclarations(t *testing.T) {
	d := t.TempDir()
	app := filepath.Join(d, "app")
	core := filepath.Join(d, "core")
	for name, text := range map[string]string{
		app + ".tup":  "helper = fn() _ { nil }\nmain = fx() _ { debug(42) }",
		core + ".tup": "Int: type(internal.I64)\nNil: type()\nnil: Nil()\ndebug: fx(value: Int) Nil { internal.print_i64_line(value.0) }",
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
	if _, err := os.Stat(stagedC(app)); !os.IsNotExist(err) {
		t.Fatalf("failed code generation left output file; stat error = %v", err)
	}
}

func TestCodeGenerationRejectsDebugWithNonNilResult(t *testing.T) {
	d := t.TempDir()
	app := filepath.Join(d, "app")
	core := filepath.Join(d, "core")
	for name, text := range map[string]string{
		app + ".tup":  "main = fx() _ { debug(42) }",
		core + ".tup": "Int: type(internal.I64)\nNil: type()\nnil: Nil()\ndebug: fx(value: Int) Int { internal.print_i64_line(value.0) }",
	} {
		if err := os.WriteFile(name, []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var stderr bytes.Buffer
	if code := run([]string{"-c", "-prolog", core, app}, &stderr); code != 1 {
		t.Fatalf("code generation returned %d, want 1 (stderr: %s)", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "INVALID_INTRINSIC") || !strings.Contains(stderr.String(), "empty tuple") {
		t.Fatalf("debug with a non-Nil result did not receive a useful diagnostic: %s", stderr.String())
	}
	if _, err := os.Stat(stagedC(app)); !os.IsNotExist(err) {
		t.Fatalf("failed code generation left output file; stat error = %v", err)
	}
}

func TestCodeGenerationRejectsIntegerOutsideI64(t *testing.T) {
	d := t.TempDir()
	app := filepath.Join(d, "app")
	core := filepath.Join(d, "core")
	for name, text := range map[string]string{
		app + ".tup":  "main = fx() _ { debug(9223372036854775808) }",
		core + ".tup": "Int: type(internal.I64)\nNil: type()\nnil: Nil()\ndebug: fx(value: Int) Nil { internal.print_i64_line(value.0) }",
	} {
		if err := os.WriteFile(name, []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var stderr bytes.Buffer
	if code := run([]string{"-c", "-prolog", core, app}, &stderr); code != 1 {
		t.Fatalf("code generation returned %d, want 1 (stderr: %s)", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "CGEN_UNSUPPORTED") || !strings.Contains(stderr.String(), "does not fit internal.I64") {
		t.Fatalf("out-of-range integer did not receive a useful diagnostic: %s", stderr.String())
	}
	if _, err := os.Stat(stagedC(app)); !os.IsNotExist(err) {
		t.Fatalf("failed code generation left output file; stat error = %v", err)
	}

	if err := os.WriteFile(app+".tup", []byte("main = fx() _ { debug(-9223372036854775809) }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	if code := run([]string{"-c", "-prolog", core, app}, &stderr); code != 1 {
		t.Fatalf("code generation returned %d for I64 underflow, want 1 (stderr: %s)", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "CGEN_UNSUPPORTED") || !strings.Contains(stderr.String(), "does not fit internal.I64") {
		t.Fatalf("I64 underflow did not receive a useful diagnostic: %s", stderr.String())
	}
	if _, err := os.Stat(stagedC(app)); !os.IsNotExist(err) {
		t.Fatalf("failed code generation left output file; stat error = %v", err)
	}
}
func TestDefaultPrologSelection(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for name, source := range map[string]string{
		"hello": "main = fx() _ { debug(42) }",
		"core":  "@",
		"other": "Other: type()",
	} {
		if err := os.WriteFile(name+".tup", []byte(source+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		flags []string
		want  int
	}{
		{[]string{"-no-prolog", "hello"}, 1},
		{[]string{"-prolog", "other"}, 1},
		{[]string{"-prolog", "missing"}, 1},
		{[]string{"-no-prolog", "other"}, 0},
		{nil, 0},
	} {
		var stderr bytes.Buffer
		args := append([]string{"-c"}, tc.flags...)
		if code := run(append(args, "hello"), &stderr); code != tc.want {
			t.Errorf("%v: got %d, want %d: %s", args, code, tc.want, stderr.String())
		}
		if tc.want == 1 {
			if _, err := os.Stat(stagedC("hello")); !os.IsNotExist(err) {
				t.Fatal("failed build wrote C")
			}
		}
	}
}

// A normal Nil-returning helper is executable, but its name grants no I/O.
func TestEntrySameSpellingWithoutIntrinsic(t *testing.T) {
	d := t.TempDir()
	app, provider, exe := filepath.Join(d, "app"), filepath.Join(d, "provider"), filepath.Join(d, "program")
	for path, text := range map[string]string{app: `main = fx() _ { debug(-17) }`, provider: `Int: type(internal.I64)
Nil: type()
nil: Nil()
debug: fx(value: Int) Nil { nil }`} {
		if err := os.WriteFile(path+".tup", []byte(text+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if code := run([]string{"-c", "-prolog", provider, app}, &out); code != 0 {
		t.Fatal(out.String())
	}
	src, err := os.ReadFile(stagedC(app))
	if err != nil || strings.Contains(string(src), "tu_print_i64_line(-INT64_C(17))") {
		t.Fatalf("unexpected intrinsic: %s %v", src, err)
	}
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip(err)
	}
	if code := run([]string{"-o", exe, "-prolog", provider, app}, &out); code != 0 {
		t.Fatal(out.String())
	}
	if got, err := exec.Command(exe).CombinedOutput(); err != nil || len(got) != 0 {
		t.Fatalf("expected silent success, got %q %v", got, err)
	}
}

func TestEntryUsesIntrinsicOwner(t *testing.T) {
	const core = "Word: type(internal.I64)\nDone: type()\ndone: Done()\n"
	for _, tc := range []struct {
		name, callee, provider string
		ok                     bool
	}{
		{"renamed", "say", core + `say: fx(n: Word) Done { internal.print_i64_line(n.0) }`, true},
		{"unsigned overload excluded by sign", "say", core + `Byte: type(internal.U8)
say[Done, Byte]: fx(n: Byte) Done { done }
say[Done, Word]: fx(n: Word) Done { internal.print_i64_line(n.0) }`, true},
		{"selected overload is a stub", "say", core + `Byte: type(internal.U8)
say[Done, Byte]: fx(n: Byte) Done { done }
say[Done, Word]: fx(n: Word) Done { done }`, false},

		{"different owner", "debug", core + "say: fx(n: Word) Done { internal.print_i64_line(n.0) }\ndebug: fx(n: Word) Done { done }", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := t.TempDir()
			app, provider := filepath.Join(d, "app"), filepath.Join(d, "provider")
			for path, src := range map[string]string{app: "main = fx() _ { " + tc.callee + "(-17) }", provider: tc.provider} {
				if err := os.WriteFile(path+".tup", []byte(src+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var out bytes.Buffer
			code := run([]string{"-c", "-prolog", provider, app}, &out)
			source, err := os.ReadFile(stagedC(app))
			if tc.ok {
				if code != 0 || err != nil || !strings.Contains(string(source), "tu_print_i64_line(-INT64_C(17))") {
					t.Fatalf("%d %s %v", code, out.String(), err)
				}
			} else if code != 1 || !strings.Contains(out.String(), "CGEN_UNSUPPORTED") || !os.IsNotExist(err) {
				t.Fatalf("%d %s %v", code, out.String(), err)
			}
		})
	}
}
