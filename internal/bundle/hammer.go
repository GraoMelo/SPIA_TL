package bundle

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/domain"
)

type hammerManifest struct {
	Version           string `json:"version"`
	CaseID            string `json:"case_id"`
	Profile           string `json:"profile"`
	ResourceIntensity string `json:"resource_intensity"`
	BundleID          string `json:"bundle_id"`
	CollectionSummary struct {
		TotalArtifacts int   `json:"total_artifacts"`
		TotalBytes     int64 `json:"total_bytes"`
	} `json:"collection_summary"`
}

var bundleWalkDir = filepath.WalkDir
var bundleRelative = filepath.Rel

// ValidateHammer inventories the unsigned legacy Hammer directory. Support
// does not elevate its contents to verified evidence.
func ValidateHammer(ctx context.Context, root string, cfg config.Config) (Result, error) {
	manifestPath := filepath.Join(root, "manifest.json")
	manifestBytes, err := bundleReadFile(manifestPath)
	if err != nil {
		return Result{}, fmt.Errorf("read Hammer manifest: %w", err)
	}
	if int64(len(manifestBytes)) > cfg.MaxManifestBytes {
		return Result{}, errors.New("Hammer manifest exceeds limit")
	}
	var manifest hammerManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return Result{}, fmt.Errorf("decode Hammer manifest: %w", err)
	}
	if manifest.Version != "1.0" || manifest.BundleID == "" || manifest.CaseID == "" {
		return Result{}, errors.New("unsupported Hammer manifest")
	}
	result := Result{
		Root:       root,
		Package:    ComponentValidation{State: StateUntrusted, Detail: "directory has no signed package hash"},
		Manifest:   ComponentValidation{State: StateVerified, Detail: "legacy Hammer v1.0 manifest parsed"},
		Signature:  ComponentValidation{State: StateMissing, Detail: "Hammer does not sign its manifest"},
		Payload:    ComponentValidation{State: StateUntrusted, Detail: "Hammer manifest has no per-artifact hashes"},
		Collection: ComponentValidation{State: StatePartial, Detail: "collection totals are producer claims"},
		Custody:    ComponentValidation{State: StateMissing}, Trust: domain.TrustUnknown,
		ManifestInfo: ManifestSummary{Version: manifest.Version, Schema: "octopus-hammer-v1", CaseID: manifest.CaseID, BundleID: manifest.BundleID, Profile: manifest.Profile, ToolName: "octopus-hammer", ArtifactsLogged: manifest.CollectionSummary.TotalArtifacts},
	}
	type treeEntry struct {
		rel, hash string
		size      int64
	}
	var entries []treeEntry
	folded := make(map[string][]string)
	err = bundleWalkDir(root, func(current string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := bundleRelative(root, current)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		result.ArchiveEntries++
		if cfg.MaxBundleEntries >= 0 && result.ArchiveEntries > cfg.MaxBundleEntries {
			return errors.New("Hammer directory exceeds entry limit")
		}
		if len(rel) > cfg.MaxPathLength {
			return fmt.Errorf("Hammer path exceeds limit: %q", rel)
		}
		folded[strings.ToLower(rel)] = append(folded[strings.ToLower(rel)], rel)
		if entry.Type()&os.ModeSymlink != 0 {
			result.Inventory = append(result.Inventory, domain.ArtifactRecord{ArtifactID: hammerArtifactID(manifest.BundleID, rel, ""), BundleID: manifest.BundleID, Family: "hammer", OriginalPath: rel, Status: "symlink_skipped", VerificationState: "untrusted"})
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported Hammer special file %q", rel)
		}
		if info.Size() > cfg.MaxSinglePayloadBytes {
			return fmt.Errorf("Hammer file exceeds payload limit: %q", rel)
		}
		hash, err := hashRegularFile(current)
		if err != nil {
			return err
		}
		entries = append(entries, treeEntry{rel: rel, hash: hash, size: info.Size()})
		if rel != "manifest.json" && rel != "audit.json" {
			result.Inventory = append(result.Inventory, domain.ArtifactRecord{ArtifactID: hammerArtifactID(manifest.BundleID, rel, hash), BundleID: manifest.BundleID, Family: "hammer", OriginalPath: rel, TargetPath: current, ObjectID: hash, Size: info.Size(), SHA256: hash, Status: "collected", VerificationState: "untrusted"})
			result.PayloadFiles++
			result.PayloadBytes += info.Size()
		}
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].rel < entries[j].rel })
	treeHash := sha256.New()
	for _, entry := range entries {
		fmt.Fprintf(treeHash, "%d:%s%d:%s%d:%d", len(entry.rel), entry.rel, len(entry.hash), entry.hash, entry.size, 0)
	}
	result.SHA256 = hex.EncodeToString(treeHash.Sum(nil))
	result.CaseCollisions = collisionList(folded)
	sort.Slice(result.Inventory, func(i, j int) bool { return result.Inventory[i].ArtifactID < result.Inventory[j].ArtifactID })
	return result, nil
}

func hashRegularFile(path string) (string, error) {
	file, err := bundleOpen(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hasher := sha256.New()
	if _, err := bundleCopy(hasher, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func hammerArtifactID(bundleID, path, hash string) string {
	sum := sha256.Sum256([]byte(bundleID + "\x00" + path + "\x00" + hash))
	return hex.EncodeToString(sum[:])
}
