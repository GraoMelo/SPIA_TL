#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]
#![allow(clippy::incompatible_msrv)]

//! `sepia_workspace`: workspace layout, operation-id derivation, and exclusive locking.
//!
//! Mirrors `internal/workspace/workspace.go`.

use chrono::{DateTime, Utc};
use fs2::FileExt;
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use std::path::{Path, PathBuf};

#[derive(Debug, thiserror::Error)]
pub enum WorkspaceError {
    #[error("workspace already locked")]
    AlreadyLocked,
    #[error("IO error: {0}")]
    Io(#[from] std::io::Error),
    #[error("invalid workspace root: {0}")]
    InvalidRoot(String),
}

// ---------------------------------------------------------------------------
// ID derivation (mirrors Go)
// ---------------------------------------------------------------------------

pub fn derive_operation_id(bundle_bytes: &[u8]) -> String {
    let mut hasher = Sha256::new();
    hasher.update(bundle_bytes);
    let result = hasher.finalize();
    let hex = hex::encode(result);
    hex[..16].to_string()
}

pub fn derive_job_id(bundle_bytes: &[u8]) -> String {
    derive_operation_id(bundle_bytes)
}

// ---------------------------------------------------------------------------
// Workspace schema
// ---------------------------------------------------------------------------

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Workspace {
    pub operation_id: String,
    pub bundle_id: String,
    pub bundle_paths: Vec<String>,
    pub created_at: DateTime<Utc>,
    pub workspace_root: PathBuf,
    pub job_state: String,
}

// ---------------------------------------------------------------------------
// WorkspaceLayout
// ---------------------------------------------------------------------------

#[derive(Debug, Clone)]
pub struct WorkspaceLayout {
    pub root: PathBuf,
    pub operation_json: PathBuf,
    pub controller_json: PathBuf,
    pub locks_dir: PathBuf,
    pub bundles_dir: PathBuf,
    pub hosts_dir: PathBuf,
    pub global_dir: PathBuf,
    pub receipts_dir: PathBuf,
    pub exports_dir: PathBuf,
    pub logs_dir: PathBuf,
    pub quarantine_dir: PathBuf,
    pub temp_dir: PathBuf,
}

impl WorkspaceLayout {
    pub fn new(root: &Path) -> Self {
        let root = root.to_path_buf();
        let state_dir = root.join("state");
        Self {
            operation_json: root.join("operation.json"),
            controller_json: state_dir.join("controller.json"),
            locks_dir: state_dir.join("locks"),
            bundles_dir: root.join("bundles"),
            hosts_dir: root.join("hosts"),
            global_dir: root.join("global"),
            receipts_dir: root.join("receipts"),
            exports_dir: root.join("exports"),
            logs_dir: root.join("logs"),
            quarantine_dir: root.join("quarantine"),
            temp_dir: root.join("temp"),
            root,
        }
    }

    pub async fn create_all(&self) -> Result<(), WorkspaceError> {
        tokio::fs::create_dir_all(&self.root).await?;
        tokio::fs::create_dir_all(self.locks_dir.parent().ok_or_else(|| {
            WorkspaceError::InvalidRoot("cannot determine parent of locks_dir".into())
        })?)
        .await?;
        tokio::fs::create_dir_all(&self.locks_dir).await?;
        tokio::fs::create_dir_all(&self.bundles_dir).await?;
        tokio::fs::create_dir_all(&self.hosts_dir).await?;
        tokio::fs::create_dir_all(&self.global_dir).await?;
        tokio::fs::create_dir_all(&self.receipts_dir).await?;
        tokio::fs::create_dir_all(&self.exports_dir).await?;
        tokio::fs::create_dir_all(&self.logs_dir).await?;
        tokio::fs::create_dir_all(&self.quarantine_dir).await?;
        tokio::fs::create_dir_all(&self.temp_dir).await?;
        Ok(())
    }
}

// ---------------------------------------------------------------------------
// WorkspaceLock
// ---------------------------------------------------------------------------

pub struct WorkspaceLock {
    file: std::fs::File,
}

impl WorkspaceLock {
    pub async fn acquire(root: &Path) -> Result<Self, WorkspaceError> {
        let lockfile = root.join("state").join("locks").join("workspace.lock");

        if let Some(parent) = lockfile.parent() {
            tokio::fs::create_dir_all(parent).await?;
        }

        let mut open_opts = std::fs::OpenOptions::new();
        open_opts
            .create(true)
            .truncate(false)
            .read(true)
            .write(true);

        let file = open_opts.open(&lockfile).map_err(WorkspaceError::Io)?;
        loop {
            match file.try_lock_exclusive() {
                Ok(()) => return Ok(Self { file }),
                Err(err)
                    if err.kind() == std::io::ErrorKind::WouldBlock
                        || err.raw_os_error() == Some(33) =>
                {
                    tokio::time::sleep(std::time::Duration::from_millis(50)).await;
                }
                Err(err) => return Err(WorkspaceError::Io(err)),
            }
        }
    }

    pub async fn release(self) -> Result<(), WorkspaceError> {
        self.file.unlock()?;
        drop(self);
        Ok(())
    }
}

impl Drop for WorkspaceLock {
    fn drop(&mut self) {
        let _ = self.file.unlock();
    }
}

// ---------------------------------------------------------------------------
// tests module
// ---------------------------------------------------------------------------

#[cfg(test)]
mod tests;
