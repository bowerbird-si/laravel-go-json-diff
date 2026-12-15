# Diff and rearrangement

Compare JSON documents in Go while preserving key insertion order, matching reordered arrays, excluding paths, computing structural hashes, and replacing matching subtrees.

## Ordered objects and numeric typing

Standard Go maps iterate in random order and marshal alphabetically. `jsondiff.ParseJSON` and `jsondiff.DiffJSON` decode JSON objects into `*jsondiff.Object`, preserving exact key order so `Diff.Rearranged()` aligns updated documents with the original document's key order and emits patch operations deterministically.

Plain Go `map[string]any` values are also accepted by `jsondiff.New` and normalized into `*jsondiff.Object` in sorted key order.

Matching PHP's `json_decode` and strict `===` comparison, `ParseJSON` decodes integer literals (such as `1`) as `int64` and fractional or exponential literals (such as `1.0`) as `float64`. Comparing `1` against `1.0` reports a modification.

## Option flags

Combine `jsondiff.DiffOption` flags with `jsondiff.WithOptions(...)`:

| Flag | PHP equivalent | Behaviour |
| --- | --- | --- |
| `RearrangeArrays` | `JsonDiff::REARRANGE_ARRAYS` | Reorders array elements by a common unique object key or by equal element hash to minimize diffs. |
| `StopOnDiff` | `JsonDiff::STOP_ON_DIFF` | Stops comparison as soon as the first difference is found (`DiffCnt() == 1`). |
| `JSONURIFragmentID` | `JsonDiff::JSON_URI_FRAGMENT_ID` | Formats emitted paths as URI Fragment Identifiers (`#/a+b/c%25d`). |
| `SkipJSONPatch` | `JsonDiff::SKIP_JSON_PATCH` | Skips building the RFC 6902 `*Patch` (`Diff.Patch()` returns `nil`). |
| `SkipJSONMergePatch` | `JsonDiff::SKIP_JSON_MERGE_PATCH` | Skips building the RFC 7396 merge patch payload. |
| `TolerateAssociativeArrays` | `JsonDiff::TOLERATE_ASSOCIATIVE_ARRAYS` | Accepted for flag compatibility; Go already distinguishes maps and `*Object` from `[]any`. |
| `CollectModifiedDiff` | `JsonDiff::COLLECT_MODIFIED_DIFF` | Populates `Diff.ModifiedDiff()` with `[]ModifiedPathDiff{Path, Original, New}`. |
| `SkipTestOps` | `JsonDiff::SKIP_TEST_OPS` | Omits RFC 6902 `test` assertions before `replace` operations in the generated patch. |

Pass `jsondiff.WithSkipPaths("/updated_at", "/meta/etag")` to ignore scalar modifications at specific JSON Pointer paths. When `JSONURIFragmentID` is enabled, provide skip paths in URI fragment form (`#/updated_at`).

## Reading diff outputs

A `*jsondiff.Diff` exposes counts, path lists, partial documents, rearranged output, and generated patches:

- Totals: `DiffCnt()`, `AddedCnt()`, `RemovedCnt()`, `ModifiedCnt()`.
- Paths: `AddedPaths()`, `RemovedPaths()`, `ModifiedPaths()`.
- Partial documents: `Added()`, `Removed()`, `ModifiedOriginal()`, `ModifiedNew()`.
- Leaf records: `ModifiedDiff()` (when `CollectModifiedDiff` is enabled).
- Normalized output: `Rearranged()`, `Patch()`, `MergePatch()`.

```go
diff, err := jsondiff.DiffJSON(origJSON, newJSON,
	jsondiff.WithOptions(jsondiff.RearrangeArrays|jsondiff.CollectModifiedDiff),
	jsondiff.WithSkipPaths("/updated_at"),
)
if err != nil {
	return err
}
for _, change := range diff.ModifiedDiff() {
	fmt.Printf("%s: %v -> %v\n", change.Path, change.Original, change.New)
}
```

## Array rearrangement

When `RearrangeArrays` is set and both sides are arrays:

1. If every item in the original array is an object and the first item has a property whose non-null, non-array value is unique across all items in the original array (and across all items in the updated array), items in the updated array are moved to match the original indices of that key. Nested objects in that key are compared by structural hash.
2. Otherwise, items are matched by full structural hash (`Hasher.XorHash`).
3. Unmatched updated items fill the first available index slots in order.

If an element is removed from the beginning or middle of a rearranged array, `Rearranged()` matches PHP's sparse array serialization (encoding non-sequential indices as a JSON object keyed by index string), while `Patch()` emits the adjusted `remove` indices so applying the patch produces the dense updated array.

## Structural hashing (`Hasher`)

`jsondiff.NewHasher` computes non-cryptographic structural XOR hashes matching `Swaggest\JsonDiff\JsonHash::xorHash` byte-for-byte:

```go
hasher, err := jsondiff.NewHasher(jsondiff.WithOptions(jsondiff.RearrangeArrays))
if err != nil {
	return err
}
digest, err := hasher.XorHash(doc)
```

Do not use `XorHash` for cryptographic hashing, signatures, or security checks; see [Security](security.md#non-cryptographic-hashing).

## Recursive value replacement (`ValueReplacer`)

`jsondiff.NewValueReplacer` walks a document and replaces every node equal to `search` with a deep copy of `replace`, optionally restricted by a linear-time RE2 regex filter (`WithPathFilter` or `WithPathFilterPattern`):

```go
replacer, err := jsondiff.NewValueReplacer(
	map[string]any{"a": "b", "c": "d"},
	map[string]any{"a": "b", "c": "d", "e": "f"},
	jsondiff.WithPathFilterPattern(`.*/data/.*`),
)
if err != nil {
	return err
}
updated, err := replacer.Process(doc)
affected := replacer.AffectedPaths()
```
