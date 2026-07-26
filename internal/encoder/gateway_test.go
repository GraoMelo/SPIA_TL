package encoder

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/adapter"
	"github.com/armorking/sepia/internal/domain"
)

func TestGatewayBatchesCanonicalInputAndReceipts(t *testing.T) {
	runner := encoderRunner(t, "success")
	gateway, err := New(Config{Runner: runner, ModelID: "model", ModelSHA256: strings.Repeat("a", 64), BatchSize: 2, MaxRetries: 1, BreakerFailures: 2, BreakerCooldown: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	events := []domain.EventRecord{
		{EventID: "e1", HostID: "h", Description: "first", SourceSHA256: "RAW-HASH", Extensions: map[string]string{"raw": "SECRET"}, RawReference: domain.RawReference{ArtifactID: "raw"}},
		{EventID: "e2", Description: "second"}, {EventID: "e3", Description: "third"},
	}
	result, err := gateway.Enrich(context.Background(), events)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Enrichments) != 3 || len(result.Receipts) != 2 {
		t.Fatalf("unexpected result sizes: enrichments=%d receipts=%d", len(result.Enrichments), len(result.Receipts))
	}
	for _, receipt := range result.Receipts {
		if receipt.Status != "enriched" || receipt.InputHash == "" {
			t.Fatalf("invalid receipt: %+v", receipt)
		}
	}
}

func TestGatewayFallbackAndCircuitBreaker(t *testing.T) {
	gateway, err := New(Config{Runner: encoderRunner(t, "fail"), ModelID: "model", ModelSHA256: strings.Repeat("a", 64), BatchSize: 1, MaxRetries: 1, BreakerFailures: 1, BreakerCooldown: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		result, err := gateway.Enrich(context.Background(), []domain.EventRecord{{EventID: fmt.Sprintf("e%d", i)}})
		if err != nil || result.Receipts[0].Status != "fallback" || result.Enrichments[0].Status != "unavailable" {
			t.Fatalf("fallback failed: result=%+v err=%v", result, err)
		}
	}
}

func encoderRunner(t *testing.T, mode string) *adapter.Runner {
	t.Helper()
	executable, _ := os.Executable()
	content, _ := os.ReadFile(executable)
	hash := sha256.Sum256(content)
	runner, err := adapter.New(adapter.Config{Executable: executable, ExpectedSHA256: hex.EncodeToString(hash[:]), Args: []string{"-test.run=TestEncoderHelperProcess", "--", mode}, Timeout: 2 * time.Second, MaxMessageBytes: 1 << 20, MaxStderrBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	return runner
}

func TestEncoderHelperProcess(t *testing.T) {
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
		os.Exit(4)
	}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		if strings.Contains(scanner.Text(), "raw_reference") || strings.Contains(scanner.Text(), "RAW-HASH") || strings.Contains(scanner.Text(), "SECRET") {
			os.Exit(5)
		}
		var request batchRequest
		if json.Unmarshal(scanner.Bytes(), &request) != nil {
			os.Exit(6)
		}
		if mode == "none" {
			continue
		}
		if mode == "malformed" {
			_, _ = os.Stdout.WriteString("[]\n")
			continue
		}
		response := batchResponse{Enrichments: make([]domain.EnrichmentRecord, len(request.Events))}
		for i, event := range request.Events {
			encoded, _ := json.Marshal(event)
			response.Enrichments[i] = domain.EnrichmentRecord{EventID: event.EventID, ModelID: request.ModelID, ModelSHA256: request.ModelSHA256, InputSHA256: sum(encoded), Status: "ok"}
		}
		if mode == "bad-id" {
			response.Enrichments[0].EventID = "other"
		}
		if mode == "bad-model" {
			response.Enrichments[0].ModelID = "other"
		}
		if mode == "bad-hash" {
			response.Enrichments[0].InputSHA256 = "other"
		}
		_ = json.NewEncoder(os.Stdout).Encode(response)
	}
	os.Exit(0)
}
