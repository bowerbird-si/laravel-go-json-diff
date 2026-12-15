package jsondiff

// ApplyMergePatch applies an RFC 7396 JSON Merge Patch to a bounded deep copy
// of original without mutating the caller's input.
// PHP equivalent: Swaggest\JsonDiff\JsonMergePatch::apply.
func ApplyMergePatch(original, patch any, opts ...Option) (any, error) {
	cfg, err := resolveDiffConfig(opts)
	if err != nil {
		return nil, err
	}
	bOrig := newBudget(cfg.limits)
	normOrig, err := normalizeValue(original, bOrig, 0)
	if err != nil {
		return nil, err
	}
	bPatch := newBudget(cfg.limits)
	normPatch, err := normalizeValue(patch, bPatch, 0)
	if err != nil {
		return nil, err
	}
	bOut := newBudget(cfg.limits)
	return applyMergePatchInPlace(normOrig, normPatch, bOut, 0)
}

// ApplyMergePatchJSON parses original and patch JSON documents under [Limits],
// applies the RFC 7396 merge patch, and marshals the result back to JSON.
func ApplyMergePatchJSON(original, patch []byte, opts ...Option) ([]byte, error) {
	cfg, err := resolveDiffConfig(opts)
	if err != nil {
		return nil, err
	}
	normOrig, err := parseJSONWithLimits(original, cfg.limits)
	if err != nil {
		return nil, err
	}
	normPatch, err := parseJSONWithLimits(patch, cfg.limits)
	if err != nil {
		return nil, err
	}
	bOut := newBudget(cfg.limits)
	res, err := applyMergePatchInPlace(normOrig, normPatch, bOut, 0)
	if err != nil {
		return nil, err
	}
	return MarshalJSON(res)
}

// MergePatch computes the RFC 7396 JSON Merge Patch transforming original into
// updated.
// PHP equivalent: (new Swaggest\JsonDiff\JsonDiff($original, $new, JsonDiff::SKIP_JSON_PATCH))->getMergePatch().
func MergePatch(original, updated any, opts ...Option) (any, error) {
	allOpts := make([]Option, 0, len(opts)+1)
	allOpts = append(allOpts, WithOptions(SkipJSONPatch))
	allOpts = append(allOpts, opts...)
	diff, err := New(original, updated, allOpts...)
	if err != nil {
		return nil, err
	}
	return diff.MergePatch(), nil
}

// applyMergePatchInPlace follows Swaggest\JsonDiff\JsonMergePatch::apply
// while enforcing depth and node/byte budgets.
func applyMergePatchInPlace(original, patch any, b *budget, depth int) (any, error) {
	if err := b.checkDepth(depth); err != nil {
		return nil, err
	}
	if patch == nil {
		return nil, nil
	}
	patchObj, ok := patch.(*Object)
	if !ok || patchObj == nil {
		return cloneValue(patch, b, depth)
	}

	for _, e := range patchObj.entries {
		if e.Value == nil {
			if origObj, isObj := original.(*Object); isObj && origObj != nil {
				origObj.Delete(e.Key)
			}
			continue
		}
		origObj, isObj := original.(*Object)
		if !isObj || origObj == nil {
			if err := b.chargeNode(16); err != nil {
				return nil, err
			}
			origObj = NewObject()
			original = origObj
		}
		branch, exists := origObj.Get(e.Key)
		if !exists || branch == nil {
			if err := b.chargeNode(16); err != nil {
				return nil, err
			}
			branch = NewObject()
		}
		if err := b.chargeBytes(len(e.Key)); err != nil {
			return nil, err
		}
		updatedBranch, err := applyMergePatchInPlace(branch, e.Value, b, depth+1)
		if err != nil {
			return nil, err
		}
		origObj.Set(e.Key, updatedBranch)
	}
	return original, nil
}
