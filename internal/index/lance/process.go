package lance

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/armorking/sepia/internal/index"
)

const pidFileName = "sidecar.pid"

func pidPath(indexDir string) string {
	return filepath.Join(indexDir, pidFileName)
}

func readPIDFile(path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	s := strings.TrimSpace(string(data))
	if s == "" {
		return 0, nil
	}
	pid, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("lance: invalid pid file: %w", err)
	}
	return pid, nil
}

func writePIDFile(path string, pid int) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(strconv.Itoa(pid)+"\n"), 0o644)
}

func processKillCmd(pid int, goos string) *exec.Cmd {
	if pid <= 0 {
		return nil
	}
	id := strconv.Itoa(pid)
	if goos == "windows" {
		return exec.Command("taskkill", "/T", "/F", "/PID", id)
	}
	return exec.Command("kill", "-TERM", id)
}

func killWindows(pid int, run func(name string, args ...string) error) error {
	if pid <= 0 {
		return nil
	}
	id := strconv.Itoa(pid)
	if err := run("taskkill", "/T", "/PID", id); err != nil {
		return run("taskkill", "/T", "/F", "/PID", id)
	}
	return nil
}

func killUnix(pid int, term, kill func(int) error, sleep func(time.Duration), wait time.Duration) error {
	if pid <= 0 {
		return nil
	}
	if err := term(pid); err != nil {
		return err
	}
	if wait > 0 && sleep != nil {
		sleep(wait)
	}
	return kill(pid)
}

func defaultKill(pid int) error {
	cmd := processKillCmd(pid, runtime.GOOS)
	if cmd == nil {
		return nil
	}
	return cmd.Run()
}

func defaultStop(pid int) error {
	if runtime.GOOS == "windows" {
		return killWindows(pid, func(name string, args ...string) error {
			return exec.Command(name, args...).Run()
		})
	}
	return killUnix(pid, defaultKill, defaultKill, time.Sleep, DefaultTermWait)
}

func defaultStart(_ context.Context, cfg Config) (indexConn, int, error) {
	if cfg.Binary == "" {
		return nil, 0, fmt.Errorf("%w: binary not configured", index.ErrSidecarDown)
	}
	return nil, 0, fmt.Errorf("%w: sidecar start not implemented", index.ErrSidecarDown)
}

func defaultDial(_ context.Context, endpoint string) (indexConn, error) {
	if endpoint == "" {
		return nil, fmt.Errorf("%w: empty endpoint", index.ErrSidecarDown)
	}
	return nil, fmt.Errorf("%w: dial not implemented", index.ErrSidecarDown)
}
