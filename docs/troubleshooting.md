# Troubleshooting

Diagnose common sentinel errors, numeric type mismatches, JSON Pointer syntax rejections, and resource limit errors when using `jsondiff` or `laraveljsondiff`.

## `1` and `1.0` report a modification

- **Symptom:** `DiffJSON([]byte("{\"n\":1}"), []byte("{\"n\":1.0}"))` reports `DiffCnt() == 1`.
- **Cause:** To match PHP's `json_decode` and strict `===` comparison in `swaggest/json-diff`, `ParseJSON` decodes integer literals without a fraction or exponent as `int64` and fractional literals as `float64`.
- **Fix:** Normalize numbers to a consistent JSON representation before diffing, or unmarshal both inputs into `map[string]any` with standard `encoding/json` (where all numbers become `float64`) if integer/float distinction is not desired.

## `ErrInvalidPointer` or `ErrKeyNotFound` on array index `"/01"`

- **Symptom:** A patch or pointer targeting `"/items/01"` fails with `ErrInvalidArrayIndex` or `ErrKeyNotFound`.
- **Cause:** RFC 6901 array indices allow only `"0"` or digits without leading zeros (`[1-9][0-9]*`).
- **Fix:** Use `"/items/1"` without leading zeros.

## `ErrInvalidArrayIndex` when adding a string key to `[]`

- **Symptom:** Applying `{"op":"add","path":"/foo","value":1}` to `[]` fails with `ErrInvalidArrayIndex`.
- **Cause:** `PatchStrictMode` (or `PointerStrictMode`) is enabled, which disallows PHP's empty-array-to-object coercion.
- **Fix:** Ensure the target document is a JSON object `{}` rather than an empty array `[]`, or disable `StrictMode` when PHP compatibility on `[]` is required.

## `ErrMaxDepthExceeded`, `ErrDocumentTooLarge`, `ErrMaxPatchOpsExceeded`, or `ErrMaxNodesExceeded`

- **Symptom:** Valid large or deeply nested internal documents fail with one of the resource-limit sentinels.
- **Cause:** `DefaultLimits()` caps inputs at 16 MiB, depth 64, 10,000 patch operations, and 100,000 materialized nodes to protect against untrusted payloads and `copy` amplification bombs.
- **Fix:** Raise the specific limit explicitly via `jsondiff.WithLimits` / `jsondiff.WithPatchLimits` or the `JSON_DIFF_MAX_*` environment variables only for trusted workloads. Every limit field must remain strictly positive or `ErrInvalidConfig` is returned.

## `ErrTestFailed` during `Patch.Apply`

- **Symptom:** `patch.Apply(doc)` returns an error matching `errors.Is(err, jsondiff.ErrTestFailed)`.
- **Cause:** An RFC 6902 `"test"` operation found a different value at `Path` than expected. Your original `doc` was not modified.
- **Fix:** Use `errors.As(err, &testErr)` (`*jsondiff.TestFailedError`) to inspect `testErr.Operation.Path`, `testErr.OpIndex`, and `testErr.ActualValue`, or generate patches with `jsondiff.SkipTestOps` when optimistic concurrency checks are not needed.

## `PointerRule` rejects `"#/a/b"`

- **Symptom:** Form validation using `laraveljsondiff.PointerRule()` returns HTTP 422 for `"#/a/b"`.
- **Cause:** By default `PointerRule()` accepts only RFC 6901 JSON String Representation (`"/a/b"`).
- **Fix:** Chain `.AllowURIFragment(true)` on `laraveljsondiff.PointerRule()` when URI Fragment Identifier pointers are intended.

## `ValueReplacer` does not match `"~.*/data/.*~"`

- **Symptom:** A regex copied from PHP `JsonValueReplace` matches zero paths.
- **Cause:** Go's `regexp` package (RE2) treats leading and trailing `~` characters as literal tildes rather than PCRE delimiters.
- **Fix:** Remove the PHP delimiters and pass `".*/data/.*"`.
