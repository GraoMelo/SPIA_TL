#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

//! Traceable insight records derived only from deterministic episodes.

use chrono::Utc;
use sepia_domain::{EpisodeRecord, InsightRecord};
use sha2::{Digest, Sha256};

pub fn build(episodes: &[EpisodeRecord]) -> Vec<InsightRecord> {
    episodes
        .iter()
        .filter(|episode| !episode.rules.is_empty())
        .map(|episode| {
            let mut hash = Sha256::new();
            hash.update(episode.episode_id.as_bytes());
            let severity = if episode.rules.iter().any(|rule| {
                rule == "linux.root_remote_login" || rule == "linux.create_execute_delete"
            }) {
                "high"
            } else {
                "medium"
            };
            InsightRecord {
                insight_id: format!("SEP-INS-{}", &hex::encode(hash.finalize())[..16]),
                title: episode.title.clone(),
                severity: severity.into(),
                confidence: episode.deterministic_score,
                status: "needs_analyst_review".into(),
                episode_ids: vec![episode.episode_id.clone()],
                supporting_events: episode.event_ids.clone(),
                reason: format!(
                    "Deterministic rules matched in a {} event episode.",
                    episode.event_ids.len()
                ),
                rule_ids: episode.rules.clone(),
                created_at_utc: Utc::now(),
            }
        })
        .collect()
}
