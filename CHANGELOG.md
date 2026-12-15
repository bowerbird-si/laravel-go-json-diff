# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

## [0.1.0] - 2026-12-15

### Added

- Framework-free, stdlib-only core package `jsondiff` porting `swaggest/json-diff` v3.12.1: unordered JSON diff with key-order preservation (`*Object`) and array rearrangement, RFC 6902 JSON Patch import/export/build/apply (`test`, `add`, `remove`, `replace`, `move`, `copy`), RFC 7396 JSON Merge Patch generation (`MergePatch`, `Diff.MergePatch`) and application (`ApplyMergePatch`), RFC 6901 JSON Pointer (`EscapeSegment`, `BuildPath`, `SplitPath`, `PointerGet`, `PointerAdd`, `PointerRemove`), `Hasher.XorHash`, and `ValueReplacer`.
- Configurable resource limits (`Limits`: `MaxDocumentBytes`, `MaxDepth`, `MaxPatchOps`, `MaxNodes`, `MaxPathLength`, `MaxPatternLength`) with cumulative work-step and output budgets, strict RFC 6901/6902/UTF-8 validation, numeric precision rejection for precision-losing floats, and transactional continue-on-error move rollback.
- Laravel for Go v0.3.0 adapter (`laraveljsondiff`) with `JSON_DIFF_*` environment configuration, request-context helpers, and `PatchRule` / `PointerRule` validation rules.
- Full conformance verification against 148 PHP-generated parity fixtures shared with the Rust port, six fuzz targets with committed seed corpora, threat model, and complete package documentation.
