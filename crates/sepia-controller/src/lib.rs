#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

//! Durable job state machine and append-only transition journal.

use chrono::{DateTime, Utc};
use sepia_domain::JobState;
use serde::{Deserialize, Serialize};
use std::path::{Path, PathBuf};

#[derive(Debug, thiserror::Error)]
pub enum ControllerError {
    #[error("invalid transition from {from:?} to {to:?}")]
    InvalidTransition { from: JobState, to: JobState },
    #[error("filesystem: {0}")]
    Fs(#[from] sepia_fsutil::Error),
    #[error("JSON: {0}")]
    Json(#[from] serde_json::Error),
    #[error("I/O: {0}")]
    Io(#[from] std::io::Error),
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Transition {
    pub from: JobState,
    pub to: JobState,
    pub at_utc: DateTime<Utc>,
    pub detail: Option<String>,
}

#[derive(Debug)]
pub struct Controller {
    state: JobState,
    journal: PathBuf,
}

impl Controller {
    pub fn open(workspace: impl AsRef<Path>) -> Result<Self, ControllerError> {
        let journal = workspace.as_ref().join("state").join("status.jsonl");
        let state = if journal.exists() {
            read_last_state(&journal)?.unwrap_or(JobState::Created)
        } else {
            JobState::Created
        };
        Ok(Self { state, journal })
    }
    pub fn state(&self) -> JobState {
        self.state
    }
    pub fn transition(
        &mut self,
        to: JobState,
        detail: Option<String>,
    ) -> Result<(), ControllerError> {
        if !allowed(self.state, to) {
            return Err(ControllerError::InvalidTransition {
                from: self.state,
                to,
            });
        }
        let transition = Transition {
            from: self.state,
            to,
            at_utc: Utc::now(),
            detail,
        };
        let line = format!("{}\n", serde_json::to_string(&transition)?);
        let mut bytes = if self.journal.exists() {
            std::fs::read(&self.journal)?
        } else {
            Vec::new()
        };
        bytes.extend_from_slice(line.as_bytes());
        let _ = sepia_fsutil::atomic_write(&self.journal, &bytes)?;
        self.state = to;
        Ok(())
    }
}

fn read_last_state(path: &Path) -> Result<Option<JobState>, ControllerError> {
    let data = std::fs::read_to_string(path)?;
    data.lines()
        .filter(|line| !line.trim().is_empty())
        .try_fold(None, |_, line| {
            serde_json::from_str::<Transition>(line)
                .map(|transition| Some(transition.to))
                .map_err(ControllerError::from)
        })
}

fn allowed(from: JobState, to: JobState) -> bool {
    use JobState::*;
    matches!(
        (from, to),
        (Created, Preflight)
            | (Preflight, Validating)
            | (Validating, Inventory)
            | (Inventory, Parsing)
            | (Parsing, Normalizing)
            | (Normalizing, Filtering)
            | (Filtering, Encoding)
            | (Encoding, Correlating)
            | (Correlating, Exporting)
            | (Exporting, Complete)
            | (
                _,
                Paused | CancelledSafe | FailedRecoverable | FailedFatal | Quarantined
            )
            | (Paused | FailedRecoverable, Preflight)
    )
}
