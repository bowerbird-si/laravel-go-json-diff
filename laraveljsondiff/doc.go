// Package laraveljsondiff integrates [github.com/bowerbird-si/laravel-go-json-diff]
// with Laravel for Go applications.
//
// Install [Package] in [laravel.Options.Packages] to register a per-application
// JSON diff/patch [*Service] configured from JSON_DIFF_* environment variables
// and Go callbacks. Use context helpers ([Diff], [DiffJSON], [ImportPatchJSON],
// [ApplyPatchJSON], [ApplyMergePatchJSON], [PointerGet], [Hash], [ValueReplace])
// and form request validation rules ([PatchRule], [PointerRule]).
//
// Community package, not affiliated with Laravel.
package laraveljsondiff
