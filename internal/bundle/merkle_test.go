package bundle

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type merkleVector struct {
	ID           string        `json:"id"`
	Leaves       []LeafInput   `json:"leaves"`
	ExpectedRoot string        `json:"expected_root"`
	Proofs       []MerkleProof `json:"proofs,omitempty"`
}

type merkleVectorFile struct {
	Vectors []merkleVector `json:"vectors"`
}

func loadMerkleVectors(t *testing.T) []merkleVector {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "merkle-vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var file merkleVectorFile
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Vectors) != 8 {
		t.Fatalf("want 8 vectors, got %d", len(file.Vectors))
	}
	return file.Vectors
}

func vectorByID(t *testing.T, id string) merkleVector {
	t.Helper()
	for _, v := range loadMerkleVectors(t) {
		if v.ID == id {
			return v
		}
	}
	t.Fatalf("missing vector %s", id)
	return merkleVector{}
}

func TestMerkleVectors(t *testing.T) {
	for _, v := range loadMerkleVectors(t) {
		root, err := Root(v.Leaves)
		if err != nil {
			t.Fatalf("%s: %v", v.ID, err)
		}
		got := hex.EncodeToString(root[:])
		if got != v.ExpectedRoot {
			t.Fatalf("%s root=%s want=%s", v.ID, got, v.ExpectedRoot)
		}
		if v.ID != "v3" && v.ID != "v5" {
			continue
		}
		if len(v.Proofs) != len(v.Leaves) {
			t.Fatalf("%s want %d proofs, got %d", v.ID, len(v.Leaves), len(v.Proofs))
		}
		for i, want := range v.Proofs {
			gotProof, err := Proof(v.Leaves, i)
			if err != nil {
				t.Fatalf("%s proof %d: %v", v.ID, i, err)
			}
			if !reflect.DeepEqual(gotProof, want) {
				t.Fatalf("%s proof %d mismatch\n got %#v\nwant %#v", v.ID, i, gotProof, want)
			}
			if !VerifyProof(root, gotProof) {
				t.Fatalf("%s proof %d does not verify", v.ID, i)
			}
		}
	}
}

func TestRootStableUnderInputOrder(t *testing.T) {
	v := vectorByID(t, "v5")
	want, err := Root(v.Leaves)
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewSource(1))
	for n := 0; n < 100; n++ {
		shuffled := append([]LeafInput(nil), v.Leaves...)
		rng.Shuffle(len(shuffled), func(i, j int) {
			shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
		})
		got, err := Root(shuffled)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("iteration %d: root changed", n)
		}
	}
}

func TestOddLevelDuplicatesLast(t *testing.T) {
	v3 := vectorByID(t, "v3")
	h := leafHashes(sortLeaves(v3.Leaves))
	n01 := NodeHash(h[0], h[1])
	n22 := NodeHash(h[2], h[2])
	want3 := NodeHash(n01, n22)
	got3, err := Root(v3.Leaves)
	if err != nil || got3 != want3 {
		t.Fatalf("v3 duplicate-last: got %x want %x err=%v", got3, want3, err)
	}
	v5 := vectorByID(t, "v5")
	h = leafHashes(sortLeaves(v5.Leaves))
	n01 = NodeHash(h[0], h[1])
	n23 := NodeHash(h[2], h[3])
	n44 := NodeHash(h[4], h[4])
	n0123 := NodeHash(n01, n23)
	n4444 := NodeHash(n44, n44)
	want5 := NodeHash(n0123, n4444)
	got5, err := Root(v5.Leaves)
	if err != nil || got5 != want5 {
		t.Fatalf("v5 duplicate-last: got %x want %x err=%v", got5, want5, err)
	}
}

func TestProofRoundTrip(t *testing.T) {
	v := vectorByID(t, "v5")
	root, err := Root(v.Leaves)
	if err != nil {
		t.Fatal(err)
	}
	for i := range v.Leaves {
		p, err := Proof(v.Leaves, i)
		if err != nil {
			t.Fatal(err)
		}
		if !VerifyProof(root, p) {
			t.Fatalf("leaf %d failed verification", i)
		}
	}
}

func TestProofRejectsWrongSibling(t *testing.T) {
	v := vectorByID(t, "v5")
	root, err := Root(v.Leaves)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Proof(v.Leaves, 0)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := hex.DecodeString(p.Siblings[0].Hash)
	if err != nil {
		t.Fatal(err)
	}
	raw[0] ^= 0x01
	p.Siblings[0].Hash = hex.EncodeToString(raw)
	if VerifyProof(root, p) {
		t.Fatal("flipped sibling must fail")
	}
}

func TestCanonicalJSONKeyOrder(t *testing.T) {
	in := LeafInput{Path: "p", Size: 3, SHA256: "ab"}
	got, err := CanonicalJSON(in)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"path":"p","sha256":"ab","size":3}`
	if string(got) != want {
		t.Fatalf("got %s want %s", got, want)
	}
	type mixed struct {
		Z int `json:"z"`
		A int `json:"a"`
		M int `json:"m"`
	}
	got, err = CanonicalJSON(mixed{Z: 1, A: 2, M: 3})
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"a":2,"m":3,"z":1}` {
		t.Fatalf("got %s", got)
	}
}

func TestCanonicalJSONNoScientificNotation(t *testing.T) {
	got, err := CanonicalJSON(LeafInput{Path: "x", Size: 1e9, SHA256: "00"})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(got, []byte("e+")) || bytes.Contains(got, []byte("E+")) || bytes.Contains(got, []byte("1e")) {
		t.Fatalf("scientific notation: %s", got)
	}
	if !bytes.Contains(got, []byte(`"size":1000000000`)) {
		t.Fatalf("got %s", got)
	}
	got, err = CanonicalJSON(map[string]any{"size": json.Number("1e9")})
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"size":1000000000}` {
		t.Fatalf("got %s", got)
	}
}

func TestSignatureOverExactBytes(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(bytes.NewReader(bytes.Repeat([]byte{7}, 64)))
	if err != nil {
		t.Fatal(err)
	}
	exact := []byte("{\n  \"case\": \"x\"\n}")
	reserialized := []byte(`{"case":"x"}`)
	sig := SignManifest(priv, exact)
	pub := ed25519.PublicKey(priv[len(priv)-ed25519.PublicKeySize:])
	if !ed25519.Verify(pub, exact, sig.Bytes) {
		t.Fatal("signature must verify over exact bytes")
	}
	if ed25519.Verify(pub, reserialized, sig.Bytes) {
		t.Fatal("reserialization must invalidate the signature")
	}
}

func TestKeyIDIsRawKeyHash(t *testing.T) {
	seed := make([]byte, ed25519.SeedSize)
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)
	raw := sha256.Sum256(pub)
	want := hex.EncodeToString(raw[:])
	const frozen = "139e3940e64b5491722088d9a0d741628fc826e09475d341a780acde3c4b8070"
	if KeyID(pub) != want {
		t.Fatalf("KeyID=%s want raw sha256 %s", KeyID(pub), want)
	}
	if KeyID(pub) != frozen {
		t.Fatalf("KeyID=%s want frozen %s", KeyID(pub), frozen)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pub})
	pemHash := sha256.Sum256(pemBytes)
	if KeyID(pub) == hex.EncodeToString(pemHash[:]) {
		t.Fatal("KeyID must not hash PEM")
	}
}

func TestEmptyTreeRootFrozen(t *testing.T) {
	// T01 / docs/CONTRACTS.md §4: empty tree root is SHA256("") — frozen, do not change.
	const frozen = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	if frozen != emptyTreeRootHex {
		t.Fatal("package constant drifted from frozen empty-tree root")
	}
	root, err := Root(nil)
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(root[:]) != frozen {
		t.Fatalf("got %x want %s", root, frozen)
	}
	root2, err := Root([]LeafInput{})
	if err != nil || root2 != root {
		t.Fatalf("empty slice root=%x err=%v", root2, err)
	}
}

func TestPathUTF8ByteOrder(t *testing.T) {
	leaves := []LeafInput{
		{Path: "á.txt", Size: 1, SHA256: "01"},
		{Path: "a.txt", Size: 1, SHA256: "02"},
		{Path: "_.txt", Size: 1, SHA256: "03"},
		{Path: "Z.txt", Size: 1, SHA256: "04"},
		{Path: "A.txt", Size: 1, SHA256: "05"},
	}
	sorted := sortLeaves(leaves)
	want := []string{"A.txt", "Z.txt", "_.txt", "a.txt", "á.txt"}
	for i, path := range want {
		if sorted[i].Path != path {
			t.Fatalf("index %d: got %q want %q", i, sorted[i].Path, path)
		}
	}
}

func TestProofIndexOutOfRange(t *testing.T) {
	if _, err := Proof(nil, 0); !errors.Is(err, errMerkleIndex) {
		t.Fatalf("empty: %v", err)
	}
	leaves := []LeafInput{{Path: "a", Size: 1, SHA256: "00"}}
	if _, err := Proof(leaves, -1); !errors.Is(err, errMerkleIndex) {
		t.Fatalf("neg: %v", err)
	}
	if _, err := Proof(leaves, 1); !errors.Is(err, errMerkleIndex) {
		t.Fatalf("high: %v", err)
	}
}

func TestCanonicalJSONErrorsAndKinds(t *testing.T) {
	if _, err := CanonicalJSON(make(chan int)); err == nil {
		t.Fatal("expected marshal error")
	}
	if _, err := canonicalizeJSONBytes([]byte("{")); err == nil {
		t.Fatal("expected decode error")
	}
	var buf bytes.Buffer
	if err := writeMerkleJSON(&buf, uint(1)); err == nil {
		t.Fatal("expected unsupported")
	}
	got, err := CanonicalJSON(map[string]any{"ok": true, "no": false, "z": nil, "arr": []any{"a", 1}})
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"arr":["a",1],"no":false,"ok":true,"z":null}` {
		t.Fatalf("got %s", got)
	}
	got, err = CanonicalJSON(map[string]any{"n": json.Number("1.0")})
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"n":1}` {
		t.Fatalf("got %s", got)
	}
	got, err = CanonicalJSON(map[string]any{"n": json.Number("1.5")})
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"n":1.5}` {
		t.Fatalf("got %s", got)
	}
	if _, err := formatCanonicalNumber(json.Number("not-a-number")); err == nil {
		t.Fatal("expected number error")
	}
	nested := map[string]any{"outer": map[string]any{"bad": make(chan int)}}
	if _, err := CanonicalJSON(nested); err == nil {
		t.Fatal("expected nested marshal error")
	}
}

func TestVerifyProofRejectsBadSibling(t *testing.T) {
	v := vectorByID(t, "v2")
	root, err := Root(v.Leaves)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Proof(v.Leaves, 0)
	if err != nil {
		t.Fatal(err)
	}
	bad := p
	bad.Siblings = append([]ProofSibling(nil), p.Siblings...)
	bad.Siblings[0].Side = "up"
	if VerifyProof(root, bad) {
		t.Fatal("bad side")
	}
	bad = p
	bad.Siblings = append([]ProofSibling(nil), p.Siblings...)
	bad.Siblings[0].Hash = "zz"
	if VerifyProof(root, bad) {
		t.Fatal("bad hex")
	}
	bad = p
	bad.Siblings = append([]ProofSibling(nil), p.Siblings...)
	bad.Siblings[0].Hash = "abcd"
	if VerifyProof(root, bad) {
		t.Fatal("short hash")
	}
}

func TestProofUsesOriginalIndexAfterShuffle(t *testing.T) {
	v := vectorByID(t, "v3")
	shuffled := []LeafInput{v.Leaves[2], v.Leaves[0], v.Leaves[1]}
	root, err := Root(shuffled)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Proof(shuffled, 0)
	if err != nil {
		t.Fatal(err)
	}
	if p.Leaf.Path != shuffled[0].Path {
		t.Fatalf("leaf path %s", p.Leaf.Path)
	}
	if !VerifyProof(root, p) {
		t.Fatal("shuffled proof")
	}
}

func TestAlgorithmFileV2Constant(t *testing.T) {
	if AlgorithmFileV2 != "catfish-merkle-file-v2" {
		t.Fatalf("got %s", AlgorithmFileV2)
	}
}

func TestWriteMerkleNestedErrors(t *testing.T) {
	var buf bytes.Buffer
	if err := writeMerkleArray(&buf, []any{uint(1)}); err == nil {
		t.Fatal("array unsupported")
	}
	buf.Reset()
	if err := writeMerkleObject(&buf, map[string]any{"k": uint(1)}); err == nil {
		t.Fatal("object unsupported")
	}
	if err := writeMerkleNumber(&bytes.Buffer{}, json.Number("nope")); err == nil {
		t.Fatal("number error")
	}
	if s, err := formatCanonicalNumber(json.Number("NaN")); err != nil || s != "NaN" {
		t.Fatalf("NaN: %q %v", s, err)
	}
}

func TestSignManifestKeyIDMatchesPublic(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(bytes.NewReader(bytes.Repeat([]byte{9}, 64)))
	if err != nil {
		t.Fatal(err)
	}
	sig := SignManifest(priv, []byte("manifest"))
	pub := ed25519.PublicKey(priv[32:])
	if sig.KeyID != KeyID(pub) || sig.Algorithm != "ed25519" {
		t.Fatalf("sig=%+v", sig)
	}
	if !ed25519.Verify(pub, []byte("manifest"), sig.Bytes) {
		t.Fatal("verify")
	}
}

func TestSingleLeafRootEqualsLeafHash(t *testing.T) {
	v := vectorByID(t, "v1")
	root, err := Root(v.Leaves)
	if err != nil {
		t.Fatal(err)
	}
	if root != LeafHash(v.Leaves[0]) {
		t.Fatal("v1 leaf must equal root")
	}
	p, err := Proof(v.Leaves, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Siblings) != 0 {
		t.Fatalf("siblings %v", p.Siblings)
	}
}

func TestCanonicalJSONWriteSeam(t *testing.T) {
	original := writeMerkleValue
	t.Cleanup(func() { writeMerkleValue = original })
	fail := errors.New("write failure")
	writeMerkleValue = func(*bytes.Buffer, any) error { return fail }
	if _, err := canonicalizeJSONBytes([]byte(`1`)); !errors.Is(err, fail) {
		t.Fatalf("err=%v", err)
	}
}

func TestCanonicalJSONEmptyObjectAndArray(t *testing.T) {
	got, err := CanonicalJSON(map[string]any{})
	if err != nil || string(got) != "{}" {
		t.Fatalf("obj %s %v", got, err)
	}
	got, err = CanonicalJSON([]any{})
	if err != nil || string(got) != "[]" {
		t.Fatalf("arr %s %v", got, err)
	}
}
