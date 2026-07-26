package bundle

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/config"
)

func TestValidateHammerIsAlwaysUntrusted(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	manifest := `{"version":"1.0","case_id":"CASE-1","profile":"hammer","resource_intensity":"moderate","bundle_id":"HAMMER-1","collection_summary":{"total_artifacts":1,"total_bytes":4,"families":[]}}`
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "evidence.log"), []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := ValidateHammer(context.Background(), root, config.Default())
	if err != nil {
		t.Fatal(err)
	}
	if result.Package.State != StateUntrusted || result.Payload.State != StateUntrusted || result.Signature.State != StateMissing {
		t.Fatalf("unexpected assurance states: %+v", result)
	}
	if len(result.Inventory) != 1 || result.Inventory[0].VerificationState != "untrusted" {
		t.Fatalf("unexpected inventory: %+v", result.Inventory)
	}
}
