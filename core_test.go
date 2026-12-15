package jsondiff_test

import (
	"bytes"
	"encoding/hex"
	"errors"
	"math"
	"regexp"
	"strings"
	"testing"

	"github.com/bowerbird-si/laravel-go-json-diff"
)

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := jsondiff.MarshalJSON(v)
	if err != nil {
		t.Fatalf("MarshalJSON: %v", err)
	}
	return string(b)
}

func TestDiffKeepOrderAndCollectAll(t *testing.T) {
	t.Parallel()

	origJSON := []byte(`{
		"key1": [4, 1, 2, 3],
		"key2": 2,
		"key3": {
			"sub0": 0,
			"sub1": "a",
			"sub2": "b"
		},
		"key4": [
			{"a":1, "b":true}, {"a":2, "b":false}, {"a":3}
		]
	}`)

	newJSON := []byte(`{
		"key5": "wat",
		"key1": [5, 1, 2, 3],
		"key4": [
			{"c":false, "a":2}, {"a":1, "b":true}, {"c":1, "a":3}
		],
		"key3": {
			"sub3": 0,
			"sub2": false,
			"sub1": "c"
		}
	}`)

	diff, err := jsondiff.DiffJSON(origJSON, newJSON,
		jsondiff.WithOptions(jsondiff.RearrangeArrays|jsondiff.CollectModifiedDiff),
	)
	if err != nil {
		t.Fatalf("DiffJSON: %v", err)
	}

	wantRearranged := `{"key1":[5,1,2,3],"key3":{"sub1":"c","sub2":false,"sub3":0},"key4":[{"a":1,"b":true},{"a":2,"c":false},{"a":3,"c":1}],"key5":"wat"}`
	if got := mustJSON(t, diff.Rearranged()); got != wantRearranged {
		t.Errorf("Rearranged:\ngot:  %s\nwant: %s", got, wantRearranged)
	}

	wantAdded := `{"key3":{"sub3":0},"key4":{"1":{"c":false},"2":{"c":1}},"key5":"wat"}`
	if got := mustJSON(t, diff.Added()); got != wantAdded {
		t.Errorf("Added:\ngot:  %s\nwant: %s", got, wantAdded)
	}

	wantAddedPaths := []string{"/key3/sub3", "/key4/1/c", "/key4/2/c", "/key5"}
	if got := diff.AddedPaths(); strings.Join(got, ",") != strings.Join(wantAddedPaths, ",") {
		t.Errorf("AddedPaths = %v, want %v", got, wantAddedPaths)
	}
	if diff.AddedCnt() != 4 {
		t.Errorf("AddedCnt = %d, want 4", diff.AddedCnt())
	}

	wantRemoved := `{"key2":2,"key3":{"sub0":0},"key4":{"1":{"b":false}}}`
	if got := mustJSON(t, diff.Removed()); got != wantRemoved {
		t.Errorf("Removed:\ngot:  %s\nwant: %s", got, wantRemoved)
	}

	wantRemovedPaths := []string{"/key2", "/key3/sub0", "/key4/1/b"}
	if got := diff.RemovedPaths(); strings.Join(got, ",") != strings.Join(wantRemovedPaths, ",") {
		t.Errorf("RemovedPaths = %v, want %v", got, wantRemovedPaths)
	}
	if diff.RemovedCnt() != 3 {
		t.Errorf("RemovedCnt = %d, want 3", diff.RemovedCnt())
	}

	wantModPaths := []string{"/key1/0", "/key3/sub1", "/key3/sub2"}
	if got := diff.ModifiedPaths(); strings.Join(got, ",") != strings.Join(wantModPaths, ",") {
		t.Errorf("ModifiedPaths = %v, want %v", got, wantModPaths)
	}
	if diff.ModifiedCnt() != 3 {
		t.Errorf("ModifiedCnt = %d, want 3", diff.ModifiedCnt())
	}
	if diff.DiffCnt() != 10 {
		t.Errorf("DiffCnt = %d, want 10", diff.DiffCnt())
	}

	if got := mustJSON(t, diff.ModifiedOriginal()); got != `{"key1":[4],"key3":{"sub1":"a","sub2":"b"}}` {
		t.Errorf("ModifiedOriginal = %s", got)
	}
	if got := mustJSON(t, diff.ModifiedNew()); got != `{"key1":[5],"key3":{"sub1":"c","sub2":false}}` {
		t.Errorf("ModifiedNew = %s", got)
	}

	modDiff := diff.ModifiedDiff()
	if len(modDiff) != 3 {
		t.Fatalf("len(ModifiedDiff) = %d, want 3", len(modDiff))
	}
	if modDiff[0].Path != "/key1/0" || modDiff[0].Original != int64(4) || modDiff[0].New != int64(5) {
		t.Errorf("modDiff[0] = %+v", modDiff[0])
	}
	if modDiff[1].Path != "/key3/sub1" || modDiff[1].Original != "a" || modDiff[1].New != "c" {
		t.Errorf("modDiff[1] = %+v", modDiff[1])
	}
	if modDiff[2].Path != "/key3/sub2" || modDiff[2].Original != "b" || modDiff[2].New != false {
		t.Errorf("modDiff[2] = %+v", modDiff[2])
	}

	// Verify generated patch transforms original into rearranged!
	patched, err := diff.Patch().ApplyJSON(origJSON)
	if err != nil {
		t.Fatalf("Patch.ApplyJSON: %v", err)
	}
	recheck, err := jsondiff.DiffJSON(patched, []byte(wantRearranged))
	if err != nil {
		t.Fatalf("recheck DiffJSON: %v", err)
	}
	if recheck.DiffCnt() != 0 {
		t.Errorf("patched differs from rearranged: %s", string(patched))
	}
}

func TestDiffOptions(t *testing.T) {
	t.Parallel()

	t.Run("StopOnDiff", func(t *testing.T) {
		t.Parallel()
		d, err := jsondiff.DiffJSON([]byte(`[1,2,3,4]`), []byte(`[2,4]`),
			jsondiff.WithOptions(jsondiff.StopOnDiff))
		if err != nil {
			t.Fatal(err)
		}
		if d.DiffCnt() != 1 {
			t.Errorf("DiffCnt = %d, want 1", d.DiffCnt())
		}
	})

	t.Run("SkipJSONPatch", func(t *testing.T) {
		t.Parallel()
		d, err := jsondiff.DiffJSON([]byte(`{"root":{"a":1,"b":2}}`), []byte(`{"root":{"b":3,"c":4}}`),
			jsondiff.WithOptions(jsondiff.SkipJSONPatch))
		if err != nil {
			t.Fatal(err)
		}
		if d.Patch() != nil {
			t.Errorf("expected nil Patch with SkipJSONPatch")
		}
		if d.DiffCnt() != 3 || d.AddedCnt() != 1 || d.RemovedCnt() != 1 || d.ModifiedCnt() != 1 {
			t.Errorf("counts = (%d, %d, %d, %d)", d.DiffCnt(), d.AddedCnt(), d.RemovedCnt(), d.ModifiedCnt())
		}
	})

	t.Run("SkipJSONMergePatch", func(t *testing.T) {
		t.Parallel()
		d, err := jsondiff.DiffJSON([]byte(`{"a":1}`), []byte(`{"a":2}`),
			jsondiff.WithOptions(jsondiff.SkipJSONMergePatch))
		if err != nil {
			t.Fatal(err)
		}
		if got := mustJSON(t, d.MergePatch()); got != `{}` {
			t.Errorf("MergePatch = %s, want {}", got)
		}
	})

	t.Run("SkipTestOps", func(t *testing.T) {
		t.Parallel()
		d, err := jsondiff.DiffJSON([]byte(`{"a":1}`), []byte(`{"a":2}`),
			jsondiff.WithOptions(jsondiff.SkipTestOps))
		if err != nil {
			t.Fatal(err)
		}
		got, err := d.Patch().MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != `[{"op":"replace","path":"/a","value":2}]` {
			t.Errorf("patch = %s", got)
		}
	})

	t.Run("JSONURIFragmentID", func(t *testing.T) {
		t.Parallel()
		d, err := jsondiff.DiffJSON([]byte(`{"a b":1,"c%d":2}`), []byte(`{"c%d":3}`),
			jsondiff.WithOptions(jsondiff.JSONURIFragmentID))
		if err != nil {
			t.Fatal(err)
		}
		if got := d.RemovedPaths(); len(got) != 1 || got[0] != "#/a+b" {
			t.Errorf("RemovedPaths = %v, want [#/a+b]", got)
		}
		if got := d.ModifiedPaths(); len(got) != 1 || got[0] != "#/c%25d" {
			t.Errorf("ModifiedPaths = %v, want [#/c%%25d]", got)
		}
	})

	t.Run("SkipPaths", func(t *testing.T) {
		t.Parallel()
		d, err := jsondiff.DiffJSON([]byte(`{"a":1,"b":2}`), []byte(`{"a":9,"b":2}`),
			jsondiff.WithSkipPaths("/a"))
		if err != nil {
			t.Fatal(err)
		}
		if d.DiffCnt() != 0 {
			t.Errorf("DiffCnt = %d, want 0", d.DiffCnt())
		}
	})
}

func TestRearrangeArrayStripAndNested(t *testing.T) {
	t.Parallel()

	t.Run("StripFirst", func(t *testing.T) {
		t.Parallel()
		orig := []byte(`{"my_array":[{"key":"qwerty"},{"key":"asdfg"},{"key":"zxcvb"}]}`)
		upd := []byte(`{"my_array":[{"key":"asdfg"},{"key":"zxcvb"}]}`)
		d, err := jsondiff.DiffJSON(orig, upd, jsondiff.WithOptions(jsondiff.RearrangeArrays))
		if err != nil {
			t.Fatal(err)
		}
		patchJSON, err := d.Patch().MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		if string(patchJSON) != `[{"op":"remove","path":"/my_array/0"}]` {
			t.Errorf("patch = %s", patchJSON)
		}
		patched, err := d.Patch().ApplyJSON(orig)
		if err != nil {
			t.Fatal(err)
		}
		if string(patched) != string(upd) {
			t.Errorf("patched = %s, want %s", patched, upd)
		}
		if got := mustJSON(t, d.Rearranged()); got != `{"my_array":{"1":{"key":"asdfg"},"2":{"key":"zxcvb"}}}` {
			t.Errorf("rearranged = %s", got)
		}
	})

	t.Run("StripMid", func(t *testing.T) {
		t.Parallel()
		orig := []byte(`{"my_array":[{"key":"qwerty"},{"key":"asdfg"},{"key":"zxcvb"}]}`)
		upd := []byte(`{"my_array":[{"key":"qwerty"},{"key":"zxcvb"}]}`)
		d, err := jsondiff.DiffJSON(orig, upd, jsondiff.WithOptions(jsondiff.RearrangeArrays))
		if err != nil {
			t.Fatal(err)
		}
		patchJSON, _ := d.Patch().MarshalJSON()
		if string(patchJSON) != `[{"op":"remove","path":"/my_array/1"}]` {
			t.Errorf("patch = %s", patchJSON)
		}
	})

	t.Run("StripLast", func(t *testing.T) {
		t.Parallel()
		orig := []byte(`{"my_array":[{"key":"qwerty"},{"key":"asdfg"},{"key":"zxcvb"}]}`)
		upd := []byte(`{"my_array":[{"key":"qwerty"},{"key":"asdfg"}]}`)
		d, err := jsondiff.DiffJSON(orig, upd, jsondiff.WithOptions(jsondiff.RearrangeArrays))
		if err != nil {
			t.Fatal(err)
		}
		patchJSON, _ := d.Patch().MarshalJSON()
		if string(patchJSON) != `[{"op":"remove","path":"/my_array/2"}]` {
			t.Errorf("patch = %s", patchJSON)
		}
	})

	t.Run("EqualItemsAndNested", func(t *testing.T) {
		t.Parallel()
		d, err := jsondiff.DiffJSON(
			[]byte(`{"data":[{"A":1,"C":[1,2,3]},{"B":2}]}`),
			[]byte(`{"data":[{"B":2},{"A":1,"C":[3,2,1]}]}`),
			jsondiff.WithOptions(jsondiff.RearrangeArrays),
		)
		if err != nil {
			t.Fatal(err)
		}
		if d.DiffCnt() != 0 {
			t.Errorf("DiffCnt = %d, want 0", d.DiffCnt())
		}

		d2, err := jsondiff.DiffJSON(
			[]byte(`{"my_array":[{"a":{"a1":1,"b1":1}},{"a":{"a2":2,"b2":2}}]}`),
			[]byte(`{"my_array":[{"a":{"a2":2,"b2":2}},{"a":{"a1":1,"b1":1}}]}`),
			jsondiff.WithOptions(jsondiff.RearrangeArrays),
		)
		if err != nil {
			t.Fatal(err)
		}
		if d2.DiffCnt() != 0 {
			t.Errorf("nested objects DiffCnt = %d, want 0", d2.DiffCnt())
		}
	})
}

func TestJsonHashPHPParity(t *testing.T) {
	t.Parallel()

	doc1, err := jsondiff.ParseJSON([]byte(`{"data": [{"A": 1},{"B": 2}]}`))
	if err != nil {
		t.Fatal(err)
	}
	hDefault, err := jsondiff.NewHasher()
	if err != nil {
		t.Fatal(err)
	}
	sum1, err := hDefault.XorHash(doc1)
	if err != nil {
		t.Fatal(err)
	}
	const wantHex1 = "0f44415441ad575f187d1ddee8a17d00d7694006fc0e4f30fa48326535cad9327aa7e7832e"
	if got := hex.EncodeToString(sum1); got != wantHex1 {
		t.Errorf("XorHash default:\ngot:  %s\nwant: %s", got, wantHex1)
	}

	doc2a, _ := jsondiff.ParseJSON([]byte(`{"data": [{"A1": 1},{"B1": 2}]}`))
	doc2b, _ := jsondiff.ParseJSON([]byte(`{"data": [{"B1": 2},{"A1": 1}]}`))
	hRearrange, err := jsondiff.NewHasher(jsondiff.WithOptions(jsondiff.RearrangeArrays))
	if err != nil {
		t.Fatal(err)
	}
	sum2a, err := hRearrange.XorHash(doc2a)
	if err != nil {
		t.Fatal(err)
	}
	sum2b, err := hRearrange.XorHash(doc2b)
	if err != nil {
		t.Fatal(err)
	}
	const wantHex2 = "0f44415441ad575f187d1ddee8a17d00d7694006fc000000000000000000000001000300eea312835898f14dd06debeda0a4a2d90000000000000100030003"
	if got := hex.EncodeToString(sum2a); got != wantHex2 {
		t.Errorf("XorHash rearrange:\ngot:  %s\nwant: %s", got, wantHex2)
	}
	if !bytes.Equal(sum2a, sum2b) {
		t.Errorf("expected equal hashes under RearrangeArrays")
	}
}

func TestJsonPointerAllOperations(t *testing.T) {
	t.Parallel()

	if got := jsondiff.EscapeSegment("/project/{username}/{project}", true); got != "~1project~1%7Busername%7D~1%7Bproject%7D" {
		t.Errorf("EscapeSegment URI = %q", got)
	}

	segs := []string{"key1", "/project/{username}/{project}", "key2"}
	if got := jsondiff.BuildPath(segs, false); got != "/key1/~1project~1{username}~1{project}/key2" {
		t.Errorf("BuildPath = %q", got)
	}
	if got := jsondiff.BuildPath(segs, true); got != "#/key1/~1project~1%7Busername%7D~1%7Bproject%7D/key2" {
		t.Errorf("BuildPath URI = %q", got)
	}

	doc, err := jsondiff.PointerAdd(jsondiff.NewObject(), []string{"l1", "l2", "l3"}, "hello!", jsondiff.PointerRecursiveKeyCreation)
	if err != nil {
		t.Fatal(err)
	}
	if got := mustJSON(t, doc); got != `{"l1":{"l2":{"l3":"hello!"}}}` {
		t.Errorf("after add = %s", got)
	}

	doc2, err := jsondiff.PointerAdd(doc, []string{"l1", "l2", "l3"}, "again", jsondiff.PointerRecursiveKeyCreation|jsondiff.PointerSkipIfIsset)
	if err != nil {
		t.Fatal(err)
	}
	if got := mustJSON(t, doc2); got != `{"l1":{"l2":{"l3":"hello!"}}}` {
		t.Errorf("after skip_if_isset = %s", got)
	}

	v, err := jsondiff.PointerGetByPath(doc, "/l1/l2")
	if err != nil {
		t.Fatal(err)
	}
	if got := mustJSON(t, v); got != `{"l3":"hello!"}` {
		t.Errorf("PointerGetByPath = %s", got)
	}

	if _, err := jsondiff.PointerGetByPath(doc, "/l1/l2/missing"); !errors.Is(err, jsondiff.ErrKeyNotFound) {
		t.Errorf("expected ErrKeyNotFound, got %v", err)
	}

	doc3, removed, err := jsondiff.PointerRemove(doc, []string{"l1", "l2"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := mustJSON(t, doc3); got != `{"l1":{}}` {
		t.Errorf("after remove = %s", got)
	}
	if got := mustJSON(t, removed); got != `{"l3":"hello!"}` {
		t.Errorf("removed = %s", got)
	}

	// Recursive array/object creation matches PHP JsonPointerTest::testProcess.
	s1, _ := jsondiff.SplitPath("/l1/l2/0/0")
	doc4, err := jsondiff.PointerAdd(doc3, s1, 0, jsondiff.PointerRecursiveKeyCreation)
	if err != nil {
		t.Fatal(err)
	}
	s2, _ := jsondiff.SplitPath("#/l1/l2/1/1")
	doc5, err := jsondiff.PointerAdd(doc4, s2, 1, jsondiff.PointerRecursiveKeyCreation)
	if err != nil {
		t.Fatal(err)
	}
	if got := mustJSON(t, doc5); got != `{"l1":{"l2":[[0],{"1":1}]}}` {
		t.Errorf("recursive array/object = %s", got)
	}

	// Leading zero array index must fail.
	if _, err := jsondiff.PointerGetByPath([]any{"a", "b"}, "/01"); !errors.Is(err, jsondiff.ErrKeyNotFound) {
		t.Errorf("expected ErrKeyNotFound for /01, got %v", err)
	}
}

func TestJsonPatchImportErrorsAndApply(t *testing.T) {
	t.Parallel()

	t.Run("ImportErrors", func(t *testing.T) {
		t.Parallel()
		_, err := jsondiff.ImportPatchJSON([]byte(`[{"path":"/a"}]`))
		var mf *jsondiff.MissingFieldError
		if !errors.As(err, &mf) || mf.Field != "op" {
			t.Errorf("expected MissingFieldError(op), got %v", err)
		}

		_, err = jsondiff.ImportPatchJSON([]byte(`[{"op":"add","path":"/a"}]`))
		if !errors.As(err, &mf) || mf.Field != "value" {
			t.Errorf("expected MissingFieldError(value), got %v", err)
		}

		_, err = jsondiff.ImportPatchJSON([]byte(`[{"op":"move","path":"/a"}]`))
		if !errors.As(err, &mf) || mf.Field != "from" {
			t.Errorf("expected MissingFieldError(from), got %v", err)
		}

		_, err = jsondiff.ImportPatchJSON([]byte(`[{"op":true,"path":"/a","value":1}]`))
		var ift *jsondiff.InvalidFieldTypeError
		if !errors.As(err, &ift) || ift.Field != "op" || ift.ExpectedType != "string" {
			t.Errorf("expected InvalidFieldTypeError(op), got %v", err)
		}

		_, err = jsondiff.ImportPatchJSON([]byte(`[{"op":"wat","path":"/a"}]`))
		var unk *jsondiff.UnknownOperationError
		if !errors.As(err, &unk) || unk.Op != "wat" {
			t.Errorf("expected UnknownOperationError(wat), got %v", err)
		}
	})

	t.Run("ContinueOnErrorAndStructuredErrors", func(t *testing.T) {
		t.Parallel()
		p, err := jsondiff.NewPatch()
		if err != nil {
			t.Fatal(err)
		}
		p.Op(jsondiff.TestOp("/abc", "def")).
			Op(jsondiff.MoveOp("/target", "/source")).
			Op(jsondiff.CopyOp("/copied", "/abc"))

		orig := map[string]any{"abc": "xyz"}
		res, errs := p.ApplyContinueOnError(orig)
		if len(errs) != 2 {
			t.Fatalf("len(errs) = %d, want 2: %v", len(errs), errs)
		}
		var te *jsondiff.TestFailedError
		if !errors.As(errs[0], &te) || te.ActualValue != "xyz" {
			t.Errorf("errs[0] = %v, want TestFailedError", errs[0])
		}
		var pe *jsondiff.PathError
		if !errors.As(errs[1], &pe) || pe.Field != "from" || pe.OpIndex != 1 {
			t.Errorf("errs[1] = %v, want PathError(from, 1)", errs[1])
		}
		if got := mustJSON(t, res); got != `{"abc":"xyz","copied":"xyz"}` {
			t.Errorf("result = %s", got)
		}
		// Original map must not be mutated.
		if _, exists := orig["copied"]; exists {
			t.Errorf("caller's original map was mutated")
		}
	})

	t.Run("StrictMode", func(t *testing.T) {
		t.Parallel()
		p, err := jsondiff.ImportPatchJSON(
			[]byte(`[{"op":"add","path":"/foo","value":1}]`),
			jsondiff.WithPatchFlags(jsondiff.PatchStrictMode),
		)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.ApplyJSON([]byte(`[]`)); !errors.Is(err, jsondiff.ErrInvalidArrayIndex) {
			t.Errorf("expected ErrInvalidArrayIndex in StrictMode, got %v", err)
		}
	})
}

func TestJsonMergePatchRFC7396(t *testing.T) {
	t.Parallel()

	cases := []struct {
		doc, patch, want string
	}{
		{`{"a":"b"}`, `{"a":"c"}`, `{"a":"c"}`},
		{`{"a":"b"}`, `{"b":"c"}`, `{"a":"b","b":"c"}`},
		{`{"a":"b"}`, `{"a":null}`, `{}`},
		{`{"a":"b","b":"c"}`, `{"a":null}`, `{"b":"c"}`},
		{`{"a":["b"]}`, `{"a":"c"}`, `{"a":"c"}`},
		{`{"a":"c"}`, `{"a":["b"]}`, `{"a":["b"]}`},
		{`{"a":{"b":"c"}}`, `{"a":{"b":"d","c":null}}`, `{"a":{"b":"d"}}`},
		{`{"a":[{"b":"c"}]}`, `{"a":[1]}`, `{"a":[1]}`},
		{`["a","b"]`, `["c","d"]`, `["c","d"]`},
		{`{"a":"b"}`, `["c"]`, `["c"]`},
		{`{"a":"foo"}`, `null`, `null`},
		{`{"a":"foo"}`, `"bar"`, `"bar"`},
		{`{"e":null}`, `{"a":1}`, `{"e":null,"a":1}`},
		{`[1,2]`, `{"a":"b","c":null}`, `{"a":"b"}`},
		{`{}`, `{"a":{"bb":{"ccc":null}}}`, `{"a":{"bb":{}}}`},
	}

	for i, tc := range cases {
		got, err := jsondiff.ApplyMergePatchJSON([]byte(tc.doc), []byte(tc.patch))
		if err != nil {
			t.Fatalf("case %d: ApplyMergePatchJSON: %v", i, err)
		}
		if string(got) != tc.want {
			t.Errorf("case %d: got %s, want %s", i, got, tc.want)
		}

		// Round-trip via Diff.MergePatch()
		d, err := jsondiff.DiffJSON([]byte(tc.doc), []byte(tc.want))
		if err != nil {
			t.Fatalf("case %d: DiffJSON: %v", i, err)
		}
		mpJSON, err := jsondiff.MarshalJSON(d.MergePatch())
		if err != nil {
			t.Fatalf("case %d: MarshalJSON(MergePatch): %v", i, err)
		}
		got2, err := jsondiff.ApplyMergePatchJSON([]byte(tc.doc), mpJSON)
		if err != nil {
			t.Fatalf("case %d: roundtrip ApplyMergePatchJSON: %v", i, err)
		}
		if string(got2) != tc.want {
			t.Errorf("case %d roundtrip: got %s, want %s (mp=%s)", i, got2, tc.want, mpJSON)
		}
	}
}

func TestValueReplacer(t *testing.T) {
	t.Parallel()

	doc, err := jsondiff.ParseJSON([]byte(`{"data":[{"a":"b","c":"d"},{"c":"d","a":"b"},{"c":"d"}],"o":{"a":"b","c":"d"}}`))
	if err != nil {
		t.Fatal(err)
	}
	search, _ := jsondiff.ParseJSON([]byte(`{"a":"b","c":"d"}`))
	repl, _ := jsondiff.ParseJSON([]byte(`{"a":"b","c":"d","e":"f"}`))

	r, err := jsondiff.NewValueReplacer(search, repl, jsondiff.WithPathFilter(regexp.MustCompile(`.*/data/.*`)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.Process(doc)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"data":[{"a":"b","c":"d","e":"f"},{"a":"b","c":"d","e":"f"},{"c":"d"}],"o":{"a":"b","c":"d"}}`
	if got := mustJSON(t, res); got != want {
		t.Errorf("Process:\ngot:  %s\nwant: %s", got, want)
	}
	if got := r.AffectedPaths(); len(got) != 2 || got[0] != "/data/0" || got[1] != "/data/1" {
		t.Errorf("AffectedPaths = %v", got)
	}
}

func TestSecurityLimits(t *testing.T) {
	t.Parallel()

	t.Run("MaxDepthJSON", func(t *testing.T) {
		t.Parallel()
		deep := strings.Repeat("[", 100) + strings.Repeat("]", 100)
		_, err := jsondiff.ParseJSON([]byte(deep))
		if !errors.Is(err, jsondiff.ErrMaxDepthExceeded) {
			t.Errorf("expected ErrMaxDepthExceeded, got %v", err)
		}
	})

	t.Run("MaxDocumentBytes", func(t *testing.T) {
		t.Parallel()
		limits := jsondiff.DefaultLimits()
		limits.MaxDocumentBytes = 32
		_, err := jsondiff.ParseJSON([]byte(`{"payload":"this string is definitely longer than thirty-two bytes"}`),
			jsondiff.WithParseLimits(limits))
		if !errors.Is(err, jsondiff.ErrDocumentTooLarge) {
			t.Errorf("expected ErrDocumentTooLarge, got %v", err)
		}
	})

	t.Run("MaxPatchOps", func(t *testing.T) {
		t.Parallel()
		limits := jsondiff.DefaultLimits()
		limits.MaxPatchOps = 2
		_, err := jsondiff.ImportPatchJSON(
			[]byte(`[{"op":"add","path":"/a","value":1},{"op":"add","path":"/b","value":2},{"op":"add","path":"/c","value":3}]`),
			jsondiff.WithPatchLimits(limits),
		)
		if !errors.Is(err, jsondiff.ErrMaxPatchOpsExceeded) {
			t.Errorf("expected ErrMaxPatchOpsExceeded, got %v", err)
		}
	})

	t.Run("CopyBombAmplification", func(t *testing.T) {
		t.Parallel()
		limits := jsondiff.DefaultLimits()
		limits.MaxNodes = 500
		limits.MaxDocumentBytes = 32 * 1024

		p, err := jsondiff.NewPatch(jsondiff.WithPatchLimits(limits))
		if err != nil {
			t.Fatal(err)
		}
		p.Op(jsondiff.AddOp("/a", strings.Repeat("A", 1024)))
		for i := 0; i < 20; i++ {
			p.Op(jsondiff.CopyOp("/k"+string(rune('a'+i)), ""))
		}
		_, err = p.Apply(jsondiff.NewObject())
		if !errors.Is(err, jsondiff.ErrDocumentTooLarge) && !errors.Is(err, jsondiff.ErrMaxNodesExceeded) {
			t.Errorf("expected ErrDocumentTooLarge or ErrMaxNodesExceeded, got %v", err)
		}
	})

	t.Run("CyclicGoMap", func(t *testing.T) {
		t.Parallel()
		m := map[string]any{}
		m["self"] = m
		_, err := jsondiff.New(m, map[string]any{})
		if !errors.Is(err, jsondiff.ErrMaxDepthExceeded) {
			t.Errorf("expected ErrMaxDepthExceeded on cycle, got %v", err)
		}
	})

	t.Run("SparseGiantArrayIndexNoOOM", func(t *testing.T) {
		t.Parallel()
		res, err := jsondiff.PointerAdd([]any{"x"}, []string{"999999999"}, "y", jsondiff.PointerRecursiveKeyCreation)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := mustJSON(t, res); got != `{"0":"x","999999999":"y"}` {
			t.Errorf("sparse fallback = %s", got)
		}
	})

	t.Run("InvalidFloatNaN", func(t *testing.T) {
		t.Parallel()
		_, err := jsondiff.New(math.NaN(), 1)
		if !errors.Is(err, jsondiff.ErrInvalidValue) {
			t.Errorf("expected ErrInvalidValue for NaN, got %v", err)
		}
	})

	t.Run("TrailingJSONGarbage", func(t *testing.T) {
		t.Parallel()
		_, err := jsondiff.ParseJSON([]byte(`{"a":1} {"b":2}`))
		if !errors.Is(err, jsondiff.ErrInvalidJSON) {
			t.Errorf("expected ErrInvalidJSON for trailing token, got %v", err)
		}
	})

	t.Run("PatternTooLong", func(t *testing.T) {
		t.Parallel()
		limits := jsondiff.DefaultLimits()
		limits.MaxPatternLength = 8
		_, err := jsondiff.NewValueReplacer("a", "b",
			jsondiff.WithReplaceLimits(limits),
			jsondiff.WithPathFilterPattern("0123456789"),
		)
		if !errors.Is(err, jsondiff.ErrPatternTooLong) {
			t.Errorf("expected ErrPatternTooLong, got %v", err)
		}
	})

	t.Run("InvalidLimitsFailClosed", func(t *testing.T) {
		t.Parallel()
		bad := jsondiff.DefaultLimits()
		bad.MaxDepth = 0
		if _, err := jsondiff.New(1, 2, jsondiff.WithLimits(bad)); !errors.Is(err, jsondiff.ErrInvalidConfig) {
			t.Errorf("expected ErrInvalidConfig, got %v", err)
		}
	})
}
