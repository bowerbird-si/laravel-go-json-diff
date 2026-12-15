package jsondiff

import (
	"fmt"
	"strconv"
	"strings"
)

// PointerFlag controls behavior of [PointerAdd] and [PointerRemove].
// PHP equivalent: Swaggest\JsonDiff\JsonPointer constants.
type PointerFlag int

const (
	// PointerRecursiveKeyCreation creates missing intermediate objects and arrays
	// when adding a value at a nested path.
	// PHP equivalent: JsonPointer::RECURSIVE_KEY_CREATION.
	PointerRecursiveKeyCreation PointerFlag = 1

	// PointerStrictMode disallows converting an empty array [] into an object {}
	// when adding a non-numeric key.
	// PHP equivalent: JsonPointer::STRICT_MODE.
	PointerStrictMode PointerFlag = 2

	// PointerSkipIfIsset skips overwriting the target if it already holds a
	// non-nil value.
	// PHP equivalent: JsonPointer::SKIP_IF_ISSET.
	PointerSkipIfIsset PointerFlag = 4

	// PointerTolerateAssociativeArrays mirrors PHP's TOLERATE_ASSOCIATIVE_ARRAYS
	// flag for associative array compatibility.
	// PHP equivalent: JsonPointer::TOLERATE_ASSOCIATIVE_ARRAYS.
	PointerTolerateAssociativeArrays PointerFlag = 8
)

// PointerOption configures JSON Pointer operations.
type PointerOption func(*pointerConfig)

type pointerConfig struct {
	limits Limits
}

// WithPointerLimits sets custom resource [Limits] for pointer operations.
func WithPointerLimits(limits Limits) PointerOption {
	return func(cfg *pointerConfig) {
		cfg.limits = limits
	}
}

func resolvePointerConfig(opts []PointerOption) (pointerConfig, error) {
	cfg := pointerConfig{limits: DefaultLimits()}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if err := cfg.limits.Validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// EscapeSegment escapes a single JSON Pointer reference token per RFC 6901.
// When uriFragment is true, it applies PHP urlencode followed by ~0/~1
// substitution to match Swaggest\JsonDiff\JsonPointer::escapeSegment.
// PHP equivalent: JsonPointer::escapeSegment.
func EscapeSegment(key string, uriFragment bool) string {
	if uriFragment {
		encoded := phpURLEncode(key)
		encoded = strings.ReplaceAll(encoded, "%7E", "~0")
		encoded = strings.ReplaceAll(encoded, "%2F", "~1")
		return encoded
	}
	escaped := strings.ReplaceAll(key, "~", "~0")
	escaped = strings.ReplaceAll(escaped, "/", "~1")
	return escaped
}

// BuildPath constructs a JSON Pointer string from unescaped segments.
// When uriFragment is true, the returned pointer uses URI Fragment Identifier
// representation (leading '#').
// PHP equivalent: JsonPointer::buildPath.
func BuildPath(segments []string, uriFragment bool) string {
	var b strings.Builder
	if uriFragment {
		b.WriteByte('#')
	}
	for _, seg := range segments {
		b.WriteByte('/')
		b.WriteString(EscapeSegment(seg, uriFragment))
	}
	return b.String()
}

// SplitPath parses a JSON Pointer string (JSON String Representation or URI
// Fragment Identifier Representation) into unescaped reference tokens.
// PHP equivalent: JsonPointer::splitPath.
func SplitPath(path string, opts ...PointerOption) ([]string, error) {
	cfg, err := resolvePointerConfig(opts)
	if err != nil {
		return nil, err
	}
	return splitPathWithLimits(path, cfg.limits)
}

func splitPathWithLimits(path string, limits Limits) ([]string, error) {
	if len(path) > limits.MaxPathLength {
		return nil, ErrPathTooLong
	}
	parts := strings.Split(path, "/")
	first := parts[0]
	rest := parts[1:]

	var isURI bool
	switch first {
	case "#":
		isURI = true
	case "":
		isURI = false
	default:
		return nil, fmt.Errorf("%w: Path must start with \"/\": %s", ErrInvalidPointer, path)
	}

	if len(rest) > limits.MaxDepth {
		return nil, ErrMaxDepthExceeded
	}

	out := make([]string, len(rest))
	for i, seg := range rest {
		if isURI {
			seg = phpURLDecode(seg)
		}
		seg = strings.ReplaceAll(seg, "~1", "/")
		seg = strings.ReplaceAll(seg, "~0", "~")
		out[i] = seg
	}
	return out, nil
}

// PointerGet retrieves the value at segments from doc.
// PHP equivalent: JsonPointer::get.
func PointerGet(doc any, segments []string, opts ...PointerOption) (any, error) {
	cfg, err := resolvePointerConfig(opts)
	if err != nil {
		return nil, err
	}
	b := newBudget(cfg.limits)
	norm, err := normalizeValue(doc, b, 0)
	if err != nil {
		return nil, err
	}
	return pointerGetNormalized(norm, segments, cfg.limits)
}

// PointerGetByPath parses pointer with [SplitPath] and retrieves the value from
// doc.
// PHP equivalent: JsonPointer::getByPointer.
func PointerGetByPath(doc any, pointer string, opts ...PointerOption) (any, error) {
	cfg, err := resolvePointerConfig(opts)
	if err != nil {
		return nil, err
	}
	segments, err := splitPathWithLimits(pointer, cfg.limits)
	if err != nil {
		return nil, err
	}
	b := newBudget(cfg.limits)
	norm, err := normalizeValue(doc, b, 0)
	if err != nil {
		return nil, err
	}
	return pointerGetNormalized(norm, segments, cfg.limits)
}

func pointerGetNormalized(doc any, segments []string, limits Limits) (any, error) {
	if len(segments) > limits.MaxDepth {
		return nil, ErrMaxDepthExceeded
	}
	cur := doc
	for _, key := range segments {
		switch node := cur.(type) {
		case *Object:
			if node == nil {
				return nil, fmt.Errorf("%w: %s", ErrKeyNotFound, key)
			}
			val, ok := node.Get(key)
			if !ok {
				return nil, fmt.Errorf("%w: %s", ErrKeyNotFound, key)
			}
			cur = val
		case []any:
			idx, ok := parseArrayIndexStrict(key)
			if !ok || idx < 0 || idx >= len(node) {
				return nil, fmt.Errorf("%w: %s", ErrKeyNotFound, key)
			}
			cur = node[idx]
		default:
			return nil, fmt.Errorf("%w: %s", ErrKeyNotFound, key)
		}
	}
	return cur, nil
}

// PointerAdd returns a new document with value added at segments, without
// mutating the caller's input doc.
// PHP equivalent: JsonPointer::add.
func PointerAdd(doc any, segments []string, value any, flags PointerFlag, opts ...PointerOption) (any, error) {
	cfg, err := resolvePointerConfig(opts)
	if err != nil {
		return nil, err
	}
	if len(segments) > cfg.limits.MaxDepth {
		return nil, ErrMaxDepthExceeded
	}
	b := newBudget(cfg.limits)
	normDoc, err := normalizeValue(doc, b, 0)
	if err != nil {
		return nil, err
	}
	normVal, err := normalizeValue(value, b, 0)
	if err != nil {
		return nil, err
	}
	res, err := pointerAddInPlace(normDoc, segments, normVal, flags, b, 0)
	if err != nil {
		return nil, err
	}
	return res, nil
}

// pointerAddInPlace mutates an already-normalized, owned document tree in place
// while respecting budget b.
func pointerAddInPlace(holder any, segments []string, value any, flags PointerFlag, b *budget, depth int) (any, error) {
	if err := b.checkDepth(depth); err != nil {
		return nil, err
	}
	if len(segments) == 0 {
		if holder != nil && (flags&PointerSkipIfIsset) != 0 {
			return holder, nil
		}
		return value, nil
	}

	key := segments[0]
	rest := segments[1:]
	recursive := (flags & PointerRecursiveKeyCreation) != 0

	switch node := holder.(type) {
	case *Object:
		if node == nil {
			// Treat typed nil *Object like nil.
			return pointerAddIntoNil(key, rest, value, flags, b, depth)
		}
		cur, exists := node.Get(key)
		if !recursive && len(rest) > 0 && (!exists || cur == nil) {
			return nil, fmt.Errorf("%w: %s", ErrNonExistentPath, key)
		}
		updated, err := pointerAddInPlace(cur, rest, value, flags, b, depth+1)
		if err != nil {
			return nil, err
		}
		if !exists {
			if err := b.chargeBytes(len(key)); err != nil {
				return nil, err
			}
		}
		node.Set(key, updated)
		return node, nil

	case nil:
		return pointerAddIntoNil(key, rest, value, flags, b, depth)

	case []any:
		intKey, isInt := parsePHPIntKey(key)

		// Match PHP JsonPointer.php:131:
		// empty array [] converts to object {} for non-int keys unless STRICT_MODE
		// or key == "-".
		if len(node) == 0 && (flags&PointerStrictMode) == 0 && !isInt && key != "-" {
			obj := NewObject()
			if err := b.chargeNode(16 + len(key)); err != nil {
				return nil, err
			}
			if !recursive && len(rest) > 0 {
				return nil, fmt.Errorf("%w: %s", ErrNonExistentPath, key)
			}
			updated, err := pointerAddInPlace(nil, rest, value, flags, b, depth+1)
			if err != nil {
				return nil, err
			}
			obj.Set(key, updated)
			return obj, nil
		}

		if key == "-" {
			if len(rest) > 0 {
				if !recursive {
					return nil, fmt.Errorf("%w: %s", ErrNonExistentPath, rest[0])
				}
				child, err := pointerAddInPlace(nil, rest, value, flags, b, depth+1)
				if err != nil {
					return nil, err
				}
				if err := b.chargeNode(8); err != nil {
					return nil, err
				}
				return append(node, child), nil
			}
			if err := b.chargeNode(8); err != nil {
				return nil, err
			}
			return append(node, value), nil
		}

		if !isInt {
			if (flags & PointerTolerateAssociativeArrays) == 0 {
				return nil, fmt.Errorf("%w: %s", ErrInvalidArrayIndex, key)
			}
			// Convert slice to *Object preserving existing integer keys when
			// tolerating associative arrays.
			obj := sliceToObject(node)
			if err := b.chargeNode(16 + len(key)); err != nil {
				return nil, err
			}
			updated, err := pointerAddInPlace(nil, rest, value, flags, b, depth+1)
			if err != nil {
				return nil, err
			}
			obj.Set(key, updated)
			return obj, nil
		}

		if intKey < 0 {
			return nil, fmt.Errorf("%w: %s", ErrNegativeIndex, key)
		}

		// Final segment on an existing index inserts (shifts elements right per RFC 6902).
		if len(rest) == 0 && intKey < len(node) {
			if (flags&PointerSkipIfIsset) != 0 && node[intKey] != nil {
				return node, nil
			}
			if err := b.chargeNode(8); err != nil {
				return nil, err
			}
			out := make([]any, len(node)+1)
			copy(out[:intKey], node[:intKey])
			out[intKey] = value
			copy(out[intKey+1:], node[intKey:])
			return out, nil
		}

		if intKey > len(node) {
			if !recursive {
				return nil, fmt.Errorf("%w: %d > %d", ErrIndexOutOfBounds, intKey, len(node))
			}
			// Security: instead of allocating a giant slice of length intKey+1,
			// represent a sparse numeric array as an *Object matching PHP's
			// json_encode output for sparse arrays in O(len(node)) memory!
			obj := sliceToObject(node)
			if err := b.chargeNode(16 + len(key)); err != nil {
				return nil, err
			}
			updated, err := pointerAddInPlace(nil, rest, value, flags, b, depth+1)
			if err != nil {
				return nil, err
			}
			obj.Set(strconv.Itoa(intKey), updated)
			return obj, nil
		}

		if intKey == len(node) {
			if len(rest) > 0 && !recursive {
				return nil, fmt.Errorf("%w: %s", ErrNonExistentPath, rest[0])
			}
			updated, err := pointerAddInPlace(nil, rest, value, flags, b, depth+1)
			if err != nil {
				return nil, err
			}
			if err := b.chargeNode(8); err != nil {
				return nil, err
			}
			return append(node, updated), nil
		}

		// Descend into existing array element (len(rest) > 0 and intKey < len(node)).
		updated, err := pointerAddInPlace(node[intKey], rest, value, flags, b, depth+1)
		if err != nil {
			return nil, err
		}
		node[intKey] = updated
		return node, nil

	default:
		// Scalar holder cannot be traversed as an object or array.
		return nil, fmt.Errorf("%w: cannot traverse scalar with key %q", ErrInvalidArrayIndex, key)
	}
}

func pointerAddIntoNil(key string, rest []string, value any, flags PointerFlag, b *budget, depth int) (any, error) {
	recursive := (flags & PointerRecursiveKeyCreation) != 0
	if !recursive {
		return nil, fmt.Errorf("%w: %s", ErrNonExistentPath, key)
	}
	intKey, isInt := parsePHPIntKey(key)
	// Match PHP JsonPointer.php:123:
	// when $ref === null and ($intKey === false || $intKey !== 0), create stdClass!
	if !isInt || intKey != 0 {
		obj := NewObject()
		if err := b.chargeNode(16 + len(key)); err != nil {
			return nil, err
		}
		updated, err := pointerAddInPlace(nil, rest, value, flags, b, depth+1)
		if err != nil {
			return nil, err
		}
		obj.Set(key, updated)
		return obj, nil
	}
	// $intKey === 0 with RECURSIVE_KEY_CREATION creates an array.
	if err := b.chargeNode(16); err != nil {
		return nil, err
	}
	updated, err := pointerAddInPlace(nil, rest, value, flags, b, depth+1)
	if err != nil {
		return nil, err
	}
	return []any{updated}, nil
}

func sliceToObject(arr []any) *Object {
	obj := &Object{
		entries: make([]Entry, 0, len(arr)),
		index:   make(map[string]int, len(arr)),
	}
	for i, v := range arr {
		obj.Set(strconv.Itoa(i), v)
	}
	return obj
}

// PointerRemove removes the value at segments from a copy of doc, returning
// (updatedDoc, removedValue, err). The caller's doc is never mutated.
// PHP equivalent: JsonPointer::remove.
func PointerRemove(doc any, segments []string, flags PointerFlag, opts ...PointerOption) (any, any, error) {
	cfg, err := resolvePointerConfig(opts)
	if err != nil {
		return nil, nil, err
	}
	if len(segments) > cfg.limits.MaxDepth {
		return nil, nil, ErrMaxDepthExceeded
	}
	b := newBudget(cfg.limits)
	normDoc, err := normalizeValue(doc, b, 0)
	if err != nil {
		return nil, nil, err
	}
	return pointerRemoveInPlace(normDoc, segments, flags, 0, cfg.limits)
}

func pointerRemoveInPlace(holder any, segments []string, flags PointerFlag, depth int, limits Limits) (any, any, error) {
	if depth > limits.MaxDepth {
		return nil, nil, ErrMaxDepthExceeded
	}
	if len(segments) == 0 {
		return holder, holder, nil
	}

	key := segments[0]
	rest := segments[1:]

	switch node := holder.(type) {
	case *Object:
		if node == nil {
			return nil, nil, fmt.Errorf("%w: %s", ErrKeyNotFound, key)
		}
		val, ok := node.Get(key)
		if !ok {
			return nil, nil, fmt.Errorf("%w: %s", ErrKeyNotFound, key)
		}
		if len(rest) == 0 {
			node.Delete(key)
			return node, val, nil
		}
		updated, removed, err := pointerRemoveInPlace(val, rest, flags, depth+1, limits)
		if err != nil {
			return nil, nil, err
		}
		node.Set(key, updated)
		return node, removed, nil

	case []any:
		idx, ok := parseArrayIndexStrict(key)
		if !ok || idx < 0 || idx >= len(node) {
			return nil, nil, fmt.Errorf("%w: %s", ErrKeyNotFound, key)
		}
		if len(rest) == 0 {
			removed := node[idx]
			out := make([]any, 0, len(node)-1)
			out = append(out, node[:idx]...)
			out = append(out, node[idx+1:]...)
			return out, removed, nil
		}
		updated, removed, err := pointerRemoveInPlace(node[idx], rest, flags, depth+1, limits)
		if err != nil {
			return nil, nil, err
		}
		node[idx] = updated
		return node, removed, nil

	default:
		return nil, nil, fmt.Errorf("%w: %s", ErrKeyNotFound, key)
	}
}

// parseArrayIndexStrict parses an RFC 6901 array index: "0" or [1-9][0-9]*.
// Leading zeros (such as "00" or "01"), signs, and whitespace are rejected.
func parseArrayIndexStrict(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	if s == "0" {
		return 0, true
	}
	if s[0] < '1' || s[0] > '9' {
		return 0, false
	}
	for i := 1; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// parsePHPIntKey parses an array index matching RFC 6901 non-negative indices
// plus negative integers (so callers get ErrNegativeIndex rather than
// ErrInvalidArrayIndex for "-1"). Rejects leading zeros ("01", "-01"),
// signs like "+1", and whitespace.
func parsePHPIntKey(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	if strings.HasPrefix(s, "-") {
		if len(s) == 1 {
			return 0, false
		}
		rest := s[1:]
		if rest == "0" || rest[0] < '1' || rest[0] > '9' {
			return 0, false
		}
		for i := 1; i < len(rest); i++ {
			if rest[i] < '0' || rest[i] > '9' {
				return 0, false
			}
		}
		n, err := strconv.Atoi(s)
		if err != nil {
			return 0, false
		}
		return n, true
	}
	return parseArrayIndexStrict(s)
}

// phpURLEncode reproduces PHP's urlencode() byte-for-byte:
// ASCII alphanumerics and '-', '_', '.' pass through, ' ' becomes '+', and all
// other bytes are encoded as uppercase %XX.
func phpURLEncode(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.':
			b.WriteByte(c)
		case c == ' ':
			b.WriteByte('+')
		default:
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0x0F])
		}
	}
	return b.String()
}

// phpURLDecode reproduces PHP's urldecode() byte-for-byte:
// '+' becomes ' ', valid %XX sequences decode case-insensitively, and malformed
// '%' sequences are kept literal.
func phpURLDecode(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '+' {
			b.WriteByte(' ')
		} else if c == '%' && i+2 < len(s) {
			hi, ok1 := fromHex(s[i+1])
			lo, ok2 := fromHex(s[i+2])
			if ok1 && ok2 {
				b.WriteByte((hi << 4) | lo)
				i += 2
				continue
			}
			b.WriteByte(c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func fromHex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}
