package jsondiff

// ApplyMergePatch applies an RFC 7396 JSON Merge Patch to a bounded deep copy
// of original without mutating the caller's input. Retained and inserted nodes
// share one resource budget so the resulting document cannot exceed [Limits].
// PHP equivalent: Swaggest\JsonDiff\JsonMergePatch::apply.
func ApplyMergePatch(original, patch any, opts ...Option) (any, error) {
	cfg, err := resolveDiffConfig(opts)
	if err != nil {
		return nil, err
	}
	bPatch := newBudget(cfg.limits)
	normPatch, err := normalizeValue(patch, bPatch, 0)
	if err != nil {
		return nil, err
	}
	// Shared budget covers both retained nodes from original and nodes inserted
	// from patch so the returned tree cannot exceed MaxNodes / MaxDocumentBytes.
	bOut := newBudget(cfg.limits)
	normOrig, err := normalizeValue(original, bOut, 0)
	if err != nil {
		return nil, err
	}
	return applyMergePatchInPlace(normOrig, normPatch, bOut, 0)
}

// ApplyMergePatchJSON parses original and patch JSON documents under [Limits],
// applies the RFC 7396 merge patch, and marshals the result back to JSON
// bounded by [Limits.MaxDocumentBytes].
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
	clonedOrig, err := cloneValue(normOrig, bOut, 0)
	if err != nil {
		return nil, err
	}
	res, err := applyMergePatchInPlace(clonedOrig, normPatch, bOut, 0)
	if err != nil {
		return nil, err
	}
	return MarshalJSONWithLimits(res, cfg.limits)
}

// MergePatch computes an RFC 7396 JSON Merge Patch that transforms original
// into updated when applied with [ApplyMergePatch].
//
// Supported options are [WithLimits], [WithSkipPaths], and
// [WithOptions]([JSONURIFragmentID]) (to match URI-fragment skip paths).
//
// Unlike [Diff.MergePatch] (which follows PHP's JsonDiff::getMergePatch
// conventions), MergePatch emits whole-array replacements, preserves numeric
// object keys, and returns updated directly when an unchanged target is not a
// JSON object. Note RFC 7396's inherent specification limit: an explicit null
// member in updated cannot be distinguished from key deletion by a merge patch.
func MergePatch(original, updated any, opts ...Option) (any, error) {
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
	var skipSet map[string]struct{}
	if len(cfg.skipPaths) > 0 {
		skipSet = make(map[string]struct{}, len(cfg.skipPaths))
		for _, p := range cfg.skipPaths {
			skipSet[p] = struct{}{}
		}
	}
	uriFragment := (cfg.flags & JSONURIFragmentID) != 0
	rootPath := ""
	if uriFragment {
		rootPath = "#"
	}
	bOut := newBudget(cfg.limits)
	return generateRFC7396MergePatch(normOrig, normNew, rootPath, skipSet, uriFragment, bOut, 0)
}

func generateRFC7396MergePatch(original, updated any, path string, skipSet map[string]struct{}, uriFragment bool, b *budget, depth int) (any, error) {
	if err := b.checkDepth(depth); err != nil {
		return nil, err
	}
	if err := b.chargeWork(1); err != nil {
		return nil, err
	}

	origObj, origIsObj := original.(*Object)
	newObj, newIsObj := updated.(*Object)
	if !origIsObj || origObj == nil || !newIsObj || newObj == nil {
		return cloneValue(updated, b, depth)
	}

	if err := b.chargeNode(16); err != nil {
		return nil, err
	}
	patch := NewObject()
	for _, e := range origObj.entries {
		childPath := ""
		if len(skipSet) > 0 {
			childPath = path + "/" + EscapeSegment(e.Key, uriFragment)
			if err := b.checkPath(childPath); err != nil {
				return nil, err
			}
			if _, skip := skipSet[childPath]; skip {
				continue
			}
		}
		newVal, exists := newObj.Get(e.Key)
		if !exists {
			if err := b.chargeNode(len(e.Key) + 8); err != nil {
				return nil, err
			}
			patch.Set(e.Key, nil)
			continue
		}
		eq, err := jsonDeepEqual(e.Value, newVal, b, depth+1)
		if err != nil {
			return nil, err
		}
		if eq {
			continue
		}
		sub, err := generateRFC7396MergePatch(e.Value, newVal, childPath, skipSet, uriFragment, b, depth+1)
		if err != nil {
			return nil, err
		}
		if err := b.chargeBytes(len(e.Key)); err != nil {
			return nil, err
		}
		patch.Set(e.Key, sub)
	}

	for _, e := range newObj.entries {
		if origObj.Has(e.Key) {
			continue
		}
		if len(skipSet) > 0 {
			childPath := path + "/" + EscapeSegment(e.Key, uriFragment)
			if err := b.checkPath(childPath); err != nil {
				return nil, err
			}
			if _, skip := skipSet[childPath]; skip {
				continue
			}
		}
		if err := b.chargeBytes(len(e.Key)); err != nil {
			return nil, err
		}
		valCopy, err := cloneValue(e.Value, b, depth+1)
		if err != nil {
			return nil, err
		}
		patch.Set(e.Key, valCopy)
	}
	return patch, nil
}

// applyMergePatchInPlace follows RFC 7396 Section 2 while enforcing depth,
// node, byte, and linear deletion work bounds.
func applyMergePatchInPlace(original, patch any, b *budget, depth int) (any, error) {
	if err := b.checkDepth(depth); err != nil {
		return nil, err
	}
	if err := b.chargeWork(1); err != nil {
		return nil, err
	}
	if patch == nil {
		return nil, nil
	}
	patchObj, ok := patch.(*Object)
	if !ok || patchObj == nil {
		return cloneValue(patch, b, depth)
	}

	origObj, isObj := original.(*Object)
	if !isObj || origObj == nil {
		if err := b.chargeNode(16); err != nil {
			return nil, err
		}
		origObj = NewObject()
	}

	// Collect deletions and apply in a single O(N) pass to avoid O(N*M) shifting
	// on wide objects.
	var doomed map[string]struct{}
	for _, e := range patchObj.entries {
		if e.Value == nil {
			if origObj.Has(e.Key) {
				if doomed == nil {
					doomed = make(map[string]struct{})
				}
				doomed[e.Key] = struct{}{}
			}
			continue
		}
		if doomed != nil {
			delete(doomed, e.Key)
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
	if len(doomed) > 0 {
		if err := b.chargeWork(len(origObj.entries)); err != nil {
			return nil, err
		}
		origObj.deleteBatch(doomed)
	}
	return origObj, nil
}
