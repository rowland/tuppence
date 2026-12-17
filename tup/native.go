package main

import (
	"debug/pe"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

func executablePath(name, destination string) (string, error) {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if destination == "" {
		destination = name
	} else {
		// Join and Abs clean paths lexically. Never let them erase a
		// potentially missing or linked component before validation.
		named := false
		for _, part := range strings.Split(filepath.ToSlash(destination), "/") {
			switch part {
			case "", ".":
			case "..":
				if named {
					return "", fmt.Errorf("refusing ambiguous executable path %s", destination)
				}
			default:
				named = true
			}
		}
		info, err := os.Lstat(destination)
		if err == nil && info.IsDir() {
			destination = filepath.Join(destination, name)
		} else if err != nil {
			// Only a new filename may be absent, never a directory operand.
			_, leaf := filepath.Split(destination)
			if !os.IsNotExist(err) || leaf == "" || leaf == "." || leaf == ".." {
				return "", err
			}
		}
	}
	path, err := filepath.Abs(destination)
	if err != nil {
		return "", err
	}
	if slices.Contains(strings.Split(filepath.ToSlash(path), "/"), ".tup") {
		return "", fmt.Errorf("refusing executable inside .tup: %s", path)
	}
	return path, nil
}

// Native output is outside compiler-owned staging. Never replace ordinary
// source, scripts, symlinks, or special files with an executable.
func checkExecutable(path string) error {
	for parent := filepath.Dir(path); parent != filepath.Dir(parent); parent = filepath.Dir(parent) {
		entry, err := os.Lstat(parent)
		if err != nil {
			return err
		}
		if entry.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlink in executable path %s", parent)
		}
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0111 == 0) {
		return fmt.Errorf("refusing non-executable destination %s", path)
	}
	if self, err := os.Executable(); err == nil {
		if current, err := os.Stat(self); err == nil && os.SameFile(current, info) {
			return fmt.Errorf("refusing to overwrite running compiler %s", path)
		}
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	if executableHeader(file, runtime.GOOS) {
		return nil
	}
	return fmt.Errorf("refusing to overwrite non-binary file %s", path)
}

func executableHeader(file io.ReaderAt, host string) bool {
	if host == "windows" {
		// Inspect only fixed-size headers, not arbitrary section data.
		var dos [64]byte
		if _, err := file.ReadAt(dos[:], 0); err != nil || string(dos[:2]) != "MZ" {
			return false
		}
		offset := int64(binary.LittleEndian.Uint32(dos[60:]))
		var header [26]byte // PE signature, COFF header, optional-header magic
		if _, err := file.ReadAt(header[:], offset); err != nil || string(header[:4]) != "PE\x00\x00" {
			return false
		}
		flags := binary.LittleEndian.Uint16(header[22:])
		kind := binary.LittleEndian.Uint16(header[24:])
		return flags&pe.IMAGE_FILE_EXECUTABLE_IMAGE != 0 && flags&pe.IMAGE_FILE_DLL == 0 && (kind == 0x10b || kind == 0x20b)
	}
	var magic [4]byte
	if _, err := file.ReadAt(magic[:], 0); err == nil {
		switch string(magic[:]) {
		case "\x7fELF", "\xcf\xfa\xed\xfe", "\xfe\xed\xfa\xcf", "\xce\xfa\xed\xfe", "\xfe\xed\xfa\xce":
			return true
		}

	}
	return false
}

func buildNative(name, destination, source string, stderr io.Writer) error {
	path, err := executablePath(name, destination)
	if err != nil {
		return err
	}
	if err := checkExecutable(path); err != nil {
		return err
	}
	// Link a private candidate on the destination filesystem. Publish only
	// after successful linking, leaving an earlier executable intact on failure.
	work, err := os.MkdirTemp(filepath.Dir(path), ".tup-link-")
	if err != nil {
		return err
	}
	defer os.Remove(work)
	candidate := filepath.Join(work, "program")
	if runtime.GOOS == "windows" {
		candidate += ".exe"
	}
	defer os.Remove(candidate)
	// Use exactly the C emitted by this invocation, even during concurrent
	// builds. Never reopen a potentially replaced staging file as compiler input.
	cc := exec.Command("cc", "-std=c11", "-x", "c", "-", "-o", candidate)
	cc.Stdin = strings.NewReader(source)
	cc.Stdout = stderr
	cc.Stderr = stderr
	if err := cc.Run(); err != nil {
		return fmt.Errorf("cc compile/link: %w", err)
	}
	if err := checkExecutable(path); err != nil {
		return err
	}
	return os.Rename(candidate, path)
}
