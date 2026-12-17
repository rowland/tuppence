//go:build !unix

package main

import (
	"fmt"
	"os"
)

// Go 1.24 has no Root.Rename. On these hosts remove the old entry and
// exclusively create its replacement, never truncating a linked target.
func writeGeneratedC(base string, dirs []string, name, source string) error {
	dir, err := os.OpenRoot(base)
	if err != nil {
		return err
	}
	defer func() { dir.Close() }()
	for _, part := range dirs {
		if err := dir.Mkdir(part, 0700); err != nil && !os.IsExist(err) {
			return err
		}
		info, err := dir.Lstat(part)
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing non-directory %s", part)
		}
		child, err := dir.OpenRoot(part)
		if err != nil {
			return err
		}
		dir.Close()
		dir = child
	}
	if info, err := dir.Lstat(name); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("refusing to replace non-regular file")
		}
		if err := dir.Remove(name); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	out, err := dir.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, writeErr := out.WriteString(source)
	closeErr := out.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}
