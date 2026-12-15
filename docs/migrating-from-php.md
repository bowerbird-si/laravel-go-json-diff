# Migrating from PHP

Map `Swaggest\JsonDiff` classes, constants, methods, and exceptions from PHP to idiomatic `jsondiff` and `laraveljsondiff` APIs in Go, and review every deliberate difference.

## Before and after

In PHP (`swaggest/json-diff` v3.12.1):

```php
$diff = new JsonDiff(
    json_decode($originalJson),
    json_decode($newJson),
    JsonDiff::REARRANGE_ARRAYS | JsonDiff::COLLECT_MODIFIED_DIFF,
    ['/updated_at']
);
$patch = $diff->getPatch();
$doc = json_decode($originalJson);
$patch->apply($doc);
```

In Go (`laravel-go-json-diff`):

```go
diff, err := jsondiff.DiffJSON(
	originalJSON,
	newJSON,
	jsondiff.WithOptions(jsondiff.RearrangeArrays|jsondiff.CollectModifiedDiff),
	jsondiff.WithSkipPaths("/updated_at"),
)
if err != nil {
	return err
}
patchedJSON, err := diff.Patch().ApplyJSON(originalJSON)
```

## API mapping

| PHP (`Swaggest\JsonDiff`) | Go (`jsondiff`) |
| --- | --- |
| `new JsonDiff($a, $b, $opts, $skip)` | `jsondiff.New(a, b, jsondiff.WithOptions(opts), jsondiff.WithSkipPaths(skip...))` or `jsondiff.DiffJSON(...)` |
| `JsonDiff::REARRANGE_ARRAYS` | `jsondiff.RearrangeArrays` |
| `JsonDiff::STOP_ON_DIFF` | `jsondiff.StopOnDiff` |
| `JsonDiff::JSON_URI_FRAGMENT_ID` | `jsondiff.JSONURIFragmentID` |
| `JsonDiff::SKIP_JSON_PATCH` | `jsondiff.SkipJSONPatch` |
| `JsonDiff::SKIP_JSON_MERGE_PATCH` | `jsondiff.SkipJSONMergePatch` |
| `JsonDiff::TOLERATE_ASSOCIATIVE_ARRAYS` | `jsondiff.TolerateAssociativeArrays` |
| `JsonDiff::COLLECT_MODIFIED_DIFF` | `jsondiff.CollectModifiedDiff` |
| `JsonDiff::SKIP_TEST_OPS` | `jsondiff.SkipTestOps` |
| `$diff->getDiffCnt()` / `getAddedCnt()` / `getRemovedCnt()` / `getModifiedCnt()` | `diff.DiffCnt()` / `AddedCnt()` / `RemovedCnt()` / `ModifiedCnt()` |
| `$diff->getAdded()` / `getRemoved()` / `getModifiedOriginal()` / `getModifiedNew()` | `diff.Added()` / `Removed()` / `ModifiedOriginal()` / `ModifiedNew()` |
| `$diff->getAddedPaths()` / `getRemovedPaths()` / `getModifiedPaths()` | `diff.AddedPaths()` / `RemovedPaths()` / `ModifiedPaths()` |
| `$diff->getModifiedDiff()` (`ModifiedPathDiff[]`) | `diff.ModifiedDiff()` (`[]ModifiedPathDiff`) |
| `$diff->getRearranged()` | `diff.Rearranged()` |
| `$diff->getPatch()` / `getMergePatch()` | `diff.Patch()` / `diff.MergePatch()` |
| `JsonPatch::import($data)` | `jsondiff.ImportPatch(data)` / `jsondiff.ImportPatchJSON(raw)` |
| `JsonPatch::export($patch)` / `jsonSerialize()` | `patch.Export()` / `patch.MarshalJSON()` |
| `$patch->op(new Add(...))` | `patch.Op(jsondiff.AddOp(path, value))` (`RemoveOp`, `ReplaceOp`, `MoveOp`, `CopyOp`, `TestOp`) |
| `$patch->setFlags(JsonPatch::STRICT_MODE)` | `patch.SetFlags(jsondiff.PatchStrictMode)` |
| `$patch->apply($doc, true)` / `apply($doc, false)` | `patch.Apply(doc)` / `patch.ApplyContinueOnError(doc)` |
| `JsonMergePatch::apply($doc, $patch)` | `jsondiff.ApplyMergePatch(doc, patch)` / `jsondiff.ApplyMergePatchJSON(...)` |
| `JsonPointer::escapeSegment` / `buildPath` / `splitPath` | `jsondiff.EscapeSegment` / `BuildPath` / `SplitPath` |
| `JsonPointer::get` / `getByPointer` / `add` / `remove` | `jsondiff.PointerGet` / `PointerGetByPath` / `PointerAdd` / `PointerRemove` |
| `(new JsonHash($opts))->xorHash($data, $path)` | `hasher.XorHash(data, path)` |
| `(new JsonValueReplace($s, $r, $re))->process($data)` | `replacer.Process(data)` and `replacer.AffectedPaths()` |

## Deliberate differences from PHP

1. **No arbitrary PHP class property reflection (`pointer.php_objects`)**: PHP's `JsonPointer` reads and writes dynamic properties on arbitrary PHP objects using `__get`/`__set`/`__isset`/`__unset`. Go does not have PHP magic object properties; `jsondiff` operates on JSON values (`*Object`, `map[string]any`, `[]any`, and JSON scalars). Marshal Go structs to JSON and parse with `ParseJSON` before running pointer or patch operations.
2. **Associative arrays vs objects (`diff.option.tolerate_associative_arrays`, `patch.flags.tolerate_associative_arrays`)**: PHP uses one `array` type for both lists and maps. Go separates `[]any` from `map[string]any` and `*Object`, so `jsondiff.TolerateAssociativeArrays` is accepted as a no-op during diffing, while `jsondiff.PatchTolerateAssociativeArrays` (and `PointerTolerateAssociativeArrays`) allows adding non-numeric string keys to a non-empty array by converting the array into an ordered `*Object`.
3. **Immutable inputs and transactional continue-on-error**: PHP mutates `$doc` by reference in `JsonPatch::apply`, `JsonMergePatch::apply`, `JsonPointer::add`, and `JsonPointer::remove`, and a failed `move` destination in `apply($doc, false)` leaves the source deleted. Go returns a new value without mutating caller inputs and rolls back failed `move` operations in place (preserving exact object key order on every failure, including resource-limit errors) in `ApplyContinueOnError`.
4. **RFC 6902 `test`, numeric precision, strict pointer escapes, and duplicate patch keys**: RFC 6902 `test` enforces type-aware equality (`{}` != `[]`) with mathematical numeric equality (`1 == 1.0`), and JSON parsing rejects raw invalid UTF-8 bytes and numeric tokens that lose precision in `int64`/`float64` (such as `9007199254740993.0` or `1.00000000000000001`). `ImportPatchJSON` rejects duplicate member keys on patch operation objects. `SplitPath` strictly rejects invalid UTF-8, invalid `~` escapes, and malformed `%XX` escapes in URI fragments.
5. **RFC 7396 merge patch semantics**: `ApplyMergePatch` follows RFC 7396 Section 2 when applying an empty or null-only object patch to a non-object target (returning `{}`), `Diff.MergePatch()` emits RFC 7396 whole-array replacements on array edits/appends (`[1] -> [1,2]` emits `[1,2]` instead of PHP's `{"1":2}`), and standalone `MergePatch(orig, updated, opts...)` additionally preserves numeric object keys, returns unchanged non-object targets directly, and supports `WithSkipPaths`.
6. **RE2 patterns without PCRE delimiters and per-call `AffectedPaths`**: `ValueReplacer` uses Go's linear-time RE2 `regexp` package (`WithPathFilter` / `WithPathFilterPattern`) instead of PHP's `preg_match`. Pass plain RE2 expressions such as `".*/data/.*"`, not PCRE-delimited strings such as `"~.*/data/.*~"`. `ValueReplacer.Process` resets `AffectedPaths()` on each call rather than accumulating across calls.
7. **Bounded execution**: Every entry point enforces configurable `Limits` (`MaxDocumentBytes`, `MaxDepth`, `MaxPatchOps`, `MaxNodes`, `MaxPathLength`, `MaxPatternLength`, plus derived work-step limits) and rejects `NaN`/`±Inf` floats and trailing JSON tokens.

## Migration traps

- **Use `ParseJSON` / `DiffJSON` when key order or `1` vs `1.0` matters**: Go's `encoding/json.Unmarshal` into `any` discards object key order and decodes every number as `float64`. Use `jsondiff.ParseJSON` or `jsondiff.DiffJSON` to preserve key insertion order (`*Object`) and PHP's `int64` vs `float64` distinction.
- **Check error sentinels with `errors.Is` and structs with `errors.As`**: Match `ErrTestFailed` / `*TestFailedError`, `*PathError`, `*MissingFieldError`, `*InvalidFieldTypeError`, and `*UnknownOperationError` rather than parsing exception strings.
