package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
)

// asWebsite lets a test write a submission as one form holding its files, and sends it as the
// website does (web/src/kit/api/client.ts, uploadChart): each file is staged in a request of its
// own, and the form then names them in stagedFiles. A file that is refused answers for the whole.
// Every other request goes to h as it is.
func asWebsite(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		source, submits := strings.CutSuffix(r.URL.Path, "/charts")
		submits = submits && r.Method == "POST"
		if before, _, replaces := strings.Cut(r.URL.Path, "/charts/"); replaces && r.Method == "PUT" && strings.HasSuffix(r.URL.Path, "/files") {
			source, submits = before, true
		}
		var in *multipart.Reader
		if submits {
			in, _ = r.MultipartReader()
		}
		if in == nil {
			h.ServeHTTP(w, r)
			return
		}
		send := func(method, path string, header http.Header, write func(*multipart.Writer)) *httptest.ResponseRecorder {
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			write(form)
			_ = form.Close()
			sent := httptest.NewRequest(method, path, &body).WithContext(r.Context())
			sent.Host, sent.RemoteAddr, sent.Header = r.Host, r.RemoteAddr, header
			header.Set("Content-Type", form.FormDataContentType())
			answer := httptest.NewRecorder()
			h.ServeHTTP(answer, sent)
			return answer
		}
		reply := func(answer *httptest.ResponseRecorder) {
			maps.Copy(w.Header(), answer.Header())
			w.WriteHeader(answer.Code)
			_, _ = w.Write(answer.Body.Bytes())
		}
		staged := map[string]string{}
		var fields [][2]string
		for {
			part, err := in.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				panic(err)
			}
			data, err := io.ReadAll(part)
			if err != nil {
				panic(err)
			}
			field, name, _ := formPart(part)
			if name == "" || !slices.Contains(uploadFileFields, field) {
				fields = append(fields, [2]string{field, string(data)})
				continue
			}
			header := r.Header.Clone()
			header.Del("Idempotency-Key")
			header.Del("Prefer")
			answer := send("POST", source+"/uploads", header, func(form *multipart.Writer) {
				out, _ := form.CreateFormFile(field, name)
				_, _ = out.Write(data)
			})
			var file struct{ ID string }
			if answer.Code != 201 || json.Unmarshal(answer.Body.Bytes(), &file) != nil {
				reply(answer)
				return
			}
			staged[field] = file.ID
		}
		reply(send(r.Method, r.URL.RequestURI(), r.Header.Clone(), func(form *multipart.Writer) {
			for _, field := range fields {
				_ = form.WriteField(field[0], field[1])
			}
			ids, _ := json.Marshal(staged)
			_ = form.WriteField("stagedFiles", string(ids))
		}))
	})
}
