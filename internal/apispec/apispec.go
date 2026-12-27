// Package apispec writes contracts/openapi.yaml, the description of version 2 of the API.
//
// The document has two sources. contracts/openapi.base.yaml is written by hand: the document's
// overview, its shared components, and every route registered with HandleFunc. The routes
// declared as typed operations (package operations) are described by their declarations, and
// this package adds them to the base: a song source's under /sources/{source}, the rest at the
// root. An operation or a schema in both is an error: moving a route to package operations
// moves its description out of the base.
//
//	go run ./tools/openapi    # or scripts/openapi.sh: writes contracts/openapi.yaml
//
// Its test fails when the committed document is not what the code generates.
package apispec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"gopkg.in/yaml.v3"
	"ourtaiko.dev/net/internal/battle"
	"ourtaiko.dev/net/internal/dans"
	"ourtaiko.dev/net/internal/gamesettings"
	"ourtaiko.dev/net/internal/moderation"
	"ourtaiko.dev/net/internal/presence"
	profile "ourtaiko.dev/net/internal/profile/httpapi"
	"ourtaiko.dev/net/internal/rewards"
	"ourtaiko.dev/net/internal/site"
	songs "ourtaiko.dev/net/internal/songs/httpapi"
	"ourtaiko.dev/net/internal/web/operations"
)

// Part is one part of the site whose routes are typed operations, and where version 2 puts
// them.
type Part struct {
	// Dir is the part's package, from the module's root ("internal/songs/httpapi"): the one
	// that serves these operations (operations.New). The test finds every such package and
	// fails for one that is not a part, whose operations the document would leave out.
	Dir string
	// Under is the prefix of the part's paths in the document ("" for the root).
	Under string
	// Parameters are added in front of each of the part's operations' own: those of Under.
	Parameters []any
	// Declare declares the part's routes.
	Declare func(huma.API)
}

// Parts are the parts of the site that have typed operations. A package that declares its
// first operation is added here.
func Parts() []Part {
	return []Part{{
		Dir: "internal/profile/httpapi",
		// The site's own routes, at the root.
		Declare: profile.New(nil, profile.Config{}).Operations,
	}, {
		Dir:        "internal/songs/httpapi",
		Under:      "/sources/{source}",
		Parameters: []any{map[string]any{"$ref": "#/components/parameters/Source"}},
		// Both sources declare the same operations; what they are needs no database.
		Declare: songs.New(nil, songs.Config{}).Operations,
	}, {
		Dir: "internal/rewards",
		// Mounted twice at the root: for the website and for the game.
		Declare: func(api huma.API) {
			rewards.Store{}.Operations(false, nil)(api)
			rewards.Store{}.Operations(true, nil)(api)
		},
	}, {
		Dir: "internal/dans",
		// The game's routes, at the root; the website's are declared with the site's own.
		Declare: (&dans.Service{}).GameOperations(nil),
	}, {
		Dir:     "internal/battle",
		Declare: battle.Store{}.Operations(nil),
	}, {
		Dir: "internal/gamesettings",
		// Mounted twice at the root: for the game, which reads, and for the website.
		Declare: func(api huma.API) {
			gamesettings.Store{}.Operations(true, nil)(api)
			gamesettings.Store{}.Operations(false, nil)(api)
		},
	}, {
		Dir: "internal/presence",
		// Mounted at the root: the reports for the game and for the website, and what anyone asks.
		Declare: func(api huma.API) {
			presence.New(nil).Operations(true, nil)(api)
			presence.New(nil).Operations(false, nil)(api)
			presence.New(nil).ReadOperations(nil)(api)
		},
	}, {
		Dir: "internal/moderation",
		// Mounted at the root: the blocks for the game and for the website, and the reports.
		Declare: (&moderation.Service{}).Operations(nil, nil, nil),
	}, {
		Dir:     "internal/site",
		Declare: site.Operations(nil, nil),
	}}
}

// Files are where the document and its hand-written base are, wherever the caller runs from.
func Files() (document, base string) {
	_, here, _, _ := runtime.Caller(0)
	dir := filepath.Join(filepath.Dir(here), "..", "..", "contracts")
	return filepath.Join(dir, "openapi.yaml"), filepath.Join(dir, "openapi.base.yaml")
}

const header = `This file is generated: edit contracts/openapi.base.yaml, or the routes declared through
internal/web/operations, and run scripts/openapi.sh (internal/apispec). The server serves it as
released at /api/v2/openapi.json (and .yaml); the documentation site (OurTaikoDocs) is built from
that.`

// Write generates the document from the base file and Parts.
func Write() error {
	document, basePath := Files()
	base, err := os.ReadFile(basePath)
	if err != nil {
		return err
	}
	out, err := Generate(base, Parts())
	if err != nil {
		return err
	}
	return os.WriteFile(document, out, 0o644)
}

// Generate is the document: base with the parts' operations and the schemas they use added.
func Generate(base []byte, parts []Part) ([]byte, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(base, &root); err != nil {
		return nil, fmt.Errorf("base: %w", err)
	}
	if root.Kind != yaml.DocumentNode || len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("base: not a mapping")
	}
	doc := root.Content[0]
	paths := mapping(doc, "paths")
	schemas := mapping(mapping(doc, "components"), "schemas")
	if paths == nil || schemas == nil {
		return nil, fmt.Errorf("base: no paths or components.schemas")
	}
	// Two parts may answer with the same type (comments are the site's and every source's).
	declaredSchemas := map[string][]byte{}
	for _, part := range parts {
		generated, err := declared(part)
		if err != nil {
			return nil, err
		}
		for _, path := range keys(generated.Paths) {
			if err := addPath(paths, path, generated.Paths[path]); err != nil {
				return nil, err
			}
		}
		for _, name := range generated.used() {
			schema := generated.Schemas[name]
			encoded, err := yaml.Marshal(schema)
			if err != nil {
				return nil, err
			}
			if earlier, ok := declaredSchemas[name]; ok {
				if !bytes.Equal(earlier, encoded) {
					return nil, fmt.Errorf("schema %s is declared differently by two parts: name one of the types otherwise", name)
				}
				continue
			}
			if value(schemas, name) != nil {
				return nil, fmt.Errorf("schema %s is in the base and generated: remove it from openapi.base.yaml", name)
			}
			declaredSchemas[name] = encoded
			appendPair(schemas, name, schema)
		}
	}
	if missing := dangling(doc, schemas); missing != "" {
		return nil, fmt.Errorf("schema %s is referred to but in neither the base nor a part's declarations", missing)
	}
	root.HeadComment = header
	doc.HeadComment = ""
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&root); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// dangling is the first schema a reference anywhere in doc names that schemas lacks, "" when
// every one is there.
func dangling(doc, schemas *yaml.Node) string {
	var walk func(*yaml.Node) string
	walk = func(n *yaml.Node) string {
		for i, c := range n.Content {
			if n.Kind == yaml.MappingNode && i%2 == 0 && c.Value == "$ref" && i+1 < len(n.Content) {
				if name, ok := strings.CutPrefix(n.Content[i+1].Value, "#/components/schemas/"); ok && value(schemas, name) == nil {
					return name
				}
			}
			if missing := walk(c); missing != "" {
				return missing
			}
		}
		return ""
	}
	return walk(doc)
}

// spec is a part's operations as huma describes them, each kept as YAML in huma's own order.
type spec struct {
	Paths   map[string]*yaml.Node
	Schemas map[string]*yaml.Node
	refs    map[string][]string
}

func declared(part Part) (*spec, error) {
	api := operations.New(http.NewServeMux(), operations.Config{})
	part.Declare(api)
	raw, err := json.Marshal(api.OpenAPI())
	if err != nil {
		return nil, err
	}
	// JSON is YAML; read so, every map keeps huma's order.
	var whole yaml.Node
	if err := yaml.Unmarshal(raw, &whole); err != nil {
		return nil, err
	}
	block(&whole)
	s := &spec{Paths: map[string]*yaml.Node{}, Schemas: map[string]*yaml.Node{}, refs: map[string][]string{}}
	top := whole.Content[0]
	if p := mapping(top, "paths"); p != nil {
		for i := 0; i+1 < len(p.Content); i += 2 {
			item := p.Content[i+1]
			for j := 0; j+1 < len(item.Content); j += 2 {
				if len(part.Parameters) > 0 {
					if err := prepend(item.Content[j+1], part.Parameters); err != nil {
						return nil, err
					}
				}
			}
			s.Paths[part.Under+p.Content[i].Value] = item
		}
	}
	if c := mapping(mapping(top, "components"), "schemas"); c != nil {
		for i := 0; i+1 < len(c.Content); i += 2 {
			s.Schemas[c.Content[i].Value] = c.Content[i+1]
			s.refs[c.Content[i].Value] = references(c.Content[i+1])
		}
	}
	return s, nil
}

// used are the schemas the part's operations use, directly or through another: huma also
// describes types no operation answers with (its own error type, which the document
// describes once as Problem).
func (s *spec) used() []string {
	seen := map[string]bool{}
	var visit func(string)
	visit = func(name string) {
		if seen[name] || s.Schemas[name] == nil {
			return
		}
		seen[name] = true
		for _, next := range s.refs[name] {
			visit(next)
		}
	}
	for _, item := range s.Paths {
		for _, name := range references(item) {
			visit(name)
		}
	}
	return keys(seen)
}

const schemaRef = "#/components/schemas/"

func references(n *yaml.Node) []string {
	var out []string
	var walk func(*yaml.Node)
	walk = func(n *yaml.Node) {
		for i, c := range n.Content {
			if n.Kind == yaml.MappingNode && i%2 == 0 && c.Value == "$ref" && i+1 < len(n.Content) {
				if name, ok := strings.CutPrefix(n.Content[i+1].Value, schemaRef); ok {
					out = append(out, name)
				}
			}
			walk(c)
		}
	}
	walk(n)
	return out
}

// addPath adds a path's operations; the base may have the path with other methods.
func addPath(paths *yaml.Node, path string, item *yaml.Node) error {
	existing := value(paths, path)
	if existing == nil {
		appendPair(paths, path, item)
		return nil
	}
	for i := 0; i+1 < len(item.Content); i += 2 {
		method := item.Content[i].Value
		if value(existing, method) != nil {
			return fmt.Errorf("%s %s is in the base and declared: remove it from openapi.base.yaml", strings.ToUpper(method), path)
		}
		appendPair(existing, method, item.Content[i+1])
	}
	return nil
}

// prepend puts parameters in front of an operation's own.
func prepend(op *yaml.Node, parameters []any) error {
	var list yaml.Node
	if err := list.Encode(parameters); err != nil {
		return err
	}
	if own := value(op, "parameters"); own != nil {
		own.Content = append(list.Content, own.Content...)
		return nil
	}
	appendPair(op, "parameters", &list)
	return nil
}

// block writes JSON's flow style as the base's block style; the encoder quotes what needs it.
func block(n *yaml.Node) {
	n.Style = 0
	for _, c := range n.Content {
		block(c)
	}
}

func mapping(n *yaml.Node, key string) *yaml.Node {
	if n == nil {
		return nil
	}
	if v := value(n, key); v != nil && v.Kind == yaml.MappingNode {
		return v
	}
	return nil
}

func value(n *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

func appendPair(n *yaml.Node, key string, v *yaml.Node) {
	n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, v)
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
