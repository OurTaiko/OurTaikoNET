package apispec

import (
	"bytes"
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/getkin/kin-openapi/openapi3"
	"ourtaiko.dev/net/internal/web/operations"
)

// The committed document is what the base and the code make.
func TestDocumentIsGenerated(t *testing.T) {
	document, basePath := Files()
	base, err := os.ReadFile(basePath)
	if err != nil {
		t.Fatal(err)
	}
	want, err := Generate(base, Parts())
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(document)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("contracts/openapi.yaml is not what contracts/openapi.base.yaml and the declared routes make: run scripts/openapi.sh")
	}
	doc, err := openapi3.NewLoader().LoadFromData(got)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// Every package that serves typed operations is a part: otherwise its operations would be
// served and left out of the document.
func TestEveryServerIsAPart(t *testing.T) {
	document, _ := Files()
	root := filepath.Join(filepath.Dir(document), "..")
	parts := map[string]bool{}
	for _, p := range Parts() {
		parts[p.Dir] = true
	}
	serving := map[string]bool{}
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		dir, _ := filepath.Rel(root, filepath.Dir(path))
		if dir == "internal/web/operations" || dir == "internal/apispec" {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "New" {
					if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "operations" {
						serving[filepath.ToSlash(dir)] = true
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(serving) == 0 {
		t.Fatal("found no package that serves typed operations")
	}
	for dir := range serving {
		if !parts[dir] {
			t.Errorf("%s serves typed operations but is not in Parts", dir)
		}
	}
	for dir := range parts {
		if !serving[dir] {
			t.Errorf("%s is in Parts but serves no typed operations", dir)
		}
	}
}

const testBase = `openapi: 3.1.0
info:
  title: Test
  version: "1"
paths:
  /sources/{source}/items:
    get:
      operationId: listItems
      parameters:
        - $ref: "#/components/parameters/Source"
      responses:
        "200":
          description: The items.
components:
  parameters:
    Source:
      name: source
      in: path
      required: true
      schema:
        type: string
  schemas:
    Problem:
      type: object
`

type thing struct {
	Name string `json:"name"`
}

func part(path, method string) Part {
	return Part{
		Under:      "/sources/{source}",
		Parameters: []any{map[string]any{"$ref": "#/components/parameters/Source"}},
		Declare: func(api huma.API) {
			op := huma.Operation{OperationID: strings.ToLower(method) + "Thing", Method: method, Path: path, Responses: map[string]*huma.Response{"200": {Description: "The thing."}}}
			answer := func() (*struct{ Body thing }, error) { return nil, nil }
			if strings.Contains(path, "{id}") {
				operations.Register(api, op, func(context.Context, *struct {
					ID string `path:"id"`
				}) (*struct{ Body thing }, error) {
					return answer()
				})
				return
			}
			operations.Register(api, op, func(context.Context, *struct{}) (*struct{ Body thing }, error) { return answer() })
		},
	}
}

func TestGenerate(t *testing.T) {
	out, err := Generate([]byte(testBase), []Part{part("/items/{id}", http.MethodGet), part("/items", http.MethodPost)})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := openapi3.NewLoader().LoadFromData(out)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	get := doc.Paths.Value("/sources/{source}/items/{id}").Get
	if get == nil || len(get.Parameters) != 2 || get.Parameters[0].Ref != "#/components/parameters/Source" || get.Parameters[1].Value.Name != "id" {
		t.Fatalf("the source's prefix and parameter are not on the operation:\n%s", out)
	}
	items := doc.Paths.Value("/sources/{source}/items")
	if items.Get == nil || items.Post == nil {
		t.Fatalf("a declared method is not merged into the base's path:\n%s", out)
	}
	if doc.Components.Schemas["Thing"] == nil {
		t.Fatalf("the answer's schema is missing:\n%s", out)
	}
	for name := range doc.Components.Schemas {
		if name != "Thing" && name != "Problem" {
			t.Errorf("schema %s is not used by any operation", name)
		}
	}
	if !strings.HasPrefix(string(out), "# This file is generated") {
		t.Fatalf("no notice:\n%s", out)
	}
}

// A route or schema both written by hand and declared is refused.
func TestGenerateRefusesBoth(t *testing.T) {
	if _, err := Generate([]byte(testBase), []Part{part("/items", http.MethodGet)}); err == nil || !strings.Contains(err.Error(), "GET /sources/{source}/items") {
		t.Fatalf("an operation in both: %v", err)
	}
	withThing := strings.Replace(testBase, "    Problem:\n", "    Thing:\n      type: object\n    Problem:\n", 1)
	if _, err := Generate([]byte(withThing), []Part{part("/items/{id}", http.MethodGet)}); err == nil || !strings.Contains(err.Error(), "schema Thing") {
		t.Fatalf("a schema in both: %v", err)
	}
}

// A reference no schema answers is refused: a schema the base still refers to was removed from
// it, and no part declares it where it can be seen.
func TestGenerateRefusesDangling(t *testing.T) {
	broken := strings.Replace(testBase, "    Problem:\n", "    Holder:\n      type: object\n      properties:\n        gone:\n          $ref: \"#/components/schemas/Gone\"\n    Problem:\n", 1)
	if _, err := Generate([]byte(broken), []Part{part("/items/{id}", http.MethodGet)}); err == nil || !strings.Contains(err.Error(), "schema Gone") {
		t.Fatalf("a dangling reference: %v", err)
	}
}
