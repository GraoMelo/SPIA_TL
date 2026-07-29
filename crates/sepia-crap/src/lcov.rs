//! Minimal LCOV coverage parser.
//!
//! Reads an `lcov.info` profile and indexes covered source files by absolute
//! path.  Coverage data is per-line (`DA:<line>,<count>`); non-zero entries
//! count as "executed".

use std::collections::HashMap;
use std::fs;
use std::path::{Path, PathBuf};

use serde::{Deserialize, Serialize};

use crate::{CrapError, Result};

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct CoverageReport {
    pub files: HashMap<String, FileCoverage>,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
pub struct FileCoverage {
    pub path: String,
    pub executed_lines: Vec<usize>,
    pub total_lines: usize,
}

impl FileCoverage {
    pub fn line_is_covered(&self, line: usize) -> bool {
        self.executed_lines.binary_search(&line).is_ok()
    }

    /// Coverage ratio inside a `[start, end]` inclusive line range.
    pub fn range_coverage(&self, start: usize, end: usize) -> f64 {
        if end < start {
            return 0.0;
        }
        let total = (end - start + 1) as f64;
        let mut covered = 0.0;
        for l in start..=end {
            if self.line_is_covered(l) {
                covered += 1.0;
            }
        }
        if total == 0.0 {
            0.0
        } else {
            (covered / total) * 100.0
        }
    }
}

pub fn parse<P: AsRef<Path>>(path: P) -> Result<CoverageReport> {
    let content = fs::read_to_string(path.as_ref())?;
    parse_str(&content)
}

pub fn parse_str(content: &str) -> Result<CoverageReport> {
    let mut files: HashMap<String, FileCoverage> = HashMap::new();
    let mut current: Option<FileCoverage> = None;
    for line in content.lines() {
        let line = line.trim();
        if let Some(rest) = line.strip_prefix("SF:") {
            let path = rest.trim().to_string();
            current = Some(FileCoverage {
                path,
                executed_lines: Vec::new(),
                total_lines: 0,
            });
        } else if let Some(rest) = line.strip_prefix("DA:") {
            if let Some(c) = current.as_mut() {
                let mut parts = rest.split(',');
                let line_no: usize = parts
                    .next()
                    .and_then(|x| x.parse().ok())
                    .ok_or_else(|| CrapError::Coverage(format!("bad DA: {rest}")))?;
                let count: usize = parts
                    .next()
                    .and_then(|x| x.parse().ok())
                    .unwrap_or(0);
                c.total_lines += 1;
                if count > 0 {
                    match c.executed_lines.binary_search(&line_no) {
                        Ok(_) => {}
                        Err(pos) => c.executed_lines.insert(pos, line_no),
                    }
                }
            }
        } else if line == "end_of_record" {
            if let Some(c) = current.take() {
                files.insert(normalize(&c.path), c);
            }
        }
    }
    if let Some(c) = current.take() {
        files.insert(normalize(&c.path), c);
    }
    Ok(CoverageReport { files })
}

fn normalize(p: &str) -> String {
    let pb = PathBuf::from(p);
    std::fs::canonicalize(&pb)
        .map(|x| x.to_string_lossy().to_string())
        .unwrap_or_else(|_| pb.to_string_lossy().to_string())
}

impl CoverageReport {
    pub fn lookup(&self, path: &str) -> Option<&FileCoverage> {
        let norm = normalize(path);
        self.files
            .get(&norm)
            .or_else(|| self.files.get(path))
    }

    pub fn lookup_relaxed(&self, path: &str) -> Option<&FileCoverage> {
        if let Some(found) = self.lookup(path) {
            return Some(found);
        }
        let needle = path.replace('\\', "/");
        for (k, v) in &self.files {
            let k_norm = k.replace('\\', "/");
            if k_norm.ends_with(&needle) {
                return Some(v);
            }
        }
        None
    }
}
