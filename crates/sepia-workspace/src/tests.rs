use super::*;

#[test]
fn test_derive_operation_id_deterministic() {
    let bytes = b"hello world bundle";
    let id1 = derive_operation_id(bytes);
    let id2 = derive_operation_id(bytes);
    assert_eq!(id1, id2);
}

#[test]
fn test_derive_operation_id_same_bytes_same_id() {
    let bytes = b"some data";
    let id1 = derive_operation_id(bytes);
    let id2 = derive_operation_id(bytes);
    assert_eq!(id1, id2);
}

#[test]
fn test_derive_operation_id_16_chars() {
    let bytes = b"anything";
    let id = derive_operation_id(bytes);
    assert_eq!(id.len(), 16);
}

#[test]
fn test_derive_operation_id_hex_only() {
    let bytes = b"hex test";
    let id = derive_operation_id(bytes);
    for ch in id.chars() {
        assert!(ch.is_ascii_hexdigit(), "expected hex digit, got '{ch}'");
    }
}

#[test]
fn test_derive_job_id_same_algo() {
    let bytes = b"job bytes";
    let op_id = derive_operation_id(bytes);
    let job_id = derive_job_id(bytes);
    assert_eq!(op_id, job_id);
}

#[test]
fn test_create_layout_dir() {
    let rt = tokio::runtime::Runtime::new().expect("tokio runtime");
    rt.block_on(async {
        let dir = tempfile::tempdir().expect("tempdir");
        let layout = WorkspaceLayout::new(dir.path());
        layout
            .create_all()
            .await
            .expect("create_all should succeed");

        assert!(layout.root.exists());
        assert!(layout.operation_json.parent().expect("parent").exists());
        assert!(layout.locks_dir.exists());
        assert!(layout.bundles_dir.exists());
        assert!(layout.hosts_dir.exists());
        assert!(layout.global_dir.exists());
        assert!(layout.receipts_dir.exists());
        assert!(layout.exports_dir.exists());
        assert!(layout.logs_dir.exists());
        assert!(layout.quarantine_dir.exists());
        assert!(layout.temp_dir.exists());
    });
}

#[test]
fn test_lock_acquire_release() {
    let rt = tokio::runtime::Runtime::new().expect("tokio runtime");
    rt.block_on(async {
        let dir = tempfile::tempdir().expect("tempdir");
        let lock = WorkspaceLock::acquire(dir.path())
            .await
            .expect("acquire should succeed");
        lock.release().await.expect("release should succeed");

        // Re-acquire after release
        let lock2 = WorkspaceLock::acquire(dir.path())
            .await
            .expect("re-acquire should succeed after release");
        drop(lock2);
    });
}

#[tokio::test]
async fn test_lock_contention() {
    let dir = tempfile::tempdir().expect("tempdir");

    let lock1 = WorkspaceLock::acquire(dir.path())
        .await
        .expect("first acquire should succeed");

    let dir_path = dir.path().to_path_buf();
    let contention = tokio::spawn(async move { WorkspaceLock::acquire(&dir_path).await });

    tokio::time::sleep(std::time::Duration::from_millis(100)).await;
    // contention should still be pending
    assert!(!contention.is_finished());

    drop(lock1);

    let lock2 = contention
        .await
        .expect("join")
        .expect("contention acquire should succeed after drop");
    drop(lock2);
}
