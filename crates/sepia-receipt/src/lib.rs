#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

//! Immutable JSONL fragment receipts and marker recovery.

use chrono::Utc;
use sepia_domain::{RECEIPT_SCHEMA_VERSION, ReceiptRecord};
use serde::Serialize;
use sha2::{Digest, Sha256};
use std::path::{Path, PathBuf};

#[derive(Debug, thiserror::Error)]
pub enum ReceiptError {
    #[error("filesystem: {0}")]
    Fs(#[from] sepia_fsutil::Error),
    #[error("JSON: {0}")]
    Json(#[from] serde_json::Error),
}

#[derive(Debug, Clone)]
pub struct FragmentCommit {
    pub path: PathBuf,
    pub sha256: String,
    pub records_written: u64,
    pub receipt: ReceiptRecord,
}

pub fn write_fragment<T: Serialize>(
    directory: impl AsRef<Path>,
    prefix: &str,
    records: &[T],
    job_id: &str,
    operation_id: &str,
    host_id: Option<String>,
    stage: &str,
    version: &str,
) -> Result<FragmentCommit, ReceiptError> {
    let mut hasher = Sha256::new();
    for record in records {
        hasher.update(serde_json::to_vec(record)?);
        hasher.update(b"\n");
    }
    let hash = hex::encode(hasher.finalize());
    let path = directory.as_ref().join(format!("{prefix}-{hash}.jsonl"));
    let (_, output_hash, records_written) = sepia_fsutil::atomic_write_jsonl(&path, records)?;
    let receipt = ReceiptRecord {
        schema_version: RECEIPT_SCHEMA_VERSION.into(),
        receipt_id: format!("SEP-RCP-{}", &hash[..16]),
        job_id: job_id.into(),
        operation_id: operation_id.into(),
        host_id,
        stage: stage.into(),
        status: "complete".into(),
        input_hash: None,
        output_path: Some(path.to_string_lossy().into_owned()),
        output_hash: Some(output_hash.clone()),
        records_written: i64::try_from(records_written).unwrap_or(i64::MAX),
        completed_at_utc: Utc::now(),
        sepia_version: version.into(),
        warnings: Vec::new(),
    };
    let receipt_path = directory
        .as_ref()
        .join(format!("receipt-{stage}-{hash}.json"));
    let _ = sepia_fsutil::atomic_write(receipt_path, &serde_json::to_vec_pretty(&receipt)?)?;
    Ok(FragmentCommit {
        path,
        sha256: output_hash,
        records_written,
        receipt,
    })
}

pub fn recover(directory: impl AsRef<Path>) -> Result<Vec<PathBuf>, ReceiptError> {
    let mut removed = Vec::new();
    let Ok(entries) = std::fs::read_dir(directory) else {
        return Ok(removed);
    };
    for entry in entries.flatten() {
        let path = entry.path();
        if path.extension().is_some_and(|extension| extension == "tmp") {
            std::fs::remove_file(&path).map_err(sepia_fsutil::Error::from)?;
            removed.push(path);
        }
    }
    Ok(removed)
}
