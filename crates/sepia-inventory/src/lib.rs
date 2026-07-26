#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

//! Artifact inventory routing. Routing is deterministic and path based so it
//! can run before any untrusted payload parser is invoked.

use sepia_domain::ArtifactRecord;

pub fn route(mut artifacts: Vec<ArtifactRecord>) -> Vec<ArtifactRecord> {
    for artifact in &mut artifacts {
        artifact.parser_candidates = candidates(&artifact.original_path);
    }
    artifacts.sort_by(|left, right| left.artifact_id.cmp(&right.artifact_id));
    artifacts
}

pub fn candidates(path: &str) -> Vec<String> {
    let normalized = path.replace('\\', "/").to_ascii_lowercase();
    let mut candidates = Vec::new();
    if normalized.ends_with("auth.log") || normalized.contains("/secure") {
        candidates.push("linux_auth".into());
    }
    if normalized.ends_with("syslog") || normalized.ends_with("messages") {
        candidates.push("linux_syslog".into());
    }
    if normalized.contains("journal/") || normalized.ends_with(".journal") {
        candidates.push("journald".into());
    }
    if normalized.contains("cron") {
        candidates.push("linux_cron".into());
    }
    if normalized.ends_with(".evtx") {
        candidates.push("windows_evtx_basic".into());
    }
    if normalized.ends_with(".pf") {
        candidates.push("windows_prefetch_basic".into());
    }
    if normalized.ends_with("history") {
        candidates.push("shell_history".into());
    }
    if candidates.is_empty() && (normalized.ends_with(".log") || normalized.ends_with(".txt")) {
        candidates.push("generic_text".into());
    }
    candidates
}
