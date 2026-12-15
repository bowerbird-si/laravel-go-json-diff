package jsondiff_test

import (
	"errors"
	"testing"

	"github.com/bowerbird-si/laravel-go-json-diff"
)

func fuzzLimits() jsondiff.Limits {
	return jsondiff.Limits{
		MaxDocumentBytes: 64 * 1024,
		MaxDepth:         16,
		MaxPatchOps:      128,
		MaxNodes:         4096,
		MaxPathLength:    512,
		MaxPatternLength: 256,
	}
}

func FuzzParseJSON(f *testing.F) {
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"a":1,"b":[true,false,null,1.5,"x"]}`))
	f.Add([]byte(`[[[[[]]]]]`))
	f.Add([]byte(`{"a":1,"b":2,"a":3}`))
	f.Add([]byte(`{"a":1} trailing`))
	f.Add([]byte(`"`))

	limits := fuzzLimits()
	f.Fuzz(func(t *testing.T, data []byte) {
		val, err := jsondiff.ParseJSON(data, jsondiff.WithParseLimits(limits))
		if err != nil {
			return
		}
		encoded, err := jsondiff.MarshalJSONWithLimits(val, limits)
		if err != nil {
			if errors.Is(err, jsondiff.ErrDocumentTooLarge) || errors.Is(err, jsondiff.ErrMaxNodesExceeded) {
				return
			}
			t.Fatalf("MarshalJSONWithLimits failed after successful ParseJSON: %v", err)
		}
		if len(encoded) > limits.MaxDocumentBytes {
			t.Fatalf("serialized output %d exceeds MaxDocumentBytes %d", len(encoded), limits.MaxDocumentBytes)
		}
		if _, err := jsondiff.ParseJSON(encoded, jsondiff.WithParseLimits(limits)); err != nil {
			if errors.Is(err, jsondiff.ErrDocumentTooLarge) || errors.Is(err, jsondiff.ErrMaxNodesExceeded) {
				return
			}
			t.Fatalf("re-ParseJSON failed on MarshalJSON output: %v (json=%q)", err, string(encoded))
		}
	})
}

func FuzzSplitPath(f *testing.F) {
	f.Add("")
	f.Add("#")
	f.Add("/")
	f.Add("/a/b/0")
	f.Add("/a~1b/c~0d")
	f.Add("#/c%25d/%7Bname%7D/a+b")
	f.Add("no-leading-slash")
	f.Add("#invalid")
	f.Add("/bad~2escape")
	f.Add("#/bad%2escape")

	limits := fuzzLimits()
	f.Fuzz(func(t *testing.T, path string) {
		segs, err := jsondiff.SplitPath(path, jsondiff.WithPointerLimits(limits))
		if err != nil {
			return
		}
		isURI := len(path) > 0 && path[0] == '#'
		rebuilt := jsondiff.BuildPath(segs, isURI)
		if len(rebuilt) > limits.MaxPathLength {
			return
		}
		segs2, err := jsondiff.SplitPath(rebuilt, jsondiff.WithPointerLimits(limits))
		if err != nil {
			t.Fatalf("rebuilt pointer %q failed SplitPath: %v", rebuilt, err)
		}
		if len(segs) != len(segs2) {
			t.Fatalf("round-trip segment count mismatch: %q -> %v -> %q -> %v", path, segs, rebuilt, segs2)
		}
		for i := range segs {
			if segs[i] != segs2[i] {
				t.Fatalf("round-trip segment[%d] mismatch: %q != %q", i, segs[i], segs2[i])
			}
		}
	})
}

func FuzzPatchApply(f *testing.F) {
	f.Add([]byte(`{"a":1}`), []byte(`[{"op":"replace","path":"/a","value":2}]`))
	f.Add([]byte(`[1,2,3]`), []byte(`[{"op":"add","path":"/-","value":4},{"op":"remove","path":"/0"}]`))
	f.Add([]byte(`{"a":"x"}`), []byte(`[{"op":"copy","from":"/a","path":"/b"},{"op":"move","from":"/b","path":"/c"}]`))
	f.Add([]byte(`{}`), []byte(`[{"op":"test","path":"","value":{}}]`))
	f.Add([]byte(`[]`), []byte(`[{"op":"add","path":"/01","value":1}]`))

	limits := fuzzLimits()
	f.Fuzz(func(t *testing.T, docJSON, patchJSON []byte) {
		patch, err := jsondiff.ImportPatchJSON(patchJSON, jsondiff.WithPatchLimits(limits))
		if err != nil {
			return
		}
		if patch.Len() > limits.MaxPatchOps {
			t.Fatalf("imported patch len %d exceeds MaxPatchOps %d", patch.Len(), limits.MaxPatchOps)
		}
		if out, err := patch.ApplyJSON(docJSON); err == nil && len(out) > limits.MaxDocumentBytes {
			t.Fatalf("ApplyJSON output %d exceeds MaxDocumentBytes %d", len(out), limits.MaxDocumentBytes)
		}
		if doc, err := jsondiff.ParseJSON(docJSON, jsondiff.WithParseLimits(limits)); err == nil {
			before, _ := jsondiff.MarshalJSONWithLimits(doc, limits)
			_, _ = patch.ApplyContinueOnError(doc)
			after, _ := jsondiff.MarshalJSONWithLimits(doc, limits)
			if string(before) != string(after) {
				t.Fatalf("caller doc mutated by ApplyContinueOnError")
			}
		}
	})
}

func FuzzMergePatchApply(f *testing.F) {
	f.Add([]byte(`{"a":"b","c":{"d":"e","f":"g"}}`), []byte(`{"a":"z","c":{"f":null}}`))
	f.Add([]byte(`[1,2]`), []byte(`{"a":"b","c":null}`))
	f.Add([]byte(`{"a":1}`), []byte(`null`))
	f.Add([]byte(`null`), []byte(`{"a":1}`))

	limits := fuzzLimits()
	f.Fuzz(func(t *testing.T, docJSON, patchJSON []byte) {
		out, err := jsondiff.ApplyMergePatchJSON(docJSON, patchJSON, jsondiff.WithLimits(limits))
		if err == nil && len(out) > limits.MaxDocumentBytes {
			t.Fatalf("ApplyMergePatchJSON output %d exceeds MaxDocumentBytes %d", len(out), limits.MaxDocumentBytes)
		}
	})
}

func FuzzDiffJSON(f *testing.F) {
	f.Add([]byte(`{"a":1,"b":[1,2,3]}`), []byte(`{"b":[3,2,1],"a":2,"c":true}`), uint8(1))
	f.Add([]byte(`[{"id":1,"v":"a"},{"id":2,"v":"b"}]`), []byte(`[{"id":2,"v":"B"},{"id":1,"v":"a"}]`), uint8(65))
	f.Add([]byte(`{"a":null}`), []byte(`null`), uint8(0))

	limits := fuzzLimits()
	f.Fuzz(func(t *testing.T, origJSON, newJSON []byte, flags uint8) {
		diff, err := jsondiff.DiffJSON(origJSON, newJSON,
			jsondiff.WithOptions(jsondiff.DiffOption(flags)),
			jsondiff.WithLimits(limits),
		)
		if err != nil {
			return
		}
		_ = diff.DiffCnt()
		_ = diff.Rearranged()
		if p := diff.Patch(); p != nil {
			if p.Len() > limits.MaxPatchOps {
				t.Fatalf("generated patch len %d exceeds MaxPatchOps %d", p.Len(), limits.MaxPatchOps)
			}
			_, _ = p.MarshalJSON()
		}
	})
}

func FuzzValueReplace(f *testing.F) {
	f.Add([]byte(`{"data":[{"a":"b"},{"a":"c"}]}`), `.*/data/.*`, "b", "B")
	f.Add([]byte(`{"x":1,"y":1}`), `^/x$`, "1", "2")
	f.Add([]byte(`{"a":"x"}`), `(invalid[regex`, "x", "y")

	limits := fuzzLimits()
	f.Fuzz(func(t *testing.T, docJSON []byte, pattern, search, replacement string) {
		doc, err := jsondiff.ParseJSON(docJSON, jsondiff.WithParseLimits(limits))
		if err != nil {
			return
		}
		vr, err := jsondiff.NewValueReplacer(
			search,
			replacement,
			jsondiff.WithReplaceLimits(limits),
			jsondiff.WithPathFilterPattern(pattern),
		)
		if err != nil {
			return
		}
		res, err := vr.Process(doc)
		if err != nil {
			return
		}
		if out, err := jsondiff.MarshalJSONWithLimits(res, limits); err == nil && len(out) > limits.MaxDocumentBytes {
			t.Fatalf("ValueReplace output %d exceeds MaxDocumentBytes %d", len(out), limits.MaxDocumentBytes)
		}
	})
}
