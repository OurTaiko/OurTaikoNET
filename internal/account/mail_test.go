package account_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"ourtaiko.dev/net/internal/account"
)

// The request is the account center's POST /internal/v1/users/mail (its accounts/service_mail.py).
func TestSendMail(t *testing.T) {
	status := 200
	var asked map[string]any
	center := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/internal/v1/users/mail" || r.Header.Get("X-Service-ID") != "net" || r.Header.Get("X-Service-Key") != "key" {
			t.Error(r.Method, r.URL.Path, r.Header)
		}
		asked = nil
		if err := json.NewDecoder(r.Body).Decode(&asked); err != nil {
			t.Error(err)
		}
		w.WriteHeader(status)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer center.Close()
	client := &account.Client{Config: account.Config{Issuer: center.URL, ServiceID: "net", ServiceKey: "key"}, HTTP: center.Client()}
	send := func() error {
		return client.SendMail(context.Background(), "mail-1", "player", map[string]account.MailText{"en": {Subject: "s", Body: "b"}})
	}
	if err := send(); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"id": "mail-1", "userId": "player", "texts": map[string]any{"en": map[string]any{"subject": "s", "body": "b"}}}
	if !reflect.DeepEqual(asked, want) {
		t.Fatal(asked)
	}
	status = http.StatusConflict
	var answer *account.Error
	if err := send(); !errors.As(err, &answer) || answer.Status != http.StatusConflict {
		t.Fatal(err)
	}
}
