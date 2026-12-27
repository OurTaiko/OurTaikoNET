// Package operations serves routes declared as typed operations (github.com/danielgtaylor/huma),
// so that their part of contracts/openapi.yaml is generated from the code (internal/apispec)
// instead of written by hand.
//
// A part of the site (a song source, the site's own routes) makes one API on its mux with New
// and declares its routes on it with Register. A route registered so answers as the rest of
// the site does: JSON written as web.Respond writes it, and every problem as web.Problems
// answers it, {code, message, requestId} plus the part's extra fields, never huma's own
// problem format. Routes registered with HandleFunc and routes registered here live side by
// side on the same mux.
//
// How an operation is written, so that the document reads as one:
//
//   - Its answer is With(body), Answer[T]; T is named as the document names the schema, an
//     operation's own answer after its operationId and Response (getUploadRulesResponse). A
//     type of another package the document calls otherwise is given that name with Named.
//   - Fields are described with doc tags. A description with backquotes is written as a
//     double-quoted tag, its own quotes and backslashes escaped twice ("doc:\"`\\\"\\\"`\"").
//   - A problem is returned as a *web.Problem; the codes an operation answers are listed in
//     its Responses with Problem, never in Errors. Any other error is logged and answered 503.
//   - A list answers [] when empty, never null: a list is not described as nullable.
//   - A request body is read strictly (a field its type lacks is REQUEST_INVALID) but not
//     checked against its schema: the handler checks it and answers with its own codes, as the
//     routes written by hand do, and its schema describes those checks (maxLength, minimum…).
//     Parameters are checked against their schemas (QUERY_INVALID).
//   - A route anyone may call has Security Public; a paged list embeds Page.
//   - A struct of an input or answer embeds exported types only: huma does not see the fields
//     of an unexported one (Register refuses it).
//   - A pointer to a struct that may be null is tagged null:"true" (huma's nullable tag is for
//     scalars only); a json.RawMessage raw:"<JSON type>", values:"<type of its values>" when it
//     holds an object; schema:"<name>" names the document's schema for a field (tagged).
//   - A route that decides who may call it before what the body says takes its body as
//     Late[T] and reads it after the check.
//   - A parameter whose refusal has its own code (IDEMPOTENCY_KEY_INVALID) is checked by its
//     input's Resolve (huma.Resolver), which returns that *web.Problem: it answers instead of
//     QUERY_INVALID.
package operations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"ourtaiko.dev/net/internal/web"
)

// MaxBodyBytes is the largest JSON body a route takes unless it says otherwise, as
// web.Problems.Decode.
const MaxBodyBytes = 64 * 1024

// Config is what one part of the site's API needs.
type Config struct {
	// Extra are fields every problem this part answers carries (web.Problems.Extra).
	Extra map[string]any
}

var jsonFormat = huma.Format{
	Marshal:   web.EncodeJSON,
	Unmarshal: strictJSON,
}

// strictJSON reads a request body as web.Problems.Decode does: a field the type does not have
// is an error.
func strictJSON(data []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	// One JSON value, nothing after it.
	if _, err := d.Token(); err != io.EOF {
		return errors.New("more than one JSON value")
	}
	return nil
}

// New is the API of the routes a part of the site declares on mux. The routes' paths are
// written without /api, as the document writes them ("/charts/{id}"); they are served
// under /api/ like the part's other routes.
func New(mux *http.ServeMux, cfg Config) huma.API {
	c := huma.DefaultConfig("OurTaikoNet API", "2")
	// The document is generated and published from the repository (internal/apispec); the
	// site serves no copy, no documentation pages and no schemas of its own.
	c.OpenAPIPath, c.DocsPath, c.SchemasPath = "", "", ""
	// No $schema field in answers and no Link header (huma's schema link transformer).
	c.CreateHooks = nil
	c.Formats = map[string]huma.Format{"application/json": jsonFormat, "json": jsonFormat}
	c.Transformers = []huma.Transformer{cfg.transform}
	c.Components.Schemas = huma.NewMapRegistry("#/components/schemas/", schemaName)
	// What problems any route may answer is described once in the document
	// (components.schemas.Problem); an operation lists only its own codes (Problem), not
	// huma's catch-all.
	c.OnAddOperation = append(c.OnAddOperation, func(oapi *huma.OpenAPI, op *huma.Operation) {
		delete(op.Responses, "default")
		described(oapi.Components.Schemas)
		tagged(oapi.Components.Schemas)
	})
	api := humago.NewWithPrefix(mux, "/api", c)
	api.UseMiddleware(requireJSON(api), withRequest)
	return api
}

type requestKey struct{}

type exchange struct {
	r *http.Request
	w http.ResponseWriter
}

// withRequest keeps the request in the handler's context: a part's sign-in reads its cookies
// and headers as the part's other routes do (Request).
func withRequest(ctx huma.Context, next func(huma.Context)) {
	r, w := humago.Unwrap(ctx)
	next(huma.WithValue(ctx, requestKey{}, exchange{r, w}))
}

// Request is the request an operation's handler answers, for what reads it whole (a session's
// cookie and headers). What an operation takes from it is declared in its input.
func Request(ctx context.Context) *http.Request {
	return ctx.Value(requestKey{}).(exchange).r
}

// Header is the answer's headers, for those every answer of a route carries and the document
// does not describe (Access-Control-Allow-Origin, Cache-Control). A header the document
// describes is a field of the operation's output.
func Header(ctx context.Context) http.Header {
	return ctx.Value(requestKey{}).(exchange).w.Header()
}

// Register declares a route on api. Its body may be at most MaxBodyBytes unless op says
// otherwise. The problems it answers with are listed in op.Responses with Problem, not in
// op.Errors (huma's, which describes them in its own format).
func Register[I, O any](api huma.API, op huma.Operation, handler func(context.Context, *I) (*O, error)) {
	if len(op.Errors) > 0 {
		panic(op.OperationID + ": list problems in Responses with operations.Problem, not in Errors")
	}
	if t := hiddenEmbedding(reflect.TypeFor[I](), reflect.TypeFor[O]()); t != "" {
		panic(op.OperationID + ": " + t + " embeds an unexported struct, which huma leaves out of the document and the input; export it")
	}
	if op.MaxBodyBytes == 0 {
		op.MaxBodyBytes = MaxBodyBytes
	}
	// The handler checks its body itself and answers with its own codes; the schema says what
	// it checks. Parameters are checked by their schemas.
	op.SkipValidateBody = true
	huma.Register(api, op, handler)
}

// hiddenEmbedding is the first struct reachable from types that embeds an unexported struct
// type, "" when none does. encoding/json reads and writes the fields of such a struct as its
// embedder's own; huma does not see them. A type that describes itself (huma.SchemaProvider)
// is not looked into: huma does not read its fields.
func hiddenEmbedding(types ...reflect.Type) string {
	seen := map[reflect.Type]bool{}
	var walk func(reflect.Type) string
	walk = func(t reflect.Type) string {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array || t.Kind() == reflect.Map {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || seen[t] || describesItself(t) {
			return ""
		}
		seen[t] = true
		for i := range t.NumField() {
			f := t.Field(i)
			if f.Anonymous && !f.IsExported() && f.Tag.Get("json") != "-" {
				return t.String()
			}
			if f.IsExported() || f.Anonymous {
				if found := walk(f.Type); found != "" {
					return found
				}
			}
		}
		return ""
	}
	for _, t := range types {
		if found := walk(t); found != "" {
			return found
		}
	}
	return ""
}

// describesItself says whether t, or a pointer to it, gives its own schema.
func describesItself(t reflect.Type) bool {
	provider := reflect.TypeFor[huma.SchemaProvider]()
	return t.Implements(provider) || reflect.PointerTo(t).Implements(provider)
}

// Problem describes an answer of problems in an operation's Responses: description names
// their codes and when each is answered ("`ANNOUNCEMENT_NOT_FOUND`").
func Problem(description string) *huma.Response {
	return &huma.Response{
		Description: description,
		Content:     map[string]*huma.MediaType{"application/json": {Schema: &huma.Schema{Ref: "#/components/schemas/Problem"}}},
	}
}

// RetryAfter is an answer that says in its Retry-After header when to try again.
func RetryAfter(answer *huma.Response, seconds int) *huma.Response {
	answer.Headers = map[string]*huma.Header{"Retry-After": {
		Description: fmt.Sprintf("Seconds to wait before trying again (%d).", seconds),
		Schema:      &huma.Schema{Type: "integer"},
	}}
	return answer
}

// The security of a route, as the document names its schemes.
var (
	// Public: anyone, without a session.
	Public = []map[string][]string{}
	// Session: a website session.
	Session = []map[string][]string{{"session": {}}}
	// MaybeSession: anyone; a website session changes the answer.
	MaybeSession = []map[string][]string{{}, {"session": {}}}
	// GameToken: the game's token.
	GameToken = []map[string][]string{{"gameToken": {}}}
	// MaybeGameToken: anyone; the game's token changes the answer.
	MaybeGameToken = []map[string][]string{{}, {"gameToken": {}}}
)

// Unauthorized is the answer of a route that needs a session or token and has none.
var Unauthorized = &huma.Response{Ref: "#/components/responses/Unauthorized"}

// CSRF documents the X-CSRF-Token header of a route that writes with a website session
// (components.parameters.CsrfToken); the part checks it with the session, so a request
// without it is a 403, not a 400.
var CSRF = &huma.Param{Ref: "#/components/parameters/CsrfToken"}

// OK is the answer of a route that has nothing else to say: {"ok": true}.
type OK struct {
	OK bool `json:"ok" const:"true"`
}

// Done answers OK.
func Done() (*Answer[OK], error) { return With(OK{true}), nil }

// WithSession is op for a route that needs a website session: Security Session and its 401,
// and, for a route that writes (csrf), the CSRF header and its 403, unless op describes its 403
// itself (with CSRF_INVALID among its codes).
func WithSession(op huma.Operation, csrf bool) huma.Operation {
	op.Security = Session
	if op.Responses == nil {
		op.Responses = map[string]*huma.Response{}
	}
	op.Responses["401"] = Unauthorized
	if csrf {
		op.Parameters = append([]*huma.Param{CSRF}, op.Parameters...)
		if op.Responses["403"] == nil {
			op.Responses["403"] = Problem("`CSRF_INVALID` (the `X-CSRF-Token` header is missing or stale)")
		}
	}
	return op
}

// Answer is an operation's answer of a body alone.
type Answer[T any] struct{ Body T }

// With answers with body.
func With[T any](body T) *Answer[T] { return &Answer[T]{body} }

// Page is the ?page= of a route that answers a list one page at a time, embedded in its input
// as web.Problems.Page reads it.
type Page struct {
	Page int `query:"page" minimum:"1" maximum:"10000" default:"1" doc:"The page, from 1."`
}

var names sync.Map

// Named gives a type the name the document calls it by. A type is otherwise named after
// itself; this is for a type of a package whose name for it the document does not use
// (visits.Summary is the document's VisitSummary).
func Named(v any, name string) { names.Store(reflect.TypeOf(v), name) }

var descriptions sync.Map

// Describe gives the schema of a type its description: what the type's own comment would say
// to a reader of the document. A field's description is its doc tag.
func Describe(v any, description string) { descriptions.Store(reflect.TypeOf(v), description) }

// described gives the schemas of described types their descriptions.
func described(registry huma.Registry) {
	schemas := registry.Map()
	descriptions.Range(func(t, d any) bool {
		if s := schemas[schemaName(t.(reflect.Type), "")]; s != nil && s.Description == "" {
			s.Description = d.(string)
		}
		return true
	})
}

// tagged describes the fields huma cannot from their Go types alone:
//   - null:"true", a pointer to a struct: its object or null (huma's nullable tag is for
//     scalars only);
//   - raw:"<type>", a json.RawMessage holding a value of that JSON type (string, number…);
//   - values:"<type>", a json.RawMessage holding an object: an object of values of that type
//     (any: of any), such as the translations of a name kept as their JSON;
//   - schema:"<name>", a field (often a json.RawMessage) whose value the document describes as
//     the schema of that name, generated or in contracts/openapi.base.yaml (with null:"true",
//     or null); schema:"[]<name>", a list of them (with minItems and maxItems).
func tagged(registry huma.Registry) {
	for name, s := range registry.Map() {
		t := registry.TypeFromRef("#/components/schemas/" + name)
		if t == nil {
			continue
		}
		for json, tag := range fieldTags(t) {
			p := s.Properties[json]
			if p == nil {
				continue
			}
			if name := tag.Get("schema"); name != "" {
				if item, list := strings.CutPrefix(name, "[]"); list {
					p = &huma.Schema{Description: p.Description, Type: "array", Items: &huma.Schema{Ref: "#/components/schemas/" + item},
						MinItems: count(tag.Get("minItems")), MaxItems: count(tag.Get("maxItems"))}
				} else {
					p = &huma.Schema{Description: p.Description, Ref: "#/components/schemas/" + name}
				}
				s.Properties[json] = p
			}
			if tag.Get("null") == "true" && p.Ref != "" {
				// The field keeps its description; the object is either branch.
				s.Properties[json] = &huma.Schema{Description: p.Description,
					OneOf: []*huma.Schema{{Ref: p.Ref}, {Type: "null"}}}
			}
			if raw := tag.Get("raw"); raw != "" {
				p.Type = raw
			}
			switch values := tag.Get("values"); values {
			case "":
			case "any":
				p.Type, p.AdditionalProperties = "object", true
			default:
				p.Type, p.AdditionalProperties = "object", &huma.Schema{Type: values}
			}
		}
	}
}

// Ref is the schema of a type the document describes by hand, under that name in
// contracts/openapi.base.yaml, rather than from its Go fields: for its Schema method
// (huma.SchemaProvider), on a type whose JSON its fields do not tell, such as a body of
// json.RawMessage fields read one by one.
func Ref(name string) *huma.Schema { return &huma.Schema{Ref: "#/components/schemas/" + name} }

// count is a tag's whole number, nil when it has none.
func count(tag string) *int {
	n, err := strconv.Atoi(tag)
	if err != nil {
		return nil
	}
	return &n
}

// fieldTags is the tags of the fields of struct t (and of the structs it embeds) by their JSON
// names.
func fieldTags(t reflect.Type) map[string]reflect.StructTag {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	found := map[string]reflect.StructTag{}
	if t.Kind() != reflect.Struct {
		return found
	}
	for i := range t.NumField() {
		f := t.Field(i)
		if f.Anonymous && f.Tag.Get("json") == "" {
			maps.Copy(found, fieldTags(f.Type))
			continue
		}
		if name, _, _ := strings.Cut(f.Tag.Get("json"), ","); name != "" && name != "-" {
			found[name] = f.Tag
		}
	}
	return found
}

func schemaName(t reflect.Type, hint string) string {
	named := t
	for named.Kind() == reflect.Pointer {
		named = named.Elem()
	}
	if name, ok := names.Load(named); ok {
		return name.(string)
	}
	return huma.DefaultSchemaNamer(t, hint)
}

// transform gives every answer the headers web.Respond gives it, and a problem its request's
// ID and the part's extra fields.
func (cfg Config) transform(ctx huma.Context, _ string, v any) (any, error) {
	_, w := humago.Unwrap(ctx)
	if strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		w.Header().Set("Content-Type", web.ContentTypeJSON)
	}
	if p, ok := v.(*web.Problem); ok {
		answer := *p
		// The part's fields, and what the problem says besides (a problem's own win).
		answer.RequestID, answer.Extra = w.Header().Get("X-Request-ID"), maps.Clone(cfg.Extra)
		if len(p.Extra) > 0 {
			if answer.Extra == nil {
				answer.Extra = map[string]any{}
			}
			maps.Copy(answer.Extra, p.Extra)
		}
		return &answer, nil
	}
	return v, nil
}

// requireJSON refuses a body that is not sent as JSON, as web.Problems.Decode does; huma
// would read a body without a Content-Type as JSON.
func requireJSON(api huma.API) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		if ctx.Operation().RequestBody != nil && !strings.HasPrefix(ctx.Header("Content-Type"), "application/json") {
			huma.WriteErr(api, ctx, http.StatusUnsupportedMediaType, "")
			return
		}
		next(ctx)
	}
}

func init() {
	// huma describes the error type for the responses it adds by itself (New removes them);
	// that description is not the document's Problem, written by hand, which an operation's
	// problems refer to (Problem).
	Named(web.Problem{}, "UnusedHumaProblem")
	Named(OK{}, "Ok")
	// A list is answered [] when empty, never null (an answer's nil slice is a bug the
	// backend's tests find: apidoc compares answers with the document).
	huma.DefaultArrayNullable = false
	huma.NewError = problem
	huma.NewErrorWithContext = func(ctx huma.Context, status int, msg string, errs ...error) huma.StatusError {
		p := problem(status, msg, errs...)
		if p.GetStatus() == http.StatusServiceUnavailable && ctx != nil {
			// What web.Problems.Internal logs: the reason stays on the server.
			_, w := humago.Unwrap(ctx)
			log.Printf("request=%s error=%v", w.Header().Get("X-Request-ID"), errors.Join(append([]error{errors.New(msg)}, errs...)...))
		}
		return p
	}
}

// problem is what huma answers with when it refuses a request itself, given as web.Problems
// gives it for the same reason.
func problem(status int, msg string, errs ...error) huma.StatusError {
	// An input's own check (a huma.Resolver) answers with its own problem.
	for _, err := range errs {
		var own *web.Problem
		if errors.As(err, &own) {
			return own
		}
	}
	switch status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		if inBody(errs) {
			return web.NewProblem(http.StatusBadRequest, "REQUEST_INVALID", "请求格式不正确")
		}
		if name := parameter(errs); name != "" {
			return web.NewProblem(http.StatusBadRequest, "QUERY_INVALID", "参数 "+name+" 不正确")
		}
		return web.NewProblem(http.StatusBadRequest, "QUERY_INVALID", "请求参数不正确")
	case http.StatusRequestEntityTooLarge:
		return web.NewProblem(status, "REQUEST_TOO_LARGE", "请求内容过大")
	case http.StatusUnsupportedMediaType:
		return web.NewProblem(status, "CONTENT_TYPE_INVALID", "请使用 JSON 请求")
	case http.StatusNotAcceptable:
		return web.NewProblem(status, "NOT_ACCEPTABLE", "只提供 JSON 回答")
	case http.StatusRequestTimeout:
		return web.NewProblem(status, "REQUEST_TIMEOUT", "请求超时，请重试")
	case http.StatusInternalServerError:
		// A handler's own error that is not a web.Problem, or a body that could not be read.
		return web.NewProblem(http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "服务暂时不可用，请稍后重试")
	}
	// Not one huma answers by itself; a handler returns a web.Problem instead.
	return web.NewProblem(status, strings.ToUpper(strings.ReplaceAll(http.StatusText(status), " ", "_")), msg)
}

// inBody says whether a refused request's errors are its body's, or the body could not be
// read at all (no errors with a place).
func inBody(errs []error) bool {
	for _, err := range errs {
		var detail huma.ErrorDetailer
		if errors.As(err, &detail) {
			if location := detail.ErrorDetail().Location; location != "" && !strings.HasPrefix(location, "body") {
				return false
			}
		}
	}
	return true
}

// parameter is the name of the first parameter a refused request's errors are about
// ("query.pageSize" is pageSize), or "".
func parameter(errs []error) string {
	for _, err := range errs {
		var detail huma.ErrorDetailer
		if errors.As(err, &detail) {
			if _, name, ok := strings.Cut(detail.ErrorDetail().Location, "."); ok {
				return name
			}
		}
	}
	return ""
}

// Late is a request body read only when its handler asks for it, with Read. A route whose
// answer to a caller who may not make the request must not depend on what the body says (a
// stranger's edit is FORBIDDEN even when its body names a field the edit lacks) takes its body
// as Late[T], checks who is asking, then reads it. The body must still be JSON; the document
// describes it as T.
type Late[T any] struct{ raw json.RawMessage }

// UnmarshalJSON keeps the body for Read.
func (l *Late[T]) UnmarshalJSON(data []byte) error {
	l.raw = append(json.RawMessage(nil), data...)
	return nil
}

// Schema describes the body as T, or as T describes itself.
func (Late[T]) Schema(r huma.Registry) *huma.Schema {
	return r.Schema(reflect.TypeFor[T](), true, "")
}

// Read reads the body strictly into a T: a field T lacks is REQUEST_INVALID.
func (l Late[T]) Read() (T, error) {
	var v T
	if strictJSON(l.raw, &v) != nil {
		return v, web.NewProblem(http.StatusBadRequest, "REQUEST_INVALID", "请求格式不正确")
	}
	return v, nil
}
