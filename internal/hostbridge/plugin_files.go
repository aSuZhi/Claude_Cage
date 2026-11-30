package hostbridge

import (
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
	if err != nil || !os.SameFile(info, current) {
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
	if err != nil || !os.SameFile(info, current) {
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
	for _, component := range strings.Split(filepath.ToSlash(name), "/") {
		part = filepath.Join(part, component)
		entry, err := root.Lstat(part)
		if err != nil {
			return nil, 0, err
		}
		if entry.Mode()&os.ModeSymlink != 0 {
			return nil, 0, os.ErrInvalid
		}
		if part == filepath.FromSlash(name) && !entry.Mode().IsRegular() {
			return nil, 0, os.ErrInvalid
		}
	}
	file, err := root.OpenFile(filepath.FromSlash(name), os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, 0, err
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > limit {
		return nil, 0, os.ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if int64(len(data)) > limit {
		return nil, 0, os.ErrInvalid
	}
	return data, st.Mode(), err
}
