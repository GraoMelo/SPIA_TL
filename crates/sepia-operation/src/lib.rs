#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

//! Multi-bundle operation coordinator.

use serde::{Deserialize, Serialize};
use std::path::{Path, PathBuf};

#[derive(Debug, thiserror::Error)]
pub enum OperationError {
    #[error("I/O: {0}")]
    Io(#[from] std::io::Error),
    #[error("JSON: {0}")]
    Json(#[from] serde_json::Error),
    #[error("operation has no bundles")]
    Empty,
}

#[derive(Debug, Clone, Deserialize)]
pub struct OperationManifest {
    pub operation_id: String,
    pub bundles: Vec<BundleInput>,
    #[serde(default)]
    pub policy: OperationPolicy,
}

#[derive(Debug, Clone, Deserialize)]
pub struct BundleInput {
    pub bundle_id: Option<String>,
    pub path: PathBuf,
    pub expected_sha256: Option<String>,
    pub host_hint: Option<String>,
}

#[derive(Debug, Clone, Deserialize)]
pub struct OperationPolicy {
    #[serde(default = "default_parallel")]
    pub max_parallel_hosts: usize,
    #[serde(default)]
    pub continue_on_error: bool,
}

impl Default for OperationPolicy {
    fn default() -> Self {
        Self {
            max_parallel_hosts: default_parallel(),
            continue_on_error: false,
        }
    }
}

fn default_parallel() -> usize {
    2
}

#[derive(Debug, Clone, Serialize)]
pub struct ChildResult {
    pub bundle_id: Option<String>,
    pub host_hint: Option<String>,
    pub result: Result<sepia_app::AnalyzeResult, String>,
}

#[derive(Debug, Clone, Serialize)]
pub struct OperationResult {
    pub operation_id: String,
    pub children: Vec<ChildResult>,
    pub complete_with_errors: bool,
}

pub async fn analyze_manifest(
    manifest_path: impl AsRef<Path>,
    workspace: impl AsRef<Path>,
) -> Result<OperationResult, OperationError> {
    let manifest_path = manifest_path.as_ref();
    let manifest: OperationManifest =
        serde_json::from_slice(&tokio::fs::read(manifest_path).await?)?;
    if manifest.bundles.is_empty() {
        return Err(OperationError::Empty);
    }
    let base = manifest_path.parent().unwrap_or_else(|| Path::new("."));
    let root = workspace
        .as_ref()
        .join(format!("SEPIA_WORKSPACE_{}", manifest.operation_id));
    let semaphore = std::sync::Arc::new(tokio::sync::Semaphore::new(
        manifest.policy.max_parallel_hosts.max(1),
    ));
    let mut joins = tokio::task::JoinSet::new();
    for input in manifest.bundles {
        let permit = semaphore.clone();
        let bundle = if input.path.is_absolute() {
            input.path.clone()
        } else {
            base.join(&input.path)
        };
        let child_workspace = root.join("hosts").join(
            input
                .host_hint
                .clone()
                .or(input.bundle_id.clone())
                .unwrap_or_else(|| "unknown".into()),
        );
        joins.spawn(async move {
            let permit = permit
                .acquire_owned()
                .await
                .map_err(|error| error.to_string())?;
            let result = sepia_app::analyze(sepia_app::AnalyzeRequest {
                bundle,
                workspace: child_workspace,
                expected_sha256: input.expected_sha256.clone(),
            })
            .await
            .map_err(|error| error.to_string());
            drop(permit);
            Ok::<ChildResult, String>(ChildResult {
                bundle_id: input.bundle_id,
                host_hint: input.host_hint,
                result,
            })
        });
    }
    let mut children = Vec::new();
    while let Some(joined) = joins.join_next().await {
        match joined {
            Ok(Ok(child)) => children.push(child),
            Ok(Err(error)) => children.push(ChildResult {
                bundle_id: None,
                host_hint: None,
                result: Err(error),
            }),
            Err(error) => children.push(ChildResult {
                bundle_id: None,
                host_hint: None,
                result: Err(error.to_string()),
            }),
        }
    }
    children.sort_by(|left, right| left.bundle_id.cmp(&right.bundle_id));
    let complete_with_errors = children.iter().any(|child| child.result.is_err());
    Ok(OperationResult {
        operation_id: manifest.operation_id,
        children,
        complete_with_errors,
    })
}
