#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

use sepia_domain::EventRecord;
use std::path::PathBuf;

#[derive(Debug, Clone, serde::Serialize, serde::Deserialize)]
pub struct UiWorkspace {
    pub root: PathBuf,
    pub operation_id: String,
    pub bundle_id: String,
    pub state: String,
}

#[derive(Debug, Clone, serde::Serialize, serde::Deserialize)]
pub struct AnalyzeTask {
    pub bundle: PathBuf,
    pub workspace: PathBuf,
    pub sha256: Option<String>,
}

pub fn format_event(event: &EventRecord) -> Vec<(String, String)> {
    let mut fields = Vec::new();
    fields.push(("Event ID".into(), event.event_id.clone()));
    fields.push(("Type".into(), event.event_type.clone()));
    fields.push(("Artifact".into(), event.artifact_type.clone()));
    if let Some(ts) = &event.timestamp_utc {
        fields.push(("Timestamp".into(), ts.to_rfc3339()));
    }
    if let Some(user) = &event.user {
        fields.push(("User".into(), user.clone()));
    }
    if let Some(proc) = &event.process {
        fields.push(("Process".into(), proc.clone()));
    }
    if let Some(cmd) = &event.command_line {
        fields.push(("Command".into(), cmd.clone()));
    }
    if let Some(ip) = &event.source_ip {
        fields.push(("Source IP".into(), ip.clone()));
    }
    if let Some(path) = &event.file_path {
        fields.push(("File".into(), path.clone()));
    }
    if !event.rule_matches.is_empty() {
        fields.push(("Rules".into(), event.rule_matches.join(", ")));
    }
    fields.push(("Description".into(), event.description.clone()));
    fields
}
