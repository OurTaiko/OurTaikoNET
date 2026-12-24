package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"ourtaiko.dev/net/internal/files"
	"ourtaiko.dev/net/internal/web/operations"

	"ourtaiko.dev/net/internal/chat"
	"ourtaiko.dev/net/internal/web"
)

// Players writing to each other (package chat), all of it for the signed-in player only:
//
//	GET    /api/chats                      their chats, the latest written first, and a cursor
//	POST   /api/chats {"userId"}           the chat with a player, made if there is none
//	GET    /api/chats/unread               how many messages are unread, in how many chats,
//	                                          and the cursor to wait for updates from
//	GET    /api/chats/updates?after=<seq>  messages after the cursor; waits for some (below)
//	GET    /api/chats/{id}                 one chat
//	GET    /api/chats/{id}/messages?before=<seq>&limit=<n>
//	POST   /api/chats/{id}/messages {"body"}
//	POST   /api/chats/{id}/read {"seq"}    read up to a message
//	PUT    /api/chats/{id}/block {"blocked"}
//
// updates is a long poll: when nothing is newer than after, it waits up to chatWait for a
// message or for a peer to read, then answers {"messages": [...], "cursor": n, "changed": b}.
// changed: something happened in the player's chats (a read, a block) besides the messages.

// How long an updates request waits for something to happen.
var chatWait = 25 * time.Second

// ChatPerson is a member of a chat as the site shows them.
type ChatPerson struct {
	ID         string `json:"id"`
	Nickname   string `json:"nickname" doc:"Empty while the account center does not answer."`
	AvatarPath string `json:"avatarPath" doc:"The avatar's path under the distribution root (see GET /distribution/source); may be empty."`
}

// ChatView is a chat with its peer shown.
type ChatView struct {
	chat.Chat
	Peer ChatPerson `json:"peer"`
}

// People names players as the site shows them, for a part of the site that tells of players
// (package presence); a player the account center does not name, or any while it does not
// answer, is left out.
func (s *Server) People(ctx context.Context, ids []string) map[string]ChatPerson {
	names := s.profiles(ctx, ids)
	out := make(map[string]ChatPerson, len(names))
	for id, p := range names {
		out[id] = ChatPerson{ID: id, Nickname: p.Nickname, AvatarPath: files.Path(p.AvatarURL)}
	}
	return out
}

// ChatsChanged wakes the pages of users that wait for something in their chats, for a part of the
// site that changes a chat from outside it (a block, package moderation).
func (s *Server) ChatsChanged(users ...string) { s.chats.Wake(users...) }

func (s *Server) chatStore() chat.Store { return chat.Store{DB: s.DB} }

// chatViews names the peers of chats.
func (s *Server) chatViews(ctx context.Context, chats ...chat.Chat) []ChatView {
	ids := make([]string, 0, len(chats))
	for _, c := range chats {
		ids = append(ids, c.PeerID)
	}
	names := s.profiles(ctx, ids)
	out := make([]ChatView, len(chats))
	for i, c := range chats {
		p := names[c.PeerID]
		out[i] = ChatView{Chat: c, Peer: ChatPerson{ID: c.PeerID, Nickname: p.Nickname, AvatarPath: files.Path(p.AvatarURL)}}
	}
	return out
}

// chatProblem is an error of package chat as an operation's.
func chatProblem(err error) error {
	switch {
	case errors.Is(err, chat.ErrNotFound):
		return web.NewProblem(404, "CHAT_NOT_FOUND", "聊天不存在")
	case errors.Is(err, chat.ErrSelf):
		return web.NewProblem(400, "CHAT_SELF", "不能和自己聊天")
	case errors.Is(err, chat.ErrNoPlayer):
		return errNoUser
	case errors.Is(err, chat.ErrBlocked):
		return web.NewProblem(403, "CHAT_BLOCKED", "无法向对方发送消息")
	case errors.Is(err, chat.ErrBody):
		return web.NewProblem(400, "MESSAGE_INVALID", "消息不能为空，最多 2000 字")
	}
	return err
}

// ChatRef is the path's ID of a chat.
type ChatRef struct {
	ID string `path:"id" doc:"The chat's ID."`
}

type listChatsResponse struct {
	Items  []ChatView "json:\"items\""
	Cursor int64      "json:\"cursor\" doc:\"The number (`seq`) of the latest message in any of the player's chats, 0 when there is none; pass it as `after` to `GET /chats/updates`.\""
}

func (s *Server) listChats(ctx context.Context, _ *struct{}) (*operations.Answer[listChatsResponse], error) {
	u, err := s.user(ctx, false)
	if err != nil {
		return nil, err
	}
	chats, cursor, err := s.chatStore().List(ctx, u.User.ID)
	if err != nil {
		return nil, err
	}
	return operations.With(listChatsResponse{s.chatViews(ctx, chats...), cursor}), nil
}

func (s *Server) openChat(ctx context.Context, in *struct {
	Body struct {
		UserID string `json:"userId" doc:"The other player's account ID."`
	}
}) (*operations.Answer[ChatView], error) {
	u, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	c, err := s.chatStore().Open(ctx, u.User.ID, in.Body.UserID, web.NewID())
	if err != nil {
		return nil, chatProblem(err)
	}
	return operations.With(s.chatViews(ctx, c)[0]), nil
}

func (s *Server) getChat(ctx context.Context, in *ChatRef) (*operations.Answer[ChatView], error) {
	u, err := s.user(ctx, false)
	if err != nil {
		return nil, err
	}
	c, err := s.chatStore().Get(ctx, u.User.ID, in.ID)
	if err != nil {
		return nil, chatProblem(err)
	}
	return operations.With(s.chatViews(ctx, c)[0]), nil
}

type listChatMessagesInput struct {
	ChatRef
	Before int64 "query:\"before\" minimum:\"0\" default:\"0\" doc:\"Only messages with a `seq` below this; 0 or absent for the latest.\""
	Limit  int   `query:"limit" minimum:"1" maximum:"100" default:"50"`
}

type listChatMessagesResponse struct {
	Items []chat.Message `json:"items"`
	More  bool           `json:"more" doc:"Whether there are messages older than the first one answered."`
}

func (s *Server) chatMessages(ctx context.Context, in *listChatMessagesInput) (*operations.Answer[listChatMessagesResponse], error) {
	u, err := s.user(ctx, false)
	if err != nil {
		return nil, err
	}
	items, more, err := s.chatStore().Messages(ctx, u.User.ID, in.ID, in.Before, in.Limit)
	if err != nil {
		return nil, chatProblem(err)
	}
	return operations.With(listChatMessagesResponse{items, more}), nil
}

func (s *Server) sendChatMessage(ctx context.Context, in *struct {
	ChatRef
	Body struct {
		Body string `json:"body" maxLength:"2000" doc:"The message. Surrounding whitespace is removed; what is left must be 1 to 2000 characters."`
	}
}) (*operations.Answer[chat.Message], error) {
	u, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	m, peer, err := s.chatStore().Send(ctx, u.User.ID, in.ID, in.Body.Body)
	if err != nil {
		return nil, chatProblem(err)
	}
	s.chats.Wake(u.User.ID, peer)
	return operations.With(m), nil
}

func (s *Server) readChat(ctx context.Context, in *struct {
	ChatRef
	Body struct {
		Seq int64 "json:\"seq,omitempty\" doc:\"The `seq` of the last message read. Absent counts as 0, which changes nothing.\""
	}
}) (*operations.Answer[operations.OK], error) {
	u, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	peer, changed, err := s.chatStore().Read(ctx, u.User.ID, in.ID, in.Body.Seq)
	if err != nil {
		return nil, chatProblem(err)
	}
	// The peer sees how far they were read; the reader's other pages, their count.
	if changed {
		s.chats.Wake(u.User.ID, peer)
	}
	return operations.Done()
}

func (s *Server) blockChat(ctx context.Context, in *struct {
	ChatRef
	Body struct {
		Blocked *bool `json:"blocked" nullable:"false" doc:"True to block the peer, false to unblock."`
	}
}) (*operations.Answer[ChatView], error) {
	u, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	if in.Body.Blocked == nil {
		return nil, web.NewProblem(400, "REQUEST_INVALID", "缺少 blocked")
	}
	c, err := s.chatStore().Block(ctx, u.User.ID, in.ID, *in.Body.Blocked)
	if err != nil {
		return nil, chatProblem(err)
	}
	s.chats.Wake(u.User.ID, c.PeerID)
	return operations.With(s.chatViews(ctx, c)[0]), nil
}

type countUnreadChatsResponse struct {
	Count  int64 `json:"count" doc:"Unread messages."`
	Chats  int64 `json:"chats" doc:"Chats with an unread message."`
	Cursor int64 `json:"cursor" doc:"The number of the latest message in any of the player's chats (0 for none)."`
}

func (s *Server) unreadChats(ctx context.Context, _ *struct{}) (*operations.Answer[countUnreadChatsResponse], error) {
	u, err := s.user(ctx, false)
	if err != nil {
		return nil, err
	}
	store := s.chatStore()
	messages, chats, err := store.Unread(ctx, u.User.ID)
	if err != nil {
		return nil, err
	}
	cursor, err := store.Cursor(ctx, u.User.ID)
	if err != nil {
		return nil, err
	}
	return operations.With(countUnreadChatsResponse{int64(messages), int64(chats), cursor}), nil
}

type getChatUpdatesInput struct {
	After int64  "query:\"after\" minimum:\"0\" default:\"0\" doc:\"The cursor (a message's `seq`) to read after.\""
	Wait  string "query:\"wait\" doc:\"`0` answers at once instead of waiting.\""
}

type getChatUpdatesResponse struct {
	Messages []chat.Message "json:\"messages\" maxItems:\"100\""
	Cursor   int64          "json:\"cursor\" doc:\"The `seq` of the last message answered, or `after` when there is none.\""
	Changed  bool           "json:\"changed\" doc:\"The wait ended because something happened in the player's chats (a message, a read, a block): reload the chats' state. False when messages were already waiting, on `wait=0`, and after the 25 seconds.\""
}

// chatUpdates is the long poll of updates. When the client leaves while it waits, nothing is
// answered.
func (s *Server) chatUpdates(ctx context.Context, in *getChatUpdatesInput) (*operations.Answer[getChatUpdatesResponse], error) {
	u, err := s.user(ctx, false)
	if err != nil {
		return nil, err
	}
	store, me, after := s.chatStore(), u.User.ID, in.After
	answer := func(changed bool) (*operations.Answer[getChatUpdatesResponse], error) {
		items, err := store.Since(ctx, me, after, chat.MaxPage)
		if err != nil {
			return nil, err
		}
		cursor := after
		if len(items) > 0 {
			cursor = items[len(items)-1].Seq
		}
		return operations.With(getChatUpdatesResponse{items, cursor, changed}), nil
	}
	// Waiting starts before looking, so that nothing written in between is missed.
	woken, stop := s.chats.Wait(me)
	defer stop()
	latest, err := store.Cursor(ctx, me)
	if err != nil {
		return nil, err
	}
	if latest > after || in.Wait == "0" {
		return answer(false)
	}
	timer := time.NewTimer(chatWait)
	defer timer.Stop()
	select {
	case <-woken:
		return answer(true)
	case <-timer.C:
		return answer(false)
	case <-ctx.Done():
		return nil, nil
	}
}

func init() {
	operations.Named(chat.Message{}, "ChatMessage")
	operations.Named(ChatView{}, "Chat")
	operations.Describe(chat.Message{}, "One message of a chat.")
	operations.Describe(ChatView{}, "A chat between two players as the signed-in member sees it.")
	operations.Describe(ChatPerson{}, "A member of a chat as the site shows them.")
}

// chatOperations declares the players' chats (package chat), all of them the signed-in
// player's own.
func (s *Server) chatOperations(api huma.API) {
	notFound := operations.Problem("`CHAT_NOT_FOUND`")
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "listChats",
		Method:      http.MethodGet,
		Path:        "/chats",
		Tags:        []string{"Chats"},
		Summary:     "List my chats",
		Description: "The signed-in player's chats that have been written in, the latest written first (at most 200), and the cursor to wait for updates from.",
		Responses:   map[string]*huma.Response{"200": {Description: "The chats"}},
	}, false), s.listChats)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "openChat",
		Method:      http.MethodPost,
		Path:        "/chats",
		Tags:        []string{"Chats"},
		Summary:     "Open the chat with a player",
		Description: "Answers the chat between the signed-in player and another player, making it if they have none: there is one chat for each two players. The other player must have been on the site.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The chat"},
			"400": operations.Problem("`CHAT_SELF` (`userId` is the caller)"),
			"404": operations.Problem("`USER_NOT_FOUND` (the system account, or a player the site has never seen)"),
		},
	}, true), s.openChat)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "countUnreadChats",
		Method:      http.MethodGet,
		Path:        "/chats/unread",
		Tags:        []string{"Chats"},
		Summary:     "Count my unread chat messages",
		Description: "How many messages the signed-in player has not read, in how many chats, and the cursor to wait for updates from.",
		Responses:   map[string]*huma.Response{"200": {Description: "The unread counts"}},
	}, false), s.unreadChats)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "getChatUpdates",
		Method:      http.MethodGet,
		Path:        "/chats/updates",
		Tags:        []string{"Chats"},
		Summary:     "Wait for new chat messages",
		Description: "A long poll. Answers the messages written in the signed-in player's chats after the cursor, oldest first (at most 100). When nothing is newer it waits up to 25 seconds for a message, or for something else to happen in the player's chats (a peer reading, a block), then answers; `wait=0` answers at once. Ask again with the `cursor` answered.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The messages after the cursor"},
			"400": operations.Problem("`QUERY_INVALID` (`after` is not a non-negative integer)"),
		},
	}, false), s.chatUpdates)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "getChat",
		Method:      http.MethodGet,
		Path:        "/chats/{id}",
		Tags:        []string{"Chats"},
		Summary:     "Get one of my chats",
		Description: "A chat the signed-in player is a member of.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The chat"},
			"404": operations.Problem("`CHAT_NOT_FOUND` (no such chat, or the caller is not in it)"),
		},
	}, false), s.getChat)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "listChatMessages",
		Method:      http.MethodGet,
		Path:        "/chats/{id}/messages",
		Tags:        []string{"Chats"},
		Summary:     "List a chat's messages",
		Description: "A page of the chat's messages, oldest first: the `limit` latest ones before the message `before` (the latest of all when absent or 0), and whether there are older ones.",
		Responses: map[string]*huma.Response{
			"200": {Description: "A page of messages"},
			"400": operations.Problem("`QUERY_INVALID` (`before` or `limit` invalid)"),
			"404": notFound,
		},
	}, false), s.chatMessages)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "sendChatMessage",
		Method:        http.MethodPost,
		Path:          "/chats/{id}/messages",
		DefaultStatus: http.StatusCreated,
		MaxBodyBytes:  16 * 1024,
		Tags:          []string{"Chats"},
		Summary:       "Send a chat message",
		Description:   "Writes a message in the chat; the sender has then read the chat up to it. Neither member can write while either has blocked the other. The request body may be at most 16 KiB.",
		Responses: map[string]*huma.Response{
			"201": {Description: "The message written"},
			"400": operations.Problem("`MESSAGE_INVALID` (empty, or over 2000 characters)"),
			"403": operations.Problem("`CSRF_INVALID` (the `X-CSRF-Token` header is missing or stale), `CHAT_BLOCKED` (one of the two has blocked the other)"),
			"404": notFound,
		},
	}, true), s.sendChatMessage)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "readChat",
		Method:      http.MethodPost,
		Path:        "/chats/{id}/read",
		Tags:        []string{"Chats"},
		Summary:     "Mark a chat read",
		Description: "Marks the chat read by the signed-in player up to a message (no further than its latest; a read position never moves back). Does not count against the write rate limit.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Marked"},
			"404": notFound,
		},
	}, true), s.readChat)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "setChatBlock",
		Method:      http.MethodPut,
		Path:        "/chats/{id}/block",
		Tags:        []string{"Chats"},
		Summary:     "Block or unblock a chat's peer",
		Description: "The signed-in player blocks or unblocks the other member of the chat. While either has blocked the other, neither can write in their chat.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The chat as it is now"},
			"400": operations.Problem("`REQUEST_INVALID` (`blocked` missing)"),
			"404": notFound,
		},
	}, true), s.blockChat)
}
