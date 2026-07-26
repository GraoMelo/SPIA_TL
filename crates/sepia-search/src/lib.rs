#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

//! Deterministic in-process search over canonical events.
//!
//! Tantivy can be introduced as a derived index without changing this public
//! query contract; JSONL remains the durable source of truth.

use sepia_domain::EventRecord;

pub fn query(events: &[EventRecord], text: &str, offset: usize, limit: usize) -> Vec<EventRecord> {
    let needle = text.trim().to_ascii_lowercase();
    if needle.is_empty() {
        return events.iter().skip(offset).take(limit).cloned().collect();
    }
    events
        .iter()
        .filter(|event| searchable(event).contains(&needle))
        .skip(offset)
        .take(limit)
        .cloned()
        .collect()
}

fn searchable(event: &EventRecord) -> String {
    [
        event.event_id.as_str(),
        event.host_id.as_str(),
        event.artifact_type.as_str(),
        event.event_type.as_str(),
        event.description.as_str(),
        event.user.as_deref().unwrap_or_default(),
        event.process.as_deref().unwrap_or_default(),
        event.command_line.as_deref().unwrap_or_default(),
        event.source_ip.as_deref().unwrap_or_default(),
        event.file_path.as_deref().unwrap_or_default(),
    ]
    .join(" ")
    .to_ascii_lowercase()
}
