package duo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"ourtaiko.dev/net/internal/multiplay"
)

// DevSession is the game session a local site without an account center gives the player
// DEV_USER_ID (internal/songs/httpapi, devGameToken).
func DevSession(userID string) string {
	h := sha256.Sum256([]byte("ourtaiko-dev-game:" + userID))
	return hex.EncodeToString(h[:])
}

// DevPlayers knows the development sessions of the players given, and asks next about any
// other. A local site has one player; remote two-player play needs two. Never for a server
// others can reach.
func DevPlayers(userIDs []string, next multiplay.Authenticator) multiplay.Authenticator {
	players := map[string]multiplay.Player{}
	for _, id := range userIDs {
		players[DevSession(id)] = multiplay.Player{UserID: id, Nickname: "Dev " + id[len(id)-4:]}
	}
	return func(ctx context.Context, token string) (multiplay.Player, error) {
		if player, ok := players[token]; ok {
			return player, nil
		}
		return next(ctx, token)
	}
}
