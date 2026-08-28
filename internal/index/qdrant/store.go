package qdrant

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/armorking/sepia/internal/index"
)

const ArmName = "qdrant"

var _ index.Store = (*Store)(nil)

func init() {
	index.Register(ArmName, func() index.Store { return New(Config{}) })
}

type Store struct {
	cfg    Config
	client *http.Client
	spec   collectionSpec
	dim    int
	bulk   bool
	closed bool
}

type vectorParams struct {
	Size     int    `json:"size"`
	Distance string `json:"distance"`
	OnDisk   bool   `json:"on_disk,omitempty"`
}

type hnswConfig struct {
	M           int `json:"m"`
	EFConstruct int `json:"ef_construct,omitempty"`
}

type createCollectionBody struct {
	Vectors    vectorParams `json:"vectors"`
	HnswConfig hnswConfig   `json:"hnsw_config"`
}

type payloadIndexBody struct {
	FieldName   string `json:"field_name"`
	FieldSchema string `json:"field_schema"`
}

type searchBody struct {
	Vector      []float32 `json:"vector"`
	Filter      *Filter   `json:"filter,omitempty"`
	Limit       int       `json:"limit"`
	WithPayload bool      `json:"with_payload"`
}

type searchReply struct {
	Result []searchPoint `json:"result"`
}

type searchPoint struct {
	Score   float64        `json:"score"`
	Payload map[string]any `json:"payload"`
}

type collectionReply struct {
	Result collectionResult `json:"result"`
}

type collectionResult struct {
	Status      string `json:"status"`
	PointsCount int64  `json:"points_count"`
}

var payloadIndexes = []payloadIndexBody{
	{FieldName: "doc_id", FieldSchema: "keyword"},
	{FieldName: "source_type", FieldSchema: "keyword"},
	{FieldName: "event_date_start", FieldSchema: "integer"},
	{FieldName: "entities", FieldSchema: "keyword"},
	{FieldName: "content_id", FieldSchema: "keyword"},
}

func New(cfg Config) *Store {
	return &Store{cfg: cfg}
}

func (s *Store) Open(ctx context.Context, cfg index.StoreConfig) error {
	if cfg.Endpoint != "" {
		s.cfg.Endpoint = strings.TrimRight(cfg.Endpoint, "/")
	}
	s.ensureClient()
	code, _, err := s.request(ctx, http.MethodGet, "/readyz", nil, nil)
	if err != nil {
		return fmt.Errorf("qdrant: ready: %w", err)
	}
	if code != http.StatusOK {
		return fmt.Errorf("qdrant: ready status %d", code)
	}
	return nil
}

func (s *Store) EnsureSchema(ctx context.Context, dim int) error {
	s.ensureClient()
	resolved, err := resolveDim(s.cfg, dim)
	if err != nil {
		return err
	}
	s.dim = resolved
	s.spec = collectionSpec{
		Name:        s.cfg.Collection,
		Dim:         resolved,
		Distance:    s.cfg.Distance,
		OnDisk:      s.cfg.OnDisk,
		HNSWM:       s.cfg.HNSWM,
		EFConstruct: s.cfg.EFConstruct,
	}
	if err := s.createCollection(ctx); err != nil {
		return err
	}
	return s.createPayloadIndexes(ctx)
}

func (s *Store) Search(ctx context.Context, q index.Query) ([]index.Hit, error) {
	s.ensureClient()
	if len(q.Vector) == 0 {
		return nil, fmt.Errorf("qdrant: search requires vector")
	}
	payload, err := json.Marshal(searchBody{
		Vector:      q.Vector,
		Filter:      TranslateWithLimit(q, s.cfg.CardinalityLimit).Filter,
		Limit:       firstPositive(q.TopK, 10),
		WithPayload: true,
	})
	if err != nil {
		return nil, err
	}
	body, err := s.requestRetry(ctx, http.MethodPost, s.pointsPath()+"/search", nil, payload)
	if err != nil {
		return nil, err
	}
	return parseHits(body, sourceFor(q.Mode))
}

func (s *Store) Stats(ctx context.Context) (index.Stats, error) {
	s.ensureClient()
	info, err := s.collectionInfo(ctx)
	if err != nil {
		return index.Stats{}, err
	}
	return index.Stats{
		Chunks:     info.Result.PointsCount,
		Documents:  info.Result.PointsCount,
		Dim:        s.dim,
		IndexBytes: info.Result.PointsCount * int64(s.dim) * 4,
	}, nil
}

func (s *Store) Close() error {
	s.closed = true
	s.client = nil
	return nil
}

func (s *Store) Snapshot(ctx context.Context) error {
	s.ensureClient()
	_, err := s.requestRetry(ctx, http.MethodPost, s.collectionPath()+"/snapshots", nil, []byte("{}"))
	return err
}

func (s *Store) createCollection(ctx context.Context) error {
	payload, err := json.Marshal(createCollectionBody{
		Vectors: vectorParams{
			Size:     s.spec.Dim,
			Distance: s.spec.Distance,
			OnDisk:   s.spec.OnDisk,
		},
		HnswConfig: hnswConfig{M: s.spec.HNSWM, EFConstruct: s.spec.EFConstruct},
	})
	if err != nil {
		return err
	}
	code, body, err := s.request(ctx, http.MethodPut, s.collectionPath(), nil, payload)
	if err != nil {
		return err
	}
	if code == http.StatusConflict {
		return nil
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("qdrant: create collection HTTP %d: %s", code, truncate(body))
	}
	return nil
}

func (s *Store) createPayloadIndexes(ctx context.Context) error {
	var acc error
	for _, idx := range payloadIndexes {
		if acc != nil {
			break
		}
		payload, err := json.Marshal(idx)
		if err != nil {
			acc = err
			break
		}
		_, acc = s.requestRetry(ctx, http.MethodPut, s.collectionPath()+"/index", nil, payload)
	}
	return acc
}

func (s *Store) collectionInfo(ctx context.Context) (collectionReply, error) {
	body, err := s.requestRetry(ctx, http.MethodGet, s.collectionPath(), nil, nil)
	if err != nil {
		return collectionReply{}, err
	}
	var reply collectionReply
	if err := json.Unmarshal(body, &reply); err != nil {
		return collectionReply{}, fmt.Errorf("qdrant: collection info: %w", err)
	}
	return reply, nil
}

func (s *Store) ensureClient() {
	s.cfg = applyDefaults(s.cfg)
	s.cfg.Endpoint = strings.TrimRight(s.cfg.Endpoint, "/")
	if s.client != nil {
		return
	}
	if s.cfg.HTTPClient != nil {
		s.client = s.cfg.HTTPClient
		return
	}
	s.client = &http.Client{Timeout: s.cfg.Timeout}
}

func (s *Store) collectionPath() string {
	return "/collections/" + url.PathEscape(s.cfg.Collection)
}

func (s *Store) pointsPath() string {
	return s.collectionPath() + "/points"
}

func (s *Store) requestRetry(ctx context.Context, method, path string, q url.Values, payload []byte) ([]byte, error) {
	var last error
	attempts := s.cfg.Retries + 1
	for i := 0; i < attempts; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if i > 0 {
			if err := s.cfg.Sleep(ctx, backoff(i)); err != nil {
				return nil, err
			}
		}
		code, body, err := s.request(ctx, method, path, q, payload)
		if err != nil {
			last = err
			continue
		}
		if code >= 200 && code < 300 {
			return body, nil
		}
		last = fmt.Errorf("qdrant HTTP %d: %s", code, truncate(body))
		if !retryable(code) {
			return nil, last
		}
	}
	return nil, last
}

func (s *Store) request(ctx context.Context, method, path string, q url.Values, payload []byte) (int, []byte, error) {
	u := s.cfg.Endpoint + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rdr io.Reader
	if payload != nil {
		rdr = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rdr)
	if err != nil {
		return 0, nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, data, nil
}

func retryable(code int) bool {
	return code == http.StatusTooManyRequests || code >= 500
}

func backoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > 8 {
		attempt = 8
	}
	return time.Duration(1<<uint(attempt-1)) * 5 * time.Millisecond
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func parseHits(data []byte, source string) ([]index.Hit, error) {
	var reply searchReply
	if err := json.Unmarshal(data, &reply); err != nil {
		return nil, fmt.Errorf("qdrant: search body: %w", err)
	}
	hits := make([]index.Hit, 0, len(reply.Result))
	for _, p := range reply.Result {
		hits = append(hits, index.Hit{
			ChunkID: payloadString(p.Payload, "chunk_id"),
			DocID:   payloadString(p.Payload, "doc_id"),
			Score:   p.Score,
			Source:  source,
		})
	}
	return hits, nil
}

func payloadString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok {
		return ""
	}
	s, _ := v.(string)
	return s
}

func sourceFor(mode string) string {
	if mode == "hybrid" {
		return "qdrant-dense-keyword"
	}
	return "qdrant-dense"
}

func pointID(chunkID string) string {
	sum := sha256.Sum256([]byte(chunkID))
	sum[6] = (sum[6] & 0x0f) | 0x50
	sum[8] = (sum[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}

func truncate(b []byte) string {
	if len(b) <= 200 {
		return string(b)
	}
	return string(b[:200])
}
