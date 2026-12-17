package ir

import "strings"

// CompilationTarget combines target-specific file selection with module lookup.
type CompilationTarget struct {
	OS               string
	Architecture     string
	ModuleRoots      ModuleResolutionConfig
	PrologPaths      []string
	PrologExclusions []string // Resolved module paths that must compile without the prolog.
	PrimaryPath      string
}

// Valid reports whether the target has the information required for loading.
func (t CompilationTarget) Valid() bool {
	if strings.TrimSpace(t.OS) == "" || strings.TrimSpace(t.Architecture) == "" || !t.ModuleRoots.Valid() {
		return false
	}
	seen := make(map[string]struct{}, len(t.PrologExclusions))
	for _, excluded := range t.PrologExclusions {
		if strings.TrimSpace(excluded) == "" {
			return false
		}
		if _, exists := seen[excluded]; exists {
			return false
		}
		seen[excluded] = struct{}{}
	}
	return true
}

// BuildModuleIndexForTarget builds the shared source/module index for a target.
func BuildModuleIndexForTarget(filenames []string, target CompilationTarget) (SourceFileTable, ModuleTable, []string) {
	if !target.Valid() {
		return nil, nil, append([]string(nil), filenames...)
	}
	return BuildModuleIndex(filenames, target.OS, target.Architecture)
}
