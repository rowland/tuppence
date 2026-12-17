package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/rowland/tuppence/tup/cgen"
	"github.com/rowland/tuppence/tup/compiler"
	"github.com/rowland/tuppence/tup/ir"
)

func main() { os.Exit(run(os.Args[1:], os.Stderr)) }

func modulePath(arg string) (string, error) {
	name := filepath.Base(arg)
	if f, ok := ir.ParseModuleFileName(name + ".tup"); !ok || f.ModuleName != name {
		return "", fmt.Errorf("expected a module name without a file suffix, got %q", arg)
	}
	return filepath.Abs(arg)
}

func run(args []string, stderr io.Writer) int {
	flags := flag.NewFlagSet("tup", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprintln(stderr, "usage: tup [options] <module>"); flags.PrintDefaults() }
	syntaxOnly := flags.Bool("s", false, "stop after loading and parsing dependencies")
	flags.BoolVar(syntaxOnly, "syntax-check-only", false, "alias for -s")
	typeOnly := flags.Bool("t", false, "stop after current semantic checks (partial coverage)")
	flags.BoolVar(typeOnly, "type-check-only", false, "alias for -t")
	codegenOnly := flags.Bool("c", false, "generate C source and stop (writes .tup/build/<module>/<module>.c)")
	var destination string
	flags.Func("o", "write executable to a file or existing directory", func(path string) error {
		if path == "" {
			return fmt.Errorf("empty executable path")
		}
		destination = path
		return nil
	})
	target := ir.CompilationTarget{OS: runtime.GOOS, Architecture: runtime.GOARCH}
	flags.Func("I", "add a module search directory (repeatable)", func(arg string) error {
		dir, err := filepath.Abs(arg)
		if err != nil {
			return err
		}
		if !slices.Contains(target.ModuleRoots.SearchPaths, dir) {
			target.ModuleRoots.SearchPaths = append(target.ModuleRoots.SearchPaths, dir)
		}
		return nil
	})
	flags.Func("prolog", "replace the embedded integer prolog with explicit core module(s) (repeatable)", func(arg string) error {
		p, err := modulePath(arg)
		if err != nil {
			return err
		}
		if !slices.Contains(target.PrologPaths, p) {
			target.PrologPaths = append(target.PrologPaths, p)
		}
		return nil
	})
	flags.Func("no-prolog", "compile this module path without the core prolog", func(arg string) error {
		p, err := modulePath(arg)
		if err != nil {
			return err
		}
		if !slices.Contains(target.PrologExclusions, p) {
			target.PrologExclusions = append(target.PrologExclusions, p)
		}
		return nil
	})
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if (*syntaxOnly && *typeOnly) || (*syntaxOnly && *codegenOnly) || (*typeOnly && *codegenOnly) {
		fmt.Fprintln(stderr, "-s/-syntax-check-only, -t/-type-check-only, and -c are mutually exclusive")
		return 2
	}
	if destination != "" && (*syntaxOnly || *typeOnly || *codegenOnly) {
		fmt.Fprintln(stderr, "-o requires a native build; cannot combine with -s, -t or -c")
		return 2
	}
	if flags.NArg() != 1 {
		flags.Usage()
		return 2
	}
	primary, err := modulePath(flags.Arg(0))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if len(target.PrologPaths) == 0 {
		target.PrologPaths = []string{compiler.DefaultProlog}
		target.PrologExclusions = append(target.PrologExclusions, compiler.DefaultProlog)
	}
	target.PrimaryPath = primary
	target.ModuleRoots.ProgramRoot = filepath.Dir(primary)
	graph, err := compiler.Load(target)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if *syntaxOnly {
		return 0
	}
	program, report, err := graph.Check()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	failed := false
	for i, d := range report.Diagnostics {
		fmt.Fprintln(stderr, report.Formatted[i])
		if d.Severity == ir.SeverityError {
			failed = true
		}
	}
	if failed {
		return 1
	}
	if !program.Valid() {
		fmt.Fprintln(stderr, "internal error: invalid semantic snapshot")
		return 1
	}
	if *typeOnly {
		return 0
	}
	entry, err := compiler.LowerPrimaryMain(program, graph.Modules[primary])
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	cSource, err := cgen.EmitPrimaryMain(entry)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	name := filepath.Base(primary)
	dirs := []string{".tup", "build", name}
	output := filepath.Join(filepath.Dir(primary), filepath.Join(dirs...), name+".c")
	if err := writeGeneratedC(filepath.Dir(primary), dirs, name+".c", cSource); err != nil {
		fmt.Fprintf(stderr, "%s: write generated C: %v\n", output, err)
		return 1
	}
	if *codegenOnly {
		return 0
	}
	if err := buildNative(name, destination, cSource, stderr); err != nil {
		fmt.Fprintf(stderr, "native build: %v\n", err)
		return 1
	}
	return 0
}
