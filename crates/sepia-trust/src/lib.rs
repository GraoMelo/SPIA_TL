#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

//! `sepia_trust` — TOFU (Trust On First Use) append-only key store.

use chrono::{DateTime, Utc};
use std::path::PathBuf;
use tokio::fs;
use tokio::io::AsyncWriteExt;

/// The output of a trust verification.
#[derive(Debug, Clone, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub enum TrustResult {
    /// First time seen this key_id.
    TofuNew,
    /// Same key_id + same pubkey bytes → trusted.
    TofuTrusted,
    /// Same key_id, different pubkey → conflict.
    TofuConflict,
    /// No trust store or unreadable entry.
    Unknown,
}

/// The trust store is an append-only directory: `<store_dir>/<key_id>.pub`
///
/// Each file contains the hex-encoded public key (Ed25519 32 bytes → 64 hex
/// chars) followed by a newline. A timestamp comment line is recorded on first
/// write.
pub struct TrustStore {
    dir: PathBuf,
}

#[derive(Debug, thiserror::Error)]
pub enum StoreError {
    #[error("key_id is empty")]
    EmptyKeyId,
    #[allow(dead_code)]
    #[error("key must be 32 bytes")]
    InvalidKeyBytes,
    #[error("IO error: {0}")]
    Io(#[from] std::io::Error),
    #[error("serialisation error: {0}")]
    Serde(#[from] serde_json::Error),
}

impl TrustStore {
    const KEY_ID_FILENAME_MAX_LEN: usize = 255;

    /// Opens a trust store at `dir`. Creates the directory if it doesn't exist.
    pub async fn open(dir: PathBuf) -> Result<Self, StoreError> {
        fs::create_dir_all(&dir).await?;
        Ok(Self { dir })
    }

    /// Opens a trust store using the default directory.
    ///
    /// The default is the `SEPIA_TRUST_DIR` environment variable, or
    /// `~/.sepia/trust` if the env var is not set.
    pub async fn open_default() -> Result<Self, StoreError> {
        let dir = std::env::var("SEPIA_TRUST_DIR")
            .map(PathBuf::from)
            .unwrap_or_else(|_| {
                let home = dirs();
                home.join(".sepia").join("trust")
            });
        Self::open(dir).await
    }

    /// Register (TOFU) a key.
    ///
    /// * If `key_id` doesn't exist, writes `public_key_bytes` as a hex-encoded
    ///   file and returns [`TrustResult::TofuNew`].
    /// * If `key_id` exists and the stored bytes match, returns
    ///   [`TrustResult::TofuTrusted`].
    /// * If `key_id` exists but the stored bytes differ, returns
    ///   [`TrustResult::TofuConflict`].
    ///
    /// `public_key_bytes` must be exactly 32 bytes (Ed25519).
    pub async fn register(
        &self,
        key_id: &str,
        public_key_bytes: &[u8],
    ) -> Result<TrustResult, StoreError> {
        if key_id.is_empty() {
            return Err(StoreError::EmptyKeyId);
        }
        if key_id.len() > Self::KEY_ID_FILENAME_MAX_LEN {
            return Err(StoreError::EmptyKeyId);
        }
        if public_key_bytes.len() != 32 {
            return Err(StoreError::InvalidKeyBytes);
        }

        let path = self.key_path(key_id);
        let hex_key = hex::encode(public_key_bytes);

        match fs::metadata(&path).await {
            Ok(_) => {
                // File exists — read current content and compare.
                let stored = fs::read_to_string(&path).await?;
                let stored_hex = stored.trim_end();
                // Strip possible timestamp comment lines (lines starting with '#')
                let stored_key = stored_hex
                    .lines()
                    .find(|line| !line.starts_with('#'))
                    .unwrap_or_default()
                    .trim();
                if stored_key == hex_key {
                    Ok(TrustResult::TofuTrusted)
                } else {
                    Ok(TrustResult::TofuConflict)
                }
            }
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
                // File doesn't exist — write it.
                let now: DateTime<Utc> = Utc::now();
                let content = format!("# {}\n{}\n", now.to_rfc3339(), hex_key);
                let mut f = fs::File::create(&path).await?;
                f.write_all(content.as_bytes()).await?;
                f.flush().await?;
                f.sync_all().await?;
                Ok(TrustResult::TofuNew)
            }
            Err(e) => Err(e.into()),
        }
    }

    /// Checks a key_id: reads the stored public key and returns the trust
    /// state without modifying anything.
    pub async fn verify(&self, key_id: &str) -> Result<TrustResult, StoreError> {
        if key_id.is_empty() {
            return Err(StoreError::EmptyKeyId);
        }

        let path = self.key_path(key_id);
        match fs::read_to_string(&path).await {
            Ok(content) => {
                let key_hex = content
                    .lines()
                    .find(|line| !line.starts_with('#'))
                    .unwrap_or_default()
                    .trim();
                if key_hex.is_empty() {
                    Ok(TrustResult::Unknown)
                } else {
                    Ok(TrustResult::TofuTrusted)
                }
            }
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => Ok(TrustResult::Unknown),
            Err(e) => Err(e.into()),
        }
    }

    // ── helpers ──────────────────────────────────────────────────────────

    fn key_path(&self, key_id: &str) -> PathBuf {
        self.dir.join(format!("{}.pub", key_id))
    }
}

fn dirs() -> PathBuf {
    #[cfg(target_os = "windows")]
    {
        std::env::var("USERPROFILE")
            .or_else(|_| {
                std::env::var("HOMEDRIVE").and_then(|drive| {
                    std::env::var("HOMEPATH").map(|path| format!("{}{}", drive, path))
                })
            })
            .map(PathBuf::from)
            .unwrap_or_else(|_| PathBuf::from("."))
    }
    #[cfg(not(target_os = "windows"))]
    {
        std::env::var("HOME")
            .map(PathBuf::from)
            .unwrap_or_else(|_| PathBuf::from("."))
    }
}

#[cfg(test)]
#[path = "tests.rs"]
mod tests;
