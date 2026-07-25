package workspace

import (
	"encoding/json"
	"fmt"
	"os"
)

var (
	lockSync   = func(file *os.File) error { return file.Sync() }
	lockClose  = func(file *os.File) error { return file.Close() }
	lockEncode = func(file *os.File, info LockInfo) error { return json.NewEncoder(file).Encode(info) }
)

func writeLock(f *os.File, info LockInfo) error {
	if err := lockEncode(f, info); err != nil {
		return fmt.Errorf("encode workspace lock: %w", err)
	}
	if err := lockSync(f); err != nil {
		return fmt.Errorf("sync workspace lock: %w", err)
	}
	if err := lockClose(f); err != nil {
		return fmt.Errorf("close workspace lock: %w", err)
	}
	return nil
}

func readLock(path string) (LockInfo, error) {
	f, err := workspaceOpen(path)
	if err != nil {
		return LockInfo{}, err
	}
	defer f.Close()
	var info LockInfo
	if err := json.NewDecoder(f).Decode(&info); err != nil {
		return LockInfo{}, fmt.Errorf("decode lock: %w", err)
	}
	return info, nil
}
