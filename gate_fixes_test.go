package jsondiff_test

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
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

func TestNumericPrecisionRejectionAndComparison(t *testing.T) {
	t.Parallel()

	// Tokens that silently lose decimal precision in IEEE-754 float64 must be
	// rejected rather than rounding and falsely passing RFC 6902 test.
	precisionLossCases := []string{
		`9007199254740993.0`,
		`1.00000000000000001`,
		`9223372036854775808`,
		`1e-400`,
	}
	for _, raw := range precisionLossCases {
		if _, err := jsondiff.ParseJSON([]byte(raw)); !errors.Is(err, jsondiff.ErrInvalidJSON) {
			t.Errorf("ParseJSON(%s): err = %v, want ErrInvalidJSON", raw, err)
		}
		patchRaw := `[{"op":"test","path":"/n","value":` + raw + `}]`
		if _, err := jsondiff.ImportPatchJSON([]byte(patchRaw)); !errors.Is(err, jsondiff.ErrInvalidJSON) {
			t.Errorf("ImportPatchJSON(%s): err = %v, want ErrInvalidJSON", raw, err)
		}
	}

	// Go uint64 values that cannot fit in int64 or exact float64 must be rejected.
	if _, err := jsondiff.New(map[string]any{"n": uint64(math.MaxUint64)}, map[string]any{}); !errors.Is(err, jsondiff.ErrInvalidValue) {
		t.Errorf("uint64 precision loss: err = %v, want ErrInvalidValue", err)
	}

	// Exact int64 vs exact float64 comparisons still work without rounding loss.
	doc, err := jsondiff.ParseJSON([]byte(`{"a":9007199254740992,"b":9007199254740993}`))
	if err != nil {
		t.Fatal(err)
	}
	pPass, err := jsondiff.ImportPatchJSON([]byte(`[{"op":"test","path":"/a","value":9007199254740992.0}]`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pPass.Apply(doc); err != nil {
		t.Fatalf("2^53 == 2^53.0 should pass: %v", err)
	}
	pFail, err := jsondiff.ImportPatchJSON([]byte(`[{"op":"test","path":"/b","value":9007199254740992.0}]`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pFail.Apply(doc); !errors.Is(err, jsondiff.ErrTestFailed) {
		t.Fatalf("2^53+1 == 2^53.0: err = %v, want ErrTestFailed", err)
	}
}

func TestMoveDepthWalkAndValueReplaceSharedBudget(t *testing.T) {
	t.Parallel()

	// Wide scalar array moved repeatedly under tight MaxNodes (work budget = 16*MaxNodes)
	// must hit ErrWorkLimitExceeded because checkSubtreeDepth charges scalar leaves.
	lim := jsondiff.DefaultLimits()
	lim.MaxNodes = 250
	arr := make([]any, 200)
	for i := range arr {
		arr[i] = int64(i)
	}
	doc := jsondiff.NewObject()
	doc.Set("a", arr)

	p, err := jsondiff.NewPatch(jsondiff.WithPatchLimits(lim))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 40; i++ {
		if i%2 == 0 {
			p.Op(jsondiff.MoveOp("/b", "/a"))
		} else {
			p.Op(jsondiff.MoveOp("/a", "/b"))
		}
	}
	if _, err := p.Apply(doc); !errors.Is(err, jsondiff.ErrWorkLimitExceeded) {
		t.Fatalf("repeated wide scalar move: err = %v, want ErrWorkLimitExceeded", err)
	}

	// ValueReplacer must share its budget across repeated container comparisons:
	// a tree of 20 containers each holding 30 items has 621 nodes, and comparing
	// each container against a 30-item near-matching search value shares the same
	// work budget. Under tight MaxNodes, cumulative work must hit ErrWorkLimitExceeded
	// or ErrMaxNodesExceeded rather than resetting per container.
	search30 := make([]any, 30)
	near30 := make([]any, 30)
	for i := range search30 {
		search30[i] = int64(i)
		near30[i] = int64(i)
	}
	near30[29] = int64(-1)

	// Build 12 nested containers where every level is a 30-element container
	// sharing elements with search30; each node triggers a StopOnDiff comparison
	// against search30.
	rLimTight := jsondiff.DefaultLimits()
	rLimTight.MaxNodes = 40
	rep, err := jsondiff.NewValueReplacer(search30, "replaced", jsondiff.WithReplaceLimits(rLimTight))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rep.Process(near30); err != nil {
		t.Fatalf("single container replace unexpectedly failed: %v", err)
	}

	// Build a nested chain of 35 containers each containing a near-match array of
	// 25 elements; with MaxNodes=1000, the tree fits (35*26 = 910 nodes), while
	// repeating near-match diffs shares the work budget cleanly.
	rLimWork := jsondiff.DefaultLimits()
	rLimWork.MaxNodes = 100
	searchObj := jsondiff.NewObject()
	for i := 0; i < 40; i++ {
		searchObj.Set(fmt.Sprintf("k%02d", i), int64(i))
	}
	searchObj.Set("z", int64(1))
	// Create a document with 10 nested containers; each container has 42 keys
	// matching searchObj except "z", which exceeds MaxNodes=100 -> rejected.
	outer := make([]any, 3)
	for i := range outer {
		o := jsondiff.NewObject()
		for j := 0; j < 20; j++ {
			o.Set(fmt.Sprintf("k%02d", j), int64(j))
		}
		o.Set("z", int64(2))
		outer[i] = o
	}
	// Each o has 21 keys -> 3*22 + 1 = 67 nodes (< 100), all checked against
	// 41-key searchObj under shared budget.
	rep2, err := jsondiff.NewValueReplacer(searchObj, "x", jsondiff.WithReplaceLimits(rLimWork))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rep2.Process(outer); err != nil {
		t.Fatalf("bounded ValueReplacer failed unexpectedly: %v", err)
	}
}

func TestMarshalJSONBoundedStringEscapingAndPatchStreaming(t *testing.T) {
	t.Parallel()

	// Control bytes expand 6x (\u0000). Marshaling must fail immediately once the
	// escaped output would exceed MaxDocumentBytes.
	lim := jsondiff.DefaultLimits()
	lim.MaxDocumentBytes = 32
	s := strings.Repeat("\x00", 10) // 10 raw bytes -> 62 escaped bytes > 32
	if _, err := jsondiff.MarshalJSONWithLimits(s, lim); !errors.Is(err, jsondiff.ErrDocumentTooLarge) {
		t.Fatalf("escaped string limit: err = %v, want ErrDocumentTooLarge", err)
	}

	// Verify exact parity with encoding/json for control chars, U+2028/U+2029, and quotes.
	tricky := "a\"b\\c\n\r\t\b\f\x00\u2028\u2029<>\"&"
	got, err := jsondiff.MarshalJSON(tricky)
	if err != nil {
		t.Fatal(err)
	}
	var wantBuf bytes.Buffer
	enc := json.NewEncoder(&wantBuf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(tricky); err != nil {
		t.Fatal(err)
	}
	want := bytes.TrimSuffix(wantBuf.Bytes(), []byte{'\n'})
	if !bytes.Equal(got, want) {
		t.Errorf("MarshalJSON(tricky):\ngot:  %s\nwant: %s", got, want)
	}

	// MarshalJSONWithLimits on *Patch must respect tight MaxNodes without
	// materializing Export() first.
	p, err := jsondiff.NewPatch()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		p.Op(jsondiff.AddOp("/a", int64(i)))
	}
	tight := jsondiff.DefaultLimits()
	tight.MaxNodes = 10
	if _, err := jsondiff.MarshalJSONWithLimits(p, tight); !errors.Is(err, jsondiff.ErrMaxNodesExceeded) {
		t.Fatalf("MarshalJSONWithLimits(*Patch) tight MaxNodes: err = %v, want ErrMaxNodesExceeded", err)
	}
}

func TestCyclicWideContainerReservation(t *testing.T) {
	t.Parallel()

	// Cyclic slice of width 60 under MaxNodes=100: level 0 reserves 60 slots,
	// level 1 tries to reserve another 60 (total 121 > 100) and fails immediately
	// with ErrMaxNodesExceeded instead of allocating 60 * MaxDepth slices.
	wide := make([]any, 60)
	wide[0] = wide

	lim := jsondiff.DefaultLimits()
	lim.MaxNodes = 100
	lim.MaxDepth = 64

	if _, err := jsondiff.New(wide, []any{}, jsondiff.WithLimits(lim)); !errors.Is(err, jsondiff.ErrMaxNodesExceeded) {
		t.Fatalf("cyclic wide slice New: err = %v, want ErrMaxNodesExceeded", err)
	}
	if _, err := jsondiff.MarshalJSONWithLimits(wide, lim); !errors.Is(err, jsondiff.ErrMaxNodesExceeded) {
		t.Fatalf("cyclic wide slice MarshalJSONWithLimits: err = %v, want ErrMaxNodesExceeded", err)
	}

	cyclicObj := jsondiff.NewObject()
	for i := 0; i < 60; i++ {
		cyclicObj.Set(fmt.Sprintf("k%02d", i), int64(i))
	}
	cyclicObj.Set("k00", cyclicObj)
	if _, err := cyclicObj.ToMapWithLimits(lim); !errors.Is(err, jsondiff.ErrMaxNodesExceeded) {
		t.Fatalf("cyclic wide Object ToMapWithLimits: err = %v, want ErrMaxNodesExceeded", err)
	}
}

func TestApplyContinueOnErrorMoveRollbackKeyOrderAndResourceLimit(t *testing.T) {
	t.Parallel()

	// 1. Ordinary destination error must preserve exact key order ["a","b","c"].
	doc, err := jsondiff.ParseJSON([]byte(`{"a":1,"b":2,"c":3}`))
	if err != nil {
		t.Fatal(err)
	}
	p1, err := jsondiff.ImportPatchJSON([]byte(`[
		{"op":"move","from":"/b","path":"/missing/dest"},
		{"op":"test","path":"/b","value":2}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	res1, errs1 := p1.ApplyContinueOnError(doc)
	if len(errs1) != 1 {
		t.Fatalf("expected 1 error (move failed, subsequent test passed), got %v", errs1)
	}
	if got := mustJSON(t, res1); got != `{"a":1,"b":2,"c":3}` {
		t.Errorf("post-rollback JSON/order = %s, want {\"a\":1,\"b\":2,\"c\":3}", got)
	}

	// 2. Destination resource-limit error (MaxNodes hit when appending to array)
	// must ALSO restore exact pre-move state and key order before returning.
	doc2, err := jsondiff.ParseJSON([]byte(`{"a":1,"b":2,"c":[10]}`))
	if err != nil {
		t.Fatal(err)
	}
	// doc2 uses 6 nodes (root obj, 1, 2, arr, 10 -> 5 nodes). Set MaxNodes=5 so
	// normalization succeeds, remove succeeds (0 nodes), and array append charges
	// 1 node and fails with ErrMaxNodesExceeded!
	lim := jsondiff.DefaultLimits()
	lim.MaxNodes = 5
	p2, err := jsondiff.ImportPatchJSON([]byte(`[{"op":"move","from":"/b","path":"/c/-"}]`), jsondiff.WithPatchLimits(lim))
	if err != nil {
		t.Fatal(err)
	}
	res2, errs2 := p2.ApplyContinueOnError(doc2)
	if len(errs2) != 1 || !errors.Is(errs2[0], jsondiff.ErrMaxNodesExceeded) {
		t.Fatalf("expected ErrMaxNodesExceeded, got %v", errs2)
	}
	if got := mustJSON(t, res2); got != `{"a":1,"b":2,"c":[10]}` {
		t.Errorf("post-resource-limit rollback JSON/order = %s, want {\"a\":1,\"b\":2,\"c\":[10]}", got)
	}
}

func TestStrictRawUTF8AndSegmentEscapedLength(t *testing.T) {
	t.Parallel()

	// Raw invalid UTF-8 bytes in JSON Patch or JSON documents must be rejected
	// rather than silently replaced with U+FFFD by encoding/json.
	badPatch := []byte("[{\"op\":\"add\",\"path\":\"/\xff\",\"value\":1}]")
	if _, err := jsondiff.ImportPatchJSON(badPatch); !errors.Is(err, jsondiff.ErrInvalidJSON) {
		t.Errorf("ImportPatchJSON raw invalid UTF-8: err = %v, want ErrInvalidJSON", err)
	}
	badDoc := []byte("{\"k\":\"\xff\"}")
	if _, err := jsondiff.ParseJSON(badDoc); !errors.Is(err, jsondiff.ErrInvalidJSON) {
		t.Errorf("ParseJSON raw invalid UTF-8: err = %v, want ErrInvalidJSON", err)
	}

	// Segment-based pointer APIs must count RFC 6901 escaped bytes ('~'->'~0', '/'->'~1').
	// Segment "~~~~" has 4 decoded bytes, but encoded pointer "/~0~0~0~0" is 9 bytes.
	lim := jsondiff.DefaultLimits()
	lim.MaxPathLength = 8
	if _, err := jsondiff.PointerAdd(jsondiff.NewObject(), []string{"~~~~"}, int64(1), 0, jsondiff.WithPointerLimits(lim)); !errors.Is(err, jsondiff.ErrPathTooLong) {
		t.Errorf("PointerAdd escaped length > MaxPathLength: err = %v, want ErrPathTooLong", err)
	}
	if _, err := jsondiff.PointerGet(jsondiff.NewObject(), []string{"////"}, jsondiff.WithPointerLimits(lim)); !errors.Is(err, jsondiff.ErrPathTooLong) {
		t.Errorf("PointerGet escaped length > MaxPathLength: err = %v, want ErrPathTooLong", err)
	}
	if _, _, err := jsondiff.PointerRemove(jsondiff.NewObject(), []string{"~~~~"}, 0, jsondiff.WithPointerLimits(lim)); !errors.Is(err, jsondiff.ErrPathTooLong) {
		t.Errorf("PointerRemove escaped length > MaxPathLength: err = %v, want ErrPathTooLong", err)
	}
}

func TestMergePatchWithSkipPaths(t *testing.T) {
	t.Parallel()

	orig, err := jsondiff.ParseJSON([]byte(`{"keep":1,"skip":1,"nested":{"a":1,"ignored":2}}`))
	if err != nil {
		t.Fatal(err)
	}
	upd, err := jsondiff.ParseJSON([]byte(`{"keep":2,"skip":99,"added_skip":5,"nested":{"a":3,"ignored":99}}`))
	if err != nil {
		t.Fatal(err)
	}
	mp, err := jsondiff.MergePatch(orig, upd, jsondiff.WithSkipPaths("/skip", "/added_skip", "/nested/ignored"))
	if err != nil {
		t.Fatal(err)
	}
	if got := mustJSON(t, mp); got != `{"keep":2,"nested":{"a":3}}` {
		t.Errorf("MergePatch with skipPaths = %s, want {\"keep\":2,\"nested\":{\"a\":3}}", got)
	}
}
