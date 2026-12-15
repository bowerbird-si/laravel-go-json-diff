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

- **Copy-bomb, output, and work budgets:** `Patch.Apply`, `Patch.ApplyContinueOnError`, `ApplyMergePatch`, `ValueReplacer.Process`, `Hasher.XorHash`, `Diff`, and `MarshalJSONWithLimits` enforce shared node, byte, path, and work-step budgets. Repeated `copy` operations, wide-container shifts, and oversized serialized outputs abort with `ErrMaxNodesExceeded`, `ErrDocumentTooLarge`, or `ErrWorkLimitExceeded`, even in continue-on-error mode.
- **Combined depth enforcement:** `Patch` insertions (`add`, `replace`, `copy`, `move`) and `PointerAdd` check destination path depth plus inserted subtree height against `MaxDepth`.
- **Atomicity and transactional continue-on-error:** `Patch.Apply`, `ApplyMergePatch`, `PointerAdd`, `PointerRemove`, and `ValueReplacer.Process` never mutate caller-owned inputs, and `ApplyContinueOnError` restores the exact pre-move document and object key order whenever a `move` destination fails (including on resource-limit errors).
- **Strict RFC 6901 / RFC 6902 / UTF-8 validation:** `ParseJSON` and `ImportPatchJSON` reject raw invalid UTF-8 bytes and numeric tokens whose decimal precision exceeds exact `int64` / IEEE-754 `float64` round-trip precision. `ImportPatchJSON` rejects duplicate member keys on patch operation objects and stops parsing immediately above `MaxPatchOps`. `SplitPath` rejects invalid UTF-8, invalid tilde escapes, and malformed `%XX` escapes in URI fragments, and segment-based pointer APIs enforce `MaxPathLength` on RFC 6901 escaped byte length. RFC 6902 `test` enforces type-aware equality (`{}` != `[]`) with exact numeric comparison across supported `int64`/`float64` values (`1` == `1.0`).
- **O(1) sparse array fallback:** Under `PointerRecursiveKeyCreation`, large numeric indices beyond array length fall back to a sparse `*Object` rather than allocating an oversized slice.
- **Linear-time regexes:** `ValueReplacer` uses Go's RE2 `regexp` engine with `MaxPatternLength`, preventing catastrophic backtracking.
- **Sanitized Laravel validation errors:** `laraveljsondiff.PatchRule()` and `PointerRule()` return generic validation templates (`:attribute must be a valid ...`) without exposing internal document contents.

## Non-cryptographic hashing

`Hasher.XorHash` reproduces `Swaggest\JsonDiff\JsonHash::xorHash` using MD5 and bytewise XOR solely for structural comparison and array rearrangement parity. It is not collision-resistant and must never be used for cryptographic integrity, authentication, caching keys across trust boundaries, or security-sensitive deduplication.

## Application responsibilities

- **Cap HTTP request bodies at the transport layer** (for example with `http.MaxBytesReader`) before reading raw patch payloads into memory.
- **Authorize BOTH `op.Path` and `op.From` on decoded segments** before calling `Patch.Apply` or `ApplyPatchJSON`. RFC 6902 `copy` can read outside your destination prefix (`from: "/secrets"` or `from: ""`) and `move` can delete protected sources (`from: "/role"`); decode every pointer with `SplitPath` and check operation-specific read, write, and delete permissions as shown in [Cookbook Recipe 1](cookbook.md#recipe-1-authorized-rfc-6902-json-patch-http-endpoint).
- **Tighten limits for public endpoints**: lower `MaxPatchOps`, `MaxDocumentBytes`, and `MaxDepth` (or chain `PatchRule().MaxOps(50)`) to fit your endpoint's expected payload size.

## Reporting vulnerabilities

Report security issues privately using the process in [SECURITY.md](../SECURITY.md).
