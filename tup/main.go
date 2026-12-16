package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"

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
	syntaxOnly := flags.Bool("syntax-check-only", false, "stop after loading and parsing dependencies")
	typeOnly := flags.Bool("type-check-only", false, "stop after current semantic checks (partial coverage)")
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
	flags.Func("prolog", "index a core module by path (no automatic aliases yet)", func(arg string) error {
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
	if *syntaxOnly && *typeOnly {
		fmt.Fprintln(stderr, "-syntax-check-only and -type-check-only are mutually exclusive")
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
	// Future stages consume program and graph.Order here.
	return 0
}
