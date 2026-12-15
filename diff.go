package jsondiff

import (
	"fmt"
	"math"
	"slices"
	"strconv"
)

// DiffOption is a bitmask of options controlling [New], [DiffJSON], and [NewHasher].
// PHP equivalent: Swaggest\JsonDiff\JsonDiff constants.
type DiffOption int

const (
	// RearrangeArrays rearranges arrays to minimize differences by matching
	// homogeneous objects on a common unique key or by matching equal elements.
	// PHP equivalent: JsonDiff::REARRANGE_ARRAYS.
	RearrangeArrays DiffOption = 1

	// StopOnDiff stops comparison as soon as the first difference is detected.
	// PHP equivalent: JsonDiff::STOP_ON_DIFF.
	StopOnDiff DiffOption = 2

	// JSONURIFragmentID formats emitted JSON Pointer paths using URI Fragment
	// Identifier Representation (for example "#/c%25d") instead of JSON String
	// Representation ("/c%d").
	// PHP equivalent: JsonDiff::JSON_URI_FRAGMENT_ID.
	JSONURIFragmentID DiffOption = 4

	// SkipJSONPatch disables building the RFC 6902 [*Patch] during diffing.
	// PHP equivalent: JsonDiff::SKIP_JSON_PATCH.
	SkipJSONPatch DiffOption = 8

	// SkipJSONMergePatch disables building the RFC 7396 merge patch during
	// diffing.
	// PHP equivalent: JsonDiff::SKIP_JSON_MERGE_PATCH.
	SkipJSONMergePatch DiffOption = 16

	// TolerateAssociativeArrays mirrors PHP's TOLERATE_ASSOCIATIVE_ARRAYS flag.
	// In Go, map[string]any and *Object are already distinct from []any, so this
	// flag is accepted as a no-op during diffing.
	// PHP equivalent: JsonDiff::TOLERATE_ASSOCIATIVE_ARRAYS.
	TolerateAssociativeArrays DiffOption = 32

	// CollectModifiedDiff collects [ModifiedPathDiff] entries returned by
	// [Diff.ModifiedDiff].
	// PHP equivalent: JsonDiff::COLLECT_MODIFIED_DIFF.
	CollectModifiedDiff DiffOption = 64

	// SkipTestOps omits RFC 6902 "test" operations before "replace" operations
	// in the generated [*Patch].
	// PHP equivalent: JsonDiff::SKIP_TEST_OPS.
	SkipTestOps DiffOption = 128
)

// Option configures [New], [DiffJSON], [NewHasher], [ApplyMergePatch],
// [ApplyMergePatchJSON], and [MergePatch].
type Option func(*diffConfig)

type diffConfig struct {
	flags     DiffOption
	skipPaths []string
	limits    Limits
}

// WithOptions sets the [DiffOption] bitmask flags.
func WithOptions(flags DiffOption) Option {
	return func(cfg *diffConfig) {
		cfg.flags |= flags
	}
}

// WithSkipPaths sets JSON Pointer paths whose scalar modifications are ignored.
// PHP equivalent: $skipPaths argument to JsonDiff::__construct.
func WithSkipPaths(paths ...string) Option {
	return func(cfg *diffConfig) {
		cfg.skipPaths = append(cfg.skipPaths, paths...)
	}
}

// WithLimits sets custom resource [Limits].
func WithLimits(limits Limits) Option {
	return func(cfg *diffConfig) {
		cfg.limits = limits
	}
}

func resolveDiffConfig(opts []Option) (diffConfig, error) {
	cfg := diffConfig{limits: DefaultLimits()}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if err := cfg.limits.Validate(); err != nil {
		return cfg, err
	}
	for _, p := range cfg.skipPaths {
		if len(p) > cfg.limits.MaxPathLength {
			return cfg, ErrPathTooLong
		}
	}
	return cfg, nil
}

// ModifiedPathDiff records a single modified path along with its original and
// updated values when [CollectModifiedDiff] is enabled.
// PHP equivalent: Swaggest\JsonDiff\ModifiedPathDiff.
type ModifiedPathDiff struct {
	Path     string
	Original any
	New      any
}

// Diff holds the result of comparing two JSON values.
// PHP equivalent: Swaggest\JsonDiff\JsonDiff.
type Diff struct {
	options   DiffOption
	skipPaths map[string]struct{}
	limits    Limits
	budget    *budget

	merge any

	added      any
	addedCnt   int
	addedPaths []string

	removed      any
	removedCnt   int
	removedPaths []string

	modifiedOriginal any
	modifiedNew      any
	modifiedCnt      int
	modifiedPaths    []string
	modifiedDiff     []ModifiedPathDiff

	path      string
	pathItems []string

	rearranged any
	patch      *Patch
	hasher     *Hasher
}

// New compares original and updated JSON-compatible values and computes their
// key-order rearranged document, additions, removals, modifications, RFC 6902
// JSON Patch, and RFC 7396 JSON Merge Patch.
// PHP equivalent: new Swaggest\JsonDiff\JsonDiff($original, $new, $options, $skipPaths).
func New(original, updated any, opts ...Option) (*Diff, error) {
	cfg, err := resolveDiffConfig(opts)
	if err != nil {
		return nil, err
	}

	bOrig := newBudget(cfg.limits)
	normOrig, err := normalizeValue(original, bOrig, 0)
	if err != nil {
		return nil, err
	}
	bNew := newBudget(cfg.limits)
	normNew, err := normalizeValue(updated, bNew, 0)
	if err != nil {
		return nil, err
	}

	return runDiffNormalized(normOrig, normNew, cfg)
}

// DiffJSON parses original and updated JSON documents under [Limits] and
// compares them.
// PHP equivalent: new JsonDiff(json_decode($original), json_decode($new), ...).
func DiffJSON(original, updated []byte, opts ...Option) (*Diff, error) {
	cfg, err := resolveDiffConfig(opts)
	if err != nil {
		return nil, err
	}
	normOrig, err := parseJSONWithLimits(original, cfg.limits)
	if err != nil {
		return nil, err
	}
	normNew, err := parseJSONWithLimits(updated, cfg.limits)
	if err != nil {
		return nil, err
	}
	return runDiffNormalized(normOrig, normNew, cfg)
}

func runDiffNormalized(normOrig, normNew any, cfg diffConfig) (*Diff, error) {
	return runDiffNormalizedWithBudget(normOrig, normNew, cfg, nil)
}

func runDiffNormalizedWithBudget(normOrig, normNew any, cfg diffConfig, sharedBudget *budget) (*Diff, error) {
	skipSet := make(map[string]struct{}, len(cfg.skipPaths))
	for _, p := range cfg.skipPaths {
		skipSet[p] = struct{}{}
	}

	b := sharedBudget
	if b == nil {
		b = newBudget(cfg.limits)
	}

	d := &Diff{
		options:   cfg.flags,
		skipPaths: skipSet,
		limits:    cfg.limits,
		budget:    b,
	}

	if (cfg.flags & SkipJSONPatch) == 0 {
		d.patch = &Patch{limits: cfg.limits}
	}
	if (cfg.flags & JSONURIFragmentID) != 0 {
		d.path = "#"
	}

	rearranged, err := d.process(normOrig, normNew, 0)
	if err != nil {
		return nil, err
	}
	d.rearranged = rearranged

	// Match JsonDiff.php:116-118:
	// if (($new !== null) && $this->merge === null) { $this->merge = new \stdClass(); }
	if normNew != nil && d.merge == nil {
		d.merge = NewObject()
	}

	return d, nil
}

// DiffCnt returns the total number of differences (added + modified + removed).
// PHP equivalent: JsonDiff::getDiffCnt.
func (d *Diff) DiffCnt() int {
	if d == nil {
		return 0
	}
	return d.addedCnt + d.modifiedCnt + d.removedCnt
}

// Removed returns removals as a partial value of original.
// PHP equivalent: JsonDiff::getRemoved.
func (d *Diff) Removed() any {
	if d == nil {
		return nil
	}
	return d.removed
}

// RemovedPaths returns the list of JSON Pointer paths removed from original.
// PHP equivalent: JsonDiff::getRemovedPaths.
func (d *Diff) RemovedPaths() []string {
	if d == nil {
		return nil
	}
	return slices.Clone(d.removedPaths)
}

// RemovedCnt returns the number of removals.
// PHP equivalent: JsonDiff::getRemovedCnt.
func (d *Diff) RemovedCnt() int {
	if d == nil {
		return 0
	}
	return d.removedCnt
}

// Added returns additions as a partial value of updated.
// PHP equivalent: JsonDiff::getAdded.
func (d *Diff) Added() any {
	if d == nil {
		return nil
	}
	return d.added
}

// AddedCnt returns the number of additions.
// PHP equivalent: JsonDiff::getAddedCnt.
func (d *Diff) AddedCnt() int {
	if d == nil {
		return 0
	}
	return d.addedCnt
}

// AddedPaths returns the list of JSON Pointer paths added in updated.
// PHP equivalent: JsonDiff::getAddedPaths.
func (d *Diff) AddedPaths() []string {
	if d == nil {
		return nil
	}
	return slices.Clone(d.addedPaths)
}

// ModifiedOriginal returns modified leaves as a partial value of original.
// PHP equivalent: JsonDiff::getModifiedOriginal.
func (d *Diff) ModifiedOriginal() any {
	if d == nil {
		return nil
	}
	return d.modifiedOriginal
}

// ModifiedNew returns modified leaves as a partial value of updated.
// PHP equivalent: JsonDiff::getModifiedNew.
func (d *Diff) ModifiedNew() any {
	if d == nil {
		return nil
	}
	return d.modifiedNew
}

// ModifiedCnt returns the number of modified leaves.
// PHP equivalent: JsonDiff::getModifiedCnt.
func (d *Diff) ModifiedCnt() int {
	if d == nil {
		return 0
	}
	return d.modifiedCnt
}

// ModifiedPaths returns the list of JSON Pointer paths modified between
// original and updated.
// PHP equivalent: JsonDiff::getModifiedPaths.
func (d *Diff) ModifiedPaths() []string {
	if d == nil {
		return nil
	}
	return slices.Clone(d.modifiedPaths)
}

// ModifiedDiff returns the list of [ModifiedPathDiff] records collected when
// [CollectModifiedDiff] is set.
// PHP equivalent: JsonDiff::getModifiedDiff.
func (d *Diff) ModifiedDiff() []ModifiedPathDiff {
	if d == nil {
		return nil
	}
	return slices.Clone(d.modifiedDiff)
}

// Rearranged returns updated rearranged to match original's key and (when
// [RearrangeArrays] is enabled) array element order.
// PHP equivalent: JsonDiff::getRearranged.
func (d *Diff) Rearranged() any {
	if d == nil {
		return nil
	}
	return d.rearranged
}

// Patch returns the generated RFC 6902 [*Patch], or nil when [SkipJSONPatch]
// was set.
// PHP equivalent: JsonDiff::getPatch.
func (d *Diff) Patch() *Patch {
	if d == nil {
		return nil
	}
	return d.patch
}

// MergePatch returns the JSON Merge Patch value produced by the diff.
// For strict RFC 7396 round-trip generation (including unchanged non-object
// targets and whole-array replacements), see the standalone [MergePatch]
// function.
// PHP equivalent: JsonDiff::getMergePatch.
func (d *Diff) MergePatch() any {
	if d == nil {
		return nil
	}
	return d.merge
}

func (d *Diff) emitPatchOp(op Operation) error {
	if d.patch == nil {
		return nil
	}
	if len(d.patch.operations) >= d.limits.MaxPatchOps {
		return ErrMaxPatchOpsExceeded
	}
	if err := d.budget.chargeBytes(len(op.Path) + len(op.From) + 16); err != nil {
		return err
	}
	d.patch.operations = append(d.patch.operations, op)
	return nil
}

func (d *Diff) getHasher() *Hasher {
	if d.hasher == nil {
		d.hasher = &Hasher{
			flags:  d.options,
			limits: d.limits,
		}
	}
	return d.hasher
}

// sparseArray mirrors PHP's ordered integer-keyed array produced by
// rearrangeArray / rearrangeEqualItems (which may have gaps such as [1 => x, 2 => y]).
type sparseArray struct {
	keys   []int
	values map[int]any
}

func newDenseSparseArray(arr []any) *sparseArray {
	sa := &sparseArray{
		keys:   make([]int, len(arr)),
		values: make(map[int]any, len(arr)),
	}
	for i, v := range arr {
		sa.keys[i] = i
		sa.values[i] = v
	}
	return sa
}

func (sa *sparseArray) toJSONValue() any {
	if sa == nil {
		return []any{}
	}
	dense := true
	for i, k := range sa.keys {
		if k != i {
			dense = false
			break
		}
	}
	if dense {
		out := make([]any, len(sa.keys))
		for i, k := range sa.keys {
			out[i] = sa.values[k]
		}
		return out
	}
	obj := &Object{
		entries: make([]Entry, 0, len(sa.keys)),
		index:   make(map[string]int, len(sa.keys)),
	}
	for _, k := range sa.keys {
		obj.Set(strconv.Itoa(k), sa.values[k])
	}
	return obj
}

func (d *Diff) process(original, updated any, depth int) (any, error) {
	if err := d.budget.checkDepth(depth); err != nil {
		return nil, err
	}
	if err := d.budget.chargeWork(1); err != nil {
		return nil, err
	}

	merge := (d.options & SkipJSONMergePatch) == 0
	addTestOps := (d.options & SkipTestOps) == 0

	if !isContainer(original) || !isContainer(updated) {
		_, skipped := d.skipPaths[d.path]
		if !strictScalarEqual(original, updated) && !skipped {
			d.modifiedCnt++
			if (d.options & StopOnDiff) != 0 {
				return nil, nil
			}
			if err := d.budget.chargeBytes(len(d.path) + 8); err != nil {
				return nil, err
			}
			d.modifiedPaths = append(d.modifiedPaths, d.path)

			if d.patch != nil {
				if addTestOps {
					origCopy, err := cloneValue(original, d.budget, 0)
					if err != nil {
						return nil, err
					}
					if err := d.emitPatchOp(TestOp(d.path, origCopy)); err != nil {
						return nil, err
					}
				}
				newCopy, err := cloneValue(updated, d.budget, 0)
				if err != nil {
					return nil, err
				}
				if err := d.emitPatchOp(ReplaceOp(d.path, newCopy)); err != nil {
					return nil, err
				}
			}

			origPartial, err := cloneValue(original, d.budget, 0)
			if err != nil {
				return nil, err
			}
			d.modifiedOriginal, err = pointerAddInPlace(d.modifiedOriginal, d.pathItems, origPartial, PointerRecursiveKeyCreation, d.budget, 0)
			if err != nil {
				return nil, err
			}

			newPartial, err := cloneValue(updated, d.budget, 0)
			if err != nil {
				return nil, err
			}
			d.modifiedNew, err = pointerAddInPlace(d.modifiedNew, d.pathItems, newPartial, PointerRecursiveKeyCreation, d.budget, 0)
			if err != nil {
				return nil, err
			}

			if merge {
				mergeVal, err := cloneValue(updated, d.budget, 0)
				if err != nil {
					return nil, err
				}
				d.merge, err = pointerAddInPlace(d.merge, d.pathItems, mergeVal, PointerRecursiveKeyCreation, d.budget, 0)
				if err != nil {
					return nil, err
				}
			}

			if (d.options & CollectModifiedDiff) != 0 {
				if err := d.budget.chargeBytes(len(d.path) + 16); err != nil {
					return nil, err
				}
				d.modifiedDiff = append(d.modifiedDiff, ModifiedPathDiff{
					Path:     d.path,
					Original: original,
					New:      updated,
				})
			}
		}
		return updated, nil
	}

	origSlice, origIsArray := original.([]any)
	newSlice, newIsArray := updated.([]any)

	var newSparse *sparseArray
	if newIsArray {
		if (d.options&RearrangeArrays) != 0 && origIsArray {
			var err error
			newSparse, err = d.rearrangeArray(origSlice, newSlice)
			if err != nil {
				return nil, err
			}
		} else {
			newSparse = newDenseSparseArray(newSlice)
		}
	}

	type keyVal struct {
		strKey string
		intKey int
		isInt  bool
		val    any
	}

	var origEntries []keyVal
	if origIsArray {
		origEntries = make([]keyVal, len(origSlice))
		for i, v := range origSlice {
			origEntries[i] = keyVal{strKey: strconv.Itoa(i), intKey: i, isInt: true, val: v}
		}
	} else {
		origObj := original.(*Object)
		origEntries = make([]keyVal, len(origObj.entries))
		for i, e := range origObj.entries {
			origEntries[i] = keyVal{strKey: e.Key, val: e.Value}
		}
	}

	// Build O(1) lookup + O(N) matched tracking for updated's entries so we
	// never call Object.Delete in a loop (eliminates O(N^2) wide-object scaling).
	var newEntries []Entry
	var newIndex map[string]int
	if newIsArray {
		newEntries = make([]Entry, len(newSparse.keys))
		newIndex = make(map[string]int, len(newSparse.keys))
		for i, k := range newSparse.keys {
			ks := strconv.Itoa(k)
			newEntries[i] = Entry{Key: ks, Value: newSparse.values[k]}
			newIndex[ks] = i
		}
	} else {
		newObj := updated.(*Object)
		newEntries = newObj.entries
		newIndex = newObj.index
	}
	matchedNew := make([]bool, len(newEntries))
	matchedCount := 0

	// Handle array <-> object replacement for merge patch (JsonDiff.php:325-331).
	if merge && newIsArray && !origIsArray {
		merge = false
		mv, err := cloneValue(newSparse.toJSONValue(), d.budget, 0)
		if err != nil {
			return nil, err
		}
		d.merge, err = pointerAddInPlace(d.merge, d.pathItems, mv, PointerRecursiveKeyCreation, d.budget, 0)
		if err != nil {
			return nil, err
		}
	} else if merge && !newIsArray && origIsArray {
		merge = false
		mv, err := cloneValue(updated, d.budget, 0)
		if err != nil {
			return nil, err
		}
		d.merge, err = pointerAddInPlace(d.merge, d.pathItems, mv, PointerRecursiveKeyCreation, d.budget, 0)
		if err != nil {
			return nil, err
		}
	}

	uriFragment := (d.options & JSONURIFragmentID) != 0
	diffCntBefore := d.DiffCnt()
	removedOffset := 0

	var newOrderedObj *Object
	var newOrderedArr *sparseArray
	if newIsArray {
		newOrderedArr = &sparseArray{
			keys:   make([]int, 0, len(newSparse.keys)),
			values: make(map[int]any, len(newSparse.keys)),
		}
	} else {
		newOrderedObj = NewObject()
	}

	for _, origEntry := range origEntries {
		if (d.options & StopOnDiff) != 0 {
			if d.DiffCnt() > 0 {
				return nil, nil
			}
		}

		savedPath := d.path
		savedPathItems := d.pathItems

		actualKeyStr := origEntry.strKey
		if origIsArray && origEntry.isInt {
			actualKeyStr = strconv.Itoa(origEntry.intKey - removedOffset)
		}

		nextPath := savedPath + "/" + EscapeSegment(actualKeyStr, uriFragment)
		if err := d.budget.checkPath(nextPath); err != nil {
			return nil, err
		}
		d.path = nextPath
		d.pathItems = append(d.pathItems, actualKeyStr)

		if idx, exists := newIndex[origEntry.strKey]; exists {
			matchedNew[idx] = true
			matchedCount++
			childRes, err := d.process(origEntry.val, newEntries[idx].Value, depth+1)
			if err != nil {
				return nil, err
			}
			if newIsArray {
				if arrIdx, ok := parseArrayIndexStrict(origEntry.strKey); ok {
					newOrderedArr.keys = append(newOrderedArr.keys, arrIdx)
					newOrderedArr.values[arrIdx] = childRes
				}
			} else {
				newOrderedObj.Set(origEntry.strKey, childRes)
			}
		} else {
			d.removedCnt++
			if (d.options & StopOnDiff) != 0 {
				return nil, nil
			}
			if err := d.budget.chargeBytes(len(d.path) + 8); err != nil {
				return nil, err
			}
			d.removedPaths = append(d.removedPaths, d.path)
			if origIsArray {
				removedOffset++
			}

			if d.patch != nil {
				if err := d.emitPatchOp(RemoveOp(d.path)); err != nil {
					return nil, err
				}
			}

			remCopy, err := cloneValue(origEntry.val, d.budget, 0)
			if err != nil {
				return nil, err
			}
			d.removed, err = pointerAddInPlace(d.removed, d.pathItems, remCopy, PointerRecursiveKeyCreation, d.budget, 0)
			if err != nil {
				return nil, err
			}
			if merge {
				d.merge, err = pointerAddInPlace(d.merge, d.pathItems, nil, PointerRecursiveKeyCreation, d.budget, 0)
				if err != nil {
					return nil, err
				}
			}
		}

		d.path = savedPath
		d.pathItems = savedPathItems
	}

	hasAdditions := matchedCount < len(newEntries)

	// RFC 7396 arrays are replaced as whole values. Replace once here whenever
	// an array changed (removal, modification, or addition) and disable per-item
	// merge additions below so appends never corrupt the replaced array.
	if merge && origIsArray && (d.DiffCnt() > diffCntBefore || hasAdditions) {
		var mergeTarget any = updated
		if newIsArray {
			mergeTarget = newSparse.toJSONValue()
		}
		mv, err := cloneValue(mergeTarget, d.budget, 0)
		if err != nil {
			return nil, err
		}
		d.merge, err = pointerAddInPlace(d.merge, d.pathItems, mv, PointerRecursiveKeyCreation, d.budget, 0)
		if err != nil {
			return nil, err
		}
		merge = false
	}

	// Additions (keys remaining in updated that were not in original).
	for i, e := range newEntries {
		if matchedNew[i] {
			continue
		}
		d.addedCnt++
		if (d.options & StopOnDiff) != 0 {
			return nil, nil
		}
		if newIsArray {
			if idx, ok := parseArrayIndexStrict(e.Key); ok {
				newOrderedArr.keys = append(newOrderedArr.keys, idx)
				newOrderedArr.values[idx] = e.Value
			}
		} else {
			newOrderedObj.Set(e.Key, e.Value)
		}

		addPath := d.path + "/" + EscapeSegment(e.Key, uriFragment)
		if err := d.budget.checkPath(addPath); err != nil {
			return nil, err
		}
		if err := d.budget.chargeBytes(len(addPath) + 8); err != nil {
			return nil, err
		}
		addPathItems := make([]string, len(d.pathItems)+1)
		copy(addPathItems, d.pathItems)
		addPathItems[len(d.pathItems)] = e.Key

		addCopy, err := cloneValue(e.Value, d.budget, 0)
		if err != nil {
			return nil, err
		}
		d.added, err = pointerAddInPlace(d.added, addPathItems, addCopy, PointerRecursiveKeyCreation, d.budget, 0)
		if err != nil {
			return nil, err
		}
		if merge {
			mv, err := cloneValue(e.Value, d.budget, 0)
			if err != nil {
				return nil, err
			}
			d.merge, err = pointerAddInPlace(d.merge, addPathItems, mv, PointerRecursiveKeyCreation, d.budget, 0)
			if err != nil {
				return nil, err
			}
		}

		d.addedPaths = append(d.addedPaths, addPath)
		if d.patch != nil {
			patchVal, err := cloneValue(e.Value, d.budget, 0)
			if err != nil {
				return nil, err
			}
			if err := d.emitPatchOp(AddOp(addPath, patchVal)); err != nil {
				return nil, err
			}
		}
	}

	if newIsArray {
		return newOrderedArr.toJSONValue(), nil
	}
	return newOrderedObj, nil
}

// phpUniqueKeyValue converts a JSON value (other than array/null) to its PHP
// array key string equivalent for uniqueKey matching in rearrangeArray.
func (d *Diff) phpUniqueKeyValue(v any) (string, bool, error) {
	switch x := v.(type) {
	case nil:
		return "", false, nil
	case []any:
		return "", false, nil
	case *Object:
		if x == nil {
			return "", false, nil
		}
		h, err := d.getHasher().xorHashNormalized(x, "", d.budget, 0)
		if err != nil {
			return "", false, err
		}
		return "h:" + string(h), true, nil
	case bool:
		if x {
			return "k:1", true, nil
		}
		return "k:0", true, nil
	case int64:
		return "k:" + strconv.FormatInt(x, 10), true, nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return "", false, ErrInvalidValue
		}
		return "k:" + strconv.FormatInt(int64(x), 10), true, nil
	case string:
		return "k:" + x, true, nil
	default:
		return "", false, nil
	}
}

func (d *Diff) rearrangeArray(original, updated []any) (*sparseArray, error) {
	if len(original) == 0 {
		return d.rearrangeEqualItems(original, updated)
	}
	first, ok := original[0].(*Object)
	if !ok || first == nil {
		return d.rearrangeEqualItems(original, updated)
	}

	uniqueKey := ""
	var uniqueIdx map[string]int

	for _, entry := range first.entries {
		if err := d.budget.chargeWork(1); err != nil {
			return nil, err
		}
		if _, isArr := entry.Value.([]any); isArr {
			continue
		}

		// Start with a small map rather than pre-sizing to len(original) so
		// rejected candidate keys do not trigger quadratic speculative allocations.
		keyIsUnique := true
		candidateIdx := make(map[string]int)
		for idx, item := range original {
			if err := d.budget.chargeWork(1); err != nil {
				return nil, err
			}
			itemObj, ok := item.(*Object)
			if !ok || itemObj == nil {
				return newDenseSparseArray(updated), nil
			}
			val, exists := itemObj.Get(entry.Key)
			if !exists || val == nil {
				keyIsUnique = false
				break
			}
			keyStr, valid, err := d.phpUniqueKeyValue(val)
			if err != nil {
				return nil, err
			}
			if !valid {
				keyIsUnique = false
				break
			}
			if _, dup := candidateIdx[keyStr]; dup {
				keyIsUnique = false
				break
			}
			candidateIdx[keyStr] = idx
		}

		if keyIsUnique {
			uniqueKey = entry.Key
			uniqueIdx = candidateIdx
			break
		}
	}

	if uniqueKey == "" {
		return d.rearrangeEqualItems(original, updated)
	}

	newRearranged := make(map[int]any, len(updated))
	var changedItems []any

	for _, item := range updated {
		if err := d.budget.chargeWork(1); err != nil {
			return nil, err
		}
		itemObj, ok := item.(*Object)
		if !ok || itemObj == nil {
			return newDenseSparseArray(updated), nil
		}
		val, exists := itemObj.Get(uniqueKey)
		if !exists {
			return newDenseSparseArray(updated), nil
		}
		if _, isArr := val.([]any); isArr {
			return newDenseSparseArray(updated), nil
		}

		var keyStr string
		if val == nil {
			keyStr = "k:"
		} else {
			var valid bool
			var err error
			keyStr, valid, err = d.phpUniqueKeyValue(val)
			if err != nil {
				return nil, err
			}
			if !valid {
				return newDenseSparseArray(updated), nil
			}
		}

		if idx, found := uniqueIdx[keyStr]; found {
			if _, taken := newRearranged[idx]; taken {
				return newDenseSparseArray(updated), nil
			}
			newRearranged[idx] = item
		} else {
			changedItems = append(changedItems, item)
		}
	}

	idx := 0
	for _, item := range changedItems {
		for {
			if _, taken := newRearranged[idx]; !taken {
				break
			}
			idx++
		}
		newRearranged[idx] = item
	}

	return mapToSortedSparseArray(newRearranged), nil
}

func (d *Diff) rearrangeEqualItems(original, updated []any) (*sparseArray, error) {
	h := d.getHasher()

	origIdx := make(map[string][]int, len(original))
	for i, item := range original {
		hashBytes, err := h.xorHashNormalized(item, "", d.budget, 0)
		if err != nil {
			return nil, err
		}
		hs := string(hashBytes)
		origIdx[hs] = append(origIdx[hs], i)
	}

	newHashes := make([]string, len(updated))
	for i, item := range updated {
		hashBytes, err := h.xorHashNormalized(item, "", d.budget, 0)
		if err != nil {
			return nil, err
		}
		newHashes[i] = string(hashBytes)
	}

	newRearranged := make(map[int]any, len(updated))
	var changedItems []any
	for i, hs := range newHashes {
		queue := origIdx[hs]
		if len(queue) > 0 {
			j := queue[0]
			origIdx[hs] = queue[1:]
			newRearranged[j] = updated[i]
		} else {
			changedItems = append(changedItems, updated[i])
		}
	}

	idx := 0
	for _, item := range changedItems {
		for {
			if _, taken := newRearranged[idx]; !taken {
				break
			}
			idx++
		}
		newRearranged[idx] = item
	}

	return mapToSortedSparseArray(newRearranged), nil
}

func mapToSortedSparseArray(m map[int]any) *sparseArray {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return &sparseArray{
		keys:   keys,
		values: m,
	}
}

func fmtInvalidNil(name string) error {
	return fmt.Errorf("%w: nil %s", ErrInvalidConfig, name)
}
