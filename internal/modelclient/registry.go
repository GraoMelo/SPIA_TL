package modelclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"sort"
	"strings"
)

const (
	ModelEmbedMini  = "sepia-embed-mini"
	ModelEmbedMulti = "sepia-embed-multi"
	ModelNER        = "sepia-ner"
	ModelDoctype    = "sepia-doctype"

	TypeEmbedding              = "embedding"
	TypeTokenClassification    = "token_classification"
	TypeSequenceClassification = "sequence_classification"
)

type Entry struct {
	ModelID  string
	Dim      int
	SHA256   string
	Type     string
	Endpoint string
}

type RuntimeHealth struct {
	Dim int `json:"dim"`
}

type Registry struct {
	byID map[string]Entry
}

func NewRegistry(entries []Entry) *Registry {
	byID := make(map[string]Entry, len(entries))
	for _, e := range entries {
		byID[e.ModelID] = e
	}
	return &Registry{byID: byID}
}

func DefaultRegistry() *Registry {
	return NewRegistry([]Entry{
		{ModelID: ModelEmbedMini, Dim: 384, Type: TypeEmbedding, Endpoint: "http://127.0.0.1:8080",
			SHA256: "0d12e8bf7590facb95219e5470c20fb85617ab09831630dbbbd4d32e671b4fe0"},
		{ModelID: ModelEmbedMulti, Dim: 1024, Type: TypeEmbedding, Endpoint: "http://127.0.0.1:8081"},
		{ModelID: ModelNER, Dim: 0, Type: TypeTokenClassification, Endpoint: "http://127.0.0.1:8082",
			SHA256: "60c7ef3dd210f2e86a19f35027ffff629a74914875aa995e28452293cd69f1ef"},
		{ModelID: ModelDoctype, Dim: 0, Type: TypeSequenceClassification, Endpoint: "http://127.0.0.1:8083"},
	})
}

func (r *Registry) Names() []string {
	names := make([]string, 0, len(r.byID))
	for id := range r.byID {
		names = append(names, id)
	}
	sort.Strings(names)
	return names
}

func (r *Registry) Get(id string) (Entry, bool) {
	e, ok := r.byID[id]
	return e, ok
}

func (r *Registry) lookup(id string) (Entry, error) {
	e, ok := r.Get(id)
	if !ok {
		return Entry{}, fmt.Errorf("modelclient: unknown model_id %q", id)
	}
	return e, nil
}

func (r *Registry) ValidateDim(id string, reported int) error {
	e, err := r.lookup(id)
	if err != nil {
		return err
	}
	return matchDim(e, reported)
}

func matchDim(e Entry, reported int) error {
	if e.Dim != reported {
		return fmt.Errorf("modelclient: dim mismatch for %s: declared %d health %d", e.ModelID, e.Dim, reported)
	}
	return nil
}

func (r *Registry) VerifyArtifact(id, path string) error {
	e, err := r.lookup(id)
	if err != nil {
		return err
	}
	return verifySHA(e, path)
}

func verifySHA(e Entry, path string) error {
	sum, err := fileSHA256(path)
	if err != nil {
		return fmt.Errorf("modelclient: open artifact for %s: %w", e.ModelID, err)
	}
	if e.SHA256 == "" || !strings.EqualFold(sum, e.SHA256) {
		return fmt.Errorf("modelclient: model_sha256 mismatch for %s: disk %s registry %s", e.ModelID, sum, e.SHA256)
	}
	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func ParseHealth(body []byte) (RuntimeHealth, error) {
	var h RuntimeHealth
	if err := json.Unmarshal(body, &h); err != nil {
		return RuntimeHealth{}, fmt.Errorf("modelclient: health body: %w", err)
	}
	if h.Dim <= 0 {
		return RuntimeHealth{}, fmt.Errorf("modelclient: health missing dim")
	}
	return h, nil
}

func FetchHealth(ctx context.Context, endpoint string, client *http.Client) (RuntimeHealth, error) {
	if client == nil {
		client = http.DefaultClient
	}
	url := strings.TrimRight(endpoint, "/") + "/health"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return RuntimeHealth{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return RuntimeHealth{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return RuntimeHealth{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return RuntimeHealth{}, fmt.Errorf("modelclient: health status %d", resp.StatusCode)
	}
	return ParseHealth(data)
}

func (r *Registry) CheckRuntime(ctx context.Context, id string, client *http.Client) error {
	e, err := r.lookup(id)
	if err != nil {
		return err
	}
	h, err := FetchHealth(ctx, e.Endpoint, client)
	if err != nil {
		return err
	}
	return matchDim(e, h.Dim)
}

func (r *Registry) Open(ctx context.Context, id, artifact string, client *http.Client) error {
	if err := r.VerifyArtifact(id, artifact); err != nil {
		return err
	}
	return r.CheckRuntime(ctx, id, client)
}

func TruncateMatryoshka(v []float32, dim int) ([]float32, error) {
	if dim < 1 || dim > len(v) {
		return nil, fmt.Errorf("modelclient: matryoshka dim %d out of range 1..%d", dim, len(v))
	}
	out := make([]float32, dim)
	copy(out, v[:dim])
	normalizeL2(out)
	return out, nil
}

func normalizeL2(v []float32) {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	norm := math.Sqrt(sum)
	if norm == 0 {
		v[0] = 1
		return
	}
	inv := float32(1 / norm)
	for i := range v {
		v[i] *= inv
	}
}
