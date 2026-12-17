// Package compiler connects module discovery, parsing and semantic analysis.
package compiler

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rowland/tuppence/lib"
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/ir"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

// DefaultProlog is a virtual module identity, distinct from absolute disk paths.
const DefaultProlog = "builtin/core"

// Graph uses resolved module paths, not local names or provisional IR IDs.
type Graph struct {
	target       ir.CompilationTarget
	Modules      map[string]*ast.Module
	Dependencies map[string][]string
	Order        []string // dependency-first, once per module
}

type loader struct {
	*Graph
	dirs  map[string]map[string][]string
	stack []string
}

// Load parses the reachable files without collecting any semantic declarations.
func Load(target ir.CompilationTarget) (*Graph, error) {
	if !target.Valid() || !path.IsAbs(target.PrimaryPath) {
		return nil, fmt.Errorf("invalid compilation target: %q", target.PrimaryPath)
	}
	g := &Graph{target: target, Modules: make(map[string]*ast.Module), Dependencies: make(map[string][]string)}
	l := loader{Graph: g, dirs: make(map[string]map[string][]string)}
	// Bootstrap the prolog and its dependencies without implicit self-edges.
	for _, p := range target.PrologPaths {
		if p == DefaultProlog {
			if g.Modules[p] != nil {
				continue
			}
			mod := ast.NewModule(path.Base(p))
			entries, err := lib.Core.ReadDir(".")
			if err != nil {
				return nil, err
			}
			for _, entry := range entries {
				file, ok := ir.ParseModuleFileName(entry.Name())
				if !ok || file.ModuleName != mod.Name || !file.Matches(target.OS, target.Architecture) {
					continue
				}
				contents, err := lib.Core.ReadFile(entry.Name())
				if err != nil {
					return nil, err
				}
				src := source.NewSource(contents, path.Join(path.Dir(p), entry.Name()))
				mod.AddSource(src)
				if _, err := parse.Module(src, mod); err != nil {
					return nil, fmt.Errorf("%s: %w", src.Filename, err)
				}
			}
			if len(mod.Sources) == 0 {
				return nil, fmt.Errorf("embedded core has no matching files")
			}
			if len(ir.ImportPaths(mod)) != 0 {
				return nil, fmt.Errorf("embedded prolog must be self-contained")
			}
			g.Modules[p] = mod
			g.Order = append(g.Order, p)
			continue
		}
		if err := l.visit(p); err != nil {
			return nil, err
		}
	}
	bootstrap := len(g.Order)
	if err := l.visit(target.PrimaryPath); err != nil {
		return nil, err
	}
	for _, name := range g.Order[bootstrap:] {
		if slices.Contains(target.PrologExclusions, name) {
			continue
		}
		for _, p := range target.PrologPaths {
			if !slices.Contains(g.Dependencies[name], p) {
				g.Dependencies[name] = append(g.Dependencies[name], p)
			}
		}
	}
	return g, nil
}

func (l *loader) files(name string) ([]string, error) {
	dir := path.Dir(name)
	// The compiler owns .tup directories; even explicit imports and search
	// roots must not make a previous build part of the source inventory.
	if slices.Contains(strings.Split(filepath.ToSlash(name), "/"), ".tup") {
		return nil, nil
	}
	if _, ok := l.dirs[dir]; !ok {
		entries, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		groups := make(map[string][]string)
		for _, entry := range entries {
			file, ok := ir.ParseModuleFileName(entry.Name())
			if !ok || entry.IsDir() || !file.Matches(l.target.OS, l.target.Architecture) {
				continue
			}
			groups[file.ModuleName] = append(groups[file.ModuleName], path.Join(dir, entry.Name()))
		}
		l.dirs[dir] = groups
	}
	return l.dirs[dir][path.Base(name)], nil
}

func (l *loader) resolve(from, request string) (string, error) {
	for _, candidate := range l.target.ModuleRoots.Candidates(from, request) {
		files, err := l.files(candidate)
		if err != nil {
			return "", err
		}
		if len(files) > 0 {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("module %q not found", request)
}

func (l *loader) visit(name string) error {
	if i := slices.Index(l.stack, name); i >= 0 {
		return fmt.Errorf("module cycle: %s -> %s", strings.Join(l.stack[i:], " -> "), name)
	}
	if l.Modules[name] != nil {
		return nil
	}
	files, err := l.files(name)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("module %q not found", name)
	}
	mod := ast.NewModule(path.Base(name))
	for _, file := range files {
		contents, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		src := source.NewSource(contents, file)
		mod.AddSource(src)
		if _, err := parse.Module(src, mod); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
	}
	l.stack = append(l.stack, name)
	for _, lit := range ir.ImportPaths(mod) {
		dep, err := l.resolve(name, lit.StringValue)
		if err == nil {
			err = l.visit(dep)
		}
		if err != nil {
			line, col := lit.Source.Position(int(lit.StartOffset))
			return fmt.Errorf("%s:%d:%d: import %q: %w", lit.Source.Filename, line+1, col+1, lit.StringValue, err)
		}
		if !slices.Contains(l.Dependencies[name], dep) {
			l.Dependencies[name] = append(l.Dependencies[name], dep)
		}
	}
	l.stack = l.stack[:len(l.stack)-1]
	l.Modules[name] = mod
	l.Order = append(l.Order, name)
	return nil
}
