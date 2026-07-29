//! `crap` — CLI entry point.

use std::path::PathBuf;
use std::process::ExitCode;

use clap::{Parser, Subcommand};

use sepia_crap::cc::{scan_dir, scan_files, CcScan};
use sepia_crap::lcov;
use sepia_crap::report::{self, CrapRow};
use sepia_crap::Result;

#[derive(Debug, Parser)]
#[command(name = "crap", about = "CRAP analysis for the Sepia workspace", version)]
struct Cli {
    #[command(subcommand)]
    cmd: Cmd,
}

#[derive(Debug, Subcommand)]
enum Cmd {
    /// Scan a directory for Rust files and emit per-function CC as JSON.
    Scan {
        #[arg(long)]
        src: PathBuf,
        #[arg(long)]
        out: PathBuf,
    },
    /// Join a CC scan JSON with an LCOV coverage profile and emit reports.
    Report {
        #[arg(long)]
        cc: PathBuf,
        #[arg(long)]
        cov: PathBuf,
        #[arg(long)]
        md: PathBuf,
        #[arg(long)]
        csv: PathBuf,
        #[arg(long, default_value_t = 60.0)]
        max: f64,
        #[arg(long, default_value_t = false)]
        fail_on_critical: bool,
    },
    /// Convenience: scan a directory and produce reports in one shot.
    Ci {
        #[arg(long)]
        src: PathBuf,
        #[arg(long)]
        cov: PathBuf,
        #[arg(long)]
        md: PathBuf,
        #[arg(long)]
        csv: PathBuf,
        #[arg(long, default_value_t = 60.0)]
        max: f64,
        #[arg(long, default_value_t = true)]
        fail_on_critical: bool,
    },
}

fn run() -> Result<bool> {
    let cli = Cli::parse();
    match cli.cmd {
        Cmd::Scan { src, out } => {
            let scan = scan_dir(&src)?;
            write_json(&scan, &out)?;
            eprintln!(
                "scanned {}: {} function entries (root: {})",
                src.display(),
                scan.entries.len(),
                scan.root
            );
            Ok(true)
        }
        Cmd::Report {
            cc,
            cov,
            md,
            csv,
            max,
            fail_on_critical,
        } => {
            let scan = read_json(&cc)?;
            let cov = lcov::parse(&cov)?;
            run_report(&scan, &cov, &md, &csv, max, fail_on_critical)
        }
        Cmd::Ci {
            src,
            cov,
            md,
            csv,
            max,
            fail_on_critical,
        } => {
            let scan = scan_dir(&src)?;
            let cov = lcov::parse(&cov)?;
            run_report(&scan, &cov, &md, &csv, max, fail_on_critical)
        }
    }
}

fn run_report(
    scan: &CcScan,
    cov: &lcov::CoverageReport,
    md: &std::path::Path,
    csv: &std::path::Path,
    max: f64,
    fail_on_critical: bool,
) -> Result<bool> {
    let rows: Vec<CrapRow> = report::join(scan, cov);
    report::write_csv(&rows, csv)?;
    report::write_markdown(&rows, md, max)?;
    let critical = report::count_critical(&rows);
    let attention = rows
        .iter()
        .filter(|r| matches!(r.severity, report::Severity::Attention))
        .count();
    let acceptable = rows
        .iter()
        .filter(|r| matches!(r.severity, report::Severity::Acceptable))
        .count();
    eprintln!(
        "CRAP report: {} functions (critical={}, attention={}, acceptable={}) -> {}, {}",
        rows.len(),
        critical,
        attention,
        acceptable,
        md.display(),
        csv.display()
    );
    if fail_on_critical && critical > 0 {
        eprintln!("failing: {} critical function(s) detected", critical);
        Ok(false)
    } else {
        Ok(true)
    }
}

fn write_json(scan: &CcScan, out: &std::path::Path) -> Result<()> {
    let json = serde_json::to_string_pretty(scan).map_err(|e| {
        sepia_crap::CrapError::Report(format!("json serialize: {e}"))
    })?;
    if let Some(parent) = out.parent() {
        std::fs::create_dir_all(parent)?;
    }
    std::fs::write(out, json)?;
    Ok(())
}

fn read_json(path: &std::path::Path) -> Result<CcScan> {
    let text = std::fs::read_to_string(path)?;
    let scan: CcScan = serde_json::from_str(&text)
        .map_err(|e| sepia_crap::CrapError::Report(format!("json parse: {e}")))?;
    Ok(scan)
}

fn main() -> ExitCode {
    match run() {
        Ok(true) => ExitCode::SUCCESS,
        Ok(false) => ExitCode::from(1),
        Err(e) => {
            eprintln!("error: {e}");
            ExitCode::from(2)
        }
    }
}

#[allow(dead_code)]
fn _keep_files_used(scan: &[CcEntry], _: &[PathBuf]) {
    let _ = scan_files;
}
