package laraveljsondiff

import (
	"context"
	"encoding/json"
	"strings"

	"go.laravel.com/validation"

	jsondiff "github.com/bowerbird-si/laravel-go-json-diff"
)

// PatchValidationRule validates that a Laravel form field contains a valid
// RFC 6902 JSON Patch obeying the application's resource limits and valid
// RFC 6901 pointers on every operation's "path" (and "from" for move/copy).
type PatchValidationRule struct {
	message string
	maxOps  int
}

var _ validation.Rule = PatchValidationRule{}

// PatchRule returns a [validation.Rule] that validates RFC 6902 JSON Patch
// payloads (accepting string, []byte, json.RawMessage, or decoded []any).
func PatchRule() PatchValidationRule {
	return PatchValidationRule{}
}

// Message returns a copy with a custom validation error message template
// supporting :attribute substitution.
func (r PatchValidationRule) Message(msg string) PatchValidationRule {
	r.message = msg
	return r
}

// MaxOps returns a copy that caps the allowed number of patch operations below
// the application's [jsondiff.Limits.MaxPatchOps] when positive.
func (r PatchValidationRule) MaxOps(n int) PatchValidationRule {
	r.maxOps = n
	return r
}

// Implicit tells Laravel to validate blank string inputs while accepting nil
// values so presence checks remain with rule.Required.
func (r PatchValidationRule) Implicit() bool { return true }

// Validate checks field against RFC 6902 structure, RFC 6901 pointers, and
// resource limits without disclosing internal document values in the message.
func (r PatchValidationRule) Validate(ctx context.Context, field validation.Field) error {
	if field.Value == nil {
		return nil
	}
	svc := From(ctx)
	limits := svc.config.Limits
	if r.maxOps > 0 && r.maxOps < limits.MaxPatchOps {
		limits.MaxPatchOps = r.maxOps
	}

	msg := svc.config.PatchMessage
	if strings.TrimSpace(r.message) != "" {
		msg = r.message
	}

	var (
		patch *jsondiff.Patch
		err   error
	)
	switch v := field.Value.(type) {
	case string:
		patch, err = jsondiff.ImportPatchJSON([]byte(v), jsondiff.WithPatchLimits(limits))
	case []byte:
		patch, err = jsondiff.ImportPatchJSON(v, jsondiff.WithPatchLimits(limits))
	case json.RawMessage:
		patch, err = jsondiff.ImportPatchJSON(v, jsondiff.WithPatchLimits(limits))
	case *string:
		if v == nil {
			return nil
		}
		patch, err = jsondiff.ImportPatchJSON([]byte(*v), jsondiff.WithPatchLimits(limits))
	default:
		patch, err = jsondiff.ImportPatch(v, jsondiff.WithPatchLimits(limits))
	}
	if err != nil {
		return field.Fail(msg)
	}

	// Verify every operation's JSON Pointer syntax ("path" and "from") fail-closed.
	for _, op := range patch.Operations() {
		if _, err := jsondiff.SplitPath(op.Path, jsondiff.WithPointerLimits(limits)); err != nil {
			return field.Fail(msg)
		}
		if op.Op == jsondiff.OpMove || op.Op == jsondiff.OpCopy {
			if _, err := jsondiff.SplitPath(op.From, jsondiff.WithPointerLimits(limits)); err != nil {
				return field.Fail(msg)
			}
		}
	}
	return nil
}

// PointerValidationRule validates that a Laravel form field contains a valid
// RFC 6901 JSON Pointer obeying the application's length and depth limits.
type PointerValidationRule struct {
	message          string
	allowURIFragment bool
}

var _ validation.Rule = PointerValidationRule{}

// PointerRule returns a [validation.Rule] that checks RFC 6901 JSON Pointer
// syntax (JSON String Representation by default; call [PointerValidationRule.AllowURIFragment]
// to also permit "#/..." URI Fragment Identifier pointers).
func PointerRule() PointerValidationRule {
	return PointerValidationRule{}
}

// Message returns a copy with a custom failure template supporting :attribute.
func (r PointerValidationRule) Message(msg string) PointerValidationRule {
	r.message = msg
	return r
}

// AllowURIFragment returns a copy that permits RFC 6901 URI Fragment Identifier
// pointers starting with '#'.
func (r PointerValidationRule) AllowURIFragment(allow bool) PointerValidationRule {
	r.allowURIFragment = allow
	return r
}

// Implicit tells Laravel to validate empty or whitespace inputs while leaving
// nil checks to rule.Required.
func (r PointerValidationRule) Implicit() bool { return true }

// Validate checks that field.Value is a string representing a valid RFC 6901
// JSON Pointer within the application's [jsondiff.Limits].
func (r PointerValidationRule) Validate(ctx context.Context, field validation.Field) error {
	if field.Value == nil {
		return nil
	}
	svc := From(ctx)
	msg := svc.config.PointerMessage
	if strings.TrimSpace(r.message) != "" {
		msg = r.message
	}

	var raw string
	switch v := field.Value.(type) {
	case string:
		raw = v
	case *string:
		if v == nil {
			return nil
		}
		raw = *v
	default:
		return field.Fail(msg)
	}

	if !r.allowURIFragment && strings.HasPrefix(raw, "#") {
		return field.Fail(msg)
	}
	if _, err := jsondiff.SplitPath(raw, jsondiff.WithPointerLimits(svc.config.Limits)); err != nil {
		return field.Fail(msg)
	}
	return nil
}
