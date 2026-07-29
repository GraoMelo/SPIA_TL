//! CRAP analysis library for the Sepia workspace.
//!
//! Exposes the building blocks used by the `crap` binary:
//! - [`cc`]: cyclomatic-complexity extraction from Rust sources via `syn`.
//! - [`lcov`]: parser for LCOV coverage profiles.
//! - [`report`]: join CC and coverage into CRAP scores and emit CSV/Markdown.

pub mod cc;
pub mod lcov;
pub mod report;

use thiserror::Error;

#[derive(Debug, Error)]
pub enum CrapError {
    #[error("io error: {0}")]
    Io(#[from] std::io::Error),
    #[error("syn parse error in {path}: {message}")]
    SynParse { path: String, message: String },
    #[error("coverage parse error: {0}")]
    Coverage(String),
    #[error("report error: {0}")]
    Report(String),
}

pub type Result<T> = std::result::Result<T, CrapError>;
