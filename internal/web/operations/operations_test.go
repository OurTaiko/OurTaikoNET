package operations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"ourtaiko.dev/net/internal/web"
)

type item struct {
	Name  string   `json:"name"`
	Tags  []string `json:"tags"`
	Score int      `json:"score"`
}

type itemInput struct {
	Page int `query:"page" minimum:"1" maximum:"10000" default:"1"`
	Body item
}

// served is a part with a few routes, served as a part of the site serves them: every
// answer has an X-Request-ID before the mux sees the request.
func served(t *testing.T) http.Handler {
	t.Helper()
	mux := http.NewServeMux()
	api := New(mux, Config{Extra: map[string]any{"validationVersion": "tja-test"}})
	Register(api, huma.Operation{OperationID: "getItem", Method: http.MethodGet, Path: "/items/{name}"},
		func(_ context.Context, in *struct {
			Name string `path:"name"`
		}) (*struct{ Body item }, error) {
			switch in.Name {
			case "missing":
				return nil, web.NewProblem(http.StatusNotFound, "ITEM_NOT_FOUND", "没有这个")
			case "broken":
				return nil, errors.New("database is down")
			}
			return &struct{ Body item }{item{Name: in.Name, Tags: []string{"<b>"}, Score: 1}}, nil
		})
	Register(api, huma.Operation{OperationID: "putItem", Method: http.MethodPut, Path: "/items"},
		func(_ context.Context, in *itemInput) (*struct{ Body item }, error) {
			return &struct{ Body item }{in.Body}, nil
		})
	// A route registered the old way lives beside them.
	mux.HandleFunc("GET /api/plain", func(w http.ResponseWriter, r *http.Request) {
		web.Problems{}.Problem(w, http.StatusTeapot, "PLAIN", "旧路由")
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-ID", "req-1")
		mux.ServeHTTP(w, r)
	})
}

func do(h http.Handler, method, target, contentType, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// An answer is written byte for byte as web.Respond writes it.
func TestAnswersAsRespond(t *testing.T) {
	w := do(served(t), "GET", "/api/items/a", "", "")
	want := httptest.NewRecorder()
	web.Respond(want, 200, item{Name: "a", Tags: []string{"<b>"}, Score: 1})
	if w.Code != 200 || w.Body.String() != want.Body.String() {
		t.Fatalf("got %d %q, want 200 %q", w.Code, w.Body, want.Body)
	}
	if got := w.Header().Get("Content-Type"); got != web.ContentTypeJSON {
		t.Fatalf("Content-Type %q", got)
	}
	if w.Header().Get("Link") != "" || strings.Contains(w.Body.String(), "$schema") {
		t.Fatalf("huma's schema links are in the answer: %v %s", w.Header(), w.Body)
	}
}

// Every problem, the handler's own and huma's, is answered as web.Problems answers it.
func TestProblemsAsProblems(t *testing.T) {
	h := served(t)
	big := `{"name":"` + strings.Repeat("x", MaxBodyBytes) + `","tags":[],"score":1}`
	for _, c := range []struct {
		name, method, target, contentType, body string
		status                                  int
		code                                    string
	}{
		{"handler's problem", "GET", "/api/items/missing", "", "", 404, "ITEM_NOT_FOUND"},
		{"handler's error", "GET", "/api/items/broken", "", "", 503, "SERVICE_UNAVAILABLE"},
		{"not JSON", "PUT", "/api/items", "text/plain", `{}`, 415, "CONTENT_TYPE_INVALID"},
		{"no Content-Type", "PUT", "/api/items", "", `{"name":"a","tags":[],"score":1}`, 415, "CONTENT_TYPE_INVALID"},
		{"malformed body", "PUT", "/api/items", "application/json", `{`, 400, "REQUEST_INVALID"},
		{"unknown field", "PUT", "/api/items", "application/json", `{"name":"a","tags":[],"score":1,"x":1}`, 400, "REQUEST_INVALID"},
		{"wrong type", "PUT", "/api/items", "application/json", `{"name":"a","tags":[],"score":"1"}`, 400, "REQUEST_INVALID"},
		{"no body", "PUT", "/api/items", "application/json", ``, 400, "REQUEST_INVALID"},
		{"bad query", "PUT", "/api/items?page=0", "application/json", `{"name":"a","tags":[],"score":1}`, 400, "QUERY_INVALID"},
		{"not a number", "PUT", "/api/items?page=x", "application/json", `{"name":"a","tags":[],"score":1}`, 400, "QUERY_INVALID"},
		{"too large", "PUT", "/api/items", "application/json", big, 413, "REQUEST_TOO_LARGE"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := do(h, c.method, c.target, c.contentType, c.body)
			if w.Code != c.status {
				t.Fatalf("status %d, want %d: %s", w.Code, c.status, w.Body)
			}
			if got := w.Header().Get("Content-Type"); got != web.ContentTypeJSON {
				t.Fatalf("Content-Type %q", got)
			}
			// The body web.Problems would write for the same problem, the part's extra field
			// included.
			want := httptest.NewRecorder()
			want.Header().Set("X-Request-ID", "req-1")
			web.Problems{Extra: map[string]any{"validationVersion": "tja-test"}}.Problem(want, c.status, c.code, message(t, w.Body.Bytes()))
			if w.Body.String() != want.Body.String() {
				t.Fatalf("got %s, want %s", w.Body, want.Body)
			}
		})
	}
	if w := do(h, "PUT", "/api/items", "application/json", `{"name":"a","tags":[],"score":1}`); w.Code != 200 {
		t.Fatalf("a good request: %d %s", w.Code, w.Body)
	}
	// The schema describes the body; the handler checks it, so a field left out reaches it.
	if w := do(h, "PUT", "/api/items", "application/json", `{"name":"a"}`); w.Code != 200 || w.Body.String() != `{"name":"a","tags":null,"score":0}`+"\n" {
		t.Fatalf("a body the handler checks: %d %s", w.Code, w.Body)
	}
	if w := do(h, "PUT", "/api/items?page=0", "application/json", `{"name":"a","tags":[],"score":1}`); message(t, w.Body.Bytes()) != "参数 page 不正确" {
		t.Fatalf("the message does not name the parameter: %s", w.Body)
	}
	if w := do(h, "GET", "/api/plain", "", ""); w.Code != http.StatusTeapot || !bytes.Contains(w.Body.Bytes(), []byte(`"PLAIN"`)) {
		t.Fatalf("the route registered with HandleFunc: %d %s", w.Code, w.Body)
	}
}

func message(t *testing.T, body []byte) string {
	t.Helper()
	p, err := decodeProblem(body)
	if err != nil {
		t.Fatalf("%s: %v", body, err)
	}
	if p["message"] == "" {
		t.Fatalf("no message: %s", body)
	}
	return p["message"]
}

// An operation lists only the problems it names, with the document's Problem schema; huma's
// catch-all is not described, and huma's Errors are refused.
func TestProblemsInOperations(t *testing.T) {
	mux := http.NewServeMux()
	api := New(mux, Config{})
	Register(api, huma.Operation{OperationID: "putItem", Method: http.MethodPut, Path: "/items",
		Responses: map[string]*huma.Response{"404": Problem("`ITEM_NOT_FOUND`")}},
		func(_ context.Context, in *itemInput) (*struct{ Body item }, error) { return nil, nil })
	op := api.OpenAPI().Paths["/items"].Put
	if len(op.Responses) != 2 || op.Responses["200"] == nil || op.Responses["404"].Content["application/json"].Schema.Ref != "#/components/schemas/Problem" {
		t.Errorf("responses: %v", op.Responses)
	}
	if s := api.OpenAPI().Components.Schemas.Map()["Item"]; s == nil || s.Properties["tags"].Nullable {
		t.Errorf("a list is described as possibly null: %+v", s)
	}
	defer func() {
		if recover() == nil {
			t.Error("Errors was accepted")
		}
	}()
	Register(api, huma.Operation{OperationID: "getItems", Method: http.MethodGet, Path: "/items", Errors: []int{404}},
		func(_ context.Context, in *struct{}) (*struct{ Body item }, error) { return nil, nil })
}

type renamed struct {
	N int `json:"n"`
}

// A type of another package may carry the document's name for it.
func TestNamed(t *testing.T) {
	Named(renamed{}, "TheDocumentsName")
	api := New(http.NewServeMux(), Config{})
	Register(api, huma.Operation{OperationID: "getRenamed", Method: http.MethodGet, Path: "/renamed"},
		func(context.Context, *struct{}) (*struct{ Body renamed }, error) { return nil, nil })
	if api.OpenAPI().Components.Schemas.Map()["TheDocumentsName"] == nil {
		t.Fatalf("%v", api.OpenAPI().Components.Schemas.Map())
	}
}

func decodeProblem(body []byte) (map[string]string, error) {
	var p map[string]string
	err := json.Unmarshal(body, &p)
	return p, err
}

type taggedPart struct {
	N int `json:"n"`
}

type taggedOwner struct {
	Part   *taggedPart     `json:"part" null:"true" doc:"The part, or null."`
	Names  json.RawMessage `json:"names" values:"string"`
	Plain  *taggedPart     `json:"plain"`
	Kept   json.RawMessage `json:"kept" schema:"KeptThing" null:"true" doc:"As kept."`
	Many   json.RawMessage `json:"many" schema:"[]KeptThing" minItems:"1" maxItems:"4"`
	Hidden string          `json:"-"`
}

func TestTaggedFields(t *testing.T) {
	Describe(taggedOwner{}, "An owner.")
	api := New(http.NewServeMux(), Config{})
	Register(api, huma.Operation{OperationID: "getTagged", Method: http.MethodGet, Path: "/tagged"},
		func(context.Context, *struct{}) (*Answer[taggedOwner], error) { return nil, nil })
	s := api.OpenAPI().Components.Schemas.Map()["TaggedOwner"]
	if s == nil || s.Description != "An owner." {
		t.Fatalf("%+v", s)
	}
	part := s.Properties["part"]
	if part.Description != "The part, or null." || len(part.OneOf) != 2 || part.OneOf[0].Ref != "#/components/schemas/TaggedPart" || part.OneOf[1].Type != "null" {
		t.Fatalf("part: %+v", part)
	}
	if names := s.Properties["names"]; names.Type != "object" || names.AdditionalProperties.(*huma.Schema).Type != "string" {
		t.Fatalf("names: %+v", names)
	}
	if plain := s.Properties["plain"]; plain.Ref == "" || plain.OneOf != nil {
		t.Fatalf("plain: %+v", plain)
	}
	if kept := s.Properties["kept"]; kept.Description != "As kept." || len(kept.OneOf) != 2 || kept.OneOf[0].Ref != "#/components/schemas/KeptThing" || kept.OneOf[1].Type != "null" {
		t.Fatalf("kept: %+v", kept)
	}
	if many := s.Properties["many"]; many.Type != "array" || many.Items.Ref != "#/components/schemas/KeptThing" || *many.MinItems != 1 || *many.MaxItems != 4 {
		t.Fatalf("many: %+v", many)
	}
}

type hiddenPart struct {
	N int `json:"n"`
}

type hidingAnswer struct {
	hiddenPart
	M int `json:"m"`
}

// A struct that embeds an unexported one is refused: huma would leave its fields out.
func TestHiddenEmbeddingRefused(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("registered")
		}
	}()
	Register(New(http.NewServeMux(), Config{}), huma.Operation{OperationID: "getHiding", Method: http.MethodGet, Path: "/hiding"},
		func(context.Context, *struct{}) (*Answer[[]hidingAnswer], error) { return nil, nil })
}

// A Late body is read only when the handler asks: a handler may refuse the caller before a
// body with a field its type lacks is refused, and the document still describes the type.
func TestLateBody(t *testing.T) {
	mux := http.NewServeMux()
	api := New(mux, Config{})
	Register(api, huma.Operation{OperationID: "patchItem", Method: http.MethodPatch, Path: "/items/{name}"},
		func(_ context.Context, in *struct {
			Name string `path:"name"`
			Body Late[item]
		}) (*struct{ Body item }, error) {
			if in.Name == "theirs" {
				return nil, web.NewProblem(http.StatusForbidden, "FORBIDDEN", "不是你的")
			}
			v, err := in.Body.Read()
			if err != nil {
				return nil, err
			}
			return &struct{ Body item }{v}, nil
		})
	for _, c := range []struct {
		name, body string
		status     int
		code       string
	}{
		{"theirs", `{"name":"x","isAdmin":true}`, 403, "FORBIDDEN"},
		{"mine", `{"name":"x","isAdmin":true}`, 400, "REQUEST_INVALID"},
		{"theirs", `{"name":`, 400, "REQUEST_INVALID"},
		{"mine", `{"name":"x","tags":[],"score":2}`, 200, ""},
	} {
		w := do(mux, http.MethodPatch, "/api/items/"+c.name, "application/json", c.body)
		p, _ := decodeProblem(w.Body.Bytes())
		if w.Code != c.status || (c.code != "" && p["code"] != c.code) {
			t.Errorf("%s %s: %d %s", c.name, c.body, w.Code, w.Body)
		}
	}
	body := api.OpenAPI().Paths["/items/{name}"].Patch.RequestBody.Content["application/json"].Schema
	if body.Ref != "#/components/schemas/Item" {
		t.Errorf("body described as %+v", body)
	}
}

type keyedInput struct {
	Key  string `header:"Idempotency-Key" pattern:"^[a-z]{4}$"`
	Body item
}

func (in *keyedInput) Resolve(huma.Context) []error {
	if in.Key != "" && len(in.Key) != 4 {
		return []error{web.NewProblem(http.StatusBadRequest, "IDEMPOTENCY_KEY_INVALID", "需要 Idempotency-Key")}
	}
	return nil
}

// An input's own check answers with its own problem, not huma's QUERY_INVALID; a body is one
// JSON value.
func TestOwnProblemsAndOneValue(t *testing.T) {
	mux := http.NewServeMux()
	api := New(mux, Config{})
	Register(api, huma.Operation{OperationID: "postKeyed", Method: http.MethodPost, Path: "/keyed"},
		func(_ context.Context, in *keyedInput) (*struct{ Body item }, error) {
			return &struct{ Body item }{in.Body}, nil
		})
	for _, c := range []struct {
		key, body string
		status    int
		code      string
	}{
		{"toolong", `{"name":"x","tags":[],"score":1}`, 400, "IDEMPOTENCY_KEY_INVALID"},
		{"abcd", `{"name":"x","tags":[],"score":1} {}`, 400, "REQUEST_INVALID"},
		{"abcd", `{"name":"x","tags":[],"score":1}`, 200, ""},
	} {
		r := httptest.NewRequest(http.MethodPost, "/api/keyed", strings.NewReader(c.body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", c.key)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		p, _ := decodeProblem(w.Body.Bytes())
		if w.Code != c.status || (c.code != "" && p["code"] != c.code) {
			t.Errorf("%s %s: %d %s", c.key, c.body, w.Code, w.Body)
		}
	}
}
