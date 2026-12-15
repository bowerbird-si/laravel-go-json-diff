package jsondiff

import (
	"errors"
	"fmt"
)

// Sentinel errors returned by jsondiff operations. Use [errors.Is] to match
// them, and [errors.As] for structured error types such as [*PathError],
// [*MissingFieldError], [*InvalidFieldTypeError], [*UnknownOperationError], and
// [*TestFailedError].
var (
	// ErrInvalidJSON reports malformed JSON input or trailing tokens.
	ErrInvalidJSON = errors.New("jsondiff: invalid JSON")

	// ErrInvalidPointer reports a malformed RFC 6901 JSON Pointer.
	// PHP equivalent: Swaggest\JsonDiff\JsonPointerException.
	ErrInvalidPointer = errors.New("jsondiff: invalid JSON pointer")

	// ErrKeyNotFound reports a missing object member or array element during
	// pointer resolution or removal.
	// PHP equivalent: Swaggest\JsonDiff\JsonPointerException ("Key not found").
	ErrKeyNotFound = errors.New("jsondiff: key not found")

	// ErrNonExistentPath reports a missing intermediate path segment when
	// recursive key creation is disabled.
	// PHP equivalent: Swaggest\JsonDiff\JsonPointerException ("Non-existent path item").
	ErrNonExistentPath = errors.New("jsondiff: non-existent path item")

	// ErrInvalidArrayIndex reports a non-integer or malformed array index
	// (such as a key with leading zeros or a non-numeric segment on an array).
	// PHP equivalent: Swaggest\JsonDiff\JsonPointerException ("Invalid key for array operation").
	ErrInvalidArrayIndex = errors.New("jsondiff: invalid key for array operation")

	// ErrIndexOutOfBounds reports an array index greater than the array length.
	// PHP equivalent: Swaggest\JsonDiff\JsonPointerException ("Index is greater than number of items in array").
	ErrIndexOutOfBounds = errors.New("jsondiff: index is greater than number of items in array")

	// ErrNegativeIndex reports a negative array index.
	// PHP equivalent: Swaggest\JsonDiff\JsonPointerException ("Negative index").
	ErrNegativeIndex = errors.New("jsondiff: negative index")

	// ErrInvalidPatchOp reports a patch entry that is not a JSON object.
	// PHP equivalent: Swaggest\JsonDiff\Exception ("Invalid patch operation").
	ErrInvalidPatchOp = errors.New("jsondiff: invalid patch operation")

	// ErrMissingField reports a patch operation missing a required field
	// ("op", "path", "value", or "from").
	// PHP equivalent: Swaggest\JsonDiff\MissingFieldException.
	ErrMissingField = errors.New("jsondiff: missing required field")

	// ErrInvalidFieldType reports a patch operation field with an unexpected
	// JSON type.
	// PHP equivalent: Swaggest\JsonDiff\InvalidFieldTypeException.
	ErrInvalidFieldType = errors.New("jsondiff: invalid field type")

	// ErrUnknownOperation reports an unrecognized RFC 6902 patch "op" value.
	// PHP equivalent: Swaggest\JsonDiff\UnknownOperationException.
	ErrUnknownOperation = errors.New("jsondiff: unknown patch operation")

	// ErrTestFailed reports a failed RFC 6902 "test" operation.
	// PHP equivalent: Swaggest\JsonDiff\PatchTestOperationFailedException.
	ErrTestFailed = errors.New("jsondiff: patch test operation failed")

	// ErrMaxDepthExceeded reports container nesting or recursion exceeding
	// [Limits.MaxDepth].
	ErrMaxDepthExceeded = errors.New("jsondiff: maximum nesting depth exceeded")

	// ErrDocumentTooLarge reports raw JSON input or materialized copy size
	// exceeding [Limits.MaxDocumentBytes].
	ErrDocumentTooLarge = errors.New("jsondiff: document size exceeds limit")

	// ErrMaxPatchOpsExceeded reports a JSON Patch with more operations than
	// [Limits.MaxPatchOps].
	ErrMaxPatchOpsExceeded = errors.New("jsondiff: patch operation count exceeds limit")

	// ErrMaxNodesExceeded reports a document or patch expansion exceeding
	// [Limits.MaxNodes].
	ErrMaxNodesExceeded = errors.New("jsondiff: node count exceeds limit")

	// ErrWorkLimitExceeded reports cumulative comparison, rearrangement, or
	// array-shift work exceeding the derived work budget for [Limits.MaxNodes].
	ErrWorkLimitExceeded = errors.New("jsondiff: work step limit exceeded")

	// ErrPathTooLong reports a JSON Pointer or skip-path exceeding
	// [Limits.MaxPathLength].
	ErrPathTooLong = errors.New("jsondiff: JSON pointer exceeds maximum length")

	// ErrPatternTooLong reports a regular expression pattern exceeding
	// [Limits.MaxPatternLength].
	ErrPatternTooLong = errors.New("jsondiff: regex pattern exceeds maximum length")

	// ErrInvalidPattern reports an invalid RE2 regular expression pattern.
	ErrInvalidPattern = errors.New("jsondiff: invalid regex pattern")

	// ErrInvalidConfig reports invalid configuration or resource limits.
	ErrInvalidConfig = errors.New("jsondiff: invalid configuration")

	// ErrInvalidValue reports a Go value that cannot be represented as JSON
	// (such as NaN, Inf, channels, functions, or unsupported types).
	ErrInvalidValue = errors.New("jsondiff: unsupported or non-JSON value")
)

// MissingFieldError reports a missing required field on an imported patch
// operation.
// PHP equivalent: Swaggest\JsonDiff\MissingFieldException.
type MissingFieldError struct {
	Field     string
	OpIndex   int
	Operation any
}

// Error returns the error message.
func (e *MissingFieldError) Error() string {
	return fmt.Sprintf("Missing %q in operation data", e.Field)
}

// Unwrap returns [ErrMissingField].
func (e *MissingFieldError) Unwrap() error { return ErrMissingField }

// InvalidFieldTypeError reports a patch operation field whose JSON type did
// not match the expected type.
// PHP equivalent: Swaggest\JsonDiff\InvalidFieldTypeException.
type InvalidFieldTypeError struct {
	Field        string
	ExpectedType string
	OpIndex      int
	Operation    any
}

// Error returns the error message.
func (e *InvalidFieldTypeError) Error() string {
	return fmt.Sprintf("Invalid field type - %q should be of type: %s", e.Field, e.ExpectedType)
}

// Unwrap returns [ErrInvalidFieldType].
func (e *InvalidFieldTypeError) Unwrap() error { return ErrInvalidFieldType }

// UnknownOperationError reports an unrecognized RFC 6902 "op" value.
// PHP equivalent: Swaggest\JsonDiff\UnknownOperationException.
type UnknownOperationError struct {
	Op        string
	OpIndex   int
	Operation any
}

// Error returns the error message.
func (e *UnknownOperationError) Error() string {
	return fmt.Sprintf("Unknown \"op\": %s", e.Op)
}

// Unwrap returns [ErrUnknownOperation].
func (e *UnknownOperationError) Unwrap() error { return ErrUnknownOperation }

// PathError reports a JSON Pointer error while applying a specific patch
// operation, identifying the operation index and pointer field ("path" or "from").
// PHP equivalent: Swaggest\JsonDiff\PathException.
type PathError struct {
	Message   string
	Operation Operation
	Field     string
	OpIndex   int
	Cause     error
}

// Error returns the error message.
func (e *PathError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return ErrInvalidPointer.Error()
}

// Unwrap returns the underlying pointer error.
func (e *PathError) Unwrap() error { return e.Cause }

// TestFailedError reports a failed RFC 6902 "test" operation along with the
// actual value found at the target path.
// PHP equivalent: Swaggest\JsonDiff\PatchTestOperationFailedException.
type TestFailedError struct {
	Operation   Operation
	ActualValue any
	OpIndex     int
}

// Error returns a concise error message describing the failed test path.
func (e *TestFailedError) Error() string {
	return fmt.Sprintf("test operation at %q failed", e.Operation.Path)
}

// Unwrap returns [ErrTestFailed].
func (e *TestFailedError) Unwrap() error { return ErrTestFailed }
