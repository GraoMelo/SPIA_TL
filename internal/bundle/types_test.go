package bundle

import (
	"testing"
)

func TestComponentStateConstants(t *testing.T) {
	states := []ComponentState{StateUnknown, StateVerified, StatePartial, StateMissing, StateInvalid, StateUntrusted, StateUnsupported}
	for _, s := range states {
		if string(s) == "" {
			t.Fatal("component state must not be empty")
		}
	}
	unique := map[string]bool{}
	for _, s := range states {
		if unique[string(s)] {
			t.Fatalf("duplicate state %s", s)
		}
		unique[string(s)] = true
	}
	if StateUnknown != "unknown" || StateVerified != "verified" || StateInvalid != "invalid" {
		t.Fatal("state value mismatch")
	}
}

func TestManifestConstants(t *testing.T) {
	if ManifestSchemaVersion != "octopus-manifest-v1" {
		t.Fatalf("unexpected schema: %s", ManifestSchemaVersion)
	}
}

func TestResultFieldsAfterValidation(t *testing.T) {
	r := Result{
		Root: "/tmp", SHA256: "abc123",
		Package:  ComponentValidation{State: StateVerified},
		Manifest: ComponentValidation{State: StateVerified, Detail: "ok"},
	}
	if r.Root != "/tmp" || r.SHA256 != "abc123" {
		t.Fatal("result field mismatch")
	}
	if r.Payload.State != "" {
		t.Fatal("payload should be zero value")
	}
}

func TestManifestSummaryDefaults(t *testing.T) {
	var s ManifestSummary
	if s.Version != "" || s.Schema != "" || s.BundleID != "" {
		t.Fatal("zero value fields should be empty")
	}
	s = ManifestSummary{Version: "1", Schema: "octopus-manifest-v1", BundleID: "BNDL-001"}
	if s.BundleID != "BNDL-001" {
		t.Fatal("field assignment failed")
	}
}

func TestManifestArtifactPayloadPathPriority(t *testing.T) {
	a := ManifestArtifact{TargetPath: "target", DstPath: "dst", BundlePath: "bundle"}
	if p := a.payloadPath(); p != "target" {
		t.Fatalf("expected target, got %s", p)
	}
	a = ManifestArtifact{DstPath: "dst", BundlePath: "bundle"}
	if p := a.payloadPath(); p != "dst" {
		t.Fatalf("expected dst, got %s", p)
	}
	a = ManifestArtifact{}
	if p := a.payloadPath(); p != "" {
		t.Fatalf("expected empty, got %s", p)
	}
}

func TestManifestArtifactPayloadSizePreference(t *testing.T) {
	a := ManifestArtifact{Size: 100, BytesWritten: 200}
	if s := a.payloadSize(); s != 200 {
		t.Fatalf("expected 200, got %d", s)
	}
	a = ManifestArtifact{Size: 100}
	if s := a.payloadSize(); s != 100 {
		t.Fatalf("expected 100, got %d", s)
	}
}

func TestManifestArtifactIsCollected(t *testing.T) {
	a := ManifestArtifact{Status: "collected"}
	if !a.isCollected() {
		t.Fatal("should be collected")
	}
	a = ManifestArtifact{Status: "COLLECTED"}
	if !a.isCollected() {
		t.Fatal("should be collected (uppercase)")
	}
	a = ManifestArtifact{Status: "missing"}
	if a.isCollected() {
		t.Fatal("should not be collected")
	}
	collected := true
	a = ManifestArtifact{Collected: &collected}
	if !a.isCollected() {
		t.Fatal("collected pointer should override")
	}
	a = ManifestArtifact{}
	if !a.isCollected() {
		t.Fatal("empty status should be collected")
	}
}

func TestSignatureMetaFields(t *testing.T) {
	s := SignatureMeta{Algorithm: "ed25519", KeyID: "key-001", PublicKey: "base64key"}
	if s.Algorithm != "ed25519" || s.KeyID != "key-001" {
		t.Fatal("signature meta mismatch")
	}
}

func TestDecodeManifest(t *testing.T) {
	data := []byte(`{"version":"1","bundle_id":"BNDL","schema_version":"octopus-manifest-v1"}`)
	m, err := decodeManifest(data)
	if err != nil {
		t.Fatal(err)
	}
	if m.BundleID != "BNDL" {
		t.Fatalf("expected BNDL, got %s", m.BundleID)
	}
}

func TestManifestRecordsAggregates(t *testing.T) {
	m := Manifest{
		ArtifactResults: []ManifestArtifact{{ArtifactID: "a"}},
		Artifacts:       []ManifestArtifact{{ArtifactID: "b"}},
		Payloads:        []ManifestArtifact{{ArtifactID: "c"}},
	}
	r := m.records()
	if len(r) != 3 {
		t.Fatalf("expected 3, got %d", len(r))
	}
}

func TestCaseCollisionRoundTrip(t *testing.T) {
	c := CaseCollision{FoldedPath: "path/file", Paths: []string{"path/FILE", "path/file"}}
	if len(c.Paths) != 2 {
		t.Fatal("expected 2 paths")
	}
}

func TestManifestArtifactFieldsAreOptional(t *testing.T) {
	var a ManifestArtifact
	if a.ArtifactID != "" || a.Family != "" || a.MediaType != "" {
		t.Fatal("zero value manifests should have empty fields")
	}
}

func TestComponentValidationUndefined(t *testing.T) {
	var v ComponentValidation
	if v.State != "" || v.Detail != "" {
		t.Fatal("zero value validation")
	}
	v = ComponentValidation{State: StateVerified, Detail: "ok"}
	if string(v.State) != "verified" {
		t.Fatal("state assignment")
	}
}
