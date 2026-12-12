package httpapi

import (
	"context"
	"ourtaiko.dev/net/internal/apidoc"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// hashOf is a stand-in for a file's SHA-256 in these tests: the two characters 32 times.
func hashOf(two string) string { return strings.Repeat(two, 32) }

// pathOf is where the file of that stand-in hash is under the distribution root.
func pathOf(two, extension string) string { return "3dchara/items/" + hashOf(two) + "." + extension }

// testDonItems leaves a test database with a handful of parts of the Don in place of the
// published ones the migration wrote, so that a test can name a number there is not: costumes
// 0 and 30, heads 0 and 3, bodies 0 and 4, puchichara 1, makeup 2 and background 1, none of them
// locked (the published background 1 and puchichara 10000 are: migrations 0035 and 0036).
func testDonItems(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `DELETE FROM net.don_item_locks; DELETE FROM net.don_items`); err != nil {
		t.Fatal(err)
	}
	_, err := pool.Exec(ctx, `INSERT INTO net.don_items(part,item_id,name_translations,hash,extension,size,icon_hash,icon_size) VALUES
 ('cos',0,'{}',$1,'glb',1,NULL,NULL), ('cos',30,'{"ja":"鏡もち"}',$2,'glb',3,NULL,NULL),
 ('head',0,'{}',$3,'glb',2,NULL,NULL), ('head',3,'{}',$4,'glb',4,NULL,NULL),
 ('body',0,'{}',$5,'glb',5,NULL,NULL), ('body',4,'{}',$6,'glb',6,NULL,NULL),
 ('puchi',1,'{}',$7,'png',7,NULL,NULL), ('paint',2,'{}',$8,'png',8,NULL,NULL),
 ('background',1,'{"zh":"猫鼓旗舰店"}',$9,'glb',9,$10,2)`,
		hashOf("c0"), hashOf("c3"), hashOf("a0"), hashOf("a3"), hashOf("b0"), hashOf("b4"), hashOf("f1"), hashOf("e2"), hashOf("d1"), hashOf("1c"))
	if err != nil {
		t.Fatal(err)
	}
}

func TestPlayersDressTheirDon(t *testing.T) {
	pool := testDB(t)
	testDonItems(t, pool)
	app := New(pool, Config{Origin: origin, DevUserID: player})
	c := &client{t: t, handler: apidoc.Site(t, app.Handler())}

	// Nobody has chosen: the plain Don, whose one file is costume 0.
	var answer DonAnswer
	c.json("GET", "/api/users/"+other+"/don", "", 200, &answer)
	if !answer.Look.Costume || answer.Look.Cos != 0 || answer.Look.Colors != nil || len(answer.Files) != 1 ||
		answer.Files[0].ThreeDCharaPath != pathOf("c0", "glb") || answer.Files[0].Size != 1 || answer.Files[0].SHA256 != hashOf("c0") {
		t.Fatalf("plain Don %+v", answer)
	}
	c.json("GET", "/api/users/not-an-id/don", "", 404, nil)

	// The catalog: every part and shared file there is, each file under the distribution root
	// by its hash, in the shape the bucket's catalog.json had (the website's renderer reads it).
	var catalog struct {
		BaseURL       *string `json:"baseUrl"`
		Version       int
		Base          map[string]donFileRef
		DefaultColors map[string][]string
		Items         map[string][]donItem
	}
	c.json("GET", "/api/don/catalog", "", 200, &catalog)
	if catalog.BaseURL != nil || catalog.Version != 1 || len(catalog.Items["cos"]) != 2 || catalog.Items["cos"][1].Name["ja"] != "鏡もち" ||
		catalog.Items["cos"][1].File != (donFileRef{Path: pathOf("c3", "glb"), Size: 3, SHA256: hashOf("c3")}) || catalog.Items["cos"][1].Icon != nil {
		t.Fatalf("catalog %+v", catalog)
	}
	if shop := catalog.Items["background"]; len(shop) != 1 || shop[0].Icon == nil || shop[0].Icon.Path != pathOf("1c", "png") {
		t.Fatalf("a background and its icon %+v", shop)
	}
	// The files every Don shares are the migration's (the published ones), and the seats' colours.
	if len(catalog.Base) != 3 || !strings.HasSuffix(catalog.Base["animations"].Path, ".glb") || !strings.HasPrefix(catalog.Base["face"].Path, "3dchara/items/") ||
		len(catalog.DefaultColors["p1"]) != 3 || catalog.DefaultColors["p2"][0] != catalog.DefaultColors["p1"][1] {
		t.Fatalf("base files and colours %+v %+v", catalog.Base, catalog.DefaultColors)
	}

	// Choosing needs a session; every number must be in the catalog; colours are #RRGGBB.
	c.json("PUT", "/api/me/don", `{"costume":true,"cos":30}`, 401, nil)
	c.signIn()
	c.json("PUT", "/api/me/don", `{"costume":true,"cos":31,"head":0,"body":0,"puchi":0}`, 422, nil)
	c.json("PUT", "/api/me/don", `{"costume":false,"cos":0,"head":3,"body":4,"puchi":2}`, 422, nil)
	c.json("PUT", "/api/me/don", `{"costume":false,"cos":0,"head":3,"body":4,"puchi":1,"colors":["#fff","#000000","#123456"]}`, 422, nil)
	c.json("PUT", "/api/me/don", `{"costume":false,"cos":30,"head":3,"body":4,"puchi":1,"colors":["#aabbcc","#000000","#123456"]}`, 200, &answer)
	if answer.Look.Costume || answer.Look.Cos != 30 || answer.Look.Colors == nil || (*answer.Look.Colors)[0] != "#AABBCC" {
		t.Fatalf("worn %+v", answer.Look)
	}
	kinds := []string{}
	for _, f := range answer.Files {
		kinds = append(kinds, f.Kind)
	}
	if strings.Join(kinds, ",") != "body,head,puchi" {
		t.Fatalf("files of a head and body %v", answer.Files)
	}

	// The game reads it by the player's id; the website by the session.
	c.json("GET", "/api/users/"+player+"/don", "", 200, &answer)
	if answer.Look.Head != 3 || answer.Look.Body != 4 || answer.Look.Puchi != 1 || answer.Look.Cos != 30 {
		t.Fatalf("read back %+v", answer.Look)
	}
	c.json("GET", "/api/me/don", "", 200, &answer)
	if len(answer.Files) != 3 {
		t.Fatalf("mine %+v", answer)
	}

	// Back to a costume, and to the seat's colours.
	c.json("PUT", "/api/me/don", `{"costume":true,"cos":30,"head":3,"body":4,"puchi":0,"colors":null}`, 200, &answer)
	if answer.Look.Colors != nil || len(answer.Files) != 1 || answer.Files[0].Kind != "cos" || answer.Files[0].ID != 30 {
		t.Fatalf("costume again %+v", answer)
	}

	// Makeup: a number in the catalog, its sheet one more file; left out it is none.
	c.json("PUT", "/api/me/don", `{"costume":true,"cos":30,"head":3,"body":4,"paint":3}`, 422, nil)
	c.json("PUT", "/api/me/don", `{"costume":true,"cos":30,"head":3,"body":4,"paint":2}`, 200, &answer)
	if answer.Look.Paint != 2 || len(answer.Files) != 2 || answer.Files[1].Kind != "paint" ||
		answer.Files[1].ThreeDCharaPath != pathOf("e2", "png") {
		t.Fatalf("makeup %+v", answer)
	}
	c.json("GET", "/api/users/"+player+"/don", "", 200, &answer)
	if answer.Look.Paint != 2 || len(answer.Files) != 2 {
		t.Fatalf("makeup read back %+v", answer)
	}
	c.json("PUT", "/api/me/don", `{"costume":true,"cos":30,"head":3,"body":4}`, 200, &answer)
	if answer.Look.Paint != 0 || len(answer.Files) != 1 {
		t.Fatalf("makeup off %+v", answer)
	}

	// A background: a number in the catalog, its model one more file, with any outfit; left out
	// (a page from before backgrounds saving) it is none.
	c.json("PUT", "/api/me/don", `{"costume":true,"cos":30,"head":3,"body":4,"background":2}`, 422, nil)
	c.json("PUT", "/api/me/don", `{"costume":false,"cos":30,"head":3,"body":4,"paint":2,"background":1}`, 200, &answer)
	if answer.Look.Background != 1 || len(answer.Files) != 4 || answer.Files[3].Kind != "background" ||
		answer.Files[3].ThreeDCharaPath != pathOf("d1", "glb") {
		t.Fatalf("background %+v", answer)
	}
	c.json("GET", "/api/users/"+player+"/don", "", 200, &answer)
	if answer.Look.Background != 1 || len(answer.Files) != 4 {
		t.Fatalf("background read back %+v", answer)
	}
	c.json("PUT", "/api/me/don", `{"costume":true,"cos":30,"head":3,"body":4}`, 200, &answer)
	if answer.Look.Background != 0 || len(answer.Files) != 1 {
		t.Fatalf("background off %+v", answer)
	}

	// The table itself holds a look to the parts there are, whoever writes it.
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE net.don_looks SET cos_id=31 WHERE user_id=$1`, player); err == nil || !strings.Contains(err.Error(), "cos 31") {
		t.Fatalf("a look of a costume there is not: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE net.don_looks SET background_id=1 WHERE user_id=$1`, player); err != nil {
		t.Fatal(err)
	}
	// And a part stays as it is named, and while a Don wears it.
	if _, err := pool.Exec(ctx, `UPDATE net.don_items SET item_id=2 WHERE part='background' AND item_id=1`); err == nil {
		t.Fatal("a part was renumbered")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM net.don_items WHERE part='background' AND item_id=1`); err == nil {
		t.Fatal("a part a Don stands in was deleted")
	}
	if _, err := pool.Exec(ctx, `UPDATE net.don_items SET hash=$1 WHERE part='background' AND item_id=1`, hashOf("d2")); err != nil {
		t.Fatal("a part's file is changed by a new hash on its row", err)
	}
}

// An administrator adds a part whose files are in the bucket already: it takes the next number
// of its kind unless one is asked for, and is there to choose at once.
func TestAnAdministratorAddsAPartOfTheDon(t *testing.T) {
	pool := testDB(t)
	testDonItems(t, pool)
	app := New(pool, Config{Origin: origin, DevUserID: player})
	c := &client{t: t, handler: apidoc.Site(t, app.Handler())}
	file := `"file":{"sha256":"` + hashOf("aa") + `","size":12,"extension":"glb"}`
	icon := `"icon":{"sha256":"` + hashOf("bb") + `","size":3}`
	c.json("POST", "/api/admin/don/items", `{"part":"cos",`+file+`}`, 401, nil)
	c.signIn()
	// The catalog is read before the part is added, to see that it is read again after.
	c.json("GET", "/api/don/catalog", "", 200, nil)

	var made struct {
		Part string
		Item donItem
	}
	c.json("POST", "/api/admin/don/items", `{"part":"cos","name":{"zh":"新衣服"},`+file+`,`+icon+`}`, 201, &made)
	if made.Part != "cos" || made.Item.ID != 31 || made.Item.Name["zh"] != "新衣服" || made.Item.File.Path != pathOf("aa", "glb") ||
		made.Item.File.Size != 12 || made.Item.Icon == nil || made.Item.Icon.Path != pathOf("bb", "png") {
		t.Fatalf("added %+v", made)
	}
	var answer DonAnswer
	c.json("PUT", "/api/me/don", `{"costume":true,"cos":31,"head":0,"body":0}`, 200, &answer)
	if len(answer.Files) != 1 || answer.Files[0].SHA256 != hashOf("aa") {
		t.Fatalf("worn at once %+v", answer)
	}
	// A number asked for; the same number again is taken.
	c.json("POST", "/api/admin/don/items", `{"part":"puchi","id":7,"file":{"sha256":"`+hashOf("cc")+`","size":5,"extension":"otanim"},`+icon+`}`, 201, &made)
	if made.Item.ID != 7 || !strings.HasSuffix(made.Item.File.Path, ".otanim") {
		t.Fatalf("a number asked for %+v", made)
	}
	c.json("POST", "/api/admin/don/items", `{"part":"puchi","id":7,"file":{"sha256":"`+hashOf("cc")+`","size":5,"extension":"png"}}`, 409, nil)

	// What a part cannot be: a kind there is not, a hash that is none, a model that is a
	// picture, number 0 of a kind whose 0 is none, a background without an icon.
	for _, body := range []string{
		`{"part":"hat",` + file + `}`,
		`{"part":"cos","file":{"sha256":"abc","size":12,"extension":"glb"}}`,
		`{"part":"cos","file":{"sha256":"` + hashOf("aa") + `","size":0,"extension":"glb"}}`,
		`{"part":"cos","file":{"sha256":"` + hashOf("aa") + `","size":12,"extension":"png"}}`,
		`{"part":"paint","id":0,"file":{"sha256":"` + hashOf("aa") + `","size":12,"extension":"png"}}`,
		`{"part":"background",` + file + `}`,
	} {
		c.json("POST", "/api/admin/don/items", body, 422, nil)
	}
	c.json("POST", "/api/admin/don/items", `{"part":"background",`+file+`,`+icon+`}`, 201, &made)
	if made.Item.ID != 2 {
		t.Fatalf("the second background %+v", made)
	}
}
