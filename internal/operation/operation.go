// Package operation coordinates independent single-bundle analyses and builds
// an immutable global view without changing child workspaces.
package operation

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/armorking/sepia/internal/app"
	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/controller"
	"github.com/armorking/sepia/internal/correlation"
	"github.com/armorking/sepia/internal/domain"
	sepiaexport "github.com/armorking/sepia/internal/export"
	"github.com/armorking/sepia/internal/fsutil"
	"github.com/armorking/sepia/internal/insight"
	"github.com/armorking/sepia/internal/rules"
	"github.com/armorking/sepia/internal/timeline"
	"github.com/armorking/sepia/internal/version"
	"github.com/armorking/sepia/internal/workspace"
)

const ManifestSchemaVersion = "sepia-operation-manifest-v1"

type Manifest struct {
	SchemaVersion string   `json:"schema_version"`
	OperationID   string   `json:"operation_id"`
	Bundles       []Bundle `json:"bundles"`
	Policy        Policy   `json:"policy"`
	WorkspaceRoot string   `json:"workspace_root,omitempty"`
}

type Bundle struct {
	BundleID       string `json:"bundle_id,omitempty"`
	Path           string `json:"path"`
	ExpectedSHA256 string `json:"expected_sha256,omitempty"`
	HostHint       string `json:"host_hint,omitempty"`
}

type Policy struct {
	Verification     string `json:"verification"`
	AllowSalvage     bool   `json:"allow_salvage"`
	MaxParallelHosts int    `json:"max_parallel_hosts"`
	EncoderMode      string `json:"encoder_mode"`
	ContinueOnError  bool   `json:"continue_on_error"`
}

type Options struct {
	ManifestPath  string
	WorkspaceRoot string
	TrustDir      string
	Progress      func(Status)
	Config        config.Config
}

type Status struct {
	AtUTC       time.Time       `json:"at_utc"`
	OperationID string          `json:"operation_id"`
	BundleID    string          `json:"bundle_id,omitempty"`
	HostHint    string          `json:"host_hint,omitempty"`
	Workspace   string          `json:"workspace,omitempty"`
	State       domain.JobState `json:"state"`
	Current     int64           `json:"current,omitempty"`
	Total       int64           `json:"total,omitempty"`
	Message     string          `json:"message,omitempty"`
}

type HostSummary struct {
	Index          int             `json:"index"`
	BundleID       string          `json:"bundle_id,omitempty"`
	ActualBundleID string          `json:"actual_bundle_id,omitempty"`
	HostHint       string          `json:"host_hint,omitempty"`
	ActualHostIDs  []string        `json:"actual_host_ids,omitempty"`
	Path           string          `json:"path"`
	Workspace      string          `json:"workspace"`
	State          domain.JobState `json:"state"`
	Reused         bool            `json:"reused"`
	Events         int             `json:"events,omitempty"`
	Error          string          `json:"error,omitempty"`
}

type Summary struct {
	SchemaVersion  string                 `json:"schema_version"`
	OperationID    string                 `json:"operation_id"`
	CreatedAtUTC   time.Time              `json:"created_at_utc"`
	CompletedAtUTC time.Time              `json:"completed_at_utc"`
	State          string                 `json:"state"`
	Workspace      string                 `json:"workspace"`
	Generation     string                 `json:"generation,omitempty"`
	Hosts          []HostSummary          `json:"hosts"`
	Events         int                    `json:"events"`
	Decisions      int                    `json:"decisions"`
	Episodes       int                    `json:"episodes"`
	Insights       int                    `json:"insights"`
	Exports        []sepiaexport.Artifact `json:"exports,omitempty"`
	Errors         []string               `json:"errors,omitempty"`
	Limitations    []string               `json:"limitations,omitempty"`
}

type operationState struct {
	OperationID  string    `json:"operation_id"`
	CreatedAtUTC time.Time `json:"created_at_utc"`
}

type preparedBundle struct {
	Bundle
	index       int
	path, child string
}

var analyzeBundle = app.Analyze

var (
	operationReadFile   = os.ReadFile
	operationReadAll    = io.ReadAll
	operationUnmarshal  = json.Unmarshal
	operationAbs        = filepath.Abs
	operationStat       = os.Stat
	operationOpenFile   = os.OpenFile
	operationMkdirAll   = os.MkdirAll
	operationMkdirTemp  = os.MkdirTemp
	operationRename     = os.Rename
	operationGlob       = filepath.Glob
	operationCopy       = io.Copy
	operationCreateTemp = os.CreateTemp
	operationFileSync   = func(f *os.File) error { return f.Sync() }
	operationFileClose  = func(f *os.File) error { return f.Close() }
	operationEncode     = func(enc *json.Encoder, value any) error { return enc.Encode(value) }
	operationWriteJSON  = fsutil.WriteJSONAtomic
	evaluateRules       = rules.Evaluate
	buildEpisodes       = correlation.Episodes
	buildInsights       = insight.Build
	writeExports        = sepiaexport.WriteAll
)

// LoadManifest performs strict syntactic and semantic validation. Bundle paths
// are resolved relative to the manifest, not the caller's current directory.
func LoadManifest(path string) (Manifest, error) {
	f, err := os.Open(path)
	if err != nil {
		return Manifest{}, err
	}
	defer f.Close()
	limited := io.LimitReader(f, 16<<20+1)
	data, err := operationReadAll(limited)
	if err != nil {
		return Manifest{}, err
	}
	if len(data) > 16<<20 {
		return Manifest{}, errors.New("operation manifest exceeds 16 MiB")
	}
	var manifest Manifest
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return Manifest{}, fmt.Errorf("decode operation manifest: %w", err)
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return Manifest{}, errors.New("operation manifest contains trailing JSON")
	}
	var required struct {
		Policy map[string]json.RawMessage `json:"policy"`
	}
	if err := operationUnmarshal(data, &required); err != nil {
		return Manifest{}, fmt.Errorf("decode operation manifest: %w", err)
	}
	for _, name := range []string{"allow_salvage", "continue_on_error"} {
		if _, ok := required.Policy[name]; !ok {
			return Manifest{}, fmt.Errorf("policy.%s is required", name)
		}
	}
	if err := validateManifest(&manifest, filepath.Dir(path)); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

type bundleSeen struct {
	path, id, hint map[string]bool
}

func validateManifest(m *Manifest, base string) error {
	if m.SchemaVersion != ManifestSchemaVersion {
		return fmt.Errorf("schema_version must be %q", ManifestSchemaVersion)
	}
	if strings.TrimSpace(m.OperationID) == "" || len(m.OperationID) > 200 {
		return errors.New("operation_id must contain 1 to 200 characters")
	}
	if len(m.Bundles) == 0 || len(m.Bundles) > 10000 {
		return errors.New("bundles must contain 1 to 10000 entries")
	}
	if err := validatePolicy(m.Policy); err != nil {
		return err
	}
	seen := bundleSeen{path: map[string]bool{}, id: map[string]bool{}, hint: map[string]bool{}}
	if m.WorkspaceRoot != "" && !filepath.IsAbs(m.WorkspaceRoot) {
		resolved, err := operationAbs(filepath.Join(base, m.WorkspaceRoot))
		if err != nil {
			return fmt.Errorf("workspace_root: %w", err)
		}
		m.WorkspaceRoot = resolved
	}
	for i := range m.Bundles {
		if err := validateBundleEntry(&m.Bundles[i], i, base, &seen); err != nil {
			return err
		}
	}
	return nil
}

func validatePolicy(policy Policy) error {
	if policy.Verification != "full" {
		return errors.New("policy.verification must be full")
	}
	if policy.MaxParallelHosts < 1 || policy.MaxParallelHosts > 128 {
		return errors.New("policy.max_parallel_hosts must be between 1 and 128")
	}
	if policy.EncoderMode != "disabled" && policy.EncoderMode != "selected_only" {
		return errors.New("policy.encoder_mode must be disabled or selected_only")
	}
	return nil
}

func validateBundleEntry(b *Bundle, index int, base string, seen *bundleSeen) error {
	if b.Path == "" || len(b.Path) > 4096 {
		return fmt.Errorf("bundles[%d].path is invalid", index)
	}
	if len(b.BundleID) > 200 {
		return fmt.Errorf("bundles[%d].bundle_id exceeds 200 characters", index)
	}
	if len(b.HostHint) > 200 {
		return fmt.Errorf("bundles[%d].host_hint exceeds 200 characters", index)
	}
	if b.ExpectedSHA256 != "" && !validSHA256(b.ExpectedSHA256) {
		return fmt.Errorf("bundles[%d].expected_sha256 is invalid", index)
	}
	b.ExpectedSHA256 = strings.ToLower(b.ExpectedSHA256)
	resolved := b.Path
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(base, resolved)
	}
	resolved, err := operationAbs(resolved)
	if err != nil {
		return fmt.Errorf("bundles[%d].path: %w", index, err)
	}
	info, err := operationStat(resolved)
	if err != nil {
		return fmt.Errorf("bundles[%d].path: %w", index, err)
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return fmt.Errorf("bundles[%d].path is not a regular file or directory", index)
	}
	key := strings.ToLower(filepath.Clean(resolved))
	if seen.path[key] {
		return fmt.Errorf("duplicate bundle path %q", b.Path)
	}
	seen.path[key] = true
	b.Path = resolved
	if b.BundleID != "" {
		key = strings.ToLower(b.BundleID)
		if seen.id[key] {
			return fmt.Errorf("duplicate bundle_id %q", b.BundleID)
		}
		seen.id[key] = true
	}
	if b.HostHint != "" {
		key = strings.ToLower(b.HostHint)
		if seen.hint[key] {
			return fmt.Errorf("duplicate host_hint %q", b.HostHint)
		}
		seen.hint[key] = true
	}
	return nil
}

func validSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// Analyze executes all child analyses and consolidates every successful host.
func Analyze(ctx context.Context, opts Options) (Summary, error) {
	manifest, err := LoadManifest(opts.ManifestPath)
	if err != nil {
		return Summary{}, err
	}
	root := opts.WorkspaceRoot
	if root == "" {
		root = manifest.WorkspaceRoot
	}
	if root == "" {
		return Summary{}, errors.New("workspace is required in --workspace or workspace_root")
	}
	root, err = operationAbs(root)
	if err != nil {
		return Summary{}, err
	}
	if err := verifyWorkspaceNotInsideBundles(manifest, root); err != nil {
		return Summary{}, err
	}
	if opts.Config.MaxBundleEntries == 0 {
		opts.Config = config.Default()
	}
	if err := operationMkdirAll(filepath.Join(root, "hosts"), 0o700); err != nil {
		return Summary{}, err
	}
	state, err := initialize(root, manifest)
	if err != nil {
		return Summary{}, err
	}
	logger, err := newStatusLog(filepath.Join(root, "status.jsonl"), opts.Progress)
	if err != nil {
		return Summary{}, err
	}
	defer logger.close()

	prepared := prepareBundles(manifest, root)
	hosts := runBundles(ctx, manifest, opts, prepared, logger)
	summary := Summary{SchemaVersion: "sepia-operation-summary-v1", OperationID: manifest.OperationID, CreatedAtUTC: state.CreatedAtUTC, CompletedAtUTC: time.Now().UTC(), Workspace: root, Hosts: hosts,
		Limitations: []string{"host_hint is an alias because app.Analyze has no host ID override; child event IDs and host IDs are preserved", "encoder_mode selected_only uses the deterministic fallback unless an encoder is configured outside this manifest"}}
	summary.Errors = summaryErrors(hosts)
	if ctx.Err() != nil {
		summary.State = "CANCELLED_SAFE"
		_ = writeSummary(root, summary)
		return summary, ctx.Err()
	}
	if len(summary.Errors) > 0 && !manifest.Policy.ContinueOnError {
		summary.State = "FAILED"
		_ = writeSummary(root, summary)
		return summary, errors.New(summary.Errors[0])
	}
	if err := consolidate(ctx, manifest, &summary); err != nil {
		summary.State = "FAILED"
		summary.Errors = append(summary.Errors, "global consolidation: "+err.Error())
		_ = writeSummary(root, summary)
		return summary, err
	}
	if len(summary.Errors) > 0 {
		summary.State = "COMPLETE_WITH_ERRORS"
	} else {
		summary.State = "COMPLETE"
	}
	if err := writeSummary(root, summary); err != nil {
		return summary, err
	}
	logger.write(Status{OperationID: manifest.OperationID, State: domain.JobComplete, Current: int64(summary.Events), Total: int64(summary.Events), Message: summary.State})
	return summary, nil
}

func verifyWorkspaceNotInsideBundles(manifest Manifest, root string) error {
	for i, bundle := range manifest.Bundles {
		info, statErr := operationStat(bundle.Path)
		if statErr == nil && info.IsDir() && pathWithin(root, bundle.Path) {
			return fmt.Errorf("workspace must not be inside bundles[%d].path", i)
		}
	}
	return nil
}

func prepareBundles(manifest Manifest, root string) []preparedBundle {
	prepared := make([]preparedBundle, len(manifest.Bundles))
	for i, bundle := range manifest.Bundles {
		digest := sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s\x00%s", i, bundle.BundleID, bundle.Path)))
		prepared[i] = preparedBundle{Bundle: bundle, index: i, path: bundle.Path, child: filepath.Join(root, "hosts", fmt.Sprintf("host-%04d-%s", i+1, hex.EncodeToString(digest[:6])))}
	}
	return prepared
}

func runBundles(ctx context.Context, manifest Manifest, opts Options, prepared []preparedBundle, logger *statusLog) []HostSummary {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan preparedBundle)
	results := make(chan HostSummary, len(prepared))
	workers := min(manifest.Policy.MaxParallelHosts, len(prepared))
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for item := range jobs {
				host := analyzeHost(runCtx, manifest, item, opts, logger)
				results <- host
				if host.Error != "" && !manifest.Policy.ContinueOnError {
					cancel()
				}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for _, item := range prepared {
			select {
			case <-runCtx.Done():
				return
			case jobs <- item:
			}
		}
	}()
	go func() { wg.Wait(); close(results) }()
	hosts := make([]HostSummary, 0, len(prepared))
	for host := range results {
		hosts = append(hosts, host)
	}
	sort.Slice(hosts, func(i, j int) bool { return hosts[i].Index < hosts[j].Index })
	if len(hosts) < len(prepared) {
		hosts = appendCancelledHosts(prepared, hosts)
	}
	return hosts
}

func appendCancelledHosts(prepared []preparedBundle, hosts []HostSummary) []HostSummary {
	seen := map[int]bool{}
	for _, h := range hosts {
		seen[h.Index] = true
	}
	for _, item := range prepared {
		if !seen[item.index] {
			hosts = append(hosts, HostSummary{Index: item.index, BundleID: item.BundleID, HostHint: item.HostHint, Path: item.path, Workspace: item.child, State: domain.JobCancelledSafe, Error: "not started: operation cancelled"})
		}
	}
	sort.Slice(hosts, func(i, j int) bool { return hosts[i].Index < hosts[j].Index })
	return hosts
}

func summaryErrors(hosts []HostSummary) []string {
	var errorsOut []string
	for _, h := range hosts {
		if h.Error != "" {
			errorsOut = append(errorsOut, fmt.Sprintf("bundle[%d] %s: %s", h.Index, h.Path, h.Error))
		}
	}
	return errorsOut
}

func initialize(root string, manifest Manifest) (operationState, error) {
	snapshot := filepath.Join(root, "manifest.snapshot.json")
	encoded, _ := json.Marshal(manifest)
	if existing, err := operationReadFile(snapshot); err == nil {
		var old Manifest
		if json.Unmarshal(existing, &old) != nil {
			return operationState{}, errors.New("invalid existing manifest snapshot")
		}
		oldBytes, _ := json.Marshal(old)
		if !strings.EqualFold(hexDigest(oldBytes), hexDigest(encoded)) {
			return operationState{}, errors.New("manifest does not match existing operation snapshot")
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if err := operationWriteJSON(snapshot, manifest, 0o600); err != nil {
			return operationState{}, err
		}
	} else {
		return operationState{}, err
	}
	statePath := filepath.Join(root, "operation-state.json")
	var state operationState
	if data, err := operationReadFile(statePath); err == nil {
		if err := json.Unmarshal(data, &state); err != nil || state.OperationID != manifest.OperationID {
			return state, errors.New("invalid operation state")
		}
		return state, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return state, err
	}
	state = operationState{OperationID: manifest.OperationID, CreatedAtUTC: time.Now().UTC()}
	return state, operationWriteJSON(statePath, state, 0o600)
}

func analyzeHost(ctx context.Context, manifest Manifest, item preparedBundle, opts Options, logger *statusLog) HostSummary {
	host := HostSummary{Index: item.index, BundleID: item.BundleID, HostHint: item.HostHint, Path: item.path, Workspace: item.child}
	if layout, metadata, err := workspace.Open(item.child); err == nil {
		if state, _, inspectErr := controller.Inspect(layout); inspectErr == nil && state == domain.JobComplete {
			if item.ExpectedSHA256 != "" && !strings.EqualFold(item.ExpectedSHA256, metadata.BundleSHA256) {
				host.State, host.Error = domain.JobFailedFatal, fmt.Sprintf("expected SHA-256 %s does not match completed child %s", item.ExpectedSHA256, metadata.BundleSHA256)
				return host
			}
			host.State, host.Reused = domain.JobComplete, true
			return loadHost(host)
		}
	}
	logger.write(Status{OperationID: manifest.OperationID, BundleID: item.BundleID, HostHint: item.HostHint, Workspace: item.child, State: domain.JobPreflight, Message: "child analysis started"})
	result, err := analyzeBundle(ctx, app.AnalyzeOptions{BundlePath: item.path, WorkspaceRoot: item.child, ExpectedSHA256: item.ExpectedSHA256, TrustDir: opts.TrustDir, Config: opts.Config,
		Progress: func(p app.Progress) {
			logger.write(Status{OperationID: manifest.OperationID, BundleID: item.BundleID, HostHint: item.HostHint, Workspace: item.child, State: p.Stage, Current: p.Current, Total: p.Total, Message: p.Message})
		}})
	if err != nil {
		host.Error = err.Error()
		host.State = domain.JobFailedRecoverable
		if errors.Is(err, context.Canceled) {
			host.State = domain.JobCancelledSafe
		}
		logger.write(Status{OperationID: manifest.OperationID, BundleID: item.BundleID, HostHint: item.HostHint, Workspace: item.child, State: host.State, Message: host.Error})
		return host
	}
	host.State, host.Events, host.ActualBundleID = domain.JobComplete, result.Events, result.Validation.ManifestInfo.BundleID
	if item.ExpectedSHA256 != "" && !strings.EqualFold(item.ExpectedSHA256, result.Validation.SHA256) {
		host.State, host.Error = domain.JobFailedFatal, fmt.Sprintf("expected SHA-256 %s does not match actual %s", item.ExpectedSHA256, result.Validation.SHA256)
		return host
	}
	if item.BundleID != "" && !strings.EqualFold(item.BundleID, host.ActualBundleID) {
		host.State, host.Error = domain.JobFailedFatal, fmt.Sprintf("declared bundle_id %q does not match actual %q", item.BundleID, host.ActualBundleID)
		return host
	}
	return loadHost(host)
}

func loadHost(host HostSummary) HostSummary {
	events, err := app.LoadRecords[domain.EventRecord](host.Workspace, "events")
	if err != nil {
		host.Error, host.State = "load completed events: "+err.Error(), domain.JobFailedFatal
		return host
	}
	host.Events = len(events)
	set := map[string]bool{}
	for _, event := range events {
		if event.HostID != "" {
			set[event.HostID] = true
		}
	}
	for id := range set {
		host.ActualHostIDs = append(host.ActualHostIDs, id)
	}
	sort.Strings(host.ActualHostIDs)
	if _, metadata, err := workspace.Open(host.Workspace); err == nil {
		if host.ActualBundleID == "" {
			validations, _ := operationGlob(filepath.Join(host.Workspace, "bundles", "*", "validation.json"))
			if len(validations) == 1 {
				host.ActualBundleID = filepath.Base(filepath.Dir(validations[0]))
			}
		}
		_ = metadata
	}
	if host.BundleID != "" && host.ActualBundleID != "" && !strings.EqualFold(host.BundleID, host.ActualBundleID) {
		host.Error, host.State = fmt.Sprintf("declared bundle_id %q does not match actual %q", host.BundleID, host.ActualBundleID), domain.JobFailedFatal
	}
	return host
}

type generationMarker struct {
	InputHash string            `json:"input_hash"`
	Files     map[string]string `json:"files"`
}

func consolidate(ctx context.Context, manifest Manifest, summary *Summary) error {
	events, coverageHosts, errorsOut, err := collectHostData(manifest, summary)
	if err != nil {
		return err
	}
	timeline.Sort(events)
	if err := ensureUniqueEvents(events); err != nil {
		return err
	}
	decisions, err := evaluateRules(ctx, events)
	if err != nil {
		return err
	}
	episodes, err := buildEpisodes(ctx, events, decisions, correlation.Options{})
	if err != nil {
		return err
	}
	insights, err := buildInsights(ctx, episodes, summary.CreatedAtUTC)
	if err != nil {
		return err
	}
	inputBytes, _ := json.Marshal(struct {
		Operation string
		Events    []domain.EventRecord
		Decisions []domain.FilterDecision
		Coverage  []any
		Errors    []string
	}{manifest.OperationID, events, decisions, coverageHosts, errorsOut})
	inputHash := hexDigest(inputBytes)
	root := summary.Workspace
	generation := filepath.Join(root, "global", "generations", inputHash)
	if reused, reuseErr := reuseGeneration(generation, inputHash, summary, events, decisions, episodes, insights); reuseErr != nil {
		return reuseErr
	} else if reused {
		return loadGenerationExports(generation, summary)
	}
	return buildGeneration(manifest, summary, generation, inputHash, events, decisions, episodes, insights, coverageHosts, errorsOut)
}

// collectHostData aggregates every completed child's events, coverage export
// and export errors, preserving host order for deterministic output.
func collectHostData(manifest Manifest, summary *Summary) ([]domain.EventRecord, []any, []string, error) {
	var events []domain.EventRecord
	coverageHosts := make([]any, 0)
	errorsOut := append([]string(nil), summary.Errors...)
	for _, host := range summary.Hosts {
		if host.State != domain.JobComplete {
			continue
		}
		child, err := app.LoadRecords[domain.EventRecord](host.Workspace, "events")
		if err != nil {
			return nil, nil, nil, err
		}
		for i := range child {
			child[i].OperationID = manifest.OperationID
		}
		events = append(events, child...)
		var coverage any
		if data, err := operationReadFile(filepath.Join(host.Workspace, "exports", "coverage.json")); err == nil && json.Unmarshal(data, &coverage) == nil {
			coverageHosts = append(coverageHosts, map[string]any{"bundle_index": host.Index, "coverage": coverage})
		}
		childErrors, err := readExportErrors(filepath.Join(host.Workspace, "exports", "errors.jsonl"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, nil, nil, err
		}
		for _, message := range childErrors {
			errorsOut = append(errorsOut, fmt.Sprintf("bundle[%d]: %s", host.Index, message))
		}
	}
	return events, coverageHosts, errorsOut, nil
}

func ensureUniqueEvents(events []domain.EventRecord) error {
	seen := map[string]bool{}
	for _, event := range events {
		if seen[event.EventID] {
			return fmt.Errorf("duplicate global event_id %s", event.EventID)
		}
		seen[event.EventID] = true
	}
	return nil
}

// reuseGeneration loads an existing generation when its marker matches, or
// reports that a fresh generation must be built.
func reuseGeneration(generation, inputHash string, summary *Summary, events []domain.EventRecord, decisions []domain.FilterDecision, episodes []domain.EpisodeRecord, insights []domain.InsightRecord) (bool, error) {
	marker, err := readGeneration(generation)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if marker.InputHash != inputHash {
		return false, errors.New("global generation input mismatch")
	}
	if err := verifyGeneration(generation, marker); err != nil {
		return false, err
	}
	summary.Generation = generation
	summary.Events, summary.Decisions, summary.Episodes, summary.Insights = len(events), len(decisions), len(episodes), len(insights)
	return true, nil
}

// buildGeneration writes a fresh immutable generation directory, verifiable
// export artifacts and the generation marker, then atomically publishes it.
func buildGeneration(manifest Manifest, summary *Summary, generation, inputHash string, events []domain.EventRecord, decisions []domain.FilterDecision, episodes []domain.EpisodeRecord, insights []domain.InsightRecord, coverageHosts []any, errorsOut []string) error {
	parent := filepath.Dir(generation)
	if err := operationMkdirAll(parent, 0o700); err != nil {
		return err
	}
	temp, err := operationMkdirTemp(parent, ".generation-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	files := map[string]string{}
	var writeErr error
	for name, value := range map[string]any{"events.jsonl": events, "decisions.jsonl": decisions, "episodes.jsonl": episodes, "insights.json": insights} {
		path := filepath.Join(temp, name)
		if strings.HasSuffix(name, ".jsonl") {
			writeErr = writeJSONL(path, value)
		} else {
			writeErr = operationWriteJSON(path, value, 0o600)
		}
		if writeErr != nil {
			return writeErr
		}
		files[name], err = hashFile(path)
		if err != nil {
			return err
		}
	}
	exportResult, err := writeExports(sepiaexport.Config{Directory: filepath.Join(temp, "exports"), JobID: "SEP-OP-GLOBAL-" + inputHash[:16], OperationID: manifest.OperationID, SepiaVersion: version.Version}, sepiaexport.Dataset{Timeline: events, Insights: insights, Episodes: episodes, Coverage: map[string]any{"hosts": coverageHosts, "successful_hosts": countComplete(summary.Hosts), "total_hosts": len(summary.Hosts)}, Errors: errorsOut})
	if err != nil {
		return err
	}
	for _, artifact := range exportResult.Artifacts {
		rel, _ := filepath.Rel(temp, artifact.Path)
		files[filepath.ToSlash(rel)] = artifact.SHA256
	}
	if err := operationWriteJSON(filepath.Join(temp, "generation.json"), generationMarker{InputHash: inputHash, Files: files}, 0o600); err != nil {
		return err
	}
	if err := operationRename(temp, generation); err != nil {
		if _, statErr := os.Stat(generation); statErr == nil {
			return fmt.Errorf("global generation already appeared concurrently: %w", err)
		}
		return err
	}
	summary.Generation = generation
	summary.Events, summary.Decisions, summary.Episodes, summary.Insights = len(events), len(decisions), len(episodes), len(insights)
	return loadGenerationExports(generation, summary)
}

func countComplete(hosts []HostSummary) int {
	n := 0
	for _, h := range hosts {
		if h.State == domain.JobComplete {
			n++
		}
	}
	return n
}

func writeJSONL(path string, value any) error {
	return fsutil.WriteAtomic(path, 0o600, func(f *os.File) error {
		rv, _ := json.Marshal(value)
		var records []json.RawMessage
		if err := json.Unmarshal(rv, &records); err != nil {
			return err
		}
		enc := json.NewEncoder(f)
		for _, record := range records {
			if err := operationEncode(enc, record); err != nil {
				return err
			}
		}
		return nil
	})
}

func readExportErrors(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var result []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		var row struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			return nil, err
		}
		result = append(result, row.Message)
	}
	return result, scanner.Err()
}

func readGeneration(root string) (generationMarker, error) {
	f, err := os.Open(filepath.Join(root, "generation.json"))
	if err != nil {
		return generationMarker{}, err
	}
	defer f.Close()
	var marker generationMarker
	err = json.NewDecoder(f).Decode(&marker)
	return marker, err
}

func verifyGeneration(root string, marker generationMarker) error {
	for rel, expected := range marker.Files {
		actual, err := hashFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return err
		}
		if actual != expected {
			return fmt.Errorf("global generation file %s failed validation", rel)
		}
	}
	return nil
}

func loadGenerationExports(root string, summary *Summary) error {
	marker, err := readGeneration(root)
	if err != nil {
		return err
	}
	var names []string
	for rel := range marker.Files {
		if strings.HasPrefix(rel, "exports/") {
			names = append(names, rel)
		}
	}
	sort.Strings(names)
	for _, rel := range names {
		summary.Exports = append(summary.Exports, sepiaexport.Artifact{Path: filepath.Join(root, filepath.FromSlash(rel)), SHA256: marker.Files[rel]})
	}
	return nil
}

func hexDigest(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
func pathWithin(path, parent string) bool {
	rel, err := filepath.Rel(parent, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := operationCopy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func writeSummary(root string, summary Summary) error {
	path := filepath.Join(root, "summary.json")
	temp, err := operationCreateTemp(root, ".summary-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	enc := json.NewEncoder(temp)
	enc.SetIndent("", "  ")
	if err := operationEncode(enc, summary); err != nil {
		operationFileClose(temp)
		return err
	}
	if err := operationFileSync(temp); err != nil {
		operationFileClose(temp)
		return err
	}
	if err := operationFileClose(temp); err != nil {
		return err
	}
	_ = os.Remove(path)
	return os.Rename(tempPath, path)
}

type statusLog struct {
	mu       sync.Mutex
	file     *os.File
	callback func(Status)
}

func newStatusLog(path string, callback func(Status)) (*statusLog, error) {
	f, err := operationOpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	return &statusLog{file: f, callback: callback}, nil
}
func (l *statusLog) write(item Status) {
	l.mu.Lock()
	defer l.mu.Unlock()
	item.AtUTC = time.Now().UTC()
	data, err := json.Marshal(item)
	if err == nil {
		data = append(data, '\n')
		_, err = l.file.Write(data)
	}
	if err == nil {
		err = l.file.Sync()
	}
	if err == nil && l.callback != nil {
		l.callback(item)
	}
}
func (l *statusLog) close() { l.mu.Lock(); defer l.mu.Unlock(); _ = l.file.Close() }
