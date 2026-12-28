package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"ourtaiko.dev/net/internal/apidoc"
	"ourtaiko.dev/net/internal/groups"
	"ourtaiko.dev/net/internal/kit/objectstore"
	"ourtaiko.dev/net/internal/playermodel/modeltest"
)

// upload sends a model as the website does. out may be nil.
func (c *client) upload(file []byte, name string, status int, out any) (code string) {
	c.t.Helper()
	return c.sendModel("/api/me/player-models", file, map[string]string{"name": name, "description": " a description "}, status, out)
}

// update sends another file for the model hash, to the creator's route or (admin) the managers'.
func (c *client) update(part, hash string, file []byte, note string, status int, out any) (code string) {
	c.t.Helper()
	return c.sendModel("/api/"+part+"/player-models/"+hash+"/versions", file, map[string]string{"note": note}, status, out)
}

func (c *client) sendModel(path string, file []byte, fields map[string]string, status int, out any) (code string) {
	c.t.Helper()
	return c.sendForm("POST", path, map[string][]byte{"model": file}, fields, status, out)
}

// sendForm sends a form with files by the names of their fields.
func (c *client) sendForm(method, path string, files map[string][]byte, fields map[string]string, status int, out any) (code string) {
	c.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for name, value := range fields {
		form.WriteField(name, value)
	}
	for name, file := range files {
		part, _ := form.CreateFormFile(name, name)
		part.Write(file)
	}
	form.Close()
	r := httptest.NewRequest(method, path, &body)
	r.Header.Set("Content-Type", form.FormDataContentType())
	r.Header.Set("Origin", origin)
	r.Header.Set("X-CSRF-Token", c.csrf)
	r.AddCookie(&http.Cookie{Name: defaultSessionCookie, Value: c.cookie})
	w := httptest.NewRecorder()
	c.handler.ServeHTTP(w, r)
	if w.Code != status {
		c.t.Fatalf("send to %s: want %d got %d %s", path, status, w.Code, w.Body.String())
	}
	var problem struct{ Code string }
	json.Unmarshal(w.Body.Bytes(), &problem)
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			c.t.Fatal(err)
		}
	}
	return problem.Code
}

// refused is the code of an answer that must have that status.
func (c *client) refused(method, path, body string, status int) string {
	c.t.Helper()
	var problem struct{ Code string }
	c.json(method, path, body, status, &problem)
	return problem.Code
}

// modelSite is the site with a folder for the models' files, and the players player and other.
func modelSite(t *testing.T, pool *pgxpool.Pool) (mine, theirs *client, folder string) {
	t.Helper()
	folder = t.TempDir()
	app := New(pool, Config{Origin: origin, DevUserID: player, Models: objectstore.Local{Root: folder}})
	mine = &client{t: t, handler: apidoc.Site(t, app.Handler())}
	mine.signIn()
	// The development account center signs in one player; another is another server on the
	// same database.
	app = New(pool, Config{Origin: origin, DevUserID: other, Models: objectstore.Local{Root: folder}})
	theirs = &client{t: t, handler: apidoc.Site(t, app.Handler())}
	w := theirs.do("GET", "/api/auth/sso/login?returnTo=/me", "", nil)
	theirs.cookie = w.Result().Cookies()[0].Value
	var me struct{ CSRFToken string }
	theirs.json("GET", "/api/me", "", 200, &me)
	theirs.csrf = me.CSRFToken
	return mine, theirs, folder
}

func TestPlayerModels(t *testing.T) {
	pool := testDB(t)
	mine, theirs, folder := modelSite(t, pool)
	exists := func(hash string) bool {
		_, err := os.Stat(filepath.Join(folder, hash+".glb"))
		return err == nil
	}

	// Nobody is chosen at first, and a player no one has seen answers the same.
	var used struct{ Model *PlayerModel }
	mine.json("GET", "/api/users/"+player+"/player-model", "", 200, &used)
	if used.Model != nil {
		t.Fatal("a model nobody chose", used.Model)
	}
	mine.json("GET", "/api/users/00000000000000000000000000000fff/player-model", "", 200, nil)

	// An upload is private, named by its content, with its file stored.
	file := modeltest.File("one")
	var one PlayerModel
	mine.upload(file, "  One ", 201, &one)
	sum := sha256.Sum256(file)
	if one.Hash != hex.EncodeToString(sum[:]) || one.Path != "player-models/"+one.Hash+".glb" || one.Size != int64(len(file)) ||
		one.Name != "One" || one.Description != "a description" || one.Visibility != "private" || one.CreatorID != player || one.Users != 0 || !exists(one.Hash) {
		t.Fatal("uploaded", one)
	}
	if code := theirs.upload(file, "Mine", 409, nil); code != "PLAYER_MODEL_EXISTS" {
		t.Fatal(code)
	}
	if code := mine.upload([]byte("not a model"), "No", 422, nil); code != "PLAYER_MODEL_UNUSABLE" {
		t.Fatal(code)
	}
	if code := mine.upload(modeltest.File("nameless"), " ", 422, nil); code != "PLAYER_MODEL_INVALID" {
		t.Fatal(code)
	}

	// A private model is its creator's alone, whose choice everyone can read.
	choose := func(c *client, hash string, status int) string {
		body := `{"hash":null}`
		if hash != "" {
			body = `{"hash":"` + hash + `"}`
		}
		return c.refused("PUT", "/api/me/player-model", body, status)
	}
	if code := choose(theirs, one.Hash, 422); code != "PLAYER_MODEL_UNAVAILABLE" {
		t.Fatal(code)
	}
	choose(mine, one.Hash, 200)
	theirs.json("GET", "/api/users/"+player+"/player-model", "", 200, &used)
	if used.Model == nil || used.Model.Hash != one.Hash || used.Model.Users != 1 {
		t.Fatal("chosen", used.Model)
	}
	var listed listPlayerModelsResponse
	theirs.json("GET", "/api/player-models", "", 200, &listed)
	if listed.Total != 0 {
		t.Fatal("a private model is listed", listed)
	}
	for _, r := range [][3]string{{"PUT", "", `{"name":"X"}`}, {"DELETE", "", ""}, {"POST", "/reviews", `{"request":"x"}`}} {
		if code := theirs.refused(r[0], "/api/me/player-models/"+one.Hash+r[1], r[2], 404); code != "PLAYER_MODEL_NOT_FOUND" {
			t.Fatal(r[0], code)
		}
	}

	// Three private places.
	mine.upload(modeltest.File("two"), "Two", 201, nil)
	var three PlayerModel
	mine.upload(modeltest.File("three"), "Three", 201, &three)
	if code := mine.upload(modeltest.File("four"), "Four", 409, nil); code != "PLAYER_MODEL_LIMIT_REACHED" {
		t.Fatal(code)
	}

	// Asking for a review holds the model as it is; withdrawing lets it go.
	reviews := "/api/me/player-models/" + one.Hash + "/reviews"
	if code := mine.refused("POST", reviews, `{"request":" "}`, 422); code != "REVIEW_INVALID" {
		t.Fatal(code)
	}
	var review PlayerModelReview
	mine.json("POST", reviews, `{"request":"I made it"}`, 201, &review)
	for _, code := range []string{mine.refused("POST", reviews, `{"request":"again"}`, 409), mine.refused("PUT", "/api/me/player-models/"+one.Hash, `{"name":"X"}`, 409)} {
		if code != "PLAYER_MODEL_REVIEW_PENDING" {
			t.Fatal(code)
		}
	}
	mine.json("DELETE", "/api/me/player-model-reviews/"+review.ID, "", 200, nil)
	mine.json("PUT", "/api/me/player-models/"+one.Hash, `{"name":"First","description":""}`, 200, &one)
	if one.Name != "First" || one.Description != "" {
		t.Fatal("described", one)
	}

	// Returned, then approved: public, and no longer in one of its creator's places.
	decide := func(body string, status int) (answer struct {
		Code   string
		Review PlayerModelReview
		Model  PlayerModel
	}) {
		mine.json("POST", "/api/admin/player-model-reviews/"+review.ID, body, status, &answer)
		return answer
	}
	mine.json("POST", reviews, `{"request":"I made it"}`, 201, &review)
	if d := decide(`{"approve":false,"reply":"Whose is it?"}`, 200); d.Review.Status != "returned" || d.Review.Reply != "Whose is it?" || d.Model.Visibility != "private" {
		t.Fatal(d)
	}
	if d := decide(`{"approve":true}`, 409); d.Code != "REVIEW_DECIDED" {
		t.Fatal(d)
	}
	mine.json("POST", reviews, `{"request":"Mine, CC0"}`, 201, &review)
	var queue struct {
		Total int
		Items []QueuedModelReview
	}
	mine.json("GET", "/api/admin/player-model-reviews", "", 200, &queue)
	if queue.Total != 1 || queue.Items[0].Request != "Mine, CC0" || queue.Items[0].Model.Hash != one.Hash {
		t.Fatal("queue", queue)
	}
	if d := decide(`{"approve":true}`, 200); d.Model.Visibility != "public" || d.Model.PublishedAt == nil {
		t.Fatal(d)
	}
	var own listMyPlayerModelsResponse
	mine.json("GET", "/api/me/player-models", "", 200, &own)
	if len(own.Models) != 3 || own.Used != 2 || own.Limit != 3 || own.Chosen == nil || own.Chosen.Hash != one.Hash {
		t.Fatal("own", own)
	}
	if last := own.Models[2]; last.Hash != one.Hash || last.Review == nil || last.Review.Status != "approved" {
		t.Fatal("the latest review", last)
	}
	mine.upload(modeltest.File("four"), "Four", 201, nil)

	// Anyone may use it now; its creator no longer changes or removes it.
	choose(theirs, one.Hash, 200)
	theirs.json("GET", "/api/player-models?q=fIRs", "", 200, &listed)
	if listed.Total != 1 || listed.Items[0].Users != 2 {
		t.Fatal("listed", listed)
	}
	theirs.json("GET", "/api/player-models?q=nothing", "", 200, &listed)
	if listed.Total != 0 {
		t.Fatal("found", listed)
	}
	if code := theirs.upload(file, "Again", 409, nil); code != "PLAYER_MODEL_PUBLIC" {
		t.Fatal(code)
	}
	if code := mine.refused("DELETE", "/api/me/player-models/"+one.Hash, "", 403); code != "PLAYER_MODEL_PUBLIC" {
		t.Fatal(code)
	}
	mine.json("PUT", "/api/admin/player-models/"+one.Hash, `{"name":"Managed"}`, 200, nil)
	if code := mine.refused("PUT", "/api/admin/player-models/"+three.Hash, `{"name":"Managed"}`, 409); code != "PLAYER_MODEL_PRIVATE" {
		t.Fatal(code)
	}

	// Its creator removes a private one, and its file goes with it.
	mine.json("DELETE", "/api/me/player-models/"+three.Hash, "", 200, nil)
	if exists(three.Hash) {
		t.Fatal("the file of a removed model stayed")
	}
	// A manager removes the public one: whoever used it has the one who comes with the player,
	// and its creator (not the manager here) is told.
	theirs.json("DELETE", "/api/admin/player-models/"+one.Hash, "", 200, nil)
	if exists(one.Hash) {
		t.Fatal("the file of a removed model stayed")
	}
	mine.json("GET", "/api/users/"+player+"/player-model", "", 200, &used)
	if used.Model != nil {
		t.Fatal("still used", used.Model)
	}
	var notices listMyTitleNoticesResponse
	mine.json("GET", "/api/me/title-notices", "", 200, &notices)
	if notices.Total != 1 || notices.Items[0].Kind != "model_removed" {
		t.Fatal("notices", notices)
	}
	choose(mine, "", 200)
	mine.json("GET", "/api/admin/player-models", "", 200, &listed)
	if listed.Total != 2 {
		t.Fatal("left", listed)
	}
}

// A server without a place for the files says so, and still answers who is chosen.
func TestPlayerModelsWithoutStorage(t *testing.T) {
	c := &client{t: t, handler: apidoc.Site(t, New(testDB(t), Config{Origin: origin, DevUserID: player}).Handler())}
	c.signIn()
	if code := c.upload(modeltest.File(""), "One", 503, nil); code != "FILES_READ_ONLY" {
		t.Fatal(code)
	}
	c.json("GET", "/api/me/player-models", "", 200, nil)
}

// Only the title managers decide, and every one of them is told of a request.
func TestPlayerModelReviewers(t *testing.T) {
	pool := testDB(t)
	mine, _, _ := modelSite(t, pool)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE users SET groups=$2 WHERE id=$1`, other, int(groups.TitleManager)); err != nil {
		t.Fatal(err)
	}
	app := New(pool, Config{Origin: origin, DevUserID: player, Groups: true})
	mine.handler = apidoc.Site(t, app.Handler())
	hash := strings.Repeat("a", 64)
	if _, err := pool.Exec(ctx, `INSERT INTO player_models(hash,size,creator_id,visibility,name) VALUES($2,1,$1,'private','A')`, player, hash); err != nil {
		t.Fatal(err)
	}
	mine.json("POST", "/api/me/player-models/"+hash+"/reviews", `{"request":"x"}`, 201, nil)
	var told int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM title_notices WHERE user_id=$1 AND kind='model_review_requested' AND data->'model'->>'name'='A'`, other).Scan(&told); err != nil || told != 1 {
		t.Fatal(told, err)
	}
}
