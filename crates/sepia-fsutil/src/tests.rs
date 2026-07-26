#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]

use crate::{atomic_write, atomic_write_jsonl, compute_file_sha256, compute_sha256};
use serde::Serialize;
use std::fs;
use tempfile::TempDir;

#[test]
fn test_compute_sha256_known_hash() {
    let data = b"hello world";
    let digest = compute_sha256(data);
    let expected = "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9";
    assert_eq!(digest, expected);
}

#[test]
fn test_compute_file_sha256_roundtrip() {
    let dir = TempDir::new().ok().expect("TempDir::new");
    let file_path = dir.path().join("test.bin");
    let data = b"sepia fsutil test payload";
    fs::write(&file_path, data).ok().expect("write");

    let file_digest = compute_file_sha256(&file_path)
        .ok()
        .expect("compute_file_sha256");
    let mem_digest = compute_sha256(data);
    assert_eq!(file_digest, mem_digest);
}

#[test]
fn test_atomic_write_roundtrip() {
    let dir = TempDir::new().ok().expect("TempDir::new");
    let file_path = dir.path().join("output.txt");
    let data = b"some content to write atomically";

    let (digest, bytes_written) = atomic_write(&file_path, data).ok().expect("atomic_write");
    assert_eq!(bytes_written, data.len() as u64);

    let actual = fs::read(&file_path).ok().expect("read output");
    assert_eq!(actual, data);

    let expected_digest = compute_sha256(data);
    assert_eq!(digest, expected_digest);
}

#[test]
fn test_atomic_write_creates_parent_dirs() {
    let dir = TempDir::new().ok().expect("TempDir::new");
    let nested = dir.path().join("a").join("b").join("c.txt");
    let data = b"nested path";

    let result = atomic_write(&nested, data);
    assert!(
        result.is_ok(),
        "atomic_write should create parent directories"
    );

    assert!(nested.exists());
    assert_eq!(fs::read(&nested).ok().expect("read nested"), data);
}

#[test]
fn test_atomic_write_jsonl_basic() {
    let dir = TempDir::new().ok().expect("TempDir::new");
    let file_path = dir.path().join("records.jsonl");

    #[derive(Serialize)]
    struct Record {
        id: u32,
        name: String,
    }

    let records = vec![
        Record {
            id: 1,
            name: "alpha".to_string(),
        },
        Record {
            id: 2,
            name: "beta".to_string(),
        },
    ];

    let (final_path, digest, count) = atomic_write_jsonl(&file_path, &records)
        .ok()
        .expect("atomic_write_jsonl");
    assert_eq!(final_path, file_path);
    assert_eq!(count, 2);

    let content = fs::read_to_string(&file_path).ok().expect("read jsonl");
    assert_eq!(content.len(), 47);
    let lines: Vec<_> = content.lines().collect();
    assert_eq!(lines.len(), 2);
    assert!(lines[0].contains("alpha"));
    assert!(lines[1].contains("beta"));

    let expected_digest = compute_sha256(content.as_bytes());
    assert_eq!(digest, expected_digest);
}

#[test]
fn test_atomic_write_jsonl_empty() {
    let dir = TempDir::new().ok().expect("TempDir::new");
    let file_path = dir.path().join("empty.jsonl");

    let records: Vec<String> = vec![];
    let (final_path, digest, count) = atomic_write_jsonl(&file_path, &records)
        .ok()
        .expect("atomic_write_jsonl empty");

    assert_eq!(final_path, file_path);
    assert_eq!(count, 0);

    let content = fs::read_to_string(&file_path)
        .ok()
        .expect("read empty file");
    assert_eq!(content, "");

    let expected = compute_sha256(b"");
    assert_eq!(digest, expected);
}
