package laraveljsondiff

import (
	"context"
	"fmt"
	"slices"

	laravel "go.laravel.com"

	jsondiff "github.com/bowerbird-si/laravel-go-json-diff"
)

// Package installs the per-application JSON diff and patch [*Service].
type Package struct {
	configure []func(*Config)
}

// New creates a [Package]. Configure callbacks run after Laravel reads the
// JSON_DIFF_* environment variables.
func New(configure ...func(cfg *Config)) *Package {
	return &Package{configure: slices.Clone(configure)}
}

// Register validates the configuration and installs the application [*Service].
func (p *Package) Register(app *laravel.Registrar) error {
	if p == nil {
		return fmt.Errorf("laraveljsondiff: %w: construct the package with New", jsondiff.ErrInvalidConfig)
	}
	cfg := DefaultConfig()
	cfg.readFrom(app.Env())
	if err := app.Env().Err(); err != nil {
		return fmt.Errorf("laraveljsondiff: %w: %w", jsondiff.ErrInvalidConfig, err)
	}
	for _, change := range p.configure {
		if change != nil {
			change(&cfg)
		}
	}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("laraveljsondiff: %w", err)
	}
	app.Services(&Service{config: cfg.Clone()})
	return nil
}

// Service applies the application's configured defaults and [jsondiff.Limits]
// to JSON diff, patch, merge patch, pointer, hash, and value-replace calls.
type Service struct {
	config Config
}

// Config returns a defensive copy of the service's validated configuration.
func (s *Service) Config() Config {
	return s.config.Clone()
}

func (s *Service) diffOptions(extra []jsondiff.Option) []jsondiff.Option {
	opts := make([]jsondiff.Option, 0, len(extra)+3)
	opts = append(opts, jsondiff.WithLimits(s.config.Limits))
	if flags := s.config.DiffOptions(); flags != 0 {
		opts = append(opts, jsondiff.WithOptions(flags))
	}
	if len(s.config.SkipPaths) > 0 {
		opts = append(opts, jsondiff.WithSkipPaths(s.config.SkipPaths...))
	}
	opts = append(opts, extra...)
	return opts
}

func (s *Service) patchOptions(extra []jsondiff.PatchOption) []jsondiff.PatchOption {
	opts := make([]jsondiff.PatchOption, 0, len(extra)+2)
	opts = append(opts, jsondiff.WithPatchLimits(s.config.Limits))
	if flags := s.config.PatchFlags(); flags != 0 {
		opts = append(opts, jsondiff.WithPatchFlags(flags))
	}
	opts = append(opts, extra...)
	return opts
}

// Diff compares original and updated using the service's defaults and limits.
// PHP equivalent: new Swaggest\JsonDiff\JsonDiff($original, $new, ...).
func (s *Service) Diff(original, updated any, opts ...jsondiff.Option) (*jsondiff.Diff, error) {
	return jsondiff.New(original, updated, s.diffOptions(opts)...)
}

// DiffJSON parses and compares original and updated JSON bytes using the
// service's defaults and limits.
func (s *Service) DiffJSON(original, updated []byte, opts ...jsondiff.Option) (*jsondiff.Diff, error) {
	return jsondiff.DiffJSON(original, updated, s.diffOptions(opts)...)
}

// ImportPatch imports a decoded RFC 6902 patch using the service's limits and
// default patch flags.
// PHP equivalent: Swaggest\JsonDiff\JsonPatch::import.
func (s *Service) ImportPatch(data any, opts ...jsondiff.PatchOption) (*jsondiff.Patch, error) {
	return jsondiff.ImportPatch(data, s.patchOptions(opts)...)
}

// ImportPatchJSON parses and validates an RFC 6902 JSON Patch payload using
// the service's limits and default patch flags.
func (s *Service) ImportPatchJSON(data []byte, opts ...jsondiff.PatchOption) (*jsondiff.Patch, error) {
	return jsondiff.ImportPatchJSON(data, s.patchOptions(opts)...)
}

// ApplyPatchJSON parses doc and patch under the service's limits, applies the
// RFC 6902 patch atomically, and returns the patched JSON document.
func (s *Service) ApplyPatchJSON(doc, patch []byte, opts ...jsondiff.PatchOption) ([]byte, error) {
	p, err := s.ImportPatchJSON(patch, opts...)
	if err != nil {
		return nil, err
	}
	return p.ApplyJSON(doc)
}

// ApplyMergePatch applies an RFC 7396 merge patch using the service's limits.
// PHP equivalent: Swaggest\JsonDiff\JsonMergePatch::apply.
func (s *Service) ApplyMergePatch(original, patch any, opts ...jsondiff.Option) (any, error) {
	allOpts := make([]jsondiff.Option, 0, len(opts)+1)
	allOpts = append(allOpts, jsondiff.WithLimits(s.config.Limits))
	allOpts = append(allOpts, opts...)
	return jsondiff.ApplyMergePatch(original, patch, allOpts...)
}

// ApplyMergePatchJSON parses original and patch JSON bytes, applies the RFC
// 7396 merge patch under the service's limits, and returns the resulting JSON.
func (s *Service) ApplyMergePatchJSON(original, patch []byte, opts ...jsondiff.Option) ([]byte, error) {
	allOpts := make([]jsondiff.Option, 0, len(opts)+1)
	allOpts = append(allOpts, jsondiff.WithLimits(s.config.Limits))
	allOpts = append(allOpts, opts...)
	return jsondiff.ApplyMergePatchJSON(original, patch, allOpts...)
}

// PointerGet resolves an RFC 6901 JSON Pointer against doc using the service's
// limits.
// PHP equivalent: Swaggest\JsonDiff\JsonPointer::getByPointer.
func (s *Service) PointerGet(doc any, pointer string) (any, error) {
	return jsondiff.PointerGetByPath(doc, pointer, jsondiff.WithPointerLimits(s.config.Limits))
}

// Hash computes a structural XOR hash using the service's diff flags and limits.
// PHP equivalent: (new Swaggest\JsonDiff\JsonHash($options))->xorHash($data, $path).
func (s *Service) Hash(data any, path ...string) ([]byte, error) {
	h, err := jsondiff.NewHasher(
		jsondiff.WithLimits(s.config.Limits),
		jsondiff.WithOptions(s.config.DiffOptions()),
	)
	if err != nil {
		return nil, err
	}
	return h.XorHash(data, path...)
}

// ValueReplace recursively replaces nodes equal to search with replace using
// the service's limits, returning the updated document and affected paths.
// PHP equivalent: (new Swaggest\JsonDiff\JsonValueReplace($search, $replace, $pathFilter))->process($data).
func (s *Service) ValueReplace(data, search, replace any, opts ...jsondiff.ReplaceOption) (any, []string, error) {
	allOpts := make([]jsondiff.ReplaceOption, 0, len(opts)+1)
	allOpts = append(allOpts, jsondiff.WithReplaceLimits(s.config.Limits))
	allOpts = append(allOpts, opts...)
	r, err := jsondiff.NewValueReplacer(search, replace, allOpts...)
	if err != nil {
		return nil, nil, err
	}
	res, err := r.Process(data)
	if err != nil {
		return nil, nil, err
	}
	return res, r.AffectedPaths(), nil
}

// From returns the application's registered [*Service]. Like
// [laravel.ServicesOf], it panics if ctx has no application scope or the
// package was not registered.
func From(ctx context.Context) *Service {
	return laravel.ServicesOf[*Service](ctx)
}

// ConfigFrom returns a defensive copy of the application's validated [Config].
func ConfigFrom(ctx context.Context) Config {
	return From(ctx).Config()
}

// Diff compares original and updated with the application's [*Service].
func Diff(ctx context.Context, original, updated any, opts ...jsondiff.Option) (*jsondiff.Diff, error) {
	return From(ctx).Diff(original, updated, opts...)
}

// DiffJSON compares raw JSON documents with the application's [*Service].
func DiffJSON(ctx context.Context, original, updated []byte, opts ...jsondiff.Option) (*jsondiff.Diff, error) {
	return From(ctx).DiffJSON(original, updated, opts...)
}

// ImportPatch imports a decoded RFC 6902 patch with the application's [*Service].
func ImportPatch(ctx context.Context, data any, opts ...jsondiff.PatchOption) (*jsondiff.Patch, error) {
	return From(ctx).ImportPatch(data, opts...)
}

// ImportPatchJSON parses and validates an RFC 6902 patch JSON payload with the
// application's [*Service].
func ImportPatchJSON(ctx context.Context, data []byte, opts ...jsondiff.PatchOption) (*jsondiff.Patch, error) {
	return From(ctx).ImportPatchJSON(data, opts...)
}

// ApplyPatchJSON applies an RFC 6902 patch JSON payload to a JSON document
// using the application's [*Service].
func ApplyPatchJSON(ctx context.Context, doc, patch []byte, opts ...jsondiff.PatchOption) ([]byte, error) {
	return From(ctx).ApplyPatchJSON(doc, patch, opts...)
}

// ApplyMergePatch applies an RFC 7396 merge patch using the application's [*Service].
func ApplyMergePatch(ctx context.Context, original, patch any, opts ...jsondiff.Option) (any, error) {
	return From(ctx).ApplyMergePatch(original, patch, opts...)
}

// ApplyMergePatchJSON applies an RFC 7396 merge patch JSON payload to a JSON
// document using the application's [*Service].
func ApplyMergePatchJSON(ctx context.Context, original, patch []byte, opts ...jsondiff.Option) ([]byte, error) {
	return From(ctx).ApplyMergePatchJSON(original, patch, opts...)
}

// PointerGet resolves an RFC 6901 JSON Pointer against doc using the
// application's [*Service].
func PointerGet(ctx context.Context, doc any, pointer string) (any, error) {
	return From(ctx).PointerGet(doc, pointer)
}

// Hash computes a structural XOR hash using the application's [*Service].
func Hash(ctx context.Context, data any, path ...string) ([]byte, error) {
	return From(ctx).Hash(data, path...)
}

// ValueReplace recursively replaces matching values using the application's
// [*Service].
func ValueReplace(ctx context.Context, data, search, replace any, opts ...jsondiff.ReplaceOption) (any, []string, error) {
	return From(ctx).ValueReplace(data, search, replace, opts...)
}
