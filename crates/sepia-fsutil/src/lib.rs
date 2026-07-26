#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

//! Atomic file write operations: temp file → fsync → SHA-256 → rename.

use sha2::{Digest, Sha256};
use std::io::{BufWriter, Write};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering};

static TEMP_SEQUENCE: AtomicU64 = AtomicU64::new(0);

#[derive(Debug, thiserror::Error)]
pub enum Error {
    #[error("io error: {0}")]
    Io(#[from] std::io::Error),
    #[error("json error: {0}")]
    Json(#[from] serde_json::Error),
}

pub fn compute_sha256(data: &[u8]) -> String {
    let mut hasher = Sha256::new();
    hasher.update(data);
    hex::encode(hasher.finalize())
}

pub fn compute_file_sha256(path: impl AsRef<Path>) -> Result<String, Error> {
    let data = std::fs::read(path.as_ref())?;
    Ok(compute_sha256(&data))
}

pub fn atomic_write(path: impl AsRef<Path>, data: &[u8]) -> Result<(String, u64), Error> {
    let path = path.as_ref();
    let parent = parent_dir(path)?;

    std::fs::create_dir_all(parent)?;

    let (temporary_path, mut tmp) = create_temp(parent)?;

    let records_written = data.len() as u64;
    tmp.write_all(data)?;
    tmp.sync_all()?;

    let digest = {
        let mut hasher = Sha256::new();
        hasher.update(data);
        hex::encode(hasher.finalize())
    };

    drop(tmp);
    std::fs::rename(&temporary_path, path)?;

    Ok((digest, records_written))
}

pub fn atomic_write_jsonl(
    path: impl AsRef<Path>,
    records: &[impl serde::Serialize],
) -> Result<(PathBuf, String, u64), Error> {
    let path = path.as_ref();
    let parent = parent_dir(path)?;

    std::fs::create_dir_all(parent)?;

    let (temporary_path, mut tmp) = create_temp(parent)?;

    {
        let mut buf = BufWriter::new(&mut tmp);
        for record in records {
            serde_json::to_writer(&mut buf, record)?;
            buf.write_all(b"\n")?;
        }
        buf.flush()?;
    }

    tmp.sync_all()?;

    let digest = {
        let data = std::fs::read(&temporary_path)?;
        let mut hasher = Sha256::new();
        hasher.update(&data);
        hex::encode(hasher.finalize())
    };

    let record_count = records.len() as u64;

    drop(tmp);
    std::fs::rename(&temporary_path, path)?;

    Ok((path.to_path_buf(), digest, record_count))
}

fn parent_dir(path: &Path) -> Result<&Path, Error> {
    path.parent().ok_or_else(|| {
        std::io::Error::new(
            std::io::ErrorKind::InvalidInput,
            format!("path has no parent directory: {}", path.display()),
        )
        .into()
    })
}

fn create_temp(parent: &Path) -> Result<(PathBuf, std::fs::File), Error> {
    for _ in 0..32 {
        let sequence = TEMP_SEQUENCE.fetch_add(1, Ordering::Relaxed);
        let name = format!(".sepia-{}-{sequence}.tmp", std::process::id());
        let path = parent.join(name);
        match std::fs::OpenOptions::new()
            .write(true)
            .create_new(true)
            .open(&path)
        {
            Ok(file) => return Ok((path, file)),
            Err(error) if error.kind() == std::io::ErrorKind::AlreadyExists => continue,
            Err(error) => return Err(Error::Io(error)),
        }
    }
    Err(Error::Io(std::io::Error::new(
        std::io::ErrorKind::AlreadyExists,
        "could not allocate temporary file",
    )))
}

#[cfg(test)]
mod tests;
