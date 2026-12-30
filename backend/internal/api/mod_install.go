package api

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"mcpanel/internal/mc"
	"mcpanel/internal/modrinth"
)

const stagedJarLimit int64 = 128 << 20

// installStagedJar copies a previously SHA-512-verified staged JAR into the
// instance directory. It never overwrites an existing path and publishes the
// final file atomically with a hard link from a synced temporary file.
func installStagedJar(stageDir, name, targetDir string) error {
	if !modrinth.ValidFile(name) || !filepath.IsAbs(stageDir) || !filepath.IsAbs(targetDir) {
		return errors.New("invalid staged install paths")
	}
	stageInfo, err := os.Lstat(stageDir)
	if err != nil || !stageInfo.IsDir() || stageInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("staging directory is not a real directory")
	}
	sourcePath := filepath.Join(stageDir, name)
	source, err := os.OpenFile(sourcePath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return errors.New("staged mod is missing or unsafe")
	}
	defer source.Close()
	sourceInfo, err := source.Stat()
	if err != nil || !sourceInfo.Mode().IsRegular() || sourceInfo.Size() < 1 || sourceInfo.Size() > stagedJarLimit {
		return errors.New("staged mod is not a bounded regular file")
	}

	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return errors.New("could not create mod directory")
	}
	targetInfo, err := os.Lstat(targetDir)
	if err != nil || !targetInfo.IsDir() || targetInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("mod directory is not a real directory")
	}
	resolved, err := filepath.EvalSymlinks(targetDir)
	if err != nil || resolved != targetDir {
		return errors.New("mod directory path contains a symlink")
	}

	pin, err := mc.OpenDir(targetDir)
	if err != nil {
		return errors.New("mod directory is not a real directory")
	}
	defer pin.Close()
	targetDir = pin.Name()

	tmp, err := os.CreateTemp(targetDir, ".mcpanel-install-*")
	if err != nil {
		return errors.New("could not create install staging file")
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return errors.New("could not set installed file permissions")
	}
	if _, err := io.Copy(tmp, io.LimitReader(source, stagedJarLimit+1)); err != nil {
		_ = tmp.Close()
		return errors.New("could not copy staged mod")
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return errors.New("could not sync staged mod")
	}
	if err := tmp.Close(); err != nil {
		return errors.New("could not close staged mod")
	}
	destination := filepath.Join(targetDir, name)
	if err := os.Link(tmpPath, destination); err != nil {
		if errors.Is(err, os.ErrExist) {
			return errors.New("a file with this name is already installed")
		}
		return errors.New("could not atomically install mod")
	}
	if dir, err := os.Open(targetDir); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}
