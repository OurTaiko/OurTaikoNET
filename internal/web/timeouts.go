package web

import (
	"io"
	"net/http"
	"time"
)

// The website server's deadlines (cmd/server): ReadTimeout for a request and its body,
// WriteTimeout for the answer, both counted from the start of the request.
const (
	ReadTimeout  = 180 * time.Second
	WriteTimeout = 240 * time.Second
)

// UploadIdleTimeout is how long an upload may send nothing before it is given up (IdleBody).
const UploadIdleTimeout = 60 * time.Second

// IdleBody lets a request body take as long as it keeps arriving. The server's ReadTimeout
// would cut off a large file on a slow line however steadily it came (a 64 MiB movie needs
// about 3 Mbit/s to arrive in 180 s); instead every read moves the read deadline
// UploadIdleTimeout ahead, and the write deadline WriteTimeout ahead, so the answer has as long
// after the last byte as any request has after its start. Where the connection allows no
// deadlines (a test's recorder) the server's own timeouts stay in force.
func IdleBody(w http.ResponseWriter, r *http.Request) {
	b := &idleBody{ReadCloser: r.Body, rc: http.NewResponseController(w)}
	if b.extend() {
		r.Body = b
	}
}

type idleBody struct {
	io.ReadCloser
	rc  *http.ResponseController
	set time.Time
}

// Deadlines move at most once a second: a large body is read in many small pieces.
func (b *idleBody) Read(p []byte) (int, error) {
	if time.Since(b.set) >= time.Second {
		b.extend()
	}
	return b.ReadCloser.Read(p)
}

func (b *idleBody) extend() bool {
	now := time.Now()
	if b.rc.SetReadDeadline(now.Add(UploadIdleTimeout)) != nil || b.rc.SetWriteDeadline(now.Add(WriteTimeout)) != nil {
		return false
	}
	b.set = now
	return true
}
