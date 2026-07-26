//! xtask: build and release automation for Sépia.

#![deny(clippy::unwrap_used)]
#![deny(clippy::expect_used)]
#![deny(unused_imports)]
#![deny(unreachable_patterns)]

use std::path::PathBuf;
use std::process::{Command as ProcessCommand, ExitCode};

use clap::{Parser, Subcommand};

#[derive(Parser)]
#[command(name = "xtask", version, about = "Sépia build and release task runner")]
struct Args {
    #[command(subcommand)]
    task: Task,
}

#[derive(Subcommand)]
enum Task {
    /// Format and lint the workspace.
    Check,
    /// Run all unit tests.
    Test {
        #[arg(long)]
        release: bool,
        #[arg(long)]
        no_run: bool,
    },
    /// Build binaries (`sepia` CLI by default; `gui` if `--gui` is set).
    Build {
        #[arg(long)]
        release: bool,
        #[arg(long)]
        gui: bool,
    },
    /// Run the deterministic E2E sample bundle through the analyze pipeline.
    E2e {
        #[arg(long)]
        bundle: Option<String>,
        #[arg(long)]
        workspace: Option<String>,
    },
    /// Create a deterministic synthetic bundle for testing.
    SampleBundle {
        #[arg(long)]
        out: PathBuf,
    },
    /// Build release artifacts (binaries + sample bundle + checksums).
    Package {
        #[arg(long, default_value = "dist")]
        out: PathBuf,
        #[arg(long)]
        no_gui: bool,
    },
}

fn main() -> ExitCode {
    let args = Args::parse();
    match run(args) {
        Ok(()) => ExitCode::SUCCESS,
        Err(err) => {
            eprintln!("xtask: {err}");
            ExitCode::FAILURE
        }
    }
}

fn run(args: Args) -> Result<(), String> {
    let workspace_root = find_workspace_root().ok_or("not inside Cargo workspace")?;
    std::env::set_current_dir(&workspace_root).map_err(|e| e.to_string())?;
    match args.task {
        Task::Check => check(),
        Task::Test { release, no_run } => {
            test(release, no_run)?;
            Ok(())
        }
        Task::Build { release, gui } => {
            build(release, gui)?;
            Ok(())
        }
        Task::E2e { bundle, workspace } => e2e(bundle, workspace, &workspace_root),
        Task::SampleBundle { out } => sample_bundle(out),
        Task::Package { out, no_gui } => package(out, no_gui, &workspace_root),
    }
}

fn find_workspace_root() -> Option<PathBuf> {
    let mut current = std::env::current_dir().ok()?;
    loop {
        if current.join("Cargo.toml").is_file() && current.join("crates").is_dir() {
            return Some(current);
        }
        if !current.pop() {
            return None;
        }
    }
}

fn run_program(program: &str, args: &[&str], description: &str) -> Result<(), String> {
    eprintln!("$ {program} {}", args.join(" "));
    let status = ProcessCommand::new(program)
        .args(args)
        .status()
        .map_err(|e| format!("failed to launch {program}: {e}"))?;
    if !status.success() {
        return Err(format!("{description} failed: {status}"));
    }
    Ok(())
}

fn check() -> Result<(), String> {
    run_program("cargo", &["fmt", "--all", "--", "--check"], "cargo fmt")?;
    run_program(
        "cargo",
        &[
            "clippy",
            "--workspace",
            "--all-targets",
            "--",
            "-D",
            "warnings",
        ],
        "cargo clippy",
    )?;
    Ok(())
}

fn test(release: bool, no_run: bool) -> Result<(), String> {
    let mut args: Vec<String> = vec!["test".into(), "--workspace".into()];
    if release {
        args.push("--release".into());
    }
    if no_run {
        args.push("--no-run".into());
    }
    let refs: Vec<&str> = args.iter().map(String::as_str).collect();
    run_program("cargo", &refs, "cargo test")?;
    Ok(())
}

fn build(release: bool, gui: bool) -> Result<(), String> {
    let mut args: Vec<String> = vec!["build".into()];
    if release {
        args.push("--release".into());
    }
    let pkg = if gui { "sepia-gui" } else { "sepia-cli" };
    args.push("-p".into());
    args.push(pkg.into());
    let refs: Vec<&str> = args.iter().map(String::as_str).collect();
    run_program("cargo", &refs, &format!("cargo build ({pkg})"))?;
    Ok(())
}

fn e2e(
    bundle_arg: Option<String>,
    workspace_arg: Option<String>,
    _root: &std::path::Path,
) -> Result<(), String> {
    let temp = tempdir()?;
    let bundle = bundle_arg
        .map(PathBuf::from)
        .unwrap_or_else(|| temp.path().join("sample.tar.zst"));
    if !bundle.exists() {
        sample_bundle(bundle.clone())?;
    }
    let workspace = workspace_arg
        .map(PathBuf::from)
        .unwrap_or_else(|| temp.path().join("workspace"));
    if workspace.exists() {
        std::fs::remove_dir_all(&workspace).map_err(|e| e.to_string())?;
    }

    let bundle_str = bundle.to_string_lossy().into_owned();
    let workspace_str = workspace.to_string_lossy().into_owned();
    run_program(
        "cargo",
        &[
            "run",
            "--quiet",
            "-p",
            "sepia-cli",
            "--",
            "analyze",
            "--bundle",
            &bundle_str,
            "--workspace",
            &workspace_str,
        ],
        "sepia analyze",
    )?;

    let operation_root = locate_operation_workspace(&workspace)?;
    let events_file = operation_root
        .join("hosts")
        .join("sample-host")
        .join("events");
    assert_dir_exists(&events_file, "events directory")?;
    let episode_dir = operation_root.join("global").join("episodes");
    assert_dir_exists(&episode_dir, "episode directory")?;
    let export_dir = operation_root.join("exports");
    assert_dir_exists(&export_dir, "export directory")?;
    eprintln!("e2e: passed (operation={})", operation_root.display());

    let _ = std::fs::remove_dir_all(temp.path());
    Ok(())
}

fn sample_bundle(out: PathBuf) -> Result<(), String> {
    let parent = out
        .parent()
        .ok_or("output has no parent directory")?
        .to_path_buf();
    std::fs::create_dir_all(&parent).map_err(|e| e.to_string())?;
    if out.exists() {
        std::fs::remove_file(&out).map_err(|e| e.to_string())?;
    }

    let manifest_path = parent.join("octopus_manifest.json");
    let log_path = parent.join("auth.log");
    let cron_path = parent.join("cron.txt");

    std::fs::write(
        &manifest_path,
        r#"{"schema_version":"octopus-manifest-v1","version":"0.1.0","case_id":"case-e2e","bundle_id":"bundle-e2e","host_id":"sample-host","platform":"linux","profile":"default"}"#,
    )
    .map_err(|e| e.to_string())?;

    std::fs::write(
        &log_path,
        b"Aug 10 12:34:56 sample-host sshd[1234]: Accepted publickey for tester from 192.0.2.10 port 5001 ssh2\nAug 10 12:40:00 sample-host sshd[1234]: Failed password for invalid from 198.51.100.5 port 5020 ssh2\n",
    )
    .map_err(|e| e.to_string())?;

    std::fs::write(
        &cron_path,
        b"# user cron jobs\n30 2 * * * /root/payload.sh\n* * * * * /root/watcher.sh\n",
    )
    .map_err(|e| e.to_string())?;

    let file = std::fs::File::create(&out).map_err(|e| e.to_string())?;
    let encoder = zstd::stream::write::Encoder::new(file, 3).map_err(|e| e.to_string())?;
    let mut tar_builder = tar::Builder::new(encoder);
    let root = "bundle-e2e";
    let mut header = tar::Header::new_gnu();
    header.set_size(0);
    header.set_entry_type(tar::EntryType::Directory);
    header.set_mode(0o755);
    header.set_username("root").map_err(|e| e.to_string())?;
    header.set_groupname("root").map_err(|e| e.to_string())?;
    tar_builder
        .append_data(&mut header, root, &[][..])
        .map_err(|e| e.to_string())?;

    append_file_with_name(
        &mut tar_builder,
        root,
        &manifest_path,
        "octopus_manifest.json",
    )?;
    append_file_with_name(&mut tar_builder, root, &log_path, "var/log/auth.log")?;
    append_file_with_name(
        &mut tar_builder,
        root,
        &cron_path,
        "var/spool/cron/crontabs/root.txt",
    )?;

    let encoder = tar_builder.into_inner().map_err(|e| e.to_string())?;
    encoder.finish().map_err(|e| e.to_string())?;
    std::fs::remove_file(&manifest_path).ok();
    std::fs::remove_file(&log_path).ok();
    std::fs::remove_file(&cron_path).ok();
    eprintln!("sample bundle: {}", out.display());
    Ok(())
}

fn append_file_with_name(
    builder: &mut tar::Builder<zstd::stream::write::Encoder<std::fs::File>>,
    root: &str,
    src: &std::path::Path,
    relpath: &str,
) -> Result<(), String> {
    let data = std::fs::read(src).map_err(|e| e.to_string())?;
    let mut header = tar::Header::new_gnu();
    header.set_size(data.len() as u64);
    header.set_entry_type(tar::EntryType::Regular);
    header.set_mode(0o644);
    header.set_username("root").map_err(|e| e.to_string())?;
    header.set_groupname("root").map_err(|e| e.to_string())?;
    let path = format!("{}/{}", root, relpath);
    builder
        .append_data(&mut header, path, data.as_slice())
        .map_err(|e| e.to_string())?;
    Ok(())
}

fn assert_dir_exists(path: &std::path::Path, kind: &str) -> Result<(), String> {
    if !path.is_dir() {
        return Err(format!("missing {kind}: {}", path.display()));
    }
    let entries: Vec<_> = std::fs::read_dir(path)
        .map_err(|e| e.to_string())?
        .filter_map(|result| result.ok())
        .collect();
    if entries.is_empty() {
        return Err(format!("empty {kind}: {}", path.display()));
    }
    Ok(())
}

fn locate_operation_workspace(parent: &std::path::Path) -> Result<PathBuf, String> {
    if parent.join("operation.json").is_file() {
        return Ok(parent.to_path_buf());
    }
    let entries = std::fs::read_dir(parent).map_err(|e| e.to_string())?;
    let candidates: Vec<_> = entries
        .filter_map(|result| result.ok())
        .filter(|entry| {
            entry
                .file_name()
                .to_string_lossy()
                .starts_with("SEPIA_WORKSPACE_")
        })
        .collect();
    match candidates.len() {
        1 => Ok(candidates[0].path()),
        0 => Err(format!(
            "no SEPIA_WORKSPACE_* directory or operation.json found under {}",
            parent.display()
        )),
        n => Err(format!(
            "found {n} candidate workspace directories under {}",
            parent.display()
        )),
    }
}

fn package(_out: PathBuf, _no_gui: bool, root: &std::path::Path) -> Result<(), String> {
    eprintln!(
        "package: use `cargo xtask build --release` then bundle artifacts manually under {}",
        root.display()
    );
    Ok(())
}

struct TempDir {
    path: PathBuf,
    active: bool,
}

impl TempDir {
    fn path(&self) -> &std::path::Path {
        &self.path
    }
}

impl Drop for TempDir {
    fn drop(&mut self) {
        if self.active {
            let _ = std::fs::remove_dir_all(&self.path);
        }
    }
}

fn tempdir() -> Result<TempDir, String> {
    let mut path = std::env::temp_dir();
    let suffix = format!("sepia-xtask-{}", std::process::id());
    path.push(suffix);
    std::fs::create_dir_all(&path).map_err(|e| e.to_string())?;
    Ok(TempDir { path, active: true })
}
