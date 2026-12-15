# Getting started

Install `laravel-go-json-diff`, compute your first unordered JSON diff with key-order rearrangement, and register the `laraveljsondiff` package in a Laravel for Go application.

## Prerequisites

- Go 1.27 or newer (matching `go.laravel.com v0.3.0`).
- No third-party dependencies are needed when importing only the root `jsondiff` package.

## Install

```shellscript
go get github.com/bowerbird-si/laravel-go-json-diff
```

## Minimal standalone example

The root package `jsondiff` parses JSON into an order-preserving value model, diffs documents regardless of object key order, and generates RFC 6902 patches:

```go
package main

import (
	"fmt"
	"log"

	"github.com/bowerbird-si/laravel-go-json-diff"
)

func main() {
	original := []byte(`{"name":"Alex","roles":["viewer","editor"],"active":true}`)
	updated := []byte(`{"active":true,"roles":["editor","viewer"],"name":"Alex","team":"core"}`)

	diff, err := jsondiff.DiffJSON(original, updated, jsondiff.WithOptions(jsondiff.RearrangeArrays))
	if err != nil {
		log.Fatal(err)
	}

	patchJSON, err := diff.Patch().MarshalJSON()
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println(diff.DiffCnt())
	fmt.Println(string(patchJSON))
	// Output:
	// 1
	// [{"op":"add","path":"/team","value":"core"}]
}
```

## Laravel for Go setup

Register `laraveljsondiff.New()` in `laravel.Options.Packages` to configure default diff options and resource limits from `JSON_DIFF_*` environment variables and validate incoming RFC 6902 patches on routes:

```go
_ = laravel.Options{
	Packages: []laravel.Package{
		laraveljsondiff.New(func(cfg *laraveljsondiff.Config) {
			cfg.RearrangeArrays = true
		}),
	},
	Routes: laravel.Routes{
		API: func(router *routing.Router, _ *config.Config) {
			router.Post("/documents/patch", func(r *web.Request) *web.Response {
				var form struct {
					Patch string `json:"patch"`
				}
				if err := r.ValidateInto(&form,
					rule.Field(&form.Patch, rule.Required, laraveljsondiff.PatchRule().MaxOps(50)),
				); err != nil {
					return web.Fail(err)
				}
				updated, err := laraveljsondiff.ApplyPatchJSON(r, []byte(`{"title":"Draft"}`), []byte(form.Patch))
				if err != nil {
					return web.JSON(map[string]string{"error": "patch failed"}).WithStatus(http.StatusUnprocessableEntity)
				}
				return web.JSON(json.RawMessage(updated))
			})
		},
	},
}
```

## Next

- Learn every option flag in [Diff and rearrangement](diff-and-rearrange.md).
- Apply RFC 6902 and RFC 7396 patches in [Patch, merge patch, and pointer](patch-and-pointer.md).
- Review production limits and path authorization in [Security](security.md).
