package jsondiff_test

import (
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bowerbird-si/laravel-go-json-diff"
)

func TestRFC6902TestTypeAwareAndNumericEquality(t *testing.T) {
	t.Parallel()

	t.Run("EmptyArrayNotEqualEmptyObject", func(t *testing.T) {
		t.Parallel()
		p, err := jsondiff.ImportPatchJSON([]byte(`[{"op":"test","path":"/v","value":{}}]`))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.ApplyJSON([]byte(`{"v":[]}`)); !errors.Is(err, jsondiff.ErrTestFailed) {
			t.Errorf("expected ErrTestFailed comparing [] vs {}, got %v", err)
		}
	})

	t.Run("IntEqualsFloatMathematically", func(t *testing.T) {
		t.Parallel()
		p, err := jsondiff.ImportPatchJSON([]byte(`[{"op":"test","path":"/n","value":1.0}]`))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.ApplyJSON([]byte(`{"n":1}`)); err != nil {
			t.Errorf("expected 1 == 1.0 in RFC 6902 test, got %v", err)
		}
	})

	t.Run("LargeIntPrecisionNotLost", func(t *testing.T) {
		t.Parallel()
		// 9007199254740993 is 2^53 + 1; 9007199254740992.0 is 2^53 (exact float64).
		p, err := jsondiff.ImportPatchJSON([]byte(`[{"op":"test","path":"/n","value":9007199254740992.0}]`))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.ApplyJSON([]byte(`{"n":9007199254740993}`)); !errors.Is(err, jsondiff.ErrTestFailed) {
			t.Errorf("expected ErrTestFailed for 2^53+1 vs 2^53.0, got %v", err)
		}
	})
}

func TestDuplicatePatchKeysAndStrictPointers(t *testing.T) {
	t.Parallel()

	t.Run("DuplicateOpKeyRejected", func(t *testing.T) {
		t.Parallel()
		_, err := jsondiff.ImportPatchJSON([]byte(`[{"op":"add","path":"/a","value":1,"op":"remove"}]`))
		if !errors.Is(err, jsondiff.ErrInvalidPatchOp) {
			t.Errorf("expected ErrInvalidPatchOp on duplicate key, got %v", err)
		}
	})

	t.Run("InvalidTildeAndPercentEscapesRejected", func(t *testing.T) {
		t.Parallel()
		badPointers := []string{
			"/~",
			"/~2",
			"/a~x/b",
			"#/bad%2",
			"#/bad%ZZ",
			"#/%FF", // invalid UTF-8 byte sequence
			"/bad\xffutf8",
		}
		for _, ptr := range badPointers {
			if _, err := jsondiff.SplitPath(ptr); !errors.Is(err, jsondiff.ErrInvalidPointer) {
				t.Errorf("SplitPath(%q): expected ErrInvalidPointer, got %v", ptr, err)
			}
		}
	})

	t.Run("SegmentAPIsEnforcePathLength", func(t *testing.T) {
		t.Parallel()
		limits := jsondiff.DefaultLimits()
		limits.MaxPathLength = 8
		if _, err := jsondiff.PointerGet(jsondiff.NewObject(), []string{"abcdefghij"}, jsondiff.WithPointerLimits(limits)); !errors.Is(err, jsondiff.ErrPathTooLong) {
			t.Errorf("PointerGet long segment: expected ErrPathTooLong, got %v", err)
		}
	})
}

func TestCombinedDestinationSubtreeDepth(t *testing.T) {
	t.Parallel()

	limits := jsondiff.DefaultLimits()
	limits.MaxDepth = 4

	// Doc depth = 3: /a/b/c
	doc, err := jsondiff.ParseJSON([]byte(`{"a":{"b":{"c":{}}}}`), jsondiff.WithParseLimits(limits))
	if err != nil {
		t.Fatal(err)
	}
	// Value depth = 2: {"x":{"y":1}}; inserting at depth 3 -> combined depth 5 > 4!
	nestedVal, err := jsondiff.ParseJSON([]byte(`{"x":{"y":1}}`), jsondiff.WithParseLimits(limits))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("PointerAdd", func(t *testing.T) {
		t.Parallel()
		_, err := jsondiff.PointerAdd(doc, []string{"a", "b", "c", "d"}, nestedVal, 0, jsondiff.WithPointerLimits(limits))
		if !errors.Is(err, jsondiff.ErrMaxDepthExceeded) {
			t.Errorf("PointerAdd combined depth: expected ErrMaxDepthExceeded, got %v", err)
		}
	})

	t.Run("PatchAddAndReplace", func(t *testing.T) {
		t.Parallel()
		p, err := jsondiff.NewPatch(jsondiff.WithPatchLimits(limits))
		if err != nil {
			t.Fatal(err)
		}
		p.Op(jsondiff.AddOp("/a/b/c/d", nestedVal))
		if _, err := p.Apply(doc); !errors.Is(err, jsondiff.ErrMaxDepthExceeded) {
			t.Errorf("Patch Add combined depth: expected ErrMaxDepthExceeded, got %v", err)
		}

		p2, _ := jsondiff.NewPatch(jsondiff.WithPatchLimits(limits))
		p2.Op(jsondiff.ReplaceOp("/a/b/c", nestedVal))
		if _, err := p2.Apply(doc); !errors.Is(err, jsondiff.ErrMaxDepthExceeded) {
			t.Errorf("Patch Replace combined depth: expected ErrMaxDepthExceeded, got %v", err)
		}
	})

	t.Run("PatchCopyAndMove", func(t *testing.T) {
		t.Parallel()
		doc2, err := jsondiff.ParseJSON([]byte(`{"src":{"x":{"y":1}},"a":{"b":{"c":{}}}}`), jsondiff.WithParseLimits(limits))
		if err != nil {
			t.Fatal(err)
		}
		pCopy, _ := jsondiff.NewPatch(jsondiff.WithPatchLimits(limits))
		pCopy.Op(jsondiff.CopyOp("/a/b/c/d", "/src"))
		if _, err := pCopy.Apply(doc2); !errors.Is(err, jsondiff.ErrMaxDepthExceeded) {
			t.Errorf("Patch Copy combined depth: expected ErrMaxDepthExceeded, got %v", err)
		}

		pMove, _ := jsondiff.NewPatch(jsondiff.WithPatchLimits(limits))
		pMove.Op(jsondiff.MoveOp("/a/b/c/d", "/src"))
		if _, err := pMove.Apply(doc2); !errors.Is(err, jsondiff.ErrMaxDepthExceeded) {
			t.Errorf("Patch Move combined depth: expected ErrMaxDepthExceeded, got %v", err)
		}
	})
}

func TestContinueOnErrorFailedMoveIsTransactional(t *testing.T) {
	t.Parallel()

	p, err := jsondiff.NewPatch()
	if err != nil {
		t.Fatal(err)
	}
	// Move from existing /keep to missing parent /missing/dst, then verify /keep still exists.
	p.Op(jsondiff.MoveOp("/missing/dst", "/keep")).
		Op(jsondiff.TestOp("/keep", "important"))

	doc := map[string]any{"keep": "important"}
	res, errs := p.ApplyContinueOnError(doc)
	if len(errs) != 1 {
		t.Fatalf("expected exactly 1 error (the failed move, not the subsequent test), got %d: %v", len(errs), errs)
	}
	if got := mustJSON(t, res); got != `{"keep":"important"}` {
		t.Errorf("working document after failed move = %s, want {\"keep\":\"important\"}", got)
	}
}

func TestManualPatchBuilderEnforcesMaxPatchOps(t *testing.T) {
	t.Parallel()

	limits := jsondiff.DefaultLimits()
	limits.MaxPatchOps = 2
	p, err := jsondiff.NewPatch(jsondiff.WithPatchLimits(limits))
	if err != nil {
		t.Fatal(err)
	}
	p.Op(jsondiff.AddOp("/a", 1)).
		Op(jsondiff.AddOp("/b", 2)).
		Op(jsondiff.AddOp("/c", 3))

	if p.Len() != 2 {
		t.Errorf("Len() = %d, want 2 (must stop appending at MaxPatchOps)", p.Len())
	}
	if !errors.Is(p.Err(), jsondiff.ErrMaxPatchOpsExceeded) {
		t.Errorf("Err() = %v, want ErrMaxPatchOpsExceeded", p.Err())
	}
	if _, err := p.MarshalJSON(); !errors.Is(err, jsondiff.ErrMaxPatchOpsExceeded) {
		t.Errorf("MarshalJSON() = %v, want ErrMaxPatchOpsExceeded", err)
	}
	if _, err := p.Apply(jsondiff.NewObject()); !errors.Is(err, jsondiff.ErrMaxPatchOpsExceeded) {
		t.Errorf("Apply() = %v, want ErrMaxPatchOpsExceeded", err)
	}
}

func TestWideInputLinearScaling(t *testing.T) {
	t.Parallel()

	const n = 10_000
	a := jsondiff.NewObject()
	b := jsondiff.NewObject()
	delPatch := jsondiff.NewObject()
	for i := 0; i < n; i++ {
		k := "k" + strconv.Itoa(i)
		a.Set(k, int64(i))
		b.Set(k, int64(i))
		delPatch.Set(k, nil)
	}

	start := time.Now()
	d, err := jsondiff.New(a, b)
	if err != nil {
		t.Fatalf("Diff wide identical: %v", err)
	}
	if d.DiffCnt() != 0 {
		t.Fatalf("DiffCnt = %d, want 0", d.DiffCnt())
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("wide identical diff took %v (expected linear time)", elapsed)
	}

	start = time.Now()
	merged, err := jsondiff.ApplyMergePatch(a, delPatch)
	if err != nil {
		t.Fatalf("ApplyMergePatch wide deletions: %v", err)
	}
	if got := mustJSON(t, merged); got != `{}` {
		t.Errorf("merged wide deletions = %s, want {}", got)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("wide merge-patch deletions took %v (expected linear time)", elapsed)
	}
}

func TestOutputBudgetsAndCycleSafety(t *testing.T) {
	t.Parallel()

	t.Run("CyclicObjectToMapWithLimits", func(t *testing.T) {
		t.Parallel()
		obj := jsondiff.NewObject()
		obj.Set("self", obj)
		if _, err := obj.ToMapWithLimits(jsondiff.DefaultLimits()); !errors.Is(err, jsondiff.ErrMaxDepthExceeded) {
			t.Errorf("expected ErrMaxDepthExceeded on cyclic ToMapWithLimits, got %v", err)
		}
		if obj.ToMap() != nil {
			t.Errorf("expected nil from cyclic ToMap()")
		}
	})

	t.Run("MarshalUnsupportedTypeAndByteCap", func(t *testing.T) {
		t.Parallel()
		type customStruct struct{ X int }
		if _, err := jsondiff.MarshalJSON(customStruct{X: 1}); !errors.Is(err, jsondiff.ErrInvalidValue) {
			t.Errorf("expected ErrInvalidValue for unsupported struct, got %v", err)
		}

		limits := jsondiff.DefaultLimits()
		limits.MaxDocumentBytes = 10
		if _, err := jsondiff.MarshalJSONWithLimits(map[string]any{"key": "long-value-here"}, limits); !errors.Is(err, jsondiff.ErrDocumentTooLarge) {
			t.Errorf("expected ErrDocumentTooLarge on MarshalJSONWithLimits, got %v", err)
		}
	})

	t.Run("MergePatchSharedOutputBudget", func(t *testing.T) {
		t.Parallel()
		limits := jsondiff.DefaultLimits()
		limits.MaxNodes = 10
		orig := map[string]any{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5}
		patch := map[string]any{"f": 6, "g": 7, "h": 8, "i": 9, "j": 10}
		if _, err := jsondiff.ApplyMergePatch(orig, patch, jsondiff.WithLimits(limits)); !errors.Is(err, jsondiff.ErrMaxNodesExceeded) {
			t.Errorf("expected ErrMaxNodesExceeded on combined merge output, got %v", err)
		}
	})

	t.Run("ValueReplaceSharedOutputBudget", func(t *testing.T) {
		t.Parallel()
		limits := jsondiff.DefaultLimits()
		limits.MaxDocumentBytes = 128
		vr, err := jsondiff.NewValueReplacer("x", strings.Repeat("Y", 40), jsondiff.WithReplaceLimits(limits))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := vr.Process([]any{"x", "x", "x", "x", "x"}); !errors.Is(err, jsondiff.ErrDocumentTooLarge) {
			t.Errorf("expected ErrDocumentTooLarge on ValueReplacer amplification, got %v", err)
		}
	})
}

func TestMergePatchGenerationEdgeCases(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		orig     string
		updated  string
		wantMP   string
		wantDiff string
	}{
		{"array_append", `[1]`, `[1,2]`, `[1,2]`, `[1,2]`},
		{"array_modify_and_append", `[1]`, `[2,3]`, `[2,3]`, `[2,3]`},
		{"unchanged_scalar", `"hello"`, `"hello"`, `"hello"`, `{}`},
		{"numeric_object_keys", `{"0":"a","1":"b"}`, `{"0":"a","1":"c"}`, `{"1":"c"}`, `{"1":"c"}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			o, err := jsondiff.ParseJSON([]byte(tc.orig))
			if err != nil {
				t.Fatal(err)
			}
			u, err := jsondiff.ParseJSON([]byte(tc.updated))
			if err != nil {
				t.Fatal(err)
			}
			mp, err := jsondiff.MergePatch(o, u)
			if err != nil {
				t.Fatalf("MergePatch: %v", err)
			}
			if got := mustJSON(t, mp); got != tc.wantMP {
				t.Errorf("MergePatch = %s, want %s", got, tc.wantMP)
			}
			rt, err := jsondiff.ApplyMergePatch(o, mp)
			if err != nil {
				t.Fatalf("ApplyMergePatch: %v", err)
			}
			if got := mustJSON(t, rt); got != tc.updated {
				t.Errorf("roundtrip = %s, want %s", got, tc.updated)
			}

			diff, err := jsondiff.New(o, u)
			if err != nil {
				t.Fatal(err)
			}
			if got := mustJSON(t, diff.MergePatch()); got != tc.wantDiff {
				t.Errorf("Diff.MergePatch = %s, want %s", got, tc.wantDiff)
			}
		})
	}
}

func TestJsonHashExponentFloatPHPParity(t *testing.T) {
	t.Parallel()

	doc, err := jsondiff.ParseJSON([]byte(`{"a":1e20,"b":1e-5,"c":1.5e20}`))
	if err != nil {
		t.Fatal(err)
	}
	h, err := jsondiff.NewHasher()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := h.XorHash(doc)
	if err != nil {
		t.Fatal(err)
	}
	const wantHex = "0f40f48002979b480e53be50358d7ced0efd2f60312e35452d3530"
	if got := hex.EncodeToString(raw); got != wantHex {
		t.Errorf("XorHash exponent floats:\ngot:  %s\nwant: %s", got, wantHex)
	}
}
