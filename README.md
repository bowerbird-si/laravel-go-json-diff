# laravel-go-json-diff

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-json-diff/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-json-diff/actions/workflows/ci.yml) [![status: alpha](https://img.shields.io/badge/status-alpha-orange?style=flat)](#status-and-licence) [![Go reference](https://img.shields.io/badge/pkg.go.dev-reference-blue?style=flat&logo=go)](https://pkg.go.dev/github.com/bowerbird-si/laravel-go-json-diff) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://oss.bowerbird.si/go-json-diff/) [![PHP parity: full](https://img.shields.io/badge/parity-full%20%C2%B7%20148%20fixtures-brightgreen?style=flat&logo=php)](#php-parity) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE) [![Discord](https://img.shields.io/badge/community-Discord-5865F2?style=flat&logo=discord)](https://bowerbird.si/community)
<!-- /kit:badges -->

Go port of [`swaggest/json-diff`](https://github.com/swaggest/json-diff): JSON diff, RFC 6902 patch, RFC 7396 merge patch, RFC 6901 pointer and key-order rearrangement. Community package, not affiliated with Laravel.

It aims to produce the same output as the PHP package on Laravel for Go, and is tested against fixtures
that PHP itself generates.

**Status:** in development, not released yet.

## Quick start

```sh
go get github.com/bowerbird-si/laravel-go-json-diff
```

```go
package jsondiff_test

import (
	"fmt"
	"log"

	"github.com/bowerbird-si/laravel-go-json-diff"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
	original := []byte(`{"name":"Alex","roles":["viewer","editor"],"active":true}`)
	updated := []byte(`{"active":true,"roles":["editor","viewer"],"name":"Alex","team":"core"}`)

	diff, err := jsondiff.DiffJSON(original, updated, jsondiff.WithOptions(jsondiff.RearrangeArrays))
	if err != nil {
		log.Fatal(err)
	}

	patchJSON, err := diff.Patch().MarshalJSON()
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println(diff.DiffCnt())
	fmt.Println(string(patchJSON))
	// Output:
	// 1
	// [{"op":"add","path":"/team","value":"core"}]
}
```

The same code is in [`example_test.go`](example_test.go); CI compiles it, and runs it when it has an `// Output:` line.

## PHP parity

<!-- kit:parity -->
Follows [swaggest/json-diff](https://github.com/swaggest/json-diff) 3.12.1 (commit `7ebc4eab95bc`).

| Parity level | Abilities | Covered | Diverged | Planned | PHP fixtures | Last verified |
| --- | --- | --- | --- | --- | --- | --- |
| full | 59 | 50 | 9 | 0 | 148 | 2026-12-15 |

Every ability is listed in [`parity.toml`](https://github.com/bowerbird-si/laravel-go-json-diff/blob/main/parity.toml), with the tests that cover it or the reason it differs.
<!-- /kit:parity -->

## Differences from PHP

- **Arbitrary PHP class property access (`pointer.php_objects`):** PHP's `JsonPointer` reads and writes dynamic properties on arbitrary PHP class instances via `__get`/`__set`/`__isset`/`__unset`. Go operates on JSON values (`*Object`, `map[string]any`, `[]any`, and JSON scalars); marshal structs to JSON and decode with `ParseJSON` before using pointer or patch APIs.
- **Associative arrays (`diff.option.tolerate_associative_arrays`, `patch.flags.tolerate_associative_arrays`):** Go separates maps and `*Object` from slices (`[]any`) at the type level, so `TolerateAssociativeArrays` is a no-op during diffing, while `PatchTolerateAssociativeArrays` (and `PointerTolerateAssociativeArrays`) allows adding non-numeric keys to a non-empty array by converting it into an ordered `*Object`.
- **Immutable inputs and transactional continue-on-error:** `Patch.Apply`, `ApplyMergePatch`, `PointerAdd`, `PointerRemove`, and `ValueReplacer.Process` return new values without mutating caller inputs, and `ApplyContinueOnError` rolls back failed `move` source removals per operation.
- **Strict RFC 6901 / RFC 6902 validation:** RFC 6902 `test` enforces type-aware equality (`{}` != `[]`) with mathematical numeric comparison (`1` == `1.0`). `ImportPatchJSON` rejects duplicate keys on operation objects, and `SplitPath` rejects invalid UTF-8, invalid tilde escapes, and malformed `%XX` escapes in URI fragments.
- **RFC 7396 merge patch:** `ApplyMergePatch` converts non-object targets to `{}` on empty or null-only object patches per RFC 7396 Section 2, and standalone `MergePatch` generates whole-array replacements and preserves unchanged non-objects.
- **RE2 path filters and per-call `AffectedPaths`:** `ValueReplacer` uses Go's linear-time RE2 `regexp` engine (`WithPathFilter` / `WithPathFilterPattern`) without PHP PCRE delimiters (pass `".*/data/.*"`, not `"~.*/data/.*~"`), and resets `AffectedPaths()` on each `Process` call.
- **Resource limits:** All entry points enforce configurable `Limits` (`MaxDocumentBytes`, `MaxDepth`, `MaxPatchOps`, `MaxNodes`, `MaxPathLength`, `MaxPatternLength`, plus derived work-step limits) on untrusted input.

## Installation and configuration

See the [guide](https://github.com/bowerbird-si/laravel-go-json-diff/blob/main/docs/index.md).

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-json-diff` | `go.laravel.com` v0.7.0 | v0.7.0 | v0.7.0 | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
46 tests · 148 PHP fixtures · 6 fuzz targets (counted by `kit readme`)
<!-- /kit:counts -->

<!-- kit:related -->
## Related packages

- [`laravel-rust-json-diff`](https://github.com/bowerbird-si/laravel-rust-json-diff): the Rust version of this package.
<!-- /kit:related -->

## Contributing

Issues and pull requests are welcome, of any size: bug reports, failing test cases, docs fixes, new
features. Contributions written with AI coding agents are welcome too; please say what you checked. Run
`scripts/kit ci` before opening a pull request, and see [CONTRIBUTING.md](CONTRIBUTING.md). If you aren't
sure, open an issue first.

## Credits

Based on [swaggest/json-diff](https://github.com/swaggest/json-diff). Its licence notice is in [NOTICE](NOTICE).

## Status and licence

Maintenance status: active.

<!-- kit:licence -->
Licence: [MIT](LICENSE).
<!-- /kit:licence -->

Community package, not affiliated with Laravel.
