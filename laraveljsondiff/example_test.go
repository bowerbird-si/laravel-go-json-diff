package laraveljsondiff_test

import (
	"encoding/json"
	"net/http"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/bowerbird-si/laravel-go-json-diff/laraveljsondiff"
)

func Example() {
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
}
