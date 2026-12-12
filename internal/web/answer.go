package web

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
)

// ContentTypeJSON is the Content-Type of every JSON answer.
const ContentTypeJSON = "application/json; charset=utf-8"

// Respond answers a request with v as JSON.
func Respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", ContentTypeJSON)
	w.WriteHeader(status)
	EncodeJSON(w, v)
}

// EncodeJSON writes v as every JSON answer is written.
func EncodeJSON(w io.Writer, v any) error { return json.NewEncoder(w).Encode(v) }

// NewID makes a random ID: 32 lowercase hex digits, the form of every ID the site gives out.
func NewID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// Hash is the SHA-256 of s in hex, as the site names content and keeps tokens.
func Hash(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
