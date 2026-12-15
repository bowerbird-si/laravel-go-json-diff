package laraveljsondiff_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	jsondiff "github.com/bowerbird-si/laravel-go-json-diff"
	"github.com/bowerbird-si/laravel-go-json-diff/laraveljsondiff"
)

func TestPackageRegistrationAndServiceHelpers(t *testing.T) {
	t.Parallel()

	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{
			laraveljsondiff.New(func(cfg *laraveljsondiff.Config) {
				cfg.RearrangeArrays = true
				cfg.CollectModifiedDiff = true
				cfg.SkipPaths = []string{"/updated_at"}
			}),
		},
	})
	ctx := client.Context()

	cfg := laraveljsondiff.ConfigFrom(ctx)
	if !cfg.RearrangeArrays || !cfg.CollectModifiedDiff {
		t.Fatalf("unexpected config flags: %+v", cfg)
	}
	if !strings.Contains(cfg.String(), "laraveljsondiff.Config{") {
		t.Errorf("unexpected Config.String(): %s", cfg.String())
	}

	diff, err := laraveljsondiff.DiffJSON(ctx,
		[]byte(`{"updated_at":"2026-01-01","items":[{"id":1,"v":"a"},{"id":2,"v":"b"}]}`),
		[]byte(`{"updated_at":"2026-01-02","items":[{"id":2,"v":"B"},{"id":1,"v":"a"}]}`),
	)
	if err != nil {
		t.Fatalf("DiffJSON: %v", err)
	}
	if diff.DiffCnt() != 1 {
		t.Fatalf("DiffCnt = %d, want 1 (updated_at should be skipped)", diff.DiffCnt())
	}
	if len(diff.ModifiedDiff()) != 1 || diff.ModifiedDiff()[0].Path != "/items/1/v" {
		t.Errorf("ModifiedDiff = %+v", diff.ModifiedDiff())
	}

	patched, err := laraveljsondiff.ApplyPatchJSON(ctx,
		[]byte(`{"a":1}`),
		[]byte(`[{"op":"replace","path":"/a","value":2}]`),
	)
	if err != nil {
		t.Fatalf("ApplyPatchJSON: %v", err)
	}
	if string(patched) != `{"a":2}` {
		t.Errorf("patched = %s", patched)
	}

	merged, err := laraveljsondiff.ApplyMergePatchJSON(ctx,
		[]byte(`{"a":1,"b":2}`),
		[]byte(`{"b":null,"c":3}`),
	)
	if err != nil {
		t.Fatalf("ApplyMergePatchJSON: %v", err)
	}
	if string(merged) != `{"a":1,"c":3}` {
		t.Errorf("merged = %s", merged)
	}

	doc, err := jsondiff.ParseJSON([]byte(`{"user":{"role":"editor"}}`))
	if err != nil {
		t.Fatal(err)
	}
	role, err := laraveljsondiff.PointerGet(ctx, doc, "/user/role")
	if err != nil || role != "editor" {
		t.Errorf("PointerGet = (%v, %v)", role, err)
	}

	h1, err := laraveljsondiff.Hash(ctx, doc)
	if err != nil || len(h1) == 0 {
		t.Errorf("Hash = (%x, %v)", h1, err)
	}

	replaced, paths, err := laraveljsondiff.ValueReplace(ctx, doc, "editor", "admin")
	if err != nil {
		t.Fatalf("ValueReplace: %v", err)
	}
	if len(paths) != 1 || paths[0] != "/user/role" {
		t.Errorf("affected paths = %v", paths)
	}
	gotJSON, _ := jsondiff.MarshalJSON(replaced)
	if string(gotJSON) != `{"user":{"role":"admin"}}` {
		t.Errorf("replaced = %s", gotJSON)
	}
}

func TestConfigValidationFailClosed(t *testing.T) {
	t.Parallel()

	badLimits := laraveljsondiff.DefaultConfig()
	badLimits.Limits.MaxDepth = 0
	if err := badLimits.Validate(); !errors.Is(err, jsondiff.ErrInvalidConfig) {
		t.Errorf("expected ErrInvalidConfig for zero MaxDepth, got %v", err)
	}

	badMsg := laraveljsondiff.DefaultConfig()
	badMsg.PatchMessage = "   "
	if err := badMsg.Validate(); !errors.Is(err, jsondiff.ErrInvalidConfig) {
		t.Errorf("expected ErrInvalidConfig for empty PatchMessage, got %v", err)
	}

	badPtrMsg := laraveljsondiff.DefaultConfig()
	badPtrMsg.PointerMessage = ""
	if err := badPtrMsg.Validate(); !errors.Is(err, jsondiff.ErrInvalidConfig) {
		t.Errorf("expected ErrInvalidConfig for empty PointerMessage, got %v", err)
	}

	badSkip := laraveljsondiff.DefaultConfig()
	badSkip.SkipPaths = []string{"no-leading-slash"}
	if err := badSkip.Validate(); !errors.Is(err, jsondiff.ErrInvalidConfig) {
		t.Errorf("expected ErrInvalidConfig for invalid skip path, got %v", err)
	}
}

type patchPayloadForm struct {
	Patch   string `json:"patch"`
	Pointer string `json:"pointer"`
}

func (f *patchPayloadForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Patch, rule.Required, laraveljsondiff.PatchRule().MaxOps(5)),
		rule.Field(&f.Pointer, rule.Required, laraveljsondiff.PointerRule()),
	)
}

func TestPatchAndPointerValidationRules(t *testing.T) {
	t.Parallel()

	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{laraveljsondiff.New()},
		Routes: laravel.Routes{
			API: func(r *routing.Router, _ *config.Config) {
				r.Post("/validate", func(r *web.Request) *web.Response {
					var form patchPayloadForm
					if err := r.ValidateInto(&form); err != nil {
						return web.Fail(err)
					}
					return web.JSON(map[string]bool{"ok": true})
				})
			},
		},
	})

	okRes := client.PostJSON("/api/validate", map[string]any{
		"patch":   `[{"op":"replace","path":"/title","value":"Updated"}]`,
		"pointer": "/title",
	})
	okRes.AssertStatus(http.StatusOK)

	// Invalid patch op should return HTTP 422 without leaking details.
	badOp := client.PostJSON("/api/validate", map[string]any{
		"patch":   `[{"op":"bogus","path":"/title"}]`,
		"pointer": "/title",
	})
	badOp.AssertStatus(http.StatusUnprocessableEntity)

	// Invalid pointer inside patch should return HTTP 422.
	badPatchPtr := client.PostJSON("/api/validate", map[string]any{
		"patch":   `[{"op":"add","path":"missing-slash","value":1}]`,
		"pointer": "/title",
	})
	badPatchPtr.AssertStatus(http.StatusUnprocessableEntity)

	// Too many patch ops (> MaxOps(5)) should return HTTP 422.
	tooManyOps := client.PostJSON("/api/validate", map[string]any{
		"patch":   `[{"op":"add","path":"/1","value":1},{"op":"add","path":"/2","value":2},{"op":"add","path":"/3","value":3},{"op":"add","path":"/4","value":4},{"op":"add","path":"/5","value":5},{"op":"add","path":"/6","value":6}]`,
		"pointer": "/title",
	})
	tooManyOps.AssertStatus(http.StatusUnprocessableEntity)

	// URI fragment rejected by default PointerRule.
	uriFrag := client.PostJSON("/api/validate", map[string]any{
		"patch":   `[{"op":"remove","path":"/x"}]`,
		"pointer": "#/title",
	})
	uriFrag.AssertStatus(http.StatusUnprocessableEntity)

	// Invalid pointer syntax.
	badPtr := client.PostJSON("/api/validate", map[string]any{
		"patch":   `[{"op":"remove","path":"/x"}]`,
		"pointer": "no-slash",
	})
	badPtr.AssertStatus(http.StatusUnprocessableEntity)

	// Malformed tilde escape in pointer and patch must fail with 422.
	badTilde := client.PostJSON("/api/validate", map[string]any{
		"patch":   `[{"op":"remove","path":"/a~2b"}]`,
		"pointer": "/ok",
	})
	badTilde.AssertStatus(http.StatusUnprocessableEntity)

	badTildePtr := client.PostJSON("/api/validate", map[string]any{
		"patch":   `[{"op":"remove","path":"/ok"}]`,
		"pointer": "/a~",
	})
	badTildePtr.AssertStatus(http.StatusUnprocessableEntity)

	// Duplicate member keys in patch operation JSON must fail with 422.
	dupKey := client.PostJSON("/api/validate", map[string]any{
		"patch":   `[{"op":"add","op":"remove","path":"/title","value":"x"}]`,
		"pointer": "/title",
	})
	dupKey.AssertStatus(http.StatusUnprocessableEntity)
}

func TestPointerRuleURIFragmentOptionAndRawMessagePatch(t *testing.T) {
	t.Parallel()

	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{laraveljsondiff.New()},
	})
	ctx := client.Context()

	type rawForm struct {
		Patch   json.RawMessage `json:"patch"`
		Pointer string          `json:"pointer"`
	}
	form := &rawForm{
		Patch:   json.RawMessage(`[{"op":"copy","from":"/a","path":"/b"}]`),
		Pointer: "#/a%20b/c~1d",
	}
	vErrs, err := validation.Validate(ctx, form,
		rule.Field(&form.Patch, laraveljsondiff.PatchRule()),
		rule.Field(&form.Pointer, laraveljsondiff.PointerRule().AllowURIFragment(true)),
	)
	if err != nil || len(vErrs) > 0 {
		t.Fatalf("expected valid form, got errs=%v err=%v", vErrs, err)
	}

	// Raw invalid UTF-8 bytes in json.RawMessage patch must be rejected by PatchRule.
	badUTF8 := &rawForm{
		Patch:   json.RawMessage("[{\"op\":\"add\",\"path\":\"/\xff\",\"value\":1}]"),
		Pointer: "/ok",
	}
	vErrs, err = validation.Validate(ctx, badUTF8,
		rule.Field(&badUTF8.Patch, laraveljsondiff.PatchRule()),
	)
	if err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
	if len(vErrs) == 0 {
		t.Fatal("expected PatchRule to reject raw invalid UTF-8 bytes")
	}
}
