use std::fs;
use std::path::{Path, PathBuf};

use sepia_crap::cc::{scan_files, CcEntry};

pub fn write_fixture(dir: &Path, name: &str, body: &str) -> PathBuf {
    let p = dir.join(name);
    if let Some(parent) = p.parent() {
        fs::create_dir_all(parent).unwrap();
    }
    fs::write(&p, body).unwrap();
    p
}

pub fn scan_paths(paths: Vec<PathBuf>) -> Vec<CcEntry> {
    let refs: Vec<&Path> = paths.iter().map(|p| p.as_path()).collect();
    scan_files(&refs).unwrap().entries
}
