package httpapi

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/image/webp"
	"ourtaiko.dev/net/internal/kit/objectstore"
	"ourtaiko.dev/net/internal/playermodel/modeltest"
)

// picture is a PNG of one colour, as a browser that cannot write WebP sends it.
func picture(t *testing.T, width, height int, shade uint8) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for i := range img.Pix {
		img.Pix[i] = shade
	}
	img.Set(0, 0, color.White)
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestPlayerModelThumbnails(t *testing.T) {
	folder := t.TempDir()
	_, mine, manager, _ := reviewWorldWith(t, objectstore.Local{Root: folder})
	// Every file in the store is one that is expected, by its path under the distribution root.
	stored := func(paths ...string) {
		t.Helper()
		files, err := os.ReadDir(folder)
		if err != nil {
			t.Fatal(err)
		}
		found := []string{}
		for _, f := range files {
			found = append(found, PlayerModelFolder+f.Name())
		}
		slices.Sort(paths)
		if !slices.Equal(found, paths) {
			t.Fatal("stored", found, "want", paths)
		}
	}
	upload := func(mark string, thumbnail []byte, status int, out any) string {
		t.Helper()
		return mine.sendForm("POST", "/api/me/player-models", map[string][]byte{"model": modeltest.File(mark), "thumbnail": thumbnail},
			map[string]string{"name": mark}, status, out)
	}

	// The picture sent with a file is kept as WebP, no larger than the site shows it.
	var m PlayerModel
	upload("one", picture(t, 1280, 960, 10), 201, &m)
	if !strings.HasPrefix(m.Thumbnail, PlayerModelFolder+m.Hash+"-") {
		t.Fatal("thumbnail", m.Thumbnail)
	}
	data, err := os.ReadFile(filepath.Join(folder, thumbnailName(m.Thumbnail)))
	if err != nil {
		t.Fatal(err)
	}
	if size, err := webp.DecodeConfig(bytes.NewReader(data)); err != nil || size.Width != 640 || size.Height != 480 {
		t.Fatal("size", size, err)
	}
	stored(m.Path, m.Thumbnail)
	if code := upload("bad", []byte("not a picture"), 422, nil); code != "THUMBNAIL_INVALID" {
		t.Fatal(code)
	}
	stored(m.Path, m.Thumbnail)

	// Each version has its own, and may have none.
	var offered createMyPlayerModelVersionResponse
	mine.update("me", m.Hash, modeltest.File("two"), "", 201, &offered)
	second := offered.Model
	if second.Thumbnail != "" {
		t.Fatal("a thumbnail nobody sent", second.Thumbnail)
	}
	stored(m.Path, m.Thumbnail, second.Path)

	// The file of an update has its picture while it waits, for the managers to see, and keeps
	// it as a version; one that is returned takes its picture with it.
	var review PlayerModelReview
	mine.json("POST", "/api/me/player-models/"+second.Hash+"/reviews", `{"request":"mine"}`, 201, &review)
	manager.json("POST", "/api/admin/player-model-reviews/"+review.ID, `{"approve":true}`, 200, nil)
	ask := func() PlayerModelReview {
		t.Helper()
		mine.sendForm("POST", "/api/me/player-models/"+second.Hash+"/versions",
			map[string][]byte{"model": modeltest.File("three"), "thumbnail": picture(t, 64, 48, 40)}, map[string]string{"note": "new"}, 201, &offered)
		review := *offered.Review
		if review.File.Thumbnail == "" {
			t.Fatal("no thumbnail", review.File)
		}
		stored(m.Path, m.Thumbnail, second.Path, review.File.Path, review.File.Thumbnail)
		return review
	}
	review = ask()
	manager.json("POST", "/api/admin/player-model-reviews/"+review.ID, `{"approve":false}`, 200, nil)
	stored(m.Path, m.Thumbnail, second.Path)

	review = ask()
	third := review.File.Thumbnail
	var decided struct{ Model PlayerModel }
	manager.json("POST", "/api/admin/player-model-reviews/"+review.ID, `{"approve":true}`, 200, &decided)
	if decided.Model.Thumbnail != third {
		t.Fatal("approved", decided)
	}
	var listed listPlayerModelsResponse
	mine.json("GET", "/api/player-models", "", 200, &listed)
	if listed.Items[0].Thumbnail != third {
		t.Fatal("listed", listed.Items[0])
	}
	if _, all := mine.versions(m.Hash); all[0].Thumbnail != third || all[1].Thumbnail != "" || all[2].Thumbnail != m.Thumbnail {
		t.Fatal("versions", all)
	}

	// A model that is deleted takes them all with it.
	manager.json("DELETE", "/api/admin/player-models/"+m.Hash, "", 200, nil)
	stored()
}
