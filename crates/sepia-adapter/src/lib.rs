#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

use sepia_domain::EventRecord;
use std::sync::Arc;

#[derive(Debug, thiserror::Error)]
pub enum AdapterError {
    #[error("adapter {0} failed: {1}")]
    Execution(String, String),
    #[error("adapter {0} not found")]
    NotFound(String),
}

pub trait Adapter: Send + Sync {
    fn name(&self) -> &str;
    fn enrich(&self, events: &[EventRecord]) -> Result<Vec<Enrichment>, AdapterError>;
}

impl<T: Adapter + ?Sized> Adapter for Box<T> {
    fn name(&self) -> &str {
        (**self).name()
    }
    fn enrich(&self, events: &[EventRecord]) -> Result<Vec<Enrichment>, AdapterError> {
        (**self).enrich(events)
    }
}

impl<T: Adapter + ?Sized> Adapter for Arc<T> {
    fn name(&self) -> &str {
        (**self).name()
    }
    fn enrich(&self, events: &[EventRecord]) -> Result<Vec<Enrichment>, AdapterError> {
        (**self).enrich(events)
    }
}

#[derive(Debug, Clone, serde::Serialize, serde::Deserialize)]
pub struct Enrichment {
    pub event_id: String,
    pub adapter: String,
    pub key: String,
    pub value: String,
}

pub struct Registry {
    adapters: Vec<Box<dyn Adapter>>,
}

impl Registry {
    pub fn new() -> Self {
        Self {
            adapters: Vec::new(),
        }
    }

    pub fn register(&mut self, adapter: Box<dyn Adapter>) {
        self.adapters.push(adapter);
    }

    pub fn enrich_all(&self, events: &[EventRecord]) -> Vec<Enrichment> {
        let mut results = Vec::new();
        for adapter in &self.adapters {
            match adapter.enrich(events) {
                Ok(mut enrichments) => results.append(&mut enrichments),
                Err(e) => tracing::warn!("adapter {} skipped: {}", adapter.name(), e),
            }
        }
        results
    }
}

impl Default for Registry {
    fn default() -> Self {
        Self::new()
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use sepia_domain::RawReference;
    use std::collections::HashMap;

    struct TestAdapter;

    impl Adapter for TestAdapter {
        fn name(&self) -> &str {
            "test"
        }
        fn enrich(&self, events: &[EventRecord]) -> Result<Vec<Enrichment>, AdapterError> {
            Ok(events
                .iter()
                .map(|e| Enrichment {
                    event_id: e.event_id.clone(),
                    adapter: "test".into(),
                    key: "scored".into(),
                    value: "1".into(),
                })
                .collect())
        }
    }

    #[test]
    fn registry_enriches_all_events() {
        let mut reg = Registry::new();
        reg.register(Box::new(TestAdapter));

        let event = EventRecord {
            schema_version: "sepia-event-v1".into(),
            event_id: "evt001".into(),
            operation_id: "op1".into(),
            bundle_id: "b1".into(),
            host_id: "h1".into(),
            timestamp_utc: None,
            timestamp_original: String::new(),
            timezone_original: None,
            normalization_state: "raw".into(),
            timestamp_type: None,
            timestamp_precision: None,
            clock_confidence: 1.0,
            artifact_type: "log".into(),
            event_type: "login".into(),
            action: None,
            outcome: None,
            severity: None,
            user: None,
            process: None,
            parent_process: None,
            command_line: None,
            source_ip: None,
            destination_ip: None,
            file_path: None,
            description: "test event".into(),
            raw_reference: RawReference {
                artifact_id: "art001".into(),
                encoding: None,
                line: None,
                offset: None,
            },
            source_sha256: String::new(),
            parser_id: "generic".into(),
            parser_version: "0.1.0".into(),
            verification_state: "verified".into(),
            tags: vec![],
            rule_matches: vec![],
            model_enrichment: None,
            extensions: HashMap::new(),
        };

        let result = reg.enrich_all(&[event]);
        assert_eq!(result.len(), 1);
        assert_eq!(result[0].key, "scored");
    }
}
