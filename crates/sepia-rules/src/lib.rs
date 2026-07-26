#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

//! Compiled deterministic DFIR rules.

use chrono::{DateTime, Utc};
use sepia_domain::{EventRecord, FilterDecision};
use std::collections::BTreeMap;

pub const ROOT_REMOTE_LOGIN: &str = "linux.root_remote_login";
pub const DOWNLOAD_TO_TMP: &str = "linux.download_to_tmp";
pub const CRON_PERSISTENCE: &str = "linux.cron_persistence";
pub const CLEANUP_ACTIVITY: &str = "linux.cleanup_activity";
pub const CREATE_EXECUTE_DELETE: &str = "linux.create_execute_delete";

pub fn evaluate(events: &[EventRecord]) -> Vec<FilterDecision> {
    let mut matches = BTreeMap::<String, FilterDecision>::new();
    let mut add = |event: &EventRecord, rule: &str, reason: &str, high: bool| {
        let created_at_utc = event
            .timestamp_utc
            .clone()
            .unwrap_or(DateTime::<Utc>::UNIX_EPOCH);
        let entry = matches
            .entry(event.event_id.clone())
            .or_insert_with(|| FilterDecision {
                event_id: event.event_id.clone(),
                selected: true,
                severity: Some("medium".into()),
                rule_ids: Vec::new(),
                reason_codes: Vec::new(),
                created_at_utc,
            });
        if !entry.rule_ids.iter().any(|value| value == rule) {
            entry.rule_ids.push(rule.into());
        }
        if !entry.reason_codes.iter().any(|value| value == reason) {
            entry.reason_codes.push(reason.into());
        }
        if high {
            entry.severity = Some("high".into());
        }
    };
    for event in events {
        let text = [
            event.description.as_str(),
            event.command_line.as_deref().unwrap_or_default(),
            event.file_path.as_deref().unwrap_or_default(),
            event.process.as_deref().unwrap_or_default(),
        ]
        .join(" ")
        .to_ascii_lowercase();
        if event.event_type == "authentication"
            && event.action.as_deref() == Some("login")
            && event.outcome.as_deref() == Some("success")
            && event.user.as_deref() == Some("root")
            && event.source_ip.is_some()
        {
            add(event, ROOT_REMOTE_LOGIN, "ROOT_REMOTE_LOGIN", true);
        }
        if (text.contains("curl ")
            || text.contains("wget ")
            || event.action.as_deref() == Some("download"))
            && text.contains("/tmp")
        {
            add(event, DOWNLOAD_TO_TMP, "DOWNLOAD_TO_TEMP", false);
        }
        let write = matches!(
            event.action.as_deref(),
            Some("create" | "modify" | "write" | "definition")
        );
        if write
            && (text.contains("/etc/cron")
                || text.contains("crontab ")
                || event
                    .process
                    .as_deref()
                    .is_some_and(|process| process.to_ascii_lowercase().contains("cron")))
        {
            add(event, CRON_PERSISTENCE, "CRON_MODIFICATION", false);
        }
        if text.contains("history -c")
            || text.contains("shred ")
            || text.contains("rm -rf")
            || text.contains("> /var/log")
            || event.action.as_deref() == Some("log_clear")
        {
            add(event, CLEANUP_ACTIVITY, "ANTI_FORENSIC_CLEANUP", false);
        }
    }
    let mut ordered = events.to_vec();
    ordered.sort_by(|left, right| left.timestamp_utc.cmp(&right.timestamp_utc));
    let mut lifecycle = BTreeMap::<(String, String), (Option<usize>, Option<usize>)>::new();
    for (index, event) in ordered.iter().enumerate() {
        let Some(path) = event.file_path.as_ref() else {
            continue;
        };
        let Some(timestamp) = event.timestamp_utc.clone() else {
            continue;
        };
        let slot = lifecycle
            .entry((event.host_id.clone(), path.clone()))
            .or_default();
        match event.action.as_deref() {
            Some("create") => *slot = (Some(index), None),
            Some("execute") if slot.0.is_some() => slot.1 = Some(index),
            Some("delete") => {
                if let Some((created, executed)) = slot.0.zip(slot.1) {
                    let created_at = ordered[created]
                        .timestamp_utc
                        .clone()
                        .unwrap_or_else(|| timestamp.clone());
                    if executed > created
                        && timestamp.signed_duration_since(created_at).num_minutes() <= 10
                    {
                        add(
                            &ordered[created],
                            CREATE_EXECUTE_DELETE,
                            "CREATE_EXECUTE_DELETE_SEQUENCE",
                            true,
                        );
                        add(
                            &ordered[executed],
                            CREATE_EXECUTE_DELETE,
                            "CREATE_EXECUTE_DELETE_SEQUENCE",
                            true,
                        );
                        add(
                            event,
                            CREATE_EXECUTE_DELETE,
                            "CREATE_EXECUTE_DELETE_SEQUENCE",
                            true,
                        );
                        *slot = (None, None);
                    }
                }
            }
            _ => {}
        }
    }
    drop(add);
    matches
        .into_values()
        .map(|mut decision| {
            decision.rule_ids.sort();
            decision.reason_codes.sort();
            decision
        })
        .collect()
}
