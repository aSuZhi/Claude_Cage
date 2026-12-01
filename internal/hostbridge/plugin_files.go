package hostbridge

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// OpenPluginRoot pins the plain plugin directory under its installed parent.
func OpenPluginRoot(dir string) (*os.Root, error) {
	parentDir := filepath.Dir(dir)
	info, err := os.Lstat(parentDir)
	if err != nil {
		return nil, err
	}
	if info.Mode().Type() != os.ModeDir {
		return nil, os.ErrInvalid
	}
	parent, err := os.OpenRoot(parentDir)
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	current, err := parent.Stat(".")
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, current) {
		return nil, os.ErrInvalid
	}
	base := filepath.Base(dir)
	info, err = parent.Lstat(base)
	if err != nil {
		return nil, err
	}
	if info.Mode().Type() != os.ModeDir {
		return nil, os.ErrInvalid
	}
	root, err := parent.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	current, err = root.Stat(".")
	if err != nil {
		root.Close()
		return nil, err
	}
	if !os.SameFile(info, current) {
		root.Close()
		return nil, os.ErrInvalid
	}
	return root, nil
}

func readRootFile(dir, name string, limit int64) ([]byte, error) {
	root, err := OpenPluginRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	data, _, err := ReadPluginFile(root, name, limit)
	return data, err
}

// ReadPluginFile returns bytes and permissions from the same bounded, regular file.
func ReadPluginFile(root *os.Root, name string, limit int64) ([]byte, os.FileMode, error) {
	if limit < 0 || !fs.ValidPath(name) || strings.Contains(name, "\\") {
		return nil, 0, os.ErrInvalid
	}
	var part string
	var leaf os.FileInfo
	for _, component := range strings.Split(filepath.ToSlash(name), "/") {
		part = filepath.Join(part, component)
		entry, err := root.Lstat(part)
		if err != nil {
			return nil, 0, err
		}
		if entry.Mode()&os.ModeSymlink != 0 {
			return nil, 0, os.ErrInvalid
		}
		if part == filepath.FromSlash(name) {
			if !entry.Mode().IsRegular() {
				return nil, 0, os.ErrInvalid
			}
			leaf = entry
		}
	}
	file, err := root.OpenFile(filepath.FromSlash(name), os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, errors.New("plugin file disappeared during open")
	}
	if err != nil {
		return nil, 0, err
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil {
		return nil, 0, err
	}
	if !st.Mode().IsRegular() || !os.SameFile(leaf, st) || st.Size() > limit {
		return nil, 0, os.ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, 0, err
	}
	after, err := file.Stat()
	if err != nil {
		return nil, 0, err
	}
	if int64(len(data)) != st.Size() || after.Size() != st.Size() || !after.ModTime().Equal(st.ModTime()) {
		return nil, 0, os.ErrInvalid
	}
	named, err := root.Lstat(filepath.FromSlash(name))
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, errors.New("plugin file disappeared during read")
	}
	if err != nil {
		return nil, 0, err
	}
	if !os.SameFile(st, named) {
		return nil, 0, errors.New("plugin file replaced during read")
	}
	return data, st.Mode(), nil
}
