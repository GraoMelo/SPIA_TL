# Release procedure

This document describes how to publish a new release of the Sépia CLI.

## Pre-release checklist

1. Verify CI is green on `main`
2. Run the full local workflow:
   ```bash
   cargo xtask check
   cargo xtask test
   cargo xtask e2e
   ```
3. Decide whether to bump the version in `Cargo.toml` (`[workspace.package]`)
4. Write a short release note describing the changes

## Creating a tag and triggering the release workflow

```bash
git tag -a v0.1.0 -m "Release 0.1.0"
git push origin v0.1.0
```

The `Release` GitHub Actions workflow picks up any tag matching `v*` and:

- Builds the `sepia` CLI on Linux (gnu), Windows (msvc), and macOS (x86_64-darwin)
- Generates a synthetic `sample.tar.zst` for downstream testing
- Bundles binaries and the sample into per-target archives
- Attaches everything to the GitHub release

## Manual artifact production (off-CI)

When the CI is unavailable, run the same steps on a host with the matching
toolchain installed:

```bash
cargo xtask build --release
cargo xtask sample-bundle --out dist/sample.tar.zst
# compute the SHA-256 of every artifact
sha256sum target/release/sepia dist/sample.tar.zst > sha256.txt
```

## Reproducibility guarantees

- The operation ID is the 16-character hex prefix of `sha256(bundle_bytes)`
- All workspace artifacts are written atomically through `sepia-fsutil`
- Exports (JSONL/JSON/CSV/HTML) are deterministic by construction
- `cargo xtask e2e` should produce byte-identical results across runs with the
  same input bundle

## Versioning

Sépia uses SemVer 2.0. The 0.1.x series is pre-1.0 — minor API breaks may
happen between releases within the same minor version.
