package jsondiff

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
)

// ReplaceOption configures [NewValueReplacer].
type ReplaceOption func(*replaceConfig)

type replaceConfig struct {
	filter        *regexp.Regexp
	filterPattern string
	hasPattern    bool
	limits        Limits
}

// WithPathFilter restricts replacement to JSON Pointer paths matching re.
// Go's RE2 engine guarantees linear-time matching.
// PHP equivalent: $pathFilter parameter to JsonValueReplace::__construct.
func WithPathFilter(re *regexp.Regexp) ReplaceOption {
	return func(cfg *replaceConfig) {
		cfg.filter = re
	}
}

// WithPathFilterPattern compiles pattern as an RE2 regular expression (subject
// to [Limits.MaxPatternLength]) and restricts replacement to matching JSON
// Pointer paths.
// PHP equivalent: $pathFilter parameter to JsonValueReplace::__construct.
func WithPathFilterPattern(pattern string) ReplaceOption {
	return func(cfg *replaceConfig) {
		cfg.filterPattern = pattern
		cfg.hasPattern = true
	}
}

// WithReplaceLimits sets custom resource [Limits] for [ValueReplacer].
func WithReplaceLimits(limits Limits) ReplaceOption {
	return func(cfg *replaceConfig) {
		cfg.limits = limits
	}
}

// ValueReplacer recursively replaces all JSON nodes equal to Search with
// Replace, optionally restricted to JSON Pointer paths matching a regex filter.
//
// Because [ValueReplacer.Process] records [ValueReplacer.AffectedPaths] on the
// receiver, a single [*ValueReplacer] is not safe for concurrent Process calls
// without external synchronization.
// PHP equivalent: Swaggest\JsonDiff\JsonValueReplace.
type ValueReplacer struct {
	search        any
	replace       any
	filter        *regexp.Regexp
	limits        Limits
	affectedPaths []string
}

// NewValueReplacer creates a [ValueReplacer].
// PHP equivalent: new Swaggest\JsonDiff\JsonValueReplace($search, $replace, $pathFilter).
func NewValueReplacer(search, replace any, opts ...ReplaceOption) (*ValueReplacer, error) {
	cfg := replaceConfig{limits: DefaultLimits()}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if err := cfg.limits.Validate(); err != nil {
		return nil, err
	}

	filter := cfg.filter
	if cfg.hasPattern {
		if len(cfg.filterPattern) > cfg.limits.MaxPatternLength {
			return nil, ErrPatternTooLong
		}
		re, err := regexp.Compile(cfg.filterPattern)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidPattern, err)
		}
		filter = re
	}

	normSearch, err := normalizeValue(search, newBudget(cfg.limits), 0)
	if err != nil {
		return nil, err
	}
	normReplace, err := normalizeValue(replace, newBudget(cfg.limits), 0)
	if err != nil {
		return nil, err
	}

	return &ValueReplacer{
		search:  normSearch,
		replace: normReplace,
		filter:  filter,
		limits:  cfg.limits,
	}, nil
}

// Process returns a new JSON value with every node matching Search replaced by
// a deep copy of Replace. Retained nodes, replacement clones, and recorded
// affected paths all share one resource budget. Affected paths are reset per
// Process call and can be read via [ValueReplacer.AffectedPaths].
// PHP equivalent: Swaggest\JsonDiff\JsonValueReplace::process.
func (r *ValueReplacer) Process(data any) (any, error) {
	if r == nil {
		return nil, fmtInvalidNil("ValueReplacer")
	}
	inBudget := newBudget(r.limits)
	normData, err := normalizeValue(data, inBudget, 0)
	if err != nil {
		return nil, err
	}
	r.affectedPaths = nil
	outBudget := newBudget(r.limits)
	return r.processNode(normData, "", outBudget, 0)
}

// AffectedPaths returns the JSON Pointer paths replaced during the last call to
// [ValueReplacer.Process].
// PHP equivalent: Swaggest\JsonDiff\JsonValueReplace::$affectedPaths.
func (r *ValueReplacer) AffectedPaths() []string {
	if r == nil {
		return nil
	}
	return slices.Clone(r.affectedPaths)
}

func (r *ValueReplacer) processNode(data any, path string, b *budget, depth int) (any, error) {
	if err := b.checkDepth(depth); err != nil {
		return nil, err
	}
	if len(path) > r.limits.MaxPathLength {
		return nil, ErrPathTooLong
	}

	check := r.filter == nil || r.filter.MatchString(path)

	if !isContainer(data) {
		if check && strictScalarEqual(data, r.search) {
			if err := b.chargeBytes(len(path) + 8); err != nil {
				return nil, err
			}
			r.affectedPaths = append(r.affectedPaths, path)
			return cloneValue(r.replace, b, depth)
		}
		// Charge retained scalar in output budget.
		if s, ok := data.(string); ok {
			if err := b.chargeNode(len(s) + 8); err != nil {
				return nil, err
			}
		} else {
			if err := b.chargeNode(8); err != nil {
				return nil, err
			}
		}
		return data, nil
	}

	if check {
		// Share budget b so repeated container comparisons across the document
		// cannot escape cumulative work and depth limits.
		diff, err := runDiffNormalizedWithBudget(data, r.search, diffConfig{
			flags:  StopOnDiff | SkipJSONPatch | SkipJSONMergePatch,
			limits: r.limits,
		}, b)
		if err != nil {
			return nil, err
		}
		if diff.DiffCnt() == 0 {
			if err := b.chargeBytes(len(path) + 8); err != nil {
				return nil, err
			}
			r.affectedPaths = append(r.affectedPaths, path)
			return cloneValue(r.replace, b, depth)
		}
	}

	switch node := data.(type) {
	case *Object:
		if err := b.chargeNode(16); err != nil {
			return nil, err
		}
		remaining := len(node.entries)
		if err := b.reserveChildren(remaining); err != nil {
			return nil, err
		}
		defer func() { b.unreserveChildren(remaining) }()
		out := &Object{
			entries: make([]Entry, 0, len(node.entries)),
			index:   make(map[string]int, len(node.entries)),
		}
		for _, e := range node.entries {
			b.unreserveChildren(1)
			remaining--
			if err := b.chargeBytes(len(e.Key)); err != nil {
				return nil, err
			}
			childPath := path + "/" + EscapeSegment(e.Key, false)
			updated, err := r.processNode(e.Value, childPath, b, depth+1)
			if err != nil {
				return nil, err
			}
			out.Set(e.Key, updated)
		}
		return out, nil

	case []any:
		if err := b.chargeNode(16); err != nil {
			return nil, err
		}
		remaining := len(node)
		if err := b.reserveChildren(remaining); err != nil {
			return nil, err
		}
		defer func() { b.unreserveChildren(remaining) }()
		out := make([]any, len(node))
		for i, item := range node {
			b.unreserveChildren(1)
			remaining--
			childPath := path + "/" + strconv.Itoa(i)
			updated, err := r.processNode(item, childPath, b, depth+1)
			if err != nil {
				return nil, err
			}
			out[i] = updated
		}
		return out, nil

	default:
		return data, nil
	}
}
