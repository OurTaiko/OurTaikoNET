// Package apidoc keeps contracts/openapi.yaml, the description of version 2 of the API, true
// to the code. It is only used by tests:
//
//   - its own test compares the routes of the document's hand-written part
//     (contracts/openapi.base.yaml) with the routes the code registers with HandleFunc, so a
//     route added, removed or renamed in one is added, removed or renamed in the other; the
//     routes declared as typed operations are described from their declarations
//     (internal/apispec);
//   - Source, Site and Whole wrap a handler under test and compare every answer it gives with
//     what the document says that route answers: the status, and for a JSON body its fields,
//     their types and enums. A field the code answers and the document does not have is a
//     failure too, which JSON Schema alone would let pass.
//
// What is not compared: requests (parameters and bodies), headers, and limits such as lengths
// and patterns. A typed operation checks its own requests against its declaration.
package apidoc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// File is the document, wherever the test runs from.
func File() string {
	_, here, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(here), "..", "..", "contracts", "openapi.yaml")
}

type route struct {
	template string
	match    *regexp.Regexp
	item     *openapi3.PathItem
	params   int
}

var load = sync.OnceValues(func() (*document, error) {
	doc, err := openapi3.NewLoader().LoadFromFile(File())
	if err != nil {
		return nil, err
	}
	d := &document{doc: doc}
	for template, item := range doc.Paths.Map() {
		parts := strings.Split(template, "/")
		params := 0
		for i, part := range parts {
			if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
				parts[i], params = `[^/]+`, params+1
			} else {
				parts[i] = regexp.QuoteMeta(part)
			}
		}
		d.routes = append(d.routes, route{template, regexp.MustCompile("^" + strings.Join(parts, "/") + "$"), item, params})
	}
	// /playlists/system before /playlists/{id}.
	sort.Slice(d.routes, func(i, j int) bool {
		if d.routes[i].params != d.routes[j].params {
			return d.routes[i].params < d.routes[j].params
		}
		return d.routes[i].template < d.routes[j].template
	})
	if ref := doc.Components.Schemas["Problem"]; ref != nil {
		d.problem = ref.Value
	}
	return d, nil
})

type document struct {
	doc     *openapi3.T
	routes  []route
	problem *openapi3.Schema
}

// Document is the parsed document, for the package's own test.
func Document(tb testing.TB) *openapi3.T {
	tb.Helper()
	d, err := load()
	if err != nil {
		tb.Fatalf("%s: %v", File(), err)
	}
	return d.doc
}

// Source checks the answers of a song source's handler (internal/songs/httpapi), whose
// /api/charts is the document's /sources/{source}/charts.
func Source(tb testing.TB, h http.Handler) http.Handler {
	return checked(tb, h, func(path string) (string, bool) {
		rest, ok := strings.CutPrefix(path, "/api/")
		return "/sources/source/" + rest, ok
	})
}

// Site checks the answers of a handler of the site's own routes (internal/profile/httpapi and
// the like), whose /api/users is the document's /users.
func Site(tb testing.TB, h http.Handler) http.Handler {
	return checked(tb, h, func(path string) (string, bool) {
		rest, ok := strings.CutPrefix(path, "/api/")
		return "/" + rest, ok
	})
}

// Whole checks the answers of the whole program's handler under /api/v2/; what it answers
// elsewhere (version 1, pages, health checks) is not the document's.
func Whole(tb testing.TB, h http.Handler) http.Handler {
	return checked(tb, h, func(path string) (string, bool) {
		rest, ok := strings.CutPrefix(path, "/api/v2/")
		return "/" + rest, ok
	})
}

// recorder keeps what a handler answered while passing it on.
type recorder struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Write(p []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	// A body past this is a file, not an answer to compare.
	if r.body.Len() < 16<<20 {
		r.body.Write(p)
	}
	return r.ResponseWriter.Write(p)
}

func (r *recorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func checked(tb testing.TB, h http.Handler, documented func(path string) (string, bool)) http.Handler {
	tb.Helper()
	d, err := load()
	if err != nil {
		tb.Fatalf("%s: %v", File(), err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, ok := documented(r.URL.Path)
		op, template := (*openapi3.Operation)(nil), ""
		if ok {
			op, template = d.operation(r.Method, path)
		}
		if op == nil {
			h.ServeHTTP(w, r)
			return
		}
		rec := &recorder{ResponseWriter: w}
		h.ServeHTTP(rec, r)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		for _, problem := range d.compare(op, rec.status, w.Header(), rec.body.Bytes()) {
			tb.Errorf("%s %s answered %d, which is not what %s says of %s %s (%s): %s",
				r.Method, r.URL.RequestURI(), rec.status, filepath.Base(File()), r.Method, template, op.OperationID, problem)
		}
	})
}

// operation is the document's operation for a request, and its path as the document writes it.
func (d *document) operation(method, path string) (*openapi3.Operation, string) {
	for _, route := range d.routes {
		if route.match.MatchString(path) {
			return route.item.GetOperation(method), route.template
		}
	}
	return nil, ""
}

// compare says how an answer differs from the document's.
func (d *document) compare(op *openapi3.Operation, status int, header http.Header, body []byte) []string {
	var schema *openapi3.Schema
	listed := op.Responses.Status(status)
	switch {
	case listed != nil && listed.Value != nil:
		if media := listed.Value.Content.Get("application/json"); media != nil && media.Schema != nil {
			schema = media.Schema.Value
		}
	case status >= 400:
		// The errors any route may answer are described once, not on each operation.
		schema = d.problem
	default:
		return []string{"the document does not list this status"}
	}
	json := strings.HasPrefix(header.Get("Content-Type"), "application/json")
	if schema == nil || !json || header.Get("Content-Encoding") != "" || len(bytes.TrimSpace(body)) == 0 {
		if schema != nil && !json && len(body) > 0 && status < 400 {
			return []string{"the document says the answer is JSON; it is " + strconv.Quote(header.Get("Content-Type"))}
		}
		return nil
	}
	value, err := decode(body)
	if err != nil {
		return []string{"the body is not JSON: " + err.Error()}
	}
	seen := map[string]bool{}
	var out []string
	for _, problem := range differences(value, schema, "$") {
		if !seen[problem] {
			seen[problem] = true
			out = append(out, problem)
		}
	}
	if len(out) > 12 {
		out = append(out[:12], fmt.Sprintf("… and %d more", len(out)-12))
	}
	return out
}

func decode(body []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	err := dec.Decode(&v)
	return v, err
}

func kind(v any) string {
	switch n := v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string"
	case json.Number:
		if strings.ContainsAny(n.String(), ".eE") {
			return "number"
		}
		return "integer"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return fmt.Sprintf("%T", v)
}

// flat is a schema with its allOf parts folded in: an object the document builds from several
// has the fields of them all.
func flat(s *openapi3.Schema) *openapi3.Schema {
	if len(s.AllOf) == 0 {
		return s
	}
	merged := *s
	merged.AllOf = nil
	merged.Properties = openapi3.Schemas{}
	merged.Required = nil
	for _, part := range append(openapi3.SchemaRefs{{Value: &openapi3.Schema{Type: s.Type, Properties: s.Properties, Required: s.Required, AdditionalProperties: s.AdditionalProperties}}}, s.AllOf...) {
		if part.Value == nil {
			continue
		}
		p := flat(part.Value)
		for name, property := range p.Properties {
			merged.Properties[name] = property
		}
		merged.Required = append(merged.Required, p.Required...)
		if merged.Type == nil {
			merged.Type = p.Type
		}
		if p.AdditionalProperties.Has != nil || p.AdditionalProperties.Schema != nil {
			merged.AdditionalProperties = p.AdditionalProperties
		}
	}
	return &merged
}

// differences compares a decoded JSON value with a schema: types, enums, required fields, and
// fields the schema does not have (unless it says it takes any).
func differences(v any, s *openapi3.Schema, at string) []string {
	if s == nil {
		return nil
	}
	s = flat(s)
	if alternatives := append(append(openapi3.SchemaRefs{}, s.OneOf...), s.AnyOf...); len(alternatives) > 0 {
		var best []string
		for i, alternative := range alternatives {
			found := differences(v, alternative.Value, at)
			if i == 0 || len(found) < len(best) {
				best = found
			}
		}
		return best
	}
	is := kind(v)
	if s.Type != nil && len(s.Type.Slice()) > 0 {
		ok := s.Type.Includes(is) || (is == "integer" && s.Type.Includes("number")) || (is == "null" && s.Nullable)
		if !ok {
			return []string{fmt.Sprintf("%s is %s, the document says %s", at, is, strings.Join(s.Type.Slice(), " or "))}
		}
	}
	var out []string
	if len(s.Enum) > 0 && is != "null" {
		in := false
		for _, allowed := range s.Enum {
			if fmt.Sprint(allowed) == fmt.Sprint(v) {
				in = true
			}
		}
		if !in {
			out = append(out, fmt.Sprintf("%s is %v, not one of the document's %v", at, v, s.Enum))
		}
	}
	switch value := v.(type) {
	case []any:
		if s.Items != nil {
			for _, item := range value {
				out = append(out, differences(item, s.Items.Value, at+"[]")...)
			}
		}
	case map[string]any:
		for _, name := range s.Required {
			if _, ok := value[name]; !ok {
				out = append(out, fmt.Sprintf("%s.%s is required by the document and missing", at, name))
			}
		}
		names := make([]string, 0, len(value))
		for name := range value {
			names = append(names, name)
		}
		sort.Strings(names)
		open := s.AdditionalProperties.Has != nil && *s.AdditionalProperties.Has
		for _, name := range names {
			switch property := s.Properties[name]; {
			case property != nil:
				out = append(out, differences(value[name], property.Value, at+"."+name)...)
			case s.AdditionalProperties.Schema != nil:
				out = append(out, differences(value[name], s.AdditionalProperties.Schema.Value, at+".*")...)
			case !open && len(s.Properties) > 0:
				out = append(out, fmt.Sprintf("%s.%s is not in the document", at, name))
			}
		}
	}
	return out
}

// Valid says whether the document is well formed OpenAPI.
func Valid(doc *openapi3.T) error { return doc.Validate(context.Background()) }
