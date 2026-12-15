# Patch, merge patch, and pointer

Import, build, validate, and apply RFC 6902 JSON Patches, RFC 7396 JSON Merge Patches, and RFC 6901 JSON Pointers without mutating caller inputs.

## RFC 6902 JSON Patch

### Importing and building patches

Use `jsondiff.ImportPatchJSON` for raw JSON patch payloads or `jsondiff.ImportPatch` for decoded values. Both validate required fields (`op`, `path`, `value`, `from`), field types, operation names, and `Limits.MaxPatchOps`:

```go
patch, err := jsondiff.ImportPatchJSON([]byte(`[
	{"op":"test","path":"/status","value":"draft"},
	{"op":"replace","path":"/status","value":"published"},
	{"op":"add","path":"/tags/-","value":"release"}
]`))
if err != nil {
	return err
}
```

Build patches programmatically with `NewPatch` and the operation constructors `AddOp`, `RemoveOp`, `ReplaceOp`, `MoveOp`, `CopyOp`, and `TestOp`:

```go
patch, err := jsondiff.NewPatch()
if err != nil {
	return err
}
patch.Op(jsondiff.TestOp("/version", int64(1))).
	Op(jsondiff.ReplaceOp("/version", int64(2))).
	Op(jsondiff.CopyOp("/backup", "/content"))
```

Encode a patch back to JSON with `patch.MarshalJSON()` or export ordered operation objects with `patch.Export()`.

### Applying patches

- `patch.Apply(doc)` operates on a bounded deep copy and stops on the first error, leaving `doc` untouched on both success and failure.
- `patch.ApplyJSON(rawJSON)` decodes under `Limits`, applies atomically, and marshals the patched JSON bytes.
- `patch.ApplyContinueOnError(doc)` collects operation failures in `[]error` and continues to subsequent operations. Resource-limit errors (`ErrMaxNodesExceeded`, `ErrDocumentTooLarge`, `ErrMaxDepthExceeded`, `ErrMaxPatchOpsExceeded`, `ErrPathTooLong`) still abort immediately to protect the process.

Enable `jsondiff.PatchStrictMode` via `jsondiff.WithPatchFlags(jsondiff.PatchStrictMode)` or `patch.SetFlags(jsondiff.PatchStrictMode)` to reject adding non-numeric object keys to an empty JSON array `[]`.

### Structured patch errors

Match broad categories with `errors.Is` and inspect operation details with `errors.As`:

| Error type | Sentinel | Fields |
| --- | --- | --- |
| `*MissingFieldError` | `ErrMissingField` | `Field`, `OpIndex`, `Operation` |
| `*InvalidFieldTypeError` | `ErrInvalidFieldType` | `Field`, `ExpectedType`, `OpIndex`, `Operation` |
| `*UnknownOperationError` | `ErrUnknownOperation` | `Op`, `OpIndex`, `Operation` |
| `*PathError` | Underlying pointer sentinel | `Message`, `Field` (`"path"` or `"from"`), `OpIndex`, `Operation`, `Cause` |
| `*TestFailedError` | `ErrTestFailed` | `Operation`, `ActualValue`, `OpIndex` |

## RFC 7396 JSON Merge Patch

Apply a merge patch with `jsondiff.ApplyMergePatch` or `jsondiff.ApplyMergePatchJSON`, and generate a merge patch between two documents with `jsondiff.MergePatch` or `Diff.MergePatch()`:

```go
updated, err := jsondiff.ApplyMergePatchJSON(
	[]byte(`{"title":"Draft","author":{"given":"Alex","family":"Example"}}`),
	[]byte(`{"title":"Published","author":{"family":null}}`),
)
// updated: {"title":"Published","author":{"given":"Alex"}}
```

Null values in a merge patch object delete keys; non-object patch values replace the target document.

## RFC 6901 JSON Pointer

The root package exposes every `Swaggest\JsonDiff\JsonPointer` helper:

- `EscapeSegment(key, uriFragment)` escapes `~` as `~0` and `/` as `~1` (and applies URI fragment encoding when `uriFragment` is `true`).
- `BuildPath(segments, uriFragment)` joins escaped segments with `/` (or leading `#/`).
- `SplitPath(pointer, opts...)` decodes both JSON String Representation (`/a~1b/0`) and URI Fragment Representation (`#/a%20b/c%25d`).
- `PointerGet(doc, segments, opts...)` and `PointerGetByPath(doc, pointer, opts...)` resolve a target value or return `ErrKeyNotFound`.
- `PointerAdd(doc, segments, value, flags, opts...)` adds or inserts a value without mutating `doc`. Combine `PointerRecursiveKeyCreation`, `PointerStrictMode`, `PointerSkipIfIsset`, and `PointerTolerateAssociativeArrays`.
- `PointerRemove(doc, segments, flags, opts...)` removes a value without mutating `doc`, returning `(updatedDoc, removedValue, err)`.

Array indices follow RFC 6901 strictly (`"0"` or `[1-9][0-9]*`). Leading-zero indices such as `"/01"` are rejected.
