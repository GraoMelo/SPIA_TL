package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/armorking/sepia/internal/app"
	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/controller"
	"github.com/armorking/sepia/internal/domain"
	sepiaexport "github.com/armorking/sepia/internal/export"
	"github.com/armorking/sepia/internal/operation"
	"github.com/armorking/sepia/internal/version"
	"github.com/armorking/sepia/internal/workspace"
)

type inspection struct {
	Workspace string             `json:"workspace"`
	Metadata  workspace.Metadata `json:"metadata"`
	State     domain.JobState    `json:"state"`
	Sequence  int64              `json:"sequence"`
}

type resumeResult struct {
	Inspection inspection         `json:"inspection"`
	Recovery   any                `json:"recovery"`
	Safe       bool               `json:"automatic_resume_safe"`
	Message    string             `json:"message"`
	Execution  *app.AnalyzeResult `json:"execution,omitempty"`
}

var (
	analyzeOperation = operation.Analyze
	analyzeBundle    = app.Analyze
	searchEvents     = app.SearchEvents
	openWorkspace    = workspace.Open
	loadEvents       = app.LoadRecords[domain.EventRecord]
	loadInsights     = app.LoadRecords[domain.InsightRecord]
	loadEpisodes     = app.LoadRecords[domain.EpisodeRecord]
	exportDataset    = sepiaexport.WriteAll
	recoverWorkspace = app.Recover
	inspectWorkspace = inspect
)

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return exitUsage
	}
	var err error
	switch args[0] {
	case "inspect", "status":
		err = runInspect(args[0], args[1:], stdout, stderr)
	case "validate", "inventory":
		err = runValidate(ctx, args[0], args[1:], stdout, stderr)
	case "analyze":
		err = runAnalyze(ctx, args[1:], stdout, stderr)
	case "analyze-operation":
		err = runAnalyzeOperation(ctx, args[1:], stdout, stderr)
	case "search":
		err = runSearch(args[1:], stdout, stderr)
	case "export":
		err = runExport(args[1:], stdout, stderr)
	case "recover":
		err = runRecover(args[1:], stdout, stderr)
	case "resume":
		err = runResume(ctx, args[1:], stdout, stderr)
	case "help", "-h", "--help":
		usage(stdout)
		return exitOK
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		usage(stderr)
		return exitUsage
	}
	if err == nil {
		return exitOK
	}
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	if errors.Is(err, errUsage) {
		return exitUsage
	}
	fmt.Fprintf(stderr, "sepia-cli: %v\n", err)
	if errors.Is(ctx.Err(), context.Canceled) {
		return exitCancelled
	}
	return exitFailure
}

func runAnalyzeOperation(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("analyze-operation", stderr)
	manifest := fs.String("manifest", "", "operation manifest JSON")
	workspaceRoot := fs.String("workspace", "", "operation workspace (overrides workspace_root)")
	trust := fs.String("trust-dir", "", "trusted key directory")
	asJSON := fs.Bool("json", false, "write JSON result")
	progressJSONL := fs.Bool("progress-jsonl", false, "write operation and child progress JSONL to stderr")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *manifest == "" || fs.NArg() != 0 {
		fs.Usage()
		return errUsage
	}
	var progress func(operation.Status)
	if *progressJSONL {
		encoder := json.NewEncoder(stderr)
		progress = func(item operation.Status) { _ = encoder.Encode(item) }
	}
	result, err := analyzeOperation(ctx, operation.Options{ManifestPath: *manifest, WorkspaceRoot: *workspaceRoot, TrustDir: *trust, Progress: progress, Config: config.Default()})
	if err != nil {
		return err
	}
	return output(stdout, *asJSON, result, fmt.Sprintf("operation %s: workspace=%s hosts=%d events=%d errors=%d", result.State, result.Workspace, len(result.Hosts), result.Events, len(result.Errors)))
}

var errUsage = errors.New("invalid command usage")

func output(w io.Writer, asJSON bool, value any, human string) error {
	if asJSON {
		encoder := json.NewEncoder(w)
		encoder.SetIndent("", "  ")
		return encoder.Encode(value)
	}
	_, err := fmt.Fprintln(w, human)
	return err
}

func parseRoot(command string, args []string, stderr io.Writer) (string, bool, error) {
	fs := newFlagSet(command, stderr)
	root := fs.String("workspace", "", "operation workspace")
	asJSON := fs.Bool("json", false, "write JSON output")
	if err := fs.Parse(args); err != nil {
		return "", false, err
	}
	if *root == "" || fs.NArg() != 0 {
		fs.Usage()
		return "", false, errUsage
	}
	return *root, *asJSON, nil
}

func inspect(root string) (inspection, error) {
	layout, metadata, err := workspace.Open(root)
	if err != nil {
		return inspection{}, err
	}
	state, sequence, err := controller.Inspect(layout)
	return inspection{Workspace: layout.Root, Metadata: metadata, State: state, Sequence: sequence}, err
}

func runInspect(command string, args []string, stdout, stderr io.Writer) error {
	root, asJSON, err := parseRoot(command, args, stderr)
	if err != nil {
		return err
	}
	result, err := inspect(root)
	if err != nil {
		return err
	}
	return output(stdout, asJSON, result, fmt.Sprintf("%s state=%s sequence=%d operation=%s job=%s", result.Workspace, result.State, result.Sequence, result.Metadata.OperationID, result.Metadata.JobID))
}

func validationFlags(command string, args []string, stderr io.Writer) (*flag.FlagSet, *string, *string, *string, *string, *bool, error) {
	fs := newFlagSet(command, stderr)
	bundle := fs.String("bundle", "", "evidence bundle path")
	hash := fs.String("sha256", "", "expected bundle SHA-256")
	sidecar := fs.String("sidecar", "", "external archive SHA-256 sidecar path")
	trust := fs.String("trust-dir", "", "trusted key directory")
	asJSON := fs.Bool("json", false, "write JSON output")
	err := fs.Parse(args)
	return fs, bundle, hash, sidecar, trust, asJSON, err
}

func runValidate(ctx context.Context, command string, args []string, stdout, stderr io.Writer) error {
	fs, bundle, hash, sidecar, trust, asJSON, err := validationFlags(command, args, stderr)
	if err != nil {
		return err
	}
	if *bundle == "" || fs.NArg() != 0 {
		fs.Usage()
		return errUsage
	}
	result, err := app.Validate(ctx, *bundle, *hash, *sidecar, *trust, config.Default())
	if err != nil {
		return err
	}
	if command == "inventory" {
		return output(stdout, *asJSON, result.Inventory, fmt.Sprintf("inventory: %d artifacts (%d payload files, %d bytes)", len(result.Inventory), result.PayloadFiles, result.PayloadBytes))
	}
	return output(stdout, *asJSON, result, fmt.Sprintf("validated bundle=%s sha256=%s trust=%s payload_files=%d", result.ManifestInfo.BundleID, result.SHA256, result.Trust, result.PayloadFiles))
}

func runAnalyze(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("analyze", stderr)
	bundle := fs.String("bundle", "", "evidence bundle path")
	workspaceRoot := fs.String("workspace", "", "new operation workspace")
	hash := fs.String("sha256", "", "expected bundle SHA-256")
	sidecar := fs.String("sidecar", "", "external archive SHA-256 sidecar path")
	trust := fs.String("trust-dir", "", "trusted key directory")
	asJSON := fs.Bool("json", false, "write JSON result")
	progressJSONL := fs.Bool("progress-jsonl", false, "write progress JSONL to stderr")
	encoderExecutable := fs.String("encoder", "", "optional Encoderfile executable")
	encoderHash := fs.String("encoder-sha256", "", "Encoderfile executable SHA-256")
	modelPath := fs.String("model", "", "optional encoder model path")
	modelID := fs.String("model-id", "", "encoder model ID")
	modelHash := fs.String("model-sha256", "", "encoder model SHA-256")
	yaraExecutable := fs.String("yara", "", "optional YARA adapter executable")
	yaraHash := fs.String("yara-sha256", "", "YARA adapter executable SHA-256")
	yaraRules := fs.String("yara-rules", "", "YARA ruleset path")
	yaraRulesHash := fs.String("yara-rules-sha256", "", "YARA ruleset SHA-256")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *bundle == "" || *workspaceRoot == "" || fs.NArg() != 0 {
		fs.Usage()
		return errUsage
	}
	var progress func(app.Progress)
	if *progressJSONL {
		encoder := json.NewEncoder(stderr)
		progress = func(item app.Progress) { _ = encoder.Encode(item) }
	}
	result, err := analyzeBundle(ctx, app.AnalyzeOptions{
		BundlePath: *bundle, WorkspaceRoot: *workspaceRoot, ExpectedSHA256: *hash, SidecarPath: *sidecar, TrustDir: *trust,
		Config: config.Default(), Progress: progress,
		EncoderExecutable: *encoderExecutable, EncoderSHA256: *encoderHash, EncoderModelPath: *modelPath, EncoderModelID: *modelID, EncoderModelSHA256: *modelHash,
		YARAExecutable: *yaraExecutable, YARASHA256: *yaraHash, YARARulesetPath: *yaraRules, YARARulesetSHA256: *yaraRulesHash,
	})
	if err != nil {
		return err
	}
	return output(stdout, *asJSON, result, fmt.Sprintf("analysis COMPLETE: workspace=%s events=%d insights=%d warnings=%d", result.Workspace, result.Events, result.Insights, len(result.Warnings)))
}

func runSearch(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("search", stderr)
	root := fs.String("workspace", "", "operation workspace")
	query := fs.String("query", "", "case-insensitive event query")
	offset := fs.Int("offset", 0, "result offset")
	limit := fs.Int("limit", 100, "maximum results (1-1000)")
	asJSON := fs.Bool("json", false, "write JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *root == "" || *offset < 0 || *limit < 1 || *limit > 1000 || fs.NArg() != 0 {
		fs.Usage()
		return errUsage
	}
	events, err := searchEvents(*root, *query)
	if err != nil {
		return err
	}
	total := len(events)
	events = page(events, *offset, *limit)
	result := struct {
		Total  int                  `json:"total"`
		Offset int                  `json:"offset"`
		Events []domain.EventRecord `json:"events"`
	}{total, *offset, events}
	if *asJSON {
		return output(stdout, true, result, "")
	}
	for _, event := range events {
		stamp := "unknown-time"
		if event.TimestampUTC != nil {
			stamp = event.TimestampUTC.UTC().Format("2006-01-02T15:04:05.999999999Z07:00")
		}
		fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n", stamp, event.HostID, event.EventType, event.Description)
	}
	_, err = fmt.Fprintf(stdout, "showing %d of %d results from offset %d\n", len(events), total, *offset)
	return err
}

func page[T any](values []T, offset, limit int) []T {
	if offset >= len(values) {
		return []T{}
	}
	end := min(len(values), offset+limit)
	return values[offset:end]
}

func runExport(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("export", stderr)
	root := fs.String("workspace", "", "operation workspace")
	directory := fs.String("output", "", "export directory (default workspace/exports)")
	asJSON := fs.Bool("json", false, "write JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *root == "" || fs.NArg() != 0 {
		fs.Usage()
		return errUsage
	}
	_, metadata, err := openWorkspace(*root)
	if err != nil {
		return err
	}
	events, err := loadEvents(*root, "events")
	if err != nil {
		return err
	}
	insights, err := loadInsights(*root, "insights")
	if err != nil {
		return err
	}
	episodes, err := loadEpisodes(*root, "episodes")
	if err != nil {
		return err
	}
	if *directory == "" {
		*directory = filepath.Join(*root, "exports")
	}
	result, err := exportDataset(sepiaexport.Config{Directory: *directory, JobID: metadata.JobID, OperationID: metadata.OperationID, SepiaVersion: version.Version}, sepiaexport.Dataset{Timeline: events, Insights: insights, Episodes: episodes})
	if err != nil {
		return err
	}
	return output(stdout, *asJSON, result, fmt.Sprintf("exported %d artifacts to %s", len(result.Artifacts), *directory))
}

func runRecover(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("recover", stderr)
	root := fs.String("workspace", "", "operation workspace")
	dryRun := fs.Bool("dry-run", true, "audit only; set false to remove incomplete temporary files")
	asJSON := fs.Bool("json", false, "write JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *root == "" || fs.NArg() != 0 {
		fs.Usage()
		return errUsage
	}
	result, err := recoverWorkspace(*root, *dryRun)
	if err != nil {
		return err
	}
	return output(stdout, *asJSON, result, fmt.Sprintf("recovery audit: receipts=%d outputs=%d issues=%d dry_run=%t", result.ReceiptsVerified, result.OutputsVerified, len(result.Issues), *dryRun))
}

func runResume(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("resume", stderr)
	root := fs.String("workspace", "", "operation workspace")
	execute := fs.Bool("execute", false, "execute the audited resume")
	bundle := fs.String("bundle", "", "override stored evidence bundle path")
	hash := fs.String("sha256", "", "override stored expected bundle SHA-256")
	sidecar := fs.String("sidecar", "", "override stored sidecar path")
	trust := fs.String("trust-dir", "", "override stored trust directory")
	asJSON := fs.Bool("json", false, "write JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *root == "" || fs.NArg() != 0 {
		fs.Usage()
		return errUsage
	}
	recovery, err := recoverWorkspace(*root, true)
	if err != nil {
		return fmt.Errorf("dry-run recovery audit: %w", err)
	}
	status, err := inspectWorkspace(*root)
	if err != nil {
		return err
	}
	safe, message := assessResume(status.State, len(recovery.Issues))
	result := resumeResult{Inspection: status, Recovery: recovery, Safe: safe, Message: message}
	if !*execute {
		return output(stdout, *asJSON, result, fmt.Sprintf("state=%s sequence=%d; %s", status.State, status.Sequence, message))
	}
	if status.State == domain.JobComplete {
		return output(stdout, *asJSON, result, fmt.Sprintf("state=%s sequence=%d; %s", status.State, status.Sequence, message))
	}
	executed, err := analyzeBundle(ctx, app.AnalyzeOptions{WorkspaceRoot: *root, BundlePath: *bundle, ExpectedSHA256: *hash, SidecarPath: *sidecar, TrustDir: *trust})
	if err != nil {
		return err
	}
	result.Execution = &executed
	result.Message = "resume execution completed"
	return output(stdout, *asJSON, result, fmt.Sprintf("analysis COMPLETE: workspace=%s events=%d insights=%d", executed.Workspace, executed.Events, executed.Insights))
}

func assessResume(state domain.JobState, issues int) (bool, string) {
	if state == domain.JobComplete {
		return false, "COMPLETE: no resume is necessary; evidence was not changed."
	}
	resumable := state == domain.JobPaused || state == domain.JobCancelledSafe || state == domain.JobFailedRecoverable || state == domain.JobPreflight || state == domain.JobValidating || state == domain.JobInventory || state == domain.JobParsing || state == domain.JobNormalizing || state == domain.JobFiltering || state == domain.JobEncoding || state == domain.JobCorrelating || state == domain.JobExporting
	parts := []string{"dry-run recovery and state inspection completed", "evidence was not changed"}
	if issues > 0 {
		parts = append(parts, fmt.Sprintf("%d recovery issue(s) require review", issues))
	}
	if resumable && issues == 0 {
		parts = append(parts, "resume is available with --execute")
		return true, strings.Join(parts, "; ") + "."
	}
	parts = append(parts, "automatic execution is not approved")
	return false, strings.Join(parts, "; ") + "."
}
