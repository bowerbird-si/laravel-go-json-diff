# laravel-go-json-diff

Go port of `swaggest/json-diff` for Laravel for Go: unordered JSON diffing, key-order rearrangement, RFC 6902 JSON Patch, RFC 7396 JSON Merge Patch, and RFC 6901 JSON Pointer.

`github.com/bowerbird-si/laravel-go-json-diff` ships a stdlib-only core package (`jsondiff`) and a Laravel for Go adapter (`laraveljsondiff`) with service registration, `JSON_DIFF_*` environment configuration, and form validation rules.

| If you want to… | Read |
| --- | --- |
| Install the module, run a diff, and wire up the Laravel adapter | [Getting started](getting-started.md) |
| Diff JSON documents, rearrange keys and arrays, hash, or replace values | [Diff and rearrangement](diff-and-rearrange.md) |
| Import and apply RFC 6902 patches, RFC 7396 merge patches, and RFC 6901 pointers | [Patch, merge patch, and pointer](patch-and-pointer.md) |
| Ship end-to-end HTTP patch endpoints and revision audit logs | [Cookbook](cookbook.md) |
| Port existing PHP `swaggest/json-diff` code to Go | [Migrating from PHP](migrating-from-php.md) |
| Diagnose common sentinel errors, numeric typing, or pointer failures | [Troubleshooting](troubleshooting.md) |
| Review trust boundaries, resource limits, and patch authorization | [Security](security.md) |

Community package, not affiliated with Laravel.
