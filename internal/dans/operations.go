package dans

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"ourtaiko.dev/net/internal/comments"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

func init() {
	operations.Named(Course{}, "DanCourse")
	operations.Named(Song{}, "DanSong")
	operations.Named(SongChart{}, "DanSongChart")
	operations.Named(SongInput{}, "DanSongInput")
	operations.Named(Change{}, "DanChange")
	operations.Named(ChangeReview{}, "DanChangeReview")
	operations.Named(Pack{}, "DanPack")
	operations.Named(PackRef{}, "DanPackRef")
	operations.Named(PackInput{}, "DanPackInput")
	operations.Describe(Course{}, "A 段位道場 course, in the shape of the game's `.otdan.json`: one to three chart blocks played in a row against pass conditions.")
	operations.Describe(Song{}, "A song of a course, the block the game plays with what the website shows of it.")
	operations.Describe(SongChart{}, "The block a course song plays: a source's chart, a course and a side.")
	operations.Describe(SongInput{}, "A song of a course as the website sends it.")
	operations.Describe(Change{}, "A request to change a fixed course's songs and exams.")
	operations.Describe(ChangeReview{}, "A change request in the managers' queue, with its course as it is now.")
	operations.Describe(Pack{}, "A set of 段位 courses shown together, in an order.")
	operations.Describe(PackRef{}, "A published pack a course is in.")
	operations.Describe(PackInput{}, "A pack as a manager sends it, the whole of it.")
}

// Ref names a course.
type Ref struct {
	ID string `path:"id" doc:"The course's ID."`
}

// ChangeRef names a request to change a course.
type ChangeRef struct {
	Change string `path:"change" doc:"The change request's ID."`
}

// PackPath names a pack.
type PackPath struct {
	ID string `path:"id" doc:"The pack's ID."`
}

type createDanInput struct {
	Body Input
}

type updateDanInput struct {
	Ref
	Body operations.Late[Input]
}

// ChangeInput is the songs and conditions a fixed course should have, and why.
type ChangeInput struct {
	Songs   []SongInput     `json:"songs" minItems:"1" maxItems:"3"`
	Exams   json.RawMessage `json:"exams" schema:"[]DanExam" minItems:"1" maxItems:"4"`
	Request string          `json:"request" minLength:"1" maxLength:"500" doc:"Why the change is asked for; 1–500 characters after trimming."`
}

type requestDanChangeInput struct {
	Ref
	Body operations.Late[ChangeInput]
}

type withdrawDanChangeInput struct {
	Ref
	ChangeRef
}

// DecisionInput is a manager's answer to a request.
type DecisionInput struct {
	Approve bool   `json:"approve" required:"false" default:"false" doc:"true approves the request; false returns it."`
	Reply   string `json:"reply" required:"false" maxLength:"500" doc:"Words for the owner, trimmed; required (1–500 characters) when returning."`
}

type decideDanChangeInput struct {
	ChangeRef
	Body operations.Late[DecisionInput]
}

type markDanChartChangesSeenRequest struct {
	Until time.Time "json:\"until\" doc:\"The latest `changedAt` that was shown: changes after it stay.\""
}

type markDanChartChangesSeenInput struct {
	Ref
	Body operations.Late[markDanChartChangesSeenRequest]
}

type voteDanInput struct {
	Ref
	Body comments.VoteBody
}

type createDanPackInput struct {
	Body operations.Late[PackInput]
}

type updateDanPackInput struct {
	PackPath
	Body operations.Late[PackInput]
}

type listDansResponse struct {
	Dans         []Course `json:"dans"`
	MixedSources bool     `json:"mixedSources" doc:"Whether a course may take songs of both sources."`
}

type listDanChangesResponse struct {
	Changes []Change `json:"changes"`
}

type listPendingDanChangesResponse struct {
	Changes []ChangeReview `json:"changes"`
}

type listDanPacksResponse struct {
	Packs []Pack `json:"packs"`
}

// answer is v as an operation's answer.
func answer[T any](v T, err error) (*operations.Answer[T], error) {
	if err != nil {
		return nil, err
	}
	return operations.With(v), nil
}

// caller is who the request is from.
func (s *Service) caller(ctx context.Context, write bool) (Caller, error) {
	return s.Who(operations.Request(ctx), write)
}

// maker is caller for what a course's maker and the managers do with it.
func (s *Service) maker(ctx context.Context, id string, write bool) (Caller, error) {
	who, err := s.caller(ctx, write)
	if err != nil {
		return who, err
	}
	refusal := refuseRead
	if write {
		refusal = refuseChange
	}
	return who, s.own(ctx, who, id, refusal)
}

// manager is caller for the managers' work.
func (s *Service) manager(ctx context.Context, write bool) (Caller, error) {
	who, err := s.caller(ctx, write)
	if err == nil && !who.Manager {
		err = web.NewProblem(http.StatusForbidden, "FORBIDDEN", "只有曲源管理员可以管理段位")
	}
	return who, err
}

// Operations declares the website's routes.
func (s *Service) Operations(api huma.API) {
	s.courseOperations(api)
	s.changeOperations(api)
	s.packOperations(api)
}

func (s *Service) courseOperations(api huma.API) {
	operations.Register(api, huma.Operation{
		OperationID: "listDans",
		Method:      http.MethodGet,
		Path:        "/dans",
		Tags:        []string{"Dans"},
		Summary:     "List dan courses",
		Description: "Every published 段位 course, formal ones first, then the newest first (at most 500). Which chart a hidden song is (`chart.id`, titles and translations) is blanked for everyone but the course's owner and the managers; its source, course, side and level stay. `myVote` is always 0 here; it is filled by the detail route only.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "The courses"},
		},
	}, func(ctx context.Context, _ *struct{}) (*operations.Answer[listDansResponse], error) {
		courses, err := s.List(ctx, operations.Request(ctx), "")
		return answer(listDansResponse{courses, s.MixedSources}, err)
	})
	operations.Register(api, huma.Operation{
		OperationID: "getDan",
		Method:      http.MethodGet,
		Path:        "/dans/{id}",
		Tags:        []string{"Dans"},
		Summary:     "Get a dan course",
		Description: "One published course. Hidden songs are blanked as in the list, except for the course's owner and the managers. When signed in, `myVote` is the viewer's own vote.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "The course"},
			"404": operations.Problem("`DAN_NOT_FOUND`"),
		},
	}, func(ctx context.Context, in *Ref) (*operations.Answer[Course], error) {
		return answer(s.Get(ctx, operations.Request(ctx), in.ID, ""))
	})
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "createDan",
		Method:        http.MethodPost,
		Path:          "/dans",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Dans"},
		Summary:       "Publish a dan course",
		Description:   "Any signed-in player publishes a course; it starts neither fixed nor in a pack. A player has at most 20 published courses outside the formal packs. Every song must name a block (chart, course and side) that a published chart of its source has now. Without `code` a random free one is drawn. The songs must be of one source unless `mixedSources` (`GET /dans`) says they may mix.",
		Responses: map[string]*huma.Response{
			"201": {Description: "The course as published"},
			"409": operations.Problem("`DAN_LIMIT_REACHED` 20 courses outside the formal packs already, `DAN_CODE_TAKEN`"),
			"422": operations.Problem("`DAN_INVALID` title, colour, song count, source, chart ID or course, `DAN_REWARDS_INVALID`, `DAN_EXAMS_INVALID`, `DAN_SIDE_REQUIRED` a song without a valid side, `DAN_SONG_NOT_FOUND` no such block on a published chart or the block has no content hash yet, `DAN_SOURCES_MIXED` songs of both sources, `DAN_CODE_INVALID`"),
		},
	}, true), func(ctx context.Context, in *createDanInput) (*operations.Answer[Course], error) {
		who, err := s.caller(ctx, true)
		if err != nil {
			return nil, err
		}
		return answer(s.create(ctx, who, in.Body))
	})
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "updateDan",
		Method:      http.MethodPut,
		Path:        "/dans/{id}",
		Tags:        []string{"Dans"},
		Summary:     "Replace a dan course",
		Description: "Only the course's owner or a manager; a locked course (in a formal pack), only the site's administrator. Replaces the whole course. An empty `code` keeps the course's code; a new one must be free (the old one is released). A fixed course takes a new title, colour, code, rewards and which songs are hidden, but its songs (source, chart, course and side, in order) and exams must be sent exactly as they are, otherwise the answer is `DAN_FIXED`: changing them is a change request (`POST /dans/{id}/changes`). The administrator changes all of a locked course: it must keep standing for a 段位 no other course of its formal packs stands for, and it stays fixed from when it was.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The course as saved"},
			"403": operations.Problem("`FORBIDDEN` neither the owner nor a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`DAN_NOT_FOUND`"),
			"409": operations.Problem("`DAN_LOCKED` in a formal pack, `DAN_FIXED` songs or exams differ on a fixed course, `DAN_CODE_TAKEN`"),
			"422": operations.Problem("`DAN_INVALID`, `DAN_REWARDS_INVALID`, `DAN_EXAMS_INVALID`, `DAN_SIDE_REQUIRED`, `DAN_SONG_NOT_FOUND`, `DAN_SOURCES_MIXED` (not for a course that already mixes them), `DAN_CODE_INVALID` (as on creation); on a locked course `DAN_PACK_RANK_REQUIRED` no `rewards.dan`, `DAN_PACK_RANK_TAKEN` another course of its formal pack has it"),
		},
	}, true), func(ctx context.Context, in *updateDanInput) (*operations.Answer[Course], error) {
		who, err := s.maker(ctx, in.ID, true)
		if err != nil {
			return nil, err
		}
		body, err := in.Body.Read()
		if err != nil {
			return nil, err
		}
		return answer(s.update(ctx, who, in.ID, body))
	})
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "deleteDan",
		Method:      http.MethodDelete,
		Path:        "/dans/{id}",
		Tags:        []string{"Dans"},
		Summary:     "Delete a dan course",
		Description: "Only the course's owner or a manager; a locked course, only the site's administrator. The course leaves the lists and its packs; recorded attempts stay, a pending change request is withdrawn, and its code stays taken.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Deleted"},
			"403": operations.Problem("`FORBIDDEN` neither the owner nor a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`DAN_NOT_FOUND`"),
			"409": operations.Problem("`DAN_LOCKED` in a formal pack"),
		},
	}, true), func(ctx context.Context, in *Ref) (*operations.Answer[operations.OK], error) {
		who, err := s.maker(ctx, in.ID, true)
		if err == nil {
			err = s.remove(ctx, who, in.ID)
		}
		if err != nil {
			return nil, err
		}
		return operations.Done()
	})
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "fixDan",
		Method:      http.MethodPost,
		Path:        "/dans/{id}/fix",
		Tags:        []string{"Dans"},
		Summary:     "Fix a dan course's songs",
		Description: "Only the course's owner or a manager. Fixes the course from now: its songs and exams then change only through a change request a manager approves. Every song must be available (`available` true). Only a fixed course can be in a pack or be named by a reward rule, and for a rule only attempts made since it was fixed count. No request body.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The course, now fixed"},
			"403": operations.Problem("`FORBIDDEN` neither the owner nor a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`DAN_NOT_FOUND`"),
			"409": operations.Problem("`DAN_FIXED` already fixed, `DAN_LOCKED` in a formal pack"),
			"422": operations.Problem("`DAN_NOT_PLAYABLE` a song is no longer available"),
		},
	}, true), func(ctx context.Context, in *Ref) (*operations.Answer[Course], error) {
		who, err := s.maker(ctx, in.ID, true)
		if err != nil {
			return nil, err
		}
		return answer(s.fix(ctx, who, in.ID))
	})
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "unfixDan",
		Method:      http.MethodDelete,
		Path:        "/dans/{id}/fix",
		Tags:        []string{"Dans"},
		Summary:     "Undo the fixing of a course",
		Description: "Only a manager; a locked course, only the site's administrator. The course is no longer fixed, leaves its packs, and its owner edits it freely again. A pending change request is withdrawn. Fixing it again starts anew: only attempts after the new fixing count for reward rules.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The course, no longer fixed"},
			"403": operations.Problem("`FORBIDDEN` not a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`DAN_NOT_FOUND`"),
			"409": operations.Problem("`DAN_LOCKED` in a formal pack"),
		},
	}, true), func(ctx context.Context, in *Ref) (*operations.Answer[Course], error) {
		who, err := s.manager(ctx, true)
		if err != nil {
			return nil, err
		}
		return answer(s.unfix(ctx, who, in.ID))
	})
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "markDanChartChangesSeen",
		Method:      http.MethodPost,
		Path:        "/dans/{id}/chart-changes/seen",
		Tags:        []string{"Dans"},
		Summary:     "Mark a course's chart changes seen",
		Description: "Only the site's administrator. The songs of a course in a formal pack go on with their charts as they are changed; each song whose chart changed says so to the administrator (`changedAt`) until it is marked seen here. Send the latest `changedAt` that was shown, so that a change that came after it stays. Saving the course or its pack clears nothing.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The course as it is now"},
			"403": operations.Problem("`FORBIDDEN` not the site's administrator, `CSRF_INVALID`"),
			"404": operations.Problem("`DAN_NOT_FOUND`"),
		},
	}, true), func(ctx context.Context, in *markDanChartChangesSeenInput) (*operations.Answer[Course], error) {
		who, err := s.caller(ctx, true)
		if err != nil {
			return nil, err
		}
		if !who.SiteAdmin {
			return nil, web.NewProblem(http.StatusForbidden, "FORBIDDEN", "只有站点管理员可以标记")
		}
		body, err := in.Body.Read()
		if err != nil {
			return nil, err
		}
		return answer(s.seen(ctx, in.ID, body.Until))
	})
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "voteDan",
		Method:      http.MethodPut,
		Path:        "/dans/{id}/vote",
		Tags:        []string{"Dans"},
		Summary:     "Vote on a dan course",
		Description: "Any signed-in player sets, changes or withdraws (0) their own vote on a published course: 1 is an upvote, -1 a \"何意味\" (kept as a downvote, takes nothing off the score).",
		Responses: map[string]*huma.Response{
			"200": {Description: "The course's tally after the vote."},
			"400": operations.Problem("`VOTE_INVALID` `value` missing or not 1, 0 or -1"),
			"404": operations.Problem("`DAN_NOT_FOUND`"),
		},
	}, true), func(ctx context.Context, in *voteDanInput) (*operations.Answer[comments.VoteResult], error) {
		who, err := s.caller(ctx, true)
		if err != nil {
			return nil, err
		}
		value, err := in.Body.Read()
		if err != nil {
			return nil, err
		}
		return answer(s.vote(ctx, who.ID, in.ID, value))
	})
}

func (s *Service) changeOperations(api huma.API) {
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "listDanChanges",
		Method:      http.MethodGet,
		Path:        "/dans/{id}/changes",
		Tags:        []string{"Dans"},
		Summary:     "List a course's change requests",
		Description: "Only the course's owner or a manager. The course's change requests in every state, newest first (at most 50).",
		Responses: map[string]*huma.Response{
			"200": {Description: "The requests"},
			"403": operations.Problem("`FORBIDDEN` neither the owner nor a manager"),
			"404": operations.Problem("`DAN_NOT_FOUND`"),
		},
	}, false), func(ctx context.Context, in *Ref) (*operations.Answer[listDanChangesResponse], error) {
		if _, err := s.maker(ctx, in.ID, false); err != nil {
			return nil, err
		}
		changes, err := s.changesOf(ctx, in.ID)
		return answer(listDanChangesResponse{changes}, err)
	})
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "requestDanChange",
		Method:        http.MethodPost,
		Path:          "/dans/{id}/changes",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Dans"},
		Summary:       "Request a change to a fixed course",
		Description:   "Only the course's owner or a manager. Asks for new songs and exams for a fixed course, with a reason; a manager then approves or returns it (`POST /dan-changes/{change}/decision`). One request waits at a time, and it must differ from the course as it is. A course in a formal pack takes none.",
		Responses: map[string]*huma.Response{
			"201": {Description: "The request, now pending"},
			"403": operations.Problem("`FORBIDDEN` neither the owner nor a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`DAN_NOT_FOUND`"),
			"409": operations.Problem("`DAN_LOCKED` in a formal pack, `DAN_NOT_FIXED` the course is not fixed, edit it directly, `DAN_CHANGE_PENDING` a request is already waiting"),
			"422": operations.Problem("`DAN_CHANGE_INVALID` reason missing or over 500 characters, `DAN_INVALID`, `DAN_EXAMS_INVALID`, `DAN_SIDE_REQUIRED`, `DAN_SONG_NOT_FOUND`, `DAN_SOURCES_MIXED`, `DAN_CHANGE_EMPTY` same songs and exams as now"),
		},
	}, true), func(ctx context.Context, in *requestDanChangeInput) (*operations.Answer[Change], error) {
		who, err := s.maker(ctx, in.ID, true)
		if err != nil {
			return nil, err
		}
		body, err := in.Body.Read()
		if err != nil {
			return nil, err
		}
		return answer(s.request(ctx, who, in.ID, body))
	})
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "withdrawDanChange",
		Method:      http.MethodDelete,
		Path:        "/dans/{id}/changes/{change}",
		Tags:        []string{"Dans"},
		Summary:     "Withdraw a pending change request",
		Description: "Only the course's owner or a manager. Withdraws the course's request while it is still pending.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The request, now withdrawn"},
			"403": operations.Problem("`FORBIDDEN` neither the owner nor a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`DAN_NOT_FOUND`, `DAN_CHANGE_NOT_FOUND` no pending request of that ID on this course"),
		},
	}, true), func(ctx context.Context, in *withdrawDanChangeInput) (*operations.Answer[Change], error) {
		if _, err := s.maker(ctx, in.ID, true); err != nil {
			return nil, err
		}
		return answer(s.withdrawOne(ctx, in.ID, in.Change))
	})
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "listPendingDanChanges",
		Method:      http.MethodGet,
		Path:        "/dan-changes",
		Tags:        []string{"Dans"},
		Summary:     "List pending change requests",
		Description: "Only a manager of either source or the site's administrator. The review queue: every pending change request of a published course, oldest first (at most 100), each with its course as it is now.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The queue"},
			"403": operations.Problem("`FORBIDDEN` not a manager"),
		},
	}, false), func(ctx context.Context, _ *struct{}) (*operations.Answer[listPendingDanChangesResponse], error) {
		if _, err := s.manager(ctx, false); err != nil {
			return nil, err
		}
		changes, err := s.queue(ctx)
		return answer(listPendingDanChangesResponse{changes}, err)
	})
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "decideDanChange",
		Method:      http.MethodPost,
		Path:        "/dan-changes/{change}/decision",
		Tags:        []string{"Dans"},
		Summary:     "Approve or return a change request",
		Description: "Only a manager of either source or the site's administrator. Approving gives the course the songs and exams asked for, which must still be blocks published charts have; the course stays fixed from when it was (`fixedAt` does not move), so earlier attempts still count. Returning leaves the course as it is and needs a reply. Either way the course's owner gets a `dan_change_result` notification.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The request as decided (`approved` or `returned`)"},
			"403": operations.Problem("`FORBIDDEN` not a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`DAN_CHANGE_NOT_FOUND` no pending request of that ID on a published course"),
			"422": operations.Problem("`DAN_CHANGE_REPLY_INVALID` reply over 500 characters, or missing when returning; when approving a request whose songs no longer hold: `DAN_INVALID`, `DAN_EXAMS_INVALID`, `DAN_SIDE_REQUIRED`, `DAN_SONG_NOT_FOUND`, `DAN_SOURCES_MIXED`"),
		},
	}, true), func(ctx context.Context, in *decideDanChangeInput) (*operations.Answer[Change], error) {
		who, err := s.manager(ctx, true)
		if err != nil {
			return nil, err
		}
		body, err := in.Body.Read()
		if err != nil {
			return nil, err
		}
		return answer(s.decide(ctx, who, in.Change, body))
	})
}

func (s *Service) packOperations(api huma.API) {
	refusals := map[string]*huma.Response{
		"403": operations.Problem("`FORBIDDEN` not a manager, or a formal pack and not the site's administrator, `CSRF_INVALID`"),
		"422": operations.Problem("`DAN_PACK_INVALID` title, description, date, more than 30 courses, one twice or one that is not published; `DAN_PACK_NOT_FIXED` an ordinary pack with a course that is not fixed; in a formal pack `DAN_PACK_RANK_REQUIRED` a course without `rewards.dan`, `DAN_PACK_RANK_TAKEN` two of one 段位, `DAN_PACK_NOT_PLAYABLE` a course entering with a song that is not available"),
	}
	const rules = "Managers of either source and the site's administrator manage ordinary packs; making, changing or deleting a formal one, and making a pack formal or no longer, is the administrator's alone. An ordinary pack takes published courses that are fixed. A formal pack takes at most one course for each 段位 and none without; a course must be playable as it enters, it is fixed if it was not, and a pending change request is withdrawn. A course may be in several packs."
	operations.Register(api, huma.Operation{
		OperationID: "listDanPacks",
		Method:      http.MethodGet,
		Path:        "/dan-packs",
		Tags:        []string{"Dans"},
		Summary:     "List dan packs",
		Description: "Every pack with its courses, the latest released first (then by ID). Packs that are not published are there for managers only. Hidden songs are blanked as in `GET /dans`.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "The packs"},
		},
	}, func(ctx context.Context, _ *struct{}) (*operations.Answer[listDanPacksResponse], error) {
		packs, err := s.shownPacks(ctx, operations.Request(ctx), "")
		return answer(listDanPacksResponse{packs}, err)
	})
	operations.Register(api, huma.Operation{
		OperationID: "getDanPack",
		Method:      http.MethodGet,
		Path:        "/dan-packs/{id}",
		Tags:        []string{"Dans"},
		Summary:     "Get a dan pack",
		Description: "One pack with its courses, as in the list.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "The pack"},
			"404": operations.Problem("`DAN_PACK_NOT_FOUND` no such pack, or not published and the viewer is not a manager"),
		},
	}, func(ctx context.Context, in *PackPath) (*operations.Answer[Pack], error) {
		if !danID.MatchString(in.ID) {
			return nil, errNoPack
		}
		packs, err := s.shownPacks(ctx, operations.Request(ctx), in.ID)
		if err == nil && len(packs) == 0 {
			err = errNoPack
		}
		if err != nil {
			return nil, err
		}
		return operations.With(packs[0]), nil
	})
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "createDanPack",
		Method:        http.MethodPost,
		Path:          "/dan-packs",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Dans"},
		Summary:       "Make a dan pack",
		Description:   rules,
		Responses: map[string]*huma.Response{
			"201": {Description: "The pack as saved"},
			"403": refusals["403"],
			"422": refusals["422"],
		},
	}, true), func(ctx context.Context, in *createDanPackInput) (*operations.Answer[Pack], error) {
		return s.pack(ctx, "", in.Body)
	})
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "updateDanPack",
		Method:      http.MethodPut,
		Path:        "/dan-packs/{id}",
		Tags:        []string{"Dans"},
		Summary:     "Replace a dan pack",
		Description: "Replaces the whole pack. " + rules + " A course that leaves the last formal pack it was in stays fixed; the rest of it is its owner's again.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The pack as saved"},
			"403": refusals["403"],
			"404": operations.Problem("`DAN_PACK_NOT_FOUND`"),
			"422": refusals["422"],
		},
	}, true), func(ctx context.Context, in *updateDanPackInput) (*operations.Answer[Pack], error) {
		if !danID.MatchString(in.ID) {
			return nil, errNoPack
		}
		return s.pack(ctx, in.ID, in.Body)
	})
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "deleteDanPack",
		Method:      http.MethodDelete,
		Path:        "/dan-packs/{id}",
		Tags:        []string{"Dans"},
		Summary:     "Delete a dan pack",
		Description: "Only a manager; a formal pack, only the site's administrator. Its courses stay.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Deleted"},
			"403": refusals["403"],
			"404": operations.Problem("`DAN_PACK_NOT_FOUND`"),
		},
	}, true), func(ctx context.Context, in *PackPath) (*operations.Answer[operations.OK], error) {
		who, err := s.manager(ctx, true)
		if err == nil {
			err = s.deletePack(ctx, who, in.ID)
		}
		if err != nil {
			return nil, err
		}
		return operations.Done()
	})
}

// pack saves the pack id, a new one with none, as a manager sent it.
func (s *Service) pack(ctx context.Context, id string, body operations.Late[PackInput]) (*operations.Answer[Pack], error) {
	who, err := s.manager(ctx, true)
	if err != nil {
		return nil, err
	}
	in, err := body.Read()
	if err != nil {
		return nil, err
	}
	pack, err := s.savePack(ctx, who, id, in)
	if err != nil {
		return nil, err
	}
	return answer(pack, s.hide(operations.Request(ctx), pack.Dans))
}
