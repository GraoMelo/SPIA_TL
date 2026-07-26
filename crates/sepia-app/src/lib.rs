#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

//! Application-level intake pipeline shared by the CLI and GUI.

use std::path::{Path, PathBuf};

use chrono::Utc;
use serde::{Deserialize, Serialize};

#[derive(Debug, thiserror::Error)]
pub enum AppError {
    #[error("bundle validation failed: {0}")]
    Bundle(#[from] sepia_bundle::BundleError),
    #[error("workspace failed: {0}")]
    Workspace(#[from] sepia_workspace::WorkspaceError),
    #[error("filesystem failed: {0}")]
    Fs(#[from] sepia_fsutil::Error),
    #[error("I/O failed: {0}")]
    Io(#[from] std::io::Error),
    #[error("JSON failed: {0}")]
    Json(#[from] serde_json::Error),
}

#[derive(Debug, Clone)]
pub struct AnalyzeRequest {
    pub bundle: PathBuf,
    pub workspace: PathBuf,
    pub expected_sha256: Option<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct AnalyzeResult {
    pub operation_id: String,
    pub workspace: PathBuf,
    pub validation: sepia_bundle::ValidationResult,
    pub inventory_path: PathBuf,
    pub events_path: PathBuf,
    pub export_directory: PathBuf,
}

/// Runs the deterministic local pipeline. External enrichment is optional and
/// is represented by the encoding fallback when no hash-pinned encoder exists.
pub async fn analyze(request: AnalyzeRequest) -> Result<AnalyzeResult, AppError> {
    let options = sepia_bundle::ValidationOptions {
        expected_sha256: request.expected_sha256,
        ..Default::default()
    };
    let mut validation = sepia_bundle::validate(&request.bundle, &options)?;
    let bundle_bytes = std::fs::read(&request.bundle)?;
    let operation_id = sepia_workspace::derive_operation_id(&bundle_bytes);
    let root = if request
        .workspace
        .file_name()
        .is_some_and(|name| name.to_string_lossy().starts_with("SEPIA_WORKSPACE_"))
    {
        request.workspace
    } else {
        request
            .workspace
            .join(format!("SEPIA_WORKSPACE_{operation_id}"))
    };
    let layout = sepia_workspace::WorkspaceLayout::new(&root);
    layout.create_all().await?;
    let _lock = sepia_workspace::WorkspaceLock::acquire(&root).await?;
    let mut controller = sepia_controller::Controller::open(&root)
        .map_err(|err| std::io::Error::other(err.to_string()))?;
    if controller.state() == sepia_domain::JobState::Created {
        controller
            .transition(sepia_domain::JobState::Preflight, None)
            .map_err(|err| std::io::Error::other(err.to_string()))?;
        controller
            .transition(sepia_domain::JobState::Validating, None)
            .map_err(|err| std::io::Error::other(err.to_string()))?;
        controller
            .transition(sepia_domain::JobState::Inventory, None)
            .map_err(|err| std::io::Error::other(err.to_string()))?;
    }
    let operation = sepia_workspace::Workspace {
        operation_id: operation_id.clone(),
        bundle_id: validation.manifest_info.bundle_id.clone(),
        bundle_paths: vec![request.bundle.to_string_lossy().into_owned()],
        created_at: Utc::now(),
        workspace_root: root.clone(),
        job_state: "INVENTORY".into(),
    };
    let operation_json = serde_json::to_vec_pretty(&operation)?;
    let _ = sepia_fsutil::atomic_write(&layout.operation_json, &operation_json)?;
    let bundle_dir = layout.bundles_dir.join(&operation_id);
    let validation_path = bundle_dir.join("validation.json");
    let inventory_path = bundle_dir.join("inventory.jsonl");
    validation.inventory = sepia_inventory::route(validation.inventory);
    let validation_json = serde_json::to_vec_pretty(&validation)?;
    let _ = sepia_fsutil::atomic_write(validation_path, &validation_json)?;
    let _ = sepia_fsutil::atomic_write_jsonl(&inventory_path, &validation.inventory)?;
    controller
        .transition(sepia_domain::JobState::Parsing, None)
        .map_err(|err| std::io::Error::other(err.to_string()))?;
    let objects_dir = root.join("objects");
    let mut events = Vec::new();
    for artifact in &validation.inventory {
        if artifact.parser_candidates.is_empty() {
            continue;
        }
        let Some(archive_entry) = artifact.target_path.as_deref() else {
            continue;
        };
        let object =
            sepia_bundle::materialize_object(&request.bundle, archive_entry, &objects_dir)?;
        let parsed = sepia_parser::parse(artifact, std::fs::File::open(object)?)
            .map_err(|err| std::io::Error::other(err.to_string()))?;
        let context = sepia_normalize::Context {
            operation_id: operation_id.clone(),
            bundle_id: validation.manifest_info.bundle_id.clone(),
            host_id: if artifact.host_id.is_empty() {
                operation_id.clone()
            } else {
                artifact.host_id.clone()
            },
        };
        events.extend(
            parsed
                .events
                .into_iter()
                .map(|raw| sepia_normalize::event(&context, raw)),
        );
    }
    controller
        .transition(sepia_domain::JobState::Normalizing, None)
        .map_err(|err| std::io::Error::other(err.to_string()))?;
    sepia_timeline::sort(&mut events);
    controller
        .transition(sepia_domain::JobState::Filtering, None)
        .map_err(|err| std::io::Error::other(err.to_string()))?;
    let decisions = sepia_rules::evaluate(&events);
    for event in &mut events {
        if let Some(decision) = decisions
            .iter()
            .find(|decision| decision.event_id == event.event_id)
        {
            event.rule_matches = decision.rule_ids.clone();
        }
    }
    let host_id = if validation.manifest_info.host_id.is_empty() {
        operation_id.clone()
    } else {
        validation.manifest_info.host_id.clone()
    };
    let event_commit = sepia_receipt::write_fragment(
        root.join("hosts").join(&host_id).join("events"),
        "events",
        &events,
        &operation_id,
        &operation_id,
        Some(host_id.clone()),
        "filtering",
        "0.1.0",
    )
    .map_err(|err| std::io::Error::other(err.to_string()))?;
    let _ = sepia_receipt::write_fragment(
        root.join("hosts").join(&host_id).join("decisions"),
        "decisions",
        &decisions,
        &operation_id,
        &operation_id,
        Some(host_id),
        "filtering",
        "0.1.0",
    )
    .map_err(|err| std::io::Error::other(err.to_string()))?;
    controller
        .transition(
            sepia_domain::JobState::Encoding,
            Some("deterministic fallback; no external encoder configured".into()),
        )
        .map_err(|err| std::io::Error::other(err.to_string()))?;
    controller
        .transition(sepia_domain::JobState::Correlating, None)
        .map_err(|err| std::io::Error::other(err.to_string()))?;
    let episodes = sepia_correlation::episodes(&events, 10);
    let insights = sepia_insight::build(&episodes);
    let _ = sepia_receipt::write_fragment(
        root.join("global").join("episodes"),
        "episodes",
        &episodes,
        &operation_id,
        &operation_id,
        None,
        "correlating",
        "0.1.0",
    )
    .map_err(|err| std::io::Error::other(err.to_string()))?;
    let _ = sepia_receipt::write_fragment(
        root.join("global").join("insights"),
        "insights",
        &insights,
        &operation_id,
        &operation_id,
        None,
        "correlating",
        "0.1.0",
    )
    .map_err(|err| std::io::Error::other(err.to_string()))?;
    controller
        .transition(sepia_domain::JobState::Exporting, None)
        .map_err(|err| std::io::Error::other(err.to_string()))?;
    let exports = sepia_export::write_all(
        root.join("exports"),
        &operation_id,
        &events,
        &episodes,
        &insights,
    )
    .map_err(|err| std::io::Error::other(err.to_string()))?;
    controller
        .transition(sepia_domain::JobState::Complete, None)
        .map_err(|err| std::io::Error::other(err.to_string()))?;
    Ok(AnalyzeResult {
        operation_id,
        workspace: root,
        validation,
        inventory_path,
        events_path: event_commit.path,
        export_directory: exports.directory,
    })
}

pub async fn status(workspace: impl AsRef<Path>) -> Result<sepia_workspace::Workspace, AppError> {
    let data = tokio::fs::read(workspace.as_ref().join("operation.json")).await?;
    Ok(serde_json::from_slice(&data)?)
}
