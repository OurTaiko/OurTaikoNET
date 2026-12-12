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
//   - A route anyone may call has Security Public; a paged list embeds Page.
package operations

import (
	"context"
	"errors"
	"log"
	"net/http"
	"reflect"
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
	Unmarshal: huma.DefaultJSONFormat.Unmarshal,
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
	c.OnAddOperation = append(c.OnAddOperation, func(_ *huma.OpenAPI, op *huma.Operation) {
		delete(op.Responses, "default")
	})
	api := humago.NewWithPrefix(mux, "/api", c)
	api.UseMiddleware(requireJSON(api))
	return api
}

// Register declares a route on api. Its body may be at most MaxBodyBytes unless op says
// otherwise. The problems it answers with are listed in op.Responses with Problem, not in
// op.Errors (huma's, which describes them in its own format).
func Register[I, O any](api huma.API, op huma.Operation, handler func(context.Context, *I) (*O, error)) {
	if len(op.Errors) > 0 {
		panic(op.OperationID + ": list problems in Responses with operations.Problem, not in Errors")
	}
	if op.MaxBodyBytes == 0 {
		op.MaxBodyBytes = MaxBodyBytes
	}
	huma.Register(api, op, handler)
}

// Problem describes an answer of problems in an operation's Responses: description names
// their codes and when each is answered ("`ANNOUNCEMENT_NOT_FOUND`").
func Problem(description string) *huma.Response {
	return &huma.Response{
		Description: description,
		Content:     map[string]*huma.MediaType{"application/json": {Schema: &huma.Schema{Ref: "#/components/schemas/Problem"}}},
	}
}

// Public is the security of a route anyone may call without a session.
var Public = []map[string][]string{}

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

func schemaName(t reflect.Type, hint string) string {
	if name, ok := names.Load(t); ok {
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
		answer.RequestID, answer.Extra = w.Header().Get("X-Request-ID"), cfg.Extra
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
