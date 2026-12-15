package jsondiff

import (
	"fmt"
	"math"
)

// Default resource limit values enforced when callers do not override [Limits].
const (
	// DefaultMaxDocumentBytes is the default maximum JSON input or materialized
	// document size (16 MiB).
	DefaultMaxDocumentBytes = 16 * 1024 * 1024

	// DefaultMaxDepth is the default maximum container nesting depth.
	DefaultMaxDepth = 64

	// DefaultMaxPatchOps is the default maximum number of operations in a single
	// RFC 6902 JSON Patch.
	DefaultMaxPatchOps = 10_000

	// DefaultMaxNodes is the default maximum number of JSON nodes created or
	// copied in a single operation.
	DefaultMaxNodes = 100_000

	// DefaultMaxPathLength is the default maximum byte length of a JSON Pointer
	// string.
	DefaultMaxPathLength = 4096

	// DefaultMaxPatternLength is the default maximum byte length of a regex
	// pattern passed to [ValueReplacer].
	DefaultMaxPatternLength = 4096
)

// Limits bounds CPU, stack, and memory consumption when processing untrusted
// JSON documents, JSON Patches, JSON Merge Patches, JSON Pointers, and regex
// path filters. Every field must be strictly positive.
type Limits struct {
	// MaxDocumentBytes bounds raw JSON input length, cumulative copied value
	// byte estimates, path/hash buffers, and serialized output bytes.
	MaxDocumentBytes int

	// MaxDepth bounds container nesting depth in JSON decoding, diff traversal,
	// pointer traversal, patch application, merge patch, hashing, value
	// replacement, and JSON serialization.
	MaxDepth int

	// MaxPatchOps bounds the number of operations allowed in a single JSON Patch
	// during import, manual builder append, diff generation, or application.
	MaxPatchOps int

	// MaxNodes bounds total JSON nodes parsed, cloned, retained, or materialized
	// in a single operation (preventing copy-bomb and merge/replace amplification).
	MaxNodes int

	// MaxPathLength bounds the byte length of any JSON Pointer or skip path.
	MaxPathLength int

	// MaxPatternLength bounds the byte length of a regular expression pattern in
	// [ValueReplacer].
	MaxPatternLength int
}

// DefaultLimits returns conservative [Limits] suitable for untrusted input.
func DefaultLimits() Limits {
	return Limits{
		MaxDocumentBytes: DefaultMaxDocumentBytes,
		MaxDepth:         DefaultMaxDepth,
		MaxPatchOps:      DefaultMaxPatchOps,
		MaxNodes:         DefaultMaxNodes,
		MaxPathLength:    DefaultMaxPathLength,
		MaxPatternLength: DefaultMaxPatternLength,
	}
}

// Validate checks that every field of l is strictly positive.
func (l Limits) Validate() error {
	if l.MaxDocumentBytes <= 0 {
		return fmt.Errorf("%w: MaxDocumentBytes must be positive", ErrInvalidConfig)
	}
	if l.MaxDepth <= 0 {
		return fmt.Errorf("%w: MaxDepth must be positive", ErrInvalidConfig)
	}
	if l.MaxPatchOps <= 0 {
		return fmt.Errorf("%w: MaxPatchOps must be positive", ErrInvalidConfig)
	}
	if l.MaxNodes <= 0 {
		return fmt.Errorf("%w: MaxNodes must be positive", ErrInvalidConfig)
	}
	if l.MaxPathLength <= 0 {
		return fmt.Errorf("%w: MaxPathLength must be positive", ErrInvalidConfig)
	}
	if l.MaxPatternLength <= 0 {
		return fmt.Errorf("%w: MaxPatternLength must be positive", ErrInvalidConfig)
	}
	return nil
}

// budget tracks cumulative node, byte, and work-step consumption across a
// single operation to defend against exponential expansion and quadratic CPU
// attacks (such as repeated RFC 6902 "copy" or array-shift operations).
type budget struct {
	limits        Limits
	nodes         int
	reservedNodes int
	bytes         int
	workSteps     int
	maxWorkSteps  int
}

func newBudget(l Limits) *budget {
	maxWork := math.MaxInt
	if l.MaxNodes <= math.MaxInt/16 {
		maxWork = l.MaxNodes * 16
	}
	return &budget{
		limits:       l,
		maxWorkSteps: maxWork,
	}
}

func (b *budget) checkDepth(depth int) error {
	if depth > b.limits.MaxDepth {
		return ErrMaxDepthExceeded
	}
	return nil
}

func (b *budget) remainingNodes() int {
	rem := b.limits.MaxNodes - b.nodes - b.reservedNodes
	if rem < 0 {
		return 0
	}
	return rem
}

func (b *budget) preflightChildren(count int) error {
	if count < 0 {
		return ErrMaxNodesExceeded
	}
	if count > b.remainingNodes() {
		return ErrMaxNodesExceeded
	}
	return nil
}

// reserveChildren reserves node slots for a container's direct children before
// allocating capacity proportional to count, preventing nested or cyclic Go
// containers from repeatedly allocating wide backing arrays before depth
// rejection. Callers must release unused slots on exit and call
// unreserveChildren(1) immediately before visiting each child.
func (b *budget) reserveChildren(count int) error {
	if err := b.preflightChildren(count); err != nil {
		return err
	}
	b.reservedNodes += count
	return nil
}

func (b *budget) unreserveChildren(count int) {
	if count <= 0 {
		return
	}
	b.reservedNodes -= count
	if b.reservedNodes < 0 {
		b.reservedNodes = 0
	}
}

func (b *budget) chargeNode(estimatedBytes int) error {
	if b.nodes >= b.limits.MaxNodes || b.nodes+b.reservedNodes >= b.limits.MaxNodes {
		return ErrMaxNodesExceeded
	}
	b.nodes++
	if err := b.chargeWork(1); err != nil {
		return err
	}
	return b.chargeBytes(estimatedBytes)
}

func (b *budget) chargeBytes(n int) error {
	if n <= 0 {
		return nil
	}
	if b.bytes > math.MaxInt-n {
		return ErrDocumentTooLarge
	}
	b.bytes += n
	if b.bytes > b.limits.MaxDocumentBytes {
		return ErrDocumentTooLarge
	}
	return nil
}

func (b *budget) chargeWork(steps int) error {
	if steps <= 0 {
		return nil
	}
	if b.workSteps > b.maxWorkSteps-steps {
		return ErrWorkLimitExceeded
	}
	b.workSteps += steps
	return nil
}

func (b *budget) checkPath(path string) error {
	if len(path) > b.limits.MaxPathLength {
		return ErrPathTooLong
	}
	return nil
}
