package bundle

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
)

const AlgorithmFileV2 = "catfish-merkle-file-v2"

const emptyTreeRootHex = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

type LeafInput struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type MerkleProof struct {
	Index    int            `json:"index"`
	Leaf     LeafInput      `json:"leaf"`
	Siblings []ProofSibling `json:"siblings"`
}

type ProofSibling struct {
	Side string `json:"side"`
	Hash string `json:"hash"`
}

type Signature struct {
	Algorithm string
	KeyID     string
	Bytes     []byte
}

var errMerkleIndex = errors.New("merkle proof index out of range")

var writeMerkleValue = writeMerkleJSON

func CanonicalJSON(v any) ([]byte, error) {
	if leaf, ok := v.(LeafInput); ok {
		return canonicalLeaf(leaf), nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return canonicalizeJSONBytes(raw)
}

func LeafHash(in LeafInput) [32]byte {
	canon := canonicalLeaf(in)
	buf := make([]byte, 1+len(canon))
	buf[0] = 0x00
	copy(buf[1:], canon)
	return sha256.Sum256(buf)
}

func NodeHash(left, right [32]byte) [32]byte {
	buf := make([]byte, 1+2*sha256.Size)
	buf[0] = 0x01
	copy(buf[1:33], left[:])
	copy(buf[33:], right[:])
	return sha256.Sum256(buf)
}

func Root(leaves []LeafInput) ([32]byte, error) {
	if len(leaves) == 0 {
		return sha256.Sum256(nil), nil
	}
	return merkleRoot(leafHashes(sortLeaves(leaves))), nil
}

func Proof(leaves []LeafInput, i int) (MerkleProof, error) {
	if i < 0 || i >= len(leaves) {
		return MerkleProof{}, errMerkleIndex
	}
	order := sortedOrder(leaves)
	hashes := make([][32]byte, len(order))
	pos := 0
	for k, orig := range order {
		hashes[k] = LeafHash(leaves[orig])
		if orig == i {
			pos = k
		}
	}
	return MerkleProof{Index: pos, Leaf: leaves[i], Siblings: proofSiblings(hashes, pos)}, nil
}

func VerifyProof(root [32]byte, p MerkleProof) bool {
	current := LeafHash(p.Leaf)
	for _, sib := range p.Siblings {
		next, ok := combineSibling(current, sib)
		if !ok {
			return false
		}
		current = next
	}
	return current == root
}

func SignManifest(priv ed25519.PrivateKey, manifestBytes []byte) Signature {
	pub := ed25519.PublicKey(priv[len(priv)-ed25519.PublicKeySize:])
	return Signature{
		Algorithm: "ed25519",
		KeyID:     KeyID(pub),
		Bytes:     ed25519.Sign(priv, manifestBytes),
	}
}

func KeyID(pub ed25519.PublicKey) string {
	sum := sha256.Sum256([]byte(pub))
	return hex.EncodeToString(sum[:])
}

func canonicalLeaf(in LeafInput) []byte {
	var out bytes.Buffer
	out.WriteString(`{"path":`)
	writeMerkleString(&out, in.Path)
	out.WriteString(`,"sha256":`)
	writeMerkleString(&out, in.SHA256)
	out.WriteString(`,"size":`)
	out.WriteString(strconv.FormatInt(in.Size, 10))
	out.WriteByte('}')
	return out.Bytes()
}

func canonicalizeJSONBytes(raw []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := writeMerkleValue(&out, value); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func writeMerkleJSON(out *bytes.Buffer, value any) error {
	switch v := value.(type) {
	case nil:
		out.WriteString("null")
	case bool:
		writeMerkleBool(out, v)
	case json.Number:
		return writeMerkleNumber(out, v)
	case string:
		writeMerkleString(out, v)
	case []any:
		return writeMerkleArray(out, v)
	case map[string]any:
		return writeMerkleObject(out, v)
	default:
		return fmt.Errorf("unsupported JSON value %T", value)
	}
	return nil
}

func writeMerkleBool(out *bytes.Buffer, v bool) {
	if v {
		out.WriteString("true")
		return
	}
	out.WriteString("false")
}

func writeMerkleNumber(out *bytes.Buffer, n json.Number) error {
	s, err := formatCanonicalNumber(n)
	if err != nil {
		return err
	}
	out.WriteString(s)
	return nil
}

func formatCanonicalNumber(n json.Number) (string, error) {
	if i, err := n.Int64(); err == nil {
		return strconv.FormatInt(i, 10), nil
	}
	f, err := n.Float64()
	if err != nil {
		return "", err
	}
	if isCanonicalInt(f) {
		return strconv.FormatInt(int64(f), 10), nil
	}
	return n.String(), nil
}

func isCanonicalInt(f float64) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0) && f == math.Trunc(f) && f >= math.MinInt64 && f <= math.MaxInt64
}

func writeMerkleString(out *bytes.Buffer, s string) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	out.Write(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
}

func writeMerkleArray(out *bytes.Buffer, items []any) error {
	out.WriteByte('[')
	for i, item := range items {
		if i > 0 {
			out.WriteByte(',')
		}
		if err := writeMerkleJSON(out, item); err != nil {
			return err
		}
	}
	out.WriteByte(']')
	return nil
}

func writeMerkleObject(out *bytes.Buffer, obj map[string]any) error {
	keys := make([]string, 0, len(obj))
	for key := range obj {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out.WriteByte('{')
	for i, key := range keys {
		if i > 0 {
			out.WriteByte(',')
		}
		writeMerkleString(out, key)
		out.WriteByte(':')
		if err := writeMerkleJSON(out, obj[key]); err != nil {
			return err
		}
	}
	out.WriteByte('}')
	return nil
}

func sortLeaves(leaves []LeafInput) []LeafInput {
	out := make([]LeafInput, len(leaves))
	copy(out, leaves)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Path < out[j].Path
	})
	return out
}

func sortedOrder(leaves []LeafInput) []int {
	order := make([]int, len(leaves))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		return leaves[order[i]].Path < leaves[order[j]].Path
	})
	return order
}

func leafHashes(leaves []LeafInput) [][32]byte {
	hashes := make([][32]byte, len(leaves))
	for i, leaf := range leaves {
		hashes[i] = LeafHash(leaf)
	}
	return hashes
}

func merkleRoot(nodes [][32]byte) [32]byte {
	for len(nodes) > 1 {
		nodes = hashPairs(padOddLevel(nodes))
	}
	return nodes[0]
}

func padOddLevel(nodes [][32]byte) [][32]byte {
	if len(nodes)%2 == 0 {
		return nodes
	}
	padded := make([][32]byte, len(nodes)+1)
	copy(padded, nodes)
	padded[len(nodes)] = nodes[len(nodes)-1]
	return padded
}

func hashPairs(nodes [][32]byte) [][32]byte {
	next := make([][32]byte, len(nodes)/2)
	for i := 0; i < len(nodes); i += 2 {
		next[i/2] = NodeHash(nodes[i], nodes[i+1])
	}
	return next
}

func proofSiblings(nodes [][32]byte, index int) []ProofSibling {
	var siblings []ProofSibling
	for len(nodes) > 1 {
		nodes = padOddLevel(nodes)
		siblings = append(siblings, siblingAt(nodes, index))
		index /= 2
		nodes = hashPairs(nodes)
	}
	return siblings
}

func siblingAt(nodes [][32]byte, index int) ProofSibling {
	if index%2 == 0 {
		return ProofSibling{Side: "right", Hash: hex.EncodeToString(nodes[index+1][:])}
	}
	return ProofSibling{Side: "left", Hash: hex.EncodeToString(nodes[index-1][:])}
}

func combineSibling(current [32]byte, sib ProofSibling) ([32]byte, bool) {
	raw, err := hex.DecodeString(sib.Hash)
	if err != nil || len(raw) != sha256.Size {
		return [32]byte{}, false
	}
	var other [32]byte
	copy(other[:], raw)
	switch sib.Side {
	case "left":
		return NodeHash(other, current), true
	case "right":
		return NodeHash(current, other), true
	default:
		return [32]byte{}, false
	}
}
