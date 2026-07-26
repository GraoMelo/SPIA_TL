#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

use std::path::PathBuf;
use std::process::ExitCode;

use clap::{Parser, Subcommand};

#[derive(Debug, Parser)]
#[command(
    name = "sepia",
    version,
    about = "Local DFIR analysis for Octopus Core bundles"
)]
struct Args {
    #[command(subcommand)]
    command: Command,
}

#[derive(Debug, Subcommand)]
enum Command {
    /// Validate a read-only .tar.zst bundle.
    Validate {
        #[arg(long)]
        bundle: PathBuf,
        #[arg(long)]
        sha256: Option<String>,
        #[arg(long)]
        json: bool,
    },
    /// Print the verified bundle inventory.
    Inventory {
        #[arg(long)]
        bundle: PathBuf,
        #[arg(long)]
        sha256: Option<String>,
        #[arg(long)]
        json: bool,
    },
    /// Create a separate workspace containing validation and inventory artifacts.
    Analyze {
        #[arg(long)]
        bundle: PathBuf,
        #[arg(long)]
        workspace: PathBuf,
        #[arg(long)]
        sha256: Option<String>,
        #[arg(long)]
        json: bool,
    },
    /// Analyze every bundle declared by an operation manifest.
    AnalyzeOperation {
        #[arg(long)]
        manifest: PathBuf,
        #[arg(long)]
        workspace: PathBuf,
        #[arg(long)]
        json: bool,
    },
    /// Read persisted workspace state.
    Status {
        #[arg(long)]
        workspace: PathBuf,
        #[arg(long)]
        json: bool,
    },
    /// Search canonical events stored in a workspace.
    Search {
        #[arg(long)]
        workspace: PathBuf,
        #[arg(long)]
        query: String,
        #[arg(long, default_value_t = 0)]
        offset: usize,
        #[arg(long, default_value_t = 100)]
        limit: usize,
        #[arg(long)]
        json: bool,
    },
}

#[tokio::main]
async fn main() -> ExitCode {
    let args = Args::parse();
    let result = match args.command {
        Command::Validate {
            bundle,
            sha256,
            json,
        } => {
            let options = sepia_bundle::ValidationOptions {
                expected_sha256: sha256,
                ..Default::default()
            };
            match sepia_bundle::validate(bundle, &options) {
                Ok(value) => print_value(&value, json),
                Err(err) => Err(err.to_string()),
            }
        }
        Command::Inventory {
            bundle,
            sha256,
            json,
        } => {
            let options = sepia_bundle::ValidationOptions {
                expected_sha256: sha256,
                ..Default::default()
            };
            match sepia_bundle::validate(bundle, &options) {
                Ok(value) => print_value(&value.inventory, json),
                Err(err) => Err(err.to_string()),
            }
        }
        Command::Analyze {
            bundle,
            workspace,
            sha256,
            json,
        } => {
            match sepia_app::analyze(sepia_app::AnalyzeRequest {
                bundle,
                workspace,
                expected_sha256: sha256,
            })
            .await
            {
                Ok(value) => print_value(&value, json),
                Err(err) => Err(err.to_string()),
            }
        }
        Command::AnalyzeOperation {
            manifest,
            workspace,
            json,
        } => match sepia_operation::analyze_manifest(manifest, workspace).await {
            Ok(value) => print_value(&value, json),
            Err(err) => Err(err.to_string()),
        },
        Command::Status { workspace, json } => match sepia_app::status(workspace).await {
            Ok(value) => print_value(&value, json),
            Err(err) => Err(err.to_string()),
        },
        Command::Search {
            workspace,
            query,
            offset,
            limit,
            json,
        } => match read_events(&workspace) {
            Ok(events) => print_value(
                &sepia_search::query(&events, &query, offset, limit.min(1000)),
                json,
            ),
            Err(err) => Err(err),
        },
    };
    match result {
        Ok(()) => ExitCode::SUCCESS,
        Err(error) => {
            eprintln!("sepia: {error}");
            ExitCode::from(1)
        }
    }
}

fn print_value(value: &impl serde::Serialize, json: bool) -> Result<(), String> {
    let output = if json {
        serde_json::to_string(value)
    } else {
        serde_json::to_string_pretty(value)
    }
    .map_err(|err| err.to_string())?;
    println!("{output}");
    Ok(())
}

fn read_events(workspace: &std::path::Path) -> Result<Vec<sepia_domain::EventRecord>, String> {
    let mut events = Vec::new();
    read_events_in(&workspace.join("hosts"), &mut events)?;
    sepia_timeline::sort(&mut events);
    Ok(events)
}

fn read_events_in(
    directory: &std::path::Path,
    events: &mut Vec<sepia_domain::EventRecord>,
) -> Result<(), String> {
    let entries = match std::fs::read_dir(directory) {
        Ok(entries) => entries,
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => return Ok(()),
        Err(error) => return Err(error.to_string()),
    };
    for entry in entries {
        let path = entry.map_err(|error| error.to_string())?.path();
        if path.is_dir() {
            read_events_in(&path, events)?;
            continue;
        }
        if path
            .extension()
            .is_none_or(|extension| extension != "jsonl")
            || !path
                .file_name()
                .is_some_and(|name| name.to_string_lossy().starts_with("events-"))
        {
            continue;
        }
        let text = std::fs::read_to_string(path).map_err(|error| error.to_string())?;
        for line in text.lines().filter(|line| !line.trim().is_empty()) {
            events.push(serde_json::from_str(line).map_err(|error| error.to_string())?);
        }
    }
    Ok(())
}
