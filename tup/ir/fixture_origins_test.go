package ir

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type fixtureOrigin struct {
	Module string `json:"module"`
	Name   string `json:"name"`
	Path   string `json:"path"`
	Text   string `json:"text"`
}

func (origin *fixtureOrigin) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	token, err := dec.Token()
	if err != nil {
		return err
	}
	if token != json.Delim('{') {
		return fmt.Errorf("origin expectation must be an object")
	}
	seen := map[string]bool{}
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return err
		}
		key := strings.ToLower(token.(string))
		if seen[key] {
			return fmt.Errorf("duplicate origin metadata key %q", key)
		}
		seen[key] = true
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return err
		}
	}
	if _, err := dec.Token(); err != nil {
		return err
	}
	type plainOrigin fixtureOrigin
	strict := json.NewDecoder(bytes.NewReader(data))
	strict.DisallowUnknownFields()
	return strict.Decode((*plainOrigin)(origin))
}

func checkFixtureOrigins(dir string, program IndexedProgram, dump string) error {
	data, err := os.ReadFile(filepath.Join(dir, "expected-origins.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var expectations []fixtureOrigin
	if err := dec.Decode(&expectations); err != nil {
		return fmt.Errorf("invalid origin metadata: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fmt.Errorf("invalid origin metadata: trailing data")
	}
	if len(expectations) == 0 {
		return fmt.Errorf("invalid origin metadata: empty expectations")
	}
	seen := map[string]bool{}
	for _, expected := range expectations {
		key := expected.Module + "\x00" + expected.Name
		if expected.Module == "" || expected.Name == "" || expected.Path == "" || expected.Text == "" || seen[key] {
			return fmt.Errorf("invalid origin metadata: %+v", expected)
		}
		seen[key] = true
		var matches []Declaration
		for _, d := range program.Declarations {
			if d.Name != expected.Name {
				continue
			}
			for _, scope := range program.Scopes {
				if scope.ID == d.Scope {
					for _, module := range program.Modules {
						if module.ID == scope.Module && module.ResolutionPath() == expected.Module {
							matches = append(matches, d)
						}
					}
				}
			}
		}
		if len(matches) != 1 {
			return fmt.Errorf("origin %s.%s: found %d declarations", expected.Module, expected.Name, len(matches))
		}
		d := matches[0]
		span := d.Origin.Primary
		file, ok := program.SourceFiles.Find(span.File)
		if !ok || file.Path != expected.Path {
			return fmt.Errorf("origin %s.%s: wrong file %+v", expected.Module, expected.Name, file)
		}
		source, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file.Path)))
		if err != nil {
			return fmt.Errorf("origin source: %w", err)
		}
		if span.Start > span.End || uint64(span.End) > uint64(len(source)) || string(source[span.Start:span.End]) != expected.Text {
			return fmt.Errorf("origin %s.%s: invalid span %+v or source bytes", expected.Module, expected.Name, span)
		}
		want := fmt.Sprintf("declaration_origin_file=%d declaration_origin_path=%q declaration_origin_start=%d declaration_origin_end=%d", span.File, expected.Path, span.Start, span.End)
		prefix := fmt.Sprintf("  %d scope=", d.ID)
		inDeclarations := false
		found := false
		for _, line := range strings.Split(dump, "\n") {
			if line == "declarations:" {
				inDeclarations = true
				continue
			}
			if inDeclarations && !strings.HasPrefix(line, "  ") {
				break
			}
			if inDeclarations && strings.HasPrefix(line, prefix) && (strings.HasSuffix(line, " "+want) || strings.Contains(line, " "+want+" ")) {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("origin %s.%s: declaration %d dump line missing %s", expected.Module, expected.Name, d.ID, want)
		}
	}
	return nil
}
