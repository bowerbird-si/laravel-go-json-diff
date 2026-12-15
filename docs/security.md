# Security

Trust boundaries, default resource limits, non-cryptographic hashing caveats, and application responsibilities when processing untrusted JSON documents and patches.

## Threat model and boundaries

`laravel-go-json-diff` is marked `security_sensitive = true`. All entry points assume that JSON documents, RFC 6902 patches, RFC 7396 merge patches, JSON Pointers, and regex filters may come from untrusted callers. The full maintainer threat model lives in [design/threat-model.md](../design/threat-model.md).

### Enforced limits

Every entry point enforces `jsondiff.Limits` fail-closed (zero or negative values return `ErrInvalidConfig`):

| Field | Environment variable | Default | Protects against |
| --- | --- | --- | --- |
| `MaxDocumentBytes` | `JSON_DIFF_MAX_DOCUMENT_BYTES` | `16 MiB` | Oversized JSON payloads and cumulative copied byte growth |
| `MaxDepth` | `JSON_DIFF_MAX_DEPTH` | `64` | Stack overflow from deep JSON nesting, deep pointers, or cyclic Go maps/slices |
| `MaxPatchOps` | `JSON_DIFF_MAX_PATCH_OPS` | `10,000` | Excessive CPU/memory from huge RFC 6902 patch arrays |
| `MaxNodes` | `JSON_DIFF_MAX_NODES` | `100,000` | Exponential memory blowup via repeated RFC 6902 `copy` operations |
| `MaxPathLength` | `JSON_DIFF_MAX_PATH_LENGTH` | `4,096` | Oversized JSON Pointer and skip-path strings |
| `MaxPatternLength` | `JSON_DIFF_MAX_PATTERN_LENGTH` | `4,096` | Oversized regex patterns passed to `ValueReplacer` |

### Key controls

- **Copy-bomb prevention:** `Patch.Apply` and `Patch.ApplyContinueOnError` maintain a shared cumulative node and byte budget across all operations. Repeated `copy` operations abort immediately with `ErrMaxNodesExceeded` or `ErrDocumentTooLarge` before unbounded allocation occurs, even in continue-on-error mode.
- **Atomicity and isolation:** `Patch.Apply`, `ApplyMergePatch`, `PointerAdd`, `PointerRemove`, and `ValueReplacer.Process` operate on normalized deep copies and never mutate caller-owned inputs.
- **O(1) sparse array fallback:** Under `PointerRecursiveKeyCreation`, large numeric indices beyond array length fall back to a sparse `*Object` rather than allocating an oversized slice.
- **Linear-time regexes:** `ValueReplacer` uses Go's RE2 `regexp` engine with `MaxPatternLength`, preventing catastrophic backtracking.
- **Sanitized Laravel validation errors:** `laraveljsondiff.PatchRule()` and `PointerRule()` return generic validation templates (`:attribute must be a valid ...`) without exposing internal document contents.

## Non-cryptographic hashing

`Hasher.XorHash` reproduces `Swaggest\JsonDiff\JsonHash::xorHash` using MD5 and bytewise XOR solely for structural comparison and array rearrangement parity. It is not collision-resistant and must never be used for cryptographic integrity, authentication, caching keys across trust boundaries, or security-sensitive deduplication.

## Application responsibilities

- **Cap HTTP request bodies at the transport layer** (for example with `http.MaxBytesReader`) before reading raw patch payloads into memory.
- **Authorize patch paths explicitly** before calling `Patch.Apply` or `ApplyPatchJSON`. RFC 6902 allows patching any path in a document, including privileged fields like `/role`, `/permissions`, or `/id`; inspect `patch.Operations()` against an explicit path allowlist as shown in [Cookbook Recipe 1](cookbook.md#recipe-1-authorized-rfc-6902-json-patch-http-endpoint).
- **Tighten limits for public endpoints**: lower `MaxPatchOps`, `MaxDocumentBytes`, and `MaxDepth` (or chain `PatchRule().MaxOps(50)`) to fit your endpoint's expected payload size.

## Reporting vulnerabilities

Report security issues privately using the process in [SECURITY.md](../SECURITY.md).
