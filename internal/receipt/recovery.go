package receipt

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/workspace"
)

type RecoveryOptions struct {
	DryRun bool
}

type RecoveryIssue struct {
	Path   string `json:"path"`
	Kind   string `json:"kind"`
	Detail string `json:"detail,omitempty"`
	Action string `json:"action"`
}

type RecoveryReport struct {
	ReceiptsVerified int             `json:"receipts_verified"`
	OutputsVerified  int             `json:"outputs_verified"`
	Issues           []RecoveryIssue `json:"issues,omitempty"`
}

// Recover audits receipts, hashes, orphan outputs and temporary files. Only incomplete
// temporary files are removable, and only when DryRun is false; valid output is never deleted.
func Recover(layout workspace.Layout, opts RecoveryOptions) (RecoveryReport, error) {
	var report RecoveryReport
	referenced := make(map[string]bool)
	err := walkDir(layout.Receipts, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || filepath.Ext(path) != ".json" {
			return nil
		}
		f, err := open(path)
		if err != nil {
			return err
		}
		var record domain.ReceiptRecord
		decodeErr := json.NewDecoder(f).Decode(&record)
		_ = f.Close()
		if decodeErr != nil {
			report.Issues = append(report.Issues, RecoveryIssue{Path: path, Kind: "invalid_receipt", Detail: decodeErr.Error(), Action: "manual_review"})
			return nil
		}
		output := filepath.Clean(filepath.Join(layout.Root, filepath.FromSlash(record.OutputPath)))
		root := filepath.Clean(layout.Root) + string(os.PathSeparator)
		if !strings.HasPrefix(output, root) {
			report.Issues = append(report.Issues, RecoveryIssue{Path: path, Kind: "unsafe_output_path", Action: "manual_review"})
			return nil
		}
		referenced[output] = true
		actual, err := fileSHA256(output)
		if err != nil {
			report.Issues = append(report.Issues, RecoveryIssue{Path: output, Kind: "missing_output", Detail: err.Error(), Action: "reprocess"})
			return nil
		}
		if !strings.EqualFold(actual, record.OutputHash) {
			report.Issues = append(report.Issues, RecoveryIssue{Path: output, Kind: "hash_mismatch", Action: "quarantine"})
			return nil
		}
		report.ReceiptsVerified++
		return nil
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return report, fmt.Errorf("scan receipts: %w", err)
	}
	err = walkDir(layout.Data, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		switch {
		case strings.HasSuffix(entry.Name(), ".jsonl"):
			if _, err := fileSHA256(path); err != nil {
				return err
			}
			report.OutputsVerified++
			if !referenced[filepath.Clean(path)] {
				report.Issues = append(report.Issues, RecoveryIssue{Path: path, Kind: "orphan_output", Action: "preserve"})
			}
		case strings.HasSuffix(entry.Name(), ".tmp"):
			valid, detail := validJSONL(path)
			if valid {
				report.Issues = append(report.Issues, RecoveryIssue{Path: path, Kind: "complete_temporary", Action: "preserve"})
			} else {
				action := "would_remove"
				if !opts.DryRun {
					if err := remove(path); err != nil {
						return err
					}
					action = "removed"
				}
				report.Issues = append(report.Issues, RecoveryIssue{Path: path, Kind: "incomplete_temporary", Detail: detail, Action: action})
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return report, fmt.Errorf("scan outputs: %w", err)
	}
	return report, nil
}

func validJSONL(path string) (bool, string) {
	f, err := open(path)
	if err != nil {
		return false, err.Error()
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	count := 0
	for scanner.Scan() {
		if !json.Valid(scanner.Bytes()) {
			return false, fmt.Sprintf("invalid JSON at line %d", count+1)
		}
		count++
	}
	if err := scanner.Err(); err != nil {
		return false, err.Error()
	}
	if count == 0 {
		return false, "empty temporary file"
	}
	return true, ""
}
