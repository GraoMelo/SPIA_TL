#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

//! Deterministic temporal episode correlation.

use std::collections::BTreeSet;

use sepia_domain::{EpisodeRecord, EventRecord};
use sha2::{Digest, Sha256};

/// Groups rule-matched events by host if consecutive timestamps are within the
/// configured window. Untimed events are intentionally excluded from episodes.
pub fn episodes(events: &[EventRecord], window_minutes: i64) -> Vec<EpisodeRecord> {
    let mut ordered = events
        .iter()
        .filter(|event| !event.rule_matches.is_empty() && event.timestamp_utc.is_some())
        .cloned()
        .collect::<Vec<_>>();
    sepia_timeline::sort(&mut ordered);
    let mut output = Vec::new();
    let mut group = Vec::new();
    for event in ordered {
        let starts_new = group.last().is_some_and(|previous: &EventRecord| {
            previous.host_id != event.host_id
                || event
                    .timestamp_utc
                    .as_ref()
                    .zip(previous.timestamp_utc.as_ref())
                    .is_some_and(|(current, earlier)| {
                        current.signed_duration_since(earlier.clone()).num_minutes()
                            > window_minutes
                    })
        });
        if starts_new && !group.is_empty() {
            output.push(build(&group));
            group.clear();
        }
        group.push(event);
    }
    if !group.is_empty() {
        output.push(build(&group));
    }
    output
}

fn build(events: &[EventRecord]) -> EpisodeRecord {
    let first_seen = events
        .first()
        .and_then(|event| event.timestamp_utc.clone())
        .unwrap_or(chrono::DateTime::<chrono::Utc>::UNIX_EPOCH);
    let last_seen = events
        .last()
        .and_then(|event| event.timestamp_utc.clone())
        .unwrap_or(first_seen);
    let hosts = events
        .iter()
        .map(|event| event.host_id.clone())
        .collect::<BTreeSet<_>>()
        .into_iter()
        .collect::<Vec<_>>();
    let users = events
        .iter()
        .filter_map(|event| event.user.clone())
        .collect::<BTreeSet<_>>()
        .into_iter()
        .collect::<Vec<_>>();
    let rules = events
        .iter()
        .flat_map(|event| event.rule_matches.clone())
        .collect::<BTreeSet<_>>()
        .into_iter()
        .collect::<Vec<_>>();
    let event_ids = events
        .iter()
        .map(|event| event.event_id.clone())
        .collect::<Vec<_>>();
    let mut hash = Sha256::new();
    hash.update(event_ids.join("\0").as_bytes());
    EpisodeRecord {
        episode_id: format!("SEP-EPI-{}", &hex::encode(hash.finalize())[..16]),
        title: rules
            .first()
            .cloned()
            .unwrap_or_else(|| "Correlated activity".into()),
        first_seen,
        last_seen,
        hosts,
        users,
        event_ids,
        deterministic_score: (rules.len() as f64 / 5.0).min(1.0),
        semantic_score: None,
        rules,
    }
}
