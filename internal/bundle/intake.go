package bundle

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/domain"
	"github.com/klauspost/compress/zstd"
)

var metadataLimits = map[string]func(config.Config) int64{
	"octopus_manifest.json":           func(c config.Config) int64 { return c.MaxManifestBytes },
	"octopus_manifest.sha256":         func(config.Config) int64 { return 64 << 10 },
	"octopus_manifest.sig":            func(config.Config) int64 { return 64 << 10 },
	"octopus_meta.json":               func(config.Config) int64 { return 64 << 10 },
	"octopus_manifest.sig.meta.json":  func(c config.Config) int64 { return c.MaxManifestBytes },
	"octopus_manifest.signature.json": func(c config.Config) int64 { return c.MaxManifestBytes },
	"artifact_index.json":             func(c config.Config) int64 { return c.MaxArtifactIndexBytes },
	"artifact_index.jsonl":            func(c config.Config) int64 { return c.MaxArtifactIndexBytes },
	"collection.json":                 func(c config.Config) int64 { return c.MaxManifestBytes },
	"collection_manifest.json":        func(c config.Config) int64 { return c.MaxManifestBytes },
	"custody.json":                    func(c config.Config) int64 { return c.MaxManifestBytes },
	"chain_of_custody.json":           func(c config.Config) int64 { return c.MaxManifestBytes },
	"ingest_validation.json":          func(c config.Config) int64 { return c.MaxManifestBytes },
	"collection_warnings.json":        func(c config.Config) int64 { return c.MaxManifestBytes },
	"collection_errors.json":          func(c config.Config) int64 { return c.MaxManifestBytes },
	"receipt.json":                    func(c config.Config) int64 { return c.MaxManifestBytes },
}

var (
	bundleOpen       = os.Open
	bundleStat       = os.Stat
	bundleReadFile   = os.ReadFile
	bundleMkdirAll   = os.MkdirAll
	bundleCreateTemp = os.CreateTemp
	bundleRename     = os.Rename
	bundleZstdReader = zstd.NewReader
	bundleCopy       = io.Copy
	bundleReadAll    = io.ReadAll
)

type archiveEntry struct {
	Name string
	Size int64
}

type firstPass struct {
	root       string
	entries    map[string]archiveEntry
	metadata   map[string][]byte
	collisions map[string][]string
	sha256     string
	count      int64
}

// Validate performs Octopus Core v1 intake without extracting archive paths.
func Validate(ctx context.Context, archivePath string, cfg config.Config, options Options) (Result, error) {
	result := Result{
		Package:    ComponentValidation{State: StateUnknown},
		Manifest:   ComponentValidation{State: StateUnknown},
		Signature:  ComponentValidation{State: StateUnknown},
		Payload:    ComponentValidation{State: StateUnknown},
		Collection: ComponentValidation{State: StateUnknown},
		Custody:    ComponentValidation{State: StateUnknown},
		Trust:      domain.TrustUnknown,
	}
	if err := inspectArchivePackage(archivePath, &result); err != nil {
		return result, err
	}
	expectedHash, err := externalExpectedHash(archivePath, options)
	if err != nil {
		result.Package = ComponentValidation{State: StateInvalid, Detail: err.Error()}
		return result, err
	}
	pass, err := scanArchive(ctx, archivePath, cfg)
	if err != nil {
		result.Package = ComponentValidation{State: StateInvalid, Detail: err.Error()}
		return result, err
	}
	result.Root, result.SHA256, result.Metadata = pass.root, pass.sha256, pass.metadata
	result.ArchiveEntries = pass.count
	result.CaseCollisions = collisionList(pass.collisions)
	if expectedHash != "" && !strings.EqualFold(expectedHash, pass.sha256) {
		result.Package = ComponentValidation{State: StateInvalid, Detail: "external SHA-256 mismatch"}
		return result, errors.New(result.Package.Detail)
	}
	result.Package = ComponentValidation{State: StateVerified}

	manifest, canonical, err := verifyManifest(pass, &result)
	if err != nil {
		return result, err
	}
	schema := manifest.SchemaVersion
	if schema == "" {
		schema = manifest.Schema
	}
	if manifest.BundleID == "" {
		manifest.BundleID = manifest.OctopusBundleID
	}
	result.ManifestInfo = ManifestSummary{
		Version: manifest.Version, Schema: schema, CaseID: manifest.CaseID, BundleID: manifest.BundleID,
		Profile: manifest.Profile, Platform: manifest.Platform, ToolName: manifest.ToolName,
		ToolVersion: manifest.ToolVersion, ArtifactsLogged: manifest.CollectionSummary.ArtifactsLogged,
	}

	if err := validateSignature(canonical, pass.metadata, options, &result); err != nil {
		return result, err
	}
	if err := validatePayloads(ctx, archivePath, cfg, pass, manifest, &result); err != nil {
		return result, err
	}
	evaluateCollectionStatus(manifest, &result)
	evaluateCustody(pass, manifest, &result)
	return result, nil
}

// inspectArchivePackage performs the external format and file-shape checks that
// gate Octopus Core v1 intake.
func inspectArchivePackage(archivePath string, result *Result) error {
	if !strings.HasSuffix(strings.ToLower(archivePath), ".tar.zst") {
		result.Package = ComponentValidation{State: StateUnsupported, Detail: "expected .tar.zst"}
		return errors.New("unsupported bundle format: expected .tar.zst")
	}
	info, err := bundleStat(archivePath)
	if err != nil {
		result.Package = ComponentValidation{State: StateInvalid, Detail: err.Error()}
		return fmt.Errorf("inspect bundle: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		result.Package = ComponentValidation{State: StateInvalid, Detail: "bundle is not a non-empty regular file"}
		return errors.New(result.Package.Detail)
	}
	return nil
}

// verifyManifest validates the canonical manifest SHA-256 sidecar, schema and
// decodes the manifest, returning the canonical bytes used by signature checks.
func verifyManifest(pass firstPass, result *Result) (Manifest, []byte, error) {
	manifestBytes := pass.metadata["octopus_manifest.json"]
	manifestHash := pass.metadata["octopus_manifest.sha256"]
	if manifestBytes == nil || manifestHash == nil {
		result.Manifest = ComponentValidation{State: StateMissing, Detail: "manifest or manifest SHA-256 sidecar missing"}
		return Manifest{}, nil, errors.New(result.Manifest.Detail)
	}
	canonical, err := Canonicalize(manifestBytes)
	if err != nil {
		result.Manifest = ComponentValidation{State: StateInvalid, Detail: err.Error()}
		return Manifest{}, nil, fmt.Errorf("canonicalize Octopus manifest: %w", err)
	}
	wantManifestHash, err := parseGNUHash(manifestHash, "octopus_manifest.json")
	if err != nil {
		result.Manifest = ComponentValidation{State: StateInvalid, Detail: err.Error()}
		return Manifest{}, nil, fmt.Errorf("parse manifest SHA-256: %w", err)
	}
	canonicalSum := sha256.Sum256(canonical)
	if wantManifestHash != hex.EncodeToString(canonicalSum[:]) {
		result.Manifest = ComponentValidation{State: StateInvalid, Detail: "canonical manifest SHA-256 mismatch"}
		return Manifest{}, nil, errors.New(result.Manifest.Detail)
	}
	manifest, err := decodeManifest(manifestBytes)
	if err != nil {
		result.Manifest = ComponentValidation{State: StateInvalid, Detail: err.Error()}
		return Manifest{}, nil, fmt.Errorf("decode Octopus manifest: %w", err)
	}
	schema := manifest.SchemaVersion
	if schema == "" {
		schema = manifest.Schema
	}
	if schema != ManifestSchemaVersion {
		result.Manifest = ComponentValidation{State: StateUnsupported, Detail: fmt.Sprintf("schema %q", schema)}
		return Manifest{}, nil, fmt.Errorf("unsupported Octopus manifest schema %q", schema)
	}
	result.Manifest = ComponentValidation{State: StateVerified}
	return manifest, canonical, nil
}

func evaluateCollectionStatus(manifest Manifest, result *Result) {
	if manifest.CollectionSummary.ErrorCount > 0 {
		result.Collection = ComponentValidation{State: StatePartial, Detail: fmt.Sprintf("%d collection errors", manifest.CollectionSummary.ErrorCount)}
	} else if manifest.CollectionSummary.PartialCount > 0 {
		result.Collection = ComponentValidation{State: StatePartial, Detail: fmt.Sprintf("%d of %d tasks partial", manifest.CollectionSummary.PartialCount, manifest.CollectionSummary.TaskCount)}
	} else if collectionStatusCompleted(manifest.Collection.Status) {
		result.Collection = ComponentValidation{State: StateVerified}
	} else {
		result.Collection = ComponentValidation{State: StateInvalid, Detail: manifest.Collection.Status}
	}
}

func collectionStatusCompleted(status string) bool {
	return status == "" || strings.EqualFold(status, "completed") || strings.EqualFold(status, "complete")
}

func evaluateCustody(pass firstPass, manifest Manifest, result *Result) {
	if custody := pass.metadata["chain_of_custody.json"]; custody != nil {
		var record struct {
			CaseID   string         `json:"case_id"`
			HostInfo map[string]any `json:"host_info"`
		}
		if json.Unmarshal(custody, &record) != nil || record.CaseID == "" || len(record.HostInfo) == 0 {
			result.Custody = ComponentValidation{State: StatePartial, Detail: "chain of custody metadata is incomplete"}
		} else {
			result.Custody = ComponentValidation{State: StateVerified}
		}
	} else if len(manifest.Custody) > 0 || pass.metadata["custody.json"] != nil {
		result.Custody = ComponentValidation{State: StateVerified}
	} else {
		result.Custody = ComponentValidation{State: StateMissing}
	}
}

func scanArchive(ctx context.Context, archivePath string, cfg config.Config) (firstPass, error) {
	file, err := bundleOpen(archivePath)
	if err != nil {
		return firstPass{}, fmt.Errorf("open bundle: %w", err)
	}
	defer file.Close()
	hasher := sha256.New()
	compressed := &countingReader{reader: io.TeeReader(file, hasher)}
	decoder, err := bundleZstdReader(compressed)
	if err != nil {
		return firstPass{}, fmt.Errorf("open zstd stream: %w", err)
	}
	defer decoder.Close()

	result := firstPass{entries: make(map[string]archiveEntry), metadata: make(map[string][]byte), collisions: make(map[string][]string)}
	tarReader := tar.NewReader(decoder)
	var count, expanded int64
	for {
		if err := ctx.Err(); err != nil {
			return firstPass{}, err
		}
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return firstPass{}, fmt.Errorf("read TAR header: %w", err)
		}
		count++
		if cfg.MaxBundleEntries >= 0 && count > cfg.MaxBundleEntries {
			return firstPass{}, fmt.Errorf("bundle exceeds %d entries", cfg.MaxBundleEntries)
		}
		name, err := safeArchivePath(header.Name, cfg.MaxPathLength)
		if err != nil {
			return firstPass{}, err
		}
		if err := registerArchiveEntry(&result, header, name, cfg, &expanded); err != nil {
			return firstPass{}, err
		}
		if header.Typeflag == tar.TypeDir {
			continue
		}
		if err := consumeEntryContents(tarReader, &result, header, name, cfg); err != nil {
			return firstPass{}, err
		}
	}
	if result.root == "" {
		return firstPass{}, errors.New("empty TAR archive")
	}
	if _, err := bundleCopy(io.Discard, decoder); err != nil {
		return firstPass{}, fmt.Errorf("finish zstd stream: %w", err)
	}
	if cfg.MaxArchiveExpansionRatio >= 0 && compressed.n > 0 && float64(expanded)/float64(compressed.n) > cfg.MaxArchiveExpansionRatio {
		return firstPass{}, fmt.Errorf("archive expansion ratio exceeds %.2f", cfg.MaxArchiveExpansionRatio)
	}
	result.sha256 = hex.EncodeToString(hasher.Sum(nil))
	result.count = count
	return result, nil
}

// registerArchiveEntry validates one TAR header against the first-pass rules and
// records it, advancing the accumulated expanded payload size.
func registerArchiveEntry(result *firstPass, header *tar.Header, name string, cfg config.Config, expanded *int64) error {
	if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA && header.Typeflag != tar.TypeDir {
		return fmt.Errorf("special TAR entry %q has type %d", name, header.Typeflag)
	}
	if _, exists := result.entries[name]; exists {
		return fmt.Errorf("duplicate TAR path %q", name)
	}
	root := strings.Split(name, "/")[0]
	if result.root == "" {
		result.root = root
	}
	if result.root != root {
		return fmt.Errorf("multiple TAR roots %q and %q", result.root, root)
	}
	folded := strings.ToLower(name)
	result.collisions[folded] = append(result.collisions[folded], name)
	result.entries[name] = archiveEntry{Name: name, Size: header.Size}
	if header.Typeflag == tar.TypeDir {
		return nil
	}
	if header.Size < 0 || (cfg.MaxSinglePayloadBytes >= 0 && header.Size > cfg.MaxSinglePayloadBytes) {
		return fmt.Errorf("TAR entry %q exceeds payload size limit", name)
	}
	if header.Size > int64(^uint64(0)>>1)-*expanded {
		return errors.New("expanded size overflow")
	}
	*expanded += header.Size
	return nil
}

// consumeEntryContents drains the body of a non-directory TAR entry, either
// capturing it as metadata or discarding it after a size-verified copy.
func consumeEntryContents(tarReader *tar.Reader, result *firstPass, header *tar.Header, name string, cfg config.Config) error {
	base := strings.ToLower(path.Base(name))
	if limitFor, collect := metadataLimits[base]; collect {
		limit := limitFor(cfg)
		if limit >= 0 && header.Size > limit {
			return fmt.Errorf("metadata %q exceeds limit", name)
		}
		data, err := bundleReadAll(io.LimitReader(tarReader, header.Size+1))
		if err != nil {
			return fmt.Errorf("read metadata %q: %w", name, err)
		}
		if int64(len(data)) != header.Size {
			return fmt.Errorf("truncated metadata %q", name)
		}
		if _, exists := result.metadata[base]; exists {
			return fmt.Errorf("duplicate metadata %q", base)
		}
		result.metadata[base] = data
		return nil
	}
	if copied, err := bundleCopy(io.Discard, tarReader); err != nil || copied != header.Size {
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		return fmt.Errorf("read TAR entry %q: %w", name, err)
	}
	return nil
}

type wantedPayload struct {
	record ManifestArtifact
}

func validatePayloads(ctx context.Context, archivePath string, cfg config.Config, pass firstPass, manifest Manifest, result *Result) error {
	records := manifest.records()
	if len(records) > cfg.MaxManifestRecords && cfg.MaxManifestRecords >= 0 {
		result.Payload = ComponentValidation{State: StateInvalid, Detail: "manifest record limit exceeded"}
		return errors.New(result.Payload.Detail)
	}
	wanted, err := buildWantedPayloads(records, pass, cfg, result)
	if err != nil {
		return err
	}
	if err := verifyCollectedPayloads(ctx, archivePath, cfg, pass, manifest, wanted, result); err != nil {
		return err
	}
	appendUncollectedRecords(records, manifest, result)
	sort.Slice(result.Inventory, func(i, j int) bool { return result.Inventory[i].ArtifactID < result.Inventory[j].ArtifactID })
	return nil
}

func buildWantedPayloads(records []ManifestArtifact, pass firstPass, cfg config.Config, result *Result) (map[string]wantedPayload, error) {
	wanted := make(map[string]wantedPayload)
	for _, record := range records {
		if !record.isCollected() {
			continue
		}
		declared := record.payloadPath()
		if declared == "" {
			result.Payload = ComponentValidation{State: StateInvalid, Detail: "collected payload has no path"}
			return nil, errors.New(result.Payload.Detail)
		}
		safe, err := safeArchivePath(declared, cfg.MaxPathLength)
		if err != nil {
			result.Payload = ComponentValidation{State: StateInvalid, Detail: err.Error()}
			return nil, err
		}
		archiveName := safe
		if safe != pass.root && !strings.HasPrefix(safe, pass.root+"/") {
			archiveName = pass.root + "/" + safe
		}
		if _, duplicate := wanted[archiveName]; duplicate {
			result.Payload = ComponentValidation{State: StateInvalid, Detail: "duplicate manifest payload " + archiveName}
			return nil, errors.New(result.Payload.Detail)
		}
		entry, exists := pass.entries[archiveName]
		if !exists {
			result.Payload = ComponentValidation{State: StateInvalid, Detail: "missing collected payload " + archiveName}
			return nil, errors.New(result.Payload.Detail)
		}
		recordSize := record.payloadSize()
		if recordSize < 0 || entry.Size != recordSize {
			result.Payload = ComponentValidation{State: StateInvalid, Detail: "payload size mismatch for " + archiveName}
			return nil, errors.New(result.Payload.Detail)
		}
		if len(record.SHA256) != 64 {
			result.Payload = ComponentValidation{State: StateInvalid, Detail: "invalid payload SHA-256 for " + archiveName}
			return nil, errors.New(result.Payload.Detail)
		}
		wanted[archiveName] = wantedPayload{record: record}
	}
	return wanted, nil
}

func verifyCollectedPayloads(ctx context.Context, archivePath string, cfg config.Config, pass firstPass, manifest Manifest, wanted map[string]wantedPayload, result *Result) error {
	file, err := bundleOpen(archivePath)
	if err != nil {
		return fmt.Errorf("reopen bundle: %w", err)
	}
	defer file.Close()
	decoder, err := bundleZstdReader(file)
	if err != nil {
		return fmt.Errorf("reopen zstd stream: %w", err)
	}
	defer decoder.Close()
	tarReader := tar.NewReader(decoder)
	verified := make(map[string]bool, len(wanted))
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("second-pass TAR header: %w", err)
		}
		name, err := safeArchivePath(header.Name, cfg.MaxPathLength)
		if err != nil {
			return err
		}
		payload, ok := wanted[name]
		if !ok {
			continue
		}
		if header.Size != payload.record.payloadSize() {
			result.Payload = ComponentValidation{State: StateInvalid, Detail: "second-pass size mismatch for " + name}
			return errors.New(result.Payload.Detail)
		}
		hasher := sha256.New()
		copied, err := bundleCopy(hasher, tarReader)
		if err != nil || copied != header.Size {
			return fmt.Errorf("hash payload %q: %w", name, err)
		}
		actual := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(actual, payload.record.SHA256) {
			result.Payload = ComponentValidation{State: StateInvalid, Detail: "payload SHA-256 mismatch for " + name}
			return errors.New(result.Payload.Detail)
		}
		verified[name] = true
		record := payload.record
		original := record.OriginalPath
		if original == "" {
			original = record.SourcePath
		}
		if original == "" {
			original = strings.TrimPrefix(name, pass.root+"/")
		}
		artifactID := record.ArtifactID
		if artifactID == "" {
			artifactID = fmt.Sprintf("SEP-ART-%06d", len(result.Inventory)+1)
		}
		hostID := record.HostID
		if hostID == "" {
			hostID = manifest.HostID
		}
		result.Inventory = append(result.Inventory, domain.ArtifactRecord{
			ArtifactID: artifactID, BundleID: manifest.BundleID, HostID: hostID, Family: record.Family,
			OriginalPath: original, TargetPath: record.payloadPath(), ObjectID: actual, MediaType: record.MediaType, Size: header.Size, SHA256: actual,
			Status: "collected", VerificationState: string(domain.IntegrityVerified), Metadata: record.Metadata,
		})
	}
	if len(verified) != len(wanted) {
		result.Payload = ComponentValidation{State: StateInvalid, Detail: "not all collected payloads were verified"}
		return errors.New(result.Payload.Detail)
	}
	result.Payload = ComponentValidation{State: StateVerified}
	result.PayloadFiles = int64(len(verified))
	for _, payload := range wanted {
		result.PayloadBytes += payload.record.payloadSize()
	}
	return nil
}

func appendUncollectedRecords(records []ManifestArtifact, manifest Manifest, result *Result) {
	for _, record := range records {
		if record.isCollected() {
			continue
		}
		original := record.SourcePath
		if original == "" {
			original = record.OriginalPath
		}
		artifactID := record.ArtifactID
		if artifactID == "" {
			artifactID = fmt.Sprintf("SEP-ART-%06d", len(result.Inventory)+1)
		}
		hostID := record.HostID
		if hostID == "" {
			hostID = manifest.HostID
		}
		result.Inventory = append(result.Inventory, domain.ArtifactRecord{
			ArtifactID: artifactID, BundleID: manifest.BundleID, HostID: hostID, Family: record.Family,
			OriginalPath: original, TargetPath: record.payloadPath(), Size: record.payloadSize(), SHA256: record.SHA256,
			Status: record.Status, VerificationState: "manifest_verified", Metadata: record.Metadata,
		})
	}
}

func validateSignature(canonical []byte, metadata map[string][]byte, options Options, result *Result) error {
	signatureBytes := metadata["octopus_manifest.sig"]
	metaBytes := metadata["octopus_meta.json"]
	if metaBytes == nil {
		metaBytes = metadata["octopus_manifest.sig.meta.json"]
	}
	if metaBytes == nil {
		metaBytes = metadata["octopus_manifest.signature.json"]
	}
	if signatureBytes == nil || metaBytes == nil {
		result.Signature = ComponentValidation{State: StateMissing}
		if options.RequireSignature {
			return errors.New("Octopus manifest signature or metadata missing")
		}
		return nil
	}
	var meta SignatureMeta
	if err := json.Unmarshal(metaBytes, &meta); err != nil {
		result.Signature = ComponentValidation{State: StateInvalid, Detail: err.Error()}
		return fmt.Errorf("decode signature metadata: %w", err)
	}
	if !strings.EqualFold(meta.Algorithm, "Ed25519") {
		result.Signature = ComponentValidation{State: StateUnsupported, Detail: meta.Algorithm}
		return fmt.Errorf("unsupported signature algorithm %q", meta.Algorithm)
	}
	publicKey, err := decodePublicKey(meta.PublicKey)
	if err != nil {
		result.Signature = ComponentValidation{State: StateInvalid, Detail: err.Error()}
		return err
	}
	var envelope SignatureEnvelope
	if json.Unmarshal(signatureBytes, &envelope) == nil && envelope.Signature != "" {
		if envelope.Algorithm != "" && !strings.EqualFold(envelope.Algorithm, meta.Algorithm) {
			return errors.New("signature envelope algorithm does not match metadata")
		}
		if envelope.KeyID != "" && envelope.KeyID != meta.KeyID {
			return errors.New("signature envelope key_id does not match metadata")
		}
		signatureBytes = []byte(envelope.Signature)
	}
	signature, err := decodeBinary(signatureBytes, ed25519.SignatureSize)
	if err != nil {
		result.Signature = ComponentValidation{State: StateInvalid, Detail: err.Error()}
		return fmt.Errorf("decode Ed25519 signature: %w", err)
	}
	if !ed25519.Verify(publicKey, canonical, signature) {
		result.Signature = ComponentValidation{State: StateInvalid, Detail: "Ed25519 verification failed"}
		return errors.New(result.Signature.Detail)
	}
	result.Signature = ComponentValidation{State: StateVerified}
	if options.TrustStore != nil {
		state, err := options.TrustStore.Observe(meta.KeyID, publicKey)
		result.Trust = state
		if err != nil {
			result.Signature = ComponentValidation{State: StateUntrusted, Detail: err.Error()}
			return err
		}
	}
	return nil
}

func safeArchivePath(name string, maxLength int) (string, error) {
	if name == "" || strings.ContainsRune(name, '\x00') {
		return "", errors.New("empty or NUL TAR path")
	}
	if maxLength >= 0 && len(name) > maxLength {
		return "", fmt.Errorf("TAR path exceeds %d bytes", maxLength)
	}
	if strings.HasPrefix(name, "/") || strings.HasPrefix(name, "\\") || filepath.IsAbs(name) || filepath.VolumeName(name) != "" {
		return "", fmt.Errorf("absolute TAR path %q", name)
	}
	components := strings.FieldsFunc(name, func(r rune) bool { return r == '/' || r == '\\' })
	for _, component := range components {
		if component == ".." {
			return "", fmt.Errorf("TAR path traversal %q", name)
		}
	}
	clean := path.Clean(strings.ReplaceAll(name, "\\", "/"))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("unsafe TAR path %q", name)
	}
	return strings.TrimSuffix(clean, "/"), nil
}

func externalExpectedHash(archivePath string, options Options) (string, error) {
	expected := strings.ToLower(strings.TrimSpace(options.ExpectedSHA256))
	if expected != "" && !validSHA256(expected) {
		return "", errors.New("invalid expected SHA-256")
	}
	sidecar := options.SidecarPath
	if sidecar == "" {
		candidate := archivePath + ".sha256"
		if _, err := bundleStat(candidate); err == nil {
			sidecar = candidate
		} else if !os.IsNotExist(err) {
			return "", err
		}
	}
	if sidecar == "" {
		return expected, nil
	}
	data, err := bundleReadFile(sidecar)
	if err != nil {
		return "", fmt.Errorf("read external SHA-256 sidecar: %w", err)
	}
	fromSidecar, err := parseGNUHash(data, filepath.Base(archivePath))
	if err != nil {
		return "", fmt.Errorf("parse external SHA-256 sidecar: %w", err)
	}
	if expected != "" && expected != fromSidecar {
		return "", errors.New("expected SHA-256 conflicts with sidecar")
	}
	return fromSidecar, nil
}

func parseGNUHash(data []byte, target string) (string, error) {
	var only string
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 1 && strings.HasPrefix(strings.ToLower(fields[0]), "sha256:") {
			value := strings.TrimPrefix(strings.ToLower(fields[0]), "sha256:")
			if validSHA256(value) {
				return value, nil
			}
		}
		if len(fields) == 1 && validSHA256(strings.ToLower(fields[0])) {
			only = strings.ToLower(fields[0])
			continue
		}
		if len(fields) < 2 || !validSHA256(strings.ToLower(fields[0])) {
			return "", fmt.Errorf("invalid GNU SHA-256 line %q", line)
		}
		filename := strings.TrimPrefix(strings.Join(fields[1:], " "), "*")
		if filename == target || path.Base(strings.ReplaceAll(filename, "\\", "/")) == target {
			return strings.ToLower(fields[0]), nil
		}
	}
	if only != "" {
		return only, nil
	}
	return "", fmt.Errorf("no SHA-256 for %q", target)
}

func validSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func decodePublicKey(value string) (ed25519.PublicKey, error) {
	if block, _ := pem.Decode([]byte(value)); block != nil {
		parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("parse public key PEM: %w", err)
		}
		key, ok := parsed.(ed25519.PublicKey)
		if !ok {
			return nil, errors.New("signature public key is not Ed25519")
		}
		return key, nil
	}
	decoded, err := decodeBinary([]byte(value), ed25519.PublicKeySize)
	if err != nil {
		return nil, fmt.Errorf("decode Ed25519 public key: %w", err)
	}
	return ed25519.PublicKey(decoded), nil
}

func decodeBinary(data []byte, size int) ([]byte, error) {
	if len(data) == size {
		return append([]byte(nil), data...), nil
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == size {
		return append([]byte(nil), trimmed...), nil
	}
	if decoded, err := base64.StdEncoding.DecodeString(string(trimmed)); err == nil && len(decoded) == size {
		return decoded, nil
	}
	if decoded, err := hex.DecodeString(string(trimmed)); err == nil && len(decoded) == size {
		return decoded, nil
	}
	return nil, fmt.Errorf("expected %d raw, base64, or hexadecimal bytes", size)
}

func collisionList(groups map[string][]string) []CaseCollision {
	result := make([]CaseCollision, 0)
	for folded, names := range groups {
		unique := make(map[string]bool)
		for _, name := range names {
			unique[name] = true
		}
		if len(unique) < 2 {
			continue
		}
		paths := make([]string, 0, len(unique))
		for name := range unique {
			paths = append(paths, name)
		}
		sort.Strings(paths)
		result = append(result, CaseCollision{FoldedPath: folded, Paths: paths})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].FoldedPath < result[j].FoldedPath })
	return result
}

type countingReader struct {
	reader io.Reader
	n      int64
}

func (reader *countingReader) Read(buffer []byte) (int, error) {
	n, err := reader.reader.Read(buffer)
	reader.n += int64(n)
	return n, err
}
