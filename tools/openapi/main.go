// Command openapi writes contracts/openapi.yaml from contracts/openapi.base.yaml and the
// routes declared through internal/web/operations (package apispec).
//
//	go run ./tools/openapi
package main

import (
	"log"

	"ourtaiko.dev/net/internal/apispec"
)

func main() {
	if err := apispec.Write(); err != nil {
		log.Fatal(err)
	}
}
