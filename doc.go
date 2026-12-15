// Package jsondiff implements a Go port of swaggest/json-diff: unordered JSON
// diffing with key-order rearrangement, RFC 6902 JSON Patch, RFC 7396 JSON
// Merge Patch, RFC 6901 JSON Pointer, JSON hashing, and recursive JSON value
// replacement.
//
// The root package has zero third-party dependencies and uses only the Go
// standard library. For Laravel for Go integration (service registration,
// configuration, and validation rules), see the [laraveljsondiff] subpackage.
//
// All operations that inspect untrusted JSON documents, patches, pointers, or
// regular expressions enforce configurable resource limits ([Limits]) to bound
// input bytes, container nesting depth, patch operation count, materialized
// node count, path length, and regex pattern length.
//
// Community package, not affiliated with Laravel.
package jsondiff
