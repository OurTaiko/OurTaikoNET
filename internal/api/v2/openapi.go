package apiv2

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
	"ourtaiko.dev/net/contracts"
)

// The document is served as released with this server: anyone may read it (the documentation
// site builds its pages from it), from any page (CORS), and a client that has it asks again
// with If-None-Match.
const (
	openAPIJSON = "/api/v2/openapi.json"
	openAPIYAML = "/api/v2/openapi.yaml"
)

// document is the document in a format, with its ETag.
type document struct {
	body []byte
	etag string
}

var documents = sync.OnceValues(func() (map[string]document, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(contracts.OpenAPI, &root); err != nil {
		return nil, err
	}
	var asJSON bytes.Buffer
	if err := writeJSON(&asJSON, &root); err != nil {
		return nil, err
	}
	tag := func(b []byte) string {
		sum := sha256.Sum256(b)
		return `"` + hex.EncodeToString(sum[:16]) + `"`
	}
	return map[string]document{
		openAPIJSON: {asJSON.Bytes(), tag(asJSON.Bytes())},
		openAPIYAML: {contracts.OpenAPI, tag(contracts.OpenAPI)},
	}, nil
})

// writeJSON writes a YAML node as JSON, its mappings' keys in the order the document has them:
// a reader that lists the paths lists them as the document does.
func writeJSON(out *bytes.Buffer, n *yaml.Node) error {
	switch n.Kind {
	case yaml.DocumentNode:
		return writeJSON(out, n.Content[0])
	case yaml.AliasNode:
		return writeJSON(out, n.Alias)
	case yaml.MappingNode:
		out.WriteByte('{')
		for i := 0; i+1 < len(n.Content); i += 2 {
			if i > 0 {
				out.WriteByte(',')
			}
			key, _ := json.Marshal(n.Content[i].Value)
			out.Write(key)
			out.WriteByte(':')
			if err := writeJSON(out, n.Content[i+1]); err != nil {
				return err
			}
		}
		out.WriteByte('}')
	case yaml.SequenceNode:
		out.WriteByte('[')
		for i, e := range n.Content {
			if i > 0 {
				out.WriteByte(',')
			}
			if err := writeJSON(out, e); err != nil {
				return err
			}
		}
		out.WriteByte(']')
	case yaml.ScalarNode:
		// A date is text in JSON, as the document's readers take it (YAML 1.2 has no dates).
		var v any = n.Value
		if n.Tag != "!!timestamp" {
			if err := n.Decode(&v); err != nil {
				return err
			}
		}
		text, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("line %d: %w", n.Line, err)
		}
		out.Write(text)
	}
	return nil
}

// serveOpenAPI serves the document at path (openAPIJSON or openAPIYAML).
func serveOpenAPI(w http.ResponseWriter, r *http.Request, path string) {
	docs, err := documents()
	if err != nil {
		http.Error(w, "the API document cannot be read", http.StatusInternalServerError)
		return
	}
	doc := docs[path]
	if path == openAPIJSON {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
	// It changes with a release: a short while, then asked again with its ETag.
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("ETag", doc.etag)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(doc.body))
}
