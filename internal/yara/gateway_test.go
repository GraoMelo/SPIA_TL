package yara

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/adapter"
)

func TestScanOnlySelectedObjects(t *testing.T) {
	rules := filepath.Join(t.TempDir(), "rules.yar")
	if err := os.WriteFile(rules, []byte("rule sample { condition: true }"), 0o600); err != nil {
		t.Fatal(err)
	}
	rulesHash, _ := hashFile(rules)
	executable, _ := os.Executable()
	content, _ := os.ReadFile(executable)
	exeHash := sha256.Sum256(content)
	runner, err := adapter.New(adapter.Config{Executable: executable, ExpectedSHA256: hex.EncodeToString(exeHash[:]), Args: []string{"-test.run=TestYARAHelperProcess", "--", "scan"}, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	gateway, err := New(Config{Runner: runner, RulesetPath: rules, RulesetSHA256: rulesHash})
	if err != nil {
		t.Fatal(err)
	}
	result, err := gateway.Scan(context.Background(), []Object{{ObjectID: "skip", Selected: false}, {ObjectID: "scan", Path: "object.bin", Selected: true}})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Matches) != 1 || result.Matches[0].ObjectID != "scan" || result.Receipt.Status != "scanned" {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestRulesetHashMismatch(t *testing.T) {
	rules := filepath.Join(t.TempDir(), "rules.yar")
	_ = os.WriteFile(rules, []byte("rules"), 0o600)
	gateway, _ := New(Config{Runner: yaraRunner(t), RulesetPath: rules, RulesetSHA256: string(make([]byte, 64))})
	if _, err := gateway.Scan(context.Background(), []Object{{ObjectID: "scan", Selected: true}}); err == nil {
		t.Fatal("expected ruleset mismatch")
	}
}

func yaraRunner(t *testing.T) *adapter.Runner {
	return yaraRunnerMode(t, "scan")
}

func yaraRunnerMode(t *testing.T, mode string) *adapter.Runner {
	t.Helper()
	executable, _ := os.Executable()
	content, _ := os.ReadFile(executable)
	hash := sha256.Sum256(content)
	runner, err := adapter.New(adapter.Config{Executable: executable, ExpectedSHA256: hex.EncodeToString(hash[:]), Args: []string{"-test.run=TestYARAHelperProcess", "--", mode}, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	return runner
}

func TestYARAHelperProcess(t *testing.T) {
	mode := ""
	for i := range os.Args {
		if os.Args[i] == "--" && i+1 < len(os.Args) {
			mode = os.Args[i+1]
			break
		}
	}
	if mode == "" {
		return
	}
	if mode == "fail" {
		os.Exit(7)
	}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var request scanRequest
		if json.Unmarshal(scanner.Bytes(), &request) != nil || len(request.Objects) != 1 {
			os.Exit(7)
		}
		switch mode {
		case "none":
		case "decode":
			_, _ = os.Stdout.WriteString("[]\n")
		case "unselected":
			_ = json.NewEncoder(os.Stdout).Encode(scanResponse{Matches: []Match{{ObjectID: "other", RulesetSHA256: request.RulesetSHA256}}})
		case "wrong-hash":
			_ = json.NewEncoder(os.Stdout).Encode(scanResponse{Matches: []Match{{ObjectID: request.Objects[0].ObjectID, RulesetSHA256: "wrong"}}})
		default:
			_ = json.NewEncoder(os.Stdout).Encode(scanResponse{Matches: []Match{{ObjectID: request.Objects[0].ObjectID, RulesetSHA256: request.RulesetSHA256, RuleIDs: []string{"sample"}}}})
		}
	}
	os.Exit(0)
}
