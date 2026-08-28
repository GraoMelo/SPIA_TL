package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
)

type MachineInfo struct {
	CPUModel string
	Cores    int
	RAMGB    int
	Disk     string
	OS       string
	Kernel   string
}

func Fingerprint(m MachineInfo) string {
	payload := fmt.Sprintf("%s+%d+%d+%s+%s+%s", m.CPUModel, m.Cores, m.RAMGB, m.Disk, m.OS, m.Kernel)
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func CollectMachine() MachineInfo {
	return MachineInfo{
		CPUModel: firstNonEmpty(os.Getenv("SEPIA_BENCH_CPU"), os.Getenv("PROCESSOR_IDENTIFIER"), runtime.GOARCH),
		Cores:    runtime.NumCPU(),
		RAMGB:    ramGB(),
		Disk:     firstNonEmpty(os.Getenv("SEPIA_BENCH_DISK"), "unknown"),
		OS:       osString(),
		Kernel:   kernelString(),
	}
}

func ramGB() int {
	if n, ok := envInt("SEPIA_BENCH_RAM_GB"); ok {
		return n
	}
	if runtime.GOOS != "linux" {
		return 0
	}
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	return parseMeminfoRAMGB(string(b))
}

func parseMeminfoRAMGB(content string) int {
	for _, line := range strings.Split(content, "\n") {
		if !strings.HasPrefix(line, "MemTotal:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0
		}
		kb, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			return 0
		}
		return int(kb / (1024 * 1024))
	}
	return 0
}

func osString() string {
	if v := os.Getenv("SEPIA_BENCH_OS"); v != "" {
		return v
	}
	if runtime.GOOS == "windows" {
		return firstNonEmpty(os.Getenv("OS"), "windows")
	}
	return runtime.GOOS
}

func kernelString() string {
	if v := os.Getenv("SEPIA_BENCH_KERNEL"); v != "" {
		return v
	}
	if runtime.GOOS == "linux" {
		b, err := os.ReadFile("/proc/sys/kernel/osrelease")
		if err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	return runtime.GOOS + "/" + runtime.GOARCH
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func envInt(name string) (int, bool) {
	v := os.Getenv(name)
	if v == "" {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, false
	}
	return n, true
}

func corpusLocation(path string) string {
	if runtime.GOOS == "windows" {
		return "windows-native"
	}
	slash := strings.ReplaceAll(path, "\\", "/")
	if strings.HasPrefix(slash, "/mnt/") {
		return "mnt-c"
	}
	return "wsl-native"
}
