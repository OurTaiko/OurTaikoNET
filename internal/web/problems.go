package web

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
)

// Problems is how a part of the site answers a request it cannot serve: a code for programs,
// a message for people and the request's ID (the X-Request-ID the part set on the response).
// Extra are fields a part adds to every such answer.
type Problems struct {
	Extra map[string]any
}

// Problem answers with the given status, code and message.
func (p Problems) Problem(w http.ResponseWriter, status int, code, message string) {
	Respond(w, status, Problem{Code: code, Message: message, RequestID: w.Header().Get("X-Request-ID"), Extra: p.Extra}.fields())
}

// Problem is the same answer as a value: what a route registered through package operations
// returns as its error. RequestID and Extra are filled in as it is written.
type Problem struct {
	Status        int
	Code, Message string
	RequestID     string
	Extra         map[string]any
}

// NewProblem is a problem answered with status.
func NewProblem(status int, code, message string) *Problem {
	return &Problem{Status: status, Code: code, Message: message}
}

func (p Problem) fields() map[string]any {
	body := map[string]any{"code": p.Code, "message": p.Message, "requestId": p.RequestID}
	for field, value := range p.Extra {
		body[field] = value
	}
	return body
}

func (p *Problem) Error() string { return p.Code + ": " + p.Message }

// GetStatus is the answer's status.
func (p *Problem) GetStatus() int { return p.Status }

// ContentType is what a problem is sent as, whatever the client asked for: the JSON Respond
// sends.
func (p *Problem) ContentType(string) string { return ContentTypeJSON }

// MarshalJSON writes the fields Problems.Problem answers with.
func (p *Problem) MarshalJSON() ([]byte, error) { return json.Marshal(p.fields()) }

// Internal answers that the service is unavailable and logs why, under the request's ID. The
// client is not told the reason.
func (p Problems) Internal(w http.ResponseWriter, err error) {
	log.Printf("request=%s error=%v", w.Header().Get("X-Request-ID"), err)
	p.Problem(w, 503, "SERVICE_UNAVAILABLE", "服务暂时不可用，请稍后重试")
}

// Decode reads a JSON request body of at most 64 KiB into v. It reports false after
// answering: the body must be sent as JSON, be well formed and name no field v does not have.
func (p Problems) Decode(w http.ResponseWriter, r *http.Request, v any) bool {
	return p.DecodeLimit(w, r, v, 64*1024)
}

// DecodeLimit is Decode with another limit on the body's size, in bytes.
func (p Problems) DecodeLimit(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		p.Problem(w, 415, "CONTENT_TYPE_INVALID", "请使用 JSON 请求")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		p.Problem(w, 400, "REQUEST_INVALID", "请求格式不正确")
		return false
	}
	return true
}

// Page reads ?page=, 1 when there is none. It reports false after answering.
func (p Problems) Page(w http.ResponseWriter, r *http.Request) (int, bool) {
	raw := r.URL.Query().Get("page")
	if raw == "" {
		return 1, true
	}
	page, err := strconv.Atoi(raw)
	if err != nil || page < 1 || page > 10000 {
		p.Problem(w, 400, "QUERY_INVALID", "页码需要为 1–10000 的整数")
		return 0, false
	}
	return page, true
}
