package laraveljsondiff

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/config"

	jsondiff "github.com/bowerbird-si/laravel-go-json-diff"
)

const (
	// DefaultPatchValidationMessage is the default validation failure template
	// for [PatchRule]. Laravel replaces :attribute with the field label.
	DefaultPatchValidationMessage = ":attribute must be a valid RFC 6902 JSON Patch."

	// DefaultPointerValidationMessage is the default validation failure template
	// for [PointerRule]. Laravel replaces :attribute with the field label.
	DefaultPointerValidationMessage = ":attribute must be a valid RFC 6901 JSON Pointer."
)

// Config configures the [Package] registered into a Laravel for Go application.
type Config struct {
	// Limits bounds document size, container nesting depth, patch operation
	// count, materialized nodes, pointer length, and regex pattern length.
	Limits jsondiff.Limits

	// RearrangeArrays enables [jsondiff.RearrangeArrays] by default in [Diff]
	// and [DiffJSON].
	RearrangeArrays bool

	// JSONURIFragmentID enables [jsondiff.JSONURIFragmentID] by default.
	JSONURIFragmentID bool

	// SkipJSONPatch enables [jsondiff.SkipJSONPatch] by default.
	SkipJSONPatch bool

	// SkipJSONMergePatch enables [jsondiff.SkipJSONMergePatch] by default.
	SkipJSONMergePatch bool

	// CollectModifiedDiff enables [jsondiff.CollectModifiedDiff] by default.
	CollectModifiedDiff bool

	// SkipTestOps enables [jsondiff.SkipTestOps] by default.
	SkipTestOps bool

	// StrictMode enables [jsondiff.PatchStrictMode] by default on imported and
	// applied patches.
	StrictMode bool

	// SkipPaths lists JSON Pointer paths ignored by default during [Diff] and
	// [DiffJSON].
	SkipPaths []string

	// PatchMessage overrides the default failure message template used by
	// [PatchRule]. Supports :attribute substitution.
	PatchMessage string

	// PointerMessage overrides the default failure message template used by
	// [PointerRule]. Supports :attribute substitution.
	PointerMessage string
}

// DefaultConfig returns a [Config] populated with safe defaults.
func DefaultConfig() Config {
	return Config{
		Limits:         jsondiff.DefaultLimits(),
		PatchMessage:   DefaultPatchValidationMessage,
		PointerMessage: DefaultPointerValidationMessage,
	}
}

// Clone returns a copy of c with cloned slices.
func (c Config) Clone() Config {
	c.SkipPaths = slices.Clone(c.SkipPaths)
	return c
}

// DiffOptions combines the configured default [jsondiff.DiffOption] flags.
func (c Config) DiffOptions() jsondiff.DiffOption {
	var flags jsondiff.DiffOption
	if c.RearrangeArrays {
		flags |= jsondiff.RearrangeArrays
	}
	if c.JSONURIFragmentID {
		flags |= jsondiff.JSONURIFragmentID
	}
	if c.SkipJSONPatch {
		flags |= jsondiff.SkipJSONPatch
	}
	if c.SkipJSONMergePatch {
		flags |= jsondiff.SkipJSONMergePatch
	}
	if c.CollectModifiedDiff {
		flags |= jsondiff.CollectModifiedDiff
	}
	if c.SkipTestOps {
		flags |= jsondiff.SkipTestOps
	}
	return flags
}

// PatchFlags returns the configured default [jsondiff.PatchFlag] bitmask.
func (c Config) PatchFlags() jsondiff.PatchFlag {
	var flags jsondiff.PatchFlag
	if c.StrictMode {
		flags |= jsondiff.PatchStrictMode
	}
	return flags
}

// Validate checks every field of c fail-closed before registering the service.
func (c Config) Validate() error {
	if err := c.Limits.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(c.PatchMessage) == "" {
		return fmt.Errorf("%w: patch validation message is empty", jsondiff.ErrInvalidConfig)
	}
	if strings.TrimSpace(c.PointerMessage) == "" {
		return fmt.Errorf("%w: pointer validation message is empty", jsondiff.ErrInvalidConfig)
	}
	for _, p := range c.SkipPaths {
		if len(p) > c.Limits.MaxPathLength {
			return fmt.Errorf("%w: skip path exceeds MaxPathLength", jsondiff.ErrPathTooLong)
		}
		if _, err := jsondiff.SplitPath(p, jsondiff.WithPointerLimits(c.Limits)); err != nil {
			return fmt.Errorf("%w: invalid skip path %q: %w", jsondiff.ErrInvalidConfig, p, err)
		}
	}
	return nil
}

// String summarizes settings without printing skip paths or message templates.
func (c Config) String() string {
	return fmt.Sprintf(
		"laraveljsondiff.Config{DiffOptions:%d, PatchFlags:%d, Limits:%+v, SkipPaths:%d}",
		c.DiffOptions(), c.PatchFlags(), c.Limits, len(c.SkipPaths),
	)
}

// GoString returns the same redacted summary for %#v.
func (c Config) GoString() string { return c.String() }

func (c *Config) readFrom(env *config.Env) {
	c.RearrangeArrays = env.Bool("JSON_DIFF_REARRANGE_ARRAYS", c.RearrangeArrays)
	c.JSONURIFragmentID = env.Bool("JSON_DIFF_URI_FRAGMENT_ID", c.JSONURIFragmentID)
	c.SkipJSONPatch = env.Bool("JSON_DIFF_SKIP_JSON_PATCH", c.SkipJSONPatch)
	c.SkipJSONMergePatch = env.Bool("JSON_DIFF_SKIP_JSON_MERGE_PATCH", c.SkipJSONMergePatch)
	c.CollectModifiedDiff = env.Bool("JSON_DIFF_COLLECT_MODIFIED_DIFF", c.CollectModifiedDiff)
	c.SkipTestOps = env.Bool("JSON_DIFF_SKIP_TEST_OPS", c.SkipTestOps)
	c.StrictMode = env.Bool("JSON_DIFF_STRICT_MODE", c.StrictMode)
	c.Limits.MaxDocumentBytes = env.Value("JSON_DIFF_MAX_DOCUMENT_BYTES", c.Limits.MaxDocumentBytes, parsePositiveInt)
	c.Limits.MaxDepth = env.Value("JSON_DIFF_MAX_DEPTH", c.Limits.MaxDepth, parsePositiveInt)
	c.Limits.MaxPatchOps = env.Value("JSON_DIFF_MAX_PATCH_OPS", c.Limits.MaxPatchOps, parsePositiveInt)
	c.Limits.MaxNodes = env.Value("JSON_DIFF_MAX_NODES", c.Limits.MaxNodes, parsePositiveInt)
	c.Limits.MaxPathLength = env.Value("JSON_DIFF_MAX_PATH_LENGTH", c.Limits.MaxPathLength, parsePositiveInt)
	c.Limits.MaxPatternLength = env.Value("JSON_DIFF_MAX_PATTERN_LENGTH", c.Limits.MaxPatternLength, parsePositiveInt)
	c.PatchMessage = env.String("JSON_DIFF_PATCH_VALIDATION_MESSAGE", c.PatchMessage)
	c.PointerMessage = env.String("JSON_DIFF_POINTER_VALIDATION_MESSAGE", c.PointerMessage)
}

func parsePositiveInt(raw string) (int, error) {
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0, errors.New("must be a positive integer")
	}
	return n, nil
}
