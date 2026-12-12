package httpapi

import (
	"context"
	"net/http"

	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/web"
)

// Follows is what a player's page says of following: how many follow them, how many they
// follow, and whether the viewer is one of the followers (false for a visitor).
type Follows struct {
	Followers int  `json:"followers"`
	Following int  `json:"following"`
	Followed  bool `json:"followed"`
}

// follows reads a player's follow counts as viewer sees them; viewer is "" for a visitor.
func (s *Server) follows(ctx context.Context, id, viewer string) (Follows, error) {
	var f Follows
	err := s.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM net.follows WHERE followee_id=$1),(SELECT count(*) FROM net.follows WHERE follower_id=$1),
 EXISTS(SELECT 1 FROM net.follows WHERE follower_id=$2 AND followee_id=$1)`, id, viewer).Scan(&f.Followers, &f.Following, &f.Followed)
	return f, err
}

// setFollow is PUT and DELETE /api/users/{id}/follow: the signed-in player follows the player,
// or stops. Either may be repeated. Nobody follows themselves or the system user, and a player
// the account center does not know cannot be followed. It answers the player's Follows.
func (s *Server) setFollow(w http.ResponseWriter, r *http.Request) {
	v, ok := s.required(w, r, true)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if !account.ValidSubject(id) || id == account.SystemUserID {
		problem(w, 404, "USER_NOT_FOUND", "用户不存在")
		return
	}
	if id == v.User.ID {
		problem(w, 422, "FOLLOW_SELF", "不能关注自己")
		return
	}
	var err error
	if r.Method == http.MethodPut {
		if _, found, answered := s.profile(r.Context(), id); answered && !found && s.Config.SSO != nil {
			problem(w, 404, "USER_NOT_FOUND", "用户不存在")
			return
		}
		_, err = s.DB.Exec(r.Context(), `INSERT INTO net.follows(follower_id,followee_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, v.User.ID, id)
	} else {
		_, err = s.DB.Exec(r.Context(), `DELETE FROM net.follows WHERE follower_id=$1 AND followee_id=$2`, v.User.ID, id)
	}
	if err != nil {
		internal(w, err)
		return
	}
	f, err := s.follows(r.Context(), id, v.User.ID)
	if err != nil {
		internal(w, err)
		return
	}
	web.Respond(w, 200, f)
}
