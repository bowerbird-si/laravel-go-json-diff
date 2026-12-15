package jsondiff

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"unicode/utf8"
)

// PatchFlag configures [Patch.Apply] and [Patch.ApplyContinueOnError].
// PHP equivalent: Swaggest\JsonDiff\JsonPatch constants.
type PatchFlag int

const (
	// PatchStrictMode disallows converting an empty array [] into an object {}
	// when adding a non-numeric key.
	// PHP equivalent: JsonPatch::STRICT_MODE.
	PatchStrictMode PatchFlag = 2

	// PatchTolerateAssociativeArrays allows adding a non-numeric key to a
	// non-empty JSON array by converting the array into an ordered [*Object]
	// keyed by existing integer indices.
	// PHP equivalent: JsonPatch::TOLERATE_ASSOCIATIVE_ARRAYS.
	PatchTolerateAssociativeArrays PatchFlag = 8
)

// OpKind identifies an RFC 6902 JSON Patch operation.
type OpKind string

const (
	// OpAdd adds a value at Path.
	OpAdd OpKind = "add"
	// OpRemove removes the value at Path.
	OpRemove OpKind = "remove"
	// OpReplace replaces the value at Path.
	OpReplace OpKind = "replace"
	// OpMove moves a value from From to Path.
	OpMove OpKind = "move"
	// OpCopy copies a value from From to Path.
	OpCopy OpKind = "copy"
	// OpTest verifies that the value at Path equals Value.
	OpTest OpKind = "test"
)

// Operation represents one RFC 6902 JSON Patch operation.
// PHP equivalent: Swaggest\JsonDiff\JsonPatch\OpPath subclasses.
type Operation struct {
	Op       OpKind
	Path     string
	From     string
	Value    any
	HasValue bool
}

// AddOp constructs an RFC 6902 "add" operation.
// PHP equivalent: new Swaggest\JsonDiff\JsonPatch\Add($path, $value).
func AddOp(path string, value any) Operation {
	return Operation{Op: OpAdd, Path: path, Value: value, HasValue: true}
}

// RemoveOp constructs an RFC 6902 "remove" operation.
// PHP equivalent: new Swaggest\JsonDiff\JsonPatch\Remove($path).
func RemoveOp(path string) Operation {
	return Operation{Op: OpRemove, Path: path}
}

// ReplaceOp constructs an RFC 6902 "replace" operation.
// PHP equivalent: new Swaggest\JsonDiff\JsonPatch\Replace($path, $value).
func ReplaceOp(path string, value any) Operation {
	return Operation{Op: OpReplace, Path: path, Value: value, HasValue: true}
}

// MoveOp constructs an RFC 6902 "move" operation.
// PHP equivalent: new Swaggest\JsonDiff\JsonPatch\Move($path, $from).
func MoveOp(path, from string) Operation {
	return Operation{Op: OpMove, Path: path, From: from}
}

// CopyOp constructs an RFC 6902 "copy" operation.
// PHP equivalent: new Swaggest\JsonDiff\JsonPatch\Copy($path, $from).
func CopyOp(path, from string) Operation {
	return Operation{Op: OpCopy, Path: path, From: from}
}

// TestOp constructs an RFC 6902 "test" operation.
// PHP equivalent: new Swaggest\JsonDiff\JsonPatch\Test($path, $value).
func TestOp(path string, value any) Operation {
	return Operation{Op: OpTest, Path: path, Value: value, HasValue: true}
}

// toObject converts an Operation into an ordered [*Object] in RFC 6902 field
// order ("op", "path", then "from" or "value").
func (op Operation) toObject() *Object {
	obj := NewObject()
	obj.Set("op", string(op.Op))
	obj.Set("path", op.Path)
	switch op.Op {
	case OpAdd, OpReplace, OpTest:
		obj.Set("value", op.Value)
	case OpCopy, OpMove:
		obj.Set("from", op.From)
	}
	return obj
}

// PatchOption configures [NewPatch], [ImportPatch], and [ImportPatchJSON].
type PatchOption func(*patchConfig)

type patchConfig struct {
	flags  PatchFlag
	limits Limits
}

// WithPatchFlags sets [PatchFlag] options on a [*Patch].
func WithPatchFlags(flags PatchFlag) PatchOption {
	return func(cfg *patchConfig) {
		cfg.flags |= flags
	}
}

// WithPatchLimits sets custom resource [Limits] on a [*Patch].
func WithPatchLimits(limits Limits) PatchOption {
	return func(cfg *patchConfig) {
		cfg.limits = limits
	}
}

func resolvePatchConfig(opts []PatchOption) (patchConfig, error) {
	cfg := patchConfig{limits: DefaultLimits()}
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

// Patch represents an RFC 6902 JSON Patch document.
//
// A [*Patch] is not safe for concurrent mutation via [Patch.Op] or
// [Patch.SetFlags]; once constructed, concurrent [Patch.Apply] calls are safe
// provided callers do not mutate operation values externally.
// PHP equivalent: Swaggest\JsonDiff\JsonPatch.
type Patch struct {
	flags      PatchFlag
	limits     Limits
	operations []Operation
	buildErr   error
}

// NewPatch creates an empty [*Patch].
// PHP equivalent: new Swaggest\JsonDiff\JsonPatch().
func NewPatch(opts ...PatchOption) (*Patch, error) {
	cfg, err := resolvePatchConfig(opts)
	if err != nil {
		return nil, err
	}
	return &Patch{
		flags:  cfg.flags,
		limits: cfg.limits,
	}, nil
}

// SetFlags sets patch flags on p and returns p. Calling SetFlags on a nil
// receiver returns nil.
// PHP equivalent: JsonPatch::setFlags.
func (p *Patch) SetFlags(flags PatchFlag) *Patch {
	if p == nil {
		return nil
	}
	p.flags = flags
	return p
}

// Op appends an [Operation] to p up to [Limits.MaxPatchOps] and returns p.
// If appending would exceed [Limits.MaxPatchOps], the operation is rejected,
// [Patch.Err] records [ErrMaxPatchOpsExceeded], and subsequent [Patch.Apply],
// [Patch.MarshalJSON], and [Patch.Validate] calls return that error.
// PHP equivalent: JsonPatch::op.
func (p *Patch) Op(op Operation) *Patch {
	if p == nil {
		return nil
	}
	if p.buildErr != nil {
		return p
	}
	limits := p.limits
	if limits == (Limits{}) {
		limits = DefaultLimits()
	}
	if len(p.operations) >= limits.MaxPatchOps {
		p.buildErr = ErrMaxPatchOpsExceeded
		return p
	}
	p.operations = append(p.operations, op)
	return p
}

// Err returns any builder error recorded on p (such as [ErrMaxPatchOpsExceeded]
// when [Patch.Op] exceeded [Limits.MaxPatchOps]).
func (p *Patch) Err() error {
	if p == nil {
		return fmtInvalidNil("Patch")
	}
	return p.buildErr
}

// Validate checks p's builder state, operation count, and strict RFC 6901
// pointer syntax on every operation's Path (and From for move/copy).
func (p *Patch) Validate() error {
	limits, err := p.effectiveLimits()
	if err != nil {
		return err
	}
	if len(p.operations) > limits.MaxPatchOps {
		return ErrMaxPatchOpsExceeded
	}
	for i, op := range p.operations {
		if _, err := splitPathWithLimits(op.Path, limits); err != nil {
			return &PathError{Message: err.Error(), Operation: op, Field: "path", OpIndex: i, Cause: err}
		}
		if op.Op == OpMove || op.Op == OpCopy {
			if _, err := splitPathWithLimits(op.From, limits); err != nil {
				return &PathError{Message: err.Error(), Operation: op, Field: "from", OpIndex: i, Cause: err}
			}
		}
	}
	return nil
}

// Operations returns a shallow copy of p's operations.
func (p *Patch) Operations() []Operation {
	if p == nil {
		return nil
	}
	return slices.Clone(p.operations)
}

// Len returns the number of operations in p.
func (p *Patch) Len() int {
	if p == nil {
		return 0
	}
	return len(p.operations)
}

// ImportPatch parses a slice of patch operation objects ([]any of *Object or
// map[string]any) into a [*Patch], checking slice length against
// [Limits.MaxPatchOps] before cloning and validating required fields, field
// types, and operation names.
// PHP equivalent: Swaggest\JsonDiff\JsonPatch::import.
func ImportPatch(data any, opts ...PatchOption) (*Patch, error) {
	cfg, err := resolvePatchConfig(opts)
	if err != nil {
		return nil, err
	}
	// Check operation count BEFORE normalizing/cloning the slice.
	list, ok := data.([]any)
	if !ok {
		return nil, fmt.Errorf("%w: patch must be a JSON array", ErrInvalidPatchOp)
	}
	if len(list) > cfg.limits.MaxPatchOps {
		return nil, ErrMaxPatchOpsExceeded
	}
	b := newBudget(cfg.limits)
	norm, err := normalizeValue(list, b, 0)
	if err != nil {
		return nil, err
	}
	return importPatchNormalized(norm, cfg)
}

// ImportPatchJSON decodes a JSON array of RFC 6902 patch operations under
// [Limits], rejecting duplicate keys on patch operation objects and stopping
// immediately if the operation count exceeds [Limits.MaxPatchOps].
// PHP equivalent: JsonPatch::import(json_decode($json)).
func ImportPatchJSON(data []byte, opts ...PatchOption) (*Patch, error) {
	cfg, err := resolvePatchConfig(opts)
	if err != nil {
		return nil, err
	}
	norm, err := decodePatchJSONStrict(data, cfg.limits)
	if err != nil {
		return nil, err
	}
	return importPatchNormalized(norm, cfg)
}

// decodePatchJSONStrict parses a raw RFC 6902 patch JSON array streamingly:
//   - enforces MaxDocumentBytes before reading;
//   - stops immediately when operation count exceeds MaxPatchOps;
//   - rejects duplicate member keys on each patch operation object (RFC 6902 A.13);
//   - rejects trailing tokens after the closing ']'.
func decodePatchJSONStrict(data []byte, limits Limits) ([]any, error) {
	if len(data) > limits.MaxDocumentBytes {
		return nil, ErrDocumentTooLarge
	}
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("%w: invalid UTF-8", ErrInvalidJSON)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()

	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '[' {
		return nil, fmt.Errorf("%w: patch must be a JSON array", ErrInvalidPatchOp)
	}

	b := newBudget(limits)
	if err := b.checkDepth(1); err != nil {
		return nil, err
	}
	if err := b.chargeNode(16); err != nil {
		return nil, err
	}

	ops := make([]any, 0)
	for dec.More() {
		if len(ops) >= limits.MaxPatchOps {
			return nil, ErrMaxPatchOpsExceeded
		}
		opTok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
		}
		opDelim, ok := opTok.(json.Delim)
		if !ok || opDelim != '{' {
			return nil, fmt.Errorf("%w: Invalid patch operation - should be a JSON object", ErrInvalidPatchOp)
		}
		if err := b.checkDepth(2); err != nil {
			return nil, err
		}
		if err := b.chargeNode(16); err != nil {
			return nil, err
		}

		obj := NewObject()
		seen := make(map[string]struct{})
		for dec.More() {
			keyTok, err := dec.Token()
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
			}
			key, ok := keyTok.(string)
			if !ok {
				return nil, fmt.Errorf("%w: expected string object key", ErrInvalidJSON)
			}
			if _, dup := seen[key]; dup {
				return nil, fmt.Errorf("%w: duplicate member %q in patch operation", ErrInvalidPatchOp, key)
			}
			seen[key] = struct{}{}
			if err := b.chargeBytes(len(key)); err != nil {
				return nil, err
			}
			val, err := decodeTokenValue(dec, b, 2)
			if err != nil {
				return nil, err
			}
			obj.Set(key, val)
		}
		endObj, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
		}
		if d, ok := endObj.(json.Delim); !ok || d != '}' {
			return nil, fmt.Errorf("%w: expected '}'", ErrInvalidJSON)
		}
		ops = append(ops, obj)
	}

	endArr, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
	}
	if d, ok := endArr.(json.Delim); !ok || d != ']' {
		return nil, fmt.Errorf("%w: expected ']'", ErrInvalidJSON)
	}
	if _, err := dec.Token(); err != io.EOF {
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalidJSON, err)
		}
		return nil, fmt.Errorf("%w: unexpected trailing token", ErrInvalidJSON)
	}
	return ops, nil
}

func importPatchNormalized(norm any, cfg patchConfig) (*Patch, error) {
	list, ok := norm.([]any)
	if !ok {
		return nil, fmt.Errorf("%w: patch must be a JSON array", ErrInvalidPatchOp)
	}
	if len(list) > cfg.limits.MaxPatchOps {
		return nil, ErrMaxPatchOpsExceeded
	}

	p := &Patch{
		flags:      cfg.flags,
		limits:     cfg.limits,
		operations: make([]Operation, 0, len(list)),
	}

	for idx, rawOp := range list {
		obj, ok := rawOp.(*Object)
		if !ok || obj == nil {
			return nil, fmt.Errorf("%w: Invalid patch operation - should be a JSON object", ErrInvalidPatchOp)
		}

		opVal, hasOp := obj.Get("op")
		if !hasOp || opVal == nil {
			return nil, &MissingFieldError{Field: "op", OpIndex: idx, Operation: obj}
		}
		pathVal, hasPath := obj.Get("path")
		if !hasPath || pathVal == nil {
			return nil, &MissingFieldError{Field: "path", OpIndex: idx, Operation: obj}
		}

		opStr, ok := opVal.(string)
		if !ok {
			return nil, &InvalidFieldTypeError{Field: "op", ExpectedType: "string", OpIndex: idx, Operation: obj}
		}
		pathStr, ok := pathVal.(string)
		if !ok {
			return nil, &InvalidFieldTypeError{Field: "path", ExpectedType: "string", OpIndex: idx, Operation: obj}
		}
		if len(pathStr) > cfg.limits.MaxPathLength {
			return nil, ErrPathTooLong
		}

		var op Operation
		switch OpKind(opStr) {
		case OpAdd, OpReplace, OpTest:
			val, hasVal := obj.Get("value")
			if !hasVal {
				return nil, &MissingFieldError{Field: "value", OpIndex: idx, Operation: obj}
			}
			op = Operation{
				Op:       OpKind(opStr),
				Path:     pathStr,
				Value:    val,
				HasValue: true,
			}
		case OpCopy, OpMove:
			fromVal, hasFrom := obj.Get("from")
			if !hasFrom || fromVal == nil {
				return nil, &MissingFieldError{Field: "from", OpIndex: idx, Operation: obj}
			}
			fromStr, ok := fromVal.(string)
			if !ok {
				return nil, &InvalidFieldTypeError{Field: "from", ExpectedType: "string", OpIndex: idx, Operation: obj}
			}
			if len(fromStr) > cfg.limits.MaxPathLength {
				return nil, ErrPathTooLong
			}
			op = Operation{
				Op:   OpKind(opStr),
				Path: pathStr,
				From: fromStr,
			}
		case OpRemove:
			op = Operation{
				Op:   OpRemove,
				Path: pathStr,
			}
		default:
			return nil, &UnknownOperationError{Op: opStr, OpIndex: idx, Operation: obj}
		}

		p.operations = append(p.operations, op)
	}

	return p, nil
}

// Export converts p into a slice of ordered [*Object] values suitable for JSON
// encoding or diffing. Returns an empty slice if p is nil.
// PHP equivalent: Swaggest\JsonDiff\JsonPatch::export.
func (p *Patch) Export() []any {
	if p == nil {
		return []any{}
	}
	out := make([]any, len(p.operations))
	for i, op := range p.operations {
		out[i] = op.toObject()
	}
	return out
}

// MarshalJSON encodes p as an RFC 6902 JSON Patch array bounded by p's [Limits].
// PHP equivalent: Swaggest\JsonDiff\JsonPatch::jsonSerialize.
func (p *Patch) MarshalJSON() ([]byte, error) {
	if p == nil {
		return []byte("[]"), nil
	}
	limits, err := p.effectiveLimits()
	if err != nil {
		return nil, err
	}
	return MarshalJSONWithLimits(p, limits)
}

func (p *Patch) effectiveLimits() (Limits, error) {
	if p == nil {
		return Limits{}, fmtInvalidNil("Patch")
	}
	if p.buildErr != nil {
		return Limits{}, p.buildErr
	}
	limits := p.limits
	if limits == (Limits{}) {
		limits = DefaultLimits()
	}
	if err := limits.Validate(); err != nil {
		return Limits{}, err
	}
	return limits, nil
}

// Apply applies p to a bounded deep copy of doc, stopping on the first error.
// The caller's doc is never mutated, preserving RFC 6902 atomicity on failure.
// PHP equivalent: $patch->apply($original, true).
func (p *Patch) Apply(doc any) (any, error) {
	res, errs := p.applyInternal(doc, true)
	if len(errs) > 0 {
		return nil, errs[0]
	}
	return res, nil
}

// ApplyContinueOnError applies every operation in p to a bounded deep copy of
// doc, collecting non-fatal operation errors and continuing to subsequent
// operations. Each individual operation is transactional (for example, a move
// whose destination fails leaves its source intact in the working document).
// Resource-limit and configuration errors still stop execution immediately.
// PHP equivalent: $patch->apply($original, false).
func (p *Patch) ApplyContinueOnError(doc any) (any, []error) {
	return p.applyInternal(doc, false)
}

// ApplyJSON parses doc under p's [Limits], applies p atomically, and marshals
// the patched document back to JSON bounded by [Limits.MaxDocumentBytes].
func (p *Patch) ApplyJSON(doc []byte) ([]byte, error) {
	limits, err := p.effectiveLimits()
	if err != nil {
		return nil, err
	}
	parsed, err := parseJSONWithLimits(doc, limits)
	if err != nil {
		return nil, err
	}
	patched, err := p.Apply(parsed)
	if err != nil {
		return nil, err
	}
	return MarshalJSONWithLimits(patched, limits)
}

func (p *Patch) applyInternal(doc any, stopOnError bool) (any, []error) {
	limits, err := p.effectiveLimits()
	if err != nil {
		return nil, []error{err}
	}
	if len(p.operations) > limits.MaxPatchOps {
		return nil, []error{ErrMaxPatchOpsExceeded}
	}

	b := newBudget(limits)
	current, err := normalizeValue(doc, b, 0)
	if err != nil {
		return nil, []error{err}
	}

	ptrFlags := PointerFlag(p.flags)
	var errs []error

	for opIndex, op := range p.operations {
		pointerField := "path"
		nextDoc, opErr := p.applyOne(current, op, opIndex, ptrFlags, b, limits, stopOnError, &pointerField)
		if opErr != nil {
			if isResourceLimitError(opErr) {
				if stopOnError {
					return nil, []error{opErr}
				}
				errs = append(errs, opErr)
				return current, errs
			}
			wrapped := wrapPatchOpError(opErr, op, pointerField, opIndex)
			if stopOnError {
				return nil, []error{wrapped}
			}
			errs = append(errs, wrapped)
			continue
		}
		current = nextDoc
	}

	return current, errs
}

func (p *Patch) applyOne(
	current any,
	op Operation,
	opIndex int,
	ptrFlags PointerFlag,
	b *budget,
	limits Limits,
	stopOnError bool,
	pointerField *string,
) (any, error) {
	*pointerField = "path"
	pathItems, err := splitPathWithLimits(op.Path, limits)
	if err != nil {
		return current, err
	}

	switch op.Op {
	case OpAdd:
		// Clone at destination depth so len(pathItems) + subtreeHeight(val) <= MaxDepth.
		valCopy, err := cloneValue(op.Value, b, len(pathItems))
		if err != nil {
			return current, err
		}
		return pointerAddInPlace(current, pathItems, valCopy, ptrFlags, b, 0)

	case OpCopy:
		*pointerField = "from"
		fromItems, err := splitPathWithLimits(op.From, limits)
		if err != nil {
			return current, err
		}
		val, err := pointerGetNormalized(current, fromItems, limits)
		if err != nil {
			return current, err
		}
		// Deep copy with shared budget at destination depth so repeated copy ops
		// cannot blow up memory or combine depths beyond MaxDepth.
		valCopy, err := cloneValue(val, b, len(pathItems))
		if err != nil {
			return current, err
		}
		*pointerField = "path"
		return pointerAddInPlace(current, pathItems, valCopy, ptrFlags, b, 0)

	case OpMove:
		*pointerField = "from"
		fromItems, err := splitPathWithLimits(op.From, limits)
		if err != nil {
			return current, err
		}
		if isProperPrefix(fromItems, pathItems) {
			*pointerField = "path"
			return current, fmt.Errorf("%w: cannot move a location into one of its own children", ErrNonExistentPath)
		}
		val, err := pointerGetNormalized(current, fromItems, limits)
		if err != nil {
			return current, err
		}
		// Check combined destination depth before mutating.
		if err := checkSubtreeDepth(val, len(pathItems), limits.MaxDepth, b); err != nil {
			return current, err
		}
		if slices.Equal(fromItems, pathItems) {
			return current, nil
		}
		removedDoc, _, undoRemove, err := pointerRemoveInPlaceWithUndo(current, fromItems, ptrFlags, 0, b)
		if err != nil {
			return current, err
		}
		*pointerField = "path"
		addedDoc, addErr := pointerAddInPlace(removedDoc, pathItems, val, ptrFlags, b, 0)
		if addErr != nil {
			// Restore the exact pre-move document and object key order on every
			// failure (including resource-limit errors) so current never leaks a
			// partial deletion.
			if undoRemove != nil {
				undoRemove()
			}
			return current, addErr
		}
		return addedDoc, nil

	case OpRemove:
		updated, _, err := pointerRemoveInPlace(current, pathItems, ptrFlags, 0, b)
		if err != nil {
			return current, err
		}
		return updated, nil

	case OpReplace:
		if _, err := pointerGetNormalized(current, pathItems, limits); err != nil {
			return current, err
		}
		// Clone at destination depth before replacing in place.
		valCopy, err := cloneValue(op.Value, b, len(pathItems))
		if err != nil {
			return current, err
		}
		return pointerReplaceInPlace(current, pathItems, valCopy, 0, b)

	case OpTest:
		actual, err := pointerGetNormalized(current, pathItems, limits)
		if err != nil {
			return current, err
		}
		expected, err := normalizeValue(op.Value, newBudget(limits), 0)
		if err != nil {
			return current, err
		}
		equal, err := jsonDeepEqual(expected, actual, b, 0)
		if err != nil {
			return current, err
		}
		if !equal {
			return current, &TestFailedError{
				Operation:   op,
				ActualValue: actual,
				OpIndex:     opIndex,
			}
		}
		return current, nil

	default:
		return current, &UnknownOperationError{Op: string(op.Op), OpIndex: opIndex, Operation: op}
	}
}

func isProperPrefix(prefix, path []string) bool {
	if len(prefix) >= len(path) {
		return false
	}
	for i := range prefix {
		if prefix[i] != path[i] {
			return false
		}
	}
	return true
}

func isResourceLimitError(err error) bool {
	return errors.Is(err, ErrMaxDepthExceeded) ||
		errors.Is(err, ErrDocumentTooLarge) ||
		errors.Is(err, ErrMaxPatchOpsExceeded) ||
		errors.Is(err, ErrMaxNodesExceeded) ||
		errors.Is(err, ErrWorkLimitExceeded) ||
		errors.Is(err, ErrPathTooLong) ||
		errors.Is(err, ErrInvalidConfig) ||
		errors.Is(err, ErrInvalidValue)
}

func wrapPatchOpError(err error, op Operation, pointerField string, opIndex int) error {
	var testErr *TestFailedError
	if errors.As(err, &testErr) {
		return err
	}
	var unkErr *UnknownOperationError
	if errors.As(err, &unkErr) {
		return err
	}
	var pathErr *PathError
	if errors.As(err, &pathErr) {
		return err
	}
	return &PathError{
		Message:   err.Error(),
		Operation: op,
		Field:     pointerField,
		OpIndex:   opIndex,
		Cause:     err,
	}
}
