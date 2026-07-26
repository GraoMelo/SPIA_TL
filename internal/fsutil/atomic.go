package fsutil

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

var (
	mkdirAll   = os.MkdirAll
	createTemp = os.CreateTemp
	stat       = os.Stat
	rename     = os.Rename
	remove     = os.Remove
	chmod      = func(file *os.File, mode os.FileMode) error { return file.Chmod(mode) }
	syncFile   = func(file *os.File) error { return file.Sync() }
	closeFile  = func(file *os.File) error { return file.Close() }
)

func WriteJSONAtomic(path string, value any, perm os.FileMode) error {
	return WriteAtomic(path, perm, func(file *os.File) error {
		encoder := json.NewEncoder(file)
		encoder.SetEscapeHTML(false)
		encoder.SetIndent("", "  ")
		return encoder.Encode(value)
	})
}

func WriteAtomic(path string, perm os.FileMode, write func(*os.File) error) error {
	dir := filepath.Dir(path)
	if err := mkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create parent directory: %w", err)
	}
	tmp, err := createTemp(dir, ".sepia-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		_ = closeFile(tmp)
		if !committed {
			_ = remove(tmpPath)
		}
	}()
	if err := chmod(tmp, perm); err != nil {
		return fmt.Errorf("set temporary permissions: %w", err)
	}
	if err := write(tmp); err != nil {
		return err
	}
	if err := syncFile(tmp); err != nil {
		return fmt.Errorf("sync temporary file: %w", err)
	}
	if err := closeFile(tmp); err != nil {
		return fmt.Errorf("close temporary file: %w", err)
	}
	if _, err := stat(path); err == nil {
		return fmt.Errorf("refusing to overwrite immutable output %q", path)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect output: %w", err)
	}
	if err := rename(tmpPath, path); err != nil {
		return fmt.Errorf("commit temporary file: %w", err)
	}
	committed = true
	return nil
}
