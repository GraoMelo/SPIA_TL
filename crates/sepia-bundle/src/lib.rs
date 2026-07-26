#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

//! Read-only Octopus Core bundle intake, validation, and object materialization.

use std::collections::{BTreeMap, BTreeSet};
use std::fs::File;
use std::io::{self, Read};
use std::path::{Component, Path, PathBuf};

use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};

use sepia_domain::ArtifactRecord;

pub const MANIFEST_SCHEMA_VERSION: &str = "octopus-manifest-v1";

#[derive(Debug, thiserror::Error)]
pub enum BundleError {
    #[error("unsupported bundle format: expected .tar.zst")]
    UnsupportedFormat,
    #[error("bundle is empty or not a regular file")]
    InvalidPackage,
    #[error("unsafe archive path {0:?}")]
    UnsafePath(String),
    #[error("archive has multiple roots: {first:?} and {second:?}")]
    MultipleRoots { first: String, second: String },
    #[error("archive contains duplicate path {0:?}")]
    DuplicatePath(String),
    #[error("archive contains unsupported special entry {0:?}")]
    SpecialEntry(String),
    #[error("archive exceeds configured entry limit")]
    EntryLimit,
    #[error("archive entry exceeds configured size limit: {0:?}")]
    EntrySizeLimit(String),
    #[error("external SHA-256 mismatch")]
    HashMismatch,
    #[error("required Octopus manifest is missing")]
    MissingManifest,
    #[error("invalid Octopus manifest: {0}")]
    Manifest(#[from] serde_json::Error),
    #[error("I/O: {0}")]
    Io(#[from] io::Error),
}

#[derive(Debug, Clone)]
pub struct ValidationOptions {
    pub expected_sha256: Option<String>,
    pub require_manifest: bool,
    pub max_entries: u64,
    pub max_path_length: usize,
    pub max_single_payload_bytes: u64,
}

impl Default for ValidationOptions {
    fn default() -> Self {
        Self {
            expected_sha256: None,
            require_manifest: true,
            max_entries: 5_000_000,
            max_path_length: 4096,
            max_single_payload_bytes: 1_u64 << 40,
        }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "snake_case")]
pub enum ComponentState {
    Unknown,
    Verified,
    Partial,
    Missing,
    Invalid,
    Untrusted,
    Unsupported,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct ComponentValidation {
    pub state: ComponentState,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub detail: Option<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct CaseCollision {
    pub folded_path: String,
    pub paths: Vec<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default, PartialEq, Eq)]
pub struct ManifestSummary {
    pub version: String,
    pub schema: String,
    pub case_id: String,
    pub bundle_id: String,
    pub host_id: String,
    pub platform: String,
    pub profile: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ValidationResult {
    pub root: String,
    pub sha256: String,
    pub package: ComponentValidation,
    pub manifest: ComponentValidation,
    pub payload: ComponentValidation,
    pub case_collisions: Vec<CaseCollision>,
    pub archive_entries: u64,
    pub payload_files: u64,
    pub payload_bytes: u64,
    pub manifest_info: ManifestSummary,
    #[serde(skip)]
    pub metadata: BTreeMap<String, Vec<u8>>,
    #[serde(skip)]
    pub inventory: Vec<ArtifactRecord>,
}

#[derive(Debug, Deserialize, Default)]
struct Manifest {
    #[serde(default)]
    version: String,
    #[serde(default)]
    schema_version: String,
    #[serde(default)]
    schema: String,
    #[serde(default)]
    bundle_id: String,
    #[serde(default)]
    octopus_bundle_id: String,
    #[serde(default)]
    case_id: String,
    #[serde(default)]
    host_id: String,
    #[serde(default)]
    platform: String,
    #[serde(default)]
    profile: String,
}

fn state(state: ComponentState, detail: Option<String>) -> ComponentValidation {
    ComponentValidation { state, detail }
}

/// Validates an archive without extracting archive paths to the host filesystem.
pub fn validate(
    path: impl AsRef<Path>,
    options: &ValidationOptions,
) -> Result<ValidationResult, BundleError> {
    let path = path.as_ref();
    if path
        .extension()
        .and_then(|ext| ext.to_str())
        .is_none_or(|ext| ext != "zst")
        || !path
            .to_string_lossy()
            .to_ascii_lowercase()
            .ends_with(".tar.zst")
    {
        return Err(BundleError::UnsupportedFormat);
    }
    let metadata = std::fs::metadata(path)?;
    if !metadata.is_file() || metadata.len() == 0 {
        return Err(BundleError::InvalidPackage);
    }
    let archive_hash =
        sepia_fsutil::compute_file_sha256(path).map_err(|err| io::Error::other(err.to_string()))?;
    if options
        .expected_sha256
        .as_ref()
        .is_some_and(|expected| !expected.eq_ignore_ascii_case(&archive_hash))
    {
        return Err(BundleError::HashMismatch);
    }

    let file = File::open(path)?;
    let decoder = zstd::stream::read::Decoder::new(file)?;
    let mut archive = tar::Archive::new(decoder);
    let mut root: Option<String> = None;
    let mut entries = BTreeSet::new();
    let mut folded: BTreeMap<String, Vec<String>> = BTreeMap::new();
    let mut metadata_files = BTreeMap::new();
    let mut inventory = Vec::new();
    let mut count = 0_u64;
    let mut bytes = 0_u64;

    for entry in archive.entries()? {
        let mut entry = entry?;
        count += 1;
        if count > options.max_entries {
            return Err(BundleError::EntryLimit);
        }
        let entry_type = entry.header().entry_type();
        if !(entry_type.is_file() || entry_type.is_dir()) {
            return Err(BundleError::SpecialEntry(
                entry.path()?.display().to_string(),
            ));
        }
        let entry_path = entry.path()?.into_owned();
        let normalized = safe_archive_path(&entry_path, options.max_path_length)?;
        let current_root = normalized
            .split('/')
            .next()
            .ok_or_else(|| BundleError::UnsafePath(normalized.clone()))?
            .to_owned();
        if let Some(existing) = &root {
            if existing != &current_root {
                return Err(BundleError::MultipleRoots {
                    first: existing.clone(),
                    second: current_root,
                });
            }
        } else {
            root = Some(current_root);
        }
        if !entries.insert(normalized.clone()) {
            return Err(BundleError::DuplicatePath(normalized));
        }
        folded
            .entry(normalized.to_ascii_lowercase())
            .or_default()
            .push(normalized.clone());
        if entry_type.is_dir() {
            continue;
        }
        let size = entry.header().size()?;
        if size > options.max_single_payload_bytes {
            return Err(BundleError::EntrySizeLimit(normalized));
        }
        bytes = bytes
            .checked_add(size)
            .ok_or_else(|| BundleError::EntrySizeLimit(normalized.clone()))?;
        let base = normalized
            .rsplit('/')
            .next()
            .unwrap_or_default()
            .to_ascii_lowercase();
        if is_metadata(&base) {
            let mut value = Vec::with_capacity(usize::try_from(size).unwrap_or(0));
            entry.read_to_end(&mut value)?;
            metadata_files.insert(base, value);
        } else {
            let object_id = hash_reader(&mut entry)?;
            inventory.push(ArtifactRecord {
                artifact_id: format!("SEP-ART-{count:06}"),
                bundle_id: String::new(),
                host_id: String::new(),
                family: "unknown".into(),
                original_path: normalized.clone(),
                target_path: Some(normalized),
                object_id: Some(object_id.clone()),
                media_type: None,
                size: Some(i64::try_from(size).unwrap_or(i64::MAX)),
                sha256: Some(object_id),
                status: "collected".into(),
                verification_state: "archive_scanned".into(),
                parser_candidates: Vec::new(),
                metadata: serde_json::Map::new(),
            });
        }
    }
    let root = root.ok_or(BundleError::InvalidPackage)?;
    let collisions = folded
        .into_iter()
        .filter_map(|(folded_path, mut paths)| {
            if paths.len() > 1 {
                paths.sort();
                Some(CaseCollision { folded_path, paths })
            } else {
                None
            }
        })
        .collect();
    let manifest_bytes = metadata_files.get("octopus_manifest.json");
    if options.require_manifest && manifest_bytes.is_none() {
        return Err(BundleError::MissingManifest);
    }
    let manifest = manifest_bytes
        .map(|bytes| serde_json::from_slice::<Manifest>(bytes))
        .transpose()?
        .unwrap_or_default();
    let schema = if manifest.schema_version.is_empty() {
        manifest.schema.clone()
    } else {
        manifest.schema_version.clone()
    };
    let manifest_state =
        if manifest_bytes.is_some() && (schema.is_empty() || schema == MANIFEST_SCHEMA_VERSION) {
            state(ComponentState::Verified, None)
        } else if manifest_bytes.is_some() {
            state(ComponentState::Unsupported, Some(schema.clone()))
        } else {
            state(ComponentState::Missing, None)
        };
    let bundle_id = if manifest.bundle_id.is_empty() {
        manifest.octopus_bundle_id
    } else {
        manifest.bundle_id
    };
    for artifact in &mut inventory {
        artifact.bundle_id = bundle_id.clone();
        artifact.host_id = manifest.host_id.clone();
    }
    Ok(ValidationResult {
        root,
        sha256: archive_hash,
        package: state(ComponentState::Verified, None),
        manifest: manifest_state,
        payload: state(ComponentState::Verified, None),
        case_collisions: collisions,
        archive_entries: count,
        payload_files: u64::try_from(inventory.len()).unwrap_or(u64::MAX),
        payload_bytes: bytes,
        manifest_info: ManifestSummary {
            version: manifest.version,
            schema,
            case_id: manifest.case_id,
            bundle_id,
            host_id: manifest.host_id,
            platform: manifest.platform,
            profile: manifest.profile,
        },
        metadata: metadata_files,
        inventory,
    })
}

/// Materializes one archive entry into a content-addressed object without using its source path.
pub fn materialize_object(
    archive_path: impl AsRef<Path>,
    archive_entry: &str,
    objects_dir: impl AsRef<Path>,
) -> Result<PathBuf, BundleError> {
    let file = File::open(archive_path)?;
    let decoder = zstd::stream::read::Decoder::new(file)?;
    let mut archive = tar::Archive::new(decoder);
    let wanted = safe_archive_path(Path::new(archive_entry), 4096)?;
    for entry in archive.entries()? {
        let mut entry = entry?;
        if !entry.header().entry_type().is_file() {
            continue;
        }
        if safe_archive_path(&entry.path()?.into_owned(), 4096)? != wanted {
            continue;
        }
        let mut data = Vec::new();
        entry.read_to_end(&mut data)?;
        let object_id = sepia_fsutil::compute_sha256(&data);
        let target = objects_dir.as_ref().join(&object_id[..2]).join(&object_id);
        if !target.exists() {
            let _ = sepia_fsutil::atomic_write(&target, &data)
                .map_err(|err| io::Error::other(err.to_string()))?;
        }
        return Ok(target);
    }
    Err(BundleError::Io(io::Error::new(
        io::ErrorKind::NotFound,
        "archive entry not found",
    )))
}

fn is_metadata(name: &str) -> bool {
    matches!(
        name,
        "octopus_manifest.json"
            | "octopus_manifest.sha256"
            | "octopus_manifest.sig"
            | "octopus_meta.json"
            | "artifact_index.json"
            | "artifact_index.jsonl"
            | "collection.json"
            | "custody.json"
            | "chain_of_custody.json"
            | "receipt.json"
    )
}

fn hash_reader(reader: &mut impl Read) -> Result<String, io::Error> {
    let mut hasher = Sha256::new();
    let mut buffer = [0_u8; 64 * 1024];
    loop {
        let count = reader.read(&mut buffer)?;
        if count == 0 {
            break;
        }
        hasher.update(&buffer[..count]);
    }
    Ok(hex::encode(hasher.finalize()))
}

pub fn safe_archive_path(path: &Path, max_length: usize) -> Result<String, BundleError> {
    let raw = path.to_string_lossy().replace('\\', "/");
    if raw.is_empty() || raw.len() > max_length || raw.starts_with('/') || raw.contains('\0') {
        return Err(BundleError::UnsafePath(raw));
    }
    if Path::new(&raw).components().any(|part| {
        matches!(
            part,
            Component::ParentDir | Component::RootDir | Component::Prefix(_)
        )
    }) {
        return Err(BundleError::UnsafePath(raw));
    }
    let normalized = raw
        .split('/')
        .filter(|part| !part.is_empty() && *part != ".")
        .collect::<Vec<_>>()
        .join("/");
    if normalized.is_empty() {
        return Err(BundleError::UnsafePath(raw));
    }
    Ok(normalized)
}
