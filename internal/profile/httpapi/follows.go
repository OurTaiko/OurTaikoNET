package httpapi

import (
	"context"
	"net/http"

	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// Follows is what a player's page says of following: how many follow them, how many they
// follow, and whether the viewer is one of the followers (false for a visitor).
type Follows struct {
	Followers int  `json:"followers" doc:"How many players follow them."`
	Following int  `json:"following" doc:"How many players they follow."`
	Followed  bool `json:"followed" doc:"Whether the viewer follows them; false for a visitor."`
}

// follows reads a player's follow counts as viewer sees them; viewer is "" for a visitor.
func (s *Server) follows(ctx context.Context, id, viewer string) (Follows, error) {
	var f Follows
	err := s.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM net.follows WHERE followee_id=$1),(SELECT count(*) FROM net.follows WHERE follower_id=$1),
 EXISTS(SELECT 1 FROM net.follows WHERE follower_id=$2 AND followee_id=$1)`, id, viewer).Scan(&f.Followers, &f.Following, &f.Followed)
	return f, err
}

// followUser is PUT /api/users/{id}/follow: the signed-in player follows the player. It may
// be repeated. Nobody follows themselves or the system user, and a player the account center
// does not know cannot be followed. It answers the player's Follows.
func (s *Server) followUser(ctx context.Context, in *PlayerRef) (*operations.Answer[Follows], error) {
	return s.setFollow(ctx, in.ID, true)
}

// unfollowUser is DELETE /api/users/{id}/follow: the signed-in player stops following the
// player, as followUser.
func (s *Server) unfollowUser(ctx context.Context, in *PlayerRef) (*operations.Answer[Follows], error) {
	return s.setFollow(ctx, in.ID, false)
}

func (s *Server) setFollow(ctx context.Context, id string, follow bool) (*operations.Answer[Follows], error) {
	v, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	if !account.ValidSubject(id) || id == account.SystemUserID {
		return nil, errNoUser
	}
	if id == v.User.ID {
		return nil, web.NewProblem(http.StatusUnprocessableEntity, "FOLLOW_SELF", "不能关注自己")
	}
	if follow {
		if _, found, answered := s.profile(ctx, id); answered && !found && s.Config.SSO != nil {
			return nil, errNoUser
		}
		_, err = s.DB.Exec(ctx, `INSERT INTO net.follows(follower_id,followee_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, v.User.ID, id)
	} else {
		_, err = s.DB.Exec(ctx, `DELETE FROM net.follows WHERE follower_id=$1 AND followee_id=$2`, v.User.ID, id)
	}
	if err != nil {
		return nil, err
	}
	f, err := s.follows(ctx, id, v.User.ID)
	if err != nil {
		return nil, err
	}
	return operations.With(f), nil
}
