# Sepia Rust

Rust implementation of the local Sepia DFIR pipeline. It preserves the Go
project's core operational invariants: case bundles are read-only, workspaces
are separate, artifact inventory is deterministic, and durable output uses
atomic writes with SHA-256 receipts.

## Available vertical slice

```text
sepia validate --bundle CASE.tar.zst --json
sepia inventory --bundle CASE.tar.zst --json
sepia analyze --bundle CASE.tar.zst --workspace OUTPUT_DIRECTORY --json
sepia analyze-operation --manifest OPS.json --workspace OUTPUT_DIRECTORY --json
sepia status --workspace OUTPUT_DIRECTORY/SEPIA_WORKSPACE_<operation-id> --json
sepia search --workspace OUTPUT_DIRECTORY/SEPIA_WORKSPACE_<op> --query ssh
sepia-gui        # Slint window (Analyze / Browse / Search)
```

`analyze` validates the archive, routes and parses supported text artifacts
(syslog-style auth, cron, shell history, generic text), normalizes and sorts
events, runs deterministic rules, derives episodes through time-based
correlation, projects them into insights, and writes JSONL/JSON/CSV/HTML
exports. Unsupported and binary artifacts remain explicitly unparsed rather
than being silently interpreted.

## Development

```text
cargo xtask check                 # cargo fmt --check + cargo clippy -D warnings
cargo xtask test                  # cargo test --workspace
cargo xtask build --release       # cargo build --release -p sepia-cli
cargo xtask sample-bundle --out /tmp/sample.tar.zst
cargo xtask e2e --bundle /tmp/sample.tar.zst --workspace /tmp/ws
```

The Rust toolchain needs native build tools because `zstd` is linked into the
binary. On Windows GNU, install MinGW's `dlltool.exe`; on Windows MSVC, install
the Visual C++ Build Tools and use the MSVC Rust toolchain.

`xtask e2e` writes a synthetic `.tar.zst` bundle if none is provided, runs the
full analyze pipeline against it, and checks that the workspace contains events,
episodes, and exports.

## Release workflow

Tag-driven; see [RELEASE.md](RELEASE.md). The `.github/workflows/ci.yml`
job matrix runs fmt + clippy + test on Linux & Windows, enforces 100% line
coverage through `cargo-llvm-cov`, and runs the full E2E sample through the
pipeline. `.github/workflows/release.yml` cross-compiles the `sepia` CLI for
Linux, Windows, and macOS on a `v*` tag and publishes the artifacts.
