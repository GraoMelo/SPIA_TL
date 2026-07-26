// Package yara provides an optional, hash-pinned subprocess scanner.
package yara

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/armorking/sepia/internal/adapter"
	"github.com/armorking/sepia/internal/domain"
)

var (
	yaraOpen = os.Open
	yaraCopy = io.Copy
)

type Object struct {
	ObjectID string `json:"object_id"`
	Path     string `json:"path"`
	SHA256   string `json:"sha256"`
	Size     int64  `json:"size"`
	Selected bool   `json:"-"`
}

type Match struct {
	ObjectID      string   `json:"object_id"`
	RulesetSHA256 string   `json:"ruleset_sha256"`
	RuleIDs       []string `json:"rule_ids"`
}

type Config struct {
	Runner        *adapter.Runner
	RulesetPath   string
	RulesetSHA256 string
	JobID         string
	OperationID   string
	SepiaVersion  string
}

type Gateway struct{ config Config }

type Result struct {
	Matches []Match
	Receipt domain.ReceiptRecord
}

type scanRequest struct {
	Protocol      string   `json:"protocol"`
	RulesetPath   string   `json:"ruleset_path"`
	RulesetSHA256 string   `json:"ruleset_sha256"`
	Objects       []Object `json:"objects"`
}

type scanResponse struct {
	Matches []Match `json:"matches"`
}

func New(config Config) (*Gateway, error) {
	if config.Runner != nil {
		if config.RulesetPath == "" || len(config.RulesetSHA256) != 64 {
			return nil, errors.New("enabled YARA gateway requires ruleset path and SHA-256")
		}
	}
	return &Gateway{config: config}, nil
}

func (g *Gateway) Scan(ctx context.Context, objects []Object) (Result, error) {
	selected := make([]Object, 0, len(objects))
	for _, object := range objects {
		if object.Selected {
			object.Selected = false
			selected = append(selected, object)
		}
	}
	request := scanRequest{Protocol: "sepia-yara-jsonl-v1", RulesetPath: g.config.RulesetPath, RulesetSHA256: g.config.RulesetSHA256, Objects: selected}
	encoded, _ := json.Marshal(request)
	inputHash := hashBytes(encoded)
	if len(selected) == 0 || g.config.Runner == nil {
		warning := "YARA subprocess disabled"
		if len(selected) == 0 {
			warning = "no objects selected for YARA scan"
		}
		return Result{Receipt: g.receipt(inputHash, "skipped", 0, []string{warning})}, nil
	}
	actual, err := hashFile(g.config.RulesetPath)
	if err != nil {
		return Result{}, fmt.Errorf("verify YARA ruleset: %w", err)
	}
	if actual != g.config.RulesetSHA256 {
		return Result{}, fmt.Errorf("YARA ruleset SHA-256 mismatch: got %s", actual)
	}
	output, err := g.config.Runner.Run(ctx, []any{request})
	if err != nil {
		return Result{}, fmt.Errorf("run YARA adapter: %w", err)
	}
	if len(output.Messages) != 1 {
		return Result{}, fmt.Errorf("YARA adapter returned %d responses", len(output.Messages))
	}
	var response scanResponse
	if err := json.Unmarshal(output.Messages[0], &response); err != nil {
		return Result{}, fmt.Errorf("decode YARA response: %w", err)
	}
	allowed := make(map[string]bool, len(selected))
	for _, object := range selected {
		allowed[object.ObjectID] = true
	}
	for _, match := range response.Matches {
		if !allowed[match.ObjectID] {
			return Result{}, fmt.Errorf("YARA returned unselected object %q", match.ObjectID)
		}
		if match.RulesetSHA256 != g.config.RulesetSHA256 {
			return Result{}, fmt.Errorf("YARA returned an unexpected ruleset hash for %q", match.ObjectID)
		}
	}
	return Result{Matches: response.Matches, Receipt: g.receipt(inputHash, "scanned", int64(len(response.Matches)), nil)}, nil
}

func (g *Gateway) receipt(inputHash, status string, count int64, warnings []string) domain.ReceiptRecord {
	return domain.ReceiptRecord{
		SchemaVersion: domain.ReceiptSchemaVersion, ReceiptID: hashBytes([]byte(inputHash + "\x00" + status)),
		JobID: g.config.JobID, OperationID: g.config.OperationID, Stage: "yara",
		Status: status, InputHash: inputHash, RecordsWritten: count,
		CompletedAtUTC: time.Now().UTC(), SepiaVersion: g.config.SepiaVersion,
		Warnings: warnings,
	}
}

func hashFile(path string) (string, error) {
	file, err := yaraOpen(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := yaraCopy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func hashBytes(value []byte) string {
	hash := sha256.Sum256(value)
	return hex.EncodeToString(hash[:])
}
