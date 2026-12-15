package jsondiff_test

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/bowerbird-si/laravel-go-json-diff"
)

func fixturesDir(t *testing.T) string {
	t.Helper()
	if dir := os.Getenv("JSON_DIFF_FIXTURES_DIR"); dir != "" {
		return dir
	}
	return filepath.Join("testdata", "conformance")
}

func loadFixtureObject(t *testing.T, filename string) *jsondiff.Object {
	t.Helper()
	path := filepath.Join(fixturesDir(t), filename)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	val, err := jsondiff.ParseJSON(raw)
	if err != nil {
		t.Fatalf("parse fixture %s: %v", path, err)
	}
	obj, ok := val.(*jsondiff.Object)
	if !ok {
		t.Fatalf("fixture %s root is %T, want *Object", path, val)
	}
	return obj
}

func getString(obj *jsondiff.Object, key string) string {
	v, ok := obj.Get(key)
	if !ok || v == nil {
		return ""
	}
	s, _ := v.(string)
	return s
}

func getBool(obj *jsondiff.Object, key string, def bool) bool {
	v, ok := obj.Get(key)
	if !ok || v == nil {
		return def
	}
	b, ok := v.(bool)
	if !ok {
		return def
	}
	return b
}

func getInt(obj *jsondiff.Object, key string) int {
	v, ok := obj.Get(key)
	if !ok || v == nil {
		return 0
	}
	i, _ := v.(int64)
	return int(i)
}

func getStringSlice(obj *jsondiff.Object, key string) []string {
	v, ok := obj.Get(key)
	if !ok || v == nil {
		return nil
	}
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, len(arr))
	for i, item := range arr {
		out[i], _ = item.(string)
	}
	return out
}

func parseDiffOptions(t *testing.T, names []string) jsondiff.DiffOption {
	t.Helper()
	var mask jsondiff.DiffOption
	for _, name := range names {
		switch name {
		case "rearrange_arrays":
			mask |= jsondiff.RearrangeArrays
		case "stop_on_diff":
			mask |= jsondiff.StopOnDiff
		case "json_uri_fragment_id":
			mask |= jsondiff.JSONURIFragmentID
		case "skip_json_patch":
			mask |= jsondiff.SkipJSONPatch
		case "skip_json_merge_patch":
			mask |= jsondiff.SkipJSONMergePatch
		case "tolerate_associative_arrays":
			mask |= jsondiff.TolerateAssociativeArrays
		case "collect_modified_diff":
			mask |= jsondiff.CollectModifiedDiff
		case "skip_test_ops":
			mask |= jsondiff.SkipTestOps
		default:
			t.Fatalf("unknown diff option %q", name)
		}
	}
	return mask
}

func parsePatchFlags(t *testing.T, names []string) jsondiff.PatchFlag {
	t.Helper()
	var mask jsondiff.PatchFlag
	for _, name := range names {
		switch name {
		case "strict_mode":
			mask |= jsondiff.PatchStrictMode
		case "tolerate_associative_arrays":
			mask |= jsondiff.PatchTolerateAssociativeArrays
		default:
			t.Fatalf("unknown patch flag %q", name)
		}
	}
	return mask
}

func parsePointerFlags(t *testing.T, names []string) jsondiff.PointerFlag {
	t.Helper()
	var mask jsondiff.PointerFlag
	for _, name := range names {
		switch name {
		case "recursive_key_creation":
			mask |= jsondiff.PointerRecursiveKeyCreation
		case "strict_mode":
			mask |= jsondiff.PointerStrictMode
		case "skip_if_isset":
			mask |= jsondiff.PointerSkipIfIsset
		case "tolerate_associative_arrays":
			mask |= jsondiff.PointerTolerateAssociativeArrays
		default:
			t.Fatalf("unknown pointer flag %q", name)
		}
	}
	return mask
}

// assertJSONEqualUnordered compares two decoded JSON values independently of
// jsondiff.New using strict container-type and scalar-type equality (objects
// compared ignoring key order, arrays compared in exact order, int64 and
// float64 distinguished to match PHP json_decode fixtures).
func assertJSONEqualUnordered(t *testing.T, label string, got, want any) {
	t.Helper()
	if !independentJSONEqual(got, want) {
		t.Errorf("%s mismatch:\ngot:  %s\nwant: %s", label, mustJSON(t, got), mustJSON(t, want))
	}
}

func independentJSONEqual(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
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
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !independentJSONEqual(x[i], y[i]) {
				return false
			}
		}
		return true
	case *jsondiff.Object:
		y, ok := b.(*jsondiff.Object)
		if !ok || (x == nil) != (y == nil) {
			return false
		}
		if x == nil {
			return true
		}
		if x.Len() != y.Len() {
			return false
		}
		for _, e := range x.Entries() {
			yv, exists := y.Get(e.Key)
			if !exists || !independentJSONEqual(e.Value, yv) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func assertStringSlicesEqual(t *testing.T, label string, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s: got %v (len %d), want %v (len %d)", label, got, len(got), want, len(want))
		return
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%s[%d]: got %q, want %q", label, i, got[i], want[i])
		}
	}
}

func classifyErrorKind(err error) string {
	var mf *jsondiff.MissingFieldError
	if errors.As(err, &mf) {
		return "missing_field"
	}
	var ift *jsondiff.InvalidFieldTypeError
	if errors.As(err, &ift) {
		return "invalid_field_type"
	}
	var unk *jsondiff.UnknownOperationError
	if errors.As(err, &unk) {
		return "unknown_operation"
	}
	var tf *jsondiff.TestFailedError
	if errors.As(err, &tf) {
		return "test_failed"
	}
	var pe *jsondiff.PathError
	if errors.As(err, &pe) {
		return "path_error"
	}
	if errors.Is(err, jsondiff.ErrInvalidPointer) ||
		errors.Is(err, jsondiff.ErrKeyNotFound) ||
		errors.Is(err, jsondiff.ErrNonExistentPath) ||
		errors.Is(err, jsondiff.ErrInvalidArrayIndex) ||
		errors.Is(err, jsondiff.ErrIndexOutOfBounds) ||
		errors.Is(err, jsondiff.ErrNegativeIndex) {
		return "pointer_error"
	}
	return "diff_error"
}

func stripPCREDelimiters(pattern string) string {
	if len(pattern) >= 2 && pattern[0] == pattern[len(pattern)-1] {
		switch pattern[0] {
		case '~', '/', '#', '%', '@':
			return pattern[1 : len(pattern)-1]
		}
	}
	return pattern
}

func TestConformanceManifest(t *testing.T) {
	t.Parallel()
	manifest := loadFixtureObject(t, "manifest.json")
	files := getStringSlice(manifest, "files")
	if len(files) == 0 {
		t.Fatal("manifest lists no fixture files")
	}
	total := 0
	for _, file := range files {
		suite := loadFixtureObject(t, file)
		casesVal, _ := suite.Get("cases")
		cases, _ := casesVal.([]any)
		total += len(cases)
	}
	wantCount := getInt(manifest, "case_count")
	if total != wantCount {
		t.Errorf("total cases across fixture files = %d, manifest case_count = %d", total, wantCount)
	}
}

func TestConformanceDiff(t *testing.T) {
	t.Parallel()
	suite := loadFixtureObject(t, "diff.json")
	casesVal, _ := suite.Get("cases")
	cases := casesVal.([]any)

	for _, rawCase := range cases {
		c := rawCase.(*jsondiff.Object)
		id := getString(c, "id")
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			orig, _ := c.Get("original")
			upd, _ := c.Get("new")
			flags := parseDiffOptions(t, getStringSlice(c, "options"))
			skipPaths := getStringSlice(c, "skip_paths")
			expVal, _ := c.Get("expected")
			exp := expVal.(*jsondiff.Object)

			diff, err := jsondiff.New(orig, upd,
				jsondiff.WithOptions(flags),
				jsondiff.WithSkipPaths(skipPaths...),
			)
			if err != nil {
				t.Fatalf("jsondiff.New: %v", err)
			}

			if got, want := diff.DiffCnt(), getInt(exp, "diff_cnt"); got != want {
				t.Errorf("DiffCnt = %d, want %d", got, want)
			}
			if got, want := diff.AddedCnt(), getInt(exp, "added_cnt"); got != want {
				t.Errorf("AddedCnt = %d, want %d", got, want)
			}
			if got, want := diff.RemovedCnt(), getInt(exp, "removed_cnt"); got != want {
				t.Errorf("RemovedCnt = %d, want %d", got, want)
			}
			if got, want := diff.ModifiedCnt(), getInt(exp, "modified_cnt"); got != want {
				t.Errorf("ModifiedCnt = %d, want %d", got, want)
			}

			assertStringSlicesEqual(t, "AddedPaths", diff.AddedPaths(), getStringSlice(exp, "added_paths"))
			assertStringSlicesEqual(t, "RemovedPaths", diff.RemovedPaths(), getStringSlice(exp, "removed_paths"))
			assertStringSlicesEqual(t, "ModifiedPaths", diff.ModifiedPaths(), getStringSlice(exp, "modified_paths"))

			wantAdded, _ := exp.Get("added")
			assertJSONEqualUnordered(t, "Added", diff.Added(), wantAdded)

			wantRemoved, _ := exp.Get("removed")
			assertJSONEqualUnordered(t, "Removed", diff.Removed(), wantRemoved)

			wantModOrig, _ := exp.Get("modified_original")
			assertJSONEqualUnordered(t, "ModifiedOriginal", diff.ModifiedOriginal(), wantModOrig)

			wantModNew, _ := exp.Get("modified_new")
			assertJSONEqualUnordered(t, "ModifiedNew", diff.ModifiedNew(), wantModNew)

			// ModifiedDiff
			wantModDiffVal, _ := exp.Get("modified_diff")
			wantModDiff, _ := wantModDiffVal.([]any)
			gotModDiff := diff.ModifiedDiff()
			if len(gotModDiff) != len(wantModDiff) {
				t.Errorf("len(ModifiedDiff) = %d, want %d", len(gotModDiff), len(wantModDiff))
			} else {
				for i, item := range wantModDiff {
					mObj := item.(*jsondiff.Object)
					if gotModDiff[i].Path != getString(mObj, "path") {
						t.Errorf("ModifiedDiff[%d].Path = %q, want %q", i, gotModDiff[i].Path, getString(mObj, "path"))
					}
					wo, _ := mObj.Get("original")
					wn, _ := mObj.Get("new")
					assertJSONEqualUnordered(t, "ModifiedDiff.Original", gotModDiff[i].Original, wo)
					assertJSONEqualUnordered(t, "ModifiedDiff.New", gotModDiff[i].New, wn)
				}
			}

			// Exact key-order check via rearranged_json!
			if wantRearrJSON := getString(exp, "rearranged_json"); wantRearrJSON != "" {
				if got := mustJSON(t, diff.Rearranged()); got != wantRearrJSON {
					t.Errorf("Rearranged JSON (exact key order):\ngot:  %s\nwant: %s", got, wantRearrJSON)
				}
			}

			// Patch
			wantPatch, _ := exp.Get("patch")
			if wantPatch == nil {
				if diff.Patch() != nil {
					t.Errorf("expected nil Patch, got %s", mustJSON(t, diff.Patch().Export()))
				}
			} else {
				if diff.Patch() == nil {
					t.Fatalf("expected non-nil Patch")
				}
				assertJSONEqualUnordered(t, "Patch", diff.Patch().Export(), wantPatch)
			}

			// MergePatch
			wantMerge, _ := exp.Get("merge_patch")
			assertJSONEqualUnordered(t, "MergePatch", diff.MergePatch(), wantMerge)

			// Patch roundtrip
			if wantApplied, hasApplied := exp.Get("patch_applied"); hasApplied && diff.Patch() != nil {
				applied, err := diff.Patch().Apply(orig)
				if err != nil {
					t.Fatalf("Patch.Apply roundtrip: %v", err)
				}
				assertJSONEqualUnordered(t, "PatchApplied", applied, wantApplied)
			}
		})
	}
}

func runPatchSuite(t *testing.T, filename string) {
	t.Helper()
	suite := loadFixtureObject(t, filename)
	casesVal, _ := suite.Get("cases")
	cases := casesVal.([]any)

	for _, rawCase := range cases {
		c := rawCase.(*jsondiff.Object)
		id := getString(c, "id")
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			doc, _ := c.Get("doc")
			patchData, _ := c.Get("patch")
			flags := parsePatchFlags(t, getStringSlice(c, "flags"))
			stopOnError := getBool(c, "stop_on_error", true)
			expVal, _ := c.Get("expected")
			exp := expVal.(*jsondiff.Object)
			wantOK := getBool(exp, "ok", false)

			patch, err := jsondiff.ImportPatch(patchData, jsondiff.WithPatchFlags(flags))
			if err != nil {
				if wantOK {
					t.Fatalf("unexpected ImportPatch error: %v", err)
				}
				assertExpectedError(t, err, exp)
				return
			}

			if wantOK {
				wantExported, _ := exp.Get("exported")
				assertJSONEqualUnordered(t, "Exported", patch.Export(), wantExported)
			}

			if stopOnError {
				res, err := patch.Apply(doc)
				if wantOK {
					if err != nil {
						t.Fatalf("unexpected Apply error: %v", err)
					}
					wantDoc, _ := exp.Get("doc")
					assertJSONEqualUnordered(t, "AppliedDoc", res, wantDoc)
				} else {
					if err == nil {
						t.Fatalf("expected Apply error, got doc %s", mustJSON(t, res))
					}
					assertExpectedError(t, err, exp)
				}
			} else {
				res, errs := patch.ApplyContinueOnError(doc)
				if !wantOK {
					t.Fatalf("fixture with stop_on_error=false expected ok=false")
				}
				wantDoc, _ := exp.Get("doc")
				assertJSONEqualUnordered(t, "AppliedDoc", res, wantDoc)

				wantErrsVal, _ := exp.Get("errors")
				wantErrs, _ := wantErrsVal.([]any)
				if len(errs) != len(wantErrs) {
					t.Fatalf("len(errors) = %d (%v), want %d", len(errs), errs, len(wantErrs))
				}
				for i, we := range wantErrs {
					checkErrorObject(t, errs[i], we.(*jsondiff.Object))
				}
			}
		})
	}
}

func assertExpectedError(t *testing.T, err error, exp *jsondiff.Object) {
	t.Helper()
	errVal, ok := exp.Get("error")
	if !ok || errVal == nil {
		return
	}
	checkErrorObject(t, err, errVal.(*jsondiff.Object))
}

func checkErrorObject(t *testing.T, err error, wantErr *jsondiff.Object) {
	t.Helper()
	wantKind := getString(wantErr, "kind")
	gotKind := classifyErrorKind(err)
	if gotKind != wantKind {
		t.Errorf("error kind = %q, want %q (err=%v)", gotKind, wantKind, err)
	}
	switch wantKind {
	case "missing_field":
		var mf *jsondiff.MissingFieldError
		if errors.As(err, &mf) {
			if wantField := getString(wantErr, "field"); mf.Field != wantField {
				t.Errorf("MissingFieldError.Field = %q, want %q", mf.Field, wantField)
			}
		}
	case "invalid_field_type":
		var ift *jsondiff.InvalidFieldTypeError
		if errors.As(err, &ift) {
			if wantField := getString(wantErr, "field"); ift.Field != wantField {
				t.Errorf("InvalidFieldTypeError.Field = %q, want %q", ift.Field, wantField)
			}
			if wantType := getString(wantErr, "expected_type"); ift.ExpectedType != wantType {
				t.Errorf("InvalidFieldTypeError.ExpectedType = %q, want %q", ift.ExpectedType, wantType)
			}
		}
	case "path_error":
		var pe *jsondiff.PathError
		if errors.As(err, &pe) {
			if wantField := getString(wantErr, "field"); pe.Field != wantField {
				t.Errorf("PathError.Field = %q, want %q", pe.Field, wantField)
			}
			if _, hasIdx := wantErr.Get("op_index"); hasIdx {
				if pe.OpIndex != getInt(wantErr, "op_index") {
					t.Errorf("PathError.OpIndex = %d, want %d", pe.OpIndex, getInt(wantErr, "op_index"))
				}
			}
		}
	case "test_failed":
		var tf *jsondiff.TestFailedError
		if errors.As(err, &tf) {
			if wantActual, ok := wantErr.Get("actual"); ok {
				assertJSONEqualUnordered(t, "TestFailed.ActualValue", tf.ActualValue, wantActual)
			}
		}
	}
}

func TestConformancePatch(t *testing.T) {
	t.Parallel()
	runPatchSuite(t, "patch.json")
}

func TestConformanceRFC6902Examples(t *testing.T) {
	t.Parallel()
	runPatchSuite(t, "rfc6902-examples.json")
}

func TestConformanceRFC7396Examples(t *testing.T) {
	t.Parallel()
	suite := loadFixtureObject(t, "rfc7396-examples.json")
	casesVal, _ := suite.Get("cases")
	cases := casesVal.([]any)

	for _, rawCase := range cases {
		c := rawCase.(*jsondiff.Object)
		id := getString(c, "id")
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			doc, _ := c.Get("doc")
			patch, _ := c.Get("patch")
			expVal, _ := c.Get("expected")
			exp := expVal.(*jsondiff.Object)

			gotDoc, err := jsondiff.ApplyMergePatch(doc, patch)
			if err != nil {
				t.Fatalf("ApplyMergePatch: %v", err)
			}
			wantDoc, _ := exp.Get("doc")
			assertJSONEqualUnordered(t, "MergePatchDoc", gotDoc, wantDoc)

			genMP, err := jsondiff.MergePatch(doc, gotDoc)
			if err != nil {
				t.Fatalf("MergePatch: %v", err)
			}
			wantMP, _ := exp.Get("generated_merge_patch")
			assertJSONEqualUnordered(t, "GeneratedMergePatch", genMP, wantMP)

			rtDoc, err := jsondiff.ApplyMergePatch(doc, genMP)
			if err != nil {
				t.Fatalf("roundtrip ApplyMergePatch: %v", err)
			}
			wantRT, _ := exp.Get("roundtrip_doc")
			assertJSONEqualUnordered(t, "RoundtripDoc", rtDoc, wantRT)
		})
	}
}

func TestConformancePointer(t *testing.T) {
	t.Parallel()
	suite := loadFixtureObject(t, "pointer.json")
	casesVal, _ := suite.Get("cases")
	cases := casesVal.([]any)

	for _, rawCase := range cases {
		c := rawCase.(*jsondiff.Object)
		id := getString(c, "id")
		op := getString(c, "op")
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			expVal, _ := c.Get("expected")
			exp := expVal.(*jsondiff.Object)
			wantOK := getBool(exp, "ok", false)

			switch op {
			case "escape_segment":
				got := jsondiff.EscapeSegment(getString(c, "key"), getBool(c, "uri_fragment", false))
				if want := getString(exp, "result"); got != want {
					t.Errorf("EscapeSegment = %q, want %q", got, want)
				}
			case "build_path":
				got := jsondiff.BuildPath(getStringSlice(c, "segments"), getBool(c, "uri_fragment", false))
				if want := getString(exp, "result"); got != want {
					t.Errorf("BuildPath = %q, want %q", got, want)
				}
			case "split_path":
				got, err := jsondiff.SplitPath(getString(c, "path"))
				if wantOK {
					if err != nil {
						t.Fatalf("SplitPath error: %v", err)
					}
					assertStringSlicesEqual(t, "SplitPath", got, getStringSlice(exp, "segments"))
				} else if err == nil {
					t.Fatalf("expected SplitPath error, got %v", got)
				}
			case "get":
				doc, _ := c.Get("doc")
				got, err := jsondiff.PointerGetByPath(doc, getString(c, "pointer"))
				if wantOK {
					if err != nil {
						t.Fatalf("PointerGetByPath error: %v", err)
					}
					wantVal, _ := exp.Get("value")
					assertJSONEqualUnordered(t, "PointerGet", got, wantVal)
				} else if err == nil {
					t.Fatalf("expected PointerGetByPath error, got %v", got)
				}
			case "add":
				doc, _ := c.Get("doc")
				val, _ := c.Get("value")
				flags := parsePointerFlags(t, getStringSlice(c, "flags"))
				segs, err := jsondiff.SplitPath(getString(c, "pointer"))
				if err == nil {
					doc, err = jsondiff.PointerAdd(doc, segs, val, flags)
				}
				if wantOK {
					if err != nil {
						t.Fatalf("PointerAdd error: %v", err)
					}
					wantDoc, _ := exp.Get("doc")
					assertJSONEqualUnordered(t, "PointerAdd", doc, wantDoc)
				} else if err == nil {
					t.Fatalf("expected PointerAdd error, got %s", mustJSON(t, doc))
				}
			case "remove":
				doc, _ := c.Get("doc")
				flags := parsePointerFlags(t, getStringSlice(c, "flags"))
				segs, err := jsondiff.SplitPath(getString(c, "pointer"))
				var removed any
				if err == nil {
					doc, removed, err = jsondiff.PointerRemove(doc, segs, flags)
				}
				if wantOK {
					if err != nil {
						t.Fatalf("PointerRemove error: %v", err)
					}
					wantDoc, _ := exp.Get("doc")
					wantRemoved, _ := exp.Get("removed")
					assertJSONEqualUnordered(t, "PointerRemove.Doc", doc, wantDoc)
					assertJSONEqualUnordered(t, "PointerRemove.Removed", removed, wantRemoved)
				} else if err == nil {
					t.Fatalf("expected PointerRemove error, got %s", mustJSON(t, doc))
				}
			default:
				t.Fatalf("unknown pointer op %q", op)
			}
		})
	}
}

func TestConformanceHashAndReplace(t *testing.T) {
	t.Parallel()
	suite := loadFixtureObject(t, "hash-and-replace.json")
	casesVal, _ := suite.Get("cases")
	cases := casesVal.([]any)

	for _, rawCase := range cases {
		c := rawCase.(*jsondiff.Object)
		id := getString(c, "id")
		op := getString(c, "op")
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			expVal, _ := c.Get("expected")
			exp := expVal.(*jsondiff.Object)

			switch op {
			case "xor_hash":
				data, _ := c.Get("data")
				flags := parseDiffOptions(t, getStringSlice(c, "options"))
				path := getString(c, "path")
				hasher, err := jsondiff.NewHasher(jsondiff.WithOptions(flags))
				if err != nil {
					t.Fatalf("NewHasher: %v", err)
				}
				raw, err := hasher.XorHash(data, path)
				if err != nil {
					t.Fatalf("XorHash: %v", err)
				}
				if got, want := hex.EncodeToString(raw), getString(exp, "hex"); got != want {
					t.Errorf("XorHash hex:\ngot:  %s\nwant: %s", got, want)
				}
				if got, want := len(raw), getInt(exp, "len"); got != want {
					t.Errorf("XorHash len = %d, want %d", got, want)
				}
			case "value_replace":
				data, _ := c.Get("data")
				search, _ := c.Get("search")
				repl, _ := c.Get("replace")
				var opts []jsondiff.ReplaceOption
				if pf := getString(c, "path_filter"); pf != "" {
					opts = append(opts, jsondiff.WithPathFilterPattern(stripPCREDelimiters(pf)))
				}
				vr, err := jsondiff.NewValueReplacer(search, repl, opts...)
				if err != nil {
					t.Fatalf("NewValueReplacer: %v", err)
				}
				res, err := vr.Process(data)
				if err != nil {
					t.Fatalf("Process: %v", err)
				}
				wantRes, _ := exp.Get("result")
				assertJSONEqualUnordered(t, "ValueReplace.Result", res, wantRes)
				assertStringSlicesEqual(t, "ValueReplace.AffectedPaths", vr.AffectedPaths(), getStringSlice(exp, "affected_paths"))
			default:
				t.Fatalf("unknown hash/replace op %q", op)
			}
		})
	}
}

func TestTolerateAssociativeArraysFlagsAccepted(t *testing.T) {
	t.Parallel()

	diff, err := jsondiff.New(
		map[string]any{"a": 1, "b": 2},
		map[string]any{"a": 1, "b": 3},
		jsondiff.WithOptions(jsondiff.TolerateAssociativeArrays),
	)
	if err != nil {
		t.Fatalf("Diff with TolerateAssociativeArrays: %v", err)
	}
	if diff.DiffCnt() != 1 {
		t.Fatalf("DiffCnt = %d, want 1", diff.DiffCnt())
	}

	patch, err := jsondiff.ImportPatchJSON(
		[]byte(`[{"op":"replace","path":"/b","value":3}]`),
		jsondiff.WithPatchFlags(jsondiff.PatchTolerateAssociativeArrays),
	)
	if err != nil {
		t.Fatalf("ImportPatchJSON with PatchTolerateAssociativeArrays: %v", err)
	}
	res, err := patch.Apply(map[string]any{"a": 1, "b": 2})
	if err != nil {
		t.Fatalf("Patch.Apply: %v", err)
	}
	if got := mustJSON(t, res); got != `{"a":1,"b":3}` {
		t.Errorf("Apply = %s", got)
	}
}

func TestRFC7396NonObjectWithEmptyOrNullOnlyPatch(t *testing.T) {
	t.Parallel()

	got1, err := jsondiff.ApplyMergePatchJSON([]byte(`[1,2]`), []byte(`{}`))
	if err != nil || string(got1) != `{}` {
		t.Errorf("ApplyMergePatchJSON([1,2], {}) = (%s, %v), want {}", got1, err)
	}
	got2, err := jsondiff.ApplyMergePatchJSON([]byte(`[1,2]`), []byte(`{"a":null}`))
	if err != nil || string(got2) != `{}` {
		t.Errorf("ApplyMergePatchJSON([1,2], {\"a\":null}) = (%s, %v), want {}", got2, err)
	}
}

func TestPatchOpBuilderAllSixOps(t *testing.T) {
	t.Parallel()

	p, err := jsondiff.NewPatch()
	if err != nil {
		t.Fatal(err)
	}
	p.Op(jsondiff.AddOp("/added", "v1")).
		Op(jsondiff.TestOp("/added", "v1")).
		Op(jsondiff.ReplaceOp("/added", "v2")).
		Op(jsondiff.CopyOp("/copied", "/added")).
		Op(jsondiff.MoveOp("/moved", "/copied")).
		Op(jsondiff.RemoveOp("/added"))

	if p.Len() != 6 {
		t.Fatalf("Len() = %d, want 6", p.Len())
	}
	if err := p.Validate(); err != nil {
		t.Fatalf("Validate(): %v", err)
	}
	out, err := p.ApplyJSON([]byte(`{}`))
	if err != nil {
		t.Fatalf("ApplyJSON: %v", err)
	}
	if string(out) != `{"moved":"v2"}` {
		t.Errorf("ApplyJSON = %s, want {\"moved\":\"v2\"}", out)
	}
}

func TestPatchTolerateAssociativeArraysEnabledVsDisabled(t *testing.T) {
	t.Parallel()

	patchRaw := []byte(`[{"op":"add","path":"/extra","value":99}]`)
	doc := []byte(`["first"]`)

	pDefault, err := jsondiff.ImportPatchJSON(patchRaw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pDefault.ApplyJSON(doc); !errors.Is(err, jsondiff.ErrInvalidArrayIndex) {
		t.Fatalf("without flag: expected ErrInvalidArrayIndex, got %v", err)
	}

	pTolerate, err := jsondiff.ImportPatchJSON(patchRaw, jsondiff.WithPatchFlags(jsondiff.PatchTolerateAssociativeArrays))
	if err != nil {
		t.Fatal(err)
	}
	out, err := pTolerate.ApplyJSON(doc)
	if err != nil {
		t.Fatalf("with flag: unexpected error: %v", err)
	}
	if string(out) != `{"0":"first","extra":99}` {
		t.Errorf("with flag: got %s, want {\"0\":\"first\",\"extra\":99}", out)
	}
}
