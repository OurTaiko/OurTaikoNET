package httpapi

import (
	"os"
	"slices"
	"testing"

	"ourtaiko.dev/net/internal/kit/objectstore"
	"ourtaiko.dev/net/internal/playermodel/modeltest"
)

// versions is what c is shown of a model's versions: their numbers, newest first, and all of them.
func (c *client) versions(hash string) ([]int, []PlayerModelVersion) {
	c.t.Helper()
	var page listPlayerModelVersionsResponse
	c.json("GET", "/api/player-models/"+hash+"/versions", "", 200, &page)
	numbers := []int{}
	for _, v := range page.Items {
		numbers = append(numbers, v.Number)
	}
	if page.Total != len(numbers) {
		c.t.Fatal("total", page.Total, numbers)
	}
	return numbers, page.Items
}

func TestPlayerModelVersions(t *testing.T) {
	folder := t.TempDir()
	_, mine, manager, open := reviewWorldWith(t, objectstore.Local{Root: folder})
	visitor := &client{t: t, handler: mine.handler}
	stored := func(names ...string) {
		t.Helper()
		files, err := os.ReadDir(folder)
		if err != nil {
			t.Fatal(err)
		}
		found := []string{}
		for _, f := range files {
			found = append(found, f.Name())
		}
		want := []string{}
		for _, hash := range names {
			want = append(want, hash+".glb")
		}
		slices.Sort(want)
		if !slices.Equal(found, want) {
			t.Fatal("stored", found, "want", want)
		}
	}
	chosen := func(c *client) *PlayerModel {
		t.Helper()
		var own listMyPlayerModelsResponse
		c.json("GET", "/api/me/player-models", "", 200, &own)
		return own.Chosen
	}
	choose := func(c *client, hash string, status int) {
		t.Helper()
		c.json("PUT", "/api/me/player-model", `{"hash":"`+hash+`"}`, status, nil)
	}

	var m PlayerModel
	mine.upload(modeltest.File("one"), "Model", 201, &m)
	first := m.Hash
	if m.ID != first || m.Version != 1 || m.Latest != 1 || m.UpdatedAt != nil {
		t.Fatal("added", m)
	}
	choose(mine, first, 200)

	// A private model has its creator's new file at once, and who uses the former one keeps it.
	var offered createMyPlayerModelVersionResponse
	mine.update("me", first, modeltest.File("two"), " longer hair ", 201, &offered)
	second := offered.Model.Hash
	if offered.Review != nil || second == first || offered.Model.ID != first || offered.Model.Version != 2 || offered.Model.UpdatedAt == nil ||
		offered.Model.Name != "Model" || offered.Model.Users != 1 || !offered.Model.CreatedAt.Equal(m.CreatedAt) {
		t.Fatal("updated", offered)
	}
	var used getUserPlayerModelResponse
	visitor.json("GET", "/api/users/"+player+"/player-model", "", 200, &used)
	if used.Model == nil || used.Model.Hash != first || used.Model.Path != "player-models/"+first+".glb" || used.Model.Version != 1 || used.Model.Latest != 2 {
		t.Fatal("used", used.Model)
	}
	stored(first, second)
	numbers, all := mine.versions(first)
	if !slices.Equal(numbers, []int{2, 1}) || all[0].Hash != second || all[0].Note != "longer hair" || all[0].UploaderID != player || all[0].Users != 0 ||
		all[1].Hash != first || all[1].Path != "player-models/"+first+".glb" || all[1].Note != "" || all[1].Users != 1 || !all[1].CreatedAt.Equal(m.CreatedAt) {
		t.Fatal("versions", all)
	}
	// They choose the new one, and may go back.
	choose(mine, second, 200)
	if c := chosen(mine); c.Hash != second {
		t.Fatal("chosen", c)
	}
	choose(mine, first, 200)

	// What is not done: a file it has had, one that is no model, and by whom it is not to be done.
	for _, refused := range []struct {
		c          *client
		part, hash string
		file       []byte
		status     int
		code       string
	}{
		{mine, "me", second, modeltest.File("two"), 409, "PLAYER_MODEL_VERSION_EXISTS"},
		{mine, "me", second, modeltest.File("one"), 409, "PLAYER_MODEL_VERSION_EXISTS"},
		{mine, "me", second, []byte("not a model"), 422, "PLAYER_MODEL_UNUSABLE"},
		{manager, "me", second, modeltest.File("three"), 404, "PLAYER_MODEL_NOT_FOUND"},
		{mine, "admin", second, modeltest.File("three"), 403, "FORBIDDEN"},
	} {
		if code := refused.c.update(refused.part, refused.hash, refused.file, "", refused.status, nil); code != refused.code {
			t.Fatal(refused.code, code)
		}
	}
	if code := manager.upload(modeltest.File("one"), "Again", 409, nil); code != "PLAYER_MODEL_EXISTS" {
		t.Fatal(code)
	}
	// A private model's versions are its creator's and the managers' to see, its creator's to use.
	if code := visitor.refused("GET", "/api/player-models/"+second+"/versions", "", 404); code != "PLAYER_MODEL_NOT_FOUND" {
		t.Fatal(code)
	}
	manager.versions(second)
	choose(manager, second, 422)

	// Not while a review is pending, and once it is public only by one.
	var review PlayerModelReview
	mine.json("POST", "/api/me/player-models/"+second+"/reviews", `{"request":"publish it"}`, 201, &review)
	if review.Kind != "publish" || review.File != nil {
		t.Fatal(review)
	}
	if code := mine.update("me", second, modeltest.File("three"), "", 409, nil); code != "PLAYER_MODEL_REVIEW_PENDING" {
		t.Fatal(code)
	}
	decide := func(id, body string) (answer struct {
		Review PlayerModelReview
		Model  PlayerModel
	}) {
		t.Helper()
		manager.json("POST", "/api/admin/player-model-reviews/"+id, body, 200, &answer)
		return answer
	}
	decide(review.ID, `{"approve":true}`)
	// What it was before it was reviewed is not everyone's to see or to use.
	if numbers, _ = visitor.versions(second); !slices.Equal(numbers, []int{2}) {
		t.Fatal("shown to a visitor", numbers)
	}
	if numbers, _ = mine.versions(second); !slices.Equal(numbers, []int{2, 1}) {
		t.Fatal("shown to the creator", numbers)
	}
	third := open("0000000000000000000000000000f00d")
	choose(third, first, 422)
	choose(third, second, 200)
	choose(manager, first, 200)
	choose(manager, second, 200)

	// A public model stays as it is while its new file waits, and when that is refused.
	if code := mine.update("me", second, modeltest.File("three"), " ", 422, nil); code != "REVIEW_INVALID" {
		t.Fatal(code)
	}
	ask := func(mark string) PlayerModelReview {
		t.Helper()
		var offered createMyPlayerModelVersionResponse
		mine.update("me", second, modeltest.File(mark), "new sleeves", 201, &offered)
		r := offered.Review
		if r == nil || r.Kind != "update" || r.Status != "pending" || r.Request != "new sleeves" || r.File == nil || r.ModelHash != first || offered.Model.Hash != second {
			t.Fatal("asked", offered)
		}
		stored(first, second, r.File.Hash)
		return *r
	}
	review = ask("three")
	newest := review.File.Hash
	var queue struct{ Items []QueuedModelReview }
	manager.json("GET", "/api/admin/player-model-reviews", "", 200, &queue)
	if len(queue.Items) != 1 || queue.Items[0].File == nil || queue.Items[0].File.Hash != newest || queue.Items[0].Model.Hash != second {
		t.Fatal("queue", queue)
	}
	if code := manager.upload(modeltest.File("three"), "Mine", 409, nil); code != "PLAYER_MODEL_EXISTS" {
		t.Fatal(code)
	}
	choose(mine, newest, 422)
	if d := decide(review.ID, `{"approve":false,"reply":"no"}`); d.Model.Hash != second || d.Review.File != nil || d.Review.Kind != "update" {
		t.Fatal("returned", d)
	}
	stored(first, second)
	review = ask("three")
	mine.json("DELETE", "/api/me/player-model-reviews/"+review.ID, "", 200, nil)
	stored(first, second)

	// Approved, it is what the model is listed as; who used the version before still does.
	review = ask("three")
	if d := decide(review.ID, `{"approve":true}`); d.Model.Hash != newest || d.Model.Version != 3 || d.Model.Visibility != "public" || d.Model.Users != 3 || d.Review.File == nil {
		t.Fatal("approved", d)
	}
	stored(first, second, newest)
	var listed listPlayerModelsResponse
	visitor.json("GET", "/api/player-models", "", 200, &listed)
	if listed.Total != 1 || len(listed.Items) != 1 || listed.Items[0].Hash != newest {
		t.Fatal("listed", listed)
	}
	if c := chosen(third); c.Hash != second || c.Version != 2 || c.Latest != 3 {
		t.Fatal("chosen", c)
	}
	if numbers, all = visitor.versions(first); !slices.Equal(numbers, []int{3, 2}) || all[0].Note != "new sleeves" || all[0].UploaderID != player || all[1].Users != 2 {
		t.Fatal("versions", all)
	}
	// A former version may still be chosen by anyone.
	choose(third, newest, 200)
	choose(third, second, 200)

	// A manager updates any model at once, while a request waits too; its creator is told.
	mine.update("me", first, modeltest.File("four"), "x", 201, &offered)
	manager.update("admin", newest, modeltest.File("five"), "", 201, &m)
	if m.ID != first || m.Version != 4 || m.CreatorID != player {
		t.Fatal("managed", m)
	}
	if numbers, all = visitor.versions(m.Hash); !slices.Equal(numbers, []int{4, 3, 2}) || all[0].UploaderID != other {
		t.Fatal("versions", all)
	}
	var notices listMyTitleNoticesResponse
	mine.json("GET", "/api/me/title-notices", "", 200, &notices)
	if notices.Items[0].Kind != "model_updated" {
		t.Fatal("notices", notices.Items[0])
	}
	stored(first, second, newest, m.Hash, offered.Review.File.Hash)

	// A model that is deleted takes every file of its own with it, one that waits too, and
	// nobody else's; whoever used any version has the one who comes with the player.
	var another, managed PlayerModel
	mine.upload(modeltest.File("another"), "Another", 201, &another)
	manager.update("admin", another.Hash, modeltest.File("another, managed"), "", 201, &managed)
	manager.json("DELETE", "/api/admin/player-models/"+m.Hash, "", 200, nil)
	stored(another.Hash, managed.Hash)
	if c := chosen(third); c != nil {
		t.Fatal("still used", c)
	}
	mine.json("DELETE", "/api/me/player-models/"+managed.Hash, "", 200, nil)
	stored()
}
