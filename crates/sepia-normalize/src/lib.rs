#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

//! Deterministic conversion from parser output to `sepia-event-v1`.

use std::collections::HashMap;

use chrono::{DateTime, Utc};
use sha2::{Digest, Sha256};

use sepia_domain::{EVENT_SCHEMA_VERSION, EventRecord, RawReference};

#[derive(Debug, Clone)]
pub struct Context {
    pub operation_id: String,
    pub bundle_id: String,
    pub host_id: String,
}

#[derive(Debug, Clone, Default)]
pub struct RawEvent {
    pub artifact_id: String,
    pub timestamp: Option<DateTime<Utc>>,
    pub timestamp_original: String,
    pub timezone_original: Option<String>,
    pub timestamp_type: Option<String>,
    pub timestamp_precision: Option<String>,
    pub artifact_type: String,
    pub event_type: String,
    pub action: Option<String>,
    pub outcome: Option<String>,
    pub severity: Option<String>,
    pub user: Option<String>,
    pub process: Option<String>,
    pub parent_process: Option<String>,
    pub command_line: Option<String>,
    pub source_ip: Option<String>,
    pub destination_ip: Option<String>,
    pub file_path: Option<String>,
    pub description: String,
    pub source_sha256: String,
    pub parser_id: String,
    pub parser_version: String,
    pub verification_state: String,
    pub line: Option<i64>,
    pub offset: Option<i64>,
    pub tags: Vec<String>,
    pub extensions: HashMap<String, String>,
}

pub fn event(context: &Context, raw: RawEvent) -> EventRecord {
    let has_timestamp = raw.timestamp.is_some();
    let timestamp_utc = raw.timestamp.map(|timestamp| timestamp.with_timezone(&Utc));
    let normalization_state = if timestamp_utc.is_some() {
        "timestamp_utc_known"
    } else {
        "timestamp_unknown"
    }
    .into();
    let event_id = stable_id(&context.host_id, &raw);
    EventRecord {
        schema_version: EVENT_SCHEMA_VERSION.into(),
        event_id,
        operation_id: context.operation_id.clone(),
        bundle_id: context.bundle_id.clone(),
        host_id: context.host_id.clone(),
        timestamp_utc,
        timestamp_original: raw.timestamp_original,
        timezone_original: raw.timezone_original,
        normalization_state,
        timestamp_type: raw.timestamp_type,
        timestamp_precision: raw.timestamp_precision,
        clock_confidence: if has_timestamp { 1.0 } else { 0.0 },
        artifact_type: raw.artifact_type,
        event_type: raw.event_type,
        action: raw.action,
        outcome: raw.outcome,
        severity: raw.severity,
        user: raw.user,
        process: raw.process,
        parent_process: raw.parent_process,
        command_line: raw.command_line,
        source_ip: raw.source_ip,
        destination_ip: raw.destination_ip,
        file_path: raw.file_path,
        description: raw.description,
        raw_reference: RawReference {
            artifact_id: raw.artifact_id,
            encoding: None,
            line: raw.line,
            offset: raw.offset,
        },
        source_sha256: raw.source_sha256,
        parser_id: raw.parser_id,
        parser_version: raw.parser_version,
        verification_state: raw.verification_state,
        tags: raw.tags,
        rule_matches: Vec::new(),
        model_enrichment: None,
        extensions: raw.extensions,
    }
}

pub fn stable_id(host: &str, raw: &RawEvent) -> String {
    let parts = [
        host,
        &raw.artifact_id,
        &raw.source_sha256,
        &raw.parser_id,
        &raw.timestamp_original,
        &raw.event_type,
        raw.action.as_deref().unwrap_or_default(),
        raw.user.as_deref().unwrap_or_default(),
        raw.command_line.as_deref().unwrap_or_default(),
        raw.file_path.as_deref().unwrap_or_default(),
        &raw.description,
    ];
    let mut hash = Sha256::new();
    hash.update(parts.join("\0").as_bytes());
    hash.update(raw.line.unwrap_or_default().to_le_bytes());
    hash.update(raw.offset.unwrap_or_default().to_le_bytes());
    hex::encode(hash.finalize())
}
