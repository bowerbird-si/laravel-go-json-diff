# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

## [0.3.0] - 2026-12-28

Requires `go.laravel.com` v0.7.0 (was v0.4.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.7.0 (was v0.4.0).

### Migration from 0.2

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-json-diff v0.2.0
    go.laravel.com v0.4.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.7.0 github.com/bowerbird-si/laravel-go-json-diff@v0.3.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-json-diff v0.3.0
    go.laravel.com v0.7.0
)
```

No package API changes are needed.

## [0.2.0] - 2026-12-17

Requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Migration from 0.1

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-json-diff v0.1.0
    go.laravel.com v0.3.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.4.0 github.com/bowerbird-si/laravel-go-json-diff@v0.2.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-json-diff v0.2.0
    go.laravel.com v0.4.0
)
```

No package API changes are needed.

## [0.1.0] - 2026-12-15

### Added

- Framework-free, stdlib-only core package `jsondiff` porting `swaggest/json-diff` v3.12.1: unordered JSON diff with key-order preservation (`*Object`) and array rearrangement, RFC 6902 JSON Patch import/export/build/apply (`test`, `add`, `remove`, `replace`, `move`, `copy`), RFC 7396 JSON Merge Patch generation (`MergePatch`, `Diff.MergePatch`) and application (`ApplyMergePatch`), RFC 6901 JSON Pointer (`EscapeSegment`, `BuildPath`, `SplitPath`, `PointerGet`, `PointerAdd`, `PointerRemove`), `Hasher.XorHash`, and `ValueReplacer`.
- Configurable resource limits (`Limits`: `MaxDocumentBytes`, `MaxDepth`, `MaxPatchOps`, `MaxNodes`, `MaxPathLength`, `MaxPatternLength`) with cumulative work-step and output budgets, strict RFC 6901/6902/UTF-8 validation, numeric precision rejection for precision-losing floats, and transactional continue-on-error move rollback.
- Laravel for Go v0.3.0 adapter (`laraveljsondiff`) with `JSON_DIFF_*` environment configuration, request-context helpers, and `PatchRule` / `PointerRule` validation rules.
- Full conformance verification against 148 PHP-generated parity fixtures shared with the Rust port, six fuzz targets with committed seed corpora, threat model, and complete package documentation.
