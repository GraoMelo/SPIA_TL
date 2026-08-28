package lance

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestProcessKillCmd(t *testing.T) {
	if processKillCmd(0, "windows") != nil || processKillCmd(-1, "linux") != nil {
		t.Fatal("pid<=0")
	}
	w := processKillCmd(42, "windows")
	joined := strings.Join(w.Args, " ")
	if !strings.Contains(joined, "taskkill") || !strings.Contains(joined, "/T") || !strings.Contains(joined, "42") {
		t.Fatalf("windows args %v", w.Args)
	}
	u := processKillCmd(7, "linux")
	if !strings.Contains(strings.Join(u.Args, " "), "kill") {
		t.Fatalf("unix args %v", u.Args)
	}
}

func TestKillWindows(t *testing.T) {
	if err := killWindows(0, func(string, ...string) error { t.Fatal("run"); return nil }); err != nil {
		t.Fatal(err)
	}
	var calls []string
	err := killWindows(3, func(name string, args ...string) error {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return nil
	})
	if err != nil || len(calls) != 1 || !strings.Contains(calls[0], "/PID 3") {
		t.Fatalf("%v %v", err, calls)
	}
	calls = nil
	err = killWindows(4, func(name string, args ...string) error {
		calls = append(calls, strings.Join(args, " "))
		if len(calls) == 1 {
			return errors.New("term fail")
		}
		return nil
	})
	if err != nil || len(calls) != 2 || !strings.Contains(calls[1], "/F") {
		t.Fatalf("%v %v", err, calls)
	}
}

func TestKillUnix(t *testing.T) {
	if err := killUnix(0, nil, nil, nil, time.Second); err != nil {
		t.Fatal(err)
	}
	var slept time.Duration
	termErr := errors.New("term")
	if err := killUnix(1, func(int) error { return termErr }, nil, nil, 0); !errors.Is(err, termErr) {
		t.Fatalf("got %v", err)
	}
	var term, kill int
	err := killUnix(9, func(pid int) error { term = pid; return nil }, func(pid int) error { kill = pid; return nil }, func(d time.Duration) { slept = d }, time.Millisecond)
	if err != nil || term != 9 || kill != 9 || slept != time.Millisecond {
		t.Fatalf("term=%d kill=%d slept=%v err=%v", term, kill, slept, err)
	}
}

func TestDefaultKillAndStopZero(t *testing.T) {
	if err := defaultKill(0); err != nil {
		t.Fatal(err)
	}
	if err := defaultStop(0); err != nil {
		t.Fatal(err)
	}
}
