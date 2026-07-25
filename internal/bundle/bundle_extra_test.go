package bundle

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"runtime"
	"testing"

	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/trust"
)

func TestSafeArchivePath(t *testing.T) {
	tests := []struct {
		name      string
		path      string
		maxLength int
		wantErr   bool
		want      string
	}{
		{name: "empty path", path: "", maxLength: -1, wantErr: true},
		{name: "nul byte", path: "test\x00", maxLength: -1, wantErr: true},
		{name: "exceeds max length", path: "toolongpath", maxLength: 5, wantErr: true},
		{name: "starts with backslash", path: `\foo`, maxLength: -1, wantErr: true},
		{name: "starts with forward slash", path: "/foo", maxLength: -1, wantErr: true},
		{name: "volume name", path: `C:\foo`, maxLength: -1, wantErr: true},
		{name: "absolute on windows", path: `\\.\pipe`, maxLength: -1, wantErr: true},
		{name: "resolves to dot", path: ".", maxLength: -1, wantErr: true},
		{name: "resolves to dotdot", path: "..", maxLength: -1, wantErr: true},
		{name: "parent dir prefix", path: "../foo", maxLength: -1, wantErr: true},
		{name: "parent dir in middle", path: "a/../b", maxLength: -1, wantErr: true},
		{name: "backslash traversal", path: `a\..\b`, maxLength: -1, wantErr: true},
		{name: "normal relative path", path: "normal/path", maxLength: -1, want: "normal/path"},
		{name: "single component", path: "foo", maxLength: -1, want: "foo"},
		{name: "backslash separator", path: `a\b`, maxLength: -1, want: "a/b"},
		{name: "trailing slash", path: "a/b/", maxLength: -1, want: "a/b"},
		{name: "dot slash prefix", path: "./foo", maxLength: -1, want: "foo"},
		{name: "nested valid", path: "root/dir/file.txt", maxLength: -1, want: "root/dir/file.txt"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.name == "volume name" && runtime.GOOS != "windows" {
				t.Skip("filepath.VolumeName is platform-specific")
			}
			got, err := safeArchivePath(tt.path, tt.maxLength)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDecodePublicKey(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	rsaDER, err := x509.MarshalPKIXPublicKey(rsaKey.Public())
	if err != nil {
		t.Fatal(err)
	}
	rsaPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: rsaDER})

	b64Key := base64.StdEncoding.EncodeToString(pub)
	hexKey := hex.EncodeToString(pub)

	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{name: "valid PEM ed25519", input: string(pemKey), wantErr: false},
		{name: "PEM non-ed25519 RSA", input: string(rsaPEM), wantErr: true},
		{name: "invalid PEM block", input: "-----BEGIN PUBLIC KEY-----\ninvalid\n-----END PUBLIC KEY-----", wantErr: true},
		{name: "base64 encoded key", input: b64Key, wantErr: false},
		{name: "hex encoded key", input: hexKey, wantErr: false},
		{name: "raw bytes (32)", input: string(pub), wantErr: false},
		{name: "invalid input", input: "not-a-key", wantErr: true},
		{name: "short input", input: "too short", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			key, err := decodePublicKey(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(key) != ed25519.PublicKeySize {
				t.Fatalf("unexpected key length %d", len(key))
			}
		})
	}
}

func TestParseGNUHash(t *testing.T) {
	validHash := "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
	shortHash := "abcdef0123456789"
	invalidChars := "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz"

	tests := []struct {
		name    string
		data    string
		target  string
		want    string
		wantErr bool
	}{
		{name: "sha256: prefix", data: "sha256:" + validHash + "\n", target: "", want: validHash},
		{name: "single hash no target", data: validHash + "\n", target: "somefile", want: validHash},
		{name: "hash with filename match", data: validHash + "  file.txt\n", target: "file.txt", want: validHash},
		{name: "hash with asterisk filename", data: validHash + " *file.txt\n", target: "file.txt", want: validHash},
		{name: "hash with windows path", data: validHash + "  dir\\file.txt\n", target: "file.txt", want: validHash},
		{name: "empty line skipped", data: "\n\n" + validHash + "\n", target: "any", want: validHash},
		{name: "CRLF line endings", data: validHash + "  file.txt\r\n", target: "file.txt", want: validHash},
		{name: "multiple lines first match", data: "0000000000000000000000000000000000000000000000000000000000000000  a.txt\n" + validHash + "  file.txt\n", target: "file.txt", want: validHash},
		{name: "short hash", data: shortHash + "\n", target: "f", wantErr: true},
		{name: "invalid hex chars", data: invalidChars + "\n", target: "f", wantErr: true},
		{name: "invalid line format", data: "not a hash line\n", target: "f", wantErr: true},
		{name: "no hash for target", data: validHash + "  other.txt\n", target: "missing.txt", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseGNUHash([]byte(tt.data), tt.target)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestValidateSignatureTrustStoreObserveFailure(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	canonical := []byte("test-evidence-canonical-data")
	signature := ed25519.Sign(priv, canonical)

	meta := SignatureMeta{
		Algorithm: "Ed25519",
		KeyID:     "test-key-id",
		PublicKey: base64.StdEncoding.EncodeToString(pub),
	}
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}

	envelope := SignatureEnvelope{
		Algorithm: "Ed25519",
		KeyID:     "test-key-id",
		Signature: base64.StdEncoding.EncodeToString(signature),
	}
	sigBytes, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}

	metadata := map[string][]byte{
		"octopus_manifest.sig": sigBytes,
		"octopus_meta.json":    metaBytes,
	}

	result := &Result{}
	options := Options{TrustStore: &trust.Store{Dir: ""}}

	err = validateSignature(canonical, metadata, options, result)
	if err == nil {
		t.Fatal("expected error from trust store Observe")
	}
	if result.Signature.State != StateUntrusted {
		t.Fatalf("expected StateUntrusted, got %s", result.Signature.State)
	}
	if result.Trust != domain.TrustUnknown {
		t.Fatalf("expected TrustUnknown, got %s", result.Trust)
	}
}

func TestCanonicalizeMultipleValues(t *testing.T) {
	_, err := Canonicalize([]byte(`[1][2]`))
	if err == nil {
		t.Fatal("expected error for multiple JSON values")
	}
}

func TestCanonicalizeInvalidJSON(t *testing.T) {
	_, err := Canonicalize([]byte(`{bad`))
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestCanonicalizeBoolAtTopLevel(t *testing.T) {
	got, err := Canonicalize([]byte(`true`))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "true" {
		t.Fatalf("got %q, want %q", string(got), "true")
	}
}

func TestCanonicalizeNumberAtTopLevel(t *testing.T) {
	got, err := Canonicalize([]byte(`42`))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "42" {
		t.Fatalf("got %q, want %q", string(got), "42")
	}
}

func TestCanonicalizePreservesHTMLCharacters(t *testing.T) {
	got, err := Canonicalize([]byte(`"<tag>&"`))
	if err != nil {
		t.Fatal(err)
	}
	want := `"<tag>&"`
	if string(got) != want {
		t.Fatalf("got %q, want %q", string(got), want)
	}
}
