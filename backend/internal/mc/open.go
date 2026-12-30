package mc

// Opening files so that a path checked a moment ago cannot be swapped for a symlink.

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const oPath = 0x200000 // O_PATH: a handle on a folder that only needs search permission

// openNoSymlinks walks from root to path one name at a time and follows no symlink.
// Both must already be resolved.
func openNoSymlinks(root, path string, flag int) (*os.File, error) {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return nil, ErrPath
	}
	fail := func(err error) (*os.File, error) { return nil, &os.PathError{Op: "open", Path: path, Err: err} }
	if rel == "." {
		fd, err := syscall.Open(root, flag|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if err != nil {
			return fail(err)
		}
		return pinned(fd), nil
	}
	dir, err := syscall.Open(root, oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return fail(err)
	}
	names := strings.Split(rel, "/")
	for _, name := range names[:len(names)-1] {
		next, err := syscall.Openat(dir, name, oPath|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		_ = syscall.Close(dir)
		if err != nil {
			return fail(err)
		}
		dir = next
	}
	defer syscall.Close(dir)
	// O_NONBLOCK so that a FIFO put in a file's place cannot hang the panel.
	fd, err := syscall.Openat(dir, names[len(names)-1], flag|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return fail(err)
	}
	return pinned(fd), nil
}

// pinned names a handle by its /proc path, so that names below it stay inside that folder.
func pinned(fd int) *os.File { return os.NewFile(uintptr(fd), "/proc/self/fd/"+strconv.Itoa(fd)) }

// OpenInside opens rel (a file or folder) inside root. Symlinks that stay inside root work.
func OpenInside(root, rel string, flag int) (*os.File, os.FileInfo, error) {
	full, err := SafeJoin(root, rel)
	if err != nil {
		return nil, nil, err
	}
	rootR, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, nil, err
	}
	resolved, err := filepath.EvalSymlinks(full)
	if err != nil {
		return nil, nil, err
	}
	f, err := openNoSymlinks(rootR, resolved, flag)
	if err != nil {
		return nil, nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, st, nil
}

// OpenDir pins an already resolved folder. Use its Name() as the folder's path.
func OpenDir(dir string) (*os.File, error) {
	return openNoSymlinks("/", dir, oPath|syscall.O_DIRECTORY)
}

func openRegular(root, rel string, flag int) (*os.File, os.FileInfo, error) {
	f, st, err := OpenInside(root, rel, flag)
	if err == nil && !st.Mode().IsRegular() {
		f.Close()
		return nil, nil, errors.New("not a regular file")
	}
	return f, st, err
}
