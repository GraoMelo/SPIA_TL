#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

//! Deterministic local exports from canonical events and insights.

use std::path::{Path, PathBuf};

use sepia_domain::{EpisodeRecord, EventRecord, InsightRecord};

#[derive(Debug, thiserror::Error)]
pub enum ExportError {
    #[error("filesystem: {0}")]
    Fs(#[from] sepia_fsutil::Error),
    #[error("JSON: {0}")]
    Json(#[from] serde_json::Error),
}

#[derive(Debug, Clone)]
pub struct ExportPaths {
    pub directory: PathBuf,
    pub timeline: PathBuf,
    pub insights: PathBuf,
    pub episodes: PathBuf,
    pub summary: PathBuf,
    pub csv: PathBuf,
    pub html: PathBuf,
}

pub fn write_all(
    output: impl AsRef<Path>,
    operation_id: &str,
    events: &[EventRecord],
    episodes: &[EpisodeRecord],
    insights: &[InsightRecord],
) -> Result<ExportPaths, ExportError> {
    let directory = output.as_ref().to_path_buf();
    let timeline = directory.join("timeline.jsonl");
    let insights_path = directory.join("insights.json");
    let episodes_path = directory.join("episodes.jsonl");
    let summary = directory.join("summary.json");
    let csv = directory.join("timeline.csv");
    let html = directory.join("report.html");
    let _ = sepia_fsutil::atomic_write_jsonl(&timeline, events)?;
    let _ = sepia_fsutil::atomic_write_jsonl(&episodes_path, episodes)?;
    let _ = sepia_fsutil::atomic_write(&insights_path, &serde_json::to_vec_pretty(insights)?)?;
    let value = serde_json::json!({ "operation_id": operation_id, "events": events.len(), "episodes": episodes.len(), "insights": insights.len() });
    let _ = sepia_fsutil::atomic_write(&summary, &serde_json::to_vec_pretty(&value)?)?;
    let _ = sepia_fsutil::atomic_write(&csv, csv_events(events).as_bytes())?;
    let _ = sepia_fsutil::atomic_write(
        &html,
        report_html(operation_id, events, episodes, insights).as_bytes(),
    )?;
    Ok(ExportPaths {
        directory,
        timeline,
        insights: insights_path,
        episodes: episodes_path,
        summary,
        csv,
        html,
    })
}

fn csv_events(events: &[EventRecord]) -> String {
    let mut csv =
        String::from("event_id,timestamp_utc,host_id,event_type,action,severity,description\n");
    for event in events {
        let timestamp = event
            .timestamp_utc
            .as_ref()
            .map(ToString::to_string)
            .unwrap_or_default();
        let fields = [
            event.event_id.as_str(),
            timestamp.as_str(),
            event.host_id.as_str(),
            event.event_type.as_str(),
            event.action.as_deref().unwrap_or_default(),
            event.severity.as_deref().unwrap_or_default(),
            event.description.as_str(),
        ];
        csv.push_str(&fields.map(csv_field).join(","));
        csv.push('\n');
    }
    csv
}

fn csv_field(value: &str) -> String {
    format!("\"{}\"", value.replace('"', "\"\""))
}

fn report_html(
    operation_id: &str,
    events: &[EventRecord],
    episodes: &[EpisodeRecord],
    insights: &[InsightRecord],
) -> String {
    format!(
        "<!doctype html><html><head><meta charset=\"utf-8\"><title>Sépia report</title></head><body><h1>Sépia DFIR report</h1><dl><dt>Operation</dt><dd>{}</dd><dt>Events</dt><dd>{}</dd><dt>Episodes</dt><dd>{}</dd><dt>Insights</dt><dd>{}</dd></dl></body></html>",
        html_escape(operation_id),
        events.len(),
        episodes.len(),
        insights.len()
    )
}

fn html_escape(value: &str) -> String {
    value
        .replace('&', "&amp;")
        .replace('<', "&lt;")
        .replace('>', "&gt;")
        .replace('"', "&quot;")
}
