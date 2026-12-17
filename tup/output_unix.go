//go:build unix

package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// The primary directory is the anchor. Open each compiler-owned component
// relative to its parent, never following links or reopening a checked path.
func writeGeneratedC(base string, dirs []string, name, source string) error {
	const flags = unix.O_DIRECTORY | unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW
	dir, err := unix.Open(base, flags, 0)
	if err != nil {
		return err
	}
	defer func() { unix.Close(dir) }()
	for _, part := range dirs {
		if err := unix.Mkdirat(dir, part, 0700); err != nil && !errors.Is(err, unix.EEXIST) {
			return err
		}
		child, err := unix.Openat(dir, part, flags, 0)
		if err != nil {
			return fmt.Errorf("open directory %s: %w", part, err)
		}
		unix.Close(dir)
		dir = child
	}
	tmp := ".tmp-" + rand.Text()
	fd, err := unix.Openat(dir, tmp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	defer unix.Unlinkat(dir, tmp, 0)
	f := os.NewFile(uintptr(fd), tmp)
	_, writeErr := f.WriteString(source)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	// Rename replaces a directory entry, not the contents of its target.
	var st unix.Stat_t
	err = unix.Fstatat(dir, name, &st, unix.AT_SYMLINK_NOFOLLOW)
	if err == nil {
		if st.Mode&unix.S_IFMT != unix.S_IFREG {
			return fmt.Errorf("refusing to replace non-regular file")
		}
	} else if !errors.Is(err, unix.ENOENT) {
		return err
	}
	return unix.Renameat(dir, tmp, dir, name)
}
