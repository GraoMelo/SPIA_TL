package receipt

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/workspace"
)

const StageMarkerSchemaVersion = "sepia-stage-marker-v1"

type StageMarker struct {
	SchemaVersion  string    `json:"schema_version"`
	Stage          string    `json:"stage"`
	InputHash      string    `json:"input_hash"`
	OutputHash     string    `json:"output_hash"`
	RecordsWritten int64     `json:"records_written"`
	ReceiptIDs     []string  `json:"receipt_ids"`
	Warnings       []string  `json:"warnings,omitempty"`
	CompletedAtUTC time.Time `json:"completed_at_utc"`
}

func MarkerPath(layout workspace.Layout, stage string) string {
	return filepath.Join(layout.State, "stages", stage+".json")
}

func CommitStage(layout workspace.Layout, stage, inputHash string, records []domain.ReceiptRecord, warnings []string) (StageMarker, error) {
	marker := markerFor(stage, inputHash, records)
	marker.Warnings = append([]string(nil), warnings...)
	marker.CompletedAtUTC = time.Now().UTC()
	path := MarkerPath(layout, stage)
	if existing, err := ReadStage(layout, stage, inputHash); err == nil {
		if existing.OutputHash != marker.OutputHash || existing.RecordsWritten != marker.RecordsWritten {
			return StageMarker{}, fmt.Errorf("%w: stage marker %s", ErrDivergentOutput, stage)
		}
		return existing, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return StageMarker{}, err
	}
	if err := writeJSONAtomic(path, marker, 0o600); err != nil {
		return StageMarker{}, err
	}
	return marker, nil
}

func ReadStage(layout workspace.Layout, stage, inputHash string) (StageMarker, error) {
	path := MarkerPath(layout, stage)
	f, err := open(path)
	if err != nil {
		return StageMarker{}, err
	}
	defer f.Close()
	var marker StageMarker
	if err := json.NewDecoder(f).Decode(&marker); err != nil {
		return StageMarker{}, fmt.Errorf("%w: decode stage marker %s: %v", ErrDivergentOutput, stage, err)
	}
	if marker.SchemaVersion != StageMarkerSchemaVersion || marker.Stage != stage || !strings.EqualFold(marker.InputHash, inputHash) {
		return StageMarker{}, fmt.Errorf("%w: invalid input or schema for stage marker %s", ErrDivergentOutput, stage)
	}
	records := make([]domain.ReceiptRecord, 0, len(marker.ReceiptIDs))
	for _, id := range marker.ReceiptIDs {
		record, err := ReadReceipt(layout, id)
		if err != nil {
			return StageMarker{}, fmt.Errorf("%w: stage %s receipt %s: %v", ErrDivergentOutput, stage, id, err)
		}
		records = append(records, record)
	}
	expected := markerFor(stage, inputHash, records)
	if expected.OutputHash != marker.OutputHash || expected.RecordsWritten != marker.RecordsWritten {
		return StageMarker{}, fmt.Errorf("%w: stage marker aggregate mismatch for %s", ErrDivergentOutput, stage)
	}
	return marker, nil
}

func ReadReceipt(layout workspace.Layout, id string) (domain.ReceiptRecord, error) {
	f, err := open(filepath.Join(layout.Receipts, id+".json"))
	if err != nil {
		return domain.ReceiptRecord{}, err
	}
	defer f.Close()
	var record domain.ReceiptRecord
	if err := json.NewDecoder(f).Decode(&record); err != nil {
		return record, fmt.Errorf("%w: decode receipt %s: %v", ErrDivergentOutput, id, err)
	}
	if record.SchemaVersion != domain.ReceiptSchemaVersion || record.ReceiptID != id || record.OutputPath == "" {
		return record, fmt.Errorf("%w: invalid receipt %s", ErrDivergentOutput, id)
	}
	output := filepath.Clean(filepath.Join(layout.Root, filepath.FromSlash(record.OutputPath)))
	root := filepath.Clean(layout.Root) + string(os.PathSeparator)
	if !strings.HasPrefix(output, root) {
		return record, fmt.Errorf("%w: unsafe receipt output %s", ErrDivergentOutput, record.OutputPath)
	}
	actual, err := fileSHA256(output)
	if err != nil || !strings.EqualFold(actual, record.OutputHash) {
		return record, fmt.Errorf("%w: receipt output verification failed for %s", ErrDivergentOutput, record.OutputPath)
	}
	return record, nil
}

func markerFor(stage, inputHash string, records []domain.ReceiptRecord) StageMarker {
	ordered := append([]domain.ReceiptRecord(nil), records...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].OutputPath < ordered[j].OutputPath })
	marker := StageMarker{SchemaVersion: StageMarkerSchemaVersion, Stage: stage, InputHash: inputHash}
	parts := []string{stage, inputHash}
	for _, record := range ordered {
		marker.ReceiptIDs = append(marker.ReceiptIDs, record.ReceiptID)
		marker.RecordsWritten += record.RecordsWritten
		parts = append(parts, record.OutputPath, strings.ToLower(record.OutputHash), strconv.FormatInt(record.RecordsWritten, 10))
	}
	marker.OutputHash = workspace.StableID(parts...)
	return marker
}
