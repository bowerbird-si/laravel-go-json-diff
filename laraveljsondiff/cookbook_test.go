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

type applyPatchRequest struct {
	Patch string `json:"patch"`
}

func (f *applyPatchRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Patch, rule.Required, laraveljsondiff.PatchRule().MaxOps(50)),
	)
}

// TestCookbookAuthorizedJSONPatchEndpoint backs the cookbook recipe showing
// how to validate an untrusted RFC 6902 patch, enforce an allowlist of mutable
// paths before applying, and map test failures to HTTP 409 Conflict.
func TestCookbookAuthorizedJSONPatchEndpoint(t *testing.T) {
	t.Parallel()

	currentDoc := []byte(`{"id":42,"role":"member","profile":{"name":"Alex","bio":"Builder"}}`)

	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{laraveljsondiff.New()},
		Routes: laravel.Routes{
			API: func(r *routing.Router, _ *config.Config) {
				r.Post("/profile/patch", func(r *web.Request) *web.Response {
					var form applyPatchRequest
					if err := r.ValidateInto(&form); err != nil {
						return web.Fail(err)
					}

					patch, err := laraveljsondiff.ImportPatchJSON(r, []byte(form.Patch))
					if err != nil {
						return web.JSON(map[string]string{"error": "invalid patch"}).WithStatus(http.StatusUnprocessableEntity)
					}
					for _, op := range patch.Operations() {
						if !strings.HasPrefix(op.Path, "/profile/") {
							return web.JSON(map[string]string{"error": "path not allowed"}).WithStatus(http.StatusForbidden)
						}
					}

					updated, err := patch.ApplyJSON(currentDoc)
					if errors.Is(err, jsondiff.ErrTestFailed) {
						return web.JSON(map[string]string{"error": "precondition failed"}).WithStatus(http.StatusConflict)
					}
					if err != nil {
						return web.JSON(map[string]string{"error": "patch could not be applied"}).WithStatus(http.StatusUnprocessableEntity)
					}
					return web.JSON(json.RawMessage(updated))
				})
			},
		},
	})

	ok := client.PostJSON("/api/profile/patch", map[string]any{
		"patch": `[{"op":"test","path":"/profile/name","value":"Alex"},{"op":"replace","path":"/profile/bio","value":"Maintainer"}]`,
	})
	ok.AssertStatus(http.StatusOK)
	ok.AssertJSONPath("profile.bio", "Maintainer")

	forbidden := client.PostJSON("/api/profile/patch", map[string]any{
		"patch": `[{"op":"replace","path":"/role","value":"admin"}]`,
	})
	forbidden.AssertStatus(http.StatusForbidden)

	conflict := client.PostJSON("/api/profile/patch", map[string]any{
		"patch": `[{"op":"test","path":"/profile/name","value":"Stale"},{"op":"replace","path":"/profile/bio","value":"Other"}]`,
	})
	conflict.AssertStatus(http.StatusConflict)
}

// TestCookbookAuditDiffBetweenRevisions backs the cookbook recipe computing a
// structured audit log with RearrangeArrays, CollectModifiedDiff, and SkipPaths.
func TestCookbookAuditDiffBetweenRevisions(t *testing.T) {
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

	before := []byte(`{"updated_at":"2026-01-01T00:00:00Z","flags":[{"key":"beta","on":false},{"key":"dark","on":true}]}`)
	after := []byte(`{"updated_at":"2026-01-02T00:00:00Z","flags":[{"key":"dark","on":true},{"key":"beta","on":true}]}`)

	diff, err := laraveljsondiff.DiffJSON(client.Context(), before, after)
	if err != nil {
		t.Fatal(err)
	}
	if diff.DiffCnt() != 1 {
		t.Fatalf("DiffCnt = %d, want 1", diff.DiffCnt())
	}
	changes := diff.ModifiedDiff()
	if len(changes) != 1 || changes[0].Path != "/flags/0/on" || changes[0].Original != false || changes[0].New != true {
		t.Fatalf("unexpected changes: %+v", changes)
	}
}
