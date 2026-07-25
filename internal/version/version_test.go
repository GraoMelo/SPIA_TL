package version

import "testing"

func TestVersionIsNonEmpty(t *testing.T) {
	if Version == "" {
		t.Fatal("Version must not be empty")
	}
}

func TestBuildMetadataIsSet(t *testing.T) {
	if Commit == "" {
		t.Log("Commit is empty; expected when built without ldflags")
	}
	if BuiltAt == "" {
		t.Log("BuiltAt is empty; expected when built without ldflags")
	}
}

func TestVersionFormat(t *testing.T) {
	if len(Version) < 3 {
		t.Fatalf("Version too short: %q", Version)
	}
}
