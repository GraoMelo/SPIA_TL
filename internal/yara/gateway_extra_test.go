package yara

import (
	"path/filepath"
	"testing"
)

func TestNewWithNilRunner(t *testing.T) {
	g, err := New(Config{})
	if err != nil {
		t.Fatalf("New with nil Runner should not error: %v", err)
	}
	if g == nil {
		t.Fatal("New with nil Runner should return non-nil Gateway")
	}
}

func TestNewWithInvalidRulesetSHA256(t *testing.T) {
	runner := yaraRunner(t)
	_, err := New(Config{Runner: runner, RulesetSHA256: "short"})
	if err == nil {
		t.Fatal("New with invalid RulesetSHA256 should error")
	}
}

func TestHashFileNonExistent(t *testing.T) {
	_, err := hashFile(filepath.Join(t.TempDir(), "does-not-exist"))
	if err == nil {
		t.Fatal("hashFile with non-existent path should error")
	}
}
