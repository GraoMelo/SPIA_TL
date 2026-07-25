package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/armorking/sepia/internal/app"
	"github.com/armorking/sepia/internal/domain"
	sepiaexport "github.com/armorking/sepia/internal/export"
	"github.com/armorking/sepia/internal/operation"
	"github.com/armorking/sepia/internal/receipt"
	"github.com/armorking/sepia/internal/workspace"
)

func TestCLIArgumentAndAnalysisSeams(t *testing.T) {
	originalOperation, originalAnalyze := analyzeOperation, analyzeBundle
	t.Cleanup(func() { analyzeOperation, analyzeBundle = originalOperation, originalAnalyze })
	ctx := context.Background()
	var stdout, stderr bytes.Buffer
	if code := run(ctx, []string{"inspect", "-h"}, &stdout, &stderr); code != exitOK {
		t.Fatalf("help code = %d", code)
	}
	for _, call := range []func() error{
		func() error { return runAnalyzeOperation(ctx, []string{"--unknown"}, &stdout, &stderr) },
		func() error { _, _, err := parseRoot("inspect", []string{"--unknown"}, &stderr); return err },
		func() error { _, _, err := parseRoot("inspect", nil, &stderr); return err },
		func() error { return runValidate(ctx, "validate", []string{"--unknown"}, &stdout, &stderr) },
		func() error { return runValidate(ctx, "validate", nil, &stdout, &stderr) },
		func() error { return runAnalyze(ctx, []string{"--unknown"}, &stdout, &stderr) },
		func() error { return runSearch([]string{"--unknown"}, &stdout, &stderr) },
		func() error { return runExport([]string{"--unknown"}, &stdout, &stderr) },
		func() error { return runExport(nil, &stdout, &stderr) },
		func() error { return runRecover([]string{"--unknown"}, &stdout, &stderr) },
		func() error { return runRecover(nil, &stdout, &stderr) },
		func() error { return runResume(ctx, []string{"--unknown"}, &stdout, &stderr) },
		func() error { return runResume(ctx, nil, &stdout, &stderr) },
	} {
		if err := call(); err == nil {
			t.Fatal("expected usage error")
		}
	}
	analyzeOperation = func(_ context.Context, options operation.Options) (operation.Summary, error) {
		if options.Progress != nil {
			options.Progress(operation.Status{State: domain.JobComplete})
		}
		return operation.Summary{State: "COMPLETE", Workspace: "operation", Hosts: []operation.HostSummary{{}}}, nil
	}
	if err := runAnalyzeOperation(ctx, []string{"--manifest", "manifest", "--progress-jsonl", "--json"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	analyzeBundle = func(_ context.Context, options app.AnalyzeOptions) (app.AnalyzeResult, error) {
		if options.Progress != nil {
			options.Progress(app.Progress{Stage: domain.JobComplete})
		}
		return app.AnalyzeResult{Workspace: options.WorkspaceRoot, Events: 1, Insights: 1}, nil
	}
	if err := runAnalyze(ctx, []string{"--bundle", "bundle", "--workspace", "workspace", "--progress-jsonl", "--json"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
}

func TestCLISearchNilTimestampAndResumeExecute(t *testing.T) {
	dir := t.TempDir()
	events := filepath.Join(dir, "data", "events")
	if err := os.MkdirAll(events, 0o700); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(domain.EventRecord{EventID: "event", Description: "needle"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(events, "part-000000.jsonl"), append(b, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if err := runSearch([]string{"--workspace", dir, "--query", "needle"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(stdout.Bytes(), []byte("unknown-time")) {
		t.Fatalf("search output = %s", stdout.String())
	}
	root := t.TempDir()
	layout, err := workspace.Create(root, workspace.Metadata{OperationID: "op", JobID: "job"})
	if err != nil {
		t.Fatal(err)
	}
	writeTransitionJournal(t, layout, []stateStep{{to: domain.JobCreated}, {from: domain.JobCreated, to: domain.JobPreflight}, {from: domain.JobPreflight, to: domain.JobPaused}})
	originalAnalyze := analyzeBundle
	t.Cleanup(func() { analyzeBundle = originalAnalyze })
	analyzeBundle = func(context.Context, app.AnalyzeOptions) (app.AnalyzeResult, error) {
		return app.AnalyzeResult{Workspace: root}, nil
	}
	if err := runResume(context.Background(), []string{"--workspace", root, "--execute"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if err := runResume(context.Background(), []string{"--workspace", filepath.Join(root, "missing")}, &stdout, &stderr); err == nil {
		t.Fatal("expected recovery error")
	}
	if _, err := inspect(filepath.Join(root, "missing")); err == nil {
		t.Fatal("expected inspect error")
	}
}

func TestCLIOperationErrorSeams(t *testing.T) {
	boom := errors.New("boom")
	originalAnalyze, originalSearch := analyzeBundle, searchEvents
	originalOpen, originalEvents, originalInsights, originalEpisodes := openWorkspace, loadEvents, loadInsights, loadEpisodes
	originalExport, originalRecover, originalInspect := exportDataset, recoverWorkspace, inspectWorkspace
	t.Cleanup(func() {
		analyzeBundle, searchEvents = originalAnalyze, originalSearch
		openWorkspace, loadEvents, loadInsights, loadEpisodes = originalOpen, originalEvents, originalInsights, originalEpisodes
		exportDataset, recoverWorkspace, inspectWorkspace = originalExport, originalRecover, originalInspect
	})
	var stdout, stderr bytes.Buffer
	analyzeBundle = func(context.Context, app.AnalyzeOptions) (app.AnalyzeResult, error) { return app.AnalyzeResult{}, boom }
	if err := runAnalyze(context.Background(), []string{"--bundle", "bundle", "--workspace", "workspace"}, &stdout, &stderr); !errors.Is(err, boom) {
		t.Fatalf("analyze error = %v", err)
	}
	searchEvents = func(string, string) ([]domain.EventRecord, error) { return nil, boom }
	if err := runSearch([]string{"--workspace", "workspace"}, &stdout, &stderr); !errors.Is(err, boom) {
		t.Fatalf("search error = %v", err)
	}
	openWorkspace = func(string) (workspace.Layout, workspace.Metadata, error) {
		return workspace.Layout{}, workspace.Metadata{}, boom
	}
	if err := runExport([]string{"--workspace", "workspace"}, &stdout, &stderr); !errors.Is(err, boom) {
		t.Fatalf("open error = %v", err)
	}
	openWorkspace = func(string) (workspace.Layout, workspace.Metadata, error) {
		return workspace.Layout{}, workspace.Metadata{}, nil
	}
	loadEvents = func(string, string) ([]domain.EventRecord, error) { return nil, boom }
	if err := runExport([]string{"--workspace", "workspace"}, &stdout, &stderr); !errors.Is(err, boom) {
		t.Fatalf("events error = %v", err)
	}
	loadEvents = func(string, string) ([]domain.EventRecord, error) { return nil, nil }
	loadInsights = func(string, string) ([]domain.InsightRecord, error) { return nil, boom }
	if err := runExport([]string{"--workspace", "workspace"}, &stdout, &stderr); !errors.Is(err, boom) {
		t.Fatalf("insights error = %v", err)
	}
	loadInsights = func(string, string) ([]domain.InsightRecord, error) { return nil, nil }
	loadEpisodes = func(string, string) ([]domain.EpisodeRecord, error) { return nil, boom }
	if err := runExport([]string{"--workspace", "workspace"}, &stdout, &stderr); !errors.Is(err, boom) {
		t.Fatalf("episodes error = %v", err)
	}
	loadEpisodes = func(string, string) ([]domain.EpisodeRecord, error) { return nil, nil }
	exportDataset = func(sepiaexport.Config, sepiaexport.Dataset) (sepiaexport.Result, error) {
		return sepiaexport.Result{}, boom
	}
	if err := runExport([]string{"--workspace", "workspace"}, &stdout, &stderr); !errors.Is(err, boom) {
		t.Fatalf("export error = %v", err)
	}
	recoverWorkspace = func(string, bool) (receipt.RecoveryReport, error) { return receipt.RecoveryReport{}, boom }
	if err := runRecover([]string{"--workspace", "workspace"}, &stdout, &stderr); !errors.Is(err, boom) {
		t.Fatalf("recover error = %v", err)
	}
	if err := runResume(context.Background(), []string{"--workspace", "workspace"}, &stdout, &stderr); !errors.Is(err, boom) {
		t.Fatalf("resume recovery error = %v", err)
	}
	recoverWorkspace = func(string, bool) (receipt.RecoveryReport, error) { return receipt.RecoveryReport{}, nil }
	inspectWorkspace = func(string) (inspection, error) { return inspection{}, boom }
	if err := runResume(context.Background(), []string{"--workspace", "workspace"}, &stdout, &stderr); !errors.Is(err, boom) {
		t.Fatalf("resume inspect error = %v", err)
	}
	inspectWorkspace = func(string) (inspection, error) { return inspection{State: domain.JobPaused}, nil }
	if err := runResume(context.Background(), []string{"--workspace", "workspace", "--execute"}, &stdout, &stderr); !errors.Is(err, boom) {
		t.Fatalf("resume analyze error = %v", err)
	}
}

func TestCLIFormatsKnownTimestampAndMainConvertsLateCancellation(t *testing.T) {
	originalSearch := searchEvents
	t.Cleanup(func() { searchEvents = originalSearch })
	stamp := time.Now()
	searchEvents = func(string, string) ([]domain.EventRecord, error) {
		return []domain.EventRecord{{TimestampUTC: &stamp}}, nil
	}
	var stdout, stderr bytes.Buffer
	if err := runSearch([]string{"--workspace", "workspace"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stdout.Bytes(), []byte("unknown-time")) {
		t.Fatalf("search output = %s", stdout.String())
	}
	originalArgs, originalExit, originalNotify := os.Args, exit, notifyContext
	t.Cleanup(func() { os.Args, exit, notifyContext = originalArgs, originalExit, originalNotify })
	var code int
	exit = func(value int) { code = value }
	notifyContext = func(context.Context, ...os.Signal) (context.Context, context.CancelFunc) {
		return &lateCancellationContext{Context: context.Background()}, func() {}
	}
	os.Args = []string{"sepia-cli", "analyze-operation", "--manifest", "missing"}
	main()
	if code != exitCancelled {
		t.Fatalf("main exit code = %d", code)
	}
}

type lateCancellationContext struct {
	context.Context
	calls int
}

func (c *lateCancellationContext) Err() error {
	c.calls++
	if c.calls > 1 {
		return context.Canceled
	}
	return nil
}
