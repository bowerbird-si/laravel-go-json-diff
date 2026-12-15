package jsondiff

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Entry represents a single key-value pair in an ordered JSON [*Object].
type Entry struct {
	Key   string
	Value any
}

// Object is an ordered JSON object that preserves key insertion order during
// diffing, key-order rearrangement, and JSON marshaling.
// PHP equivalent: stdClass as returned by json_decode.
type Object struct {
	entries []Entry
	index   map[string]int
}

// NewObject creates an empty ordered JSON [*Object].
func NewObject() *Object {
	return &Object{
		index: make(map[string]int),
	}
}

// NewObjectFromEntries builds an [*Object] from key-value entries in order.
// Duplicate keys update the existing slot in place, keeping the first-seen
// position (matching PHP json_decode).
func NewObjectFromEntries(entries ...Entry) *Object {
	o := &Object{
		entries: make([]Entry, 0, len(entries)),
		index:   make(map[string]int, len(entries)),
	}
	for _, e := range entries {
		o.Set(e.Key, e.Value)
	}
	return o
}

// Len returns the number of members in o.
func (o *Object) Len() int {
	if o == nil {
		return 0
	}
	return len(o.entries)
}

// Has reports whether key is present in o (including when its value is nil).
func (o *Object) Has(key string) bool {
	if o == nil || o.index == nil {
		return false
	}
	_, ok := o.index[key]
	return ok
}

// Get returns the value for key and whether key was present.
func (o *Object) Get(key string) (any, bool) {
	if o == nil || o.index == nil {
		return nil, false
	}
	idx, ok := o.index[key]
	if !ok {
		return nil, false
	}
	return o.entries[idx].Value, true
}

// Set sets key to value. If key already exists, its value is updated in place
// while preserving key order; otherwise key is appended.
func (o *Object) Set(key string, value any) {
	if o.index == nil {
		o.index = make(map[string]int)
	}
	if idx, ok := o.index[key]; ok {
		o.entries[idx].Value = value
		return
	}
	o.index[key] = len(o.entries)
	o.entries = append(o.entries, Entry{Key: key, Value: value})
}

// Delete removes key from o if present and reports whether it existed.
func (o *Object) Delete(key string) bool {
	if o == nil || o.index == nil {
		return false
	}
	idx, ok := o.index[key]
	if !ok {
		return false
	}
	o.entries = append(o.entries[:idx], o.entries[idx+1:]...)
	delete(o.index, key)
	for i := idx; i < len(o.entries); i++ {
		o.index[o.entries[i].Key] = i
	}
	return true
}

// Keys returns a copy of o's keys in insertion order.
func (o *Object) Keys() []string {
	if o == nil || len(o.entries) == 0 {
		return nil
	}
	out := make([]string, len(o.entries))
	for i, e := range o.entries {
		out[i] = e.Key
	}
	return out
}

// Entries returns a shallow copy of o's entries in insertion order.
func (o *Object) Entries() []Entry {
	if o == nil || len(o.entries) == 0 {
		return nil
	}
	out := make([]Entry, len(o.entries))
	copy(out, o.entries)
	return out
}

// ToMap converts o into a plain Go map[string]any recursively.
func (o *Object) ToMap() map[string]any {
	if o == nil {
		return nil
	}
	m := make(map[string]any, len(o.entries))
	for _, e := range o.entries {
		m[e.Key] = toPlainValue(e.Value)
	}
	return m
}

func toPlainValue(v any) any {
	switch x := v.(type) {
	case *Object:
		return x.ToMap()
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = toPlainValue(item)
		}
		return out
	default:
		return v
	}
}

// Clone returns a deep copy of o bounded by [DefaultLimits].
func (o *Object) Clone() (*Object, error) {
	return o.CloneWithLimits(DefaultLimits())
}

// CloneWithLimits returns a deep copy of o bounded by limits.
func (o *Object) CloneWithLimits(limits Limits) (*Object, error) {
	if err := limits.Validate(); err != nil {
		return nil, err
	}
	if o == nil {
		return nil, nil
	}
	b := newBudget(limits)
	cloned, err := cloneValue(o, b, 0)
	if err != nil {
		return nil, err
	}
	return cloned.(*Object), nil
}

// MarshalJSON encodes o as a JSON object preserving its exact key order without
// escaping HTML characters (<, >, &).
func (o *Object) MarshalJSON() ([]byte, error) {
	if o == nil {
		return []byte("null"), nil
	}
	var buf bytes.Buffer
	if err := writeJSONValue(&buf, o, 0, DefaultMaxDepth*4); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// UnmarshalJSON decodes a JSON object into o while preserving key order and
// enforcing [DefaultLimits].
func (o *Object) UnmarshalJSON(data []byte) error {
	v, err := ParseJSON(data)
	if err != nil {
		return err
	}
	if v == nil {
		o.entries = nil
		o.index = make(map[string]int)
		return nil
	}
	obj, ok := v.(*Object)
	if !ok {
		return fmt.Errorf("%w: expected JSON object", ErrInvalidJSON)
	}
	o.entries = obj.entries
	o.index = obj.index
	return nil
}

// MarshalJSON encodes any jsondiff value (including [*Object], []any, primitives,
// and [*Patch]) into compact JSON preserving [*Object] key order without HTML
// escaping.
func MarshalJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	if err := writeJSONValue(&buf, v, 0, DefaultMaxDepth*4); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeJSONValue(buf *bytes.Buffer, v any, depth, maxDepth int) error {
	if depth > maxDepth {
		return ErrMaxDepthExceeded
	}
	switch x := v.(type) {
	case nil:
		buf.WriteString("null")
		return nil
	case bool:
		if x {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
		return nil
	case string:
		writeJSONString(buf, x)
		return nil
	case int:
		buf.WriteString(strconv.FormatInt(int64(x), 10))
		return nil
	case int64:
		buf.WriteString(strconv.FormatInt(x, 10))
		return nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return ErrInvalidValue
		}
		b, err := json.Marshal(x)
		if err != nil {
			return err
		}
		buf.Write(b)
		if !bytes.ContainsAny(b, ".eE") {
			buf.WriteString(".0")
		}
		return nil
	case json.Number:
		parsed, err := parseJSONNumber(x.String())
		if err != nil {
			return err
		}
		return writeJSONValue(buf, parsed, depth, maxDepth)
	case *Object:
		if x == nil {
			buf.WriteString("null")
			return nil
		}
		buf.WriteByte('{')
		for i, e := range x.entries {
			if i > 0 {
				buf.WriteByte(',')
			}
			writeJSONString(buf, e.Key)
			buf.WriteByte(':')
			if err := writeJSONValue(buf, e.Value, depth+1, maxDepth); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
		return nil
	case []any:
		if x == nil {
			buf.WriteString("[]")
			return nil
		}
		buf.WriteByte('[')
		for i, item := range x {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeJSONValue(buf, item, depth+1, maxDepth); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
		return nil
	case map[string]any:
		if x == nil {
			buf.WriteString("null")
			return nil
		}
		keys := slices.Sorted(maps.Keys(x))
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			writeJSONString(buf, k)
			buf.WriteByte(':')
			if err := writeJSONValue(buf, x[k], depth+1, maxDepth); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
		return nil
	default:
		var tmp bytes.Buffer
		enc := json.NewEncoder(&tmp)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(v); err != nil {
			return err
		}
		b := bytes.TrimSuffix(tmp.Bytes(), []byte{'\n'})
		buf.Write(b)
		return nil
	}
}

func writeJSONString(buf *bytes.Buffer, s string) {
	var tmp bytes.Buffer
	enc := json.NewEncoder(&tmp)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	b := bytes.TrimSuffix(tmp.Bytes(), []byte{'\n'})
	buf.Write(b)
}

// ParseOption configures [ParseJSON].
type ParseOption func(*parseConfig)

type parseConfig struct {
	limits Limits
}

// WithParseLimits sets custom resource [Limits] for [ParseJSON].
func WithParseLimits(limits Limits) ParseOption {
	return func(cfg *parseConfig) {
		cfg.limits = limits
	}
}

// ParseJSON decodes raw JSON bytes into the jsondiff value model:
//   - JSON objects become [*Object] preserving exact key order;
//   - JSON arrays become []any;
//   - JSON integers fitting in int64 without decimal/exponent become int64,
//     matching PHP's json_decode int vs float distinction;
//   - fractional or large numbers become float64;
//   - booleans, strings, and null become bool, string, and nil.
//
// Input size, container depth, and node count are enforced via [Limits].
// Trailing tokens after the root JSON value are rejected.
func ParseJSON(data []byte, opts ...ParseOption) (any, error) {
	cfg := parseConfig{limits: DefaultLimits()}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if err := cfg.limits.Validate(); err != nil {
		return nil, err
	}
	return parseJSONWithLimits(data, cfg.limits)
}

func parseJSONWithLimits(data []byte, limits Limits) (any, error) {
	if len(data) > limits.MaxDocumentBytes {
		return nil, ErrDocumentTooLarge
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()

	b := newBudget(limits)
	val, err := decodeTokenValue(dec, b, 0)
	if err != nil {
		return nil, err
	}

	// Ensure no trailing non-whitespace tokens follow the root value.
	if tok, err := dec.Token(); err != io.EOF {
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
		}
		return nil, fmt.Errorf("%w: unexpected trailing token %v", ErrInvalidJSON, tok)
	}
	return val, nil
}

func decodeTokenValue(dec *json.Decoder, b *budget, depth int) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
	}
	return decodeFromToken(dec, tok, b, depth)
}

func decodeFromToken(dec *json.Decoder, tok json.Token, b *budget, depth int) (any, error) {
	switch t := tok.(type) {
	case json.Delim:
		nextDepth := depth + 1
		if err := b.checkDepth(nextDepth); err != nil {
			return nil, err
		}
		if err := b.chargeNode(16); err != nil {
			return nil, err
		}
		switch t {
		case '{':
			obj := NewObject()
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return nil, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
				}
				key, ok := keyTok.(string)
				if !ok {
					return nil, fmt.Errorf("%w: expected string object key", ErrInvalidJSON)
				}
				if err := b.chargeBytes(len(key)); err != nil {
					return nil, err
				}
				val, err := decodeTokenValue(dec, b, nextDepth)
				if err != nil {
					return nil, err
				}
				obj.Set(key, val)
			}
			endTok, err := dec.Token()
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
			}
			if endDelim, ok := endTok.(json.Delim); !ok || endDelim != '}' {
				return nil, fmt.Errorf("%w: expected '}'", ErrInvalidJSON)
			}
			return obj, nil
		case '[':
			arr := make([]any, 0)
			for dec.More() {
				val, err := decodeTokenValue(dec, b, nextDepth)
				if err != nil {
					return nil, err
				}
				arr = append(arr, val)
			}
			endTok, err := dec.Token()
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
			}
			if endDelim, ok := endTok.(json.Delim); !ok || endDelim != ']' {
				return nil, fmt.Errorf("%w: expected ']'", ErrInvalidJSON)
			}
			return arr, nil
		default:
			return nil, fmt.Errorf("%w: unexpected delimiter %q", ErrInvalidJSON, t)
		}
	case json.Number:
		if err := b.chargeNode(len(t) + 8); err != nil {
			return nil, err
		}
		return parseJSONNumber(t.String())
	case string:
		if err := b.chargeNode(len(t) + 8); err != nil {
			return nil, err
		}
		return t, nil
	case bool:
		if err := b.chargeNode(8); err != nil {
			return nil, err
		}
		return t, nil
	case nil:
		if err := b.chargeNode(8); err != nil {
			return nil, err
		}
		return nil, nil
	default:
		return nil, fmt.Errorf("%w: unexpected token %T", ErrInvalidJSON, tok)
	}
}

// parseJSONNumber matches PHP's json_decode numeric typing:
// integer tokens (no '.', 'e', or 'E') that fit in int64 become int64;
// fractional, exponential, or out-of-range integer tokens become float64.
func parseJSONNumber(raw string) (any, error) {
	if !strings.ContainsAny(raw, ".eE") {
		if i, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return i, nil
		}
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, fmt.Errorf("%w: invalid number %q", ErrInvalidJSON, raw)
	}
	return f, nil
}

// normalizeValue converts arbitrary Go JSON-compatible values into the canonical
// jsondiff value model (*Object, []any, string, bool, int64, float64, nil)
// while enforcing depth, node count, and byte limits, and deep-copying
// containers so caller data is never mutated.
func normalizeValue(v any, b *budget, depth int) (any, error) {
	switch x := v.(type) {
	case nil:
		if err := b.chargeNode(8); err != nil {
			return nil, err
		}
		return nil, nil
	case bool:
		if err := b.chargeNode(8); err != nil {
			return nil, err
		}
		return x, nil
	case string:
		if err := b.chargeNode(len(x) + 8); err != nil {
			return nil, err
		}
		return x, nil
	case int:
		if err := b.chargeNode(8); err != nil {
			return nil, err
		}
		return int64(x), nil
	case int8:
		if err := b.chargeNode(8); err != nil {
			return nil, err
		}
		return int64(x), nil
	case int16:
		if err := b.chargeNode(8); err != nil {
			return nil, err
		}
		return int64(x), nil
	case int32:
		if err := b.chargeNode(8); err != nil {
			return nil, err
		}
		return int64(x), nil
	case int64:
		if err := b.chargeNode(8); err != nil {
			return nil, err
		}
		return x, nil
	case uint:
		if err := b.chargeNode(8); err != nil {
			return nil, err
		}
		if uint64(x) <= math.MaxInt64 {
			return int64(x), nil
		}
		return float64(x), nil
	case uint8:
		if err := b.chargeNode(8); err != nil {
			return nil, err
		}
		return int64(x), nil
	case uint16:
		if err := b.chargeNode(8); err != nil {
			return nil, err
		}
		return int64(x), nil
	case uint32:
		if err := b.chargeNode(8); err != nil {
			return nil, err
		}
		return int64(x), nil
	case uint64:
		if err := b.chargeNode(8); err != nil {
			return nil, err
		}
		if x <= math.MaxInt64 {
			return int64(x), nil
		}
		return float64(x), nil
	case float32:
		f := float64(x)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, ErrInvalidValue
		}
		if err := b.chargeNode(8); err != nil {
			return nil, err
		}
		return f, nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return nil, ErrInvalidValue
		}
		if err := b.chargeNode(8); err != nil {
			return nil, err
		}
		return x, nil
	case json.Number:
		if err := b.chargeNode(len(x) + 8); err != nil {
			return nil, err
		}
		return parseJSONNumber(x.String())
	case *Object:
		if x == nil {
			if err := b.chargeNode(8); err != nil {
				return nil, err
			}
			return nil, nil
		}
		nextDepth := depth + 1
		if err := b.checkDepth(nextDepth); err != nil {
			return nil, err
		}
		if err := b.chargeNode(16); err != nil {
			return nil, err
		}
		out := &Object{
			entries: make([]Entry, 0, len(x.entries)),
			index:   make(map[string]int, len(x.entries)),
		}
		for _, e := range x.entries {
			if err := b.chargeBytes(len(e.Key)); err != nil {
				return nil, err
			}
			cv, err := normalizeValue(e.Value, b, nextDepth)
			if err != nil {
				return nil, err
			}
			out.Set(e.Key, cv)
		}
		return out, nil
	case map[string]any:
		if x == nil {
			if err := b.chargeNode(8); err != nil {
				return nil, err
			}
			return nil, nil
		}
		nextDepth := depth + 1
		if err := b.checkDepth(nextDepth); err != nil {
			return nil, err
		}
		if err := b.chargeNode(16); err != nil {
			return nil, err
		}
		keys := slices.Sorted(maps.Keys(x))
		out := &Object{
			entries: make([]Entry, 0, len(keys)),
			index:   make(map[string]int, len(keys)),
		}
		for _, k := range keys {
			if err := b.chargeBytes(len(k)); err != nil {
				return nil, err
			}
			cv, err := normalizeValue(x[k], b, nextDepth)
			if err != nil {
				return nil, err
			}
			out.Set(k, cv)
		}
		return out, nil
	case []any:
		if x == nil {
			if err := b.chargeNode(8); err != nil {
				return nil, err
			}
			return nil, nil
		}
		nextDepth := depth + 1
		if err := b.checkDepth(nextDepth); err != nil {
			return nil, err
		}
		if err := b.chargeNode(16); err != nil {
			return nil, err
		}
		out := make([]any, len(x))
		for i, item := range x {
			cv, err := normalizeValue(item, b, nextDepth)
			if err != nil {
				return nil, err
			}
			out[i] = cv
		}
		return out, nil
	default:
		return nil, fmt.Errorf("%w: %T", ErrInvalidValue, v)
	}
}

// cloneValue deep-copies an already-normalized value under budget b.
func cloneValue(v any, b *budget, depth int) (any, error) {
	return normalizeValue(v, b, depth)
}

// strictEqual implements PHP's strict scalar comparison (===) for normalized
// scalar values.
func strictScalarEqual(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	switch x := a.(type) {
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case int64:
		y, ok := b.(int64)
		return ok && x == y
	case float64:
		y, ok := b.(float64)
		return ok && x == y
	default:
		return false
	}
}

func isContainer(v any) bool {
	switch x := v.(type) {
	case *Object:
		return x != nil
	case []any:
		return x != nil
	default:
		return false
	}
}
