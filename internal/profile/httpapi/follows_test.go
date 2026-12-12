package httpapi

import (
	"context"
	"ourtaiko.dev/net/internal/apidoc"
	"strings"
	"testing"
)

func TestFollowingAPlayer(t *testing.T) {
	pool := testDB(t)
	c := &client{t: t, handler: apidoc.Site(t, New(pool, Config{Origin: origin, DevUserID: player}).Handler())}
	other, third := strings.Repeat("b", 32), strings.Repeat("c", 32)
	type profile struct{ Follows Follows }
	var page profile
	// Following is the signed-in player's to do.
	c.json("PUT", "/api/users/"+other+"/follow", "", 401, nil)
	c.signIn()
	var follows Follows
	c.json("PUT", "/api/users/"+other+"/follow", "", 200, &follows)
	if follows != (Follows{Followers: 1, Following: 0, Followed: true}) {
		t.Fatalf("after following: %+v", follows)
	}
	// Again changes nothing; someone else's follow counts beside it.
	c.json("PUT", "/api/users/"+other+"/follow", "", 200, &follows)
	if _, err := pool.Exec(context.Background(), `INSERT INTO net.follows(follower_id,followee_id) VALUES($1,$2),($2,$3)`, third, other, player); err != nil {
		t.Fatal(err)
	}
	c.json("GET", "/api/users/"+other, "", 200, &page)
	if page.Follows != (Follows{Followers: 2, Following: 1, Followed: true}) {
		t.Fatalf("the followed player's page: %+v", page.Follows)
	}
	// The player's own page: whom they follow and who follows them, never themselves.
	c.json("GET", "/api/users/"+player, "", 200, &page)
	if page.Follows != (Follows{Followers: 1, Following: 1, Followed: false}) {
		t.Fatalf("the player's own page: %+v", page.Follows)
	}
	c.json("PUT", "/api/users/"+player+"/follow", "", 422, nil)
	c.json("PUT", "/api/users/not-a-user/follow", "", 404, nil)
	c.json("DELETE", "/api/users/"+other+"/follow", "", 200, &follows)
	c.json("DELETE", "/api/users/"+other+"/follow", "", 200, &follows)
	if follows != (Follows{Followers: 1, Following: 1, Followed: false}) {
		t.Fatalf("after unfollowing: %+v", follows)
	}
	// A visitor sees the counts and follows nobody.
	visitor := &client{t: t, handler: c.handler}
	visitor.json("GET", "/api/users/"+other, "", 200, &page)
	if page.Follows != (Follows{Followers: 1, Following: 1, Followed: false}) {
		t.Fatalf("a visitor's view: %+v", page.Follows)
	}
}
