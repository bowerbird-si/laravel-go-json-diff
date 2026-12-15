# Cookbook

End-to-end recipes for validating and authorizing RFC 6902 HTTP patch endpoints, recording structured revision audit diffs, applying RFC 7396 merge patches, and filtering subtree replacements.

## Recipe 1: Authorized RFC 6902 JSON Patch HTTP endpoint

**Goal:** Accept an untrusted RFC 6902 JSON Patch in a Laravel for Go API route, validate syntax and operation count, enforce a path allowlist before applying, and return HTTP 409 Conflict when an optimistic-concurrency `test` operation fails.

**Setup:** Register `laraveljsondiff.New()` in `laravel.Options.Packages`.

```go
type applyPatchRequest struct {
	Patch string `json:"patch"`
}

func (f *applyPatchRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Patch, rule.Required, laraveljsondiff.PatchRule().MaxOps(50)),
	)
}

func isAllowedProfileField(pointer string) bool {
	segs, err := jsondiff.SplitPath(pointer)
	if err != nil {
		return false
	}
	return len(segs) >= 2 && segs[0] == "profile"
}

func authorizeProfilePatch(patch *jsondiff.Patch) bool {
	for _, op := range patch.Operations() {
		if !isAllowedProfileField(op.Path) {
			return false
		}
		if op.Op == jsondiff.OpCopy || op.Op == jsondiff.OpMove {
			if !isAllowedProfileField(op.From) {
				return false
			}
		}
	}
	return true
}

routes := laravel.Routes{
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
			if !authorizeProfilePatch(patch) {
				return web.JSON(map[string]string{"error": "path not allowed"}).WithStatus(http.StatusForbidden)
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
}
```

**How it works and pitfalls:** `PatchRule().MaxOps(50)` validates RFC 6902 structure, duplicate operation keys, RFC 6901 pointer syntax, and resource limits with a sanitized HTTP 422 message. Authorizing decoded pointer segments for BOTH `op.Path` and `op.From` prevents callers from writing protected fields (`/role`), exfiltrating protected fields via `copy` (`from: "/role"` or `from: ""`), or deleting protected fields via `move` (`from: "/role"`). Because `ApplyJSON` operates on a bounded deep copy, failed `test` assertions never partially mutate `currentDoc`.

## Recipe 2: Structured audit log diff between document revisions

**Goal:** Compare two JSON revisions of a settings document, ignore noisy timestamp paths, match reordered feature flag objects by key, and record exact before/after leaf changes.

**Setup:** Configure `RearrangeArrays`, `CollectModifiedDiff`, and `SkipPaths` on `laraveljsondiff.New`.

```go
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
	return err
}
for _, change := range diff.ModifiedDiff() {
	// Emits one change: /flags/0/on (false -> true)
	fmt.Printf("%s: %v -> %v\n", change.Path, change.Original, change.New)
}
```

**How it works and pitfalls:** `SkipPaths` ignores scalar differences at exact pointer matches; container replacements at skipped paths are still traversed. `RearrangeArrays` matches objects in `/flags` by their unique `"key"` field so reordering `"dark"` and `"beta"` produces zero spurious diffs.

## Recipe 3: Applying RFC 7396 merge patches with round-trip diffing

**Goal:** Apply an RFC 7396 merge patch to update an existing configuration object and generate the minimal merge patch needed to reproduce the resulting state.

```go
original := []byte(`{"title":"Goodbye!","author":{"givenName":"Alex","familyName":"Example"},"tags":["a","b"]}`)
mergePatch := []byte(`{"title":"Hello!","author":{"familyName":null},"tags":["a"]}`)

updated, err := jsondiff.ApplyMergePatchJSON(original, mergePatch)
if err != nil {
	return err
}

diff, err := jsondiff.DiffJSON(original, updated, jsondiff.WithOptions(jsondiff.SkipJSONPatch))
if err != nil {
	return err
}
minimalPatch, err := jsondiff.MarshalJSON(diff.MergePatch())
```

**How it works and pitfalls:** RFC 7396 cannot distinguish "set key to `null`" from "delete key", and replaces arrays as whole values rather than editing elements by index. Use RFC 6902 (`Patch`) when you need explicit null values or element-level array operations.

## Recipe 4: Scoped recursive value replacement

**Goal:** Upgrade matching configuration objects only inside `/data/...` while leaving identical objects elsewhere in the document unchanged.

```go
doc, err := jsondiff.ParseJSON([]byte(`{"data":[{"a":"b","c":"d"},{"c":"d","a":"b"}],"o":{"a":"b","c":"d"}}`))
if err != nil {
	return err
}
search, _ := jsondiff.ParseJSON([]byte(`{"a":"b","c":"d"}`))
replace, _ := jsondiff.ParseJSON([]byte(`{"a":"b","c":"d","e":"f"}`))

replacer, err := jsondiff.NewValueReplacer(search, replace, jsondiff.WithPathFilterPattern(`.*/data/.*`))
if err != nil {
	return err
}
updated, err := replacer.Process(doc)
if err != nil {
	return err
}
// replacer.AffectedPaths() == []string{"/data/0", "/data/1"}
```

**How it works and pitfalls:** Object matching ignores key order (`{"c":"d","a":"b"}` matches `{"a":"b","c":"d"}`). Unlike PHP's `preg_match`, Go's `WithPathFilterPattern` takes an undelimited RE2 expression (`".*/data/.*"`, not `"~.*/data/.*~"`).
