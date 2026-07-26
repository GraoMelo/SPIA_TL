package yara

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanSkipped(t *testing.T) {
	g, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	result, err := g.Scan(context.Background(), []Object{{ObjectID: "ignored"}})
	if err != nil || result.Receipt.Status != "skipped" || result.Receipt.Warnings[0] != "no objects selected for YARA scan" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestScanAdapterResponsesAreValidated(t *testing.T) {
	rules := filepath.Join(t.TempDir(), "rules")
	if err := os.WriteFile(rules, []byte("rules"), 0o600); err != nil {
		t.Fatal(err)
	}
	hash, err := hashFile(rules)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"none", "decode", "unselected", "wrong-hash", "fail"} {
		t.Run(mode, func(t *testing.T) {
			g, err := New(Config{Runner: yaraRunnerMode(t, mode), RulesetPath: rules, RulesetSHA256: hash})
			if err != nil {
				t.Fatal(err)
			}
			_, err = g.Scan(context.Background(), []Object{{ObjectID: "selected", Selected: true}})
			if err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestScanMissingRuleset(t *testing.T) {
	g, err := New(Config{Runner: yaraRunner(t), RulesetPath: filepath.Join(t.TempDir(), "missing"), RulesetSHA256: strings.Repeat("a", 64)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.Scan(context.Background(), []Object{{ObjectID: "selected", Selected: true}}); err == nil {
		t.Fatal("expected ruleset error")
	}
}
