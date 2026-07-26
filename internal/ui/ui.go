//go:build fyne

// Package ui provides the optional Fyne desktop interface. It depends on the
// application facade only; Core packages remain independent of Fyne.
package ui

import (
	"context"
	"fmt"
	"image/color"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
	sepiaapp "github.com/armorking/sepia/internal/app"
	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/controller"
	"github.com/armorking/sepia/internal/domain"
	sepiaexport "github.com/armorking/sepia/internal/export"
	"github.com/armorking/sepia/internal/operation"
	"github.com/armorking/sepia/internal/version"
	"github.com/armorking/sepia/internal/workspace"
)

type screen struct {
	bundle, manifest, workspace, hash, sidecar, trust *widget.Entry
	warning                                           *widget.Label
	progress                                          *widget.ProgressBar
	progressText                                      *widget.Label
	cancel                                            context.CancelFunc
}

type eventView struct {
	time, host, kind, description string
}

// Run starts the desktop application.
func Run() {
	a := app.NewWithID("io.github.armorking.sepia")
	w := a.NewWindow("Sepia Evidence Workbench")
	w.Resize(fyne.NewSize(1120, 760))
	s := newScreen()
	warningBackground := canvas.NewRectangle(color.NRGBA{R: 245, G: 221, B: 165, A: 255})
	warningBackground.SetMinSize(fyne.NewSize(1, 44))
	warning := container.NewStack(warningBackground, container.NewPadded(s.warning))
	tabs := container.NewAppTabs(
		container.NewTabItem("Intake", s.intakeTab()),
		container.NewTabItem("Validation", s.validationTab()),
		container.NewTabItem("Execution", s.executionTab()),
		container.NewTabItem("Timeline", s.timelineTab()),
		container.NewTabItem("Insights", s.insightsTab()),
		container.NewTabItem("Export", s.exportTab()),
		container.NewTabItem("Health", s.healthTab()),
	)
	tabs.SetTabLocation(container.TabLocationTop)
	w.SetContent(container.NewBorder(warning, nil, nil, nil, tabs))
	w.ShowAndRun()
}

func newScreen() *screen {
	s := &screen{
		bundle:       widget.NewEntry(),
		manifest:     widget.NewEntry(),
		workspace:    widget.NewEntry(),
		hash:         widget.NewEntry(),
		sidecar:      widget.NewEntry(),
		trust:        widget.NewEntry(),
		warning:      widget.NewLabel("Evidence is read-only. Analysis and resume write only to the separate workspace."),
		progress:     widget.NewProgressBar(),
		progressText: widget.NewLabel("Idle"),
	}
	s.bundle.SetPlaceHolder("Path to signed evidence bundle")
	s.manifest.SetPlaceHolder("Optional multi-bundle operation manifest")
	s.workspace.SetPlaceHolder("Workspace; optional when the operation manifest defines workspace_root")
	s.hash.SetPlaceHolder("Optional expected SHA-256")
	s.sidecar.SetPlaceHolder("Optional signature sidecar")
	s.trust.SetPlaceHolder("Trusted key directory")
	s.warning.Wrapping = fyne.TextWrapWord
	return s
}

func (s *screen) intakeTab() fyne.CanvasObject {
	form := widget.NewForm(
		widget.NewFormItem("Evidence bundle", s.bundle),
		widget.NewFormItem("Operation manifest", s.manifest),
		widget.NewFormItem("Workspace", s.workspace),
		widget.NewFormItem("Expected SHA-256", s.hash),
		widget.NewFormItem("Signature sidecar", s.sidecar),
		widget.NewFormItem("Trust directory", s.trust),
	)
	note := widget.NewLabel("Use an evidence bundle for one host or an operation manifest for concurrent multi-bundle analysis. The GUI never renders raw payload files.")
	note.Wrapping = fyne.TextWrapWord
	return container.NewPadded(container.NewVBox(widget.NewLabelWithStyle("Case intake", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}), note, form))
}

func (s *screen) validationTab() fyne.CanvasObject {
	result := readonlyText("Validation has not run.")
	button := widget.NewButton("Validate bundle", func() {
		if strings.TrimSpace(s.bundle.Text) == "" {
			result.SetText("Select an evidence bundle in Intake.")
			return
		}
		bundle, hash, sidecar, trust := s.bundle.Text, s.hash.Text, s.sidecar.Text, s.trust.Text
		result.SetText("Validating...")
		go func() {
			validation, err := sepiaapp.Validate(context.Background(), bundle, hash, sidecar, trust, config.Default())
			fyne.Do(func() {
				if err != nil {
					result.SetText("Validation failed: " + err.Error())
					return
				}
				result.SetText(fmt.Sprintf("Bundle: %s\nSHA-256: %s\nTrust: %s\nPackage: %s\nManifest: %s\nSignature: %s\nPayload files: %d\nPayload bytes: %d\nInventory records: %d", validation.ManifestInfo.BundleID, validation.SHA256, validation.Trust, validation.Package.State, validation.Manifest.State, validation.Signature.State, validation.PayloadFiles, validation.PayloadBytes, len(validation.Inventory)))
			})
		}()
	})
	return container.NewBorder(container.NewPadded(button), nil, nil, nil, result)
}

func (s *screen) executionTab() fyne.CanvasObject {
	result := readonlyText("No analysis running.")
	start := widget.NewButton("Analyze", func() {
		if s.bundle.Text == "" || s.workspace.Text == "" {
			result.SetText("Bundle and workspace are required in Intake.")
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		bundle, workspaceRoot, hash := s.bundle.Text, s.workspace.Text, s.hash.Text
		sidecar, trust := s.sidecar.Text, s.trust.Text
		s.cancel = cancel
		s.progress.SetValue(0)
		s.progressText.SetText("Starting validation")
		result.SetText("Analysis running in the background...")
		go func() {
			analysis, err := sepiaapp.Analyze(ctx, sepiaapp.AnalyzeOptions{
				BundlePath: bundle, WorkspaceRoot: workspaceRoot, ExpectedSHA256: hash,
				SidecarPath: sidecar, TrustDir: trust, Config: config.Default(),
				Progress: func(progress sepiaapp.Progress) {
					fyne.Do(func() {
						s.progressText.SetText(fmt.Sprintf("%s: %s", progress.Stage, progress.Message))
						if progress.Total > 0 {
							s.progress.SetValue(float64(progress.Current) / float64(progress.Total))
						} else {
							s.progress.SetValue(stageProgress(progress.Stage))
						}
					})
				},
			})
			fyne.Do(func() {
				s.cancel = nil
				if err != nil {
					result.SetText("Analysis stopped: " + err.Error())
					return
				}
				s.progress.SetValue(1)
				result.SetText(fmt.Sprintf("COMPLETE\nWorkspace: %s\nEvents: %d\nDecisions: %d\nEpisodes: %d\nInsights: %d\nWarnings: %d", analysis.Workspace, analysis.Events, analysis.Decisions, analysis.Episodes, analysis.Insights, len(analysis.Warnings)))
			})
		}()
	})
	cancel := widget.NewButton("Cancel", func() {
		if s.cancel != nil {
			s.cancel()
			s.progressText.SetText("Cancellation requested")
		}
	})
	startOperation := widget.NewButton("Analyze operation", func() {
		if strings.TrimSpace(s.manifest.Text) == "" {
			result.SetText("Operation manifest is required in Intake.")
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		manifest, workspaceRoot, trust := s.manifest.Text, s.workspace.Text, s.trust.Text
		s.cancel = cancel
		s.progress.SetValue(0)
		s.progressText.SetText("Starting multi-bundle operation")
		result.SetText("Operation running in the background...")
		go func() {
			summary, err := operation.Analyze(ctx, operation.Options{ManifestPath: manifest, WorkspaceRoot: workspaceRoot, TrustDir: trust, Config: config.Default(), Progress: func(progress operation.Status) {
				fyne.Do(func() {
					s.progressText.SetText(fmt.Sprintf("%s: %s", progress.State, progress.Message))
					if progress.Total > 0 {
						s.progress.SetValue(float64(progress.Current) / float64(progress.Total))
					}
				})
			}})
			fyne.Do(func() {
				s.cancel = nil
				if err != nil {
					result.SetText("Operation stopped: " + err.Error())
					return
				}
				s.progress.SetValue(1)
				result.SetText(fmt.Sprintf("%s\nWorkspace: %s\nHosts: %d\nEvents: %d\nErrors: %d", summary.State, summary.Workspace, len(summary.Hosts), summary.Events, len(summary.Errors)))
			})
		}()
	})
	controls := container.NewHBox(start, startOperation, cancel)
	header := container.NewVBox(controls, s.progressText, s.progress)
	return container.NewBorder(container.NewPadded(header), nil, nil, nil, result)
}

func (s *screen) timelineTab() fyne.CanvasObject {
	query := widget.NewEntry()
	query.SetPlaceHolder("Search normalized event fields")
	results := readonlyText("Search is limited to 100 normalized events per page.")
	var events []eventView
	offset := 0
	render := func() {
		end := min(len(events), offset+100)
		var lines []string
		for _, event := range events[offset:end] {
			lines = append(lines, fmt.Sprintf("%s | %s | %s | %s", event.time, event.host, event.kind, event.description))
		}
		lines = append(lines, fmt.Sprintf("Showing %d-%d of %d. Raw payload is never loaded or displayed.", min(offset+1, len(events)), end, len(events)))
		results.SetText(strings.Join(lines, "\n"))
	}
	search := widget.NewButton("Search", func() {
		root, searchQuery := s.workspace.Text, query.Text
		results.SetText("Searching normalized records...")
		go func() {
			found, err := sepiaapp.SearchEvents(root, searchQuery)
			views := make([]eventView, 0, len(found))
			for _, event := range found {
				stamp := "unknown-time"
				if event.TimestampUTC != nil {
					stamp = event.TimestampUTC.UTC().Format("2006-01-02 15:04:05Z07:00")
				}
				views = append(views, eventView{time: stamp, host: event.HostID, kind: event.EventType, description: event.Description})
			}
			fyne.Do(func() {
				if err != nil {
					results.SetText("Search failed: " + err.Error())
					return
				}
				events, offset = views, 0
				render()
			})
		}()
	})
	previous := widget.NewButton("Previous", func() { offset = max(0, offset-100); render() })
	next := widget.NewButton("Next", func() {
		if offset+100 < len(events) {
			offset += 100
		}
		render()
	})
	return container.NewBorder(container.NewPadded(container.NewVBox(query, container.NewHBox(search, previous, next))), nil, nil, nil, results)
}

func (s *screen) insightsTab() fyne.CanvasObject {
	results := readonlyText("Load derived insights from an operation workspace.")
	load := widget.NewButton("Load insights", func() {
		root := s.workspace.Text
		go func() {
			insights, err := sepiaapp.LoadRecords[domain.InsightRecord](root, "insights")
			fyne.Do(func() {
				if err != nil {
					results.SetText("Load failed: " + err.Error())
					return
				}
				var lines []string
				for i, insight := range insights {
					if i == 250 {
						lines = append(lines, "Display limited to 250 insights.")
						break
					}
					lines = append(lines, fmt.Sprintf("[%s] %s (%.2f)\n%s", insight.Severity, insight.Title, insight.Confidence, insight.Reason))
				}
				results.SetText(strings.Join(lines, "\n\n"))
			})
		}()
	})
	return container.NewBorder(container.NewPadded(load), nil, nil, nil, results)
}

func (s *screen) exportTab() fyne.CanvasObject {
	directory := widget.NewEntry()
	directory.SetPlaceHolder("Defaults to <workspace>/exports")
	status := readonlyText("Exports contain normalized timeline and derived results, not raw payload.")
	button := widget.NewButton("Write exports", func() {
		root, requestedDirectory := s.workspace.Text, directory.Text
		go func() {
			layout, metadata, err := workspace.Open(root)
			if err == nil {
				var events []domain.EventRecord
				var insights []domain.InsightRecord
				var episodes []domain.EpisodeRecord
				events, err = sepiaapp.LoadRecords[domain.EventRecord](layout.Root, "events")
				if err == nil {
					insights, err = sepiaapp.LoadRecords[domain.InsightRecord](layout.Root, "insights")
				}
				if err == nil {
					episodes, err = sepiaapp.LoadRecords[domain.EpisodeRecord](layout.Root, "episodes")
				}
				out := requestedDirectory
				if out == "" {
					out = filepath.Join(layout.Root, "exports")
				}
				if err == nil {
					var exported sepiaexport.Result
					exported, err = sepiaexport.WriteAll(sepiaexport.Config{Directory: out, JobID: metadata.JobID, OperationID: metadata.OperationID, SepiaVersion: version.Version}, sepiaexport.Dataset{Timeline: events, Insights: insights, Episodes: episodes})
					if err == nil {
						fyne.Do(func() { status.SetText(fmt.Sprintf("Wrote %d export artifacts to %s", len(exported.Artifacts), out)) })
						return
					}
				}
			}
			fyne.Do(func() { status.SetText("Export failed: " + err.Error()) })
		}()
	})
	return container.NewBorder(container.NewPadded(container.NewVBox(directory, button)), nil, nil, nil, status)
}

func (s *screen) healthTab() fyne.CanvasObject {
	status := readonlyText("Health audits recovery state. Resume re-enters only verified, hash-matched stages.")
	inspectButton := widget.NewButton("Inspect and audit", func() {
		root := s.workspace.Text
		go func() {
			layout, metadata, err := workspace.Open(root)
			var state domain.JobState
			var sequence int64
			if err == nil {
				state, sequence, err = controller.Inspect(layout)
			}
			var report any
			if err == nil {
				report, err = sepiaapp.Recover(layout.Root, true)
			}
			fyne.Do(func() {
				if err != nil {
					status.SetText("Health check failed: " + err.Error())
					return
				}
				message := "Resume is available when the recovery audit has no issues; evidence was not changed."
				if state == domain.JobComplete {
					message = "COMPLETE: no resume is necessary; no evidence was changed."
				}
				status.SetText(fmt.Sprintf("Operation: %s\nJob: %s\nState: %s\nJournal sequence: %d\nRecovery dry-run: %+v\n\n%s", metadata.OperationID, metadata.JobID, state, sequence, report, message))
			})
		}()
	})
	resumeButton := widget.NewButton("Resume analysis", func() {
		root := s.workspace.Text
		ctx, cancel := context.WithCancel(context.Background())
		s.cancel = cancel
		status.SetText("Auditing workspace before resume...")
		go func() {
			report, err := sepiaapp.Recover(root, true)
			if err == nil && len(report.Issues) > 0 {
				err = fmt.Errorf("recovery audit found %d issue(s)", len(report.Issues))
			}
			var result sepiaapp.AnalyzeResult
			if err == nil {
				result, err = sepiaapp.Analyze(ctx, sepiaapp.AnalyzeOptions{WorkspaceRoot: root})
			}
			fyne.Do(func() {
				s.cancel = nil
				if err != nil {
					status.SetText("Resume stopped: " + err.Error())
					return
				}
				status.SetText(fmt.Sprintf("Resume COMPLETE\nWorkspace: %s\nEvents: %d\nInsights: %d", result.Workspace, result.Events, result.Insights))
			})
		}()
	})
	return container.NewBorder(container.NewPadded(container.NewHBox(inspectButton, resumeButton)), nil, nil, nil, status)
}

func readonlyText(text string) *widget.Entry {
	entry := widget.NewMultiLineEntry()
	entry.SetText(text)
	entry.Disable()
	entry.Wrapping = fyne.TextWrapWord
	return entry
}

func stageProgress(stage domain.JobState) float64 {
	stages := []domain.JobState{domain.JobPreflight, domain.JobValidating, domain.JobInventory, domain.JobParsing, domain.JobNormalizing, domain.JobFiltering, domain.JobEncoding, domain.JobCorrelating, domain.JobExporting, domain.JobComplete}
	for i, candidate := range stages {
		if candidate == stage {
			return float64(i+1) / float64(len(stages))
		}
	}
	return 0
}
