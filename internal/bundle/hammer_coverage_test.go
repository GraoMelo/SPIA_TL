package bundle

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestValidateHammerInventory(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "payload"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), []byte(`{"version":"1.0","case_id":"case","bundle_id":"bundle"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "payload", "evidence.txt"), []byte("evidence"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := ValidateHammer(context.Background(), root, testConfig())
	if err != nil {
		t.Fatal(err)
	}
	if result.PayloadFiles != 1 || len(result.Inventory) != 1 || result.SHA256 == "" {
		t.Fatalf("unexpected Hammer result: %+v", result)
	}
}
