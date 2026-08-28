package app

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
	"strings"
	"time"

	"github.com/armorking/sepia/internal/adapter"
	"github.com/armorking/sepia/internal/bundle"
	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/controller"
	"github.com/armorking/sepia/internal/correlation"
	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/encoder"
	"github.com/armorking/sepia/internal/export"
	"github.com/armorking/sepia/internal/fsutil"
	"github.com/armorking/sepia/internal/insight"
	"github.com/armorking/sepia/internal/inventory"
	"github.com/armorking/sepia/internal/normalize"
	"github.com/armorking/sepia/internal/parser"
	"github.com/armorking/sepia/internal/receipt"
	"github.com/armorking/sepia/internal/rules"
	"github.com/armorking/sepia/internal/timeline"
	"github.com/armorking/sepia/internal/trust"
	"github.com/armorking/sepia/internal/version"
	"github.com/armorking/sepia/internal/workspace"
	"github.com/armorking/sepia/internal/yara"
)

var (
	newAdapter         = adapter.New
	validateBundle     = Validate
	openWorkspace      = workspace.Open
	createWorkspace    = workspace.Create
	openController     = controller.Open
	closeController    = func(ctrl *controller.Controller) error { return ctrl.Close() }
	continueController = func(ctrl *controller.Controller, reason string) error { return ctrl.Continue(reason) }
	makeDirectory      = os.MkdirAll
	materializeBundle  = bundle.Materialize
	readStage          = receipt.ReadStage
	openFile           = os.Open
	copyFile           = io.Copy
	makeTemporaryDir   = os.MkdirTemp
	readDirectory      = os.ReadDir
	globFiles          = filepath.Glob
	readReceipt        = receipt.ReadReceipt
	writeJSONAtomic    = fsutil.WriteJSONAtomic
	newRecordWriter    = receipt.NewWriter
	writeRecord        = func(writer *receipt.Writer, record any) error { return writer.Write(record) }
	closeRecordWriter  = func(writer *receipt.Writer) error { return writer.Close() }
	commitStage        = receipt.CommitStage
	writeExports       = export.WriteAll
	relativePath       = filepath.Rel
	parseMetadata      = parser.ManifestFilesystemMetadata
	parserForID        = parserByID
	normalizeEvent     = normalize.Event
	evaluateRules      = rules.Evaluate
	correlateEpisodes  = correlation.Episodes
	buildInsights      = insight.Build
	scanYARA           = func(gateway *yara.Gateway, ctx context.Context, objects []yara.Object) (yara.Result, error) {
		return gateway.Scan(ctx, objects)
	}
	enrichEvents = func(gateway *encoder.Gateway, ctx context.Context, events []domain.EventRecord) (encoder.Result, error) {
		return gateway.Enrich(ctx, events)
	}
)

type Progress struct {
	Stage   domain.JobState `json:"stage"`
	Current int64           `json:"current,omitempty"`
	Total   int64           `json:"total,omitempty"`
	Message string          `json:"message,omitempty"`
}

type AnalyzeOptions struct {
	BundlePath         string
	WorkspaceRoot      string
	ExpectedSHA256     string
	SidecarPath        string
	TrustDir           string
	Config             config.Config
	Progress           func(Progress)
	EncoderExecutable  string
	EncoderSHA256      string
	EncoderModelPath   string
	EncoderModelID     string
	EncoderModelSHA256 string
	YARAExecutable     string
	YARASHA256         string
	YARARulesetPath    string
	YARARulesetSHA256  string
	// Fault is a test/integration seam called at durable boundaries and within long loops.
	Fault func(point string, current int) error
}

type AnalyzeResult struct {
	Workspace   string            `json:"workspace"`
	Validation  bundle.Result     `json:"validation"`
	Events      int               `json:"events"`
	Decisions   int               `json:"decisions"`
	Episodes    int               `json:"episodes"`
	Insights    int               `json:"insights"`
	Warnings    []string          `json:"warnings,omitempty"`
	Enrichments int               `json:"enrichments"`
	YARAMatches int               `json:"yara_matches"`
	Exports     []export.Artifact `json:"exports"`
}

func Validate(ctx context.Context, archivePath, expectedHash, sidecar, trustDir string, cfg config.Config) (bundle.Result, error) {
	if cfg.MaxBundleEntries == 0 {
		cfg = config.Default()
	}
	info, err := os.Stat(archivePath)
	if err != nil {
		return bundle.Result{}, err
	}
	if info.IsDir() {
		return bundle.ValidateHammer(ctx, archivePath, cfg)
	}
	var store *trust.Store
	if trustDir != "" {
		store = &trust.Store{Dir: trustDir}
	}
	return bundle.Validate(ctx, archivePath, cfg, bundle.Options{
		ExpectedSHA256: expectedHash, SidecarPath: sidecar, TrustStore: store, RequireSignature: true,
	})
}

func setupWorkspace(ctx context.Context, options *AnalyzeOptions) (bundle.Result, config.Config, string, string, workspace.Metadata, workspace.Layout, error) {
	if options.WorkspaceRoot == "" {
		return bundle.Result{}, config.Config{}, "", "", workspace.Metadata{}, workspace.Layout{}, errors.New("workspace path is required")
	}
	if _, existing, err := openWorkspace(options.WorkspaceRoot); err == nil && existing.Resume != nil {
		applyStoredOptions(options, existing)
	}
	if options.BundlePath == "" {
		return bundle.Result{}, config.Config{}, "", "", workspace.Metadata{}, workspace.Layout{}, errors.New("bundle path is required and no stored resume configuration exists")
	}
	cfg := options.Config
	if cfg.MaxBundleEntries == 0 {
		cfg = config.Default()
	}
	emitProgress(options.Progress, Progress{Stage: domain.JobPreflight, Message: "validating bundle path and external hash"})
	validation, err := validateBundle(ctx, options.BundlePath, options.ExpectedSHA256, options.SidecarPath, options.TrustDir, cfg)
	if err != nil {
		return bundle.Result{}, config.Config{}, "", "", workspace.Metadata{}, workspace.Layout{}, err
	}
	operationID := "SEP-OP-" + validation.SHA256[:16]
	jobID := "SEP-JOB-" + validation.SHA256[:16]
	metadata := workspace.Metadata{
		OperationID: operationID, JobID: jobID, CreatedAtUTC: time.Now().UTC(), SepiaVersion: version.Version,
		BundlePath: options.BundlePath, BundleSHA256: validation.SHA256,
		Resume: storedOptions(*options, cfg),
	}
	layout, err := createWorkspace(options.WorkspaceRoot, metadata)
	if err != nil {
		return bundle.Result{}, config.Config{}, "", "", workspace.Metadata{}, workspace.Layout{}, err
	}
	_, metadata, err = openWorkspace(layout.Root)
	if err != nil {
		return bundle.Result{}, config.Config{}, "", "", workspace.Metadata{}, workspace.Layout{}, err
	}
	for _, dir := range []string{"bundles", "hosts", "global", "models", "adapters", "exports", "logs", "quarantine", "temp", "objects", filepath.Join("state", "stages")} {
		if err := makeDirectory(filepath.Join(layout.Root, dir), 0o700); err != nil {
			return bundle.Result{}, config.Config{}, "", "", workspace.Metadata{}, workspace.Layout{}, err
		}
	}
	return validation, cfg, operationID, jobID, metadata, layout, nil
}

func setupController(ctx context.Context, layout workspace.Layout, options AnalyzeOptions, result *AnalyzeResult) (*controller.Controller, func(error) (AnalyzeResult, error), func(string, int) error, func(domain.JobState, string) error, error) {
	ctrl, err := openController(layout, 24*time.Hour)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	fail := func(stageErr error) (AnalyzeResult, error) {
		if errors.Is(stageErr, context.Canceled) {
			ctrl.RequestCancel()
			_, _ = ctrl.Checkpoint("cancellation committed at safe boundary")
		} else if errors.Is(stageErr, receipt.ErrDivergentOutput) {
			_ = ctrl.Transition(domain.JobQuarantined, stageErr.Error())
		} else {
			_ = ctrl.Transition(domain.JobFailedRecoverable, stageErr.Error())
		}
		return *result, stageErr
	}
	check := func(point string, current int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if options.Fault != nil {
			return options.Fault(point, current)
		}
		return nil
	}
	advance := func(stage domain.JobState, reason string) error {
		if err := check("before_"+string(stage), 0); err != nil {
			return err
		}
		return advanceController(ctrl, stage, reason)
	}
	return ctrl, fail, check, advance, nil
}

func Analyze(ctx context.Context, options AnalyzeOptions) (result AnalyzeResult, resultErr error) {
	validation, cfg, operationID, jobID, metadata, layout, err := setupWorkspace(ctx, &options)
	if err != nil {
		return result, err
	}
	result.Validation = validation
	result.Workspace = layout.Root

	ctrl, fail, check, advance, err := setupController(ctx, layout, options, &result)
	if err != nil {
		return result, err
	}
	defer func() {
		if err := closeController(ctrl); resultErr == nil && err != nil {
			resultErr = err
		}
	}()
	if ctrl.State() == domain.JobComplete {
		return loadCompletedResult(layout, validation, result)
	}
	if ctrl.State() == domain.JobPaused || ctrl.State() == domain.JobCancelledSafe || ctrl.State() == domain.JobFailedRecoverable {
		if err := continueController(ctrl, "automatic resume from durable state"); err != nil {
			return result, err
		}
	}
	if err := advance(domain.JobPreflight, "preflight complete"); err != nil {
		return fail(err)
	}
	if err := advance(domain.JobValidating, "bundle validation complete"); err != nil {
		return fail(err)
	}
	validationPath := filepath.Join(layout.Root, "bundles", validation.ManifestInfo.BundleID, "validation.json")
	if err := persistValidation(validationPath, validation); err != nil {
		return fail(err)
	}

	if err := advance(domain.JobInventory, "building artifact inventory"); err != nil {
		return fail(err)
	}
	hostID := validation.ManifestInfo.BundleID
	if hostID == "" {
		hostID = operationID
	}
	for i := range validation.Inventory {
		validation.Inventory[i].HostID = hostID
		path := validation.Inventory[i].OriginalPath
		if path == "" {
			path = validation.Inventory[i].TargetPath
		}
		validation.Inventory[i].ParserCandidates = inventory.Route(path, nil)
	}
	inventoryInput := workspace.StableID("inventory", validation.SHA256)
	inventoryRecords, inventoryMarker, err := ensureRecords(layout, cfg, metadata, hostID, "inventory", inventoryInput, validation.Inventory, nil)
	if err != nil {
		return fail(err)
	}
	validation.Inventory = inventoryRecords
	emitProgress(options.Progress, Progress{Stage: domain.JobInventory, Current: int64(len(validation.Inventory)), Total: int64(len(validation.Inventory)), Message: "inventory committed"})
	if err := check("after_inventory", len(validation.Inventory)); err != nil {
		return fail(err)
	}

	events, selected, objects, eventsMarker, err := runParseAndNormalize(ctx, options, layout, cfg, metadata, hostID, operationID, validation, inventoryMarker.OutputHash, &result, check, advance)
	if err != nil {
		return fail(err)
	}
	result.Events = len(events)

	if err := advance(domain.JobFiltering, "applying deterministic rules"); err != nil {
		return fail(err)
	}
	decisionsInput := workspace.StableID("decisions", eventsMarker.OutputHash)
	var decisions []domain.FilterDecision
	decisionsMarker, markerErr := readStage(layout, "decisions", decisionsInput)
	if markerErr == nil {
		decisions, err = loadMarkedRecords[domain.FilterDecision](layout, decisionsMarker)
	} else if errors.Is(markerErr, os.ErrNotExist) {
		decisions, err = evaluateRules(ctx, events)
		if err == nil {
			decisions, decisionsMarker, err = ensureRecords(layout, cfg, metadata, hostID, "decisions", decisionsInput, decisions, nil)
		}
	} else {
		err = markerErr
	}
	if err != nil {
		return fail(err)
	}
	result.Decisions = len(decisions)
	if err := runYARA(ctx, options, layout, cfg, metadata, hostID, jobID, operationID, inventoryMarker.OutputHash, selected, objects, &result); err != nil {
		return fail(err)
	}
	if err := runEncoder(ctx, options, layout, cfg, metadata, hostID, jobID, operationID, events, decisions, decisionsMarker, &result, advance); err != nil {
		return fail(err)
	}

	if err := runEpisodesInsightsExport(ctx, options, layout, cfg, metadata, hostID, validation, events, decisions, eventsMarker, decisionsMarker, &result, advance); err != nil {
		return fail(err)
	}
	return result, nil
}

func runEncoder(ctx context.Context, options AnalyzeOptions, layout workspace.Layout, cfg config.Config, metadata workspace.Metadata, hostID, jobID, operationID string, events []domain.EventRecord, decisions []domain.FilterDecision, decisionsMarker receipt.StageMarker, result *AnalyzeResult, advance func(domain.JobState, string) error) error {
	transitionReason := "optional encoder not configured; deterministic fallback retained"
	if options.EncoderExecutable != "" {
		transitionReason = "running selected events through optional encoder"
	}
	if err := advance(domain.JobEncoding, transitionReason); err != nil {
		return err
	}
	if options.EncoderExecutable == "" {
		return nil
	}
	if options.EncoderModelPath == "" || options.EncoderModelID == "" || options.EncoderModelSHA256 == "" {
		return errors.New("enabled encoder requires model path, model ID and model SHA-256")
	}
	actualModelHash, err := hashFile(options.EncoderModelPath)
	if err != nil {
		return fmt.Errorf("verify encoder model: %w", err)
	}
	if !strings.EqualFold(actualModelHash, options.EncoderModelSHA256) {
		return fmt.Errorf("encoder model SHA-256 mismatch: got %s", actualModelHash)
	}
	runner, err := newAdapter(adapter.Config{Executable: options.EncoderExecutable, ExpectedSHA256: options.EncoderSHA256, Args: []string{"--model", options.EncoderModelPath}, Timeout: cfg.AdapterTimeout})
	if err != nil {
		return err
	}
	gateway, err := encoder.New(encoder.Config{Runner: runner, ModelID: options.EncoderModelID, ModelSHA256: strings.ToLower(options.EncoderModelSHA256), BatchSize: cfg.EncoderBatchSize, MaxRetries: 1, BreakerFailures: 2, BreakerCooldown: time.Minute, JobID: jobID, OperationID: operationID, SepiaVersion: version.Version})
	if err != nil {
		return err
	}
	selectedIDs := make(map[string]bool, len(decisions))
	for _, decision := range decisions {
		selectedIDs[decision.EventID] = decision.Selected
	}
	var candidates []domain.EventRecord
	for _, event := range events {
		if selectedIDs[event.EventID] {
			candidates = append(candidates, event)
		}
	}
	encoderResult, enrichErr := enrichEvents(gateway, ctx, candidates)
	if enrichErr != nil {
		result.Warnings = append(result.Warnings, "Encoder enrichment incomplete: "+enrichErr.Error())
	} else {
		result.Enrichments = len(encoderResult.Enrichments)
		if _, _, err := ensureRecords(layout, cfg, metadata, hostID, "enrichments", workspace.StableID("enrichments", decisionsMarker.OutputHash, options.EncoderModelSHA256), encoderResult.Enrichments, nil); err != nil {
			return err
		}
		for _, encoderReceipt := range encoderResult.Receipts {
			if err := persistReceipt(layout, encoderReceipt); err != nil {
				return err
			}
		}
	}
	return nil
}

func yaraCandidate(artifact domain.ArtifactRecord) bool {
	path := strings.ToLower(filepath.ToSlash(artifact.OriginalPath))
	ext := strings.ToLower(filepath.Ext(path))
	return strings.Contains(path, "/tmp/") || strings.Contains(path, "/var/tmp/") || ext == ".sh" || ext == ".py" || ext == ".pl" || ext == ".elf" || ext == ".exe"
}

func runEpisodesInsightsExport(ctx context.Context, options AnalyzeOptions, layout workspace.Layout, cfg config.Config, metadata workspace.Metadata, hostID string, validation bundle.Result, events []domain.EventRecord, decisions []domain.FilterDecision, eventsMarker, decisionsMarker receipt.StageMarker, result *AnalyzeResult, advance func(domain.JobState, string) error) error {
	if err := advance(domain.JobCorrelating, "correlating selected events"); err != nil {
		return err
	}
	episodesInput := workspace.StableID("episodes", eventsMarker.OutputHash, decisionsMarker.OutputHash)
	var episodes []domain.EpisodeRecord
	episodesMarker, markerErr := readStage(layout, "episodes", episodesInput)
	var err error
	if markerErr == nil {
		episodes, err = loadMarkedRecords[domain.EpisodeRecord](layout, episodesMarker)
	} else if errors.Is(markerErr, os.ErrNotExist) {
		episodes, err = correlateEpisodes(ctx, events, decisions, correlation.Options{})
		if err == nil {
			episodes, episodesMarker, err = ensureRecords(layout, cfg, metadata, hostID, "episodes", episodesInput, episodes, nil)
		}
	} else {
		err = markerErr
	}
	if err != nil {
		return err
	}
	insightsInput := workspace.StableID("insights", episodesMarker.OutputHash, metadata.CreatedAtUTC.Format(time.RFC3339Nano))
	var insights []domain.InsightRecord
	insightsMarker, markerErr := readStage(layout, "insights", insightsInput)
	if markerErr == nil {
		insights, err = loadMarkedRecords[domain.InsightRecord](layout, insightsMarker)
	} else if errors.Is(markerErr, os.ErrNotExist) {
		insights, err = buildInsights(ctx, episodes, metadata.CreatedAtUTC)
		if err == nil {
			insights, insightsMarker, err = ensureRecords(layout, cfg, metadata, hostID, "insights", insightsInput, insights, nil)
		}
	} else {
		err = markerErr
	}
	if err != nil {
		return err
	}
	result.Episodes = len(episodes)
	result.Insights = len(insights)

	if err := advance(domain.JobExporting, "writing portable exports"); err != nil {
		return err
	}
	coverage := map[string]any{
		"bundle": validation.ManifestInfo.BundleID, "inventory_records": len(validation.Inventory), "events": len(events),
		"package_state": validation.Package.State, "payload_state": validation.Payload.State, "collection_state": validation.Collection.State,
		"parser_warnings": len(result.Warnings),
	}
	exportInput := workspace.StableID("export", eventsMarker.OutputHash, episodesMarker.OutputHash, insightsMarker.OutputHash, hashJSON(coverage), hashJSON(result.Warnings))
	exportResult, err := resumableExport(ctx, layout, metadata, exportInput, export.Dataset{Timeline: events, Insights: insights, Episodes: episodes, Coverage: coverage, Errors: result.Warnings}, options.Fault)
	if err != nil {
		return err
	}
	result.Exports = exportResult.Artifacts
	if err := advance(domain.JobComplete, "analysis complete"); err != nil {
		return err
	}
	emitProgress(options.Progress, Progress{Stage: domain.JobComplete, Current: int64(len(events)), Total: int64(len(events)), Message: "analysis complete"})
	return nil
}

func runYARA(ctx context.Context, options AnalyzeOptions, layout workspace.Layout, cfg config.Config, metadata workspace.Metadata, hostID, jobID, operationID, invOutputHash string, selected []domain.ArtifactRecord, objects map[string]string, result *AnalyzeResult) error {
	if options.YARAExecutable == "" {
		return nil
	}
	runner, err := newAdapter(adapter.Config{Executable: options.YARAExecutable, ExpectedSHA256: options.YARASHA256, Timeout: cfg.AdapterTimeout})
	if err != nil {
		return err
	}
	gateway, err := yara.New(yara.Config{Runner: runner, RulesetPath: options.YARARulesetPath, RulesetSHA256: strings.ToLower(options.YARARulesetSHA256), JobID: jobID, OperationID: operationID, SepiaVersion: version.Version})
	if err != nil {
		return err
	}
	var yaraObjects []yara.Object
	for _, artifact := range selected {
		objectPath, ok := objects[artifact.ArtifactID]
		if !ok || !yaraCandidate(artifact) {
			continue
		}
		yaraObjects = append(yaraObjects, yara.Object{ObjectID: artifact.ObjectID, Path: objectPath, SHA256: artifact.SHA256, Size: artifact.Size, Selected: true})
	}
	yaraResult, scanErr := scanYARA(gateway, ctx, yaraObjects)
	if scanErr != nil {
		result.Warnings = append(result.Warnings, "YARA enrichment incomplete: "+scanErr.Error())
	} else {
		result.YARAMatches = len(yaraResult.Matches)
		if _, _, err := ensureRecords(layout, cfg, metadata, hostID, "yara", workspace.StableID("yara", invOutputHash, options.YARARulesetSHA256), yaraResult.Matches, nil); err != nil {
			return err
		}
		if err := persistReceipt(layout, yaraResult.Receipt); err != nil {
			return err
		}
	}
	return nil
}

func runParseAndNormalize(ctx context.Context, options AnalyzeOptions, layout workspace.Layout, cfg config.Config, metadata workspace.Metadata, hostID, operationID string, validation bundle.Result, invOutputHash string, result *AnalyzeResult, check func(string, int) error, advance func(domain.JobState, string) error) ([]domain.EventRecord, []domain.ArtifactRecord, map[string]string, receipt.StageMarker, error) {
	if err := advance(domain.JobParsing, "parsing selected artifacts"); err != nil {
		return nil, nil, nil, receipt.StageMarker{}, err
	}
	eventsInput := workspace.StableID("events", invOutputHash)
	eventsMarker, markerErr := readStage(layout, "events", eventsInput)
	selected := selectParseCandidates(options, validation.Inventory)
	objects := make(map[string]string)
	if markerErr != nil || options.YARAExecutable != "" {
		var err error
		objects, err = buildParseObjects(ctx, options, layout, cfg, validation, selected)
		if err != nil {
			return nil, selected, objects, eventsMarker, err
		}
	}
	events, eventsMarker, err := loadOrParseEvents(ctx, options, layout, cfg, metadata, hostID, operationID, validation, eventsInput, eventsMarker, markerErr, objects, result, check, advance)
	return events, selected, objects, eventsMarker, err
}

// selectParseCandidates keeps collected artifacts that have parser candidates or
// qualify for YARA scanning, preserving inventory order.
func selectParseCandidates(options AnalyzeOptions, inventory []domain.ArtifactRecord) []domain.ArtifactRecord {
	selected := make([]domain.ArtifactRecord, 0)
	for _, artifact := range inventory {
		if isParseCandidate(options, artifact) {
			selected = append(selected, artifact)
		}
	}
	return selected
}

func isParseCandidate(options AnalyzeOptions, artifact domain.ArtifactRecord) bool {
	if artifact.Status != "collected" {
		return false
	}
	if len(artifact.ParserCandidates) > 0 {
		return true
	}
	return options.YARAExecutable != "" && yaraCandidate(artifact)
}

// buildParseObjects maps each selected artifact to a readable object path,
// either directly from the hammer layout or by materializing the bundle.
func buildParseObjects(ctx context.Context, options AnalyzeOptions, layout workspace.Layout, cfg config.Config, validation bundle.Result, selected []domain.ArtifactRecord) (map[string]string, error) {
	if validation.ManifestInfo.ToolName == "octopus-hammer" {
		objects := make(map[string]string, len(selected))
		for _, artifact := range selected {
			objects[artifact.ArtifactID] = artifact.TargetPath
		}
		return objects, nil
	}
	return materializeBundle(ctx, options.BundlePath, validation.Root, filepath.Join(layout.Root, "objects"), cfg, selected)
}

// loadOrParseEvents serves committed events from the durable stage marker or
// runs the parse + normalize pipeline when the stage has not been produced.
func loadOrParseEvents(ctx context.Context, options AnalyzeOptions, layout workspace.Layout, cfg config.Config, metadata workspace.Metadata, hostID, operationID string, validation bundle.Result, eventsInput string, eventsMarker receipt.StageMarker, markerErr error, objects map[string]string, result *AnalyzeResult, check func(string, int) error, advance func(domain.JobState, string) error) ([]domain.EventRecord, receipt.StageMarker, error) {
	if markerErr == nil {
		events, err := loadMarkedRecords[domain.EventRecord](layout, eventsMarker)
		if err == nil {
			result.Warnings = append(result.Warnings, eventsMarker.Warnings...)
		}
		return events, eventsMarker, err
	}
	if !errors.Is(markerErr, os.ErrNotExist) {
		return nil, receipt.StageMarker{}, markerErr
	}
	rawEvents, err := parseRawEvents(ctx, options, validation, objects, result, check)
	if err != nil {
		return nil, receipt.StageMarker{}, err
	}
	if err := advance(domain.JobNormalizing, "normalizing events"); err != nil {
		return nil, receipt.StageMarker{}, err
	}
	events, err := normalizeRawEvents(ctx, operationID, hostID, validation, rawEvents, check)
	if err != nil {
		return nil, receipt.StageMarker{}, err
	}
	events, eventsMarker, err = ensureRecords(layout, cfg, metadata, hostID, "events", eventsInput, events, result.Warnings)
	return events, eventsMarker, err
}

// parseRawEvents runs every artifact through its parser candidates, collecting
// raw events and recording parser warnings in encounter order.
func parseRawEvents(ctx context.Context, options AnalyzeOptions, validation bundle.Result, objects map[string]string, result *AnalyzeResult, check func(string, int) error) ([]parser.RawEvent, error) {
	rawEvents := make([]parser.RawEvent, 0, len(validation.Inventory))
	for i, artifact := range validation.Inventory {
		if err := check("during_parse", i); err != nil {
			return nil, err
		}
		if artifact.Metadata != nil {
			_ = parseMetadata(ctx, artifact, func(raw parser.RawEvent) error {
				rawEvents = append(rawEvents, raw)
				return nil
			})
		}
		objectPath, ok := objects[artifact.ArtifactID]
		if ok {
			for _, parserID := range artifact.ParserCandidates {
				implementation := parserForID(parserID)
				if implementation == nil {
					continue
				}
				file, openErr := openFile(objectPath)
				if openErr != nil {
					return nil, openErr
				}
				parseErr := implementation.Parse(ctx, file, artifact.ArtifactID, func(raw parser.RawEvent) error {
					raw.SourceSHA256 = artifact.SHA256
					raw.VerificationState = artifact.VerificationState
					rawEvents = append(rawEvents, raw)
					return nil
				})
				_ = file.Close()
				if parseErr != nil {
					var coverage *parser.CoverageError
					if errors.As(parseErr, &coverage) {
						result.Warnings = append(result.Warnings, fmt.Sprintf("%s: %v", artifact.OriginalPath, parseErr))
						continue
					}
					result.Warnings = append(result.Warnings, fmt.Sprintf("parser %s on %s: %v", parserID, artifact.OriginalPath, parseErr))
				}
			}
		}
		if i%1000 == 0 {
			emitProgress(options.Progress, Progress{Stage: domain.JobParsing, Current: int64(i), Total: int64(len(validation.Inventory)), Message: "parsing artifacts"})
		}
	}
	return rawEvents, nil
}

// normalizeRawEvents converts raw events into durable records, sorted for
// deterministic global ordering.
func normalizeRawEvents(ctx context.Context, operationID, hostID string, validation bundle.Result, rawEvents []parser.RawEvent, check func(string, int) error) ([]domain.EventRecord, error) {
	events := make([]domain.EventRecord, 0, len(rawEvents))
	normalizationContext := normalize.Context{OperationID: operationID, BundleID: validation.ManifestInfo.BundleID, HostID: hostID}
	for i, raw := range rawEvents {
		if err := check("during_normalization", i); err != nil {
			return nil, err
		}
		event, err := normalizeEvent(ctx, normalizationContext, raw)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	timeline.Sort(events)
	return events, nil
}

func persistReceipt(layout workspace.Layout, record domain.ReceiptRecord) error {
	if record.ReceiptID == "" {
		return errors.New("receipt_id is required")
	}
	// Gateway receipts describe an adapter invocation, not a durable file. The
	// stage writer persists the corresponding verifiable output receipt.
	if record.OutputPath == "" {
		return nil
	}
	path := filepath.Join(layout.Receipts, record.ReceiptID+".json")
	if existing, err := readReceipt(layout, record.ReceiptID); err == nil {
		if existing.OutputHash != record.OutputHash || existing.OutputPath != record.OutputPath || existing.RecordsWritten != record.RecordsWritten {
			return fmt.Errorf("%w: receipt %s", receipt.ErrDivergentOutput, record.ReceiptID)
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return writeJSONAtomic(path, record, 0o600)
}

func hashFile(path string) (string, error) {
	file, err := openFile(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hasher := sha256.New()
	if _, err := copyFile(hasher, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func writeRecords[T any](layout workspace.Layout, cfg config.Config, metadata workspace.Metadata, hostID, stage string, records []T) ([]domain.ReceiptRecord, error) {
	writer, err := newRecordWriter(layout, cfg, receipt.Options{JobID: metadata.JobID, OperationID: metadata.OperationID, HostID: hostID, Stage: stage})
	if err != nil {
		return nil, err
	}
	for _, record := range records {
		if err := writeRecord(writer, record); err != nil {
			return nil, err
		}
	}
	if err := closeRecordWriter(writer); err != nil {
		return nil, err
	}
	return writer.Receipts(), nil
}

func ensureRecords[T any](layout workspace.Layout, cfg config.Config, metadata workspace.Metadata, hostID, stage, inputHash string, generated []T, warnings []string) ([]T, receipt.StageMarker, error) {
	marker, err := receipt.ReadStage(layout, stage, inputHash)
	if err == nil {
		records, loadErr := loadMarkedRecords[T](layout, marker)
		return records, marker, loadErr
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, receipt.StageMarker{}, err
	}
	receipts, err := writeRecords(layout, cfg, metadata, hostID, stage, generated)
	if err != nil {
		return nil, receipt.StageMarker{}, err
	}
	marker, err = commitStage(layout, stage, inputHash, receipts, warnings)
	return generated, marker, err
}

func loadMarkedRecords[T any](layout workspace.Layout, marker receipt.StageMarker) ([]T, error) {
	records, err := LoadRecords[T](layout.Root, marker.Stage)
	if err != nil {
		return nil, err
	}
	if int64(len(records)) != marker.RecordsWritten {
		return nil, fmt.Errorf("%w: stage %s loaded %d records, marker contains %d", receipt.ErrDivergentOutput, marker.Stage, len(records), marker.RecordsWritten)
	}
	return records, nil
}

func hashJSON(value any) string {
	encoded, _ := json.Marshal(value)
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func storedOptions(options AnalyzeOptions, cfg config.Config) *workspace.ResumeOptions {
	return &workspace.ResumeOptions{
		ExpectedSHA256: options.ExpectedSHA256, SidecarPath: options.SidecarPath, TrustDir: options.TrustDir, Config: cfg,
		EncoderExecutable: options.EncoderExecutable, EncoderSHA256: options.EncoderSHA256, EncoderModelPath: options.EncoderModelPath,
		EncoderModelID: options.EncoderModelID, EncoderModelSHA256: options.EncoderModelSHA256,
		YARAExecutable: options.YARAExecutable, YARASHA256: options.YARASHA256, YARARulesetPath: options.YARARulesetPath, YARARulesetSHA256: options.YARARulesetSHA256,
	}
}

func applyStoredOptions(options *AnalyzeOptions, metadata workspace.Metadata) {
	stored := metadata.Resume
	if options.BundlePath == "" {
		options.BundlePath = metadata.BundlePath
	}
	if options.ExpectedSHA256 == "" {
		options.ExpectedSHA256 = stored.ExpectedSHA256
	}
	if options.SidecarPath == "" {
		options.SidecarPath = stored.SidecarPath
	}
	if options.TrustDir == "" {
		options.TrustDir = stored.TrustDir
	}
	if options.Config.MaxBundleEntries == 0 {
		options.Config = stored.Config
	}
	if options.EncoderExecutable == "" {
		options.EncoderExecutable = stored.EncoderExecutable
	}
	if options.EncoderSHA256 == "" {
		options.EncoderSHA256 = stored.EncoderSHA256
	}
	if options.EncoderModelPath == "" {
		options.EncoderModelPath = stored.EncoderModelPath
	}
	if options.EncoderModelID == "" {
		options.EncoderModelID = stored.EncoderModelID
	}
	if options.EncoderModelSHA256 == "" {
		options.EncoderModelSHA256 = stored.EncoderModelSHA256
	}
	if options.YARAExecutable == "" {
		options.YARAExecutable = stored.YARAExecutable
	}
	if options.YARASHA256 == "" {
		options.YARASHA256 = stored.YARASHA256
	}
	if options.YARARulesetPath == "" {
		options.YARARulesetPath = stored.YARARulesetPath
	}
	if options.YARARulesetSHA256 == "" {
		options.YARARulesetSHA256 = stored.YARARulesetSHA256
	}
}

func advanceController(ctrl *controller.Controller, target domain.JobState, reason string) error {
	order := []domain.JobState{domain.JobCreated, domain.JobPreflight, domain.JobValidating, domain.JobInventory, domain.JobParsing, domain.JobNormalizing, domain.JobFiltering, domain.JobEncoding, domain.JobCorrelating, domain.JobExporting, domain.JobComplete}
	index := func(state domain.JobState) int {
		for i, candidate := range order {
			if candidate == state {
				return i
			}
		}
		return -1
	}
	current, wanted := index(ctrl.State()), index(target)
	if current < 0 || wanted < 0 {
		return fmt.Errorf("cannot advance controller from %s to %s", ctrl.State(), target)
	}
	for current < wanted {
		current++
		if err := ctrl.Transition(order[current], reason); err != nil {
			return err
		}
	}
	return nil
}

func persistValidation(path string, validation bundle.Result) error {
	if f, err := openFile(path); err == nil {
		defer f.Close()
		var existing bundle.Result
		if err := json.NewDecoder(f).Decode(&existing); err != nil || !strings.EqualFold(existing.SHA256, validation.SHA256) {
			return fmt.Errorf("%w: existing validation does not match bundle", receipt.ErrDivergentOutput)
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return writeJSONAtomic(path, validation, 0o600)
}

func resumableExport(ctx context.Context, layout workspace.Layout, metadata workspace.Metadata, inputHash string, data export.Dataset, fault func(string, int) error) (export.Result, error) {
	if marker, err := readStage(layout, "export", inputHash); err == nil {
		return exportResultFromMarker(layout, marker)
	} else if !errors.Is(err, os.ErrNotExist) {
		return export.Result{}, err
	}
	temp, err := makeTemporaryDir(filepath.Join(layout.Root, "temp"), "export-")
	if err != nil {
		return export.Result{}, err
	}
	defer os.RemoveAll(temp)
	generated, err := writeExports(export.Config{Directory: temp, JobID: metadata.JobID, OperationID: metadata.OperationID, SepiaVersion: version.Version}, data)
	if err != nil {
		return export.Result{}, err
	}
	var result export.Result
	var receipts []domain.ReceiptRecord
	for i, artifact := range generated.Artifacts {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		rel, err := relativePath(temp, artifact.Path)
		if err != nil {
			return result, err
		}
		target := filepath.Join(layout.Root, "exports", rel)
		record, found, err := findExportReceipt(layout, artifact.Receipt.Stage, artifact.Receipt.InputHash)
		if err != nil {
			return result, err
		}
		if found {
			if filepath.Clean(filepath.Join(layout.Root, filepath.FromSlash(record.OutputPath))) != filepath.Clean(target) {
				return result, fmt.Errorf("%w: export receipt target changed", receipt.ErrDivergentOutput)
			}
		} else {
			if actual, hashErr := hashFile(target); hashErr == nil {
				if !strings.EqualFold(actual, artifact.SHA256) {
					return result, fmt.Errorf("%w: export %s", receipt.ErrDivergentOutput, rel)
				}
			} else if errors.Is(hashErr, os.ErrNotExist) {
				if err := fsutil.WriteAtomic(target, 0o600, func(dst *os.File) error {
					src, err := openFile(artifact.Path)
					if err != nil {
						return err
					}
					defer src.Close()
					_, err = copyFile(dst, src)
					return err
				}); err != nil {
					return result, err
				}
			} else {
				return result, hashErr
			}
			record = artifact.Receipt
			relTarget, _ := relativePath(layout.Root, target)
			record.OutputPath = filepath.ToSlash(relTarget)
			if err := persistReceipt(layout, record); err != nil {
				return result, err
			}
		}
		receipts = append(receipts, record)
		result.Artifacts = append(result.Artifacts, export.Artifact{Path: target, SHA256: record.OutputHash, Receipt: record})
		if fault != nil {
			if err := fault("export_partial", i+1); err != nil {
				return result, err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if _, err := commitStage(layout, "export", inputHash, receipts, nil); err != nil {
		return result, err
	}
	return result, nil
}

func findExportReceipt(layout workspace.Layout, stage, inputHash string) (domain.ReceiptRecord, bool, error) {
	entries, err := readDirectory(layout.Receipts)
	if err != nil {
		return domain.ReceiptRecord{}, false, err
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		record, err := readReceipt(layout, id)
		if err != nil {
			return record, false, err
		}
		if record.Stage == stage && strings.EqualFold(record.InputHash, inputHash) {
			return record, true, nil
		}
	}
	return domain.ReceiptRecord{}, false, nil
}

func exportResultFromMarker(layout workspace.Layout, marker receipt.StageMarker) (export.Result, error) {
	var result export.Result
	for _, id := range marker.ReceiptIDs {
		record, err := readReceipt(layout, id)
		if err != nil {
			return result, err
		}
		path := filepath.Join(layout.Root, filepath.FromSlash(record.OutputPath))
		result.Artifacts = append(result.Artifacts, export.Artifact{Path: path, SHA256: record.OutputHash, Receipt: record})
	}
	return result, nil
}

func loadCompletedResult(layout workspace.Layout, validation bundle.Result, result AnalyzeResult) (AnalyzeResult, error) {
	var err error
	if result.Validation.SHA256 == "" {
		result.Validation = validation
	}
	stages := []struct {
		name string
		load func() error
	}{
		{"inventory", func() error {
			values, marker, e := loadAnyMarked[domain.ArtifactRecord](layout, "inventory")
			if e == nil {
				result.Validation.Inventory = values
				_ = marker
			}
			return e
		}},
		{"events", func() error {
			values, marker, e := loadAnyMarked[domain.EventRecord](layout, "events")
			if e == nil {
				result.Events = len(values)
				result.Warnings = marker.Warnings
			}
			return e
		}},
		{"decisions", func() error {
			values, _, e := loadAnyMarked[domain.FilterDecision](layout, "decisions")
			if e == nil {
				result.Decisions = len(values)
			}
			return e
		}},
		{"episodes", func() error {
			values, _, e := loadAnyMarked[domain.EpisodeRecord](layout, "episodes")
			if e == nil {
				result.Episodes = len(values)
			}
			return e
		}},
		{"insights", func() error {
			values, _, e := loadAnyMarked[domain.InsightRecord](layout, "insights")
			if e == nil {
				result.Insights = len(values)
			}
			return e
		}},
	}
	for _, stage := range stages {
		if err = stage.load(); err != nil {
			return result, fmt.Errorf("load completed %s: %w", stage.name, err)
		}
	}
	_, exportMarker, err := loadAnyMarked[json.RawMessage](layout, "export")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return result, err
	}
	result.Exports, err = func() ([]export.Artifact, error) {
		value, e := exportResultFromMarker(layout, exportMarker)
		return value.Artifacts, e
	}()
	return result, err
}

func loadAnyMarked[T any](layout workspace.Layout, stage string) ([]T, receipt.StageMarker, error) {
	f, err := os.Open(receipt.MarkerPath(layout, stage))
	if err != nil {
		return nil, receipt.StageMarker{}, err
	}
	var marker receipt.StageMarker
	decodeErr := json.NewDecoder(f).Decode(&marker)
	_ = f.Close()
	if decodeErr != nil {
		return nil, marker, decodeErr
	}
	marker, err = readStage(layout, stage, marker.InputHash)
	if err != nil {
		return nil, marker, err
	}
	if stage == "export" {
		return nil, marker, nil
	}
	values, err := loadMarkedRecords[T](layout, marker)
	return values, marker, err
}

func parserByID(id string) parser.Parser {
	switch id {
	case "linux-syslog":
		return parser.Syslog{}
	case "linux-auth-text":
		return parser.AuthText{}
	case "linux-shell-history":
		return parser.ShellHistory{}
	case "linux-passwd":
		return parser.AccountFile{}
	case "linux-group":
		return parser.AccountFile{Group: true}
	case "linux-pacman":
		return parser.Pacman{}
	case "linux-systemd-unit":
		return parser.SystemdUnit{}
	case "linux-wtmp":
		return parser.UTMP{}
	case "linux-btmp":
		return parser.UTMP{Failed: true}
	case "linux-journald":
		return parser.Journald{}
	case "windows-evtx":
		return parser.EVTX{}
	case "windows-prefetch":
		return parser.Prefetch{}
	case "windows-registry-reg":
		return parser.RegistryExport{}
	case "windows-powershell-log":
		return parser.PowerShellLog{}
	case "windows-powershell-history":
		return parser.PowerShellHistory{}
	case "windows-browser-history":
		return parser.BrowserHistory{}
	case "windows-mft-csv":
		return parser.MFTCSV{}
	case "windows-amcache-text":
		return parser.AmcacheExport{}
	case "windows-shimcache-text":
		return parser.ShimcacheExport{}
	default:
		return nil
	}
}

func LoadRecords[T any](root, stage string) ([]T, error) {
	pattern := filepath.Join(root, "data", stage, "part-*.jsonl")
	paths, err := globFiles(pattern)
	if err != nil {
		return nil, err
	}
	var result []T
	for _, path := range paths {
		file, err := openFile(path)
		if err != nil {
			return nil, err
		}
		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
		for scanner.Scan() {
			var record T
			if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
				_ = file.Close()
				return nil, fmt.Errorf("decode %s: %w", path, err)
			}
			result = append(result, record)
		}
		scanErr := scanner.Err()
		_ = file.Close()
		if scanErr != nil {
			return nil, scanErr
		}
	}
	return result, nil
}

func SearchEvents(root, query string) ([]domain.EventRecord, error) {
	events, err := LoadRecords[domain.EventRecord](root, "events")
	if err != nil {
		return nil, err
	}
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return events, nil
	}
	filtered := events[:0]
	for _, event := range events {
		haystack := strings.ToLower(strings.Join([]string{event.Description, event.User, event.Process, event.CommandLine, event.FilePath, event.SourceIP}, " "))
		if strings.Contains(haystack, query) {
			filtered = append(filtered, event)
		}
	}
	return filtered, nil
}

func Recover(root string, dryRun bool) (receipt.RecoveryReport, error) {
	layout, _, err := workspace.Open(root)
	if err != nil {
		return receipt.RecoveryReport{}, err
	}
	return receipt.Recover(layout, receipt.RecoveryOptions{DryRun: dryRun})
}

func emitProgress(callback func(Progress), progress Progress) {
	if callback != nil {
		callback(progress)
	}
}
