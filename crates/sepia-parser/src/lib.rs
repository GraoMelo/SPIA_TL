#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

//! Streaming text parsers for the first Sépia DFIR artifact families.

use std::collections::HashMap;
use std::io::{BufRead, BufReader, Read};

use chrono::{DateTime, Utc};
use sepia_domain::ArtifactRecord;
use sepia_normalize::RawEvent;

pub const PARSER_VERSION: &str = "0.1.0";

#[derive(Debug, thiserror::Error)]
pub enum ParserError {
    #[error("I/O: {0}")]
    Io(#[from] std::io::Error),
    #[error("artifact is not eligible for a text parser")]
    UnsupportedArtifact,
}

/// Parser coverage is explicit, including recoverable malformed text lines.
#[derive(Debug, Clone, Default)]
pub struct ParseResult {
    pub events: Vec<RawEvent>,
    pub lines_read: u64,
    pub malformed_lines: u64,
}

pub fn parse<R: Read>(artifact: &ArtifactRecord, reader: R) -> Result<ParseResult, ParserError> {
    let parser_id = parser_id(artifact).ok_or(ParserError::UnsupportedArtifact)?;
    let mut result = ParseResult::default();
    let mut offset = 0_i64;
    for (line_number, source) in BufReader::new(reader).lines().enumerate() {
        let source = source?;
        result.lines_read += 1;
        let line = i64::try_from(line_number + 1).unwrap_or(i64::MAX);
        let byte_offset = offset;
        offset = offset.saturating_add(i64::try_from(source.len() + 1).unwrap_or(i64::MAX));
        if source.trim().is_empty() {
            continue;
        }
        let raw = match parser_id {
            "linux_auth" => auth_event(artifact, &source, line, byte_offset),
            "linux_cron" => cron_event(artifact, &source, line, byte_offset),
            "shell_history" => history_event(artifact, &source, line, byte_offset),
            _ => generic_event(artifact, &source, line, byte_offset),
        };
        if let Some(event) = raw {
            result.events.push(event);
        } else {
            result.malformed_lines += 1;
        }
    }
    Ok(result)
}

pub fn parser_id(artifact: &ArtifactRecord) -> Option<&'static str> {
    let candidates = &artifact.parser_candidates;
    if candidates.iter().any(|value| value == "linux_auth") {
        return Some("linux_auth");
    }
    if candidates.iter().any(|value| value == "linux_cron") {
        return Some("linux_cron");
    }
    if candidates.iter().any(|value| value == "shell_history") {
        return Some("shell_history");
    }
    if candidates
        .iter()
        .any(|value| value == "linux_syslog" || value == "generic_text")
    {
        return Some("generic_text");
    }
    None
}

fn auth_event(artifact: &ArtifactRecord, source: &str, line: i64, offset: i64) -> Option<RawEvent> {
    let lower = source.to_ascii_lowercase();
    let success = lower.contains("accepted ");
    let failure = lower.contains("failed password") || lower.contains("authentication failure");
    if !success && !failure {
        return generic_event(artifact, source, line, offset);
    }
    let user = token_after(source, " for ").or_else(|| token_after(source, " user="));
    let source_ip = token_after(source, " from ").or_else(|| token_after(source, "rhost="));
    Some(raw(
        artifact,
        source,
        line,
        offset,
        "linux_auth",
        "authentication",
        Some("login"),
        Some(if success { "success" } else { "failure" }),
        user,
        Some("sshd"),
        source_ip,
        None,
    ))
}

fn cron_event(artifact: &ArtifactRecord, source: &str, line: i64, offset: i64) -> Option<RawEvent> {
    Some(raw(
        artifact,
        source,
        line,
        offset,
        "linux_cron",
        "scheduled_task",
        Some("definition"),
        None,
        None,
        Some("cron"),
        None,
        None,
    ))
}

fn history_event(
    artifact: &ArtifactRecord,
    source: &str,
    line: i64,
    offset: i64,
) -> Option<RawEvent> {
    let lower = source.to_ascii_lowercase();
    let action = if lower.contains("curl ") || lower.contains("wget ") {
        Some("download")
    } else if lower.starts_with("rm ") {
        Some("delete")
    } else {
        Some("execute")
    };
    Some(raw(
        artifact,
        source,
        line,
        offset,
        "shell_history",
        "command",
        action,
        None,
        None,
        Some("shell"),
        None,
        path_from_command(source),
    ))
}

fn generic_event(
    artifact: &ArtifactRecord,
    source: &str,
    line: i64,
    offset: i64,
) -> Option<RawEvent> {
    Some(raw(
        artifact,
        source,
        line,
        offset,
        "generic_text",
        "log",
        None,
        None,
        None,
        None,
        None,
        None,
    ))
}

#[allow(clippy::too_many_arguments)]
fn raw(
    artifact: &ArtifactRecord,
    description: &str,
    line: i64,
    offset: i64,
    artifact_type: &str,
    event_type: &str,
    action: Option<&str>,
    outcome: Option<&str>,
    user: Option<String>,
    process: Option<&str>,
    source_ip: Option<String>,
    file_path: Option<String>,
) -> RawEvent {
    RawEvent {
        artifact_id: artifact.artifact_id.clone(),
        timestamp: timestamp_from_line(description),
        timestamp_original: description.chars().take(64).collect(),
        timezone_original: None,
        timestamp_type: Some("event_created".into()),
        timestamp_precision: Some("second".into()),
        artifact_type: artifact_type.into(),
        event_type: event_type.into(),
        action: action.map(str::to_owned),
        outcome: outcome.map(str::to_owned),
        severity: None,
        user,
        process: process.map(str::to_owned),
        parent_process: None,
        command_line: if event_type == "command" {
            Some(description.into())
        } else {
            None
        },
        source_ip,
        destination_ip: None,
        file_path,
        description: description.into(),
        source_sha256: artifact.sha256.clone().unwrap_or_default(),
        parser_id: format!("sepia-{artifact_type}"),
        parser_version: PARSER_VERSION.into(),
        verification_state: artifact.verification_state.clone(),
        line: Some(line),
        offset: Some(offset),
        tags: Vec::new(),
        extensions: HashMap::new(),
    }
}

fn token_after(line: &str, marker: &str) -> Option<String> {
    let tail = line.split_once(marker)?.1;
    let token = tail
        .split_whitespace()
        .next()?
        .trim_matches(|character: char| matches!(character, ',' | ';' | ':' | '[' | ']'));
    (!token.is_empty()).then(|| token.to_owned())
}

fn path_from_command(command: &str) -> Option<String> {
    command
        .split_whitespace()
        .find(|token| token.starts_with('/'))
        .map(|token| token.trim_matches('"').to_owned())
}

fn timestamp_from_line(line: &str) -> Option<DateTime<Utc>> {
    line.split_whitespace()
        .next()
        .and_then(|token| DateTime::parse_from_rfc3339(token).ok())
        .map(|timestamp| timestamp.with_timezone(&Utc))
}

#[cfg(test)]
mod tests {
    use std::io::Cursor;

    use super::*;

    fn artifact(path: &str, candidate: &str) -> ArtifactRecord {
        ArtifactRecord {
            artifact_id: "art-1".into(),
            bundle_id: "bundle-1".into(),
            host_id: "host-1".into(),
            family: "linux".into(),
            original_path: path.into(),
            target_path: Some(path.into()),
            object_id: None,
            media_type: Some("text/plain".into()),
            size: None,
            sha256: Some("a".repeat(64)),
            status: "collected".into(),
            verification_state: "verified".into(),
            parser_candidates: vec![candidate.into()],
            metadata: serde_json::Map::new(),
        }
    }

    #[test]
    fn parses_accepted_ssh_login() {
        let result = parse(
            &artifact("var/log/auth.log", "linux_auth"),
            Cursor::new(
                "2026-07-26T12:00:00Z sshd[1]: Accepted publickey for root from 10.0.0.8\n",
            ),
        )
        .expect("parse");
        assert_eq!(result.events.len(), 1);
        assert_eq!(result.events[0].action.as_deref(), Some("login"));
        assert_eq!(result.events[0].outcome.as_deref(), Some("success"));
        assert_eq!(result.events[0].user.as_deref(), Some("root"));
        assert_eq!(result.events[0].source_ip.as_deref(), Some("10.0.0.8"));
    }

    #[test]
    fn routes_shell_download_as_download() {
        let result = parse(
            &artifact("home/user/.bash_history", "shell_history"),
            Cursor::new("wget https://example.test/a -O /tmp/a\n"),
        )
        .expect("parse");
        assert_eq!(result.events[0].action.as_deref(), Some("download"));
        assert_eq!(result.events[0].file_path.as_deref(), Some("/tmp/a"));
    }
}
