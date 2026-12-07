package account

import (
	"context"
	"crypto/sha256"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// Every signed-in request asks the account center who its token belongs to, and the account
// center checks the site's own credential each time it is asked, which is not cheap. So an
// answer is reused for identityReuse, never past the end of the token it is about. A token the
// account center withdraws (signed out elsewhere, a password changed, an account disabled)
// therefore still counts on this site for at most identityReuse; signing out here forgets the
// answer at once (Forget).
//
// A no (401) is not reused: a token that is no one does not become someone, but a browser or
// game shown "signed out" stops sending it, so its noes are few, while keeping them would let
// anyone who sends made-up tokens push real players' answers out of the bounded store.
const (
	identityReuse      = 30 * time.Second
	identityReuseBound = 4096
)

// identity is an answer of the account center kept for reuse, until it ends.
type identity struct {
	user User
	ends time.Time
}

// Identity is who the token of kind (web, game) belongs to, as the account center says;
// pgx.ErrNoRows: no one, the token is not (or no longer) valid.
func (c *Client) Identity(ctx context.Context, kind, token string) (User, error) {
	key := tokenKey(kind, token)
	if u, ok := c.reused(key); ok {
		return u, nil
	}
	var result struct {
		User      User   `json:"user"`
		ExpiresAt string `json:"expiresAt"`
	}
	e := c.callAgain(ctx, kind+"/introspect", map[string]string{"accessToken": token}, &result)
	var remote *Error
	if errors.As(e, &remote) && remote.Status == 401 {
		return User{}, pgx.ErrNoRows
	}
	if e != nil {
		return User{}, e
	}
	if !ValidSubject(result.User.ID) {
		return User{}, errors.New("invalid SSO subject")
	}
	result.User.AvatarURL = c.AvatarURL(result.User)
	c.remember(ctx, result.User)
	// An answer that does not say when its token ends is not reused.
	if ends, err := time.Parse(time.RFC3339Nano, result.ExpiresAt); err == nil {
		c.reuse(key, result.User, ends)
	}
	return result.User, nil
}

// Forget drops the kept answer about a token of kind, which is being withdrawn: asked about
// again, it is what the account center says then.
func (c *Client) Forget(kind, token string) {
	key := tokenKey(kind, token)
	c.identityMu.Lock()
	defer c.identityMu.Unlock()
	delete(c.identities, key)
}

// tokenKey names a token of kind among the kept answers. It is a digest, so that the store
// never holds a token itself.
func tokenKey(kind, token string) [sha256.Size]byte {
	return sha256.Sum256([]byte(kind + "\x00" + token))
}

func (c *Client) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// reused is the kept answer for key while it lasts. The caller gets its own copy.
func (c *Client) reused(key [sha256.Size]byte) (User, bool) {
	c.identityMu.Lock()
	defer c.identityMu.Unlock()
	kept, ok := c.identities[key]
	if !ok {
		return User{}, false
	}
	if !c.clock().Before(kept.ends) {
		delete(c.identities, key)
		return User{}, false
	}
	u := kept.user
	u.SocialAccounts = slices.Clone(u.SocialAccounts)
	return u, true
}

// reuse keeps u as the answer for key until identityReuse from now or tokenEnds, whichever is
// first. At the bound, answers that have ended are dropped, then any.
func (c *Client) reuse(key [sha256.Size]byte, u User, tokenEnds time.Time) {
	now := c.clock()
	ends := now.Add(identityReuse)
	if tokenEnds.Before(ends) {
		ends = tokenEnds
	}
	if !now.Before(ends) {
		return
	}
	u.SocialAccounts = slices.Clone(u.SocialAccounts)
	c.identityMu.Lock()
	defer c.identityMu.Unlock()
	if c.identities == nil {
		c.identities = map[[sha256.Size]byte]identity{}
	}
	if _, ok := c.identities[key]; !ok && len(c.identities) >= identityReuseBound {
		for k, kept := range c.identities {
			if !now.Before(kept.ends) {
				delete(c.identities, k)
			}
		}
		for k := range c.identities {
			if len(c.identities) < identityReuseBound {
				break
			}
			delete(c.identities, k)
		}
	}
	c.identities[key] = identity{user: u, ends: ends}
}
