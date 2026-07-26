// Package export writes immutable, atomic reporting artifacts without raw
// artifact content. HTML reports contain no scripts or external resources.
package export

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/armorking/sepia/internal/domain"
	"github.com/armorking/sepia/internal/fsutil"
)

type Config struct {
	Directory    string
	JobID        string
	OperationID  string
	SepiaVersion string
}

type Dataset struct {
	Timeline []domain.EventRecord
	Insights []domain.InsightRecord
	Episodes []domain.EpisodeRecord
	Coverage map[string]any
	Errors   []string
}

type Summary struct {
	Events        int            `json:"events"`
	Insights      int            `json:"insights"`
	Episodes      int            `json:"episodes"`
	Hosts         int            `json:"hosts"`
	Severity      map[string]int `json:"severity"`
	FirstEventUTC *time.Time     `json:"first_event_utc,omitempty"`
	LastEventUTC  *time.Time     `json:"last_event_utc,omitempty"`
}

type Artifact struct {
	Path    string
	SHA256  string
	Receipt domain.ReceiptRecord
}

type Result struct{ Artifacts []Artifact }

type csvWriter interface {
	Write([]string) error
	Flush()
	Error() error
}

var (
	hashExportFile     = hashFile
	writeExportReceipt = fsutil.WriteJSONAtomic
	copyFileHash       = io.Copy
	newCSVWriter       = func(w io.Writer) csvWriter { return csv.NewWriter(w) }
)

func WriteAll(config Config, data Dataset) (Result, error) {
	if config.Directory == "" {
		return Result{}, fmt.Errorf("export directory is required")
	}
	summary := summarize(data)
	input, _ := json.Marshal(data)
	inputHash := digest(input)
	writers := []struct {
		name  string
		stage string
		count int64
		write func(io.Writer) error
	}{
		{"timeline.jsonl", "export_timeline", int64(len(data.Timeline)), func(w io.Writer) error { return writeJSONL(w, data.Timeline) }},
		{"summary.json", "export_summary", 1, func(w io.Writer) error { return writeJSON(w, summary) }},
		{"insights.json", "export_insights", int64(len(data.Insights)), func(w io.Writer) error { return writeJSON(w, data.Insights) }},
		{"episodes.jsonl", "export_episodes", int64(len(data.Episodes)), func(w io.Writer) error { return writeJSONL(w, data.Episodes) }},
		{"timeline.csv", "export_csv", int64(len(data.Timeline)), func(w io.Writer) error { return writeCSV(w, data.Timeline) }},
		{"coverage.json", "export_coverage", 1, func(w io.Writer) error { return writeJSON(w, data.Coverage) }},
		{"errors.jsonl", "export_errors", int64(len(data.Errors)), func(w io.Writer) error { return writeErrorJSONL(w, data.Errors) }},
		{"charts/severity.svg", "export_chart_svg", int64(len(summary.Severity)), func(w io.Writer) error { return writeSeveritySVG(w, summary.Severity) }},
		{"charts/severity.png", "export_chart_png", int64(len(summary.Severity)), func(w io.Writer) error { return writeSeverityPNG(w, summary.Severity) }},
		{"report.html", "export_html", 1, func(w io.Writer) error { return writeHTML(w, summary, data) }},
	}
	var result Result
	for _, item := range writers {
		path := filepath.Join(config.Directory, item.name)
		if err := fsutil.WriteAtomic(path, 0o600, func(file *os.File) error { return item.write(file) }); err != nil {
			return result, fmt.Errorf("write %s: %w", item.name, err)
		}
		hash, err := hashExportFile(path)
		if err != nil {
			return result, fmt.Errorf("hash %s: %w", item.name, err)
		}
		receipt := domain.ReceiptRecord{
			SchemaVersion: domain.ReceiptSchemaVersion,
			ReceiptID:     digest([]byte(inputHash + "\x00" + item.stage + "\x00" + hash)),
			JobID:         config.JobID, OperationID: config.OperationID, Stage: item.stage,
			Status: "written", InputHash: inputHash, OutputPath: path, OutputHash: hash,
			RecordsWritten: item.count, CompletedAtUTC: time.Now().UTC(), SepiaVersion: config.SepiaVersion,
		}
		result.Artifacts = append(result.Artifacts, Artifact{Path: path, SHA256: hash, Receipt: receipt})
	}
	receiptPath := filepath.Join(config.Directory, "export_receipt.json")
	type receiptEntry struct {
		Path   string `json:"path"`
		SHA256 string `json:"sha256"`
	}
	entries := make([]receiptEntry, 0, len(result.Artifacts))
	for _, artifact := range result.Artifacts {
		relative, _ := filepath.Rel(config.Directory, artifact.Path)
		entries = append(entries, receiptEntry{Path: filepath.ToSlash(relative), SHA256: artifact.SHA256})
	}
	aggregate := struct {
		SchemaVersion string         `json:"schema_version"`
		OperationID   string         `json:"operation_id"`
		JobID         string         `json:"job_id"`
		SepiaVersion  string         `json:"sepia_version"`
		CreatedAtUTC  time.Time      `json:"created_at_utc"`
		Artifacts     []receiptEntry `json:"artifacts"`
	}{"sepia-export-receipt-v1", config.OperationID, config.JobID, config.SepiaVersion, time.Now().UTC(), entries}
	if err := writeExportReceipt(receiptPath, aggregate, 0o600); err != nil {
		return result, fmt.Errorf("write export receipt: %w", err)
	}
	receiptHash, err := hashExportFile(receiptPath)
	if err != nil {
		return result, err
	}
	receipt := domain.ReceiptRecord{SchemaVersion: domain.ReceiptSchemaVersion, ReceiptID: digest([]byte(inputHash + "\x00export_receipt\x00" + receiptHash)), JobID: config.JobID, OperationID: config.OperationID, Stage: "export_receipt", Status: "written", InputHash: inputHash, OutputPath: receiptPath, OutputHash: receiptHash, RecordsWritten: int64(len(entries)), CompletedAtUTC: time.Now().UTC(), SepiaVersion: config.SepiaVersion}
	result.Artifacts = append(result.Artifacts, Artifact{Path: receiptPath, SHA256: receiptHash, Receipt: receipt})
	return result, nil
}

func summarize(data Dataset) Summary {
	summary := Summary{Events: len(data.Timeline), Insights: len(data.Insights), Episodes: len(data.Episodes), Severity: make(map[string]int)}
	hosts := make(map[string]struct{})
	for _, event := range data.Timeline {
		if event.HostID != "" {
			hosts[event.HostID] = struct{}{}
		}
		severity := event.Severity
		if severity == "" {
			severity = "unspecified"
		}
		summary.Severity[severity]++
		if event.TimestampUTC != nil {
			stamp := event.TimestampUTC.UTC()
			if summary.FirstEventUTC == nil || stamp.Before(*summary.FirstEventUTC) {
				value := stamp
				summary.FirstEventUTC = &value
			}
			if summary.LastEventUTC == nil || stamp.After(*summary.LastEventUTC) {
				value := stamp
				summary.LastEventUTC = &value
			}
		}
	}
	summary.Hosts = len(hosts)
	return summary
}

func writeJSON(w io.Writer, value any) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func writeJSONL[T any](w io.Writer, records []T) error {
	encoder := json.NewEncoder(w)
	for _, record := range records {
		if err := encoder.Encode(record); err != nil {
			return err
		}
	}
	return nil
}

func writeCSV(w io.Writer, events []domain.EventRecord) error {
	writer := newCSVWriter(w)
	if err := writer.Write([]string{"event_id", "timestamp_utc", "host_id", "artifact_type", "event_type", "severity", "user", "process", "action", "outcome", "description"}); err != nil {
		return err
	}
	for _, event := range events {
		stamp := ""
		if event.TimestampUTC != nil {
			stamp = event.TimestampUTC.UTC().Format(time.RFC3339Nano)
		}
		if err := writer.Write([]string{event.EventID, stamp, event.HostID, event.ArtifactType, event.EventType, event.Severity, event.User, event.Process, event.Action, event.Outcome, event.Description}); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

func writeErrorJSONL(w io.Writer, errors []string) error {
	encoder := json.NewEncoder(w)
	for _, message := range errors {
		if err := encoder.Encode(map[string]string{"message": message}); err != nil {
			return err
		}
	}
	return nil
}

func writeSeveritySVG(w io.Writer, severity map[string]int) error {
	labels := make([]string, 0, len(severity))
	maxCount := 1
	for label, count := range severity {
		labels = append(labels, label)
		if count > maxCount {
			maxCount = count
		}
	}
	sort.Strings(labels)
	if _, err := io.WriteString(w, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 300" role="img"><rect width="800" height="300" fill="#f6f3ea"/>`); err != nil {
		return err
	}
	width := 700 / max(1, len(labels))
	for index, label := range labels {
		height := severity[label] * 220 / maxCount
		x, y := 60+index*width, 250-height
		if _, err := fmt.Fprintf(w, `<rect x="%d" y="%d" width="%d" height="%d" fill="#287c78"><title>%s: %d</title></rect><text x="%d" y="275" font-size="12">%s</text>`, x, y, max(8, width-12), height, template.HTMLEscapeString(label), severity[label], x, template.HTMLEscapeString(label)); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, `</svg>`)
	return err
}

func writeSeverityPNG(w io.Writer, severity map[string]int) error {
	labels := make([]string, 0, len(severity))
	maxCount := 1
	for label, count := range severity {
		labels = append(labels, label)
		if count > maxCount {
			maxCount = count
		}
	}
	sort.Strings(labels)
	canvas := image.NewRGBA(image.Rect(0, 0, 800, 300))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: color.RGBA{246, 243, 234, 255}}, image.Point{}, draw.Src)
	width := 700 / max(1, len(labels))
	for index, label := range labels {
		height := severity[label] * 220 / maxCount
		rect := image.Rect(60+index*width, 250-height, 60+index*width+max(8, width-12), 250)
		draw.Draw(canvas, rect, &image.Uniform{C: color.RGBA{40, 124, 120, 255}}, image.Point{}, draw.Src)
	}
	return png.Encode(w, canvas)
}

type chartBar struct {
	Label               string
	Count               int
	X, Y, Width, Height int
}

type reportView struct {
	Summary  Summary
	Bars     []chartBar
	Insights []domain.InsightRecord
	Episodes []domain.EpisodeRecord
}

var reportTemplate = template.Must(template.New("report").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data:">
<title>Sepia report</title><style>
body{font:16px system-ui,sans-serif;max-width:1100px;margin:2rem auto;padding:0 1rem;color:#18212b;background:#f6f3ea}h1,h2{color:#153b45}.metrics{display:flex;gap:1rem;flex-wrap:wrap}.metric{background:#fff;border:1px solid #cad4d2;padding:1rem;min-width:9rem}.metric b{display:block;font-size:1.8rem}table{border-collapse:collapse;width:100%;background:#fff}th,td{text-align:left;vertical-align:top;padding:.6rem;border:1px solid #cad4d2}svg{max-width:100%;height:auto;background:#fff;border:1px solid #cad4d2}.bar{fill:#287c78}.label{font-size:12px;fill:#18212b}
</style></head><body><h1>Sepia report</h1><div class="metrics"><div class="metric"><b>{{.Summary.Events}}</b>events</div><div class="metric"><b>{{.Summary.Hosts}}</b>hosts</div><div class="metric"><b>{{.Summary.Insights}}</b>insights</div><div class="metric"><b>{{.Summary.Episodes}}</b>episodes</div></div>
<h2>Severity</h2><svg viewBox="0 0 720 240" role="img" aria-label="Event count by severity">{{range .Bars}}<rect class="bar" x="{{.X}}" y="{{.Y}}" width="{{.Width}}" height="{{.Height}}"><title>{{.Label}}: {{.Count}}</title></rect><text class="label" x="{{.X}}" y="225">{{.Label}} ({{.Count}})</text>{{end}}</svg>
<h2>Insights</h2><table><thead><tr><th>Title</th><th>Severity</th><th>Confidence</th><th>Reason</th></tr></thead><tbody>{{range .Insights}}<tr><td>{{.Title}}</td><td>{{.Severity}}</td><td>{{.Confidence}}</td><td>{{.Reason}}</td></tr>{{end}}</tbody></table>
<h2>Episodes</h2><table><thead><tr><th>Title</th><th>First seen</th><th>Last seen</th><th>Events</th></tr></thead><tbody>{{range .Episodes}}<tr><td>{{.Title}}</td><td>{{.FirstSeen}}</td><td>{{.LastSeen}}</td><td>{{len .EventIDs}}</td></tr>{{end}}</tbody></table>
</body></html>`))

func writeHTML(w io.Writer, summary Summary, data Dataset) error {
	labels := make([]string, 0, len(summary.Severity))
	maxCount := 1
	for label, count := range summary.Severity {
		labels = append(labels, label)
		if count > maxCount {
			maxCount = count
		}
	}
	sort.Strings(labels)
	bars := make([]chartBar, 0, len(labels))
	barWidth := 600 / max(1, len(labels))
	for i, label := range labels {
		height := summary.Severity[label] * 170 / maxCount
		bars = append(bars, chartBar{Label: label, Count: summary.Severity[label], X: 60 + i*barWidth, Y: 205 - height, Width: max(8, barWidth-12), Height: height})
	}
	return reportTemplate.Execute(w, reportView{Summary: summary, Bars: bars, Insights: data.Insights, Episodes: data.Episodes})
}

func hashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := copyFileHash(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func digest(value []byte) string {
	hash := sha256.Sum256(value)
	return hex.EncodeToString(hash[:])
}
