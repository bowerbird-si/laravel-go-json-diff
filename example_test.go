package jsondiff_test

import (
	"fmt"
	"log"

	"github.com/bowerbird-si/laravel-go-json-diff"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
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
