use super::*;
use tempfile::TempDir;

fn temp_store() -> (TempDir, TrustStore) {
    let dir = tempfile::tempdir().expect("tempdir");
    let store = tokio::runtime::Runtime::new()
        .expect("runtime")
        .block_on(TrustStore::open(dir.path().to_path_buf()))
        .expect("open");
    (dir, store)
}

fn dummy_key_bytes() -> [u8; 32] {
    [0x42u8; 32]
}

fn other_key_bytes() -> [u8; 32] {
    [0xABu8; 32]
}

#[test]
fn test_tofu_new() {
    let (_dir, store) = temp_store();
    let rt = tokio::runtime::Runtime::new().expect("runtime");
    let res = rt.block_on(store.register("host-1", &dummy_key_bytes()));
    assert!(matches!(res, Ok(TrustResult::TofuNew)));
}

#[test]
fn test_tofu_trusted() {
    let (_dir, store) = temp_store();
    let rt = tokio::runtime::Runtime::new().expect("runtime");
    let first = rt.block_on(store.register("host-1", &dummy_key_bytes()));
    assert!(matches!(first, Ok(TrustResult::TofuNew)));
    let second = rt.block_on(store.register("host-1", &dummy_key_bytes()));
    assert!(matches!(second, Ok(TrustResult::TofuTrusted)));
}

#[test]
fn test_tofu_conflict() {
    let (_dir, store) = temp_store();
    let rt = tokio::runtime::Runtime::new().expect("runtime");
    let first = rt.block_on(store.register("host-1", &dummy_key_bytes()));
    assert!(matches!(first, Ok(TrustResult::TofuNew)));
    let second = rt.block_on(store.register("host-1", &other_key_bytes()));
    assert!(matches!(second, Ok(TrustResult::TofuConflict)));
}

#[test]
fn test_verify_missing() {
    let (_dir, store) = temp_store();
    let rt = tokio::runtime::Runtime::new().expect("runtime");
    let result = rt.block_on(store.verify("nonexistent"));
    assert!(matches!(result, Ok(TrustResult::Unknown)));
}

#[test]
fn test_empty_key_id() {
    let (_dir, store) = temp_store();
    let rt = tokio::runtime::Runtime::new().expect("runtime");
    let result = rt.block_on(store.register("", &dummy_key_bytes()));
    assert!(matches!(result, Err(StoreError::EmptyKeyId)));
}
