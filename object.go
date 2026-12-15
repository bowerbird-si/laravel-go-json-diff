package jsondiff

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Entry represents a single key-value pair in an ordered JSON [*Object].
type Entry struct {
	Key   string
	Value any
}

// Object is an ordered JSON object that preserves key insertion order during
// diffing, key-order rearrangement, and JSON marshaling.
//
// An [*Object] is not safe for concurrent mutation without external
// synchronization.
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
// while preserving key order; otherwise key is appended. Calling Set on a nil
// receiver is a no-op.
func (o *Object) Set(key string, value any) {
	if o == nil {
		return
	}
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

// insertAt restores (key, value) at position idx, preserving exact key order
// for transactional rollback. If key already exists, its value is updated in
// place.
func (o *Object) insertAt(idx int, key string, value any) {
	if o == nil {
		return
	}
	if o.index == nil {
		o.index = make(map[string]int)
	}
	if existing, ok := o.index[key]; ok {
		o.entries[existing].Value = value
		return
	}
	if idx < 0 {
		idx = 0
	}
	if idx > len(o.entries) {
		idx = len(o.entries)
	}
	o.entries = append(o.entries, Entry{})
	copy(o.entries[idx+1:], o.entries[idx:])
	o.entries[idx] = Entry{Key: key, Value: value}
	for i := idx; i < len(o.entries); i++ {
		o.index[o.entries[i].Key] = i
	}
}

// deleteBatch removes every key in doomed in a single O(len(o.entries)) pass.
func (o *Object) deleteBatch(doomed map[string]struct{}) {
	if o == nil || len(doomed) == 0 || len(o.entries) == 0 {
		return
	}
	kept := o.entries[:0]
	for _, e := range o.entries {
		if _, drop := doomed[e.Key]; drop {
			delete(o.index, e.Key)
			continue
		}
		o.index[e.Key] = len(kept)
		kept = append(kept, e)
	}
	clear(o.entries[len(kept):])
	o.entries = kept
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

// ToMap converts o into a plain Go map[string]any recursively. To guard against
// caller-constructed cycles, conversion stops with nil if nesting exceeds
// [DefaultMaxDepth] or node count exceeds [DefaultMaxNodes]; use
// [Object.ToMapWithLimits] to receive typed errors on oversized or cyclic inputs.
func (o *Object) ToMap() map[string]any {
	m, err := o.ToMapWithLimits(DefaultLimits())
	if err != nil {
		return nil
	}
	return m
}

// ToMapWithLimits converts o into a plain Go map[string]any recursively while
// enforcing limits on nesting depth, node count, and bytes.
func (o *Object) ToMapWithLimits(limits Limits) (map[string]any, error) {
	if err := limits.Validate(); err != nil {
		return nil, err
	}
	if o == nil {
		return nil, nil
	}
	b := newBudget(limits)
	v, err := toPlainValueBounded(o, b, 0)
	if err != nil {
		return nil, err
	}
	return v.(map[string]any), nil
}

func toPlainValueBounded(v any, b *budget, depth int) (any, error) {
	switch x := v.(type) {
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
		remaining := len(x.entries)
		if err := b.reserveChildren(remaining); err != nil {
			return nil, err
		}
		defer func() { b.unreserveChildren(remaining) }()
		m := make(map[string]any, len(x.entries))
		for _, e := range x.entries {
			b.unreserveChildren(1)
			remaining--
			if err := b.chargeBytes(len(e.Key)); err != nil {
				return nil, err
			}
			cv, err := toPlainValueBounded(e.Value, b, nextDepth)
			if err != nil {
				return nil, err
			}
			m[e.Key] = cv
		}
		return m, nil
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
		remaining := len(x)
		if err := b.reserveChildren(remaining); err != nil {
			return nil, err
		}
		defer func() { b.unreserveChildren(remaining) }()
		out := make([]any, len(x))
		for i, item := range x {
			b.unreserveChildren(1)
			remaining--
			cv, err := toPlainValueBounded(item, b, nextDepth)
			if err != nil {
				return nil, err
			}
			out[i] = cv
		}
		return out, nil
	case string:
		if err := b.chargeNode(len(x) + 8); err != nil {
			return nil, err
		}
		return x, nil
	case nil, bool, int, int64, float64:
		if err := b.chargeNode(8); err != nil {
			return nil, err
		}
		return v, nil
	default:
		return nil, fmt.Errorf("%w: %T", ErrInvalidValue, v)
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
// escaping HTML characters (<, >, &), bounded by [DefaultLimits].
func (o *Object) MarshalJSON() ([]byte, error) {
	if o == nil {
		return []byte("null"), nil
	}
	return MarshalJSONWithLimits(o, DefaultLimits())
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
// escaping, bounded by [DefaultLimits].
func MarshalJSON(v any) ([]byte, error) {
	return MarshalJSONWithLimits(v, DefaultLimits())
}

// MarshalJSONWithLimits encodes v into compact JSON while enforcing limits on
// nesting depth, node count, and serialized output byte length. Unsupported Go
// types return [ErrInvalidValue].
func MarshalJSONWithLimits(v any, limits Limits) ([]byte, error) {
	if err := limits.Validate(); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	b := newBudget(limits)
	if p, ok := v.(*Patch); ok {
		if err := writePatchJSON(&buf, p, b); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}
	if err := writeJSONValue(&buf, v, b, 0); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// writePatchJSON streams a *Patch directly to JSON without materializing an
// intermediate Export() slice, enforcing MaxPatchOps, MaxDepth, MaxNodes, and
// MaxDocumentBytes incrementally.
func writePatchJSON(buf *bytes.Buffer, p *Patch, b *budget) error {
	maxBytes := b.limits.MaxDocumentBytes
	if p == nil {
		if err := b.chargeNode(2); err != nil {
			return err
		}
		return appendBoundedString(buf, "[]", maxBytes)
	}
	if p.buildErr != nil {
		return p.buildErr
	}
	if len(p.operations) > b.limits.MaxPatchOps {
		return ErrMaxPatchOpsExceeded
	}
	if err := b.checkDepth(1); err != nil {
		return err
	}
	if err := b.chargeNode(2); err != nil {
		return err
	}
	remaining := len(p.operations)
	if err := b.reserveChildren(remaining); err != nil {
		return err
	}
	defer func() { b.unreserveChildren(remaining) }()

	if err := appendBoundedByte(buf, '[', maxBytes); err != nil {
		return err
	}
	for i, op := range p.operations {
		b.unreserveChildren(1)
		remaining--
		if i > 0 {
			if err := appendBoundedByte(buf, ',', maxBytes); err != nil {
				return err
			}
		}
		if err := b.checkDepth(2); err != nil {
			return err
		}
		if err := b.chargeNode(2); err != nil {
			return err
		}
		if err := appendBoundedString(buf, `{"op":`, maxBytes); err != nil {
			return err
		}
		if err := b.chargeNode(len(op.Op) + 6); err != nil {
			return err
		}
		if err := writeJSONString(buf, string(op.Op), maxBytes); err != nil {
			return err
		}
		if err := appendBoundedString(buf, `,"path":`, maxBytes); err != nil {
			return err
		}
		if err := b.chargeNode(len(op.Path) + 8); err != nil {
			return err
		}
		if err := writeJSONString(buf, op.Path, maxBytes); err != nil {
			return err
		}
		if op.From != "" || op.Op == OpMove || op.Op == OpCopy {
			if err := appendBoundedString(buf, `,"from":`, maxBytes); err != nil {
				return err
			}
			if err := b.chargeNode(len(op.From) + 8); err != nil {
				return err
			}
			if err := writeJSONString(buf, op.From, maxBytes); err != nil {
				return err
			}
		}
		if op.HasValue {
			if err := appendBoundedString(buf, `,"value":`, maxBytes); err != nil {
				return err
			}
			if err := b.chargeBytes(9); err != nil {
				return err
			}
			if err := writeJSONValue(buf, op.Value, b, 2); err != nil {
				return err
			}
		}
		if err := appendBoundedByte(buf, '}', maxBytes); err != nil {
			return err
		}
	}
	return appendBoundedByte(buf, ']', maxBytes)
}

func appendBoundedByte(buf *bytes.Buffer, c byte, maxBytes int) error {
	if buf.Len()+1 > maxBytes {
		return ErrDocumentTooLarge
	}
	buf.WriteByte(c)
	return nil
}

func appendBoundedString(buf *bytes.Buffer, s string, maxBytes int) error {
	if len(s) > maxBytes || buf.Len() > maxBytes-len(s) {
		return ErrDocumentTooLarge
	}
	buf.WriteString(s)
	return nil
}

func appendBoundedBytes(buf *bytes.Buffer, p []byte, maxBytes int) error {
	if len(p) > maxBytes || buf.Len() > maxBytes-len(p) {
		return ErrDocumentTooLarge
	}
	buf.Write(p)
	return nil
}

func writeJSONValue(buf *bytes.Buffer, v any, b *budget, depth int) error {
	maxBytes := b.limits.MaxDocumentBytes
	switch x := v.(type) {
	case nil:
		if err := b.chargeNode(4); err != nil {
			return err
		}
		return appendBoundedString(buf, "null", maxBytes)
	case bool:
		if err := b.chargeNode(5); err != nil {
			return err
		}
		if x {
			return appendBoundedString(buf, "true", maxBytes)
		}
		return appendBoundedString(buf, "false", maxBytes)
	case string:
		if err := b.chargeNode(len(x) + 2); err != nil {
			return err
		}
		return writeJSONString(buf, x, maxBytes)
	case int:
		if err := b.chargeNode(8); err != nil {
			return err
		}
		return appendBoundedString(buf, strconv.FormatInt(int64(x), 10), maxBytes)
	case int8:
		if err := b.chargeNode(8); err != nil {
			return err
		}
		return appendBoundedString(buf, strconv.FormatInt(int64(x), 10), maxBytes)
	case int16:
		if err := b.chargeNode(8); err != nil {
			return err
		}
		return appendBoundedString(buf, strconv.FormatInt(int64(x), 10), maxBytes)
	case int32:
		if err := b.chargeNode(8); err != nil {
			return err
		}
		return appendBoundedString(buf, strconv.FormatInt(int64(x), 10), maxBytes)
	case int64:
		if err := b.chargeNode(8); err != nil {
			return err
		}
		return appendBoundedString(buf, strconv.FormatInt(x, 10), maxBytes)
	case uint:
		if err := b.chargeNode(8); err != nil {
			return err
		}
		return appendBoundedString(buf, strconv.FormatUint(uint64(x), 10), maxBytes)
	case uint8:
		if err := b.chargeNode(8); err != nil {
			return err
		}
		return appendBoundedString(buf, strconv.FormatUint(uint64(x), 10), maxBytes)
	case uint16:
		if err := b.chargeNode(8); err != nil {
			return err
		}
		return appendBoundedString(buf, strconv.FormatUint(uint64(x), 10), maxBytes)
	case uint32:
		if err := b.chargeNode(8); err != nil {
			return err
		}
		return appendBoundedString(buf, strconv.FormatUint(uint64(x), 10), maxBytes)
	case uint64:
		if err := b.chargeNode(8); err != nil {
			return err
		}
		return appendBoundedString(buf, strconv.FormatUint(x, 10), maxBytes)
	case float32:
		f := float64(x)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return ErrInvalidValue
		}
		if err := b.chargeNode(16); err != nil {
			return err
		}
		raw, err := json.Marshal(f)
		if err != nil {
			return err
		}
		if err := appendBoundedBytes(buf, raw, maxBytes); err != nil {
			return err
		}
		if !bytes.ContainsAny(raw, ".eE") {
			return appendBoundedString(buf, ".0", maxBytes)
		}
		return nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return ErrInvalidValue
		}
		if err := b.chargeNode(16); err != nil {
			return err
		}
		raw, err := json.Marshal(x)
		if err != nil {
			return err
		}
		if err := appendBoundedBytes(buf, raw, maxBytes); err != nil {
			return err
		}
		if !bytes.ContainsAny(raw, ".eE") {
			return appendBoundedString(buf, ".0", maxBytes)
		}
		return nil
	case json.Number:
		parsed, err := parseJSONNumber(x.String())
		if err != nil {
			return err
		}
		return writeJSONValue(buf, parsed, b, depth)
	case *Object:
		if x == nil {
			if err := b.chargeNode(4); err != nil {
				return err
			}
			return appendBoundedString(buf, "null", maxBytes)
		}
		nextDepth := depth + 1
		if err := b.checkDepth(nextDepth); err != nil {
			return err
		}
		if err := b.chargeNode(2); err != nil {
			return err
		}
		remaining := len(x.entries)
		if err := b.reserveChildren(remaining); err != nil {
			return err
		}
		defer func() { b.unreserveChildren(remaining) }()
		if err := appendBoundedByte(buf, '{', maxBytes); err != nil {
			return err
		}
		for i, e := range x.entries {
			b.unreserveChildren(1)
			remaining--
			if i > 0 {
				if err := appendBoundedByte(buf, ',', maxBytes); err != nil {
					return err
				}
			}
			if err := b.chargeBytes(len(e.Key) + 3); err != nil {
				return err
			}
			if err := writeJSONString(buf, e.Key, maxBytes); err != nil {
				return err
			}
			if err := appendBoundedByte(buf, ':', maxBytes); err != nil {
				return err
			}
			if err := writeJSONValue(buf, e.Value, b, nextDepth); err != nil {
				return err
			}
		}
		return appendBoundedByte(buf, '}', maxBytes)
	case []any:
		if x == nil {
			if err := b.chargeNode(2); err != nil {
				return err
			}
			return appendBoundedString(buf, "[]", maxBytes)
		}
		nextDepth := depth + 1
		if err := b.checkDepth(nextDepth); err != nil {
			return err
		}
		if err := b.chargeNode(2); err != nil {
			return err
		}
		remaining := len(x)
		if err := b.reserveChildren(remaining); err != nil {
			return err
		}
		defer func() { b.unreserveChildren(remaining) }()
		if err := appendBoundedByte(buf, '[', maxBytes); err != nil {
			return err
		}
		for i, item := range x {
			b.unreserveChildren(1)
			remaining--
			if i > 0 {
				if err := appendBoundedByte(buf, ',', maxBytes); err != nil {
					return err
				}
			}
			if err := writeJSONValue(buf, item, b, nextDepth); err != nil {
				return err
			}
		}
		return appendBoundedByte(buf, ']', maxBytes)
	case map[string]any:
		if x == nil {
			if err := b.chargeNode(4); err != nil {
				return err
			}
			return appendBoundedString(buf, "null", maxBytes)
		}
		nextDepth := depth + 1
		if err := b.checkDepth(nextDepth); err != nil {
			return err
		}
		if err := b.chargeNode(2); err != nil {
			return err
		}
		remaining := len(x)
		if err := b.reserveChildren(remaining); err != nil {
			return err
		}
		defer func() { b.unreserveChildren(remaining) }()
		keys := slices.Sorted(maps.Keys(x))
		if err := appendBoundedByte(buf, '{', maxBytes); err != nil {
			return err
		}
		for i, k := range keys {
			b.unreserveChildren(1)
			remaining--
			if i > 0 {
				if err := appendBoundedByte(buf, ',', maxBytes); err != nil {
					return err
				}
			}
			if err := b.chargeBytes(len(k) + 3); err != nil {
				return err
			}
			if err := writeJSONString(buf, k, maxBytes); err != nil {
				return err
			}
			if err := appendBoundedByte(buf, ':', maxBytes); err != nil {
				return err
			}
			if err := writeJSONValue(buf, x[k], b, nextDepth); err != nil {
				return err
			}
		}
		return appendBoundedByte(buf, '}', maxBytes)
	default:
		return fmt.Errorf("%w: %T", ErrInvalidValue, v)
	}
}

const jsonHexDigits = "0123456789abcdef"

// writeJSONString streams a JSON-escaped string directly into buf (matching
// encoding/json with SetEscapeHTML(false)) while enforcing maxBytes before
// every write so escaped expansion never exceeds MaxDocumentBytes.
func writeJSONString(buf *bytes.Buffer, s string, maxBytes int) error {
	if err := appendBoundedByte(buf, '"', maxBytes); err != nil {
		return err
	}
	for i := 0; i < len(s); {
		if b := s[i]; b < utf8.RuneSelf {
			switch b {
			case '"':
				if err := appendBoundedString(buf, `\"`, maxBytes); err != nil {
					return err
				}
			case '\\':
				if err := appendBoundedString(buf, `\\`, maxBytes); err != nil {
					return err
				}
			case '\b':
				if err := appendBoundedString(buf, `\b`, maxBytes); err != nil {
					return err
				}
			case '\f':
				if err := appendBoundedString(buf, `\f`, maxBytes); err != nil {
					return err
				}
			case '\n':
				if err := appendBoundedString(buf, `\n`, maxBytes); err != nil {
					return err
				}
			case '\r':
				if err := appendBoundedString(buf, `\r`, maxBytes); err != nil {
					return err
				}
			case '\t':
				if err := appendBoundedString(buf, `\t`, maxBytes); err != nil {
					return err
				}
			default:
				if b < 0x20 {
					var esc [6]byte
					esc[0] = '\\'
					esc[1] = 'u'
					esc[2] = '0'
					esc[3] = '0'
					esc[4] = jsonHexDigits[b>>4]
					esc[5] = jsonHexDigits[b&0x0f]
					if err := appendBoundedBytes(buf, esc[:], maxBytes); err != nil {
						return err
					}
				} else {
					if err := appendBoundedByte(buf, b, maxBytes); err != nil {
						return err
					}
				}
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			if err := appendBoundedString(buf, `\ufffd`, maxBytes); err != nil {
				return err
			}
			i++
			continue
		}
		if r == '\u2028' {
			if err := appendBoundedString(buf, `\u2028`, maxBytes); err != nil {
				return err
			}
			i += size
			continue
		}
		if r == '\u2029' {
			if err := appendBoundedString(buf, `\u2029`, maxBytes); err != nil {
				return err
			}
			i += size
			continue
		}
		if err := appendBoundedString(buf, s[i:i+size], maxBytes); err != nil {
			return err
		}
		i += size
	}
	return appendBoundedByte(buf, '"', maxBytes)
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
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("%w: invalid UTF-8", ErrInvalidJSON)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()

	b := newBudget(limits)
	val, err := decodeTokenValue(dec, b, 0)
	if err != nil {
		return nil, err
	}

	// Ensure no trailing non-whitespace tokens follow the root value.
	if _, err := dec.Token(); err != io.EOF {
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
		}
		return nil, fmt.Errorf("%w: unexpected trailing token", ErrInvalidJSON)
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
			return nil, fmt.Errorf("%w: unexpected delimiter", ErrInvalidJSON)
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
		return nil, fmt.Errorf("%w: unexpected token", ErrInvalidJSON)
	}
}

// parseJSONNumber matches PHP's json_decode numeric typing while rejecting
// numbers that lose decimal precision when converted to int64/float64:
//   - integer tokens (no '.', 'e', or 'E') fitting in int64 become exact int64;
//   - fractional, exponential, or out-of-range tokens become float64 only if
//     the shortest decimal representation of the IEEE-754 float64 matches the
//     canonical decimal value of raw without rounding loss;
//   - precision-losing tokens (e.g., 9007199254740993.0 or 1.00000000000000001)
//     are rejected with ErrInvalidJSON so RFC 6902 test preconditions cannot
//     falsely succeed due to silent rounding.
func parseJSONNumber(raw string) (any, error) {
	if !strings.ContainsAny(raw, ".eE") {
		if i, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return i, nil
		}
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, fmt.Errorf("%w: invalid number", ErrInvalidJSON)
	}
	rawNeg, rawDigits, rawExp, rawOK := canonicalDecimal(raw)
	fmtNeg, fmtDigits, fmtExp, fmtOK := canonicalDecimal(strconv.FormatFloat(f, 'g', -1, 64))
	if !rawOK || !fmtOK || rawNeg != fmtNeg || rawDigits != fmtDigits || rawExp != fmtExp {
		return nil, fmt.Errorf("%w: number precision exceeds IEEE-754 float64", ErrInvalidJSON)
	}
	return f, nil
}

// canonicalDecimal reduces a JSON number string in O(len(raw)) time and memory
// (with no arbitrary-precision allocation) to (neg, significantDigits, exp10)
// where value = (-1)^neg * 0.<significantDigits> * 10^(exp10+1). Zero is
// represented canonically as (false, "", 0, true).
func canonicalDecimal(raw string) (neg bool, digits string, exp int64, ok bool) {
	if len(raw) == 0 {
		return false, "", 0, false
	}
	i := 0
	if raw[i] == '-' {
		neg = true
		i++
	} else if raw[i] == '+' {
		i++
	}
	if i >= len(raw) {
		return false, "", 0, false
	}

	var buf strings.Builder
	buf.Grow(len(raw))
	intDigits := 0
	seenDot := false
	seenDigit := false
	for i < len(raw) {
		c := raw[i]
		if c >= '0' && c <= '9' {
			seenDigit = true
			buf.WriteByte(c)
			if !seenDot {
				intDigits++
			}
			i++
		} else if c == '.' && !seenDot {
			seenDot = true
			i++
		} else if c == 'e' || c == 'E' {
			i++
			break
		} else {
			return false, "", 0, false
		}
	}
	if !seenDigit {
		return false, "", 0, false
	}

	var expPart int64
	if i < len(raw) {
		expNeg := false
		if raw[i] == '-' {
			expNeg = true
			i++
		} else if raw[i] == '+' {
			i++
		}
		if i >= len(raw) {
			return false, "", 0, false
		}
		for i < len(raw) {
			c := raw[i]
			if c < '0' || c > '9' {
				return false, "", 0, false
			}
			// Clamp huge exponents safely; any non-zero number with |exp| > 10000
			// cannot match a finite IEEE-754 float64 anyway.
			if expPart < 1_000_000 {
				expPart = expPart*10 + int64(c-'0')
			}
			i++
		}
		if expNeg {
			expPart = -expPart
		}
	}

	s := buf.String()
	first := 0
	for first < len(s) && s[first] == '0' {
		first++
	}
	if first == len(s) {
		// Canonical zero: ignore sign and exponent.
		return false, "", 0, true
	}
	last := len(s) - 1
	for last > first && s[last] == '0' {
		last--
	}
	exp = expPart + int64(intDigits-1-first)
	return neg, s[first : last+1], exp, true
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
		f := float64(x)
		if uint64(f) != uint64(x) {
			return nil, fmt.Errorf("%w: uint exceeds exact int64/float64 precision", ErrInvalidValue)
		}
		return f, nil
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
		f := float64(x)
		if uint64(f) != x {
			return nil, fmt.Errorf("%w: uint64 exceeds exact int64/float64 precision", ErrInvalidValue)
		}
		return f, nil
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
		remaining := len(x.entries)
		if err := b.reserveChildren(remaining); err != nil {
			return nil, err
		}
		defer func() { b.unreserveChildren(remaining) }()
		out := &Object{
			entries: make([]Entry, 0, len(x.entries)),
			index:   make(map[string]int, len(x.entries)),
		}
		for _, e := range x.entries {
			b.unreserveChildren(1)
			remaining--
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
		remaining := len(x)
		if err := b.reserveChildren(remaining); err != nil {
			return nil, err
		}
		defer func() { b.unreserveChildren(remaining) }()
		keys := slices.Sorted(maps.Keys(x))
		out := &Object{
			entries: make([]Entry, 0, len(keys)),
			index:   make(map[string]int, len(keys)),
		}
		for _, k := range keys {
			b.unreserveChildren(1)
			remaining--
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
		remaining := len(x)
		if err := b.reserveChildren(remaining); err != nil {
			return nil, err
		}
		defer func() { b.unreserveChildren(remaining) }()
		out := make([]any, len(x))
		for i, item := range x {
			b.unreserveChildren(1)
			remaining--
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

// cloneValue deep-copies an already-normalized value under budget b starting at
// depth, enforcing combined nesting depth (depth + subtree height <= MaxDepth).
func cloneValue(v any, b *budget, depth int) (any, error) {
	return normalizeValue(v, b, depth)
}

// checkSubtreeDepth verifies that inserting v at startDepth will not exceed
// maxDepth without allocating a copy, charging cumulative work for every
// visited container and scalar leaf.
func checkSubtreeDepth(v any, startDepth, maxDepth int, b *budget) error {
	if err := b.chargeWork(1); err != nil {
		return err
	}
	switch x := v.(type) {
	case *Object:
		if x == nil {
			return nil
		}
		nextDepth := startDepth + 1
		if nextDepth > maxDepth {
			return ErrMaxDepthExceeded
		}
		for _, e := range x.entries {
			if err := checkSubtreeDepth(e.Value, nextDepth, maxDepth, b); err != nil {
				return err
			}
		}
		return nil
	case []any:
		if x == nil {
			return nil
		}
		nextDepth := startDepth + 1
		if nextDepth > maxDepth {
			return ErrMaxDepthExceeded
		}
		for _, item := range x {
			if err := checkSubtreeDepth(item, nextDepth, maxDepth, b); err != nil {
				return err
			}
		}
		return nil
	default:
		return nil
	}
}

// strictEqual implements PHP's strict scalar comparison (===) for normalized
// scalar values (used by JsonDiff).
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

// jsonDeepEqual implements RFC 6902 Section 4.6 JSON value equality:
//   - objects equal only objects with identical member sets and recursively equal values;
//   - arrays equal only arrays of the same length with element-wise equal values;
//   - numbers (int64 / float64) are compared mathematically without precision loss;
//   - strings, booleans, and null match only identical types and values.
func jsonDeepEqual(a, b any, bud *budget, depth int) (bool, error) {
	if err := bud.checkDepth(depth); err != nil {
		return false, err
	}
	if err := bud.chargeWork(1); err != nil {
		return false, err
	}

	if a == nil || b == nil {
		return a == nil && b == nil, nil
	}

	switch x := a.(type) {
	case bool:
		y, ok := b.(bool)
		return ok && x == y, nil
	case string:
		y, ok := b.(string)
		return ok && x == y, nil
	case int64:
		switch y := b.(type) {
		case int64:
			return x == y, nil
		case float64:
			return int64EqualsFloat64(x, y), nil
		default:
			return false, nil
		}
	case float64:
		switch y := b.(type) {
		case float64:
			return x == y, nil
		case int64:
			return int64EqualsFloat64(y, x), nil
		default:
			return false, nil
		}
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false, nil
		}
		for i := range x {
			eq, err := jsonDeepEqual(x[i], y[i], bud, depth+1)
			if err != nil || !eq {
				return false, err
			}
		}
		return true, nil
	case *Object:
		y, ok := b.(*Object)
		if !ok || (x == nil) != (y == nil) {
			return false, nil
		}
		if x == nil {
			return true, nil
		}
		if len(x.entries) != len(y.entries) {
			return false, nil
		}
		for _, e := range x.entries {
			yv, exists := y.Get(e.Key)
			if !exists {
				return false, nil
			}
			eq, err := jsonDeepEqual(e.Value, yv, bud, depth+1)
			if err != nil || !eq {
				return false, err
			}
		}
		return true, nil
	default:
		return false, nil
	}
}

// int64EqualsFloat64 performs exact mathematical equality between an int64 and
// an IEEE-754 float64 using 64-bit big.Float precision (no rounding loss).
func int64EqualsFloat64(i int64, f float64) bool {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return false
	}
	bfInt := new(big.Float).SetPrec(64).SetInt64(i)
	bfFloat := new(big.Float).SetPrec(64).SetFloat64(f)
	return bfInt.Cmp(bfFloat) == 0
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
