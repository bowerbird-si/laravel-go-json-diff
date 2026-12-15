# Threat Model: laravel-go-json-diff

`laravel-go-json-diff` is a security-sensitive package (`security_sensitive = true`) because applications pass untrusted JSON documents, RFC 6902 JSON Patches, RFC 7396 JSON Merge Patches, RFC 6901 JSON Pointers, and replacement filters directly into the parser, differ, patcher, and Laravel validation rules.

## Assets and Security Objectives

1. **Process availability (stack, CPU, and memory)**: hostile JSON documents, deeply nested structures, huge patch arrays, repeated RFC 6902 `copy` amplification payloads, huge sparse array indices, or adversarial regex filters must not trigger stack overflows, panics, OOM crashes, or catastrophic regex backtracking.
2. **Atomicity and caller isolation**: failed RFC 6902 `Patch.Apply` calls must never partially mutate the caller's input document, and successful calls must never alias mutable slices or objects between the input, the patch, and the output.
3. **Fail-closed validation**: malformed JSON, trailing tokens, malformed JSON Pointers, leading-zero array indices, invalid patch operations, failed `test` assertions, non-JSON float values (`NaN`/`Inf`), and invalid resource limit configurations must return typed errors rather than panicking or silently accepting invalid input.
4. **Error sanitization in HTTP responses**: the Laravel adapter validation rules must report concise, user-safe validation messages without leaking internal document contents, stack traces, or host paths.
5. **Non-cryptographic hashing boundary**: `Hasher.XorHash` (ported from `Swaggest\JsonDiff\JsonHash::xorHash`) uses MD5 and bytewise XOR purely for structural array rearrangement parity and is explicitly documented as non-cryptographic.

## Trust Boundaries

| Boundary | Input | Trust Level | Mitigations |
| --- | --- | --- | --- |
| Raw JSON documents & patches | HTTP request bodies, webhooks, API payloads | Untrusted | Byte cap before decoding (`MaxDocumentBytes`), streaming token depth check (`MaxDepth`), total node cap (`MaxNodes`), strict trailing-token rejection |
| Go value trees (`map[string]any`, `[]any`, `*Object`) | Application / decoded Go structures | Untrusted or semi-trusted | Bounded deep normalization (`MaxDepth`, `MaxNodes`, `MaxDocumentBytes`), catches cyclic Go graphs via `MaxDepth`, rejects `NaN`/`±Inf` and unsupported Go types |
| RFC 6902 JSON Patch | HTTP `PATCH` payloads (`application/json-patch+json`) | Untrusted | Operation count cap (`MaxPatchOps`), shared cumulative node & byte budget across all ops (stops `copy` bombs), strict op/field/type validation, immutable caller input |
| RFC 7396 JSON Merge Patch | HTTP `PATCH` payloads (`application/merge-patch+json`) | Untrusted | Input byte cap (`MaxDocumentBytes`), depth cap (`MaxDepth`), cumulative output node & byte budget (`MaxNodes`, `MaxDocumentBytes`), immutable caller input |
| RFC 6901 JSON Pointer | Path strings in patches, skip-paths, and pointer APIs | Untrusted | Pointer byte length cap (`MaxPathLength`), segment depth cap (`MaxDepth`), strict leading `/` or `#` check, strict RFC 6901 array-index parsing (no leading zeros), O(1) sparse fallback on large recursive indices |
| Regex path filter (`ValueReplacer`) | Caller-supplied filter patterns | Untrusted or semi-trusted | Pattern byte length cap (`MaxPatternLength`), linear-time Go RE2 engine (`regexp`) with zero catastrophic backtracking |
| Laravel adapter (`laraveljsondiff`) | Config, env vars, HTTP form requests | Untrusted (requests) / semi-trusted (env) | Fail-closed `Config.Validate()`, strict `app.Env()` parsing, redacted `Config.String()`, sanitized validation rule error messages |

## Threat Analysis

### T1. Stack Exhaustion via Deeply Nested JSON or Cyclic Go Values

- **Attack**: A payload contains 50,000 nested `[` or `{` delimiters, or a Go caller passes a self-referential `map[string]any` / `[]any`, or a JSON Pointer contains thousands of `/a/a/a/...` segments.
- **Control**:
  - `ParseJSON` decodes via `encoding/json.Decoder` token-by-token and enforces `Limits.MaxDepth` (default `64`) on every `{` and `[` before descending.
  - `normalizeValue`, `Diff.process`, `pointerAddInPlace`, `pointerRemoveInPlace`, `applyMergePatchInPlace`, `Hasher.xorHashNormalized`, and `ValueReplacer.processNode` all enforce `Limits.MaxDepth`, returning `ErrMaxDepthExceeded`.
  - `SplitPath` caps segment count at `Limits.MaxDepth` and byte length at `Limits.MaxPathLength` (default `4096`).

### T2. Memory Exhaustion via RFC 6902 Copy Bombs (Exponential Amplification)

- **Attack**: A 25-operation JSON Patch adds a 4 KiB string at `/a` and repeatedly copies the entire document onto a new key (`{"op":"copy","from":"","path":"/k1"}`, `{"op":"copy","from":"","path":"/k2"}`, ...), doubling document memory on each operation (`2^25 * 4 KiB` > 128 GiB).
- **Control**:
  - `Limits.MaxPatchOps` (default `10,000`) bounds total operations on import, generation, and application.
  - `Patch.Apply` and `Patch.ApplyContinueOnError` track a single shared `budget` across all operations. Every `add`, `copy`, and `replace` deep-clones through that budget, charging both `Limits.MaxNodes` (default `100,000`) and `Limits.MaxDocumentBytes` (default `16 MiB`).
  - Resource limit errors (`ErrMaxNodesExceeded`, `ErrDocumentTooLarge`, `ErrMaxDepthExceeded`, `ErrMaxPatchOpsExceeded`, `ErrPathTooLong`) abort immediately even in `ApplyContinueOnError`.

### T3. Sparse Array Allocation OOM via Huge Numeric Indices

- **Attack**: A pointer path like `/0/999999999` under `PointerRecursiveKeyCreation` attempts to force allocation of a billion-element slice.
- **Control**:
  - Without `PointerRecursiveKeyCreation`, indices greater than `len(arr)` return `ErrIndexOutOfBounds` and negative indices return `ErrNegativeIndex`.
  - With `PointerRecursiveKeyCreation`, an index beyond `len(arr)` converts the dense slice into a sparse `*Object` keyed by the decimal index string in `O(len(arr))` memory (matching PHP's sparse array `json_encode` output) rather than allocating an oversized slice.
  - Array index parsing uses `strconv.Atoi` with strict RFC 6901 digit validation (`"0"` or `[1-9][0-9]*`), preventing 32-bit integer overflows on `GOARCH=386`.

### T4. Partial Mutation and Shared-Reference Corruption

- **Attack**: A patch fails on operation 5 (for example, a `test` assertion fails or a path does not exist) after operations 1–4 mutated the document; or a `copy` operation aliases a nested object so later edits mutate both paths.
- **Control**:
  - `Patch.Apply`, `ApplyMergePatch`, `PointerAdd`, `PointerRemove`, and `ValueReplacer.Process` operate on normalized deep copies and return the resulting value, never mutating caller-owned maps, slices, or `*Object` values.
  - `OpCopy` deep-copies the source subtree under the operation budget so subsequent mutations to `path` cannot affect `from`.

### T5. Regular Expression Denial of Service (ReDoS) in `ValueReplacer`

- **Attack**: A hostile regex pattern such as `(a+)+$` or an oversized multi-megabyte regex is passed to `WithPathFilterPattern`.
- **Control**:
  - Pattern byte length is bounded by `Limits.MaxPatternLength` (default `4096`), returning `ErrPatternTooLong`.
  - Go's standard `regexp` package implements RE2, which guarantees linear `O(n)` matching time with no catastrophic backtracking.

### T6. Type Confusion and Leading-Zero Array Indexing

- **Attack**: Using `/01` or `/1e0` to bypass access checks or target array element `1`, or passing `NaN`/`Inf` floats or non-string `op`/`path`/`from` fields in JSON Patch objects.
- **Control**:
  - Array indexing strictly enforces RFC 6901 (`"0"` or `[1-9][0-9]*`), rejecting `"00"`, `"01"`, `"+1"`, `" 1 "`, and `"1e0"`.
  - `ImportPatch` and `ImportPatchJSON` validate required fields and exact JSON types (`MissingFieldError`, `InvalidFieldTypeError`, `UnknownOperationError`).
  - `NaN` and `±Inf` floats are rejected with `ErrInvalidValue`.

### T7. Non-Cryptographic `Hasher` Misuse

- **Risk**: Callers mistaking `Hasher.XorHash` (which uses MD5 + bytewise XOR for PHP `JsonHash` parity) for a cryptographic digest or integrity MAC.
- **Control**:
  - `Hasher` documentation and `docs/security.md` explicitly state that `XorHash` is non-cryptographic and must only be used for structural comparison and array rearrangement.

## Fuzz Targets

The Go fuzz targets in `fuzz_test.go` ship with committed seed corpora under `testdata/fuzz/`:

1. `FuzzParseJSON`: arbitrary JSON byte inputs, checking bounded parsing and round-trip marshaling without panics.
2. `FuzzSplitPath`: arbitrary JSON Pointer strings (both JSON String and URI Fragment forms), checking strict escape validation and `BuildPath` round-trips.
3. `FuzzPatchApply`: arbitrary `(documentJSON, patchJSON)` pairs under strict limits, checking import, `ApplyJSON`, caller isolation, and `ApplyContinueOnError`.
4. `FuzzMergePatchApply`: arbitrary `(documentJSON, mergePatchJSON)` pairs under strict limits.
5. `FuzzDiffJSON`: arbitrary `(originalJSON, updatedJSON, flags)` triples under strict limits across all `DiffOption` combinations.
6. `FuzzValueReplace`: arbitrary `(documentJSON, pattern, replacement)` inputs exercising untrusted RE2 pattern compilation, length bounds, and bounded replacement output.

## Residual Risks and Application Responsibilities

- Applications accepting HTTP `PATCH` payloads should still enforce HTTP request body size limits (`http.MaxBytesReader`) at the transport layer before buffering request bodies in memory.
- Applications exposing RFC 6902 or RFC 7396 patching on domain models must authorize decoded segments for both `op.Path` and `op.From` (preventing `copy` reads and `move` deletes of protected fields such as `/role`, `/permissions`, `/id`, or `""`) before applying the patch.
- Do not use `Hasher.XorHash` for cryptographic hashing, signatures, or security-sensitive deduplication.
- Report vulnerabilities privately following [SECURITY.md](../SECURITY.md).
